// Package httpserver builds the HTTP router and server.
package httpserver

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/apikeys"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auditlog"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/breaches"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/health"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/maptiles"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/platform"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/signin"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/starter"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
	"github.com/Writ-HQ/writ/api/internal/today"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

// Handlers are the modules' implementations of the API operations.
type Handlers struct {
	Health    *health.Handler
	Account   *auth.Handler
	Tenants   *tenants.Handler
	Contacts  *contacts.Handler
	Cases     *cases.Handler
	Today     *today.Handler
	Audit     *auditlog.Handler
	Imports   *imports.Handler
	Exports   *exports.Handler
	Mail      *messaging.Handler
	Forms     *forms.Handler
	Social    *social.Handler
	Activity  *activities.Handler
	Timeline  *timeline.Handler
	Tasks     *tasks.Handler
	Members   *memberships.Handler
	Payments  *payments.Handler
	Billing   *billing.Handler
	APIKeys   *apikeys.Handler
	Webhooks  *webhooks.Handler
	Mailboxes *mailboxes.Handler
	Shifts    *shifts.Handler
	Petitions *petitions.Handler
	Events    *gatherings.Handler
	Places    *geo.Handler
	// MapTiles serves the basemap; its basemap may be nil (503).
	MapTiles *maptiles.Handler
	Breaches *breaches.Handler
	Assist   *assist.Handler
	Starter  *starter.Handler
	SignIn   *signin.Handler
	Platform *platform.Handler
	Errors   *errtrack.Handler
}

// api is the single implementation of the generated server interface. Each
// module contributes its operations by being embedded here.
type api struct {
	*health.Handler
	*accountHandler
	*tenantsHandler
	*contactsHandler
	*casesHandler
	*todayHandler
	*auditHandler
	*importsHandler
	*exportsHandler
	*messagingHandler
	*formsHandler
	*socialHandler
	*activitiesHandler
	*timelineHandler
	*tasksHandler
	*membershipsHandler
	*paymentsHandler
	*apiKeysHandler
	*webhooksHandler
	*mailboxesHandler
	*shiftsHandler
	*petitionsHandler
	*eventsHandler
	*placesHandler
	*mapTilesHandler
	*breachesHandler
	*assistHandler
	*billingHandler
	*starterHandler
	*signInHandler
	*platformHandler
	*errtrackHandler
}

// An embedded field is named after its type, and two fields cannot both be
// called Handler.
type (
	accountHandler     = auth.Handler
	tenantsHandler     = tenants.Handler
	contactsHandler    = contacts.Handler
	casesHandler       = cases.Handler
	todayHandler       = today.Handler
	auditHandler       = auditlog.Handler
	importsHandler     = imports.Handler
	exportsHandler     = exports.Handler
	messagingHandler   = messaging.Handler
	formsHandler       = forms.Handler
	socialHandler      = social.Handler
	paymentsHandler    = payments.Handler
	billingHandler     = billing.Handler
	activitiesHandler  = activities.Handler
	timelineHandler    = timeline.Handler
	tasksHandler       = tasks.Handler
	membershipsHandler = memberships.Handler
	apiKeysHandler     = apikeys.Handler
	webhooksHandler    = webhooks.Handler
	mailboxesHandler   = mailboxes.Handler
	shiftsHandler      = shifts.Handler
	petitionsHandler   = petitions.Handler
	eventsHandler      = gatherings.Handler
	placesHandler      = geo.Handler
	mapTilesHandler    = maptiles.Handler
	breachesHandler    = breaches.Handler
	assistHandler      = assist.Handler
	starterHandler     = starter.Handler
	signInHandler      = signin.Handler
	platformHandler    = platform.Handler
	errtrackHandler    = errtrack.Handler
)

var _ oapi.StrictServerInterface = api{}

// Options are the router's settings.
type Options struct {
	// Docs serves interactive API documentation at /docs, without
	// authentication. For non-production environments only.
	Docs bool
	// Limiter limits how often a caller may call the API; nil limits
	// nothing.
	Limiter ratelimit.Limiter
	// TrustedProxyHops is how many proxies in front of the API append to
	// X-Forwarded-For.
	TrustedProxyHops int
	// APIKeys checks workspace API keys (decision 0056); nil refuses
	// every key as an invalid token.
	APIKeys KeyAuthenticator
	// WebOrigin is the web app's origin, whose pages may call the public
	// signup and unsubscribe operations from the browser (CORS).
	WebOrigin string
	// Reporter receives panics and the errors behind 500 responses
	// (decision 0040); nil reports nothing.
	Reporter errreport.Reporter
}

