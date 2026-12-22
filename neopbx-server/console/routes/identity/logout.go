package identity

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// maxLogoutBody is the largest body of a logout request: a signed token
// with a handful of claims.
const maxLogoutBody = 64 << 10

// BackchannelLogoutPath is the address to register at the provider as its
// back-channel logout URI, for the provider with this id.
func BackchannelLogoutPath(id int64) string {
	return "/api/auth/oidc/" + routeutil.IDText(id) + "/backchannel-logout"
}

// backchannelLogout takes the provider's word that a person signed out
// there (OpenID Connect Back-Channel Logout 1.0; identity.ProviderLogout).
// The caller proves itself with the signed token alone. Every refusal
// answers the same, so nothing here says why or whom the token was about;
// the reason is in the server's log.
func (h *handlers) backchannelLogout(w http.ResponseWriter, r *http.Request) {
	refuse := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.logout_token_refused", "invalid_request")
	}
	id, ok := routeutil.ParseID(r.PathValue("id"))
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoutBody)
	if !ok || r.ParseForm() != nil {
		refuse()
		return
	}
	// From the body alone: a token never rides in an address, which logs
	// keep
	tokens := r.PostForm["logout_token"]
	if len(tokens) != 1 || tokens[0] == "" {
		refuse()
		return
	}
	_, err := h.id.ProviderLogout(r.Context(), id, tokens[0], kit.ClientIP(r))
	switch {
	case errors.Is(err, identity.ErrLogoutRefused):
		refuse()
	case errors.Is(err, identity.ErrLogoutUnproved):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.provider_unavailable", "provider_unavailable")
	case err != nil:
		routeutil.Internal(w, r, "provider logout", err)
	default:
		kit.OK(w, r, nil)
	}
}
