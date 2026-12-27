// Package signin holds the routes of signing in and out: first-run setup,
// sign-in with password and second factor, sign-out, the session's state,
// step-up, password links and "sign in as".
package signin

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passwordlinks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	a.SetOnCodesLocked(h.codesLocked)
	login := d.Limits.Login.Middleware
	second := d.Limits.SecondFactor.Middleware
	d.Router.Get("/api/auth/state", h.setupState)
	d.Router.Post("/api/setup", h.setup, d.Limits.Setup.Middleware)
	d.Router.Post("/api/auth/login", h.login, login)
	d.Router.Post("/api/auth/login/second-factor", h.secondFactor, second)
	d.Router.Post("/api/auth/logout", h.logout)
	d.Router.Post("/api/auth/logout-everywhere", h.logoutEverywhere, d.RequireAuth, a.OwnSignIns, a.AppStepUp)
	d.Router.Get("/api/auth/verify", h.verify, d.RequireAuth)
	d.Router.Post("/api/auth/step-up", h.stepUp, d.RequireAuth, a.SessionOnly, second)
	d.Router.Post("/api/auth/step-up/passkey", h.stepUpPasskeyOptions, d.RequireAuth, a.SessionOnly, second)
	d.Router.Post("/api/auth/passkey/options", h.passkeyOptions, login)
	d.Router.Post("/api/auth/passkey", h.passkeySignIn, stepLimit(d.Limits.Login, d.Limits.SecondFactor))
	d.Router.Get("/api/auth/password-links/{token}", h.peekLink, login)
	d.Router.Post("/api/auth/password-links/{token}", h.useLink, login)
	d.Router.Get("/api/auth/email-confirmations/{token}", h.peekConfirmation, login)
	d.Router.Post("/api/auth/email-confirmations/{token}", h.confirm, login)
	d.Router.Post("/api/auth/invitation", h.peekInvitation, login)
	d.Router.Post("/api/auth/invitation/password", h.useInvitation, login)
	d.Router.Post("/api/auth/password-reset", h.requestReset, login)
	d.Router.Post("/api/impersonation/start", h.startImpersonation, d.RequirePermission("account.impersonate"), a.RequireStepUp)
	d.Router.Post("/api/impersonation/extend", h.extendImpersonation, d.RequireAuth)
	d.Router.Post("/api/impersonation/stop", h.stopImpersonation, d.RequireAuth)
}

// setupState is what the sign-in and setup pages need: whether the
// first-run setup may run, whether a session is signed in and whether it
// must set up a second factor before anything else, and the CSRF token
// they send with their writes.
type setupState struct {
	SetupPublicURL bool   `json:"setup_public_url,omitempty"`
	Needed         bool   `json:"setup_needed"`
	SignedIn       bool   `json:"signed_in"`
	MustEnrol      bool   `json:"must_enrol"`
	CSRFToken      string `json:"csrf_token"`
	// PasswordReset says the sign-in page may offer "Forgot password":
	// the server can send mail and has a console address.
	PasswordReset bool `json:"password_reset"`
	// PasskeySignIn says the sign-in page may offer a sign-in with a
	// passkey: the setting is on and passkeys work at this address.
	PasskeySignIn bool `json:"passkey_sign_in"`
	// SetupCodeRequired says the setup asks for the code the VM image
	// shows on its console (NEOPBX_SETUP_CODE_FILE).
	SetupCodeRequired bool `json:"setup_code_required"`
}

