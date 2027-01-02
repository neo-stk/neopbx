package passkeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// CeremonyLifetime is how long the browser has between asking for the
// options and sending the authenticator's answer.
const CeremonyLifetime = 5 * time.Minute

// What a ceremony is for. A ceremony started for one purpose is not taken
// for another.
const (
	// PurposeRegister adds a passkey to the account.
	PurposeRegister = "register"
	// PurposeSignIn signs in without a username or password.
	PurposeSignIn = "signin"
	// PurposeSecondFactor is the second step after the password.
	PurposeSecondFactor = "second"
	// PurposeConfirm confirms a signed-in person for a step-up.
	PurposeConfirm = "confirm"
)

// ErrCeremony is an answer that does not pass: a wrong origin or relying
// party, a challenge that is not the one handed out, a bad signature, a
// passkey of another account, user verification missing where it is
// required, a ceremony that is unknown, used, expired or bound to
// something else. The routes answer all of them the same and log the
// detail.
var ErrCeremony = errors.New("passkeys: the passkey's answer did not pass")

// ErrUnavailable is a console address passkeys cannot work at: an IP
// address, a page that is neither HTTPS nor on this machine, or a host
// other than the one of the configured console address. Browsers offer
// passkeys only on a secure page with a host name.
var ErrUnavailable = errors.New("passkeys: passkeys need a host name and HTTPS")

// RP is the relying party of a ceremony: the domain passkeys are bound to
// and the origin of the console page that runs it.
type RP struct {
	// ID is the host name passkeys are made for.
	ID string
	// Origin is scheme, host and port of the console page.
	Origin string
	// AppOrigins adds the verified app origins for a native assertion.
	AppOrigins []string
	// Name is what the browser shows as the site's name.
	Name string
}

// RelyingParty returns the relying party for a console page at origin
// (scheme://host[:port]). configured is the console's public address when
// one is set (NEOPBX_PUBLIC_URL or the saved setting): passkeys are then
// bound to its host, and a page at another host cannot use them. Without
// one they are bound to the host of the page itself. An IP address, and
// plain HTTP on any host but localhost, give ErrUnavailable.
func RelyingParty(origin, configured, name string) (RP, error) {
	page, err := url.Parse(origin)
	if err != nil || page.Host == "" || (page.Scheme != "https" && page.Scheme != "http") {
		return RP{}, ErrUnavailable
	}
	host := strings.ToLower(page.Hostname())
	if host == "" || net.ParseIP(host) != nil {
		return RP{}, ErrUnavailable
	}
	if page.Scheme == "http" && host != "localhost" && !strings.HasSuffix(host, ".localhost") {
		return RP{}, ErrUnavailable
	}
	if configured != "" {
		if c, err := url.Parse(configured); err == nil && c.Hostname() != "" && net.ParseIP(c.Hostname()) == nil {
			if want := strings.ToLower(c.Hostname()); want != host {
				return RP{}, fmt.Errorf("%w: passkeys are bound to %s", ErrUnavailable, want)
			}
		}
	}
	if name == "" {
		name = "NeoPBX"
	}
	return RP{ID: host, Origin: page.Scheme + "://" + strings.ToLower(page.Host), Name: name}, nil
}

func (rp RP) webauthn(uv protocol.UserVerificationRequirement) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID:          rp.ID,
		RPDisplayName: rp.Name,
		RPOrigins:     append([]string{rp.Origin}, rp.AppOrigins...),
		// The console never runs in a frame of another site
		RPAllowCrossOrigin:    false,
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementPreferred,
			UserVerification: uv,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: CeremonyLifetime, TimeoutUVD: CeremonyLifetime},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: CeremonyLifetime, TimeoutUVD: CeremonyLifetime},
		},
	})
}

// Ceremony is what waits between the options and the answer.
type Ceremony struct {
	Purpose string `json:"purpose"`
	// AccountID is the account; 0 for a sign-in without a username.
	AccountID int64                `json:"account_id"`
	RPID      string               `json:"rp_id"`
	Origin    string               `json:"origin"`
	Session   webauthn.SessionData `json:"session"`
}

