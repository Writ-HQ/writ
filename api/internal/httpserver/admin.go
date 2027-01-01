package httpserver

import (
	"net/http"
	"strings"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
)

// adminPrefix is where every operation of the admin panel lives.
const adminPrefix = "/v1/admin/"

// RequirePlatformAdmin refuses the admin panel's operations to anyone who
// is not a platform administrator, before their request is read. The
// handlers and the database functions check again; this is so that a new
// operation is never open because its own check was forgotten. It must
// come after Authenticate.
func RequirePlatformAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, adminPrefix) {
			if user, ok := auth.UserFromContext(r.Context()); !ok || !user.PlatformAdmin {
				WriteError(w, r, http.StatusForbidden, apierror.PermissionDenied, "Only Writ's platform administrators can use the admin panel.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
