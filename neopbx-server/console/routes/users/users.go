// Package users holds the routes of accounts: list, create, read, change,
// disable, delete, system roles, password links, second factor, sessions
// and panel access of an account. Every route checks the permission's
// department scope (access.Grants) and, for a change, that the actor may
// manage the account (Grants.CanManage).
package users

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"net/http"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passwordlinks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	d.Router.Get("/api/users", h.list, d.RequirePermission("account.view"))
	d.Router.Post("/api/users", h.create, d.RequirePermission("account.create"))
	d.Router.Get("/api/users/export", h.export, d.RequirePermission("account.view"))
	d.Router.Post("/api/users/import", h.importAccounts, d.RequirePermission("account.create"), routeutil.ImportUpload())
	d.Router.Post("/api/users/email-confirmations", h.confirmEmails, d.RequirePermission("account.edit"), a.StepUpForSessions)
	d.Router.Get("/api/users/{id}", h.get, d.RequirePermission("account.view"))
	// Who holds a system role is a sign-in setting (P151c), and so is how
	// one signs in as such an account (P151d): the handlers call
	// signinsettings.ChangeRoles for an account with a system role
	roles := signinsettings.ChangesPart(d, a, signinsettings.AreaRoles)
	d.Router.Post("/api/users/bulk/update", h.bulkUpdate, d.RequireAuth, roles)
	d.Router.Patch("/api/users/{id}", h.update, d.RequirePermission("account.edit"), roles)
	d.Router.Delete("/api/users/{id}", h.remove, d.RequirePermission("account.delete"), roles)
	d.Router.Post("/api/users/{id}/disable", h.disable, d.RequirePermission("account.edit"), roles)
	d.Router.Post("/api/users/{id}/enable", h.enable, d.RequirePermission("account.edit"), roles)
	d.Router.Put("/api/users/{id}/system-role", h.systemRole, d.RequirePermission("role.assign"), roles)
	d.Router.Get("/api/users/{id}/sign-in-changes", h.signInChanges, d.RequirePermission("role.assign"))
	d.Router.Post("/api/users/{id}/password-link", h.passwordLink, d.RequirePermission("account.edit"), a.StepUpForSessions, roles)
	d.Router.Delete("/api/users/{id}/second-factor", h.removeFactor, d.RequirePermission("account.edit"), a.RequireStepUp, roles)
	d.Router.Get("/api/users/{id}/passkeys", h.passkeys, d.RequirePermission("account.edit"))
	d.Router.Delete("/api/users/{id}/passkeys/{passkey_id}", h.removePasskey, d.RequirePermission("account.edit"), a.RequireStepUp, roles)
	d.Router.Post("/api/users/{id}/directory-entry/release", h.releaseEntry, d.RequirePermission("account.edit"), a.RequireStepUp, roles)
	d.Router.Put("/api/users/{id}/sign-in-source", h.setSource, d.RequirePermission("account.edit"), a.StepUpForSessions, roles)
	d.Router.Put("/api/users/{id}/avatar", h.setPicture, d.RequirePermission("account.edit"),
		d.Limits.Picture.Middleware, kit.TakesUpload("*/*"))
	d.Router.Delete("/api/users/{id}/avatar", h.removePicture, d.RequirePermission("account.edit"))
	d.Router.Get("/api/sessions", h.allSessions, d.RequirePermission("account.sessions"))
	d.Router.Get("/api/users/{id}/sessions", h.sessions, d.RequirePermission("account.sessions"))
	d.Router.Delete("/api/users/{id}/sessions", h.endSessions, d.RequirePermission("account.sessions"), roles)
	d.Router.Delete("/api/users/{id}/sessions/{session_id}", h.endSession, d.RequirePermission("account.sessions"), roles)
	d.Router.Get("/api/users/{id}/panel-access", h.panelAccess, d.RequirePermission("role.view"))
	d.Router.Put("/api/users/{id}/panel-access", h.setPanelAccess, d.RequirePermission("role.edit"), roles)
	h.registerInvitations(d, a)
	h.registerPeople(d)
}

func notFound(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
}

// auditAccount writes an entry about an account for each of its
// departments (auditlog.WriteForAccount).
func auditAccount(r *http.Request, tx *store.Tx, account int64, entry auditlog.Entry) error {
	return auditlog.WriteForAccount(r.Context(), tx, authn.Actor(r), account, entry)
}

// target reads the account of the path that the permission reaches; it
// answers 404 for an account the actor may not see, so ids cannot be
// probed.
func (h *handlers) target(w http.ResponseWriter, r *http.Request, permission string) (authn.Account, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.account_not_found", "account_not_found")
	if !ok {
		return authn.Account{}, false
	}
	ctx := r.Context()
	a, found, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return authn.Account{}, false
	}
	if !found {
		notFound(w, r)
		return authn.Account{}, false
	}
	g := authn.Grants(r)
	see, err := routeutil.Reaches(ctx, h.d.Store, g, "account.view", id)
	if err != nil {
		routeutil.Internal(w, r, "scope", err)
		return authn.Account{}, false
	}
	if !see && id != g.AccountID {
		notFound(w, r)
		return authn.Account{}, false
	}
	return a, true
}

