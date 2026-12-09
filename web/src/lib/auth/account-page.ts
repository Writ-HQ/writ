// Where a user manages their own sign-in account: Zitadel's self-service
// page on the identity provider Writ signs in with. Name, email, password
// and two-step verification are changed there, never in Writ (Zitadel is
// the system of record for sign-ins: decision 0004).

/** Zitadel's page for the signed-in user's own account, on the issuer's host. */
export function accountPageUrl(issuer: URL): string {
  return new URL("/ui/console/users/me", issuer.origin).toString();
}
