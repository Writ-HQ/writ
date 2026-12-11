package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// tenantParam is the path parameter that names the request's tenant. Any
// operation whose path contains {tenant_id} is tenant-scoped.
const tenantParam = "tenant_id"

// packOperations are the tenant-scoped operations that belong to a pack
// (decision 0048), keyed like publicOperations by method and the path as
// the spec writes it. They must be exactly the operations marked
// `x-writ-pack` in openapi/openapi.yaml; a test fails if the two disagree.
// For a tenant whose kind lacks the pack, TenantContext answers 404, as for
// an unknown path.
var packOperations = map[string]tenants.Pack{
	"GET /v1/tenants/{tenant_id}/payment-account":                                      tenants.PackPayments,
	"DELETE /v1/tenants/{tenant_id}/payment-account":                                   tenants.PackPayments,
	"POST /v1/tenants/{tenant_id}/payment-account/onboarding":                          tenants.PackPayments,
	"POST /v1/tenants/{tenant_id}/payment-account/refresh":                             tenants.PackPayments,
	"GET /v1/tenants/{tenant_id}/payments":                                             tenants.PackPayments,
	"POST /v1/tenants/{tenant_id}/payments":                                            tenants.PackPayments,
	"GET /v1/tenants/{tenant_id}/payments/{payment_id}":                                tenants.PackPayments,
	"GET /v1/tenants/{tenant_id}/membership-types":                                     tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/membership-types":                                    tenants.PackNonprofit,
	"PUT /v1/tenants/{tenant_id}/membership-types/{type_id}":                           tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/memberships":                                          tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/memberships":                                         tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/memberships/{membership_id}":                          tenants.PackNonprofit,
	"DELETE /v1/tenants/{tenant_id}/memberships/{membership_id}":                       tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/memberships/{membership_id}/renew":                   tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/memberships/{membership_id}/cancel":                  tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/memberships/{membership_id}/payment-link":            tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/volunteer-skills":                                     tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/volunteer-skills":                                    tenants.PackNonprofit,
	"PUT /v1/tenants/{tenant_id}/volunteer-skills/{skill_id}":                          tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/shifts":                                               tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/shifts":                                              tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/shifts/{shift_id}":                                    tenants.PackNonprofit,
	"PUT /v1/tenants/{tenant_id}/shifts/{shift_id}":                                    tenants.PackNonprofit,
	"DELETE /v1/tenants/{tenant_id}/shifts/{shift_id}":                                 tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/shifts/{shift_id}/signups":                            tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/shifts/{shift_id}/signups":                           tenants.PackNonprofit,
	"PATCH /v1/tenants/{tenant_id}/shifts/{shift_id}/signups/{signup_id}":              tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/volunteering":                      tenants.PackNonprofit,
	"PUT /v1/tenants/{tenant_id}/people/{person_id}/volunteering":                      tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/volunteer-hours":                   tenants.PackNonprofit,
	"POST /v1/tenants/{tenant_id}/volunteer-hours":                                     tenants.PackNonprofit,
	"PATCH /v1/tenants/{tenant_id}/volunteer-hours/{hours_id}":                         tenants.PackNonprofit,
	"DELETE /v1/tenants/{tenant_id}/volunteer-hours/{hours_id}":                        tenants.PackNonprofit,
	"GET /v1/tenants/{tenant_id}/petitions":                                            tenants.PackPetitions,
	"POST /v1/tenants/{tenant_id}/petitions":                                           tenants.PackPetitions,
	"GET /v1/tenants/{tenant_id}/petitions/{petition_id}":                              tenants.PackPetitions,
	"PUT /v1/tenants/{tenant_id}/petitions/{petition_id}":                              tenants.PackPetitions,
	"DELETE /v1/tenants/{tenant_id}/petitions/{petition_id}":                           tenants.PackPetitions,
	"POST /v1/tenants/{tenant_id}/petitions/{petition_id}/open":                        tenants.PackPetitions,
	"POST /v1/tenants/{tenant_id}/petitions/{petition_id}/close":                       tenants.PackPetitions,
	"GET /v1/tenants/{tenant_id}/petitions/{petition_id}/signatures":                   tenants.PackPetitions,
	"DELETE /v1/tenants/{tenant_id}/petitions/{petition_id}/signatures/{signature_id}": tenants.PackPetitions,
	"POST /v1/tenants/{tenant_id}/petitions/{petition_id}/signature-sheet":             tenants.PackPetitions,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/petition-signatures":               tenants.PackPetitions,
}