// manageable reads the account of the path and checks that the actor may
// use permission on it.
func (h *handlers) manageable(w http.ResponseWriter, r *http.Request, permission string) (authn.Account, bool) {
	a, ok := h.target(w, r, permission)
	if !ok {
		return a, false
	}
	tg, err := access.Load(r.Context(), h.d.Store, a.ID)
	if err != nil {
		routeutil.Internal(w, r, "grants", err)
		return a, false
	}
	if !authn.Grants(r).CanManage(tg, permission) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.cannot_manage_account", "permission_denied")
		return a, false
	}
	return a, true
}

// maySignIn checks that the actor may manage how the account signs in: for
// somebody who can open or set up a door that takes the right to set it up too (access.OpensDoorBeyond).
func (h *handlers) maySignIn(w http.ResponseWriter, r *http.Request, a authn.Account) bool {
	beyond, err := access.OpensDoorBeyond(r.Context(), h.d.Store, authn.Grants(r), a.ID)
	if err != nil {
		routeutil.Internal(w, r, "doors", err)
		return false
	}
	if beyond {
		opensDoor(w, r)
	}
	return !beyond
}

func opensDoor(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusForbidden, "api_errors.account_opens_door", "account_opens_door")
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	order, ok := accountOrder(r.URL.Query().Get("sort"))
	if !ok {
		routeutil.BadFilter(w, r, "sort")
		return
	}
	page := kit.Page[routeutil.User]{Limit: limit, Offset: offset}
	where, args, some := accountFilter(r)
	if !some {
		kit.OK(w, r, page)
		return
	}
	ctx := r.Context()
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM accounts a WHERE `+where, args...).Scan(&page.Total); err != nil {
		routeutil.Internal(w, r, "count", err)
		return
	}
	ids, err := h.accountIDs(ctx, `SELECT a.id FROM accounts a WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, limit, offset))
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	if page.Items, err = h.usersOf(r, ids); err != nil {
		routeutil.Internal(w, r, "view", err)
		return
	}
	kit.OK(w, r, page)
}

// accountOrder is the order of a sort value: a column, with "-" in front
// from the end; "" is by username. Accounts that never signed in come
// last either way.
func accountOrder(sort string) (string, bool) {
	name, down := strings.CutPrefix(sort, "-")
	dir := ""
	if down {
		dir = " DESC"
	}
	switch name {
	case "":
		return "a.username", !down
	case "username":
		return "a.username" + dir, true
	case "name":
		return "lower(a.first_name || ' ' || a.last_name)" + dir + ", a.username" + dir, true
	case "email":
		return "lower(a.email)" + dir + ", a.username" + dir, true
	case "last_sign_in":
		return "CASE WHEN a.last_sign_in_at IS NULL THEN 1 ELSE 0 END, a.last_sign_in_at" + dir + ", a.username", true
	case "created":
		return "a.created_at" + dir + ", a.id" + dir, true
	}
	return "", false
}

