package lookup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// OAuth 2 sign-in at a provider (#594, docs/lookup.md): the server signs in
// by itself (client credentials), or an admin signs in once at the
// provider and the server keeps that sign-in (authorization code with
// PKCE). The tokens are sealed like the other secrets and bound to the
// hosts they are for. They are renewed before they run out, one renewal at
// a time for each provider, outside the lookup that noticed: a lookup
// waits for one at most as long as for any request, and a call never
// waits for a lookup. What ends a sign-in is in revoke.go.

// The grants.
const (
	GrantClientCredentials = "client_credentials"
	GrantAuthorizationCode = "authorization_code"
)

// How the client proves itself at the token address: with HTTP basic
// authentication, or with its id and secret in the body.
const (
	ClientAuthBasic = "basic"
	ClientAuthBody  = "body"
)

// The checks of the OAuth 2 settings.
var (
	ErrOAuthClient = errors.New("lookup: OAuth 2 needs a grant and a client ID, and client credentials a secret")
	ErrOAuthURL    = errors.New("lookup: an OAuth 2 address must be an https URL")
	ErrOAuthScopes = errors.New("lookup: the scopes do not read")
	ErrOAuthRevoke = errors.New("lookup: the revocation address must be an https URL on the host of the token address")
	// ErrRedirect is a redirect address that is no new one of its own, or a
	// way back to the address the providers shared before.
	ErrRedirect = errors.New("lookup: the redirect address is not free")
	// ErrNoSignIn is a provider nobody signs in at: another kind of
	// sign-in, or client credentials.
	ErrNoSignIn = errors.New("lookup: nobody signs in at this provider")
	// ErrSignInEnded is an answer of a sign-in that is not waiting: used,
	// too old, of another session, or of settings that changed since.
	ErrSignInEnded = errors.New("lookup: the sign-in ended")
	// ErrOtherProvider is an answer that is not from the provider the
	// sign-in started at.
	ErrOtherProvider = errors.New("lookup: the answer is not from the provider of the sign-in")
)

// SignInLifetime is how long a sign-in waits for the provider's answer.
const SignInLifetime = 10 * time.Minute

const (
	// tokenTimeout limits one request to a token address.
	tokenTimeout = 10 * time.Second
	// maxTokenAnswer is the largest answer read from a token address.
	maxTokenAnswer = 64 << 10
	// renewBefore is how long before its end a token is renewed, less for
	// one that lives shorter than four times this.
	renewBefore = 5 * time.Minute
	// tokenGrace is how long before its end a token is no longer sent.
	tokenGrace = 5 * time.Second
	// retryAfter keeps a renewal that failed on the way from being tried
	// at every lookup; refusedRetryAfter the same for client credentials
	// the provider refused, which an admin there may have fixed.
	retryAfter        = 30 * time.Second
	refusedRetryAfter = 5 * time.Minute
	// rejectedAfter: a token the provider's API refuses is renewed only
	// when it is older than this; a younger one would come back the same.
	rejectedAfter = 5 * time.Minute
	// signInTick is how often the job looks for tokens to renew.
	signInTick = 30 * time.Second
)

// OAuth is a provider's OAuth 2 sign-in: its settings and where the
// sign-in stands. The tokens stay sealed here.
type OAuth struct {
	Grant        string
	ClientID     string
	AuthorizeURL string
	TokenURL     string
	// Scopes are separated by spaces.
	Scopes     string
	ClientAuth string
	// Issuer is how the provider names itself in its answers (iss, RFC
	// 9207), "" when no admin said.
	Issuer string
	// RevokeURL is where a sign-in is ended (RFC 7009), "" for none.
	RevokeURL string
	// RedirectKey is the last part of the provider's own redirect address.
	RedirectKey string
	// OldRedirect: sign-ins still name the address all providers shared
	// before, because the provider's own is not registered there yet.
	OldRedirect bool

	// Revision grows with every setting the tokens depend on and with
	// every sign-in. It starts at the time in microseconds, so a provider
	// that comes back to OAuth 2 never has one of its old revisions, whose
	// tokens may still be in memory.
	Revision int64
	// SealedTokens is "" without a sign-in.
	SealedTokens string
	// SignedInAt and SignedInBy are the admin's sign-in (authorization
	// code).
	SignedInAt httpx.Time
	SignedInBy string
	// Error is why the provider refused to renew the sign-in: OAuth 2's
	// error code, "expired", or "refused"; "" while it works.
	Error   string
	ErrorAt httpx.Time
}

