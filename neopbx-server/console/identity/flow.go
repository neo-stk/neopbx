package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The purposes of a sign-in through a provider.
const (
	PurposeSignIn    = "sign_in"
	PurposeAppSignIn = "app_sign_in"
	PurposeStepUp    = "step_up"
	// PurposeAppStepUp confirms an app session (phone or desktop app)
	// through the provider; the app's flow rides in ReturnTo.
	PurposeAppStepUp = "app_step_up"
)

// SignInLifetime is how long a sign-in waits for the provider's answer.
const SignInLifetime = 10 * time.Minute

// StepUpMaxAge is how recent the provider's sign-in must be for a
// step-up. The step-up asks the provider for a sign-in no older than this
// (max_age, with prompt=login), and the ID token's auth_time must lie
// inside it.
const StepUpMaxAge = 5 * time.Minute

// The refusals of a sign-in through a provider. Each is a code of the
// sign-in page (/login?error=<code>).
var (
	ErrProviderOff  = errors.New("provider_unavailable")
	ErrSignInEnded  = errors.New("sign_in_ended")
	ErrRefused      = errors.New("provider_refused")
	ErrUnusableName = errors.New("external_name_invalid")
	ErrNotYours     = errors.New("step_up_other_account")
	// ErrNotAgain: a step-up whose token says the person signed in at the
	// provider earlier than StepUpMaxAge ago, or does not say when.
	ErrNotAgain = errors.New("step_up_not_again")
	// ErrNoSignInTime: a step-up whose token says nothing of when the
	// person signed in (no auth_time): the provider confirmed, but the
	// server cannot tell how fresh it is. An administrator lets the
	// provider send auth_time (Microsoft Entra ID: an optional claim).
	ErrNoSignInTime = errors.New("step_up_no_sign_in_time")
	// ErrSessionEnded: the session a step-up was for ended (signed out,
	// timed out) before the provider answered.
	ErrSessionEnded = errors.New("step_up_session_ended")
)

// HTTPClient is the client for a provider: through ssrfguard with its
// allowed networks.
func HTTPClient(networks []string) *http.Client {
	nets, _ := ssrfguard.ParseNetworks(networks)
	return ssrfguard.Policy{Allowed: nets}.HTTPClient(10 * time.Second)
}

// OIDCConfig is the client's configuration of a provider, with the
// secret opened.
func (s *Service) OIDCConfig(p Provider) (oidc.Config, error) {
	secret := ""
	if p.SealedSecret != "" {
		var err error
		if secret, err = s.sealer.Open(p.SealedSecret); err != nil {
			return oidc.Config{}, err
		}
	}
	return oidc.Config{
		Issuer: p.IssuerURL, ClientID: p.ClientID, ClientSecret: secret, Scopes: strings.Fields(p.Scopes),
		AuthorizationURL: p.AuthorizationURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL,
		JWKSURL: p.JWKSURL, EndSessionURL: p.EndSessionURL,
	}, nil
}

// Client is the provider's client, from discovery kept for clientLife. A
// provider that did not answer is asked again after clientRetry.
func (s *Service) Client(ctx context.Context, p Provider) (*oidc.Client, error) {
	updated := p.UpdatedAt.Format(time.RFC3339Nano)
	if c, ok := s.cached(p.ID, updated); ok {
		return c.client, c.err
	}
	s.mu.Lock()
	reading := s.reading[p.ID]
	if reading == nil {
		reading = &sync.Mutex{}
		s.reading[p.ID] = reading
	}
	s.mu.Unlock()
	reading.Lock()
	defer reading.Unlock()
	if c, ok := s.cached(p.ID, updated); ok {
		return c.client, c.err
	}
	cfg, err := s.OIDCConfig(p)
	if err != nil {
		return nil, err
	}
	// The answer is for everybody, so a caller who hangs up does not end it
	client, err := oidc.New(context.WithoutCancel(ctx), cfg, HTTPClient(p.AllowedNetworks), s.now)
	s.mu.Lock()
	s.clients[p.ID] = cachedClient{updated: updated, client: client, err: err, at: s.now()}
	s.mu.Unlock()
	return client, err
}

// cached is the provider's client, or its failure, while it still counts.
func (s *Service) cached(id int64, updated string) (cachedClient, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.clients[id]
	life := clientLife
	if c.err != nil {
		life = clientRetry
	}
	return c, ok && c.updated == updated && s.now().Sub(c.at) < life
}

// StartRequest is the start of a sign-in.
type StartRequest struct {
	ProviderID int64
	Purpose    string
	// SessionID is the session a step-up is for.
	SessionID   int64
	ReturnTo    string
	RedirectURL string
	Remember    bool
}