// accountFilter is the condition of the list's filters on accounts a for
// the caller: q, department_id and status. some is false when nothing can
// match, as for a department the caller may not see.
func accountFilter(r *http.Request) (where string, args []any, some bool) {
	scope := authn.Grants(r).Scope("account.view")
	q := r.URL.Query()
	conds := []string{"1=1"}
	if !scope.All {
		cond, a := scope.SQL("m.department_id")
		conds = append(conds, `a.id IN (SELECT m.account_id FROM memberships m WHERE `+cond+`)`)
		args = append(args, a...)
	}
	if dept := q.Get("department_id"); dept != "" {
		id, ok := routeutil.ParseID(dept)
		if !ok || !scope.Contains(id) {
			return "", nil, false
		}
		conds = append(conds, `a.id IN (SELECT account_id FROM memberships WHERE department_id = ?)`)
		args = append(args, id)
	}
	if s := q.Get("status"); s != "" {
		conds = append(conds, `a.status = ?`)
		args = append(args, s)
	}
	if text := strings.TrimSpace(q.Get("q")); text != "" {
		like := "%" + store.EscapeLike(strings.ToLower(text)) + "%"
		conds = append(conds, `(a.username LIKE ? ESCAPE '\' OR `+store.LowerFor("a.first_name || ' ' || a.last_name", text)+` LIKE ? ESCAPE '\' OR `+store.LowerFor("a.email", text)+` LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	return strings.Join(conds, " AND "), args, true
}

func (h *handlers) accountIDs(ctx context.Context, query string, args []any) ([]int64, error) {
	rows, err := h.d.Store.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// usersOf reads the accounts with the ids, in that order.
func (h *handlers) usersOf(r *http.Request, ids []int64) ([]routeutil.User, error) {
	if len(ids) == 0 {
		return []routeutil.User{}, nil
	}
	found, err := authn.GetAccounts(r.Context(), h.d.Store, ids)
	if err != nil {
		return nil, err
	}
	accounts := make([]authn.Account, 0, len(ids))
	for _, id := range ids {
		if a, ok := found[id]; ok {
			accounts = append(accounts, a)
		}
	}
	return routeutil.UsersOf(r.Context(), r, h.d.Store, accounts)
}

type createAnswer struct {
	User         routeutil.User `json:"user"`
	PasswordLink *linkAnswer    `json:"password_link"`
}

type linkAnswer struct {
	URL       string     `json:"url"`
	ExpiresAt httpx.Time `json:"expires_at"`
	// MailQueued says the link also went to the account's address.
	MailQueued bool `json:"mail_queued"`
}

// create adds an account to a department with a department role. Without
// a password the answer carries a password link for the person.
// accountFields are the fields of a new account.
type accountFields struct {
	Username     string `json:"username"`
	Email        string `json:"email"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Language     string `json:"language"`
	TimeZone     string `json:"time_zone"`
	DepartmentID string `json:"department_id"`
	Role         string `json:"role"`
	Password     string `json:"password"`
	// SendMail mails the password link to the new account; on unless
	// false.
	SendMail *bool `json:"send_mail"`
}

// newAccount is a new account that passed the checks of a create: the
// department and role the actor may give, and the password's hash.
type newAccount struct {
	publicURL string
	in        accountFields
	dept      int64
	role      string
	hash      string
}

// checkAccount checks a new account before anything is written: the
// department, account.create there, the role and the password. It answers
// the refusal itself.
func (h *handlers) checkAccount(w http.ResponseWriter, r *http.Request, in accountFields) (newAccount, bool) {
	ctx := r.Context()
	g := authn.Grants(r)
	dept, ok := routeutil.ParseID(in.DepartmentID)
	if !ok {
		if dept, _ = access.DefaultDepartment(ctx, h.d.Store); in.DepartmentID != "" || dept == 0 {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
			return newAccount{}, false
		}
		// Without a department the account goes to the default one, or to
		// the creator's only department where it may create accounts (#150)
		if scope := g.Scope("account.create"); !scope.Contains(dept) && len(scope.IDs) == 1 {
			dept = scope.IDs[0]
		}
	}
	if !g.HasIn("account.create", dept) {
		routeutil.Forbidden(w, r, "account.create")
		return newAccount{}, false
	}
	if _, found, err := access.GetDepartment(ctx, h.d.Store, dept); err != nil || !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return newAccount{}, false
	}
	role := in.Role
	if role == "" {
		role = auth.RoleUser
	}
	no, err := assignable(ctx, h.d.Store, g, role, dept)
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return newAccount{}, false
	}
	if no != nil {
		routeutil.Fail(w, r, no.Status, no.Key, no.Code)
		return newAccount{}, false
	}
	hash := ""
	if in.Password != "" {
		if err := auth.CheckNewPassword(in.Password); err != nil {
			key, code := "api_errors.password_too_short", "password_too_short"
			if err == auth.ErrPasswordTooLong {
				key, code = "api_errors.password_too_long", "password_too_long"
			}
			routeutil.Fail(w, r, http.StatusBadRequest, key, code)
			return newAccount{}, false
		}
		if !secroutes.PasswordAllowed(w, r, h.d.Store, in.Password, in.Username) {
			return newAccount{}, false
		}
		if hash, err = auth.HashPassword(in.Password); err != nil {
			routeutil.Internal(w, r, "hash", err)
			return newAccount{}, false
		}
	}
	account := newAccount{in: in, dept: dept, role: role, hash: hash}
	if hash == "" {
		if account.publicURL, ok = h.linkAddress(w, r, strings.TrimSpace(in.Email) != "", in.SendMail); !ok {
			return newAccount{}, false
		}
	}
	return account, true
}

// linkAddress is the console's address for the links in the mails to new
// accounts, "" when none is set. It answers the refusal itself when a mail
// would go out without one.
func (h *handlers) linkAddress(w http.ResponseWriter, r *http.Request, hasEmail bool, send *bool) (string, bool) {
	publicURL, missing, err := h.addressMissing(r.Context(), hasEmail, send)
	if err != nil {
		routeutil.Internal(w, r, "mail settings", err)
		return "", false
	}
	return publicURL, !missing || routeutil.RequireMailAddress(w, r, publicURL)
}

// addressMissing is the check of linkAddress: the console address, and
// whether links that would go out by mail need one that is not set.
func (h *handlers) addressMissing(ctx context.Context, hasEmail bool, send *bool) (publicURL string, missing bool, err error) {
	publicURL = h.a.MailURL(ctx)
	if publicURL != "" || !hasEmail || send != nil && !*send {
		return publicURL, false, nil
	}
	ready := false
	if h.d.Mail != nil {
		if _, ready, err = h.d.Mail.Ready(ctx, nil); err != nil {
			return "", false, err
		}
	}
	return "", ready || send != nil, nil
}

