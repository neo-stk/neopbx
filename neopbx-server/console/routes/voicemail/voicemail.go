// Package voicemail holds the routes of voicemail: boxes, messages,
// greetings and the settings. docs/voicemail.md describes the model.
//
// A person's own box, and the shared boxes their extension is a member
// of, need no permission: they listen to, mark, move, forward and delete
// the messages there. The owner of a box also changes its settings,
// greetings and PIN. voicemail.view reaches the boxes of the departments
// it holds for listening; voicemail.edit changes boxes and greetings of
// others and makes shared boxes. A box the account does not reach
// answers 404.
package voicemail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	vm "github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// The permissions of the group.
const (
	PermView = "voicemail.view"
	PermEdit = "voicemail.edit"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
	s *vm.Service
	// backups keeps the targets of the archive.
	backups *backup.Service
	// listened is who has an entry of a listen
	listened routeutil.Listens
}

// Register adds the group's routes and gives the service what it needs of
// the console: the mails, the audit log and the housekeeping job.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Voicemail == nil || d.Store == nil {
		return
	}
	h := &handlers{d: d, a: a, s: d.Voicemail}
	if d.Bus != nil {
		h.s.SetBus(d.Bus)
	}
	h.s.SetAudit(func(ctx context.Context, q store.Querier, action string, b vm.Box, details map[string]any) error {
		return auditlog.Write(ctx, q, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetType: "voicemail_box",
			TargetID: routeutil.IDText(b.ID), DepartmentID: b.DepartmentID, Details: details})
	})
	if d.Mail != nil {
		h.s.SetMailer(&vm.MailSender{Mail: d.Mail, I18n: d.I18n, DefaultLanguage: d.DefaultLanguage, BaseURL: h.publicURL})
		d.Mail.SetAttachmentSource(vm.MailSource, h.s.MailAttachment)
	}
	h.backups = backup.NewService(backup.Options{Env: backup.Env{Config: d.Config, Store: d.Store, Version: d.Version}, Sealer: a.Sealer()})
	h.s.SetArchive(copies.Targets{Target: h.backups.CopyTarget, ServerID: func(ctx context.Context) (string, error) { return bridges.ServerID(ctx, d.Store) },
		DataDir: d.Config.DataDir, Secret: d.Secret})
	if d.Jobs != nil {
		d.Job("voicemail housekeeping", h.housekeeping)
	}
	auth := d.RequireAuth
	// The messages are the person's own: closed while an admin is signed in as them.
	theirs := a.NotSignedInAs
	d.Router.Get("/api/voicemail/my-boxes", h.myBoxes, auth)
	d.Router.Get("/api/voicemail/forward-targets", h.forwardTargets, auth)
	d.Router.Get("/api/voicemail/boxes", h.listBoxes, d.RequirePermission(PermView))
	d.Router.Post("/api/voicemail/boxes", h.createBox, d.RequirePermission(PermEdit))
	d.Router.Get("/api/voicemail/boxes/{id}", h.getBox, auth)
	d.Router.Patch("/api/voicemail/boxes/{id}", h.updateBox, auth)
	d.Router.Delete("/api/voicemail/boxes/{id}", h.deleteBox, d.RequirePermission(PermEdit), theirs)
	d.Router.Put("/api/voicemail/boxes/{id}/pin", h.setPIN, auth)
	d.Router.Post("/api/voicemail/boxes/{id}/unlock", h.unlock, auth)
	d.Router.Get("/api/voicemail/boxes/{id}/messages", h.listMessages, auth, theirs)
	d.Router.Get("/api/voicemail/boxes/{id}/greetings", h.listGreetings, auth)
	d.Router.Put("/api/voicemail/boxes/{id}/greetings/{kind}", h.uploadGreeting, auth, kit.Upload(media.MaxUploadBytes+1<<20))
	d.Router.Delete("/api/voicemail/boxes/{id}/greetings/{kind}", h.deleteGreeting, auth)
	d.Router.Get("/api/voicemail/boxes/{id}/greetings/{kind}/audio", h.greetingAudio, auth)
	d.Router.Post("/api/voicemail/boxes/{id}/greetings/{kind}/record", h.recordGreeting, auth, routeutil.NoCallsAs)
	d.Router.Get("/api/voicemail/messages/{id}", h.getMessage, auth, theirs)
	d.Router.Patch("/api/voicemail/messages/{id}", h.updateMessage, auth, theirs)
	d.Router.Delete("/api/voicemail/messages/{id}", h.deleteMessage, auth, theirs)
	d.Router.Get("/api/voicemail/messages/{id}/audio", h.messageAudio, auth, theirs)
	d.Router.Post("/api/voicemail/messages/{id}/move", h.moveMessage, auth, theirs)
	d.Router.Post("/api/voicemail/messages/{id}/forward", h.forwardMessage, auth, theirs)
	d.Router.Post("/api/voicemail/purge", h.purge, d.RequirePermission(PermEdit), a.RequireStepUp)
	d.Router.Get("/api/voicemail/settings", h.getSettings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/voicemail/settings", h.updateSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
	d.Router.Get("/api/voicemail/usage", h.usage, d.RequirePermission("server.config"))
}

func (h *handlers) publicURL(ctx context.Context) string {
	if h.a == nil {
		return ""
	}
	set, err := h.a.Settings(ctx)
	if err != nil {
		return ""
	}
	return h.d.ConsoleURL(set.PublicURL, "")
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := vm.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func audit(r *http.Request, tx *store.Tx, action string, b vm.Box, details map[string]any) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "voicemail_box",
		TargetID: routeutil.IDText(b.ID), DepartmentID: b.DepartmentID, Details: details})
}

// write runs fn in a transaction, answers a failure, and makes the service
// read the boxes again after the commit.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.s.Changed()
	return true
}

// ---- Who may do what ----

// The ways an account reaches a box.
const (
	reachNone = iota
	// reachListen: listen, mark, move, forward and delete the messages.
	reachListen
	// reachOwn: as listen, and change the settings, greetings and PIN.
	reachOwn
)

// ownExtension is the signed-in account's extension, 0 for none.
func (h *handlers) ownExtension(r *http.Request) int64 {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil || !found {
		return 0
	}
	return x.ID
}

