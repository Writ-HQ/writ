package httpserver

import (
	"net/http"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// readOnlyAllowed are the tenant-scoped operations other than GET that a
// read-only workspace (its trial or subscription has ended, or a payment
// is late past its grace; decisions 0064 and 0065) may still call, keyed
// like packOperations. They read, export, take access away, or pay; none
// adds or changes the workspace's data or sends anything for it, except
// the breach record, which the law requires. A test
// checks that each is an operation in the spec.
var readOnlyAllowed = map[string]bool{
	// Reads that send their criteria in a body, and exports: a workspace
	// that stops paying can still take its data with it.
	"POST /v1/tenants/{tenant_id}/people/search":                    true,
	"POST /v1/tenants/{tenant_id}/organisations/search":             true,
	"POST /v1/tenants/{tenant_id}/exports":                          true,
	"POST /v1/tenants/{tenant_id}/people/{person_id}/access-report": true,
	// Taking access away: leaving, removing someone who left, and
	// cutting off keys, webhooks, social accounts, one's own mailbox and
	// the sending domain.
	"DELETE /v1/tenants/{tenant_id}/members/{member_id}":            true,
	"DELETE /v1/tenants/{tenant_id}/invitations/{invitation_id}":    true,
	"DELETE /v1/tenants/{tenant_id}/api-keys/{api_key_id}":          true,
	"DELETE /v1/tenants/{tenant_id}/webhooks/{webhook_id}":          true,
	"DELETE /v1/tenants/{tenant_id}/social-accounts/{account_id}":   true,
	"DELETE /v1/tenants/{tenant_id}/mailbox":                        true,
	"DELETE /v1/tenants/{tenant_id}/sending-domain":                 true,
	"POST /v1/tenants/{tenant_id}/mailings/{mailing_id}/unschedule": true,
	// Breaches (decision 0070): the law's duty to record, report and tell
	// people does not end with a trial, so a breach can be reported and
	// worked in a read-only workspace.
	"POST /v1/tenants/{tenant_id}/breaches":                    true,
	"PATCH /v1/tenants/{tenant_id}/breaches/{breach_id}":       true,
	"POST /v1/tenants/{tenant_id}/breaches/{breach_id}/close":  true,
	"POST /v1/tenants/{tenant_id}/breaches/{breach_id}/reopen": true,
	// Paying, which ends being read-only, and changing or ending what
	// is paid (decision 0087).
	"POST /v1/tenants/{tenant_id}/billing/checkout":                       true,
	"POST /v1/tenants/{tenant_id}/billing/card":                           true,
	"POST /v1/tenants/{tenant_id}/billing/checkouts/{checkout_id}/finish": true,
	"POST /v1/tenants/{tenant_id}/billing/plan":                           true,
	"POST /v1/tenants/{tenant_id}/billing/cancel":                         true,
	// Stopping monthly payments the workspace takes (decision 0089): no
	// one keeps being charged because the workspace stopped paying.
	"POST /v1/tenants/{tenant_id}/payments/{payment_id}/stop": true,
}

// refusedReadOnly reports whether the operation must be refused because
// the workspace is read-only at now, and if so answers 403
// workspace_suspended when a platform administrator suspended it, else
// workspace_read_only.
func refusedReadOnly(w http.ResponseWriter, r *http.Request, operation string, tenant tenants.Tenant, now time.Time) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || readOnlyAllowed[operation] || !tenant.Billing.ReadOnly(now) {
		return false
	}
	if tenant.Billing.Suspended() {
		WriteError(w, r, http.StatusForbidden, apierror.WorkspaceSuspended,
			"Writ has suspended this workspace: it can be read and exported, but not changed.")
		return true
	}
	WriteError(w, r, http.StatusForbidden, apierror.WorkspaceReadOnly,
		"The workspace is read-only until it is paid for: it can be read and exported, but not changed.")
	return true
}