// Account is the account a passkey is made for.
type Account struct {
	ID int64
	// Name is the username, DisplayName what the person is called; the
	// authenticator shows them in its list of passkeys.
	Name, DisplayName string
}

// user is an account as the WebAuthn library asks for it.
type user struct {
	handle      []byte
	name        string
	displayName string
	creds       []webauthn.Credential
}

func (u *user) WebAuthnID() []byte                         { return u.handle }
func (u *user) WebAuthnName() string                       { return u.name }
func (u *user) WebAuthnDisplayName() string                { return u.displayName }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// loadUser returns the account with the credentials made for rpID.
func (s *Store) loadUser(ctx context.Context, accountID int64, name, displayName, rpID string) (*user, error) {
	handle, err := s.handle(ctx, accountID)
	if err != nil {
		return nil, err
	}
	list, err := List(ctx, s.db, accountID)
	if err != nil {
		return nil, err
	}
	u := &user{handle: handle, name: name, displayName: displayName}
	if u.displayName == "" {
		u.displayName = name
	}
	for _, p := range list {
		if p.RPID == rpID {
			u.creds = append(u.creds, p.record)
		}
	}
	return u, nil
}

// BeginRegistration returns the options for navigator.credentials.create
// and the ceremony to keep. The account's passkeys are excluded, so one
// authenticator is not added twice.
func (s *Store) BeginRegistration(ctx context.Context, rp RP, acct Account) (*protocol.CredentialCreation, Ceremony, error) {
	n, err := Count(ctx, s.db, acct.ID)
	if err != nil {
		return nil, Ceremony{}, err
	}
	if n >= MaxPerAccount {
		return nil, Ceremony{}, ErrTooMany
	}
	w, err := rp.webauthn(protocol.VerificationPreferred)
	if err != nil {
		return nil, Ceremony{}, err
	}
	u, err := s.loadUser(ctx, acct.ID, acct.Name, acct.DisplayName, rp.ID)
	if err != nil {
		return nil, Ceremony{}, err
	}
	options, session, err := w.BeginRegistration(u,
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()),
	)
	if err != nil {
		return nil, Ceremony{}, err
	}
	return options, Ceremony{Purpose: PurposeRegister, AccountID: acct.ID, RPID: rp.ID, Origin: rp.Origin, Session: *session}, nil
}