func ownAccount(r *http.Request) int64 {
	if principal := authn.From(r); principal != nil && principal.Grants.ActsForSelf() {
		return principal.Account.ID
	}
	return 0
}

// reach says how the account reaches a box: its own box, a shared box its
// extension is a member of, or the box's department through voicemail.view
// and voicemail.edit.
func (h *handlers) reach(r *http.Request, b vm.Box) (int, bool) {
	g := authn.Grants(r)
	edit := g.HasIn(PermEdit, b.DepartmentID)
	if b.AccountID != 0 && b.AccountID == ownAccount(r) {
		return reachOwn, edit
	}
	if b.Kind == vm.BoxExtension && b.ExtensionID == nil && b.AccountID == 0 {
		return reachNone, false
	}
	if edit {
		return reachOwn, true
	}
	if b.Kind == vm.BoxShared && h.member(r, b) {
		return reachListen, false
	}
	if g.HasIn(PermView, b.DepartmentID) {
		return reachListen, false
	}
	return reachNone, false
}

// box reads the box of the path and checks the account reaches it at
// least as far as need; a box it does not see answers 404, one it sees
// but may not change 403.
func (h *handlers) box(w http.ResponseWriter, r *http.Request, need int) (vm.Box, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.voicemail_box_not_found", "voicemail_box_not_found")
	if !ok {
		return vm.Box{}, false
	}
	return h.reachableBox(w, r, id, need)
}

func (h *handlers) reachableBox(w http.ResponseWriter, r *http.Request, id int64, need int) (vm.Box, bool) {
	b, err := vm.GetBox(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read the box", err)
		return b, false
	}
	got, _ := h.reach(r, b)
	switch {
	case got == reachNone:
		fail(w, r, "", vm.ErrBoxNotFound)
		return b, false
	case got < need:
		routeutil.Forbidden(w, r, PermEdit)
		return b, false
	}
	return b, true
}

// message reads the message of the path and its box, with the reach of
// box.
func (h *handlers) message(w http.ResponseWriter, r *http.Request, need int) (vm.Message, vm.Box, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.voicemail_message_not_found", "voicemail_message_not_found")
	if !ok {
		return vm.Message{}, vm.Box{}, false
	}
	m, err := vm.GetMessage(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read the message", err)
		return m, vm.Box{}, false
	}
	b, err := vm.GetBox(r.Context(), h.d.Store, m.BoxID)
	if err != nil {
		fail(w, r, "read the box", err)
		return m, b, false
	}
	got, _ := h.reach(r, b)
	switch {
	case got == reachNone:
		fail(w, r, "", vm.ErrMessageNotFound)
		return m, b, false
	case got < need:
		routeutil.Forbidden(w, r, PermEdit)
		return m, b, false
	}
	return m, b, true
}

// ---- Boxes ----

// myBox is a box as "my voicemail" lists it.
type myBox struct {
	vm.Box
	// Own is set for the account's own box, clear for a shared box it
	// listens to.
	Own bool `json:"own"`
}

func (h *handlers) myBoxes(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	account := ownAccount(r)
	if account == 0 {
		kit.OK(w, r, kit.Page[myBox]{Items: []myBox{}, Limit: limit, Offset: offset})
		return
	}
	if err := h.s.Refresh(r.Context()); err != nil {
		routeutil.Internal(w, r, "read the boxes", err)
		return
	}
	list, total, err := vm.ListBoxes(r.Context(), h.d.Store, access.Scope{All: true}, vm.BoxFilter{AccountID: account}, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list the boxes", err)
		return
	}
	out := make([]myBox, 0, len(list))
	for _, b := range list {
		hideCounts(r, &b)
		out = append(out, myBox{Box: b, Own: b.AccountID == account})
	}
	kit.OK(w, r, kit.Page[myBox]{Items: out, Total: total, Limit: limit, Offset: offset})
}

