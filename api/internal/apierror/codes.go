// Package apierror is the one place that names every error code the API
// returns. Handlers and middleware must use these constants rather than
// string literals or the generated names in package oapi.
//
// The source of truth is the ErrorCode and ErrorDetailCode enums in
// openapi/openapi.yaml. To add a code: add it to the enum there, run
// `make generate`, then add the constant and its entry in Codes or
// DetailCodes here. A test fails if this file and the spec disagree.
package apierror

import "github.com/Writ-HQ/writ/api/internal/oapi"

// Code is the value of the `code` field of an error response.
type Code = oapi.ErrorCode

// Error codes, with the HTTP status each is returned with.
const (
	// BadRequest: the request is malformed or a parameter is invalid (400).
	BadRequest Code = oapi.ErrorCodeBadRequest
	// InvalidCursor: the pagination cursor is not valid for this request (400).
	InvalidCursor Code = oapi.ErrorCodeInvalidCursor
	// Unauthenticated: authentication is missing or invalid (401).
	Unauthenticated Code = oapi.ErrorCodeUnauthenticated
	// AccountDisabled: the token is valid but the account has been disabled
	// in Writ (401).
	AccountDisabled Code = oapi.ErrorCodeAccountDisabled
	// MFARequired: the token is valid but was not obtained with a second
	// factor, and this deployment requires one (401).
	MFARequired Code = oapi.ErrorCodeMfaRequired
	// SessionEnded: the token is valid but its sign-in started before the
	// account's logins were ended (a password reset). Sign in again.
	SessionEnded Code = oapi.ErrorCodeSessionEnded
	// PermissionDenied: the caller belongs to the tenant but lacks the
	// permission (403). For a tenant the caller is not in, use NotFound.
	PermissionDenied Code = oapi.ErrorCodePermissionDenied
	// NotFound: the resource does not exist or is in another tenant (404).
	NotFound Code = oapi.ErrorCodeNotFound
	// MethodNotAllowed: the path exists but not with this method (405).
	MethodNotAllowed Code = oapi.ErrorCodeMethodNotAllowed
	// Conflict: the request conflicts with the resource's current state (409).
	Conflict Code = oapi.ErrorCodeConflict
	// LastOwner: the change would leave the tenant with no owner, so it is
	// refused (409).
	LastOwner Code = oapi.ErrorCodeLastOwner
	// AlreadyMember: the person invited, or accepting, is already on the
	// team (409).
	AlreadyMember Code = oapi.ErrorCodeAlreadyMember
	// TooManyInvitations: the tenant has as many pending invitations as it
	// may (409).
	TooManyInvitations Code = oapi.ErrorCodeTooManyInvitations
	// TooManyAPIKeys: the tenant has as many live API keys as it may
	// (409).
	TooManyAPIKeys Code = oapi.ErrorCodeTooManyApiKeys
	// TooManyWebhooks: the tenant has as many webhook endpoints as it may
	// (409).
	TooManyWebhooks Code = oapi.ErrorCodeTooManyWebhooks
	// ValidationFailed: the request body failed validation (422).
	ValidationFailed Code = oapi.ErrorCodeValidationFailed
	// MailSettingsRequired: the tenant must say who its email is from
	// before sending (409).
	MailSettingsRequired Code = oapi.ErrorCodeMailSettingsRequired
	// NoRecipients: no one in a mailing's audience can be emailed (409).
	NoRecipients Code = oapi.ErrorCodeNoRecipients
	// AudienceTooSmall: a mailing with a subject test would go to fewer
	// people than a test needs (409, decision 0061).
	AudienceTooSmall Code = oapi.ErrorCodeAudienceTooSmall
	// ShiftFull: no place is left on a volunteer shift (decision 0063).
	ShiftFull Code = oapi.ErrorCodeShiftFull
	// EventFull: no place is left at an event (decision 0071).
	EventFull Code = oapi.ErrorCodeEventFull
	// ReplyWindowClosed: Meta allows replies only within 24 hours of the
	// person's last message (409).
	ReplyWindowClosed Code = oapi.ErrorCodeReplyWindowClosed
	// PersonErased: a deleted person cannot be restored because they have
	// an email address or phone number of someone erased on request
	// (409).
	PersonErased Code = oapi.ErrorCodePersonErased
	// CommentUnavailable: the comment was removed, or is hidden on
	// Instagram, so it cannot be replied to or changed (409).
	CommentUnavailable Code = oapi.ErrorCodeCommentUnavailable
	// RateLimited: the caller has sent too many requests (429).
	RateLimited Code = oapi.ErrorCodeRateLimited
	// InternalError: an unexpected server error (500).
	InternalError Code = oapi.ErrorCodeInternalError
	// ServiceUnavailable: a dependency is temporarily unavailable and the
	// request may be retried (503).
	ServiceUnavailable Code = oapi.ErrorCodeServiceUnavailable
	// ProviderNotConfigured: this server is not set up for the provider
	// the request needs (email, or Meta); retrying does not help (503).
	ProviderNotConfigured Code = oapi.ErrorCodeProviderNotConfigured
	// PaymentAccountRequired: the workspace has no payment account that
	// can take payments yet (409, decisions 0057 and 0088).
	PaymentAccountRequired Code = oapi.ErrorCodePaymentAccountRequired
	// WorkspaceReadOnly: the workspace's trial has ended, so it can be
	// read and exported but not changed (403, decision 0064).
	WorkspaceReadOnly Code = oapi.ErrorCodeWorkspaceReadOnly
	// AlreadySubscribed: the workspace already has a live subscription to
	// Writ; it is changed on the billing page (409, decisions 0065 and
	// 0087).
	AlreadySubscribed Code = oapi.ErrorCodeAlreadySubscribed
	// BillingNotNeeded: the workspace is comped and pays nothing (409,
	// decision 0065).
	BillingNotNeeded Code = oapi.ErrorCodeBillingNotNeeded
	// NoBillingCustomer: the workspace has never subscribed, so it has no
	// card to change (409, decisions 0065 and 0087).
	NoBillingCustomer Code = oapi.ErrorCodeNoBillingCustomer
	// NotSubscribed: the workspace has no live subscription to cancel or
	// switch (409, decision 0087).
	NotSubscribed Code = oapi.ErrorCodeNotSubscribed
	// CheckoutFailed: a card check ended, was finished already, or its
	// transaction did not hold up; start again (409, decision 0087).
	CheckoutFailed Code = oapi.ErrorCodeCheckoutFailed
	// PaymentClosed: a payment link that is paid, expired, or can no
	// longer be paid (409, decision 0088).
	PaymentClosed Code = oapi.ErrorCodePaymentClosed
	// WorkspaceLimit: the caller has created as many workspaces as a
	// person may in 24 hours (429, decision 0067).
	WorkspaceLimit Code = oapi.ErrorCodeWorkspaceLimit
	// EmailNotVerified: creating a workspace through self-service needs
	// an email address the identity provider has verified (403, decision
	// 0067).
	EmailNotVerified Code = oapi.ErrorCodeEmailNotVerified
	// SignInFailed: Writ's own sign-in refused a password, a passkey or a
	// security key, or the address has no account; the two are not told
	// apart (400, decision 0069).
	SignInFailed Code = oapi.ErrorCodeSignInFailed
	// SignInLocked: the account is locked after too many failed tries, or
	// is not active (403, decision 0069).
	SignInLocked Code = oapi.ErrorCodeSignInLocked
	// SignInExpired: the sign-in's state is too old or not Writ's, so the
	// sign-in starts again (400, decision 0069).
	SignInExpired Code = oapi.ErrorCodeSignInExpired
	// WrongCode: an authenticator app code is not right (400, decision
	// 0069).
	WrongCode Code = oapi.ErrorCodeWrongCode
	// LastSignInMethod: without it the user could not sign in, so it is
	// not removed (409, decision 0069).
	LastSignInMethod Code = oapi.ErrorCodeLastSignInMethod
	// PasswordNotAccepted: a new password does not meet the rules (422).
	PasswordNotAccepted Code = oapi.ErrorCodePasswordNotAccepted
	// SignUpClosed: the sign-in service lets nobody create an account (403).
	SignUpClosed Code = oapi.ErrorCodeSignUpClosed
	// AccountExists: the visitor already has an account (409).
	AccountExists Code = oapi.ErrorCodeAccountExists
	// BreachClosed: the breach record is closed; reopen it to change it
	// (409).
	BreachClosed Code = oapi.ErrorCodeBreachClosed
	// BreachIncomplete: the breach cannot be closed yet; the details name
	// what is missing (409).
	BreachIncomplete Code = oapi.ErrorCodeBreachIncomplete
	// WorkspaceSuspended: Writ has suspended the workspace, so it can be
	// read and exported but not changed (403, decision 0077).
	WorkspaceSuspended Code = oapi.ErrorCodeWorkspaceSuspended
	// AccountClosed: the account was closed for good, so it can no longer
	// be locked, unlocked or closed (409, decision 0078).
	AccountClosed Code = oapi.ErrorCodeAccountClosed
	// ConnectionFailed: Writ could not reach the mail server named for a
	// mailbox (decision 0086).
	ConnectionFailed Code = oapi.ErrorCodeConnectionFailed
	// TLSRequired: the mail server did not offer encryption, or its
	// certificate is not valid for its name.
	TLSRequired Code = oapi.ErrorCodeTlsRequired
	// SignInRefused: the mail server refused the user name and password.
	SignInRefused Code = oapi.ErrorCodeSignInRefused
	// SenderRefused: the mail server refused to send from the address, or
	// to it.
	SenderRefused Code = oapi.ErrorCodeSenderRefused
	// Timeout: the mail server took too long to answer.
	Timeout Code = oapi.ErrorCodeTimeout
	// AddressNotAllowed: the mail server is not on the internet.
	AddressNotAllowed Code = oapi.ErrorCodeAddressNotAllowed
	// MailboxRequired: sending from one's own mailbox needs one connected.
	MailboxRequired Code = oapi.ErrorCodeMailboxRequired
	// MailboxNeedsReconnect: the mailbox's provider refused its password.
	MailboxNeedsReconnect Code = oapi.ErrorCodeMailboxNeedsReconnect
	// DomainUnavailable: the sending domain cannot be used; it never says
	// why (decision 0091).
	DomainUnavailable Code = oapi.ErrorCodeDomainUnavailable
	// AssistantUnavailable: the AI assistant is not built yet, so it
	// cannot be turned on (409; decision 0094).
	AssistantUnavailable Code = oapi.ErrorCodeAssistantUnavailable
	// AssistantOff: the workspace has not turned the assistant on (409;
	// decision 0095).
	AssistantOff Code = oapi.ErrorCodeAssistantOff
)