// setupNeeded reports whether the first-run setup may still run.
func setupNeeded(ctx context.Context, q store.Querier) (bool, error) {
	var done int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM first_run`).Scan(&done); err != nil {
		return false, err
	}
	if done > 0 {
		return false, nil
	}
	n, err := authn.CountAccounts(ctx, q)
	return n == 0, err
}

func (h *handlers) setupState(w http.ResponseWriter, r *http.Request) {
	needed, err := setupNeeded(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "setup state", err)
		return
	}
	p := authn.From(r)
	mustEnrol := p != nil && p.Session != nil && p.Session.MustEnrol && p.Impersonator == nil && p.Account.SecondFactor == ""
	reset := false
	if base, err := h.resetBase(r); err == nil && base != "" && h.d.Mail != nil {
		if _, ready, err := h.d.Mail.Ready(r.Context(), nil); err == nil {
			reset = ready
		}
	}
	passkey := false
	set, err := h.a.Settings(r.Context())
	if err != nil && needed {
		routeutil.Internal(w, r, "setup settings", err)
		return
	}
	if err == nil && set.PasskeySignIn {
		_, err := routeutil.PasskeyRP(r, set.PublicURL)
		passkey = err == nil
	}
	kit.OK(w, r, setupState{Needed: needed, SignedIn: p != nil, MustEnrol: mustEnrol, CSRFToken: kit.CSRFToken(r),
		SetupPublicURL: needed && set.PublicURL == "",
		PasswordReset:  reset, PasskeySignIn: passkey, SetupCodeRequired: h.setupCodeFile() != ""})
}

func (h *handlers) setupCodeFile() string {
	if h.d.Config == nil {
		return ""
	}
	return h.d.Config.SetupCodeFile
}

// normalSetupCode is a setup code as people type it: case, spaces and
// dashes do not count.
func normalSetupCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(strings.TrimSpace(s)))
}

// setupCodeOK checks the code of the setup against the file
// NEOPBX_SETUP_CODE_FILE names. Without the setting every code passes; a
// file that is missing, empty or does not read keeps the setup closed.
func (h *handlers) setupCodeOK(given string) bool {
	file := h.setupCodeFile()
	if file == "" {
		return true
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) > 256 {
		return false
	}
	want := normalSetupCode(string(data))
	got := normalSetupCode(given)
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

var errSetupDone = errors.New("setup done")

// setup is the first-run setup: while no account exists it makes the
// owner and names the default department. The row of first_run makes it
// work once even for two requests at the same moment.
func (h *handlers) setup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username       string `json:"username"`
		Password       string `json:"password"`
		Email          string `json:"email"`
		FirstName      string `json:"first_name"`
		LastName       string `json:"last_name"`
		Language       string `json:"language"`
		DepartmentName string `json:"department_name"`
		SetupCode      string `json:"setup_code"`
		PublicURL      string `json:"public_url"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	if needed, err := setupNeeded(ctx, h.d.Store); err != nil {
		routeutil.Internal(w, r, "setup state", err)
		return
	} else if !needed {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.setup_done", "setup_done")
		return
	}
	if !h.setupCodeOK(in.SetupCode) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.setup_code_wrong", "setup_code_wrong")
		return
	}
	publicURL, err := config.ParsePublicURL(in.PublicURL)
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.public_url_invalid", "public_url_invalid")
		return
	}
	if publicURL != "" {
		set, err := h.a.Settings(ctx)
		if err != nil {
			routeutil.Internal(w, r, "setup settings", err)
			return
		}
		if set.PublicURL != "" {
			publicURL = ""
		}
	}
	if !passwordOK(w, r, in.Password) || !secroutes.PasswordAllowed(w, r, h.d.Store, in.Password, in.Username) {
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		routeutil.Internal(w, r, "hash", err)
		return
	}
	now := h.a.Now()
	var id int64
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `INSERT INTO first_run (id, done_at) VALUES (1, ?) ON CONFLICT (id) DO NOTHING`, store.TimeValue(now))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errSetupDone
		}
		if n, err := authn.CountAccounts(ctx, tx); err != nil {
			return err
		} else if n > 0 {
			return errSetupDone
		}
		id, err = authn.CreateAccount(ctx, tx, signinproof.Server(signinproof.FirstRun), authn.NewAccount{
			Username: in.Username, SystemRole: auth.RoleOwner, PasswordHash: hash,
			Profile: authn.Profile{Email: strings.TrimSpace(in.Email), FirstName: in.FirstName, LastName: in.LastName, Language: in.Language},
		}, now)
		if err != nil {
			return err
		}
		dept, err := access.DefaultDepartment(ctx, tx)
		if err != nil {
			return err
		}
		if name := strings.TrimSpace(in.DepartmentName); name != "" {
			d, _, err := access.GetDepartment(ctx, tx, dept)
			if err != nil {
				return err
			}
			d.Name = name
			if in.Language != "" {
				d.Language = in.Language
			}
			if err := access.UpdateDepartment(ctx, tx, d); err != nil {
				return err
			}
		}
		if err := access.SetMembership(ctx, tx, signinproof.Server(signinproof.FirstRun), id, dept, auth.RoleUser); err != nil {
			return err
		}
		if publicURL != "" {
			if _, err := store.SwapConfigProved(ctx, tx, signinproof.Server(signinproof.FirstRun), authn.KeyPublicURL, "", publicURL, now); err != nil {
				return err
			}
		}
		actor := auditlog.Actor{ID: id, Name: authn.NormalizeUsername(in.Username), Via: auditlog.ViaSession, IP: kit.ClientIP(r)}
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "setup.completed", TargetType: "account", TargetID: routeutil.IDText(id)}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "account.created", TargetType: "account", TargetID: routeutil.IDText(id),
			DepartmentID: dept, Details: map[string]any{"system_role": auth.RoleOwner}})
	})
	if errors.Is(err, errSetupDone) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.setup_done", "setup_done")
		return
	}
	if err != nil {
		if AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "setup", err)
		return
	}
	if publicURL != "" {
		h.a.SettingsChanged()
	}
	a, _, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read the owner", err)
		return
	}
	if _, err := h.a.StartSession(w, r, a, false, false); err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	u, err := routeutil.UserOf(ctx, r, h.d.Store, a)
	if err != nil {
		routeutil.Internal(w, r, "view", err)
		return
	}
	kit.Created(w, r, struct {
		User routeutil.User `json:"user"`
	}{u})
}

