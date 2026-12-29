// Package signinsettings guards the settings that decide where a sign-in
// or a password reset goes and what its mails say: single sign-on
// providers, the directory connection, the mail relay (decision P148), the
// texts of sign-in mails (P148a), the certificate's host name, the apps'
// sign-in settings and a standby's backup target (P151, P151a), and who
// holds a system role (P151c).
//
// Every route that writes or tests one of them says so where it is
// registered (Changes, ChangesPart, Tests, and SessionOnly for the console
// address and the setting for tokens itself), and the router records it
// (kit.Route.SignInSetting). One piece of code here applies the rules to
// all of them (decision P151b): a signed-in administrator changes them
// after a step-up; an API token changes them only while the server setting
// "API tokens may change sign-in and mail server settings" is on, and the
// owners are mailed of every such change. The notice goes out before the
// change for what changes where mail goes (the relay, through the relay as
// it is), after it for the rest. A test of a connection is declared too; it
// changes nothing and sends the stored password only to the saved server.
// A test walks every route and fails for one that reaches these settings'
// stores without a declaration (signin_settings_routes_test.go).
package signinsettings

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The areas a token may be kept from.
const (
	AreaSingleSignOn = "single_sign_on"
	AreaDirectory    = "directory"
	AreaMail         = "mail_server"
	// AreaMailTexts are the texts of the mails of signing in (P148a).
	AreaMailTexts = "mail_texts"
	// AreaPublicHost is the certificate's host name, which the console
	// address and so every link in a sign-in mail follow when the console
	// has no address of its own (P151).
	AreaPublicHost = "public_host"
	// AreaAppSignIn are the phone and desktop apps' sign-in settings:
	// return addresses, team ID, bundle ID, package name, fingerprints.
	AreaAppSignIn = "app_sign_in"
	// AreaStandbyTarget is the backup target of a standby server with
	// automatic take-over, which it restores from (P151a).
	AreaStandbyTarget = "standby_target"
	// AreaRoles are the system roles: who holds them, and so the right to
	// change server settings, integrations and roles, and what a system
	// role holds (P151c). Changing them is told to the owners first.
	AreaRoles = "roles"
	// AreaSessionOnly are the settings only a signed-in person changes,
	// after a step-up, whatever the server setting for tokens says: the
	// console address, which every link of a sign-in mail follows, and
	// that server setting itself (P151c).
	AreaSessionOnly = "session_only"
)

// The kinds of declaration, as kit.Route records them.
const (
	KindChanges = "changes"
	KindPart    = "changes_part"
	KindTests   = "tests"
	// KindSessionOnly is a route of SessionOnly.
	KindSessionOnly = "session_only"
)

// Changes declares a route every request of which changes the area: the
// rules apply before the handler runs, and a token's change is told to the
// owners after it.
func Changes(d *kit.Deps, a *authn.Service, area string) kit.Middleware {
	return declare(d, a, area, KindChanges)
}

// ChangesPart declares a route that changes the area with some requests
// only. Its handler calls Change, or ChangeTellingFirst, once it knows the
// request does.
func ChangesPart(d *kit.Deps, a *authn.Service, area string) kit.Middleware {
	return declare(d, a, area, KindPart)
}

// Tests declares a route that tests the connection of the area's settings.
// It changes nothing, so neither the setting nor a step-up applies; the
// handler sends a stored password only to the saved server.
func Tests(area string) kit.Middleware {
	return declare(nil, nil, area, KindTests)
}

// SessionOnly declares a route that writes the settings of
// AreaSessionOnly: a browser session after a step-up only, never an API
// token or an app.
func SessionOnly(a *authn.Service) kit.Middleware {
	return declare(nil, a, AreaSessionOnly, KindSessionOnly)
}

func declare(d *kit.Deps, a *authn.Service, area, kind string) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return &declared{next: next, d: d, a: a, area: area, kind: kind}
	}
}

// declared is a declared route's handler.
type declared struct {
	next       http.Handler
	d          *kit.Deps
	a          *authn.Service
	area, kind string
}

// SignInSetting is what kit.Router records of the declaration.
func (h *declared) SignInSetting() (area, kind string) { return h.area, h.kind }