// FinishRegistration checks the browser's answer to BeginRegistration. It
// returns the passkey to store with Add, under name.
func (s *Store) FinishRegistration(ctx context.Context, rp RP, c Ceremony, acct Account, name string, answer []byte) (NewPasskey, error) {
	name, err := CleanName(name)
	if err != nil {
		return NewPasskey{}, err
	}
	if err := c.matches(rp, PurposeRegister, acct.ID, s.now()); err != nil {
		return NewPasskey{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return NewPasskey{}, fmt.Errorf("%w: %v", ErrCeremony, err)
	}
	w, err := rp.webauthn(protocol.VerificationPreferred)
	if err != nil {
		return NewPasskey{}, err
	}
	u, err := s.loadUser(ctx, acct.ID, acct.Name, acct.DisplayName, rp.ID)
	if err != nil {
		return NewPasskey{}, err
	}
	cred, err := w.CreateCredential(u, c.Session, parsed)
	if err != nil {
		return NewPasskey{}, fmt.Errorf("%w: %v", ErrCeremony, err)
	}
	discoverable := true
	if props := parsed.ClientExtensionResults.CredProps; props != nil && props.RK != nil {
		discoverable = *props.RK
	}
	passwordless := discoverable && parsed.Response.AttestationObject.AuthData.Flags.HasUserVerified()
	return NewPasskey{AccountID: acct.ID, RPID: rp.ID, Name: name, Passwordless: passwordless, credential: cred}, nil
}

// BeginSignIn returns the options for navigator.credentials.get and the
// ceremony to keep. PurposeSignIn asks for any passkey of this site, whose
// authenticator names the account, with user verification required; the
// other purposes allow only the account's passkeys, user verification
// preferred.
func (s *Store) BeginSignIn(ctx context.Context, rp RP, purpose string, accountID int64) (*protocol.CredentialAssertion, Ceremony, error) {
	if purpose == PurposeSignIn {
		w, err := rp.webauthn(protocol.VerificationRequired)
		if err != nil {
			return nil, Ceremony{}, err
		}
		options, session, err := w.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
		if err != nil {
			return nil, Ceremony{}, err
		}
		return options, Ceremony{Purpose: purpose, RPID: rp.ID, Origin: rp.Origin, Session: *session}, nil
	}
	if accountID == 0 {
		return nil, Ceremony{}, fmt.Errorf("passkeys: a %s ceremony needs an account", purpose)
	}
	w, err := rp.webauthn(protocol.VerificationPreferred)
	if err != nil {
		return nil, Ceremony{}, err
	}
	u, err := s.loadUser(ctx, accountID, "", "", rp.ID)
	if err != nil {
		return nil, Ceremony{}, err
	}
	if len(u.creds) == 0 {
		return nil, Ceremony{}, ErrNotFound
	}
	options, session, err := w.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return nil, Ceremony{}, err
	}
	return options, Ceremony{Purpose: purpose, AccountID: accountID, RPID: rp.ID, Origin: rp.Origin, Session: *session}, nil
}

// Result is an answer that passed.
type Result struct {
	AccountID int64
	Passkey   Passkey
	// Verified says the authenticator verified the person (PIN,
	// biometrics), not only that someone touched it.
	Verified bool
}

// FinishSignIn checks the browser's answer to BeginSignIn: the origin,
// the relying party, the challenge, the signature with the stored public
// key, user verification where it was required, and a sign counter that
// went forward. A counter that went back says the passkey was copied: the
// answer is refused. On success the passkey's record and last use are
// stored.
func (s *Store) FinishSignIn(ctx context.Context, rp RP, c Ceremony, purpose string, accountID int64, answer []byte) (Result, error) {
	if err := c.matches(rp, purpose, accountID, s.now()); err != nil {
		return Result{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrCeremony, err)
	}
	stored, err := s.byCredentialID(ctx, parsed.RawID)
	if errors.Is(err, ErrNotFound) {
		return Result{}, fmt.Errorf("%w: unknown credential", ErrCeremony)
	}
	if err != nil {
		return Result{}, err
	}
	if stored.RPID != rp.ID {
		return Result{}, fmt.Errorf("%w: the passkey was made for %s", ErrCeremony, stored.RPID)
	}
	var cred *webauthn.Credential
	if purpose == PurposeSignIn {
		w, err := rp.webauthn(protocol.VerificationRequired)
		if err != nil {
			return Result{}, err
		}
		handler := func(rawID, handle []byte) (webauthn.User, error) {
			owner, err := s.accountOfHandle(ctx, handle)
			if err != nil {
				return nil, err
			}
			if owner == 0 || owner != stored.accountID {
				return nil, errors.New("the user handle is not the passkey's account")
			}
			return s.loadUser(ctx, owner, "", "", rp.ID)
		}
		_, cred, err = w.ValidatePasskeyLogin(handler, c.Session, parsed)
		if err != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrCeremony, err)
		}
	} else {
		if stored.accountID != accountID {
			return Result{}, fmt.Errorf("%w: the passkey is another account's", ErrCeremony)
		}
		w, err := rp.webauthn(protocol.VerificationPreferred)
		if err != nil {
			return Result{}, err
		}
		u, err := s.loadUser(ctx, accountID, "", "", rp.ID)
		if err != nil {
			return Result{}, err
		}
		if cred, err = w.ValidateLogin(u, c.Session, parsed); err != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrCeremony, err)
		}
	}
	if cred.Authenticator.CloneWarning {
		return Result{}, fmt.Errorf("%w: the sign counter went back, the passkey may be copied", ErrCeremony)
	}
	if err := s.used(ctx, stored, cred); err != nil {
		return Result{}, err
	}
	stored.record = *cred
	return Result{AccountID: stored.accountID, Passkey: *stored, Verified: parsed.Response.AuthenticatorData.Flags.HasUserVerified()}, nil
}