// passwordOK checks the password rule and answers its refusal.
// PasswordOK checks a new password's length and answers 400 when it does
// not fit.
func PasswordOK(w http.ResponseWriter, r *http.Request, password string) bool {
	return passwordOK(w, r, password)
}

func passwordOK(w http.ResponseWriter, r *http.Request, password string) bool {
	switch auth.CheckNewPassword(password) {
	case auth.ErrPasswordTooShort:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.password_too_short", "password_too_short")
		return false
	case auth.ErrPasswordTooLong:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.password_too_long", "password_too_long")
		return false
	}
	return true
}

// AccountError answers the refusals of the account checks; false for any
// other error.
func AccountError(w http.ResponseWriter, r *http.Request, err error) bool {
	status, key, code, ok := AccountProblem(err)
	if ok {
		routeutil.Fail(w, r, status, key, code)
	}
	return ok
}

// AccountProblem is the status, text and code of a refusal of the account
// packages; ok is false for any other error.
func AccountProblem(err error) (status int, key, code string, ok bool) {
	m := map[error][2]string{
		authn.ErrUsername:             {"api_errors.username_invalid", "username_invalid"},
		authn.ErrUsernameTaken:        {"api_errors.username_taken", "username_taken"},
		authn.ErrEmail:                {"api_errors.email_invalid", "email_invalid"},
		authn.ErrName:                 {"api_errors.name_too_long", "name_too_long"},
		authn.ErrNameLink:             {"api_errors.name_has_link", "name_has_link"},
		authn.ErrLanguage:             {"api_errors.language_invalid", "language_invalid"},
		authn.ErrTimeZone:             {"api_errors.time_zone_invalid", "time_zone_invalid"},
		authn.ErrFormats:              {"api_errors.formats_invalid", "formats_invalid"},
		authn.ErrClock:                {"api_errors.clock_invalid", "clock_invalid"},
		access.ErrDepartmentName:      {"api_errors.department_name_invalid", "department_name_invalid"},
		access.ErrDepartmentNameTaken: {"api_errors.department_name_taken", "department_name_taken"},
		access.ErrOneDepartment:       {"api_errors.one_department", "one_department"},
		lifecycle.ErrLastOwner:        {"api_errors.last_owner", "last_owner"},
	}
	for e, v := range m {
		if errors.Is(err, e) {
			status = http.StatusBadRequest
			if e == authn.ErrUsernameTaken || e == access.ErrDepartmentNameTaken || e == lifecycle.ErrLastOwner || e == access.ErrOneDepartment {
				status = http.StatusConflict
			}
			return status, v[0], v[1], true
		}
	}
	return 0, "", "", false
}