type changeKey struct{}

// change is a declared route's request: whether it changes the area and
// what the owners must be told after it.
type change struct {
	h        *declared
	answered bool
	tell     bool
	// stored: a transaction of the request was committed since the rules
	// were applied
	stored atomic.Bool
	// about is the account a change of a system role is about, for the
	// owners' notice (About)
	about int64
}

// About names the account the request's change of a system role is about,
// before ChangeRoles: the owners' notice names its address and what others
// changed about how one signs in as it during the last 30 days (decision
// P151e).
func About(r *http.Request, account int64) {
	if c, ok := r.Context().Value(changeKey{}).(*change); ok {
		c.about = account
	}
}

// mint makes proofs; only this package holds it (decision P151d)
var mint = signinproof.Minter()

// lost makes every proof of the check the zero value (LoseProofsForTest)
var lost atomic.Bool

// LoseProofsForTest makes every proof the check makes the zero value until
// the test ends: a route then passes its own rules and its writer refuses
// the write, which a test of the answers to such a refusal walks. It only
// takes proofs away, and panics outside a test binary.
func LoseProofsForTest(t interface{ Cleanup(func()) }) {
	if !testing.Testing() {
		panic("signinsettings: LoseProofsForTest outside a test")
	}
	lost.Store(true)
	t.Cleanup(func() { lost.Store(false) })
}

// ProofOf is the proof the stores of sign-in settings take, once the
// request passed the rules of its declared route: Changes before the
// handler, Change, ChangeTellingFirst or ChangeRoles in it, SessionOnly
// after the step-up. Before that, and on a route without the declaration,
// it is the zero value, which every such store refuses.
func ProofOf(r *http.Request) signinproof.Proof {
	c, ok := r.Context().Value(changeKey{}).(*change)
	if !ok || !c.answered || c.h.kind == KindTests || lost.Load() {
		return signinproof.Proof{}
	}
	return mint(c.h.area, 0)
}

// Own is the proof a person holds for a change of their own account's
// sign-in: a browser session or an app sign-in, never an API token and
// never "sign in as", after a step-up, or once the handler checked the
// account's current password itself (verified). It is good for that
// account alone.
func Own(r *http.Request, a *authn.Service, verified bool) signinproof.Proof {
	account, ok := authn.OwnAccount(r)
	if !ok {
		return signinproof.Proof{}
	}
	if (!verified && !a.SessionSteppedUp(r)) || lost.Load() {
		return signinproof.Proof{}
	}
	return mint(signinproof.AreaOwnAccount, account)
}

func (h *declared) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := &change{h: h}
	r = r.WithContext(context.WithValue(r.Context(), changeKey{}, c))
	switch h.kind {
	case KindTests:
		h.next.ServeHTTP(w, r)
		return
	case KindSessionOnly:
		h.a.RequireStepUp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Only a browser session after its step-up gets here
			c.answered = !byToken(r)
			h.next.ServeHTTP(w, r)
		})).ServeHTTP(w, r)
		return
	}
	if h.kind == KindChanges && !c.apply(w, r, nil) {
		return
	}
	rec := &status{ResponseWriter: w}
	// A change that began also ends, and is told, when the caller does not
	// wait for the answer
	own := store.OnCommit(context.WithoutCancel(r.Context()), func() { c.stored.Store(true) })
	h.next.ServeHTTP(rec, r.WithContext(own))
	// The change holds although the answer that follows it may have failed
	if c.tell && (rec.code >= 200 && rec.code < 300 || c.stored.Load()) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), noticeTimeout)
		defer cancel()
		notify(ctx, h.d, h.a, r, h.area)
	}
}

// Change applies the rules to a request of a route declared with
// ChangesPart that changes the area: the step-up of a session, the server
// setting for an API token, and the owners told after a token's change.
// It reports false when it answered the request. On a route without the
// declaration it refuses, so a handler never changes these settings
// unchecked.
func Change(w http.ResponseWriter, r *http.Request) bool {
	c, ok := r.Context().Value(changeKey{}).(*change)
	if !ok || c.h.kind != KindPart {
		routeutil.Internal(w, r, "sign-in settings", errors.New("the route changes a sign-in setting without declaring it"))
		return false
	}
	return c.apply(w, r, nil)
}