// insertAccount writes a checked account in the transaction: the account,
// its membership, without a password a one-time link (mailed unless the
// create said not to) and the audit entry.
func (h *handlers) insertAccount(r *http.Request, tx *store.Tx, n newAccount, sender *securitymail.Sender) (int64, *linkAnswer, error) {
	ctx := r.Context()
	now := h.a.Now()
	in := n.in
	// An address an admin gives a new account counts as confirmed, unless
	// another account has it as a confirmed one
	elsewhere, err := authn.ConfirmedElsewhere(ctx, tx, 0, in.Email)
	if err != nil {
		return 0, nil, err
	}
	// These routes make accounts without a system role and are not
	// declared: they hold no proof, and a write that needs one is refused
	var none signinproof.Proof
	id, err := authn.CreateAccount(ctx, tx, none, authn.NewAccount{Username: in.Username, PasswordHash: n.hash, EmailConfirmed: !elsewhere,
		Profile: authn.Profile{
			Email: strings.TrimSpace(in.Email), FirstName: in.FirstName, LastName: in.LastName, Language: in.Language, TimeZone: in.TimeZone,
		}}, now)
	if err != nil {
		return 0, nil, err
	}
	if err := access.SetMembership(ctx, tx, none, id, n.dept, n.role); err != nil {
		return 0, nil, err
	}
	var link *linkAnswer
	if n.hash == "" {
		token, end, err := passwordlinks.Create(ctx, tx, none, id, authn.Grants(r).AccountID, passwordlinks.MadeWithCreate, now)
		if err != nil {
			return 0, nil, err
		}
		link = &linkAnswer{URL: h.d.ConsoleURL(routeutil.BaseURL(r, n.publicURL), passwordlinks.Path+"#"+token), ExpiresAt: httpx.TimeOf(end)}
		if n.publicURL != "" && (in.SendMail == nil || *in.SendMail) {
			created, _, err := authn.GetAccount(ctx, tx, id)
			if err != nil {
				return 0, nil, err
			}
			if link.MailQueued, err = sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindWelcome, Account: created,
				BaseURL: n.publicURL, Link: link.URL, LinkExpires: end}); err != nil {
				return 0, nil, err
			}
		}
	}
	err = auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "account.created", TargetType: "account",
		TargetID: routeutil.IDText(id), DepartmentID: n.dept, Details: map[string]any{"username": authn.NormalizeUsername(in.Username), "role": n.role,
			"maker_set_sign_in": n.hash != ""}})
	return id, link, err
}

// userAnswer reads a new account back as the answer's user.
func (h *handlers) userAnswer(w http.ResponseWriter, r *http.Request, id int64) (routeutil.User, bool) {
	a, _, err := authn.GetAccount(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return routeutil.User{}, false
	}
	u, err := routeutil.UserOf(r.Context(), r, h.d.Store, a)
	if err != nil {
		routeutil.Internal(w, r, "view", err)
		return routeutil.User{}, false
	}
	return u, true
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in accountFields
	if !kit.Bind(w, r, &in) {
		return
	}
	n, ok := h.checkAccount(w, r, in)
	if !ok {
		return
	}
	var id int64
	var link *linkAnswer
	sender := securitymail.New(h.d)
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		id, link, err = h.insertAccount(r, tx, n, sender)
		return err
	})
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "create", err)
		return
	}
	sender.Wake()
	u, ok := h.userAnswer(w, r, id)
	if !ok {
		return
	}
	kit.Created(w, r, createAnswer{User: u, PasswordLink: link})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	a, ok := h.target(w, r, "account.view")
	if !ok {
		return
	}
	u, err := routeutil.UserOf(r.Context(), r, h.d.Store, a)
	if err != nil {
		routeutil.Internal(w, r, "view", err)
		return
	}
	kit.OK(w, r, u)
}