// ErrorExpired is the Error of a sign-in that ran out and came without
// anything to renew it with.
const ErrorExpired = "expired"

// The states of a sign-in.
const (
	SignedIn      = "signed_in"
	SignedOut     = "signed_out"
	SignInRefused = "refused"
)

// State says where the sign-in stands. Client credentials that no lookup
// needed yet are signed out too.
func (o OAuth) State() string {
	switch {
	case o.Error != "":
		return SignInRefused
	case o.SealedTokens == "":
		return SignedOut
	}
	return SignedIn
}

// NeedsPerson reports whether lookups wait for an admin: the provider
// refused the sign-in, or an admin has to sign in there first.
func (o OAuth) NeedsPerson() bool {
	return o.Error != "" || (o.Grant == GrantAuthorizationCode && o.SealedTokens == "")
}

// oauthTokens is what is sealed. The access token goes to API alone and
// the refresh token to Token alone.
type oauthTokens struct {
	API     string `json:"api"`
	Token   string `json:"token"`
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
	// Obtained and Expires are Unix seconds; Expires is 0 when the
	// provider did not say.
	Obtained int64 `json:"obtained"`
	Expires  int64 `json:"expires"`
}

// origin is the scheme and host of an address in lower case.
func origin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// alive reports whether the access token may still be sent at now.
func (t oauthTokens) alive(now time.Time) bool {
	return t.Access != "" && (t.Expires == 0 || now.Add(tokenGrace).Unix() < t.Expires)
}

// due reports whether the token should be renewed at now.
func (t oauthTokens) due(now time.Time) bool {
	if t.Expires == 0 {
		return false
	}
	before := min(renewBefore, time.Duration(t.Expires-t.Obtained)*time.Second/4)
	return !now.Add(before).Before(time.Unix(t.Expires, 0))
}

// check refuses OAuth 2 settings that do not hold together. The addresses
// follow the rule of the provider's own.
func (o OAuth) check(allowHTTP bool) error {
	if o.Grant != GrantClientCredentials && o.Grant != GrantAuthorizationCode {
		return ErrOAuthClient
	}
	if o.ClientID == "" || len(o.ClientID) > 500 || !printable(o.ClientID, " ") {
		return ErrOAuthClient
	}
	if o.ClientAuth != ClientAuthBasic && o.ClientAuth != ClientAuthBody {
		return ErrOAuthClient
	}
	if o.RedirectKey != "" && !validRedirectKey(o.RedirectKey) {
		return ErrRedirect
	}
	urls := []string{o.TokenURL}
	if o.Grant == GrantAuthorizationCode {
		urls = append(urls, o.AuthorizeURL)
	}
	for _, raw := range urls {
		if _, err := ssrfguard.CheckURL(raw, allowHTTP); err != nil || len(raw) > 1000 {
			return ErrOAuthURL
		}
	}
	if o.Issuer != "" {
		// An issuer is compared letter by letter and has no query (RFC 8414)
		if u, err := ssrfguard.CheckURL(o.Issuer, allowHTTP); err != nil || len(o.Issuer) > 1000 || u.RawQuery != "" || u.Fragment != "" {
			return ErrOAuthURL
		}
	}
	if o.RevokeURL != "" && !o.revokesAt(o.RevokeURL, allowHTTP) {
		return ErrOAuthRevoke
	}
	if len(o.Scopes) > 1000 || !printable(o.Scopes, " ") || strings.ContainsAny(o.Scopes, `"\`) {
		return ErrOAuthScopes
	}
	return nil
}

// NewRedirectKey is a key for the redirect address of a new provider. It is
// no secret, only another one each time, and short because people read it.
func NewRedirectKey() string { return oidc.RandomText(8) }

func validRedirectKey(s string) bool {
	return len(s) <= 64 && printable(s, "") && url.PathEscape(s) == s && strings.Trim(s, ".") != ""
}

// printable reports whether s is printable ASCII or one of extra.
func printable(s, extra string) bool {
	for _, r := range s {
		if (r <= ' ' || r > '~') && !strings.ContainsRune(extra, r) {
			return false
		}
	}
	return true
}

// SecretURL is the address the provider's secret is sent to and so bound
// to: the token address for OAuth 2, else the provider's.
func (p Provider) SecretURL() string {
	if p.AuthKind == AuthOAuth2 && p.OAuth != nil {
		return p.OAuth.TokenURL
	}
	return p.BaseURL
}

// sameSignIn reports whether the tokens of a may go on with the settings
// of b: the same client with the same rights at the same places.
func sameSignIn(a, b Provider) bool {
	x, y := a.OAuth, b.OAuth
	return x != nil && y != nil && x.Grant == y.Grant && x.ClientID == y.ClientID && x.AuthorizeURL == y.AuthorizeURL &&
		origin(x.TokenURL) == origin(y.TokenURL) && x.Scopes == y.Scopes && origin(a.BaseURL) == origin(b.BaseURL)
}

const oauthColumns = `provider_id, grant_kind, client_id, authorize_url, token_url, scopes, client_auth, revision, tokens,
	signed_in_at, signed_in_by, error, error_at, issuer, revoke_url, redirect_key, old_redirect`

// loadOAuth gives the providers their OAuth 2 settings.
func loadOAuth(ctx context.Context, q store.Querier, list []Provider) error {
	index := map[int64]int{}
	for i := range list {
		if list[i].AuthKind == AuthOAuth2 {
			index[list[i].ID] = i
		}
	}
	if len(index) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT `+oauthColumns+` FROM lookup_provider_oauth`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var o OAuth
		var oldRedirect int
		if err := rows.Scan(&id, &o.Grant, &o.ClientID, &o.AuthorizeURL, &o.TokenURL, &o.Scopes, &o.ClientAuth, &o.Revision,
			&o.SealedTokens, &o.SignedInAt, &o.SignedInBy, &o.Error, &o.ErrorAt, &o.Issuer, &o.RevokeURL, &o.RedirectKey, &oldRedirect); err != nil {
			return err
		}
		o.OldRedirect = oldRedirect != 0
		if i, ok := index[id]; ok {
			list[i].OAuth = &o
		}
	}
	return rows.Err()
}

