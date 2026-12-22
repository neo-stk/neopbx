package fakeoidc

import (
	"encoding/base64"
	"net/http"
	"time"
)

// LogoutEvent is the events member of a logout token (OpenID Connect
// Back-Channel Logout 1.0).
const LogoutEvent = "http://schemas.openid.net/event/backchannel-logout"

// SessionID is the sid of the person's sign-in at the provider now, "" for
// none.
func (p *Provider) SessionID(subject string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sessions[subject]; s != nil {
		return s.id
	}
	return ""
}

// LogoutToken signs a logout token for the person and the session, "" for
// leaving one out. change edits the claims before they are signed (nil
// changes nothing), and spoil spoils the signature as SpoilNext does.
func (p *Provider) LogoutToken(subject, sid string, change func(claims map[string]any), spoil Spoil) string {
	p.mu.Lock()
	now := p.now()
	p.mu.Unlock()
	claims := map[string]any{
		"iss": p.URL, "aud": p.ClientID, "iat": now.Unix(), "exp": now.Add(2 * time.Minute).Unix(),
		"jti":    base64.RawURLEncoding.EncodeToString(randomBytes(12)),
		"events": map[string]any{LogoutEvent: map[string]any{}},
	}
	if subject != "" {
		claims["sub"] = subject
	}
	if sid != "" {
		claims["sid"] = sid
	}
	if change != nil {
		change(claims)
	}
	return p.sign(claims, spoil)
}

// refreshToken answers the refresh_token grant: a new token in place of the
// used one, or invalid_grant for one the provider does not take.
func (p *Provider) refreshToken(w http.ResponseWriter, token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refreshes++
	if p.refreshDown {
		writeJSON(w, 503, map[string]string{"error": "temporarily_unavailable"})
		return
	}
	subject, ok := p.refresh[token]
	delete(p.refresh, token)
	if !ok {
		writeJSON(w, 400, map[string]string{"error": "invalid_grant"})
		return
	}
	next := base64.RawURLEncoding.EncodeToString(randomBytes(24))
	p.refresh[next] = subject
	if p.loseAnswer {
		// The token is replaced, and the connection breaks before the answer
		p.loseAnswer = false
		panic(http.ErrAbortHandler)
	}
	writeJSON(w, 200, map[string]any{"access_token": base64.RawURLEncoding.EncodeToString(randomBytes(24)), "token_type": "Bearer",
		"expires_in": 300, "refresh_token": next})
}

// EndRefresh makes the provider take no refresh token of the person any
// more, as one that disabled them.
func (p *Provider) EndRefresh(subject string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for token, sub := range p.refresh {
		if sub == subject {
			delete(p.refresh, token)
		}
	}
}

// RefreshDown makes every refresh answer 503 until it is called with false.
func (p *Provider) RefreshDown(down bool) {
	p.mu.Lock()
	p.refreshDown = down
	p.mu.Unlock()
}

// LoseRefreshAnswer makes the next refresh replace its token and break the
// connection before the answer.
func (p *Provider) LoseRefreshAnswer() {
	p.mu.Lock()
	p.loseAnswer = true
	p.mu.Unlock()
}

// OnToken runs fn at each request to the token endpoint before it is
// answered, nil for nothing: what a test wants to happen meanwhile.
func (p *Provider) OnToken(fn func()) {
	p.mu.Lock()
	p.onToken = fn
	p.mu.Unlock()
}

// Refreshes counts the refresh tokens the provider was sent.
func (p *Provider) Refreshes() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refreshes
}

// Takes reports whether the provider takes this refresh token.
func (p *Provider) Takes(token string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.refresh[token]
	return ok
}