// Start stores a sign-in and answers where the browser goes and the
// state its cookie keeps.
func (s *Service) Start(ctx context.Context, r StartRequest) (authURL, state string, err error) {
	p, found, err := GetProvider(ctx, s.db, r.ProviderID)
	if err != nil {
		return "", "", err
	}
	if !found || !p.Enabled {
		return "", "", ErrProviderOff
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		s.log("provider %d: %v", p.ID, err)
		return "", "", ErrProviderOff
	}
	state, nonce := oidc.RandomText(32), oidc.RandomText(32)
	verifier := ""
	if p.UsePKCE || r.Purpose == PurposeAppSignIn || r.Purpose == PurposeAppStepUp {
		verifier = oidc.RandomText(48)
	}
	now := s.now()
	var session any
	if r.SessionID > 0 {
		session = r.SessionID
	}
	sealedVerifier := ""
	if verifier != "" {
		if sealedVerifier, err = s.sealer.Seal(verifier); err != nil {
			return "", "", err
		}
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO oidc_sign_ins (state_hash, provider_id, nonce, verifier, purpose, session_id, return_to,
		redirect_uri, remember, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		auth.HashToken(state), p.ID, nonce, sealedVerifier, r.Purpose, session, r.ReturnTo, r.RedirectURL, flag(r.Remember),
		store.TimeValue(now), store.TimeValue(now.Add(SignInLifetime))); err != nil {
		return "", "", err
	}
	req := oidc.AuthRequest{RedirectURL: r.RedirectURL, State: state, Nonce: nonce, Verifier: verifier,
		Offline: p.RefreshCheckHours > 0 && (r.Purpose == PurposeSignIn || r.Purpose == PurposeAppSignIn)}
	switch r.Purpose {
	case PurposeStepUp, PurposeAppStepUp:
		// Both: a provider that honours prompt=login asks every time; one
		// that honours it only once per session (authentik) still asks
		// once its sign-in is older than max_age. max_age=0 is no use,
		// authentik takes it for no limit.
		req.MaxAge, req.Prompt = StepUpMaxAge, "login"
	case PurposeAppSignIn:
		// A new install gets a fresh sign-in at the provider, never a
		// silent answer from a session the browser already has.
		req.Prompt = "login"
	}
	return client.AuthURL(req), state, nil
}

// Finished is a sign-in the provider sent back.
type Finished struct {
	Purpose   string
	SessionID int64
	ReturnTo  string
	Remember  bool
	Provider  Provider
	Account   authn.Account
	Outcome   Outcome
	// Subject and Username are the provider's id and name of the person,
	// for the audit entry of a refused sign-in: an admin links an account
	// by hand with them (LinkAccount).
	Subject, Username string
	// SIDHash is the provider's session the sign-in came from (SIDHash),
	// "" when its ID token named none.
	SIDHash string
}

// pending is a stored sign-in.
type pending struct {
	providerID                                   int64
	nonce, verifier, purpose, returnTo, redirect string
	sessionID                                    sql.NullInt64
	remember                                     int
	expires                                      httpx.Time
}

// take reads and removes the sign-in of a state: of two callbacks with
// one state, one gets it.
func (s *Service) take(ctx context.Context, state string) (pending, error) {
	var p pending
	hash := auth.HashToken(state)
	err := s.db.QueryRow(ctx, `SELECT provider_id, nonce, verifier, purpose, session_id, return_to, redirect_uri, remember, expires_at
		FROM oidc_sign_ins WHERE state_hash = ?`, hash).Scan(&p.providerID, &p.nonce, &p.verifier, &p.purpose, &p.sessionID,
		&p.returnTo, &p.redirect, &p.remember, &p.expires)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrSignInEnded
	}
	if err != nil {
		return p, err
	}
	if s.taking != nil {
		s.taking()
	}
	res, err := s.db.Exec(ctx, `DELETE FROM oidc_sign_ins WHERE state_hash = ?`, hash)
	if err != nil {
		return p, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return p, ErrSignInEnded
	}
	if !s.now().Before(p.expires.Time) {
		// The purpose and the return address still count: a step-up
		// that took too long goes back to its page
		p.verifier = ""
		return p, ErrSignInEnded
	}
	if p.verifier != "" {
		if p.verifier, err = s.sealer.Open(p.verifier); err != nil {
			return p, err
		}
	}
	return p, nil
}

