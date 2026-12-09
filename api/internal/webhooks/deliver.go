package webhooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/webhooks/webhooksdb"
)

const (
	// requestTimeout bounds one attempt, connecting included.
	requestTimeout = 10 * time.Second
	// maxAttempts is how often a delivery is tried.
	maxAttempts = 8
	// userAgent names Writ to the endpoint.
	userAgent = "Writ-Webhooks/1"
)

// retryDelays are the waits after each failed attempt: about a day in all.
var retryDelays = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
}

// DeliverArgs names a delivery to send. Ids only.
type DeliverArgs struct {
	TenantID   uuid.UUID `json:"tenant_id"`
	DeliveryID uuid.UUID `json:"delivery_id"`
}

// Kind names the job.
func (DeliverArgs) Kind() string { return "webhooks.deliver" }

// InsertOpts tries a delivery maxAttempts times.
func (DeliverArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: maxAttempts} }

// DeliverWorker sends deliveries.
type DeliverWorker struct {
	river.WorkerDefaults[DeliverArgs]
	DB     DB
	Sealer *Sealer
	// AllowPrivate lets deliveries reach http and private addresses, for
	// local development and tests only.
	AllowPrivate bool
	// Client, if set, replaces the HTTP client (tests).
	Client *http.Client
}

// NextRetry waits longer after each failure.
func (w *DeliverWorker) NextRetry(job *river.Job[DeliverArgs]) time.Time {
	i := min(max(job.Attempt-1, 0), len(retryDelays)-1)
	return time.Now().Add(retryDelays[i])
}

// Timeout leaves room for one request.
func (w *DeliverWorker) Timeout(*river.Job[DeliverArgs]) time.Duration {
	return requestTimeout + 20*time.Second
}

// failure is an attempt that did not deliver: the answer's status, or why
// there was none.
type failure struct {
	status int
	reason string
}

func (f failure) Error() string {
	if f.status != 0 {
		return "webhooks: the endpoint answered " + strconv.Itoa(f.status)
	}
	return "webhooks: " + f.reason
}

// Work sends one attempt. A failure is returned for River to try again,
// except on the last attempt: an endpoint that does not answer is the
// customer's to fix, not an error of Writ's.
func (w *DeliverWorker) Work(ctx context.Context, job *river.Job[DeliverArgs]) error {
	if w.Sealer == nil {
		return ErrNotConfigured
	}
	a := job.Args
	var (
		endpoint webhooksdb.WebhookEndpoint
		body     []byte
		secret   string
		done     bool
	)
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		d, err := q.GetDeliveryForUpdate(ctx, a.DeliveryID)
		if errors.Is(err, pgx.ErrNoRows) {
			done = true
			return nil
		}
		if err != nil {
			return err
		}
		if d.Status != "pending" {
			done = true
			return nil
		}
		if endpoint, err = q.GetAnyEndpoint(ctx, d.EndpointID); err != nil {
			return err
		}
		ended := ""
		switch {
		case endpoint.DeletedAt != nil:
			ended = "endpoint_removed"
		case endpoint.PausedAt != nil && d.EventType != TestEvent:
			ended = "endpoint_paused"
		}
		if ended != "" {
			done = true
			return q.EndDelivery(ctx, webhooksdb.EndDeliveryParams{ID: d.ID, Error: &ended})
		}
		if secret, err = w.Sealer.Open(endpoint.SecretSealed, a.TenantID, endpoint.ID); err != nil {
			return err
		}
		body, err = payload(ctx, tx, a.TenantID, d, endpoint.IncludePersonalData)
		return err
	})
	if err != nil || done {
		return err
	}

	answered, sent := w.send(ctx, endpoint.Url, a.DeliveryID.String(), secret, body)

	status := "succeeded"
	var f failure
	if sent != nil {
		if !errors.As(sent, &f) {
			return sent
		}
		status = "pending"
		if job.Attempt >= job.MaxAttempts {
			status = "failed"
		}
	}
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		now := time.Now()
		p := webhooksdb.RecordAttemptParams{ID: a.DeliveryID, Status: status, At: now}
		if f.status != 0 {
			answered = f.status
		}
		if answered != 0 {
			p.ResponseStatus = pgtype.Int4{Int32: int32(answered), Valid: true} //nolint:gosec // an HTTP status
		}
		if f.reason != "" {
			p.Error = &f.reason
		}
		return webhooksdb.New(tx).RecordAttempt(ctx, p)
	})
	if err != nil {
		return err
	}
	if status == "pending" {
		return sent
	}
	return nil
}

// send makes one attempt. It returns the 2xx status and nil when it was
// delivered, and a failure for anything the endpoint did or did not do;
// other errors are Writ's.
func (w *DeliverWorker) send(ctx context.Context, url, id, secret string, body []byte) (int, error) {
	ts := time.Now().Unix()
	sig, err := Sign(secret, id, ts, body)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, failure{reason: "connection_failed"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("webhook-signature", sig)
	res, err := w.client().Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.Is(err, errNotAllowed):
			return 0, failure{reason: "address_not_allowed"}
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
			return 0, failure{reason: "timeout"}
		}
		return 0, failure{reason: "connection_failed"}
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return res.StatusCode, nil
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return 0, failure{status: res.StatusCode, reason: "redirect"}
	}
	return 0, failure{status: res.StatusCode}
}

func (w *DeliverWorker) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	return &http.Client{
		Transport: &http.Transport{
			// Never through a proxy from the environment: the dialer's
			// check must see where the request goes.
			Proxy:                 nil,
			DialContext:           dialContext(w.AllowPrivate),
			TLSHandshakeTimeout:   requestTimeout,
			ResponseHeaderTimeout: requestTimeout,
			MaxIdleConns:          10,
			IdleConnTimeout:       30 * time.Second,
		},
		// Redirects are not followed: the address checked is the one sent to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       requestTimeout,
	}
}

// Payload is what an endpoint is sent (the spec's WebhookPayload).
type Payload struct {
	ID          uuid.UUID         `json:"id"`
	Type        string            `json:"type"`
	CreatedAt   time.Time         `json:"created_at"`
	WorkspaceID uuid.UUID         `json:"workspace_id"`
	Data        map[string]string `json:"data"`
	Person      *oapi.Person      `json:"person,omitempty"`
}

// payload builds a delivery's body. With personal data, an event about a
// person (but not a case event: that a person has a case is casework)
// carries the person as they are now, if they are still there.
func payload(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, d webhooksdb.WebhookDelivery, personal bool) ([]byte, error) {
	p := Payload{ID: d.ID, Type: d.EventType, CreatedAt: d.OccurredAt.UTC(), WorkspaceID: tenantID, Data: map[string]string{}}
	if err := json.Unmarshal(d.Data, &p.Data); err != nil {
		return nil, fmt.Errorf("webhooks: a delivery's data: %w", err)
	}
	if personal && !strings.HasPrefix(d.EventType, "case.") {
		if id, err := uuid.Parse(p.Data["person_id"]); err == nil {
			person, ok, err := contacts.PersonForWebhook(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if ok {
				p.Person = &person
			}
		}
	}
	return json.Marshal(p)
}