// SignedInUser is the short form of the account a sign-in answers with.
type SignedInUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// loginResult is the answer of a sign-in step.
type loginResult struct {
	SecondFactorRequired bool          `json:"second_factor_required"`
	Challenge            string        `json:"challenge"`
	Methods              []string      `json:"methods"`
	MustEnrol            bool          `json:"must_enrol"`
	User                 *SignedInUser `json:"user"`
}

// signInError answers a refused sign-in.
func signInError(w http.ResponseWriter, r *http.Request, err error) {
	var locked *authn.LockedError
	switch {
	case errors.As(err, &locked):
		secs := int64(math.Ceil(locked.RetryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.FormatInt(secs, 10))
		switch {
		case locked.Address:
			routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.address_blocked", "address_blocked")
		case locked.Codes:
			routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.second_factor_locked", "second_factor_locked")
		default:
			routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.account_locked", "account_locked")
		}
	case errors.Is(err, authn.ErrCredentials):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.invalid_credentials", "invalid_credentials")
	case errors.Is(err, authn.ErrDisabled):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.account_disabled", "account_disabled")
	case errors.Is(err, authn.ErrChallenge):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.challenge_ended", "challenge_ended")
	case errors.Is(err, authn.ErrCode):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.code_invalid", "code_invalid")
	case errors.Is(err, authn.ErrNoAccount):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.no_account", "no_account")
	case errors.Is(err, authn.ErrCollision):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.account_signs_in_otherwise", "account_signs_in_otherwise")
	case errors.Is(err, authn.ErrDirectoryDown):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.directory_unavailable", "directory_unavailable")
	case errors.Is(err, authn.ErrProviderSignInNeeded):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.provider_sign_in_needed", "provider_sign_in_needed")
	default:
		routeutil.Internal(w, r, "sign-in", err)
	}
}

func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	out, err := h.a.SignIn(ctx, in.Username, in.Password, kit.ClientIP(r), in.Remember)
	if err != nil {
		var locked *authn.LockedError
		reason := "invalid_credentials"
		switch {
		case errors.As(err, &locked):
			reason = "locked"
		case errors.Is(err, authn.ErrDisabled):
			reason = "disabled"
		case errors.Is(err, authn.ErrNoAccount):
			reason = "no_account"
		case errors.Is(err, authn.ErrCollision):
			reason = "account_signs_in_otherwise"
		case errors.Is(err, authn.ErrDirectoryDown):
			reason = "directory_unavailable"
		}
		if reason != "invalid_credentials" || errors.Is(err, authn.ErrCredentials) {
			_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSession, IP: kit.ClientIP(r)}, auditlog.Entry{
				Action: "auth.sign_in_failed", TargetType: "account", Details: map[string]any{"username": authn.NormalizeUsername(in.Username), "reason": reason}})
		}
		signInError(w, r, err)
		return
	}
	if out.Challenge != "" {
		kit.OK(w, r, loginResult{SecondFactorRequired: true, Challenge: out.Challenge, Methods: append(out.Methods, "recovery_code")})
		return
	}
	h.finish(w, r, out.Account, in.Remember, out.MustEnrol, "password")
}