// ChangeTellingFirst is Change for what changes where mail goes: a
// token's change is told to the owners before it takes effect, through
// the mail settings as they are, or it does not happen (P151).
func ChangeTellingFirst(w http.ResponseWriter, r *http.Request, through pbxmail.Settings) bool {
	c, ok := r.Context().Value(changeKey{}).(*change)
	if !ok || c.h.kind != KindPart {
		routeutil.Internal(w, r, "sign-in settings", errors.New("the route changes a sign-in setting without declaring it"))
		return false
	}
	return c.apply(w, r, &through)
}

// OwnerCode is the code of a change only an owner makes (OwnerOnly).
const OwnerCode = "owner_only_setting"

// IsOwner reports whether the request is an owner's, also through a token of
// theirs. An admin signed in as an owner is one only when an owner too.
func IsOwner(r *http.Request) bool {
	g := authn.Grants(r)
	return g != nil && g.Owner
}

// OwnerOnly answers 403 owner_only_setting and reports false unless the request
// is an owner's. It guards what decides where a sign-in, a password link or a
// password goes: the mail server, the console address and the certificate's host
// name, a provider's addresses and the directory's connection; and how groups are
// read while one of them gives a system role. Everybody else who may see the
// settings still does. root on the server is the other way: neopbx-server reset-password
// signs an owner in again.
func OwnerOnly(w http.ResponseWriter, r *http.Request) bool {
	if IsOwner(r) {
		return true
	}
	routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+OwnerCode, OwnerCode)
	return false
}

// ChangeRoles is ChangeTellingFirst for a route of AreaRoles: a token's
// change of who holds a system role, or of what one holds, is told to the
// owners through the mail settings as they are, before it takes effect.
func ChangeRoles(w http.ResponseWriter, r *http.Request) bool {
	c, ok := r.Context().Value(changeKey{}).(*change)
	if !ok || c.h.kind != KindPart || c.h.area != AreaRoles {
		routeutil.Internal(w, r, "sign-in settings", errors.New("the route changes a system role without declaring it"))
		return false
	}
	var through pbxmail.Settings
	if byToken(r) && c.h.d.Mail != nil {
		set, err := c.h.d.Mail.Settings(r.Context())
		if err != nil {
			routeutil.Internal(w, r, "mail settings", err)
			return false
		}
		through = set
	}
	return c.apply(w, r, &through)
}

// apply is the one place the rules are applied.
func (c *change) apply(w http.ResponseWriter, r *http.Request, before *pbxmail.Settings) bool {
	if c.answered {
		return true
	}
	stepped := false
	c.h.a.StepUpForSessions(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stepped = true })).ServeHTTP(w, r)
	if !stepped || tokenRefused(w, r, c.h.a) {
		return false
	}
	if byToken(r) {
		if before == nil {
			c.tell = true
		} else if err := notifyNow(r.Context(), c.h.d, c.h.a, r, c.h.area, *before); err != nil {
			var why *noticeNotSent
			if !errors.As(err, &why) {
				routeutil.Internal(w, r, "notice", err)
				return false
			}
			// A known reason in the reader's language; the mail server's
			// own words only after it
			reason := kit.T(r, "server.mail.notice_reason_"+why.reason, nil)
			if why.detail != "" {
				reason += " (" + oneLine(why.detail) + ")"
			}
			sentence := "api_errors.relay_notice_not_sent"
			if c.h.area == AreaRoles {
				sentence = "api_errors.roles_notice_not_sent"
			}
			kit.FailCode(w, r, http.StatusConflict, kit.T(r, sentence, kit.Vars{"reason": reason}), "relay_notice_not_sent")
			return false
		}
	}
	// A session's change of a system role is not held back by mail; the
	// other owners are told with it whenever mail works (P151c)
	if !byToken(r) && c.h.area == AreaRoles {
		c.tell = true
	}
	c.stored.Store(false)
	c.answered = true
	return true
}

// oneLine is an error's text on one line and at most 300 characters, for
// a refusal.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 300 {
		s = string([]rune(s)[:300])
	}
	return s
}