// update changes the profile fields that are sent. An address the admin
// sets counts as confirmed: the admin may manage the account and vouches
// for it. email_confirmed true confirms the address the account has,
// false takes the confirmation back. An address another local account
// has as a confirmed one is never confirmed twice: email_confirmed true
// is refused (409 email_confirmed_elsewhere), and an address the admin
// sets stays unconfirmed.
func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	var in struct {
		Email          *string `json:"email"`
		EmailConfirmed *bool   `json:"email_confirmed"`
		FirstName      *string `json:"first_name"`
		LastName       *string `json:"last_name"`
		Language       *string `json:"language"`
		TimeZone       *string `json:"time_zone"`
		Formats        *string `json:"formats"`
		Clock          *string `json:"clock"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !routeutil.Unchanged(w, r, a.UpdatedAt) {
		return
	}
	p := authn.ProfileOf(a)
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&p.Email, in.Email)
	set(&p.FirstName, in.FirstName)
	set(&p.LastName, in.LastName)
	set(&p.Language, in.Language)
	set(&p.TimeZone, in.TimeZone)
	set(&p.Formats, in.Formats)
	set(&p.Clock, in.Clock)
	confirmed := a.EmailConfirmed
	if p.Email != a.Email {
		confirmed = true
	}
	if in.EmailConfirmed != nil {
		confirmed = *in.EmailConfirmed
	}
	if confirmed && p.Email == "" {
		confirmed = false
	}
	if a.SystemRole != "" && p.Email != a.Email {
		// A new address of an account with a system role waits for its
		// holder's confirmation (P151f)
		confirmed = false
	}
	// A password reset goes to this address: for an account with a system
	// role it is a sign-in setting (P151d)
	// Its holder confirms the address of an account with a system role
	// from their own account page; nobody else does, a new address
	// included (P151f). Refused before the declaration, which tells the
	// owners of a change
	if a.SystemRole != "" && in.EmailConfirmed != nil && *in.EmailConfirmed && (p.Email != a.Email || !a.EmailConfirmed) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.email_confirmed_by_holder_only", "email_confirmed_by_holder_only")
		return
	}
	// A password reset goes to the address, and a provider's person with a
	// confirmed one may take the account
	if (p.Email != a.Email || confirmed && !a.EmailConfirmed) && !h.maySignIn(w, r, a) {
		return
	}
	if a.SystemRole != "" && (p.Email != a.Email || confirmed != a.EmailConfirmed) && !signinsettings.ChangeRoles(w, r) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(ctx, tx, r, "accounts", a.ID); err != nil {
			return err
		}
		if confirmed && (p.Email != a.Email || !a.EmailConfirmed) {
			elsewhere, err := authn.ConfirmedElsewhere(ctx, tx, a.ID, p.Email)
			if err != nil {
				return err
			}
			if elsewhere && in.EmailConfirmed != nil {
				return authn.ErrEmailConfirmedElsewhere
			}
			confirmed = !elsewhere
		}
		if err := authn.UpdateProfile(ctx, tx, a.ID, p, h.a.Now()); err != nil {
			return err
		}
		details := map[string]any{}
		if p.Email != a.Email || confirmed != a.EmailConfirmed {
			if err := authn.SetEmail(ctx, tx, signinsettings.ProofOf(r), a.ID, p.Email, confirmed, h.a.Now()); err != nil {
				return err
			}
			details["email_changed"] = p.Email != a.Email
			details["email_confirmed"] = confirmed
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.updated", TargetType: "account", TargetID: routeutil.IDText(a.ID),
			Details: details})
	})
	if errors.Is(err, authn.ErrEmailConfirmedElsewhere) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.email_confirmed_elsewhere", "email_confirmed_elsewhere")
		return
	}
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "update", err)
		return
	}
	h.answer(w, r, a.ID)
}

// answer answers with the account as it is now.
func (h *handlers) answer(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	a, _, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	u, err := routeutil.UserOf(ctx, r, h.d.Store, a)
	if err != nil {
		routeutil.Internal(w, r, "view", err)
		return
	}
	kit.OK(w, r, u)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.delete")
	if !ok || (a.SystemRole != "" && !signinsettings.ChangeRoles(w, r)) {
		return
	}
	ctx := r.Context()
	var handedOver calling.MoveEffect
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.deleted", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"username": a.Username}}); err != nil {
			return err
		}
		// The person's extension lets them go first, as an unassign does:
		// their devices, forwards and hot-desk PIN do not stay for the
		// next person
		if h.d.Calling != nil {
			x, effect, found, err := h.d.Calling.HandOverAccount(ctx, tx, a.ID)
			if err != nil {
				return err
			}
			if found {
				handedOver = effect
				if err := routeutil.AuditUnassigned(ctx, tx, authn.Actor(r), x, effect, "account_deleted"); err != nil {
					return err
				}
			}
		}
		return lifecycle.Delete(ctx, tx, signinsettings.ProofOf(r), a.ID)
	})
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "delete", err)
		return
	}
	if h.d.Calling != nil {
		h.d.Calling.DevicesRemoved(handedOver.Removed)
		h.d.Calling.Changed()
	}
	h.d.AccessChanged()
	// The installer's password file of a deleted account goes (#2536)
	firstowner.Forget(h.d.Store, h.d.DataDir(), authn.Actor(r), a.ID, a.Username)(ctx)
	kit.OK(w, r, nil)
}

func (h *handlers) disable(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok || (a.SystemRole != "" && !signinsettings.ChangeRoles(w, r)) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lifecycle.Disable(ctx, tx, signinsettings.ProofOf(r), a.ID, h.a.Now()); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.disabled", TargetType: "account", TargetID: routeutil.IDText(a.ID)})
	})
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "disable", err)
		return
	}
	// and of a disabled one (#2536)
	firstowner.Forget(h.d.Store, h.d.DataDir(), authn.Actor(r), a.ID, a.Username)(ctx)
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	h.d.AccessChanged()
	h.answer(w, r, a.ID)
}

func (h *handlers) enable(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok || (a.SystemRole != "" && !signinsettings.ChangeRoles(w, r)) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lifecycle.Enable(ctx, tx, signinsettings.ProofOf(r), a.ID, h.a.Now()); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.enabled", TargetType: "account", TargetID: routeutil.IDText(a.ID)})
	})
	if err != nil {
		routeutil.Internal(w, r, "enable", err)
		return
	}
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	h.d.AccessChanged()
	h.answer(w, r, a.ID)
}

// releaseEntry lets a disabled directory account's entry go, so the person
// whose entry is at that DN now (one whose entry moved there) signs in and
// takes it (identity.ReleaseEntry). A browser session with a step-up only.
func (h *handlers) releaseEntry(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	// Only the server's local command binds the account again, so letting
	// its entry go takes the right to administer accounts on the whole
	// server, not a department's (decision P151)
	if !authn.Grants(r).Scope("account.edit").All {
		routeutil.ForbiddenServer(w, r, "account.edit")
		return
	}
	if !h.maySignIn(w, r, a) {
		return
	}
	// How one signs in as an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	_, err := identity.ReleaseEntry(r.Context(), h.d.Store, signinsettings.ProofOf(r), a.Username, authn.Actor(r), h.a.Now())
	switch {
	case errors.Is(err, identity.ErrNotDirectoryAccount):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_directory_account", "not_directory_account")
		return
	case errors.Is(err, identity.ErrNotDisabled):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.directory_release_needs_disabled", "directory_release_needs_disabled")
		return
	case err != nil:
		routeutil.Internal(w, r, "release", err)
		return
	}
	h.answer(w, r, a.ID)
}

// systemRole gives or takes a system role. Only the owner may; the last
// owner keeps the owner role.
func (h *handlers) systemRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	a, ok := h.target(w, r, "account.view")
	if !ok {
		return
	}
	g := authn.Grants(r)
	if !g.CanAssignSystemRole() {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.only_owner_assigns", "permission_denied")
		return
	}
	ctx := r.Context()
	if in.Role != "" {
		info, found, err := access.FindRole(ctx, h.d.Store, in.Role)
		if err != nil {
			routeutil.Internal(w, r, "role", err)
			return
		}
		if !found || !info.System() {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.role_not_system", "role_invalid")
			return
		}
	}
	if in.Role == a.SystemRole {
		// Nothing to change: the account as it is
		h.answer(w, r, a.ID)
		return
	}
	signinsettings.About(r, a.ID)
	if !signinsettings.ChangeRoles(w, r) {
		return
	}
	var released []calling.Unassigned
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lifecycle.SetSystemRole(ctx, tx, signinsettings.ProofOf(r), a.ID, in.Role, h.a.Now()); err != nil {
			return err
		}
		if err := auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.system_role_changed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"from": a.SystemRole, "to": in.Role}}); err != nil {
			return err
		}
		// Without a system role the account belongs to its department's
		// company alone: an extension it held elsewhere stays there (#766)
		var err error
		released, err = routeutil.ReleaseOutsideCompany(r, h.d, tx, a.ID)
		return err
	})
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "system role", err)
		return
	}
	// A first system role ended the account's app sign-ins: Asterisk lets
	// their calling devices go
	if a.SystemRole == "" && in.Role != "" && h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	routeutil.Released(h.d, released)
	h.answer(w, r, a.ID)
}

// signInChanges answers GET /api/users/{id}/sign-in-changes: the account's
// address and sign-in source and what other parties did to how one signs
// in as it since it was made, which whoever gives it a system role sees
// first (decisions P151e, P151f). Only whoever may give a system role
// reads it.
func (h *handlers) signInChanges(w http.ResponseWriter, r *http.Request) {
	a, ok := h.target(w, r, "account.view")
	if !ok {
		return
	}
	if !authn.Grants(r).CanAssignSystemRole() {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.only_owner_assigns", "permission_denied")
		return
	}
	changes, err := lifecycle.SignInChanges(r.Context(), h.d.Store, a.ID)
	if err != nil {
		routeutil.Internal(w, r, "sign-in changes", err)
		return
	}
	out := signInChangesAnswer{Email: a.Email, EmailConfirmed: a.EmailConfirmed, EmailByHolder: a.EmailByHolder,
		Source: a.IdentitySource, Changes: changes}
	if a.IdentitySource == authn.SourceOIDC {
		out.Provider = lifecycle.ProviderName(r.Context(), h.d.Store, a.IdentityProviderID)
	}
	kit.OK(w, r, out)
}

type signInChangesAnswer struct {
	Email          string `json:"email"`
	EmailConfirmed bool   `json:"email_confirmed"`
	EmailByHolder  bool   `json:"email_confirmed_by_holder"`
	// Source is where the account signs in: local, ldap or oidc;
	// Provider the provider's name for oidc
	Source   string                   `json:"source"`
	Provider string                   `json:"provider"`
	Changes  []lifecycle.SignInChange `json:"changes"`
}

// passwordLink makes a new password link. With send_mail it also goes to
// the account's address; the answer says whether it was queued. Whoever
// holds the link sets the password and ends the person's sessions, so a
// browser session needs a step-up, as for an app invitation.
func (h *handlers) passwordLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SendMail bool `json:"send_mail"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	if !h.maySignIn(w, r, a) {
		return
	}
	if a.IdentitySource != authn.SourceLocal {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_local_account", "not_local_account")
		return
	}
	ctx := r.Context()
	publicURL := h.a.MailURL(ctx)
	if in.SendMail && !routeutil.RequireMailAddress(w, r, publicURL) {
		return
	}
	// A password link signs one in as the account: for an account with a
	// system role it is a sign-in setting (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	var out linkAnswer
	sender := securitymail.New(h.d)
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		token, end, err := passwordlinks.Create(ctx, tx, signinsettings.ProofOf(r), a.ID, authn.Grants(r).AccountID, passwordlinks.MadeWithEdit, h.a.Now())
		if err != nil {
			return err
		}
		out = linkAnswer{URL: h.d.ConsoleURL(routeutil.BaseURL(r, publicURL), passwordlinks.Path+"#"+token), ExpiresAt: httpx.TimeOf(end)}
		if in.SendMail {
			if out.MailQueued, err = sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindPasswordLink, Account: a,
				BaseURL: publicURL, Link: out.URL, LinkExpires: end}); err != nil {
				return err
			}
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.password_link_created", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"mailed": out.MailQueued}})
	})
	if err != nil {
		routeutil.Internal(w, r, "link", err)
		return
	}
	sender.Wake()
	kit.Created(w, r, out)
}