// Drop removes the sign-in of a state after the provider said no, and
// returns its purpose and return address when one was stored.
func (s *Service) Drop(ctx context.Context, state string) (Finished, bool) {
	st, err := s.take(ctx, state)
	if err != nil && st.purpose == "" {
		return Finished{}, false
	}
	return Finished{Purpose: st.purpose, SessionID: st.sessionID.Int64, ReturnTo: st.returnTo, Remember: st.remember == 1}, true
}

// Finish takes the provider's answer of a sign-in: the state the browser
// came back with, and the code. For a sign-in it finds, links or makes the
// account; for a step-up it checks the person is the session's account.
func (s *Service) Finish(ctx context.Context, state, code, ip string) (Finished, error) {
	st, err := s.take(ctx, state)
	f := Finished{Purpose: st.purpose, SessionID: st.sessionID.Int64, ReturnTo: st.returnTo, Remember: st.remember == 1}
	if err != nil {
		return f, err
	}
	p, found, err := GetProvider(ctx, s.db, st.providerID)
	if err != nil {
		return f, err
	}
	if !found || !p.Enabled {
		return f, ErrProviderOff
	}
	f.Provider = p
	client, err := s.Client(ctx, p)
	if err != nil {
		s.log("provider %d: %v", p.ID, err)
		return f, ErrProviderOff
	}
	x := oidc.ExchangeRequest{Code: code, Verifier: st.verifier, Nonce: st.nonce, RedirectURL: st.redirect}
	if st.purpose == PurposeStepUp || st.purpose == PurposeAppStepUp {
		x.MaxAge = StepUpMaxAge
	}
	id, err := client.Exchange(ctx, x)
	if err != nil {
		s.log("provider %d: %v", p.ID, err)
		if (st.purpose == PurposeStepUp || st.purpose == PurposeAppStepUp) && errors.Is(err, oidc.ErrNotSignedInAgain) {
			return f, fmt.Errorf("%w: %w", ErrNotAgain, err)
		}
		if st.purpose == PurposeStepUp && errors.Is(err, oidc.ErrNoAuthTime) {
			s.noteAuthTime(ctx, p.ID, false)
			return f, fmt.Errorf("%w: %w", ErrNoSignInTime, err)
		}
		if errors.Is(err, oidc.ErrToken) {
			return f, fmt.Errorf("%w: %w", ErrRefused, err)
		}
		return f, ErrProviderOff
	}
	if st.purpose != PurposeStepUp {
		s.noteAuthTime(ctx, p.ID, !id.AuthTime.IsZero())
	}
	person, err := personOf(p, id)
	if err != nil {
		return f, err
	}
	f.Subject, f.Username, f.SIDHash = person.ExternalID, person.Username, SIDHash(id.SessionID)
	if st.purpose == PurposeAppStepUp {
		// The person's account, if they have one: the app checks it is the
		// app session's own before it counts
		a, ok, err := findExternal(ctx, s.db, person)
		if err != nil {
			return f, err
		}
		if !ok {
			return f, ErrNotYours
		}
		f.Account = a
		return f, nil
	}
	if st.purpose == PurposeStepUp {
		a, ok, err := findExternal(ctx, s.db, person)
		if err != nil {
			return f, err
		}
		var owner int64
		err = s.db.QueryRow(ctx, `SELECT account_id FROM sessions WHERE id = ?`, f.SessionID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) {
			return f, ErrSessionEnded
		}
		if err != nil {
			return f, err
		}
		if !ok || owner != a.ID {
			return f, ErrNotYours
		}
		if err := SignedInAtProvider(ctx, s.db, a.ID, s.now()); err != nil {
			return f, err
		}
		if err := followSession(ctx, s.db, "sessions", f.SessionID, p.ID, f.SIDHash); err != nil {
			return f, err
		}
		f.Account = a
		return f, nil
	}
	if _, said := id.Claims[p.ClaimGroups]; said {
		s.noteGroups(ctx, p.ID)
	} else if person.GroupsMissing {
		if person.GroupsMissing, err = s.sendsGroups(ctx, p.ID); err != nil {
			return f, err
		}
	}
	via := auditlog.ViaSession
	if st.purpose == PurposeAppSignIn {
		via = auditlog.ViaApp
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockProvider(ctx, tx, p.ID, false); err != nil {
			return err
		}
		var err error
		f.Account, f.Outcome, err = Account(ctx, tx, signinproof.Server(signinproof.ProviderSignIn), person,
			Rules{Create: p.AutoProvision, LinkByEmail: p.LinkByEmail, Mapping: p.Mapping, Linked: s.linked, ProviderName: p.Name, Promoted: s.promoted, Moved: s.moved},
			auditlog.Actor{Via: via, IP: ip}, s.now())
		if err != nil {
			return err
		}
		return s.keepRefreshToken(ctx, tx, p, f.Account.ID, id.RefreshToken, s.now())
	})
	s.noteRefreshToken(ctx, p, id.RefreshToken != "")
	if err == nil {
		s.appsEnded(f.Outcome)
		meta := client.Metadata()
		s.takePicture(f.Account, person, p.AllowedNetworks, meta.Issuer, meta.AuthorizationEndpoint,
			meta.TokenEndpoint, meta.UserinfoEndpoint, meta.JWKSURI, meta.EndSessionEndpoint)
	}
	return f, err
}