// finish starts the session of a sign-in and answers it. method is how
// the person signed in ("password", "totp", "recovery_code", "passkey").
func (h *handlers) finish(w http.ResponseWriter, r *http.Request, a authn.Account, remember, mustEnrol bool, method string) {
	ctx := r.Context()
	sess, err := h.a.StartSession(w, r, a, remember, mustEnrol)
	if err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{ID: a.ID, Name: a.Username, Via: auditlog.ViaSession, IP: kit.ClientIP(r)},
		auditlog.Entry{Action: "auth.signed_in", TargetType: "session", TargetID: routeutil.IDText(sess.ID),
			Details: map[string]any{"remember": remember, "second_factor": a.SecondFactor != "", "method": method}})
	securitymail.New(h.d).NoteBrowser(ctx, w, r, h.d.Store, a, a.LastSignInAt.IsZero(), kit.Secure(r), kit.ClientIP(r), h.a.MailURL(ctx), h.a.Now())
	kit.OK(w, r, loginResult{Methods: []string{}, MustEnrol: mustEnrol,
		User: &SignedInUser{ID: routeutil.IDText(a.ID), Username: a.Username, DisplayName: a.DisplayName()}})
}

func (h *handlers) secondFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	a, remember, err := h.a.AnswerChallenge(r.Context(), in.Challenge, in.Code, kit.ClientIP(r))
	if err != nil {
		signInError(w, r, err)
		return
	}
	h.finish(w, r, a, remember, false, "second_factor")
}

// signedOut is the answer of a sign-out: the provider's sign-out address
// when the session came through a provider that signs out there too, so
// the browser goes there next.
type signedOut struct {
	ProviderSignOutURL string `json:"provider_sign_out_url"`
}

func (h *handlers) logout(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	out := signedOut{}
	if p != nil && p.Session != nil {
		ctx := r.Context()
		out.ProviderSignOutURL = h.a.ProviderSignOut(r, p.Session.ID)
		if device, ok := h.a.OnEmergency(ctx, p); ok {
			// Signed out for everything but that call, whose page keeps the
			// cookie for it. The server ends the session after the call (#2598)
			if p.Session.EndingAt.IsZero() {
				if err := h.a.Sessions().SetEnding(ctx, p.Session.ID, device); err != nil {
					routeutil.Internal(w, r, "end the session", err)
					return
				}
				_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "auth.signed_out", TargetType: "session", TargetID: routeutil.IDText(p.Session.ID)})
			}
			kit.OK(w, r, out)
			return
		}
		if err := h.a.Sessions().Delete(ctx, signinproof.Server(signinproof.SignOut), p.Session.ID); err != nil {
			routeutil.Internal(w, r, "end the session", err)
			return
		}
		if p.Session.EndingAt.IsZero() {
			_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "auth.signed_out", TargetType: "session", TargetID: routeutil.IDText(p.Session.ID)})
		}
	}
	session.ClearCookie(w, kit.Secure(r))
	kit.OK(w, r, out)
}

func (h *handlers) logoutEverywhere(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	// Signing out one's own sign-ins needs no step-up
	proof, ok := signinsettings.OwnChange(w, r, h.a, true)
	if !ok {
		return
	}
	var n, endedApps int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if endedApps, err = appsession.EndAccount(ctx, tx, proof, p.Account.ID); err != nil {
			return err
		}
		if n, err = h.a.Sessions().DeleteAccount(ctx, tx, proof, p.Account.ID, 0); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "auth.signed_out_everywhere", TargetType: "account",
			TargetID: routeutil.IDText(p.Account.ID), Details: map[string]any{"sessions": n}})
	})
	if err != nil {
		routeutil.Internal(w, r, "end the sessions", err)
		return
	}
	if endedApps > 0 && h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	session.ClearCookie(w, kit.Secure(r))
	kit.OK(w, r, struct {
		Ended int64 `json:"ended"`
	}{n})
}

