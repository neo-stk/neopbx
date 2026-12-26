package authn

import (
	"context"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// TokenSocket is the API token behind an open socket of the call control
// API (/ws/api-events). Socket upgrades skip the request pipeline, so
// OpenTokenSocket and CheckTokenSocket run its checks themselves: the
// allow list, the token (not revoked, not expired) and its account's
// status. Its grants are the account's under the token's limits, as a
// request with the token gets them.
type TokenSocket struct {
	AccountID int64
	Token     admintoken.Token
	raw, ip   string
}

// OpenTokenSocket checks an upgrade that carries an API token in the
// Authorization header. reason is one of the SocketRefused words when ok
// is false.
func (s *Service) OpenTokenSocket(r *http.Request) (TokenSocket, string, bool) {
	ts := TokenSocket{raw: bearer(r), ip: s.socketIP(r)}
	if ts.raw == "" || !admintoken.LooksLikeToken(ts.raw) {
		return ts, SocketRefusedSignedOut, false
	}
	reason, ok := s.checkTokenSocket(r.Context(), &ts)
	return ts, reason, ok
}

// CheckTokenSocket runs the checks again for an open socket, so a revoked
// or expired token, a disabled account or a change of the allow list ends
// it.
func (s *Service) CheckTokenSocket(ctx context.Context, ts TokenSocket) (TokenSocket, string, bool) {
	reason, ok := s.checkTokenSocket(ctx, &ts)
	return ts, reason, ok
}

func (s *Service) checkTokenSocket(ctx context.Context, ts *TokenSocket) (string, bool) {
	set, err := s.Settings(ctx)
	if err != nil {
		logging.Logf("authn", "ERROR: read the sign-in settings: %v", err)
		return SocketRefusedNoAnswer, false
	}
	if !allowfrom.Allowed(set.AllowFrom, ts.ip) {
		return SocketRefusedAddress, false
	}
	t, err := s.tokens.Verify(ctx, ts.raw, ts.ip)
	switch {
	case errors.Is(err, admintoken.ErrInvalid), errors.Is(err, admintoken.ErrBadAccount):
		return SocketRefusedSignedOut, false
	case err != nil:
		logging.Logf("authn", "ERROR: check a token: %v", err)
		return SocketRefusedNoAnswer, false
	}
	a, found, err := GetAccount(ctx, s.db, t.UserID)
	if err != nil {
		return SocketRefusedNoAnswer, false
	}
	if !found {
		return SocketRefusedNoAccount, false
	}
	if usable, err := s.Usable(ctx, a); err != nil {
		logging.Logf("authn", "ERROR: %v", err)
		return SocketRefusedNoAnswer, false
	} else if !usable {
		return SocketRefusedNoAccount, false
	}
	ts.AccountID, ts.Token = a.ID, t
	return "", true
}

// TokenSocketGrants are what the socket's token may do now: the account's
// grants under the token's permissions.
func (s *Service) TokenSocketGrants(ctx context.Context, ts TokenSocket) (*access.Grants, error) {
	g, err := access.Load(ctx, s.db, ts.AccountID)
	if err != nil {
		return nil, err
	}
	var limit []string
	if !ts.Token.Full {
		limit = ts.Token.Permissions
	}
	g.Restrict(limit, ts.Token.ReadOnly)
	return g, nil
}