// apiKeyOperations are the operations a workspace API key may call
// (decision 0056), keyed like packOperations. They must be exactly the
// operations marked `x-writ-api-key: true` in openapi/openapi.yaml; a test
// fails if the two disagree. Any other operation called with a key is 403
// permission_denied.
var apiKeyOperations = map[string]bool{
	"GET /v1/tenants/{tenant_id}":                                                       true,
	"GET /v1/tenants/{tenant_id}/people":                                                true,
	"POST /v1/tenants/{tenant_id}/people":                                               true,
	"POST /v1/tenants/{tenant_id}/people/search":                                        true,
	"GET /v1/tenants/{tenant_id}/people/{person_id}":                                    true,
	"PATCH /v1/tenants/{tenant_id}/people/{person_id}":                                  true,
	"DELETE /v1/tenants/{tenant_id}/people/{person_id}":                                 true,
	"POST /v1/tenants/{tenant_id}/people/{person_id}/restore":                           true,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/consent":                            true,
	"POST /v1/tenants/{tenant_id}/people/{person_id}/consent":                           true,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/mailings":                           true,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/organisations":                      true,
	"POST /v1/tenants/{tenant_id}/people/{person_id}/organisations":                     true,
	"PATCH /v1/tenants/{tenant_id}/people/{person_id}/organisations/{link_id}":          true,
	"DELETE /v1/tenants/{tenant_id}/people/{person_id}/organisations/{link_id}":         true,
	"GET /v1/tenants/{tenant_id}/people/{person_id}/relationships":                      true,
	"POST /v1/tenants/{tenant_id}/people/{person_id}/relationships":                     true,
	"DELETE /v1/tenants/{tenant_id}/people/{person_id}/relationships/{relationship_id}": true,
	"PUT /v1/tenants/{tenant_id}/people/{person_id}/household":                          true,
	"GET /v1/tenants/{tenant_id}/households/{household_id}":                             true,
	"GET /v1/tenants/{tenant_id}/custom-fields":                                         true,
	"GET /v1/tenants/{tenant_id}/lists":                                                 true,
	"GET /v1/tenants/{tenant_id}/lists/{list_id}":                                       true,
	"GET /v1/tenants/{tenant_id}/lists/{list_id}/people":                                true,
	"GET /v1/tenants/{tenant_id}/tags":                                                  true,
	"POST /v1/tenants/{tenant_id}/tags":                                                 true,
	"GET /v1/tenants/{tenant_id}/organisations":                                         true,
	"POST /v1/tenants/{tenant_id}/organisations":                                        true,
	"POST /v1/tenants/{tenant_id}/organisations/search":                                 true,
	"GET /v1/tenants/{tenant_id}/organisations/{organisation_id}":                       true,
	"PUT /v1/tenants/{tenant_id}/organisations/{organisation_id}":                       true,
	"GET /v1/tenants/{tenant_id}/organisations/{organisation_id}/people":                true,
	"GET /v1/tenants/{tenant_id}/cases":                                                 true,
	"POST /v1/tenants/{tenant_id}/cases":                                                true,
	"GET /v1/tenants/{tenant_id}/cases/{case_id}":                                       true,
	"PATCH /v1/tenants/{tenant_id}/cases/{case_id}":                                     true,
	"GET /v1/tenants/{tenant_id}/cases/{case_id}/notes":                                 true,
	"POST /v1/tenants/{tenant_id}/cases/{case_id}/notes":                                true,
	"GET /v1/tenants/{tenant_id}/cases/{case_id}/history":                               true,
	"GET /v1/tenants/{tenant_id}/case-topics":                                           true,
	"GET /v1/tenants/{tenant_id}/signup-forms":                                          true,
	"GET /v1/tenants/{tenant_id}/signup-forms/{form_id}":                                true,
	"GET /v1/tenants/{tenant_id}/mailings":                                              true,
	"GET /v1/tenants/{tenant_id}/mailings/{mailing_id}":                                 true,
	"GET /v1/tenants/{tenant_id}/membership-types":                                      true,
	"GET /v1/tenants/{tenant_id}/memberships":                                           true,
	"GET /v1/tenants/{tenant_id}/memberships/{membership_id}":                           true,
}

