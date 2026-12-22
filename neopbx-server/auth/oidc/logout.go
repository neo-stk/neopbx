package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"
)

// logoutEvent is the member of a logout token's events claim that makes it
// one (OpenID Connect Back-Channel Logout 1.0, 2.4).
const logoutEvent = "http://schemas.openid.net/event/backchannel-logout"

// LogoutLifetime is how long after iat a logout token without exp is
// taken, and maxLogoutLifetime the most one with exp gets: the server
// keeps each token's jti that long against a replay.
const (
	LogoutLifetime    = 10 * time.Minute
	maxLogoutLifetime = 24 * time.Hour
)

// Logout is a sign-out the provider told the server of.
type Logout struct {
	// Subject is the person's sub, SessionID the provider's session (sid)
	// that ended. One of the two is set, or both.
	Subject, SessionID string
	// ID is the token's jti. It works once until Ends.
	ID   string
	Ends time.Time
}

// VerifyLogout checks a logout token: signed by a key of the provider with
// one of SigningAlgorithms, typ, when it has one, logout+jwt or the plain
// JWT, iss the provider's issuer, aud the client ID,
// iat not in the future, exp not past (without one, iat at most
// LogoutLifetime ago), the events claim with the back-channel logout event,
// a jti, no nonce (an ID token is never a logout token), and a sub or a
// sid. A refusal wraps ErrToken; a provider whose keys cannot be read is
// ErrProvider. No reason holds anything the token said.
func (c *Client) VerifyLogout(ctx context.Context, raw string) (Logout, error) {
	claims, err := c.signedClaims(ctx, raw, "logout+jwt", "jwt")
	if errors.Is(err, ErrToken) {
		// Anyone can send one: what it says stays out of the reason, which
		// goes to the log
		return Logout{}, fmt.Errorf("%w: it does not read, is another type of token, or no key of the provider signed it", ErrToken)
	}
	if err != nil {
		return Logout{}, err
	}
	if err := c.checkIssued(claims); err != nil {
		return Logout{}, err
	}
	iat, _ := numericDate(claims["iat"])
	out := Logout{Ends: iat.Add(LogoutLifetime)}
	if v, has := claims["exp"]; has {
		exp, ok := numericDate(v)
		if !ok {
			return Logout{}, fmt.Errorf("%w: exp is no time", ErrToken)
		}
		if out.Ends = exp; exp.After(iat.Add(maxLogoutLifetime)) {
			out.Ends = iat.Add(maxLogoutLifetime)
		}
	}
	out.Ends = out.Ends.Add(Leeway)
	if !c.now().Before(out.Ends) {
		return Logout{}, fmt.Errorf("%w: the logout token expired", ErrToken)
	}
	events, _ := claims["events"].(map[string]any)
	if _, ok := events[logoutEvent].(map[string]any); !ok {
		return Logout{}, fmt.Errorf("%w: no logout event", ErrToken)
	}
	if _, has := claims["nonce"]; has {
		return Logout{}, fmt.Errorf("%w: a logout token has no nonce", ErrToken)
	}
	for _, f := range []struct {
		name string
		dst  *string
	}{{"jti", &out.ID}, {"sub", &out.Subject}, {"sid", &out.SessionID}} {
		v, has := claims[f.name]
		if !has {
			continue
		}
		s, ok := v.(string)
		if !ok || s == "" || len(s) > 255 {
			return Logout{}, fmt.Errorf("%w: %s does not read", ErrToken, f.name)
		}
		*f.dst = s
	}
	if out.ID == "" {
		return Logout{}, fmt.Errorf("%w: no jti", ErrToken)
	}
	if out.Subject == "" && out.SessionID == "" {
		return Logout{}, fmt.Errorf("%w: neither sub nor sid", ErrToken)
	}
	return out, nil
}

// ErrGrantEnded is a refresh token the provider no longer takes
// (invalid_grant): the person was disabled or removed there, an admin ended
// their sessions, or the token's own time ran out.
var ErrGrantEnded = errors.New("oidc: the provider no longer takes the refresh token")

// ErrAnswerLost is a use of a refresh token whose answer did not arrive
// whole: the provider may have replaced the token. It comes with
// ErrProvider.
var ErrAnswerLost = errors.New("oidc: the answer to the refresh token was lost")

// Refresh asks the provider with a person's refresh token whether they may
// still sign in, and answers the refresh token to use next (the same one
// when the provider does not rotate it). Only the provider's own
// invalid_grant is ErrGrantEnded; everything else that is no success is
// ErrProvider and says nothing of the person, with ErrAnswerLost when the
// request may have reached the provider: the connection broke after the
// request went out, a gateway answered in the provider's place, or a success does not
// read.
func (c *Client) Refresh(ctx context.Context, token string) (string, error) {
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	status, body, err := c.askToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
	if err != nil {
		if !sent.Load() {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", ErrAnswerLost, err)
	}
	var answer struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Error        string `json:"error"`
	}
	jsonErr := json.Unmarshal(body, &answer)
	switch {
	case status == http.StatusBadRequest && jsonErr == nil && answer.Error == "invalid_grant":
		return "", ErrGrantEnded
	case status == http.StatusOK && (jsonErr != nil || answer.AccessToken == ""),
		status == http.StatusBadGateway, status == http.StatusGatewayTimeout:
		return "", fmt.Errorf("%w: %w: the token endpoint answered %d", ErrAnswerLost, ErrProvider, status)
	case status != http.StatusOK || jsonErr != nil || answer.AccessToken == "":
		return "", fmt.Errorf("%w: the token endpoint answered %d", ErrProvider, status)
	case answer.RefreshToken == "":
		return token, nil
	}
	return answer.RefreshToken, nil
}