func (h *handlers) removeFactor(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok || !h.maySignIn(w, r, a) {
		return
	}
	ctx := r.Context()
	sender := securitymail.New(h.d)
	// How one signs in as an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	proof := signinsettings.ProofOf(r)
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = '', totp_secret = '', totp_pending_secret = '', recovery_codes = '', updated_at = ? WHERE id = ?`,
			store.TimeValue(h.a.Now()), a.ID); err != nil {
			return err
		}
		removed, err := passkeys.RemoveAll(ctx, tx, proof, a.ID)
		if err != nil {
			return err
		}
		if a.SecondFactor != "" {
			if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorRemoved, Account: a, Method: securitymail.MethodAdmin,
				BaseURL: h.a.MailURL(ctx), At: h.a.Now()}); err != nil {
				return err
			}
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.second_factor_removed", TargetType: "account", TargetID: routeutil.IDText(a.ID),
			Details: map[string]any{"passkeys_removed": removed}})
	})
	if err != nil {
		routeutil.Internal(w, r, "second factor", err)
		return
	}
	sender.Wake()
	h.answer(w, r, a.ID)
}

// SessionView is a session as the API lists it.
type SessionView struct {
	ID            string      `json:"id"`
	CreatedAt     httpx.Time  `json:"created_at"`
	LastSeenAt    httpx.Time  `json:"last_seen_at"`
	ExpiresAt     *httpx.Time `json:"expires_at"`
	Remember      bool        `json:"remember"`
	IP            string      `json:"ip"`
	UserAgent     string      `json:"user_agent"`
	Current       bool        `json:"current"`
	Impersonating *string     `json:"impersonating_id"`
}

// Sessions lists an account's sessions as the API shows them; current is
// the request's session id.
func Sessions(list []session.Session, current int64) []SessionView {
	out := []SessionView{}
	for _, s := range list {
		v := SessionView{ID: routeutil.IDText(s.ID), CreatedAt: httpx.TimeOf(s.CreatedAt), LastSeenAt: httpx.TimeOf(s.LastSeenAt),
			Remember: s.Remember, IP: s.IP, UserAgent: s.UserAgent, Current: s.ID == current}
		if s.ExpiresAt.Sub(s.CreatedAt) < 50*365*24*3600*1e9 {
			v.ExpiresAt = routeutil.TimeOrNil(s.ExpiresAt)
		}
		if s.Impersonating != 0 {
			id := routeutil.IDText(s.Impersonating)
			v.Impersonating = &id
		}
		out = append(out, v)
	}
	return out
}

// ActiveSessionView is a session listed across accounts, with who holds it
// and whether the caller may end it.
type ActiveSessionView struct {
	SessionView
	AccountID   string `json:"account_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	CanEnd      bool   `json:"can_end"`
}