type verifyAnswer struct {
	LastActivityAt    httpx.Time  `json:"last_activity_at"`
	IdleTimeoutMS     int64       `json:"idle_timeout_ms"`
	WarnBeforeMS      int64       `json:"warn_before_ms"`
	MaxAgeMS          int64       `json:"max_age_ms"`
	AbsoluteExpiresAt *httpx.Time `json:"absolute_expires_at"`
	ServerNow         httpx.Time  `json:"server_now"`
}

// Policy is the session policy of a session as the console reads it.
func Policy(set authn.Settings, s *session.Session) (idleMS, maxAgeMS int64, end *httpx.Time) {
	idleMS = set.Session.Idle.Milliseconds()
	maxAgeMS = set.Session.MaxAge.Milliseconds()
	if s != nil && s.Remember {
		idleMS = 0
		maxAgeMS = set.Session.RememberMaxAge.Milliseconds()
	}
	if s != nil && maxAgeMS > 0 {
		e := httpx.TimeOf(s.ExpiresAt)
		end = &e
	}
	return idleMS, maxAgeMS, end
}

// verify answers the session's state, also while the session views the
// console as another account: the console's session guard keeps asking
// then. An API token has no session to answer for.
func (h *handlers) verify(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p.Session == nil {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_not_allowed", "token_not_allowed")
		return
	}
	set, err := h.a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	idle, maxAge, end := Policy(set, p.Session)
	last := p.Session.LastSeenAt
	if r.Header.Get(authn.HeaderBackground) != "1" {
		last = h.a.Now()
	}
	kit.OK(w, r, verifyAnswer{
		LastActivityAt: httpx.TimeOf(last), IdleTimeoutMS: idle, WarnBeforeMS: session.WarnBefore.Milliseconds(),
		MaxAgeMS: maxAge, AbsoluteExpiresAt: end, ServerNow: httpx.TimeOf(h.a.Now()),
	})
}