// saveOAuth writes a provider's OAuth 2 settings next to a change of the
// provider, whose settings before are old. The tokens stay only while they
// still fit; a changed secret or client authentication keeps them and lets
// a refused sign-in try again.
func saveOAuth(ctx context.Context, tx *store.Tx, old, p Provider, now time.Time) error {
	if p.AuthKind != AuthOAuth2 || p.OAuth == nil {
		_, err := tx.Exec(ctx, `DELETE FROM lookup_provider_oauth WHERE provider_id = ?`, p.ID)
		return err
	}
	o := p.OAuth
	if old.OAuth == nil {
		key := o.RedirectKey
		if key == "" {
			key = NewRedirectKey()
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM lookup_provider_oauth WHERE redirect_key = ?`, key).Scan(&n); err != nil {
			return err
		}
		if n > 0 || o.OldRedirect {
			return ErrRedirect
		}
		_, err := tx.Exec(ctx, `INSERT INTO lookup_provider_oauth (provider_id, grant_kind, client_id, authorize_url, token_url, scopes,
			client_auth, revision, issuer, revoke_url, redirect_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.ID, o.Grant, o.ClientID,
			o.AuthorizeURL, o.TokenURL, o.Scopes, o.ClientAuth, now.UnixMicro(), o.Issuer, o.RevokeURL, key)
		return err
	}
	if o.RedirectKey != old.OAuth.RedirectKey || o.OldRedirect && !old.OAuth.OldRedirect {
		return ErrRedirect
	}
	set := `grant_kind = ?, client_id = ?, authorize_url = ?, token_url = ?, scopes = ?, client_auth = ?, issuer = ?, revoke_url = ?, old_redirect = ?`
	switch {
	case !sameSignIn(old, p):
		set += `, revision = revision + 1, tokens = '', signed_in_at = NULL, signed_in_by = '', error = '', error_at = NULL`
	case old.SealedSecret != p.SealedSecret || old.OAuth.ClientAuth != o.ClientAuth || old.OAuth.TokenURL != o.TokenURL:
		set += `, revision = revision + 1, error = '', error_at = NULL`
	}
	_, err := tx.Exec(ctx, `UPDATE lookup_provider_oauth SET `+set+` WHERE provider_id = ?`,
		o.Grant, o.ClientID, o.AuthorizeURL, o.TokenURL, o.Scopes, o.ClientAuth, o.Issuer, o.RevokeURL, boolInt(o.OldRedirect), p.ID)
	return err
}

// oauthState is a provider's tokens in memory, for one revision of its
// settings.
type oauthState struct {
	revision int64
	tok      oauthTokens
	// refused is the stored Error, refusedAt when it came.
	refused   string
	refusedAt time.Time
	// notBefore and lastErr hold off a renewal that failed on the way.
	notBefore time.Time
	lastErr   error
	// unsaved: the tokens are not in the store yet.
	unsaved bool
	renewal *renewal
}

// renewal is one request for a token that everybody who needs it waits
// for.
type renewal struct {
	done  chan struct{}
	trace Trace
	err   error
}

// stateOf is the provider's tokens for the revision of p, read from the
// store the first time.
func (s *Service) stateOf(ctx context.Context, p Provider) (*oauthState, error) {
	s.oauthMu.Lock()
	st := s.oauth[p.ID]
	s.oauthMu.Unlock()
	if st != nil && st.revision == p.OAuth.Revision {
		return st, nil
	}
	fresh, err := Get(ctx, s.db, p.ID)
	if err != nil {
		return nil, err
	}
	if fresh.OAuth == nil || fresh.OAuth.Revision != p.OAuth.Revision {
		// The settings changed since p was read
		return nil, &Failure{Code: FailSignInNeeded, Err: ErrSignInEnded}
	}
	st = &oauthState{revision: fresh.OAuth.Revision, refused: fresh.OAuth.Error, refusedAt: fresh.OAuth.ErrorAt.Time}
	if fresh.OAuth.SealedTokens != "" {
		if st.tok, err = s.openTokens(fresh); err != nil {
			return nil, &Failure{Code: FailSecret, Err: err}
		}
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if have := s.oauth[p.ID]; have != nil && have.revision >= st.revision {
		if have.revision > st.revision {
			return nil, &Failure{Code: FailSignInNeeded, Err: ErrSignInEnded}
		}
		return have, nil
	}
	s.oauth[p.ID] = st
	return st, nil
}

func (s *Service) openTokens(p Provider) (oauthTokens, error) {
	var t oauthTokens
	plain, err := s.tokenSealer.Open(p.OAuth.SealedTokens)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(plain), &t); err != nil {
		return oauthTokens{}, errors.New("lookup: the stored sign-in does not read")
	}
	if t.API != origin(p.BaseURL) || t.Token != origin(p.OAuth.TokenURL) {
		return oauthTokens{}, ErrSecretHost
	}
	return t, nil
}

func (s *Service) sealTokens(p Provider, t oauthTokens) (string, error) {
	t.API, t.Token = origin(p.BaseURL), origin(p.OAuth.TokenURL)
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	return s.tokenSealer.Seal(string(b))
}

// accessToken is the token the next request to p carries. rejected is a
// token the provider's API just refused, "" for none. When the token has
// to be renewed first it waits for that, at most the provider's timeout;
// the renewal itself goes on without the caller, because an answer that
// got lost would lose the sign-in. trace is the renewal it waited for.
func (s *Service) accessToken(ctx context.Context, p Provider, rejected string) (token string, trace *Trace, err error) {
	if p.OAuth == nil {
		return "", nil, &Failure{Code: FailSignInNeeded, Err: ErrNoSignIn}
	}
	st, err := s.stateOf(ctx, p)
	if err != nil {
		return "", nil, err
	}
	now := s.now()
	s.oauthMu.Lock()
	t := st.tok
	if t.Access != "" && t.Access == rejected {
		if now.Sub(time.Unix(t.Obtained, 0)) < rejectedAfter {
			s.oauthMu.Unlock()
			return t.Access, nil, nil
		}
	} else if t.alive(now) {
		if t.due(now) {
			// It still works: renew it without anybody waiting
			s.renew(p, st, now)
		}
		s.oauthMu.Unlock()
		return t.Access, nil, nil
	}
	r, err := s.renew(p, st, now)
	s.oauthMu.Unlock()
	if err != nil {
		return "", nil, err
	}
	wait := time.NewTimer(time.Duration(p.TimeoutMS) * time.Millisecond)
	defer wait.Stop()
	select {
	case <-r.done:
	case <-ctx.Done():
		return "", nil, &Failure{Code: FailTimeout, Err: ctx.Err()}
	case <-wait.C:
		return "", nil, &Failure{Code: FailTimeout, Err: context.DeadlineExceeded}
	}
	if r.err != nil {
		return "", &r.trace, r.err
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	return st.tok.Access, &r.trace, nil
}

// renew starts a renewal, or answers the one under way, or why there can be
// none now. Callers hold oauthMu.
func (s *Service) renew(p Provider, st *oauthState, now time.Time) (*renewal, error) {
	if st.renewal != nil {
		return st.renewal, nil
	}
	if st.refused != "" && (p.OAuth.Grant == GrantAuthorizationCode || now.Sub(st.refusedAt) < refusedRetryAfter) {
		return nil, &Failure{Code: FailSignInRefused, Err: errors.New(st.refused)}
	}
	if p.OAuth.Grant == GrantAuthorizationCode && st.tok.Access == "" {
		return nil, &Failure{Code: FailSignInNeeded, Err: ErrNoSignIn}
	}
	if now.Before(st.notBefore) {
		return nil, st.lastErr
	}
	r := &renewal{done: make(chan struct{})}
	st.renewal = r
	refresh := st.tok.Refresh
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*tokenTimeout)
		defer cancel()
		var t oauthTokens
		var err error
		switch {
		case p.OAuth.Grant == GrantClientCredentials:
			t, r.trace, err = s.askToken(ctx, p, url.Values{"grant_type": {GrantClientCredentials}, "scope": {p.OAuth.Scopes}})
		case refresh == "":
			err = &Failure{Code: FailSignInRefused, Err: errors.New(ErrorExpired)}
		default:
			t, r.trace, err = s.askToken(ctx, p, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
			if err == nil && t.Refresh == "" {
				// The old one stays good (RFC 6749, section 6)
				t.Refresh = refresh
			}
		}
		s.renewed(ctx, p, st, r, t, err)
	}()
	return r, nil
}

// renewed keeps the outcome of a renewal, in the store first.
func (s *Service) renewed(ctx context.Context, p Provider, st *oauthState, r *renewal, t oauthTokens, err error) {
	now := s.now()
	refused := ""
	var f *Failure
	if errors.As(err, &f) && f.Code == FailSignInRefused {
		refused = f.Err.Error()
	}
	unsaved := false
	if err == nil || refused != "" {
		kept, dbErr := s.keep(ctx, p, t, refused, now)
		switch {
		case dbErr != nil:
			s.log.Warn("lookup: a provider's sign-in was not stored, it is tried again", "provider", p.ID, "err", dbErr)
			unsaved = err == nil
		case !kept:
			// The settings or the sign-in changed meanwhile
			err, refused = &Failure{Code: FailSignInNeeded, Err: ErrSignInEnded}, ""
		}
	}
	if err != nil {
		s.log.Warn("lookup: the sign-in at a provider was not renewed", "provider", p.ID, "err", err)
	}
	s.oauthMu.Lock()
	st.renewal = nil
	switch {
	case err == nil:
		st.tok, st.unsaved, st.refused, st.lastErr, st.notBefore = t, unsaved, "", nil, time.Time{}
	case refused != "":
		st.refused, st.refusedAt, st.lastErr = refused, now, err
	default:
		st.notBefore, st.lastErr = now.Add(retryAfter), err
	}
	s.oauthMu.Unlock()
	r.err = err
	close(r.done)
	if errors.Is(err, ErrSignInEnded) {
		s.revokeLeftover(p, t)
	}
}

// keep stores the tokens of a renewal, or that it was refused. It reports
// false when the settings or the sign-in changed since it was asked for.
func (s *Service) keep(ctx context.Context, p Provider, t oauthTokens, refused string, now time.Time) (bool, error) {
	if refused != "" {
		return updated(s.db.Exec(ctx, `UPDATE lookup_provider_oauth SET error = ?, error_at = ? WHERE provider_id = ? AND revision = ?`,
			refused, store.TimeValue(now), p.ID, p.OAuth.Revision))
	}
	sealed, err := s.sealTokens(p, t)
	if err != nil {
		return false, err
	}
	return updated(s.db.Exec(ctx, `UPDATE lookup_provider_oauth SET tokens = ?, error = '', error_at = NULL WHERE provider_id = ? AND revision = ?`,
		sealed, p.ID, p.OAuth.Revision))
}

func updated(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// tokenClient is the client for a token address: through the same address
// check as the provider's other requests, and it follows no redirect,
// because the client's secret would go along.
func (s *Service) tokenClient(p Provider) *http.Client {
	p.TimeoutMS = int(tokenTimeout / time.Millisecond)
	c := *s.client(p)
	c.CheckRedirect = func(*http.Request, []*http.Request) error {
		return &Failure{Code: FailRedirect, Err: errors.New("lookup: a redirect of the token address")}
	}
	return &c
}

// tokenAnswer is what a token address answers.
type tokenAnswer struct {
	AccessToken  string          `json:"access_token"`
	TokenType    string          `json:"token_type"`
	RefreshToken string          `json:"refresh_token"`
	ExpiresIn    json.RawMessage `json:"expires_in"`
	Error        string          `json:"error"`
}

// lifetime reads expires_in, which some providers send as text.
func (a tokenAnswer) lifetime() int64 {
	n, err := strconv.ParseFloat(strings.Trim(string(a.ExpiresIn), `"`), 64)
	if err != nil || n <= 0 {
		return 0
	}
	return int64(min(n, 10*365*24*3600))
}

// errorCode is OAuth 2's error code when it reads as one, else "refused":
// what a provider wrote never reaches a page or the log as it is.
func (a tokenAnswer) errorCode() string {
	if a.Error == "" || len(a.Error) > 40 || strings.Trim(a.Error, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return "refused"
	}
	return a.Error
}

// askToken sends form to the token address with the client's proof. An
// answer that says no is a Failure with FailSignInRefused.
func (s *Service) askToken(ctx context.Context, p Provider, form url.Values) (oauthTokens, Trace, error) {
	tr := Trace{Method: http.MethodPost, URL: p.OAuth.TokenURL}
	start := time.Now()
	t, status, err := s.tokenRequest(ctx, p, form)
	tr.Status, tr.DurationMS, tr.Error = status, time.Since(start).Milliseconds(), FailureCode(err)
	return t, tr, err
}

func (s *Service) tokenRequest(ctx context.Context, p Provider, form url.Values) (oauthTokens, int, error) {
	if form.Get("scope") == "" {
		form.Del("scope")
	}
	code, raw, err := s.clientPost(ctx, p, p.OAuth.TokenURL, form)
	if err != nil {
		return oauthTokens{}, code, err
	}
	var a tokenAnswer
	readErr := json.Unmarshal(raw, &a)
	switch {
	case code == http.StatusBadRequest || code == http.StatusUnauthorized || code == http.StatusForbidden:
		switch a.Error {
		case "temporarily_unavailable", "server_error", "slow_down":
			return oauthTokens{}, code, &Failure{Code: FailStatus, Status: code}
		}
		return oauthTokens{}, code, &Failure{Code: FailSignInRefused, Err: errors.New(a.errorCode())}
	case code < 200 || code > 299:
		return oauthTokens{}, code, &Failure{Code: FailStatus, Status: code}
	case readErr == nil && a.AccessToken == "" && a.Error != "":
		// Some providers say no with 200
		return oauthTokens{}, code, &Failure{Code: FailSignInRefused, Err: errors.New(a.errorCode())}
	case readErr != nil || a.AccessToken == "" || !printable(a.AccessToken, "") || !printable(a.RefreshToken, ""),
		a.TokenType != "" && !strings.EqualFold(a.TokenType, "bearer"):
		return oauthTokens{}, code, &Failure{Code: FailAnswer, Err: errors.New("lookup: the token answer does not read")}
	}
	now := s.now().Unix()
	t := oauthTokens{Access: a.AccessToken, Refresh: a.RefreshToken, Obtained: now}
	if n := a.lifetime(); n > 0 {
		t.Expires = now + n
	}
	return t, code, nil
}

// clientPost sends form with the client's proof to the token address or to
// one on its host, and answers the status and the body.
func (s *Service) clientPost(ctx context.Context, p Provider, target string, form url.Values) (int, []byte, error) {
	secret := ""
	if p.SealedSecret != "" {
		plain, err := s.sealer.Open(p.SealedSecret)
		if err == nil {
			secret, err = openSecret(plain, Host(target))
		}
		if err != nil {
			return 0, nil, &Failure{Code: FailSecret, Err: err}
		}
	}
	basic := secret != "" && p.OAuth.ClientAuth == ClientAuthBasic
	if !basic {
		form.Set("client_id", p.OAuth.ClientID)
		if secret != "" {
			form.Set("client_secret", secret)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, &Failure{Code: FailUnreachable, Err: ErrOAuthURL}
	}
	req.Header.Set("User-Agent", "NeoPBX lookup")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic {
		// Each half is form-encoded first (RFC 6749, section 2.3.1)
		req.SetBasicAuth(url.QueryEscape(p.OAuth.ClientID), url.QueryEscape(secret))
	}
	res, err := s.tokenClient(p).Do(req)
	if err != nil {
		return 0, nil, classify(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxTokenAnswer+1))
	if err != nil {
		return res.StatusCode, nil, classify(err)
	}
	if len(raw) > maxTokenAnswer {
		return res.StatusCode, nil, &Failure{Code: FailTooLarge, Err: errors.New("lookup: the token answer is too large")}
	}
	return res.StatusCode, raw, nil
}

// StartSignIn stores a sign-in of the session at a provider and answers
// the provider's address the browser goes to. redirectURI is this server's
// own callback.
func (s *Service) StartSignIn(ctx context.Context, p Provider, sessionID int64, redirectURI string) (string, error) {
	if p.AuthKind != AuthOAuth2 || p.OAuth == nil || p.OAuth.Grant != GrantAuthorizationCode {
		return "", ErrNoSignIn
	}
	u, err := url.Parse(p.OAuth.AuthorizeURL)
	if err != nil {
		return "", ErrOAuthURL
	}
	state, verifier := oidc.RandomText(32), oidc.RandomText(48)
	sealed, err := s.tokenSealer.Seal(verifier)
	if err != nil {
		return "", err
	}
	now := s.now()
	if _, err := s.db.Exec(ctx, `INSERT INTO lookup_sign_ins (state_hash, provider_id, revision, session_id, verifier, redirect_uri,
		created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, auth.HashToken(state), p.ID, p.OAuth.Revision, sessionID, sealed,
		redirectURI, store.TimeValue(now), store.TimeValue(now.Add(SignInLifetime))); err != nil {
		return "", err
	}
	q := u.Query()
	for k, v := range map[string]string{"response_type": "code", "client_id": p.OAuth.ClientID, "redirect_uri": redirectURI,
		"state": state, "code_challenge": oidc.Challenge(verifier), "code_challenge_method": "S256"} {
		q.Set(k, v)
	}
	if p.OAuth.Scopes != "" {
		q.Set("scope", p.OAuth.Scopes)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// SignInAnswer is what the browser came back with.
type SignInAnswer struct {
	State string
	// Code is "" when the provider said no.
	Code string
	// Path is the path of this server the browser came back to.
	Path string
	// Issuers are the values of iss (RFC 9207), nil without one.
	Issuers []string
}

// FinishSignIn takes the provider's answer in the session that started the
// sign-in. An answer that is not from the provider the sign-in started at
// ends it before its code goes anywhere. Else it trades the code for tokens
// and keeps them; audit runs in the transaction that does. A sign-in that
// fails leaves the one before as it is.
func (s *Service) FinishSignIn(ctx context.Context, a SignInAnswer, sessionID int64, by string,
	audit func(*store.Tx, Provider) error) (Provider, error) {
	var id, revision int64
	var verifier, redirectURI string
	var expires httpx.Time
	hash := auth.HashToken(a.State)
	err := s.db.QueryRow(ctx, `SELECT provider_id, revision, verifier, redirect_uri, expires_at FROM lookup_sign_ins
		WHERE state_hash = ? AND session_id = ?`, hash, sessionID).Scan(&id, &revision, &verifier, &redirectURI, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, ErrSignInEnded
	}
	if err != nil {
		return Provider{}, err
	}
	// Of two answers with one state, one gets it
	if one, err := updated(s.db.Exec(ctx, `DELETE FROM lookup_sign_ins WHERE state_hash = ? AND session_id = ?`, hash, sessionID)); err != nil {
		return Provider{}, err
	} else if !one || !s.now().Before(expires.Time) {
		return Provider{}, ErrSignInEnded
	}
	p, err := Get(ctx, s.db, id)
	if errors.Is(err, ErrNotFound) || err == nil && (p.OAuth == nil || p.OAuth.Revision != revision) {
		return Provider{}, ErrSignInEnded
	}
	if err != nil {
		return Provider{}, err
	}
	if err := s.fromProvider(ctx, p, a, redirectURI); err != nil {
		return p, err
	}
	if a.Code == "" {
		return p, &Failure{Code: FailSignInRefused, Err: errors.New("access_denied")}
	}
	if verifier, err = s.tokenSealer.Open(verifier); err != nil {
		return p, err
	}
	t, _, err := s.askToken(ctx, p, url.Values{"grant_type": {GrantAuthorizationCode}, "code": {a.Code}, "redirect_uri": {redirectURI},
		"code_verifier": {verifier}})
	if err != nil {
		return p, err
	}
	sealed, err := s.sealTokens(p, t)
	if err != nil {
		return p, err
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		one, err := updated(tx.Exec(ctx, `UPDATE lookup_provider_oauth SET tokens = ?, signed_in_at = ?, signed_in_by = ?, error = '',
			error_at = NULL, revision = revision + 1 WHERE provider_id = ? AND revision = ?`,
			sealed, store.TimeValue(s.now()), by, p.ID, revision))
		if err != nil {
			return err
		}
		if !one {
			return ErrSignInEnded
		}
		return audit(tx, p)
	})
	if err != nil {
		s.revokeLeftover(p, t)
		return p, err
	}
	s.Invalidate()
	return p, nil
}

// fromProvider refuses an answer that is not from p: one that came to
// another address than the sign-in named, because every provider sends the
// browser to its own, or one that names another issuer (RFC 9207).
func (s *Service) fromProvider(ctx context.Context, p Provider, a SignInAnswer, redirectURI string) error {
	if a.Path == "" || !strings.HasSuffix(redirectURI, a.Path) {
		return ErrOtherProvider
	}
	if len(a.Issuers) > 1 {
		return ErrOtherProvider
	}
	if len(a.Issuers) == 0 {
		if p.OAuth.Issuer == "" {
			return nil
		}
		// One that says it always names itself has to
		if m, err := s.metadata(ctx, p); err == nil && m.NamesIssuer {
			return ErrOtherProvider
		}
		return nil
	}
	if p.OAuth.Issuer != "" {
		if a.Issuers[0] != p.OAuth.Issuer {
			return ErrOtherProvider
		}
		return nil
	}
	list, err := All(ctx, s.db)
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.ID != p.ID && x.OAuth != nil && x.OAuth.Issuer != "" && x.OAuth.Issuer == a.Issuers[0] {
			return ErrOtherProvider
		}
	}
	return nil
}

// LogSignIn writes why a sign-in failed into the server's log.
func (s *Service) LogSignIn(id int64, err error) {
	s.log.Warn("lookup: a sign-in at a provider failed", "provider", id, "err", err)
}

// RunSignIns renews the tokens of the providers that are on before they
// run out, so a call does not have to wait for one, and stores what the
// store did not take before. The server runs it as the job "lookup
// sign-ins".
func (s *Service) RunSignIns(ctx context.Context) {
	t := time.NewTicker(signInTick)
	defer t.Stop()
	for {
		s.keepSignedIn(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) keepSignedIn(ctx context.Context) {
	list, _, err := s.all(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("lookup: the providers' sign-ins", "err", err)
		}
		return
	}
	for _, p := range list {
		if !p.Enabled || p.AuthKind != AuthOAuth2 || p.OAuth == nil {
			continue
		}
		st, err := s.stateOf(ctx, p)
		if err != nil {
			continue
		}
		now := s.now()
		s.oauthMu.Lock()
		unsaved, tok := st.unsaved, st.tok
		s.oauthMu.Unlock()
		if unsaved {
			if _, err := s.keep(ctx, p, tok, "", now); err != nil {
				continue
			}
		}
		s.oauthMu.Lock()
		if st.tok == tok {
			st.unsaved = false
		}
		if !st.tok.alive(now) || st.tok.due(now) {
			_, _ = s.renew(p, st, now)
		}
		s.oauthMu.Unlock()
	}
}

// Housekeeping deletes the sign-ins the browser did not come back from.
func (s *Service) Housekeeping(h *housekeeping.Service) {
	h.Add(housekeeping.Rule{Name: "lookup provider sign-ins", Table: "lookup_sign_ins", Key: "state_hash", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return time.Millisecond }})
}

// SignInsWaiting are the names of the enabled providers whose lookups wait
// for an admin to sign in (OAuth.NeedsPerson), for Admin home.
func SignInsWaiting(ctx context.Context, q store.Querier) ([]string, error) {
	list, err := All(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range list {
		if p.Enabled && p.OAuth != nil && p.OAuth.NeedsPerson() {
			out = append(out, p.Name)
		}
	}
	return out, nil
}