// allSessions answers GET /api/sessions: the caller's own sessions and
// those of the active accounts it may view (account.view, as the user
// list) and whose sessions it may manage (CanManage for account.sessions).
// The database filters, counts and pages by both rules (access.ManageSQL);
// the accounts of the page are then checked once each with their grants,
// so a row the rules in the database let through by mistake still stays
// hidden.
func (h *handlers) allSessions(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	ctx := r.Context()
	p := authn.From(r)
	g := p.Grants
	var currentID int64
	if p.Session != nil {
		currentID = p.Session.ID
	}
	manage, manageArgs, err := g.ManageSQL(ctx, h.d.Store, "account.sessions", "a")
	if err != nil {
		routeutil.Internal(w, r, "scope", err)
		return
	}
	view := g.Scope("account.view")
	viewCond, viewArgs := "1=1", []any(nil)
	if !view.All {
		c, a := view.SQL("vm.department_id")
		viewCond, viewArgs = `EXISTS (SELECT 1 FROM memberships vm WHERE vm.account_id = a.id AND `+c+`)`, a
	}
	cond := `a.status = 'active' AND (a.id = ? OR (` + viewCond + ` AND ` + manage + `))`
	args := append(append([]any{g.AccountID}, viewArgs...), manageArgs...)
	list, total, err := h.a.Sessions().ListActive(ctx, cond, args, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "sessions", err)
		return
	}
	var ids []int64
	for _, s := range list {
		if !slices.Contains(ids, s.AccountID) {
			ids = append(ids, s.AccountID)
		}
	}
	accounts, err := authn.GetAccounts(ctx, h.d.Store, ids)
	if err != nil {
		routeutil.Internal(w, r, "account", err)
		return
	}
	grants, err := access.LoadMany(ctx, h.d.Store, ids)
	if err != nil {
		routeutil.Internal(w, r, "grants", err)
		return
	}
	allowed := map[int64]bool{}
	for _, id := range ids {
		a, found := accounts[id]
		tg, loaded := grants[id]
		if !found || !loaded || a.Status != "active" {
			continue
		}
		if id == g.AccountID {
			allowed[id] = true
			continue
		}
		// The same checks as the per-account list: the caller must see
		// the account and may manage its sessions.
		sees := view.All
		for d := range tg.Memberships() {
			sees = sees || view.Contains(d)
		}
		allowed[id] = sees && g.CanManage(tg, "account.sessions")
	}
	items := []ActiveSessionView{}
	for _, s := range list {
		if !allowed[s.AccountID] {
			total--
			continue
		}
		a := accounts[s.AccountID]
		v := Sessions([]session.Session{s}, currentID)[0]
		canEnd := s.AccountID != g.AccountID || (p.Session != nil && s.ID != currentID)
		items = append(items, ActiveSessionView{
			SessionView: v,
			AccountID:   routeutil.IDText(a.ID),
			Username:    a.Username,
			DisplayName: a.DisplayName(),
			CanEnd:      canEnd,
		})
	}
	kit.OK(w, r, kit.Page[ActiveSessionView]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) sessions(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.sessions")
	if !ok {
		return
	}
	list, err := h.a.Sessions().List(r.Context(), a.ID)
	if err != nil {
		routeutil.Internal(w, r, "sessions", err)
		return
	}
	kit.WholePage(w, r, Sessions(list, 0))
}