// stepUp proves the person again for a sensitive action: the password
// and, when the account has a second factor, a code of it or a passkey.
// A passkey whose authenticator verified the person proves both alone.
func (h *handlers) stepUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string        `json:"password"`
		Code     string        `json:"code"`
		Passkey  *passkeyProof `json:"passkey"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	ctx := r.Context()
	byPasskey, verified := false, false
	if in.Passkey != nil {
		ok, uv, err := h.checkStepUpPasskey(r, p, *in.Passkey)
		if err != nil {
			routeutil.Internal(w, r, "passkey", err)
			return
		}
		if !ok {
			h.a.RecordFailure(ctx, p.Account.Username, kit.ClientIP(r))
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_failed", "step_up_failed")
			return
		}
		// A directory account's passkey passes only while the directory
		// has its entry, as at sign-in
		if err := h.a.CheckDirectoryEntry(ctx, p.Account); err != nil {
			if !authn.EntryRefused(err) {
				routeutil.Internal(w, r, "passkey account", err)
				return
			}
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_failed", "step_up_failed")
			return
		}
		byPasskey, verified = true, uv
	}
	if !verified {
		var a authn.Account
		var err error
		if byPasskey {
			a, err = h.a.CheckPassword(ctx, p.Account.Username, in.Password, kit.ClientIP(r))
		} else {
			a, err = h.a.ConfirmCredentials(ctx, p.Account.Username, in.Password, in.Code, kit.ClientIP(r))
		}
		var locked *authn.LockedError
		if errors.As(err, &locked) {
			signInError(w, r, err)
			return
		}
		// The password must prove the session's own account: a directory
		// finds the entry by name, and that entry can be another account's
		if err != nil || a.ID != p.Account.ID {
			if err != nil && !refused(err) {
				routeutil.Internal(w, r, "step-up", err)
				return
			}
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_failed", "step_up_failed")
			return
		}
	}
	if err := h.a.Sessions().SetStepUp(ctx, p.Session.ID); err != nil {
		routeutil.Internal(w, r, "step-up", err)
		return
	}
	method := "password"
	if byPasskey {
		method = "passkey"
	}
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "auth.stepped_up", TargetType: "session", TargetID: routeutil.IDText(p.Session.ID),
		Details: map[string]any{"method": method}})
	kit.OK(w, r, struct {
		Until httpx.Time `json:"step_up_until"`
	}{httpx.TimeOf(h.a.Now().Add(authn.StepUpWindow))})
}

type linkInfo struct {
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	ExpiresAt   httpx.Time `json:"expires_at"`
	// PasswordPolicy are the rules the new password must meet.
	PasswordPolicy security.PasswordPolicy `json:"password_policy"`
}

// linkFor says whose password a link sets and which rules it must meet.
func (h *handlers) linkFor(ctx context.Context, a authn.Account, end httpx.Time) (linkInfo, error) {
	p, err := security.LoadPasswordPolicy(ctx, h.d.Store)
	return linkInfo{Username: a.Username, DisplayName: a.DisplayName(), ExpiresAt: end, PasswordPolicy: p}, err
}

func (h *handlers) peekLink(w http.ResponseWriter, r *http.Request) {
	id, end, err := passwordlinks.PeekEnd(r.Context(), h.d.Store, r.PathValue("token"), h.a.Now())
	if errors.Is(err, passwordlinks.ErrInvalid) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "link", err)
		return
	}
	a, found, err := authn.GetAccount(r.Context(), h.d.Store, id)
	if err != nil || !found || a.Status != access.StatusActive {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	info, err := h.linkFor(r.Context(), a, httpx.TimeOf(end))
	if err != nil {
		routeutil.Internal(w, r, "password rules", err)
		return
	}
	kit.OK(w, r, info)
}

func (h *handlers) useLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !kit.Bind(w, r, &in) || !passwordOK(w, r, in.Password) {
		return
	}
	// The password rules look at the account's name; a link that does not
	// read fails below as before.
	username := ""
	if id, _, err := passwordlinks.PeekEnd(r.Context(), h.d.Store, r.PathValue("token"), h.a.Now()); err == nil {
		if a, found, err := authn.GetAccount(r.Context(), h.d.Store, id); err == nil && found {
			username = a.Username
		}
	}
	if !secroutes.PasswordAllowed(w, r, h.d.Store, in.Password, username) {
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		routeutil.Internal(w, r, "hash", err)
		return
	}
	ctx := r.Context()
	now := h.a.Now()
	var a authn.Account
	sender := securitymail.New(h.d)
	forget := func(context.Context) {}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		id, err := passwordlinks.Use(ctx, tx, r.PathValue("token"), now)
		if err != nil {
			return err
		}
		var found bool
		if a, found, err = authn.GetAccount(ctx, tx, id); err != nil {
			return err
		}
		if !found || a.Status != access.StatusActive {
			return passwordlinks.ErrInvalid
		}
		if err := authn.SetPassword(ctx, tx, signinproof.Server(signinproof.PasswordLink), id, hash, now); err != nil {
			return err
		}
		if err := lifecycle.EndAccess(ctx, tx, signinproof.Server(signinproof.PasswordLink), id); err != nil {
			return err
		}
		actor := auditlog.Actor{ID: id, Name: a.Username, Via: auditlog.ViaSession, IP: kit.ClientIP(r)}
		forget = firstowner.Forget(h.d.Store, h.d.DataDir(), actor, id, a.Username)
		if a.PasswordHash != "" {
			if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindPasswordChanged, Account: a,
				Method: securitymail.PasswordByLink, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, actor,
			auditlog.Entry{Action: "account.password_set_by_link", TargetType: "account", TargetID: routeutil.IDText(id)})
	})
	if errors.Is(err, passwordlinks.ErrInvalid) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "use the link", err)
		return
	}
	forget(ctx)
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	sender.Wake()
	_ = h.a.ClearLockout(ctx, a.Username)
	kit.OK(w, r, nil)
}

// Impersonation lengths: a start lasts ImpersonationTime, one extension
// adds ImpersonationExtension.
const (
	ImpersonationTime      = 30 * time.Minute
	ImpersonationExtension = 15 * time.Minute
)

type impersonationState struct {
	Active        bool       `json:"active"`
	Username      string     `json:"username"`
	AdminUsername string     `json:"admin_username"`
	Reason        string     `json:"reason"`
	StartedAt     httpx.Time `json:"started_at"`
	ExpiresAt     httpx.Time `json:"expires_at"`
	CanExtend     bool       `json:"can_extend"`
}

func (h *handlers) startImpersonation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		Reason string `json:"reason"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > 200 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.reason_required", "reason_required")
		return
	}
	p := authn.From(r)
	ctx := r.Context()
	id, ok := routeutil.ParseID(in.UserID)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
		return
	}
	target, found, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
		return
	}
	tg, err := access.Load(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "grants", err)
		return
	}
	if !p.Grants.CanManage(tg, "account.impersonate") {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.impersonation_not_allowed", "permission_denied")
		return
	}
	if _, beyond, err := h.a.SignedInAs(ctx, p.Account.ID, id); err != nil {
		routeutil.Internal(w, r, "doors", err)
		return
	} else if beyond {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.account_opens_door", "account_opens_door")
		return
	}
	if target.Status != access.StatusActive {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.account_disabled_target", "account_disabled")
		return
	}
	end := h.a.Now().Add(ImpersonationTime)
	if err := h.a.Sessions().StartImpersonation(ctx, p.Session.ID, id, reason, end); err != nil {
		routeutil.Internal(w, r, "start", err)
		return
	}
	_ = auditlog.WriteForAccount(ctx, h.d.Store, authn.Actor(r), id, auditlog.Entry{Action: "impersonation.started", TargetType: "account",
		TargetID: routeutil.IDText(id), Details: map[string]any{"reason": reason, "username": target.Username}})
	kit.OK(w, r, impersonationState{Active: true, Username: target.Username, AdminUsername: p.Account.Username, Reason: reason,
		StartedAt: httpx.TimeOf(h.a.Now()), ExpiresAt: httpx.TimeOf(end), CanExtend: true})
}