// forwardTargets serves GET /api/voicemail/forward-targets. Any signed-in
// account with voicemail access (an extension, or voicemail.view /
// voicemail.edit) receives the enabled mailboxes in its visible directory
// (own departments, presence.view, voicemail.view/edit departments, and
// outside multi-company mode published departments) plus its own mailbox
// and, outside multi-company mode, the specific shared mailboxes its
// extension is a member of. Shared-box membership in an unpublished
// department never exposes the rest of that department. Accounts with no
// voicemail access receive an empty list, and in multi-company mode
// mailboxes of other companies are never returned.
func (h *handlers) forwardTargets(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	query := r.URL.Query()
	var source *vm.Box
	if query.Has("source_box_id") {
		id, valid := routeutil.ParseID(query.Get("source_box_id"))
		if !valid {
			fail(w, r, "", vm.ErrBoxNotFound)
			return
		}
		box, visible := h.reachableBox(w, r, id, reachListen)
		if !visible {
			return
		}
		source = &box
	}
	ctx := r.Context()
	g := authn.Grants(r)
	ext := h.ownExtension(r)
	viewScope := g.Scope(PermView)
	editScope := g.Scope(PermEdit)
	if ext == 0 && viewScope.None() && editScope.None() {
		var personal bool
		if err := h.d.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM voicemail_boxes WHERE account_id = ?)`, ownAccount(r)).Scan(&personal); err != nil {
			routeutil.Internal(w, r, "read personal box", err)
			return
		}
		if !personal {
			kit.OK(w, r, kit.Page[vm.ForwardTarget]{Items: []vm.ForwardTarget{}, Limit: limit, Offset: offset})
			return
		}
	}
	if err := h.s.Refresh(ctx); err != nil {
		routeutil.Internal(w, r, "read the boxes", err)
		return
	}
	scope, multi, err := h.forwardScope(r)
	if err != nil {
		routeutil.Internal(w, r, "forward targets", err)
		return
	}
	list, total, err := vm.ListForwardTargets(ctx, h.d.Store, scope, ext, multi, source, query.Get("search"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list forward targets", err)
		return
	}
	kit.OK(w, r, kit.Page[vm.ForwardTarget]{Items: list, Total: total, Limit: limit, Offset: offset})
}

// forwardScope is the departments whose boxes the account may forward to,
// besides its own box and its shared ones (vm.ListForwardTargets), and
// whether the server runs in multi-company mode.
func (h *handlers) forwardScope(r *http.Request) (access.Scope, bool, error) {
	ctx, g := r.Context(), authn.Grants(r)
	multi, err := access.MultiCompany(ctx, h.d.Store)
	if err != nil {
		return access.Scope{}, false, err
	}
	published, err := access.PublishedDepartments(ctx, h.d.Store)
	if err != nil {
		return access.Scope{}, false, err
	}
	dir, viewScope, editScope := g.Directory(published, multi), g.Scope(PermView), g.Scope(PermEdit)
	if dir.All || viewScope.All || editScope.All {
		return access.Scope{All: true}, multi, nil
	}
	seen := map[int64]bool{}
	for _, id := range dir.IDs {
		seen[id] = true
	}
	for _, id := range viewScope.IDs {
		seen[id] = true
	}
	for _, id := range editScope.IDs {
		seen[id] = true
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return access.Scope{IDs: ids}, multi, nil
}

func (h *handlers) listBoxes(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := vm.BoxFilter{Kind: q.Get("kind"), Search: q.Get("search")}
	if f.Kind != "" && f.Kind != vm.BoxExtension && f.Kind != vm.BoxShared {
		routeutil.BadFilter(w, r, "kind")
		return
	}
	if v := q.Get("department_id"); v != "" {
		if f.DepartmentID, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	list, total, err := vm.ListBoxes(r.Context(), h.d.Store, authn.Grants(r).Scope(PermView), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list the boxes", err)
		return
	}
	for i := range list {
		hideCounts(r, &list[i])
	}
	kit.OK(w, r, kit.Page[vm.Box]{Items: list, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) createBox(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number       string   `json:"number"`
		Name         string   `json:"name"`
		DepartmentID string   `json:"department_id"`
		Delivery     string   `json:"delivery"`
		Members      []string `json:"members"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	dept, err := access.DefaultDepartment(ctx, h.d.Store)
	if in.DepartmentID != "" {
		var ok bool
		if dept, ok = routeutil.ParseID(in.DepartmentID); !ok {
			fail(w, r, "", calling.ErrDepartmentInvalid)
			return
		}
	} else if err != nil {
		routeutil.Internal(w, r, "default department", err)
		return
	}
	if !authn.Grants(r).HasIn(PermEdit, dept) {
		routeutil.Forbidden(w, r, PermEdit)
		return
	}
	set, err := vm.LoadSettings(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if in.Delivery == "" {
		in.Delivery = set.DefaultDelivery
	}
	members, ok := parseIDs(in.Members)
	if !ok {
		fail(w, r, "", vm.ErrMember)
		return
	}
	var id int64
	if !h.write(w, r, "create the box", func(tx *store.Tx) error {
		var err error
		if id, err = vm.CreateShared(ctx, tx, vm.SharedInput{Number: in.Number, Name: in.Name, DepartmentID: dept, Delivery: in.Delivery}, h.s.Now()); err != nil {
			return err
		}
		b, err := vm.GetBox(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(members) > 0 {
			if err := vm.UpdateBox(ctx, tx, b, vm.Patch{Members: &members}, nil, h.s.Now()); err != nil {
				return err
			}
		}
		return audit(r, tx, "voicemail.box_created", b, map[string]any{"number": in.Number, "name": b.Name, "members": len(members)})
	}) {
		return
	}
	h.s.PublishBoxUpdated(ctx, id)
	h.answerBox(w, r, id, true)
}

func parseIDs(list []string) ([]int64, bool) {
	out := make([]int64, 0, len(list))
	for _, s := range list {
		id, ok := routeutil.ParseID(s)
		if !ok {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

func (h *handlers) answerBox(w http.ResponseWriter, r *http.Request, id int64, created bool) {
	if err := h.s.Refresh(r.Context()); err != nil {
		logging.Logf("voicemail", "WARN: reading the boxes: %v", err)
	}
	b, err := vm.GetBox(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read the box", err)
		return
	}
	hideCounts(r, &b)
	if created {
		kit.Created(w, r, b)
		return
	}
	kit.OK(w, r, b)
}

// hideCounts leaves out how many messages a box has while an admin is signed in
// as somebody: the messages are closed to them, and so is that there are any.
func hideCounts(r *http.Request, b *vm.Box) {
	if p := authn.From(r); p != nil && p.Impersonator != nil {
		b.NewMessages, b.TotalMessages, b.SizeBytes, b.MessagesRevision = 0, 0, 0, ""
	}
}

func (h *handlers) getBox(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachListen)
	if !ok {
		return
	}
	if r.URL.Query().Get("messages_revision") == "true" {
		var err error
		if b.MessagesRevision, b.TotalMessages, err = vm.MessagesRevision(r.Context(), h.d.Store, b.ID); err != nil {
			fail(w, r, "read the box's messages", err)
			return
		}
	}
	hideCounts(r, &b)
	kit.OK(w, r, b)
}

// boxInput is a change of a box. The owner changes the first group; the
// rest needs voicemail.edit.
type boxInput struct {
	Enabled           *bool       `json:"enabled"`
	TakeUnanswered    *bool       `json:"take_unanswered"`
	SkipPINOwnDevice  *bool       `json:"skip_pin_own_device"`
	PlayCallerID      *bool       `json:"play_caller_id"`
	PlayReceivedAt    *bool       `json:"play_received_at"`
	Language          *string     `json:"language"`
	TemporaryGreeting *bool       `json:"temporary_greeting"`
	TemporaryUntil    *httpx.Time `json:"temporary_until"`
	ClearTemporary    bool        `json:"clear_temporary_until"`
	Delivery          *string     `json:"delivery"`
	MailAddress       *string     `json:"mail_address"`
	// Transcripts is server, on or off: its owner alone turns them only
	// off (mayTranscripts).
	Transcripts *string `json:"transcripts"`

	Name        *string              `json:"name"`
	Number      *string              `json:"number"`
	Operator    *calling.Destination `json:"operator"`
	MaxMessages *int                 `json:"max_messages"`
	DialOut     *bool                `json:"dial_out"`
	Members     *[]string            `json:"members"`
}

func (in boxInput) adminOnly() bool {
	return in.Name != nil || in.Number != nil || in.Operator != nil || in.MaxMessages != nil || in.DialOut != nil || in.Members != nil
}

func (h *handlers) updateBox(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	var in boxInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if _, edit := h.reach(r, b); in.adminOnly() && !edit {
		routeutil.Forbidden(w, r, PermEdit)
		return
	}
	// Where the messages are mailed is closed like the messages while an admin is signed in as the person
	if (in.Delivery != nil || in.MailAddress != nil) && authn.From(r).Impersonator != nil {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
		return
	}
	if !routeutil.Unchanged(w, r, b.UpdatedAt) {
		return
	}
	p := vm.Patch{Enabled: in.Enabled, TakeUnanswered: in.TakeUnanswered, SkipPINOwnDevice: in.SkipPINOwnDevice, PlayCallerID: in.PlayCallerID,
		PlayReceivedAt: in.PlayReceivedAt, Language: in.Language, TemporaryGreeting: in.TemporaryGreeting, TemporaryUntil: in.TemporaryUntil,
		Delivery: in.Delivery, MailAddress: in.MailAddress, Name: in.Name, Number: in.Number, Operator: in.Operator, MaxMessages: in.MaxMessages, DialOut: in.DialOut}
	if in.ClearTemporary {
		p.TemporaryUntil = &httpx.Time{}
	}
	if in.Members != nil {
		ids, ok := parseIDs(*in.Members)
		if !ok {
			fail(w, r, "", vm.ErrMember)
			return
		}
		p.Members = &ids
	}
	if p.Empty() && in.Transcripts == nil {
		h.answerBox(w, r, b.ID, false)
		return
	}
	ctx := r.Context()
	if !h.write(w, r, "update the box", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(ctx, tx, r, "voicemail_boxes", b.ID); err != nil {
			return err
		}
		if err := vm.UpdateBox(ctx, tx, b, p, h.promptLanguages(), h.s.Now()); err != nil {
			return err
		}
		details := changes(in)
		if in.Transcripts != nil {
			before, err := vm.SetTranscripts(ctx, tx, b.ID, *in.Transcripts, func() error { return h.mayTranscripts(r, b, *in.Transcripts) }, h.s.Now())
			if err != nil {
				return err
			}
			if before != *in.Transcripts {
				details["transcripts"], details["transcripts_before"] = *in.Transcripts, before
			}
		}
		return audit(r, tx, "voicemail.box_updated", b, details)
	}) {
		return
	}
	h.s.PublishBoxUpdated(ctx, b.ID)
	h.answerBox(w, r, b.ID, false)
}

// mayTranscripts refuses who may not give a box this value of its
// transcripts (#2843): the owner of a box turns them off; the server's
// setting needs voicemail.edit, and on also what the server's own switch
// needs (routeutil.MayTurnVoicemailTranscriptsOn).
func (h *handlers) mayTranscripts(r *http.Request, b vm.Box, value string) error {
	if value == calling.TranscriptsOff {
		return nil
	}
	if _, edit := h.reach(r, b); !edit {
		return vm.ErrTranscriptsOwn
	}
	if value != calling.TranscriptsOn {
		return nil
	}
	return routeutil.MayTurnVoicemailTranscriptsOn(r, h.a)
}

// changes lists what a change of a box touched, for the audit entry.
func changes(in boxInput) map[string]any {
	out := map[string]any{}
	add := func(name string, set bool, v any) {
		if set {
			out[name] = v
		}
	}
	add("enabled", in.Enabled != nil, in.Enabled)
	add("take_unanswered", in.TakeUnanswered != nil, in.TakeUnanswered)
	add("skip_pin_own_device", in.SkipPINOwnDevice != nil, in.SkipPINOwnDevice)
	add("play_caller_id", in.PlayCallerID != nil, in.PlayCallerID)
	add("play_received_at", in.PlayReceivedAt != nil, in.PlayReceivedAt)
	add("language", in.Language != nil, in.Language)
	add("temporary_greeting", in.TemporaryGreeting != nil, in.TemporaryGreeting)
	add("temporary_until", in.TemporaryUntil != nil || in.ClearTemporary, in.TemporaryUntil)
	add("delivery", in.Delivery != nil, in.Delivery)
	add("mail_address_changed", in.MailAddress != nil, true)
	add("name", in.Name != nil, in.Name)
	add("number", in.Number != nil, in.Number)
	add("operator", in.Operator != nil, in.Operator)
	add("max_messages", in.MaxMessages != nil, in.MaxMessages)
	add("dial_out", in.DialOut != nil, in.DialOut)
	add("members", in.Members != nil, in.Members)
	return out
}

// promptLanguages are the languages a box may speak in: those of the
// prompt catalogue.
func (h *handlers) promptLanguages() []string {
	if h.d.Media == nil {
		return []string{"en"}
	}
	return h.d.Media.Library().Catalogue.Languages
}

// deleteBox answers DELETE /api/voicemail/boxes/{id}. With If-Match, the
// messages_revision the person was asked with, a box that has other messages by
// now stays.
func (h *handlers) deleteBox(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachListen)
	if !ok {
		return
	}
	if _, edit := h.reach(r, b); !edit {
		routeutil.Forbidden(w, r, PermEdit)
		return
	}
	var files []string
	if !h.write(w, r, "delete the box", func(tx *store.Tx) error {
		// Holds a message back that is saved right now
		if err := routeutil.LockRow(r.Context(), tx, "voicemail_boxes", b.ID); errors.Is(err, routeutil.ErrChangedMeanwhile) {
			return vm.ErrBoxNotFound
		} else if err != nil {
			return err
		}
		rev, n, err := vm.MessagesRevision(r.Context(), tx, b.ID)
		if err != nil {
			return err
		}
		if !routeutil.MatchesVersion(r, rev) {
			return routeutil.ErrChangedMeanwhile
		}
		b.TotalMessages = n
		if files, err = vm.DeleteBox(r.Context(), tx, b); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.box_deleted", b, map[string]any{"number": b.Number, "name": b.Name, "messages": b.TotalMessages})
	}) {
		return
	}
	h.s.RemoveFiles(files...)
	h.s.PublishBoxDeleted(b)
	kit.OK(w, r, nil)
}

func (h *handlers) setPIN(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	var in struct {
		PIN string `json:"pin"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !h.write(w, r, "set the PIN", func(tx *store.Tx) error {
		if err := h.s.SetPIN(r.Context(), tx, b, in.PIN); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.pin_changed", b, nil)
	}) {
		return
	}
	h.s.PublishBoxUpdated(r.Context(), b.ID)
	h.answerBox(w, r, b.ID, false)
}

func (h *handlers) unlock(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	if !h.write(w, r, "unlock the box", func(tx *store.Tx) error {
		if err := vm.Unlock(r.Context(), tx, b.ID, h.s.Now()); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.box_unlocked", b, nil)
	}) {
		return
	}
	h.s.PublishBoxUpdated(r.Context(), b.ID)
	h.answerBox(w, r, b.ID, false)
}

// ---- Messages ----

func (h *handlers) listMessages(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachListen)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f := vm.MessageFilter{Heard: r.URL.Query().Get("heard")}
	if f.Heard != "" && f.Heard != "new" && f.Heard != "heard" {
		routeutil.BadFilter(w, r, "heard")
		return
	}
	list, total, err := vm.ListMessages(r.Context(), h.d.Store, b.ID, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list the messages", err)
		return
	}
	kit.OK(w, r, kit.Page[vm.Message]{Items: list, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getMessage(w http.ResponseWriter, r *http.Request) {
	m, _, ok := h.message(w, r, reachListen)
	if !ok {
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) updateMessage(w http.ResponseWriter, r *http.Request) {
	m, b, ok := h.message(w, r, reachListen)
	if !ok {
		return
	}
	var in struct {
		Heard *bool `json:"heard"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Heard != nil && *in.Heard != m.Heard {
		var by int64
		if p := authn.From(r); p != nil {
			by = p.Account.ID
		}
		if !h.write(w, r, "mark the message", func(tx *store.Tx) error {
			if err := vm.SetHeard(r.Context(), tx, m, *in.Heard, by, h.s.Now()); err != nil {
				return err
			}
			return audit(r, tx, "voicemail.message_updated", b, map[string]any{"message_id": routeutil.IDText(m.ID), "heard": *in.Heard})
		}) {
			return
		}
		h.s.PublishMessageUpdated(r.Context(), b.ID, m.ID)
	}
	h.answerMessage(w, r, m.ID)
}

func (h *handlers) answerMessage(w http.ResponseWriter, r *http.Request, id int64) {
	m, err := vm.GetMessage(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read the message", err)
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) deleteMessage(w http.ResponseWriter, r *http.Request) {
	m, b, ok := h.message(w, r, reachListen)
	if !ok {
		return
	}
	if !h.mayRemove(w, r, b) {
		return
	}
	var file string
	if !h.write(w, r, "delete the message", func(tx *store.Tx) error {
		var err error
		if file, err = vm.DeleteMessage(r.Context(), tx, m); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.message_deleted", b, map[string]any{"message_id": routeutil.IDText(m.ID)})
	}) {
		return
	}
	h.s.RemoveFiles(file)
	h.s.PublishMessageDeleted(r.Context(), b.ID, m.ID)
	kit.OK(w, r, nil)
}

// mayRemove checks that the account may take messages out of a box, by
// deleting or moving them: the owner, a member or voicemail.edit.
// voicemail.view lets people listen, not take messages from their owner.
func (h *handlers) mayRemove(w http.ResponseWriter, r *http.Request, b vm.Box) bool {
	if got, edit := h.reach(r, b); got == reachListen && !edit && !h.member(r, b) {
		routeutil.Forbidden(w, r, PermEdit)
		return false
	}
	return true
}

// member reports whether the account's extension is a member of a shared
// box that counts it (Box.Listeners), or owns the box.
func (h *handlers) member(r *http.Request, b vm.Box) bool {
	if b.Kind == vm.BoxExtension {
		return b.AccountID != 0 && b.AccountID == ownAccount(r)
	}
	ext := h.ownExtension(r)
	if ext == 0 {
		return false
	}
	for _, m := range b.Listeners {
		if m == routeutil.IDText(ext) {
			return true
		}
	}
	return false
}

// messageAudio streams a message's recording (16-bit WAV), with ranges so
// a player can seek. A listen writes one audit entry, whatever it asks for.
func (h *handlers) messageAudio(w http.ResponseWriter, r *http.Request) {
	m, b, ok := h.message(w, r, reachListen)
	if !ok {
		return
	}
	f, err := h.s.ReadMessageFile(r.Context(), m)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.voicemail_file_missing", "voicemail_file_missing")
			return
		}
		routeutil.Internal(w, r, "open the recording", err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		routeutil.Internal(w, r, "open the recording", err)
		return
	}
	if now := h.s.Now(); h.listened.Due(r, routeutil.IDText(m.ID), now) {
		err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
			return audit(r, tx, "voicemail.message_listened", b, map[string]any{"message_id": routeutil.IDText(m.ID)})
		})
		if err != nil {
			routeutil.Internal(w, r, "audit", err)
			return
		}
		h.listened.Written(r, routeutil.IDText(m.ID), now)
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Disposition", `inline; filename="voicemail-`+strconv.FormatInt(m.ID, 10)+`.wav"`)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// target reads the box a message goes to.
func (h *handlers) target(w http.ResponseWriter, r *http.Request) (vm.Box, bool) {
	var in struct {
		BoxID string `json:"box_id"`
	}
	if !kit.Bind(w, r, &in) {
		return vm.Box{}, false
	}
	id, ok := routeutil.ParseID(in.BoxID)
	if !ok {
		fail(w, r, "", vm.ErrTargetBox)
		return vm.Box{}, false
	}
	b, err := vm.GetBox(r.Context(), h.d.Store, id)
	if err != nil || (b.ExtensionID == nil && b.Kind != vm.BoxShared) {
		fail(w, r, "", vm.ErrTargetBox)
		return b, false
	}
	return b, true
}

// moveMessage gives a message to another box the account reaches.
func (h *handlers) moveMessage(w http.ResponseWriter, r *http.Request) {
	m, from, ok := h.message(w, r, reachListen)
	if !ok || !h.mayRemove(w, r, from) {
		return
	}
	to, ok := h.target(w, r)
	if !ok {
		return
	}
	if got, _ := h.reach(r, to); got == reachNone {
		fail(w, r, "", vm.ErrTargetBox)
		return
	}
	if !h.write(w, r, "move the message", func(tx *store.Tx) error {
		if err := vm.MoveMessage(r.Context(), tx, h.s, m, to); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.message_moved", from, map[string]any{"message_id": routeutil.IDText(m.ID), "to_box_id": routeutil.IDText(to.ID)})
	}) {
		return
	}
	h.s.Moved()
	h.s.PublishMessageDeleted(r.Context(), from.ID, m.ID)
	h.s.PublishMessageCreated(r.Context(), to.ID, m.ID)
	h.answerMessage(w, r, m.ID)
}

// forwardMessage puts a copy of a message into another box, one that
// forwardTargets lists for the message's box.
func (h *handlers) forwardMessage(w http.ResponseWriter, r *http.Request) {
	m, from, ok := h.message(w, r, reachListen)
	if !ok {
		return
	}
	to, ok := h.target(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	scope, multi, err := h.forwardScope(r)
	if err != nil {
		routeutil.Internal(w, r, "forward targets", err)
		return
	}
	offered, err := vm.IsForwardTarget(ctx, h.d.Store, scope, h.ownExtension(r), multi, &from, to.ID)
	if err != nil {
		routeutil.Internal(w, r, "forward targets", err)
		return
	}
	if !offered {
		fail(w, r, "", vm.ErrTargetBox)
		return
	}
	data, err := h.s.MessageData(ctx, m)
	if errors.Is(err, os.ErrNotExist) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.voicemail_file_missing", "voicemail_file_missing")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "read the message", err)
		return
	}
	var copied vm.Message
	var file string
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if copied, file, err = h.s.CopyMessage(ctx, tx, m, data, to, h.s.Now()); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.message_forwarded", from, map[string]any{"message_id": routeutil.IDText(m.ID),
			"to_box_id": routeutil.IDText(to.ID), "copy_id": routeutil.IDText(copied.ID)})
	})
	if err != nil {
		if file != "" {
			h.s.RemoveFiles(file)
		}
		fail(w, r, "forward the message", err)
		return
	}
	h.s.Changed()
	h.s.PublishMessageCreated(ctx, to.ID, copied.ID)
	kit.Created(w, r, copied)
}