// Codes lists every error code.
var Codes = []Code{
	BadRequest,
	InvalidCursor,
	Unauthenticated,
	AccountDisabled,
	MFARequired,
	SessionEnded,
	PermissionDenied,
	NotFound,
	MethodNotAllowed,
	Conflict,
	LastOwner,
	AlreadyMember,
	TooManyInvitations,
	TooManyAPIKeys,
	TooManyWebhooks,
	ValidationFailed,
	MailSettingsRequired,
	NoRecipients,
	AudienceTooSmall,
	ShiftFull,
	EventFull,
	ReplyWindowClosed,
	PersonErased,
	CommentUnavailable,
	RateLimited,
	InternalError,
	ServiceUnavailable,
	ProviderNotConfigured,
	PaymentAccountRequired,
	WorkspaceReadOnly,
	AlreadySubscribed,
	BillingNotNeeded,
	NoBillingCustomer,
	NotSubscribed,
	CheckoutFailed,
	PaymentClosed,
	WorkspaceLimit,
	EmailNotVerified,
	SignInFailed,
	SignInLocked,
	SignInExpired,
	WrongCode,
	LastSignInMethod,
	PasswordNotAccepted,
	SignUpClosed,
	AccountExists,
	BreachClosed,
	BreachIncomplete,
	WorkspaceSuspended,
	AccountClosed,
	ConnectionFailed,
	TLSRequired,
	SignInRefused,
	SenderRefused,
	Timeout,
	AddressNotAllowed,
	MailboxRequired,
	MailboxNeedsReconnect,
	DomainUnavailable,
	AssistantUnavailable,
	AssistantOff,
}

// DetailCode is the value of the `code` field of an error detail: the reason
// one field or parameter was rejected.
type DetailCode = oapi.ErrorDetailCode

// Error detail codes.
const (
	// DetailRequired: the field or parameter is missing.
	DetailRequired DetailCode = oapi.Required
	// DetailInvalid: the field or parameter has an unacceptable value.
	DetailInvalid DetailCode = oapi.Invalid
)

// DetailCodes lists every error detail code.
var DetailCodes = []DetailCode{
	DetailRequired,
	DetailInvalid,
}