// NewRouter returns the root router with the shared middleware and every
// operation in openapi/openapi.yaml mounted. Every request must be
// authenticated except those to the public endpoints.
//
// resolver is the membership check for tenant-scoped operations: those
// with a {tenant_id} path parameter.
func NewRouter(logger *slog.Logger, authenticator Authenticator, resolver TenantResolver, h Handlers, opts Options) chi.Router {
	r := chi.NewRouter()
	reporter := opts.Reporter
	if reporter == nil {
		reporter = errreport.Nop{}
	}

	// Order matters: the request ID must exist before anything logs,
	// Recover sits inside AccessLog so that a panic is logged as a 500,
	// and Authenticate comes before routing so that an unauthenticated
	// caller learns nothing about which paths exist or how they validate.
	r.Use(RequestID)
	r.Use(AccessLog(logger))
	r.Use(Recover(logger, reporter))
	// The browser's preflight for the public pages is answered here,
	// before it could be counted or refused for having no token.
	r.Use(CORS(opts.WebOrigin))
	// Callers without a token are limited by address before anything else
	// is done for them; signed-in users by account once they are known.
	r.Use(RateLimitByAddress(logger, opts.Limiter, opts.TrustedProxyHops))
	var alsoPublic []string
	if opts.Docs {
		alsoPublic = docsEndpoints
	}
	r.Use(Authenticate(logger, authenticator, opts.APIKeys, reporter, alsoPublic...))
	r.Use(RateLimitByUser(logger, opts.Limiter))
	r.Use(RequirePlatformAdmin)
	r.Use(CaptureWebhookBody)

	r.NotFound(notFound)
	r.MethodNotAllowed(methodNotAllowed)

	if opts.Docs {
		mountDocs(r)
	}

	strict := oapi.NewStrictHandlerWithOptions(api{
		Handler: h.Health, accountHandler: h.Account, tenantsHandler: h.Tenants, contactsHandler: h.Contacts,
		casesHandler: h.Cases, todayHandler: h.Today, auditHandler: h.Audit, importsHandler: h.Imports,
		exportsHandler: h.Exports, messagingHandler: h.Mail, formsHandler: h.Forms, socialHandler: h.Social, paymentsHandler: h.Payments,
		activitiesHandler: h.Activity, timelineHandler: h.Timeline, tasksHandler: h.Tasks, membershipsHandler: h.Members,
		apiKeysHandler:   h.APIKeys,
		webhooksHandler:  h.Webhooks,
		mailboxesHandler: h.Mailboxes,
		shiftsHandler:    h.Shifts,
		petitionsHandler: h.Petitions,
		eventsHandler:    h.Events,
		placesHandler:    h.Places,
		mapTilesHandler:  h.MapTiles,
		breachesHandler:  h.Breaches,
		assistHandler:    h.Assist,
		billingHandler:   h.Billing,
		starterHandler:   h.Starter,
		signInHandler:    h.SignIn,
		platformHandler:  h.Platform,
		errtrackHandler:  h.Errors,
	}, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  requestError,
		ResponseErrorHandlerFunc: responseError(logger, reporter),
	})
	oapi.HandlerWithOptions(strict, oapi.ChiServerOptions{
		BaseRouter:       r,
		ErrorHandlerFunc: requestError,
		// Runs for every operation, after the path is matched and before
		// the handler. It does nothing for operations with no tenant.
		Middlewares: []oapi.MiddlewareFunc{TenantContext(logger, resolver, reporter)},
	})

	return r
}

// idleTimeout is how long an idle connection stays open. It must be longer
// than the load balancer's 60 seconds: otherwise the server can close a
// connection just as the load balancer sends a request on it, and the
// person gets a 502. The web app's is KEEP_ALIVE_TIMEOUT in web/Dockerfile.
const idleTimeout = 75 * time.Second

// New returns an http.Server with conservative timeouts.
func New(addr string, handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
}