// noteAuthTime keeps whether the last ID token of the provider carried
// auth_time, for its settings (Provider.AuthTimeClaim). A failure to note
// it is logged; it never stops a sign-in.
func (s *Service) noteAuthTime(ctx context.Context, providerID int64, sent bool) {
	v := AuthTimeMissing
	if sent {
		v = AuthTimeSent
	}
	if _, err := s.db.Exec(ctx, `UPDATE oidc_providers SET auth_time_claim = ? WHERE id = ? AND auth_time_claim <> ?`,
		v, providerID, v); err != nil {
		s.log("provider %d: noting auth_time: %v", providerID, err)
	}
}

// groupsKey is the server_config row that says a provider sends the groups
// claim, since its settings last changed what it is asked for.
func groupsKey(providerID int64) string { return "identity.groups_sent." + itoa(providerID) }

// noteGroups keeps that the provider sent the groups claim. A failure to note
// it is logged; it never stops a sign-in.
func (s *Service) noteGroups(ctx context.Context, providerID int64) {
	sent, err := s.sendsGroups(ctx, providerID)
	if err == nil && !sent {
		err = store.PutConfig(ctx, s.db, groupsKey(providerID), "1", s.now())
	}
	if err != nil {
		s.log("provider %d: noting the groups claim: %v", providerID, err)
	}
}

func (s *Service) sendsGroups(ctx context.Context, providerID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM server_config WHERE key = ?`, groupsKey(providerID)).Scan(&n)
	return n > 0, err
}

// personOf reads a person from the provider's claims.
func personOf(p Provider, id oidc.Identity) (Person, error) {
	c := id.Claims
	email := oidc.Text(c, p.ClaimEmail)
	// email_verified speaks of the email claim only: an address from
	// another claim is verified when it is that one
	verified := email != "" && oidc.EmailVerified(c) && strings.EqualFold(strings.TrimSpace(email), strings.TrimSpace(oidc.Text(c, "email")))
	name := strings.ToLower(strings.TrimSpace(oidc.Text(c, p.ClaimUsername)))
	if name == "" && verified {
		if at := strings.Index(email, "@"); at > 0 {
			name = strings.ToLower(email[:at])
		}
	}
	if name == "" {
		name = strings.ToLower(id.Subject)
	}
	if len(name) > 64 || name == "" {
		return Person{}, ErrUnusableName
	}
	groups := oidc.Texts(c, p.ClaimGroups)
	_, said := c[p.ClaimGroups]
	_, elsewhere := id.Elsewhere[p.ClaimGroups]
	picture := oidc.Text(c, "picture")
	return Person{
		Source: authn.SourceOIDC, ProviderID: p.ID, ExternalID: id.Subject, Username: name,
		Email: email, EmailVerified: verified, DisplayName: oidc.Text(c, p.ClaimName), Picture: picture,
		// Some providers send the claim in the userinfo answer only
		NoPicture: id.Userinfo && strings.TrimSpace(picture) == "",
		// A token that says nothing of groups means none, unless the signed
		// token itself says that there are too many for it
		GroupsUnknown: !said && elsewhere,
		GroupsMissing: !said && !elsewhere && (len(id.NotGranted) > 0 || !id.ScopeNamed),
		Matches: func(group string) bool {
			for _, g := range groups {
				if strings.EqualFold(strings.TrimSpace(g), strings.TrimSpace(group)) {
					return true
				}
			}
			return false
		},
	}, nil
}

// SignOutURL is the provider's sign-out address for a session that was
// signed in through it, "" when there is none or the provider does not
// sign out there.
func (s *Service) SignOutURL(ctx context.Context, providerID int64, returnTo string) string {
	p, found, err := GetProvider(ctx, s.db, providerID)
	if err != nil || !found || !p.Enabled || !p.SignOutAtProvider {
		return ""
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		return ""
	}
	return client.EndSessionURL(returnTo)
}