// ---- Greetings ----

func (h *handlers) listGreetings(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachListen)
	if !ok {
		return
	}
	list, err := vm.Greetings(r.Context(), h.d.Store, b.ID)
	if err != nil {
		routeutil.Internal(w, r, "list the greetings", err)
		return
	}
	kit.OK(w, r, kit.Page[vm.Greeting]{Items: list, Total: len(list), Limit: len(vm.GreetingKinds), Offset: 0})
}

func greetingKind(w http.ResponseWriter, r *http.Request) (string, bool) {
	k := r.PathValue("kind")
	for _, x := range vm.GreetingKinds {
		if x == k {
			return k, true
		}
	}
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.voicemail_greeting_kind_invalid", "voicemail_greeting_kind_invalid")
	return "", false
}

func (h *handlers) uploadGreeting(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	kind, ok := greetingKind(w, r)
	if !ok {
		return
	}
	data, ok := readUpload(w, r)
	if !ok {
		return
	}
	conv, err := media.Convert(r.Context(), data)
	switch {
	case errors.Is(err, media.ErrUploadLong):
		fail(w, r, "", vm.ErrRecordingTooLong)
		return
	case errors.Is(err, media.ErrUploadSilent):
		fail(w, r, "", vm.ErrRecordingSilent)
		return
	case err != nil:
		fail(w, r, "", vm.ErrRecordingFormat)
		return
	}
	folder, err := h.s.WriteGreetingFiles(r.Context(), conv, data)
	if err != nil {
		fail(w, r, "write the greeting", err)
		return
	}
	source := vm.SourceUpload
	if r.URL.Query().Get("recorded") == "true" {
		source = vm.SourceMicrophone
	}
	var by int64
	if p := authn.From(r); p != nil {
		by = p.Account.ID
	}
	var old string
	if !h.write(w, r, "store the greeting", func(tx *store.Tx) error {
		var err error
		if old, err = vm.PutGreeting(r.Context(), tx, b.ID, kind, folder, conv.Ext, source, conv.Encoded.DurationMS, by, h.s.Now()); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.greeting_uploaded", b, map[string]any{"kind": kind, "duration_ms": conv.Encoded.DurationMS, "replaced": old != ""})
	}) {
		h.s.RemoveFiles(folder)
		return
	}
	h.s.RemoveFiles(old)
	h.s.PublishBoxUpdated(r.Context(), b.ID)
	g, err := vm.GetGreeting(r.Context(), h.d.Store, b.ID, kind)
	if err != nil {
		fail(w, r, "read the greeting", err)
		return
	}
	kit.OK(w, r, g)
}