// matches checks that a kept ceremony is the one this answer belongs to.
func (c Ceremony) matches(rp RP, purpose string, accountID int64, now time.Time) error {
	switch {
	case c.Purpose == "" || c.Session.Challenge == "":
		return fmt.Errorf("%w: no ceremony was started", ErrCeremony)
	case c.Purpose != purpose:
		return fmt.Errorf("%w: the ceremony was started for %s", ErrCeremony, c.Purpose)
	case c.AccountID != accountID:
		return fmt.Errorf("%w: the ceremony was started for another account", ErrCeremony)
	case c.RPID != rp.ID || c.Origin != rp.Origin:
		return fmt.Errorf("%w: the ceremony was started at another address", ErrCeremony)
	case !c.Session.Expires.IsZero() && now.After(c.Session.Expires):
		return fmt.Errorf("%w: the ceremony expired", ErrCeremony)
	}
	return nil
}

// Keep stores a ceremony bound to binding ("session:12", "challenge:<hash>"
// or "") and returns the token the browser sends back with its answer.
func (s *Store) Keep(ctx context.Context, c Ceremony, binding string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	data, err := json.Marshal(c.Session)
	if err != nil {
		return "", err
	}
	var account any
	if c.AccountID != 0 {
		account = c.AccountID
	}
	now := s.now()
	_, err = s.db.Exec(ctx, `INSERT INTO passkey_ceremonies (token_hash, purpose, account_id, binding, rp_id, origin, data, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, hashToken(token), c.Purpose, account, binding, c.RPID, c.Origin, string(data),
		store.TimeValue(now), store.TimeValue(now.Add(CeremonyLifetime)))
	return token, err
}

// Take returns the ceremony of a token and removes it, whatever the
// answer turns out to be: a ceremony is checked once. A token that is
// unknown, expired or bound to something else gives ErrCeremony.
func (s *Store) Take(ctx context.Context, token, binding string) (Ceremony, error) {
	if len(token) != 64 {
		return Ceremony{}, fmt.Errorf("%w: no ceremony", ErrCeremony)
	}
	var (
		c        Ceremony
		id       int64
		account  sql.NullInt64
		bound    string
		data     string
		expires  httpx.Time
		hash     = hashToken(token)
		affected int64
	)
	err := s.db.QueryRow(ctx, `SELECT id, purpose, account_id, binding, rp_id, origin, data, expires_at FROM passkey_ceremonies WHERE token_hash = ?`,
		hash).Scan(&id, &c.Purpose, &account, &bound, &c.RPID, &c.Origin, &data, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Ceremony{}, fmt.Errorf("%w: unknown or used ceremony", ErrCeremony)
	}
	if err != nil {
		return Ceremony{}, err
	}
	if bound != binding {
		return Ceremony{}, fmt.Errorf("%w: the ceremony is bound to something else", ErrCeremony)
	}
	res, err := s.db.Exec(ctx, `DELETE FROM passkey_ceremonies WHERE id = ?`, id)
	if err != nil {
		return Ceremony{}, err
	}
	if affected, _ = res.RowsAffected(); affected != 1 {
		return Ceremony{}, fmt.Errorf("%w: the ceremony was used at the same moment", ErrCeremony)
	}
	if !s.now().Before(expires.Time) {
		return Ceremony{}, fmt.Errorf("%w: the ceremony expired", ErrCeremony)
	}
	if err := json.Unmarshal([]byte(data), &c.Session); err != nil {
		return Ceremony{}, err
	}
	c.AccountID = account.Int64
	return c, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