// impersonating answers 409 when the session is not signed in as someone.
func impersonating(w http.ResponseWriter, r *http.Request) (*authn.Principal, bool) {
	p := authn.From(r)
	if p.Session == nil || p.Impersonator == nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.impersonation_ended", "impersonation_ended")
		return nil, false
	}
	return p, true
}

func (h *handlers) extendImpersonation(w http.ResponseWriter, r *http.Request) {
	p, ok := impersonating(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	end := p.Session.ImpersonateEnd.Add(ImpersonationExtension)
	done, err := h.a.Sessions().ExtendImpersonation(ctx, p.Session.ID, end)
	if err != nil {
		routeutil.Internal(w, r, "extend", err)
		return
	}
	if !done {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.impersonation_extended", "impersonation_extended")
		return
	}
	_ = auditlog.WriteForAccount(ctx, h.d.Store, authn.Actor(r), p.Account.ID, auditlog.Entry{Action: "impersonation.extended", TargetType: "account",
		TargetID: routeutil.IDText(p.Account.ID)})
	kit.OK(w, r, impersonationState{Active: true, Username: p.Account.Username, AdminUsername: p.Impersonator.Username,
		Reason: p.Session.ImpersonateReason, StartedAt: httpx.TimeOf(p.Session.ImpersonateStart), ExpiresAt: httpx.TimeOf(end)})
}

func (h *handlers) stopImpersonation(w http.ResponseWriter, r *http.Request) {
	p, ok := impersonating(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := h.a.Sessions().StopImpersonation(ctx, p.Session.ID); err != nil {
		routeutil.Internal(w, r, "stop", err)
		return
	}
	_ = auditlog.WriteForAccount(ctx, h.d.Store, authn.Actor(r), p.Account.ID, auditlog.Entry{Action: "impersonation.stopped", TargetType: "account",
		TargetID: routeutil.IDText(p.Account.ID)})
	kit.OK(w, r, nil)
}