// byToken reports whether the request is an API token's.
func byToken(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Token != nil
}

// tokenRefused answers 403 token_sign_in_settings_off and reports true
// for an API token's request while the server does not let tokens change
// these settings.
func tokenRefused(w http.ResponseWriter, r *http.Request, a *authn.Service) bool {
	if !byToken(r) {
		return false
	}
	set, err := a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return true
	}
	if set.TokensChangeSignIn {
		return false
	}
	routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_sign_in_settings_off", "token_sign_in_settings_off")
	return true
}

// noticeTimeout bounds queueing the owners' notices after a change.
const noticeTimeout = 30 * time.Second

// notify mails every active owner that an API token changed the area. The
// audit log has the change itself, with the token as its way in. Owners
// that could be read are told although others could not.
func notify(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string) {
	notices, unread := notices(ctx, d, a, r, area)
	if unread != nil {
		logging.Logf("api", "WARN: owners for the settings notice: %v", unread)
	}
	sender := securitymail.New(d)
	told := 0
	for _, n := range notices {
		queued, err := sender.Queue(ctx, d.Store, n)
		if err != nil {
			logging.Logf("api", "WARN: queue the settings notice: %v", err)
		}
		if queued {
			told++
		}
	}
	sender.Wake()
	// A session's change of a system role goes through without mail; the
	// event log then says that owners were not told (P151c)
	if p := authn.From(r); p != nil && p.Token == nil && area == AreaRoles && (told < len(notices) || unread != nil) {
		details := map[string]any{"area": area, "owners": len(notices), "told": told}
		if unread != nil {
			details["owners_unread"] = true
		}
		if err := auditlog.Write(ctx, d.Store, authn.Actor(r), auditlog.Entry{Action: "security.owners_not_told",
			TargetType: "server", Details: details}); err != nil {
			logging.Logf("api", "WARN: log the owners not told: %v", err)
		}
	}
}

// noticeNotSent is notifyNow's answer when the owners could not be told:
// reason is one of mail_off, no_owner_address and refused, and detail the
// mail server's answer for refused.
type noticeNotSent struct {
	reason, detail string
}

func (e *noticeNotSent) Error() string {
	if e.detail != "" {
		return "the owners' notice was not sent: " + e.reason + ": " + e.detail
	}
	return "the owners' notice was not sent: " + e.reason
}

// notifyNow mails every active owner with an address that an API token
// is changing the area, at once and through the mail settings given,
// before the change takes effect. A relay change by a token must reach
// the owners through the relay as it was (P151), so it fails with
// noticeNotSent when mail is off there, no owner has an address, or the
// mail server refuses one of the mails.
func notifyNow(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string, through pbxmail.Settings) error {
	if !through.Configured() {
		return &noticeNotSent{reason: "mail_off"}
	}
	notices, err := notices(ctx, d, a, r, area)
	if err != nil {
		return err
	}
	sender := securitymail.New(d)
	sent := 0
	for _, n := range notices {
		if to, err := mail.ParseAddress(n.Account.Email); err != nil || to.Address != n.Account.Email {
			continue
		}
		m, err := sender.Render(n)
		if err != nil {
			return err
		}
		if err := d.Mail.SendNow(ctx, through, m); err != nil {
			return &noticeNotSent{reason: "refused", detail: err.Error()}
		}
		sent++
	}
	if sent == 0 {
		return &noticeNotSent{reason: "no_owner_address"}
	}
	return nil
}