// readUpload reads the form field file of a multipart body.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	missing := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.voicemail_upload_missing", "voicemail_upload_missing")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		missing()
		return nil, false
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				kit.FailCode(w, r, http.StatusRequestEntityTooLarge, kit.T(r, "api_errors.upload_too_large", nil), "body_too_large")
			} else {
				missing()
			}
			return nil, false
		}
		if part.FormName() != "file" {
			continue
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(part, media.MaxUploadBytes+1)); err != nil || buf.Len() > media.MaxUploadBytes {
			kit.FailCode(w, r, http.StatusRequestEntityTooLarge, kit.T(r, "api_errors.upload_too_large", nil), "body_too_large")
			return nil, false
		}
		if buf.Len() == 0 {
			missing()
			return nil, false
		}
		return buf.Bytes(), true
	}
}

func (h *handlers) deleteGreeting(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	kind, ok := greetingKind(w, r)
	if !ok {
		return
	}
	var folder string
	if !h.write(w, r, "delete the greeting", func(tx *store.Tx) error {
		var err error
		if folder, err = vm.DeleteGreeting(r.Context(), tx, b.ID, kind, h.s.Now()); err != nil {
			return err
		}
		return audit(r, tx, "voicemail.greeting_deleted", b, map[string]any{"kind": kind})
	}) {
		return
	}
	h.s.RemoveFiles(folder)
	h.s.PublishBoxUpdated(r.Context(), b.ID)
	kit.OK(w, r, nil)
}