func (h *handlers) endSessions(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.sessions")
	if !ok {
		return
	}
	// The sign-ins of an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	proof := signinsettings.ProofOf(r)
	ctx := r.Context()
	var n, endedApps int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if endedApps, err = appsession.EndAccount(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		if n, err = h.a.Sessions().DeleteAccount(ctx, tx, proof, a.ID, 0); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.sessions_ended", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"sessions": n}})
	})
	if err != nil {
		routeutil.Internal(w, r, "end sessions", err)
		return
	}
	if endedApps > 0 && h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	kit.OK(w, r, struct {
		Ended int64 `json:"ended"`
	}{n})
}

func (h *handlers) endSession(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.sessions")
	if !ok {
		return
	}
	sid, ok := routeutil.ID(w, r, "session_id", "api_errors.session_not_found", "session_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	s, found, err := h.a.Sessions().Get(ctx, sid)
	if err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	if !found || s.AccountID != a.ID {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.session_not_found", "session_not_found")
		return
	}
	// The sign-ins of an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	proof := signinsettings.ProofOf(r)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = ?`, sid); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "session.ended", TargetType: "session",
			TargetID: routeutil.IDText(sid), Details: map[string]any{"account_id": routeutil.IDText(a.ID)}})
	})
	if err != nil {
		routeutil.Internal(w, r, "end session", err)
		return
	}
	kit.OK(w, r, nil)
}

// PanelAccess is the rows of one subject: section to level.
type PanelAccess struct {
	Sections map[string]access.Level `json:"sections"`
}

func (h *handlers) panelAccess(w http.ResponseWriter, r *http.Request) {
	a, ok := h.target(w, r, "account.view")
	if !ok {
		return
	}
	rows, err := access.PanelRows(r.Context(), h.d.Store, access.AccountSubject(a.ID))
	if err != nil {
		routeutil.Internal(w, r, "panel access", err)
		return
	}
	kit.OK(w, r, PanelAccess{Sections: rows})
}

func (h *handlers) setPanelAccess(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "role.edit")
	if !ok {
		return
	}
	var in struct {
		Sections map[string]string `json:"sections"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	// Panel access caps what a system role holds (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.SetPanelRows(ctx, tx, signinsettings.ProofOf(r), access.AccountSubject(a.ID), in.Sections); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.panel_access_changed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"sections": in.Sections}})
	})
	if errors.Is(err, access.ErrUnknownSection) || errors.Is(err, access.ErrUnknownLevel) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.panel_access_invalid", "panel_access_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "panel access", err)
		return
	}
	h.d.AccessChanged()
	rows, _ := access.PanelRows(ctx, h.d.Store, access.AccountSubject(a.ID))
	kit.OK(w, r, PanelAccess{Sections: rows})
}