// notices are the settings notices for every active owner, for a token's
// request; for a session's change of a system role, for every other
// active owner (P151c). With an error the list holds those that could be
// read.
func notices(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string) ([]securitymail.Notice, error) {
	p := authn.From(r)
	if p == nil || d.Store == nil || (p.Token == nil && area != AreaRoles) {
		return nil, nil
	}
	owners, failed := activeOwners(ctx, d.Store, 0)
	// Links in mail come from the console address alone, never from the
	// request
	base := ""
	if set, err := a.Settings(ctx); err == nil {
		base = set.PublicURL
	}
	var about *securitymail.About
	if c, ok := r.Context().Value(changeKey{}).(*change); ok && c.about != 0 && area == AreaRoles {
		if acct, found, err := authn.GetAccount(ctx, d.Store, c.about); err == nil && found {
			if about, err = aboutAccount(ctx, d.Store, acct); err != nil {
				failed = errors.Join(failed, err)
			}
		}
	}
	var out []securitymail.Notice
	for _, id := range owners {
		if p.Token == nil && id == p.Account.ID {
			continue
		}
		owner, found, err := authn.GetAccount(ctx, d.Store, id)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if !found {
			continue
		}
		n := securitymail.Notice{Kind: securitymail.KindSettingsBySession, Account: owner,
			By: p.Account.Username, Method: area, BaseURL: base, At: a.Now(), About: about}
		if p.Token != nil {
			n.Kind, n.Name = securitymail.KindSettingsByToken, p.Token.Name
		}
		out = append(out, n)
	}
	return out, failed
}

// activeOwners are the ids of the active owners besides the account
// except. A read that breaks off answers those before it with its error.
func activeOwners(ctx context.Context, q store.Querier, except int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM accounts WHERE system_role = ? AND status = 'active' AND id <> ? ORDER BY id`, auth.RoleOwner, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var owners []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return owners, err
		}
		owners = append(owners, id)
	}
	return owners, rows.Err()
}

// status remembers the answer's status code.
type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *status) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *status) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// OwnChange is Own for a handler that changes its own account's sign-in.
// An account without a system role needs no proof. For one with a system
// role and no proof it answers 403 and reports false: step_up_required for
// a session or app sign-in that has not stepped up, not_while_impersonating
// for "sign in as", token_sign_in_settings_off for an API token.
func OwnChange(w http.ResponseWriter, r *http.Request, a *authn.Service, verified bool) (signinproof.Proof, bool) {
	proof := Own(r, a, verified)
	p := authn.From(r)
	if proof.Valid() || p == nil || p.Account.SystemRole == "" {
		return proof, true
	}
	routeutil.Refused(w, r)
	return proof, false
}

// aboutAccount is what the owners' notice says of the account a change of
// a system role is about: its name, address and sign-in source, and what
// other parties did to how one signs in as it (decision P151f).
func aboutAccount(ctx context.Context, q store.Querier, acct authn.Account) (*securitymail.About, error) {
	about := &securitymail.About{Username: acct.Username, Email: acct.Email, Source: acct.IdentitySource}
	if acct.IdentitySource == authn.SourceOIDC {
		about.Provider = lifecycle.ProviderName(ctx, q, acct.IdentityProviderID)
	}
	changes, err := lifecycle.SignInChanges(ctx, q, acct.ID)
	if err != nil {
		return nil, err
	}
	for _, ch := range changes {
		about.Changes = append(about.Changes, securitymail.Change{At: ch.At.Time, By: ch.By, Via: ch.Via, What: ch.What, Count: ch.Count})
	}
	return about, nil
}

// RoleByMapping tells the owners, in the transaction that gave it, that a
// directory's or provider's group mapping gave an account its first system
// role (decision P151f): the notice of a change of a system role, with the
// mapping as its cause. provider is the provider's name, "" for the
// directory. The caller wakes the mail queue after the commit.
func RoleByMapping(ctx context.Context, tx *store.Tx, d *kit.Deps, a *authn.Service, acct authn.Account, source, provider string) error {
	owners, err := activeOwners(ctx, tx, acct.ID)
	if err != nil {
		return err
	}
	if fresh, found, err := authn.GetAccount(ctx, tx, acct.ID); err == nil && found {
		acct = fresh
	}
	about, err := aboutAccount(ctx, tx, acct)
	if err != nil {
		return err
	}
	base := ""
	if set, err := a.Settings(ctx); err == nil {
		base = set.PublicURL
	}
	cause := provider
	if source == authn.SourceLDAP || cause == "" {
		cause = ""
	}
	sender := securitymail.New(d)
	for _, id := range owners {
		owner, found, err := authn.GetAccount(ctx, tx, id)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindRoleByMapping, Account: owner,
			Name: cause, Method: AreaRoles, BaseURL: base, At: a.Now(), About: about}); err != nil {
			return err
		}
	}
	return nil
}