// greetingAudio answers a greeting as a 16 kHz WAV the browser plays, or
// with ?original=true the file as it was uploaded.
func (h *handlers) greetingAudio(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachListen)
	if !ok {
		return
	}
	kind, ok := greetingKind(w, r)
	if !ok {
		return
	}
	g, err := vm.GetGreeting(r.Context(), h.d.Store, b.ID, kind)
	if err != nil {
		fail(w, r, "read the greeting", err)
		return
	}
	original := r.URL.Query().Get("original") == "true"
	path, err := h.s.GreetingFile(g, original)
	if err != nil {
		routeutil.Internal(w, r, "the greeting's file", err)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.voicemail_file_missing", "voicemail_file_missing")
		return
	}
	ctype := "audio/wav"
	if original {
		if strings.HasSuffix(path, ".mp3") {
			ctype = "audio/mpeg"
		}
	} else {
		data = audio.WAVFromPCM(16000, audio.ReadSLN(data))
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", g.CreatedAt.Time, bytes.NewReader(data))
}

// recordGreeting rings the account's own extension; when the person
// answers they speak the greeting after the tone.
func (h *handlers) recordGreeting(w http.ResponseWriter, r *http.Request) {
	b, ok := h.box(w, r, reachOwn)
	if !ok {
		return
	}
	kind, ok := greetingKind(w, r)
	if !ok {
		return
	}
	ext := h.ownExtension(r)
	if ext == 0 {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			fail(w, r, "", vm.ErrNoExtension)
		}
		return
	}
	if h.d.PBX == nil {
		fail(w, r, "", vm.ErrNoPhone)
		return
	}
	var accountID int64
	if p := authn.From(r); p != nil {
		accountID = p.Account.ID
	}
	callID, err := h.s.RequestGreeting(r.Context(), b.ID, kind, accountID, ext)
	if err != nil {
		if _, ok := vm.AsProblem(err); ok {
			fail(w, r, "", err)
			return
		}
		logging.Logf("voicemail", "WARN: ringing for a greeting: %v", err)
		fail(w, r, "", vm.ErrNoPhone)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, "voicemail.greeting_recording_requested", b, map[string]any{"kind": kind, "call_id": callID})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusAccepted, map[string]any{"success": true, "data": map[string]string{"call_id": callID}})
}