// errNoUser is reported when a tenant-scoped request arrives without an
// authenticated user, which the middleware order should make impossible.
var errNoUser = errors.New("httpserver: tenant-scoped request without an authenticated user")

// TenantResolver checks that a user is an active member of a tenant.
// *tenants.Service implements it.
type TenantResolver interface {
	Resolve(ctx context.Context, user auth.User, tenantID uuid.UUID) (tenants.Membership, error)
}

// TenantContext establishes the tenant of every tenant-scoped request. For
// any operation with a {tenant_id} path parameter it checks that the
// authenticated user is an active member of that tenant and stores the
// tenant and the user's role in the request context
// (tenants.MembershipFromContext). The handler runs only if that succeeds.
//
// Anything else is 404 with the same body as an unknown path: a tenant
// that does not exist or has been deleted, one the user is not in, a
// membership that is suspended, invited or removed, and an ID that is not
// a UUID. A caller cannot tell these apart, so cannot learn which tenants
// exist.
//
// A request made with an API key (auth.APIKeyFromContext) may call only
// apiKeyOperations (403 permission_denied otherwise), only for the key's
// own tenant (404 for any other, as above), and with the lower of the
// key's role and its maker's.
//
// An operation in a pack (packOperations) is also 404 for a tenant whose
// kind does not have that pack, with the same body.
//
// In a read-only workspace (its trial has ended), any operation but GET is
// 403 workspace_read_only unless readOnlyAllowed lists it.
//
// Because it keys on the parameter name, a new tenant-scoped operation is
// covered by declaring its path under /v1/tenants/{tenant_id}; there is
// nothing to remember to add.
func TenantContext(logger *slog.Logger, resolver TenantResolver, reporter errreport.Reporter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, withKey := auth.APIKeyFromContext(r.Context())
			if withKey && !apiKeyOperations[r.Method+" "+chi.RouteContext(r.Context()).RoutePattern()] {
				WriteError(w, r, http.StatusForbidden, apierror.PermissionDenied, "An API key cannot be used for this operation.")
				return
			}
			raw := chi.URLParam(r, tenantParam)
			if raw == "" {
				// Not a tenant-scoped operation.
				next.ServeHTTP(w, r)
				return
			}

			tenantID, err := uuid.Parse(raw)
			if err != nil || (withKey && tenantID != key.TenantID) {
				notFound(w, r)
				return
			}
			user, ok := auth.UserFromContext(r.Context())
			if !ok {
				// Authentication runs first for everything that is not
				// public, and no public operation is tenant-scoped.
				logger.ErrorContext(r.Context(), "tenant-scoped request without an authenticated user",
					slog.String("request_id", RequestIDFromContext(r.Context())))
				reportError(reporter, r, errNoUser)
				WriteError(w, r, http.StatusInternalServerError, apierror.InternalError, "An unexpected error occurred.")
				return
			}

			membership, err := resolver.Resolve(r.Context(), user, tenantID)
			switch {
			case err == nil:
				operation := r.Method + " " + chi.RouteContext(r.Context()).RoutePattern()
				if pack, ok := packOperations[operation]; ok && !membership.Tenant.Kind.Has(pack) {
					notFound(w, r)
					return
				}
				if refusedReadOnly(w, r, operation, membership.Tenant, time.Now()) {
					return
				}
				if withKey {
					membership.Role = membership.Role.AtMost(tenants.Role(key.Role))
				}
				next.ServeHTTP(w, r.WithContext(tenants.ContextWithMembership(r.Context(), membership)))
			case errors.Is(err, tenants.ErrNotFound):
				notFound(w, r)
			default:
				logger.ErrorContext(r.Context(), "resolving the tenant failed",
					slog.String("request_id", RequestIDFromContext(r.Context())), slog.Any("error", err))
				reportError(reporter, r, err)
				WriteError(w, r, http.StatusInternalServerError, apierror.InternalError, "An unexpected error occurred.")
			}
		})
	}
}