// ---- Settings ----

// settingsOut are the settings with how the archive's last run went.
type settingsOut struct {
	vm.Settings
	Archive copies.Status `json:"archive"`
}

// archiveFailed and removalFailed stand for the errors for a reader without
// backup.view from a system role: the error may name the target's path,
// host or bucket, which only backup.view shows.
const (
	archiveFailed = "The last archive run failed."
	removalFailed = "Copies could not be removed."
)

func (h *handlers) answerSettings(w http.ResponseWriter, r *http.Request, set vm.Settings) {
	st, err := vm.ReadArchiveStatus(r.Context(), h.d.Store, h.s.Now())
	if err != nil {
		routeutil.Internal(w, r, "the archive's state", err)
		return
	}
	if st.Failed && !authn.Grants(r).HasSystem("backup.view") {
		st.LastError = archiveFailed
	}
	if st.RemovalError != "" && !authn.Grants(r).HasSystem("backup.view") {
		st.RemovalError = removalFailed
	}
	kit.OK(w, r, settingsOut{Settings: set, Archive: st})
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	set, err := vm.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	h.answerSettings(w, r, set)
}

// purge deletes every message of the boxes voicemail.edit reaches, or of
// those of one department. confirm must be true: a request sent by mistake
// deletes nothing. Only a signed-in person who confirmed their password
// does it, never an API token.
func (h *handlers) purge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm      bool   `json:"confirm"`
		DepartmentID string `json:"department_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !in.Confirm {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.voicemail_purge_unconfirmed", "voicemail_purge_unconfirmed")
		return
	}
	scope := authn.Grants(r).Scope(PermEdit)
	if in.DepartmentID != "" {
		id, ok := routeutil.ParseID(in.DepartmentID)
		if !ok || !scope.Contains(id) {
			fail(w, r, "", calling.ErrDepartmentInvalid)
			return
		}
		scope = access.Scope{IDs: []int64{id}}
	}
	res, err := h.s.Purge(r.Context(), scope, func(tx *store.Tx, b vm.Box, count int) error {
		return audit(r, tx, "voicemail.messages_purged", b, map[string]any{"count": count})
	})
	if err != nil {
		fail(w, r, "delete the messages", err)
		return
	}
	kit.OK(w, r, res)
}

func (h *handlers) updateSettings(w http.ResponseWriter, r *http.Request) {
	keeping := h.a.Keeping()
	defer keeping.Done()
	set, err := vm.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	before := set
	if !kit.Bind(w, r, &set) {
		return
	}
	if set, err = set.Check(); err != nil {
		fail(w, r, "", err)
		return
	}
	if set.ArchiveTargetID != before.ArchiveTargetID {
		// The archive sends every message to a backup target, so choosing
		// one takes the right to see them
		if !authn.Grants(r).HasSystem("backup.view") {
			routeutil.Forbidden(w, r, "backup.view")
			return
		}
		if set.ArchiveTargetID != "" {
			id, _ := routeutil.ParseID(set.ArchiveTargetID)
			if _, err := h.backups.CopyTarget(r.Context(), id); err != nil {
				fail(w, r, "", vm.ErrArchiveTarget)
				return
			}
		}
	}
	keep := []authn.Keep{authn.KeepDays("retention_days", before.RetentionDays, set.RetentionDays),
		authn.KeepFlag("archive_keep", before.ArchiveKeep, set.ArchiveKeep),
		authn.KeepArchive("archive_target_id", before.ArchiveTargetID, set.ArchiveTargetID)}
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
		return
	}
	details := settingsChanges(before, set)
	authn.KeepAudit(details, keep...)
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if before.ArchiveTargetID != "" && set.ArchiveTargetID == "" {
			st, err := vm.ReadArchiveStatus(r.Context(), tx, h.s.Now())
			if err != nil {
				return err
			}
			details["without_copy"] = st.WithoutCopy
		}
		if err := vm.SaveSettings(r.Context(), tx, set, h.s.Now()); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "voicemail.settings_updated", TargetType: "settings",
			TargetID: vm.SettingsKey, Details: details})
	})
	if err != nil {
		fail(w, r, "save the settings", err)
		return
	}
	h.s.Changed()
	h.answerSettings(w, r, set)
}

// settingsChanges names the settings that changed with their new values.
func settingsChanges(a, b vm.Settings) map[string]any {
	out := map[string]any{}
	pairs := []struct {
		name string
		x, y any
	}{
		{"max_message_seconds", a.MaxMessageSeconds, b.MaxMessageSeconds}, {"min_message_seconds", a.MinMessageSeconds, b.MinMessageSeconds},
		{"silence_seconds", a.SilenceSeconds, b.SilenceSeconds}, {"max_messages", a.MaxMessages, b.MaxMessages},
		{"pin_min_length", a.PINMinLength, b.PINMinLength}, {"pin_max_failures", a.PINMaxFailures, b.PINMaxFailures},
		{"pin_lockout_seconds", a.PINLockoutSeconds, b.PINLockoutSeconds}, {"retention_days", a.RetentionDays, b.RetentionDays},
		{"quota_bytes", a.QuotaBytes, b.QuotaBytes}, {"warn_percent", a.WarnPercent, b.WarnPercent}, {"callback", a.Callback, b.Callback},
		{"callback_outside", a.CallbackOutside, b.CallbackOutside},
		{"attach_max_bytes", a.AttachMaxBytes, b.AttachMaxBytes}, {"default_delivery", a.DefaultDelivery, b.DefaultDelivery},
		{"archive_target_id", a.ArchiveTargetID, b.ArchiveTargetID}, {"archive_after_days", a.ArchiveAfterDays, b.ArchiveAfterDays},
		{"archive_keep", a.ArchiveKeep, b.ArchiveKeep},
	}
	for _, p := range pairs {
		if p.x != p.y {
			out[p.name] = p.y
		}
	}
	return out
}

func (h *handlers) usage(w http.ResponseWriter, r *http.Request) {
	u, err := vm.ReadUsage(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "usage", err)
		return
	}
	kit.OK(w, r, u)
}

// ---- Housekeeping ----

func (h *handlers) housekeeping(ctx context.Context) {
	t := time.NewTicker(vm.HousekeepingEvery)
	defer t.Stop()
	for {
		res, err := h.s.Housekeeping(ctx, h.warnQuota)
		if err != nil && ctx.Err() == nil {
			logging.Logf("voicemail", "WARN: housekeeping: %v", err)
		} else if res.Expired+res.Orphans+res.Strays > 0 {
			logging.Logf("voicemail", "housekeeping: %d messages past their retention, %d boxes of deleted extensions, %d stray files removed",
				res.Expired, res.Orphans, res.Strays)
		}
		for due := false; !due; {
			select {
			case <-ctx.Done():
				return
			case <-h.s.MovedKicked():
				if err := h.s.FollowMoves(ctx); err != nil && ctx.Err() == nil {
					logging.Logf("voicemail", "WARN: the copies of messages that were moved: %v", err)
				}
			case <-t.C:
				due = true
			}
		}
	}
}

// warnQuota mails the owners and system admins that voicemail nears its
// quota.
func (h *handlers) warnQuota(ctx context.Context, q store.Querier, used, quota int64) error {
	if h.d.Mail == nil {
		return nil
	}
	if _, ready, err := h.d.Mail.Ready(ctx, q); err != nil || !ready {
		return err
	}
	rows, err := q.Query(ctx, `SELECT id, email, first_name, language FROM accounts WHERE status = 'active' AND system_role IN ('owner', 'system_admin') AND email <> '' ORDER BY id`)
	if err != nil {
		return err
	}
	type admin struct {
		id                    int64
		email, name, language string
	}
	var list []admin
	for rows.Next() {
		var a admin
		if err := rows.Scan(&a.id, &a.email, &a.name, &a.language); err != nil {
			rows.Close()
			return err
		}
		list = append(list, a)
	}
	rows.Close()
	base := h.publicURL(ctx)
	for _, a := range list {
		lang := a.language
		if lang == "" || !h.d.I18n.Has(lang) {
			lang = h.d.DefaultLanguage()
		}
		t := func(key string, vars i18n.Vars) string { return h.d.I18n.T(lang, key, vars) }
		percent := int(used * 100 / quota)
		vars := i18n.Vars{"percent": percent, "used_mib": used >> 20, "quota_mib": quota >> 20}
		c := brandmail.Content{Lang: lang, Heading: t("server.mail.voicemail_quota.subject", vars),
			Paragraphs: []string{t("server.mail.voicemail_quota.lead", vars)},
			Footer:     []string{t("server.mail.footer_auto", nil)}}
		for _, l := range i18n.Languages {
			if l.Code == lang {
				c.RTL = l.RTL
			}
		}
		if a.name != "" {
			c.Greeting = t("server.mail.greeting", i18n.Vars{"name": a.name})
		}
		if base != "" {
			c.Footer = append([]string{t("server.mail.footer_sent", i18n.Vars{"url": base})}, c.Footer...)
			c.Button, c.URL, c.LinkHint = t("server.mail.voicemail_quota.action", nil), strings.TrimSuffix(base, "/")+"/admin/incoming-calls/voicemail?tab=settings", t("server.mail.link_hint", nil)
		}
		c.Preheader = c.Paragraphs[0]
		text, html, err := brandmail.Render(c)
		if err != nil {
			return err
		}
		if err := h.d.Mail.Enqueue(ctx, q, pbxmail.Mail{Kind: "voicemail_quota", AccountID: a.id, To: a.email, Lang: lang,
			Subject: c.Heading, Text: text, HTML: html}); err != nil {
			return err
		}
	}
	return nil
}

// ReadableMessage reads a message whose box the request's person may
// listen to, by the same rules as the voicemail routes; it reports false
// for a message they may not reach or that does not exist. The speech
// routes use it, so a transcript follows its message's rights.
func ReadableMessage(d *kit.Deps, r *http.Request, id int64) (vm.Message, vm.Box, bool) {
	h := &handlers{d: d}
	m, err := vm.GetMessage(r.Context(), d.Store, id)
	if err != nil {
		return m, vm.Box{}, false
	}
	b, err := vm.GetBox(r.Context(), d.Store, m.BoxID)
	if err != nil {
		return m, b, false
	}
	got, _ := h.reach(r, b)
	return m, b, got >= reachListen
}
