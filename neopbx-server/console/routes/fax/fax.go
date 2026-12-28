// Package fax holds the routes of the fax server (docs/fax.md): fax
// boxes, the faxes received and sent with their PDF, sending a fax from an
// upload, retries and cancelling, fax detection on DIDs, on lines and on a
// person's own numbers, and the fax settings.
//
// A person reads the boxes that are theirs (their user box, the boxes of
// their departments, the shared boxes they are a member of) without a
// permission; fax.view adds every box of the departments it reaches.
// Sending from a box one reads, and deleting its faxes, needs no
// permission either, but for an API token that does not hold fax.send;
// fax.send sends from the boxes of its departments, fax.edit changes
// boxes and deletes their faxes. A box or fax the request may not see
// answers 404. Every person with an extension and every department has a
// box the server makes itself (fax.EnsureBoxes); the routes that list or
// pick boxes make the missing ones first.
package fax

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
	s *fax.Service
	// backups keeps the targets of the archive.
	backups *backup.Service
	// prints counts the faxes each person prints.
	prints *limits.Limiter
}

// uploadLimit is the largest body POST /api/faxes takes: the largest
// upload the settings allow and the form around it.
const uploadLimit = 50<<20 + 1<<20

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Fax == nil || d.Store == nil {
		return
	}
	h := &handlers{d: d, a: a, s: d.Fax,
		backups: backup.NewService(backup.Options{Env: backup.Env{Config: d.Config, Store: d.Store, Version: d.Version}, Sealer: a.Sealer()})}
	h.s.SetArchive(copies.Targets{Target: h.backups.CopyTarget, ServerID: func(ctx context.Context) (string, error) { return bridges.ServerID(ctx, d.Store) },
		DataDir: d.Config.DataDir, Secret: d.Secret})
	if d.Jobs != nil {
		d.Job("fax archive", h.s.RunArchiveJob)
	}
	r := d.Router
	r.Get("/api/fax/boxes", h.listBoxes, d.RequireAuth)
	r.Post("/api/fax/boxes", h.createBox, d.RequirePermission("fax.edit"))
	r.Get("/api/fax/boxes/{id}", h.getBox, d.RequireAuth)
	r.Patch("/api/fax/boxes/{id}", h.updateBox, d.RequirePermission("fax.edit"))
	r.Delete("/api/fax/boxes/{id}", h.deleteBox, d.RequirePermission("fax.edit"))

	r.Get("/api/faxes", h.listFaxes, d.RequireAuth)
	r.Post("/api/faxes", h.send, d.RequireAuth, kit.Upload(uploadLimit))
	r.Post("/api/faxes/preview", h.preview, d.RequireAuth, kit.Upload(uploadLimit))
	r.Post("/api/faxes/delete", h.deleteMany, d.RequireAuth)
	r.Get("/api/faxes/{id}", h.getFax, d.RequireAuth)
	r.Delete("/api/faxes/{id}", h.deleteOne, d.RequireAuth)
	r.Get("/api/faxes/{id}/document", h.document, d.RequireAuth)
	r.Get("/api/faxes/{id}/pages/{page}", h.page, d.RequireAuth)
	r.Post("/api/faxes/{id}/read", h.markRead, d.RequireAuth)
	r.Post("/api/faxes/{id}/unread", h.markUnread, d.RequireAuth)
	r.Post("/api/faxes/{id}/forward", h.forward, d.RequireAuth)
	r.Post("/api/faxes/{id}/retry", h.retry, d.RequireAuth)
	r.Post("/api/faxes/{id}/cancel", h.cancel, d.RequireAuth)

	r.Get("/api/fax/limits", h.limits, d.RequireAuth)
	r.Get("/api/fax/detection", h.listDetection, d.RequirePermission("number.view"))
	r.Put("/api/fax/detection/{did}", h.setDetection, d.RequirePermission("number.edit"))
	r.Delete("/api/fax/detection/{did}", h.deleteDetection, d.RequirePermission("number.edit"))
	r.Get("/api/users/{id}/fax", h.getPerson, d.RequirePermission("number.view"))
	r.Put("/api/users/{id}/fax", h.setPerson, d.RequirePermission("number.edit"))
	r.Delete("/api/users/{id}/fax", h.deletePerson, d.RequirePermission("number.edit"))
	r.Get("/api/fax/detection/lines", h.listLineDetection, d.RequirePermission("number.view"))
	r.Put("/api/fax/detection/lines/{trunk}", h.setLineDetection, d.RequirePermission("number.edit"))
	r.Delete("/api/fax/detection/lines/{trunk}", h.deleteLineDetection, d.RequirePermission("number.edit"))

	need := d.RequirePermission("server.config")
	r.Get("/api/fax/settings", h.getSettings, need)
	// A browser session proves the password again before a change; an API
	// token with server.config does not (decision P26).
	r.Patch("/api/fax/settings", h.setSettings, need, a.StepUpForSessions)
	registerMail(d, h)
	registerPrinters(d, h)
}

// fail answers an error: a refusal of the fax or calling store with its
// code, anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := fax.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// ensure makes the boxes of people and departments that have none yet,
// so a person new to the server finds their own box without an admin.
func (h *handlers) ensure(w http.ResponseWriter, r *http.Request) bool {
	if err := h.s.Ensure(r.Context()); err != nil {
		routeutil.Internal(w, r, "make boxes", err)
		return false
	}
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func accountID(r *http.Request) int64 {
	if p := authn.From(r); p != nil {
		return p.Account.ID
	}
	return 0
}

// readerID is the account whose own boxes the request reaches: its own, 0
// for a scoped API token that names no permission for faxes.
func readerID(r *http.Request) int64 {
	g := authn.Grants(r)
	for _, p := range []string{"fax.view", "fax.send", "fax.edit"} {
		if g.ActsForSelfWith(p) {
			return accountID(r)
		}
	}
	return 0
}

// reaches reports whether the request's permissions reach box b
// (fax.Reaches, which the live audience of its faxes asks too): by
// decision P107 fax.edit reaches every box of its departments, fax.view
// their department and shared boxes. A person's own box is read by that
// person only, besides fax.edit.
func reaches(r *http.Request, b fax.Box) bool {
	return fax.Reaches(authn.Grants(r), b)
}

// box reads a box the request may see: one it reads, or one its
// permissions reach (reaches). Anything else answers 404.
func (h *handlers) box(w http.ResponseWriter, r *http.Request, id int64) (fax.Box, bool) {
	b, err := fax.GetBox(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read box", err)
		return b, false
	}
	if reaches(r, b) {
		return b, true
	}
	reads, err := fax.Reads(r.Context(), h.d.Store, readerID(r), b)
	if err != nil {
		routeutil.Internal(w, r, "read box", err)
		return b, false
	}
	if !reads {
		fail(w, r, "", fax.ErrBoxNotFound)
		return b, false
	}
	return b, true
}

func (h *handlers) pathBox(w http.ResponseWriter, r *http.Request) (fax.Box, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", fax.ErrBoxNotFound)
		return fax.Box{}, false
	}
	return h.box(w, r, id)
}

// editable checks fax.edit in a department for a box of kind: a box the
// request does not reach answers 404, one it reaches without fax.edit
// 403. A person's box is reached by its person, who may not change it.
func (h *handlers) editable(w http.ResponseWriter, r *http.Request, department int64, kind string) bool {
	if mayEdit(r, fax.Box{DepartmentID: department, Kind: kind}) {
		return true
	}
	if authn.Grants(r).HasIn("fax.view", department) && kind != fax.KindUser {
		routeutil.Forbidden(w, r, "fax.edit")
	} else {
		fail(w, r, "", fax.ErrBoxNotFound)
	}
	return false
}

func (h *handlers) listBoxes(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok || !h.ensure(w, r) {
		return
	}
	// sendable=true lists the boxes the request may send from instead: the
	// ones it reads itself and those of departments where send takes them
	// (box and sendable: fax.send, and fax.view or fax.edit)
	scope := authn.Grants(r).Scope("fax.view")
	edit := authn.Grants(r).Scope("fax.edit")
	own := true
	switch r.URL.Query().Get("sendable") {
	case "", "false":
	case "true":
		scope = sendScope(authn.Grants(r))
		edit = access.Scope{}
		own = sendsOwnBoxes(r)
	default:
		routeutil.BadFilter(w, r, "sendable")
		return
	}
	f := fax.BoxFilter{Scope: scope, EditScope: edit, AccountID: readerID(r), Kind: r.URL.Query().Get("kind"), Sending: r.URL.Query().Get("sendable") == "true"}
	if !mineOnly(w, r, &f.Scope, &f.EditScope) {
		return
	}
	if !own {
		// A token that may not send from the boxes its account reads lists only fax.send's departments
		f.AccountID = 0
	}
	if v := r.URL.Query().Get("department_id"); v != "" {
		if f.DepartmentID, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	if f.Kind != "" && f.Kind != fax.KindUser && f.Kind != fax.KindDepartment && f.Kind != fax.KindShared {
		routeutil.BadFilter(w, r, "kind")
		return
	}
	items, total, err := fax.ListBoxes(r.Context(), h.d.Store, f, limit, offset)
	if err == nil {
		err = h.withAllowed(r, items)
	}
	if err != nil {
		routeutil.Internal(w, r, "list boxes", err)
		return
	}
	kit.OK(w, r, kit.Page[fax.Box]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// sendScope is where the send route takes the department and shared
// boxes: departments with fax.send and with fax.view or fax.edit. A
// person's own box is never in it.
func sendScope(g *access.Grants) access.Scope {
	send, view, edit := g.Scope("fax.send"), g.Scope("fax.view"), g.Scope("fax.edit")
	if send.All && (view.All || edit.All) {
		return access.Scope{All: true}
	}
	var ids []int64
	if send.All {
		ids = append(slices.Clone(view.IDs), edit.IDs...)
	} else {
		for _, d := range send.IDs {
			if view.Contains(d) || edit.Contains(d) {
				ids = append(ids, d)
			}
		}
	}
	slices.Sort(ids)
	return access.Scope{IDs: slices.Compact(ids)}
}

func (h *handlers) getBox(w http.ResponseWriter, r *http.Request) {
	if b, ok := h.pathBox(w, r); ok {
		h.answerBox(w, r, b, http.StatusOK)
	}
}

// answerBox answers a box with what the request may do with it.
func (h *handlers) answerBox(w http.ResponseWriter, r *http.Request, b fax.Box, status int) {
	boxes := []fax.Box{b}
	if err := h.withAllowed(r, boxes); err != nil {
		routeutil.Internal(w, r, "read box", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, boxes[0])
		return
	}
	kit.OK(w, r, boxes[0])
}

type boxFields struct {
	DepartmentID *string   `json:"department_id"`
	Name         *string   `json:"name"`
	Kind         *string   `json:"kind"`
	ExtensionID  *string   `json:"extension_id"`
	Number       *string   `json:"number"`
	FaxNumber    *string   `json:"fax_number"`
	StationID    *string   `json:"station_id"`
	Header       *string   `json:"header"`
	MailTo       *[]string `json:"mail_to"`
	MailMembers  *bool     `json:"mail_members"`
	MemberIDs    *[]string `json:"member_ids"`
	// PrinterID is the printer received faxes are printed on, "" for none.
	PrinterID *string `json:"printer_id"`
}

func (f boxFields) apply(b *fax.Box) error {
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		b.DepartmentID = id
	}
	if f.Name != nil {
		b.Rename(*f.Name)
	}
	if f.Kind != nil {
		b.Kind = *f.Kind
	}
	if f.ExtensionID != nil {
		if *f.ExtensionID == "" {
			b.ExtensionID = nil
		} else {
			id, ok := routeutil.ParseID(*f.ExtensionID)
			if !ok {
				return fax.ErrExtensionInvalid
			}
			b.ExtensionID = &id
		}
	}
	if f.Number != nil {
		b.Number = *f.Number
	}
	if f.FaxNumber != nil {
		b.FaxNumber = *f.FaxNumber
	}
	if f.StationID != nil {
		b.StationID = *f.StationID
	}
	if f.Header != nil {
		b.Header = *f.Header
	}
	if f.MailTo != nil {
		b.MailTo = *f.MailTo
	}
	if f.MailMembers != nil {
		b.MailMembers = *f.MailMembers
	}
	if f.MemberIDs != nil {
		b.MemberIDs = *f.MemberIDs
	}
	if f.PrinterID != nil {
		if b.PrinterID = nil; *f.PrinterID != "" {
			id, ok := routeutil.ParseID(*f.PrinterID)
			if !ok {
				return fax.ErrPrinterNotFound
			}
			b.PrinterID = &id
		}
	}
	return nil
}

func (h *handlers) createBox(w http.ResponseWriter, r *http.Request) {
	var in boxFields
	if !kit.Bind(w, r, &in) {
		return
	}
	b := fax.Box{MailMembers: true, Kind: fax.KindDepartment}
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	// Only a name and who reads the box are needed: a person's box is of
	// their extension's department, any other of the default one.
	if b.DepartmentID == 0 && b.Kind == fax.KindUser && b.ExtensionID != nil {
		x, err := calling.GetExtension(r.Context(), h.d.Store, *b.ExtensionID)
		if err != nil {
			fail(w, r, "", fax.ErrExtensionInvalid)
			return
		}
		b.DepartmentID = x.DepartmentID
	}
	if b.DepartmentID == 0 {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		b.DepartmentID = dept
	}
	// A department out of reach is refused like the other create routes
	// refuse it: there is no box yet whose existence a 404 would hide.
	if !authn.Grants(r).HasIn("fax.edit", b.DepartmentID) {
		routeutil.Forbidden(w, r, "fax.edit")
		return
	}
	var id int64
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if id, err = fax.CreateBox(r.Context(), tx, b, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_box.created", TargetType: "fax_box", TargetID: idText(id),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name, "kind": b.Kind, "number": b.Number}})
	})
	if err != nil {
		fail(w, r, "create box", err)
		return
	}
	h.s.Changed(r.Context())
	got, err := fax.GetBox(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read box", err)
		return
	}
	h.answerBox(w, r, got, http.StatusCreated)
}

func (h *handlers) updateBox(w http.ResponseWriter, r *http.Request) {
	b, ok := h.pathBox(w, r)
	if !ok || !h.editable(w, r, b.DepartmentID, b.Kind) {
		return
	}
	var in boxFields
	if !kit.Bind(w, r, &in) {
		return
	}
	before := b.DepartmentID
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	if b.DepartmentID != before && !h.editable(w, r, b.DepartmentID, b.Kind) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := fax.UpdateBox(r.Context(), tx, b, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_box.updated", TargetType: "fax_box", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name}})
	})
	if err != nil {
		fail(w, r, "update box", err)
		return
	}
	h.s.WakePrints()
	h.s.Changed(r.Context())
	got, err := fax.GetBox(r.Context(), h.d.Store, b.ID)
	if err != nil {
		routeutil.Internal(w, r, "read box", err)
		return
	}
	h.answerBox(w, r, got, http.StatusOK)
}

func (h *handlers) deleteBox(w http.ResponseWriter, r *http.Request) {
	b, ok := h.pathBox(w, r)
	if !ok || !h.editable(w, r, b.DepartmentID, b.Kind) {
		return
	}
	// A person's or department's own box goes with them.
	if b.Automatic {
		fail(w, r, "", fax.ErrBoxAutomatic)
		return
	}
	var folders []string
	var rel calling.Released
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if folders, rel, err = fax.DeleteBox(r.Context(), tx, b.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_box.deleted", TargetType: "fax_box", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name, "faxes": len(folders), "cleared": rel.Cleared, "deleted": rel.Deleted}})
	})
	if err != nil {
		fail(w, r, "delete box", err)
		return
	}
	h.s.RemoveFolders(folders)
	h.s.Changed(r.Context())
	kit.OK(w, r, nil)
}

// Faxes.

func (h *handlers) listFaxes(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := fax.FaxFilter{Scope: authn.Grants(r).Scope("fax.view"), EditScope: authn.Grants(r).Scope("fax.edit"), AccountID: readerID(r),
		Direction: q.Get("direction"), Status: q.Get("status"),
		Unread: q.Get("unread") == "1" || q.Get("unread") == "true"}
	if !mineOnly(w, r, &f.Scope, &f.EditScope) {
		return
	}
	if v := q.Get("box_id"); v != "" {
		if f.BoxID, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "box_id")
			return
		}
	}
	if f.Direction != "" && f.Direction != fax.DirectionIn && f.Direction != fax.DirectionOut {
		routeutil.BadFilter(w, r, "direction")
		return
	}
	switch f.Status {
	case "", fax.StatusReceiving, fax.StatusReceived, fax.StatusQueued, fax.StatusSending, fax.StatusSent, fax.StatusFailed, fax.StatusCancelled:
	default:
		routeutil.BadFilter(w, r, "status")
		return
	}
	items, total, err := fax.ListFaxes(r.Context(), h.d.Store, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list faxes", err)
		return
	}
	items, err = h.withRetryable(r, h.s.OverlayAll(items))
	if err != nil {
		routeutil.Internal(w, r, "list faxes", err)
		return
	}
	kit.OK(w, r, kit.Page[fax.Fax]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// fax reads a fax whose box the request may see.
func (h *handlers) fax(w http.ResponseWriter, r *http.Request, id int64) (fax.Fax, fax.Box, bool) {
	f, err := fax.GetFax(r.Context(), h.d.Store, id)
	if err == nil && f.Status == fax.StatusConnecting {
		// Nobody sees a fax received before its first page began.
		err = fax.ErrFaxNotFound
	}
	if err != nil {
		fail(w, r, "read fax", err)
		return f, fax.Box{}, false
	}
	b, err := fax.GetBox(r.Context(), h.d.Store, f.BoxID)
	if err != nil {
		fail(w, r, "read box", err)
		return f, b, false
	}
	if reaches(r, b) {
		return f, b, true
	}
	reads, err := fax.Reads(r.Context(), h.d.Store, readerID(r), b)
	if err != nil {
		routeutil.Internal(w, r, "read box", err)
		return f, b, false
	}
	if !reads {
		fail(w, r, "", fax.ErrFaxNotFound)
		return f, b, false
	}
	return f, b, true
}

func (h *handlers) pathFax(w http.ResponseWriter, r *http.Request) (fax.Fax, fax.Box, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", fax.ErrFaxNotFound)
		return fax.Fax{}, fax.Box{}, false
	}
	return h.fax(w, r, id)
}

func (h *handlers) getFax(w http.ResponseWriter, r *http.Request) {
	if f, _, ok := h.pathFax(w, r); ok {
		h.answerFax(w, r, http.StatusOK, f)
	}
}

// mayDelete reports whether the request may delete a fax, received or
// sent: fax.edit in its box's department, or reading the box itself. Like
// sending, the boxes one reads are a session's to change; an API token
// changes them only when it holds fax.send (sendsOwnBoxes), so a token
// made to read faxes deletes none.
func (h *handlers) mayDelete(r *http.Request, b fax.Box) (bool, error) {
	if mayDeleteFaxes(r, b, false) {
		return true, nil
	}
	reads, err := fax.Reads(r.Context(), h.d.Store, readerID(r), b)
	return mayDeleteFaxes(r, b, reads), err
}

func (h *handlers) deleteOne(w http.ResponseWriter, r *http.Request) {
	f, b, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	may, err := h.mayDelete(r, b)
	if err != nil {
		routeutil.Internal(w, r, "delete fax", err)
		return
	}
	if !may {
		routeutil.Forbidden(w, r, "fax.edit")
		return
	}
	err = h.s.Delete(r.Context(), []fax.Fax{f}, func(tx *store.Tx, f fax.Fax) error {
		return audit(r, tx, auditlog.Entry{Action: "fax.deleted", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": f.BoxName, "direction": f.Direction}})
	})
	if err != nil {
		fail(w, r, "delete fax", err)
		return
	}
	kit.OK(w, r, nil)
}

type deleteBody struct {
	IDs []string `json:"ids"`
}

func (h *handlers) deleteMany(w http.ResponseWriter, r *http.Request) {
	var in deleteBody
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.fax_ids_invalid", "fax_ids_invalid")
		return
	}
	var list []fax.Fax
	seen := map[int64]bool{}
	for _, s := range in.IDs {
		id, ok := routeutil.ParseID(s)
		if !ok {
			fail(w, r, "", fax.ErrFaxNotFound)
			return
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		f, b, ok := h.fax(w, r, id)
		if !ok {
			return
		}
		may, err := h.mayDelete(r, b)
		if err != nil {
			routeutil.Internal(w, r, "delete faxes", err)
			return
		}
		if !may {
			routeutil.Forbidden(w, r, "fax.edit")
			return
		}
		list = append(list, f)
	}
	err := h.s.Delete(r.Context(), list, func(tx *store.Tx, f fax.Fax) error {
		return audit(r, tx, auditlog.Entry{Action: "fax.deleted", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": f.BoxName, "direction": f.Direction, "bulk": true}})
	})
	if err != nil {
		fail(w, r, "delete faxes", err)
		return
	}
	kit.OK(w, r, map[string]int{"deleted": len(list)})
}

// document answers a fax's PDF. A person who reads the box opens a
// received fax with it, which marks it read.
func (h *handlers) document(w http.ResponseWriter, r *http.Request) {
	f, b, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	data, err := h.s.Document(r.Context(), f)
	if err != nil {
		fail(w, r, "read document", err)
		return
	}
	if f.Direction == fax.DirectionIn && f.ReadAt.IsZero() {
		if reads, err := fax.Reads(r.Context(), h.d.Store, readerID(r), b); err == nil && reads {
			if fax.MarkRead(r.Context(), h.d.Store, f.ID, h.a.Now()) == nil {
				h.s.Notify(r.Context(), "read", f)
			}
		}
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="fax-%d.pdf"`, disposition, f.ID))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (h *handlers) markRead(w http.ResponseWriter, r *http.Request) {
	f, _, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	if f.Direction == fax.DirectionIn && f.ReadAt.IsZero() {
		if err := fax.MarkRead(r.Context(), h.d.Store, f.ID, h.a.Now()); err != nil {
			routeutil.Internal(w, r, "mark read", err)
			return
		}
		h.s.Notify(r.Context(), "read", f)
	}
	got, err := fax.GetFax(r.Context(), h.d.Store, f.ID)
	if err != nil {
		routeutil.Internal(w, r, "read fax", err)
		return
	}
	h.answerFax(w, r, http.StatusOK, got)
}

// sendsOwnBoxes reports whether the request may send from the boxes its
// account reads without fax.send: a session may, and a token only when it
// holds fax.send (a token made to read faxes sends none).
func sendsOwnBoxes(r *http.Request) bool {
	p := authn.From(r)
	if p == nil {
		return false
	}
	if t := p.Token; t != nil && !t.Full {
		return t.Purpose == "" && !t.ReadOnly && slices.Contains(t.Permissions, "fax.send")
	}
	return true
}

// sendsByPermission reports whether fax.send reaches box b, without
// reading it oneself: a department or shared box of a department where
// the request holds fax.send. A person's own box is sent from by that
// person only (decision P107). Sending, the preview and forwarding ask
// it.
func sendsByPermission(r *http.Request, b fax.Box) bool {
	return b.Kind != fax.KindUser && authn.Grants(r).HasIn("fax.send", b.DepartmentID)
}

// sendable checks that the request may send from a box: one it reads
// itself (sendsOwnBoxes), or a department or shared box with fax.send in
// its department. A person's own box is sent from by that person only
// (decision P107).
func (h *handlers) sendable(w http.ResponseWriter, r *http.Request, b fax.Box) bool {
	return h.allows(w, r, b, maySendFrom)
}

// allows runs one of the rules of allowed.go for a box, asking whether the
// account reads it only when the rule needs that, and answers 403 when it
// says no.
func (h *handlers) allows(w http.ResponseWriter, r *http.Request, b fax.Box, rule func(*http.Request, fax.Box, bool) bool) bool {
	if rule(r, b, false) {
		return true
	}
	reads, err := fax.Reads(r.Context(), h.d.Store, readerID(r), b)
	if err != nil {
		routeutil.Internal(w, r, "check box", err)
		return false
	}
	if !rule(r, b, reads) {
		routeutil.Forbidden(w, r, "fax.send")
		return false
	}
	return true
}

// sendBox is the box a fax goes out from, which the request must be
// allowed to send from (sendable): the one named, else the person's own,
// which the server makes when it is missing. Sending and the preview
// share it, so a preview shows what sending then does.
func (h *handlers) sendBox(w http.ResponseWriter, r *http.Request, boxID string) (fax.Box, bool) {
	var b fax.Box
	if boxID == "" {
		if !h.ensure(w, r) {
			return b, false
		}
		own, err := fax.OwnBox(r.Context(), h.d.Store, accountID(r))
		if err != nil {
			fail(w, r, "own box", err)
			return b, false
		}
		b = own
	} else {
		id, ok := routeutil.ParseID(boxID)
		if !ok {
			fail(w, r, "", fax.ErrBoxNotFound)
			return b, false
		}
		if b, ok = h.box(w, r, id); !ok {
			return b, false
		}
	}
	return b, h.sendable(w, r, b)
}

// send takes a multipart form: box_id, number, recipient_name, subject,
// note, cover and the file.
func (h *handlers) send(w http.ResponseWriter, r *http.Request) {
	form, uploads, ok := readForm(w, r)
	if !ok {
		return
	}
	b, ok := h.sendBox(w, r, form["box_id"])
	if !ok {
		return
	}
	p := authn.From(r)
	// The allowance is asked before the costly part and counted only when
	// the server takes the fax (#1486); someone signed in as a person
	// uses their own.
	counted := allowanceOf(r)
	rateLimited := func() {
		wait, err := h.s.SendWait(r.Context(), counted)
		if err != nil {
			routeutil.Internal(w, r, "send", err)
			return
		}
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(wait.Seconds()+0.999))))
		fail(w, r, "", fax.ErrRateLimited)
	}
	if wait, err := h.s.SendWait(r.Context(), counted); err != nil {
		routeutil.Internal(w, r, "send", err)
		return
	} else if wait > 0 {
		rateLimited()
		return
	}
	in := fax.SendInput{Box: b, AccountID: p.Account.ID, Language: h.d.I18n.Pick(r, p.Account.Language, h.d.DefaultLanguage()),
		Number: form["number"], RecipientName: form["recipient_name"], Subject: form["subject"], Note: form["note"],
		Cover: form["cover"] == "true" || form["cover"] == "1", Uploads: uploads, Holder: holderOf(r), CountFor: counted}
	f, err := h.s.Submit(r.Context(), in, func(tx *store.Tx, f fax.Fax) error {
		details := map[string]any{"box": b.Name, "to": f.RemoteNumber, "pages": f.Pages, "cover": f.Cover}
		if form["box_id"] == "" {
			details["own_box"] = true
		}
		if f.Status == fax.StatusSent {
			return audit(r, tx, auditlog.Entry{Action: "fax.sent_internal", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID, Details: details})
		}
		return audit(r, tx, auditlog.Entry{Action: "fax.queued", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID, Details: details})
	})
	if errors.Is(err, fax.ErrRateLimited) {
		// Another request of the same person took the last fax meanwhile.
		rateLimited()
		return
	}
	if err != nil {
		if errors.Is(err, fax.ErrBusy) {
			w.Header().Set("Retry-After", "10")
		}
		fail(w, r, "send fax", err)
		return
	}
	h.answerFax(w, r, http.StatusCreated, f)
}

// formFields are the text fields POST /api/faxes and its preview take,
// with their largest size.
var formFields = map[string]int{"box_id": 32, "number": 64, "recipient_name": 400, "subject": 600, "note": 8000, "cover": 8, "width": 8}

// maxFiles is how many documents one fax takes; their pages follow each
// other in the order of the form.
const maxFiles = 20

// readForm reads the multipart form of a fax to send.
func readForm(w http.ResponseWriter, r *http.Request) (map[string]string, [][]byte, bool) {
	bad := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.fax_form_invalid", "fax_form_invalid")
	}
	tooLarge := func() {
		routeutil.Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.fax_upload_too_large", "fax_upload_too_large")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		bad()
		return nil, nil, false
	}
	form := map[string]string{}
	var uploads [][]byte
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return form, uploads, true
		}
		if err != nil {
			var mb *http.MaxBytesError
			if errors.As(err, &mb) {
				tooLarge()
			} else {
				bad()
			}
			return nil, nil, false
		}
		name := part.FormName()
		if name == "file" {
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, io.LimitReader(part, uploadLimit+1)); err != nil {
				var mb *http.MaxBytesError
				if errors.As(err, &mb) {
					tooLarge()
				} else {
					bad()
				}
				return nil, nil, false
			}
			if len(uploads) == maxFiles {
				bad()
				return nil, nil, false
			}
			if buf.Len() > 0 {
				uploads = append(uploads, buf.Bytes())
			}
			continue
		}
		max, known := formFields[name]
		if !known {
			bad()
			return nil, nil, false
		}
		raw, err := io.ReadAll(io.LimitReader(part, int64(max)+1))
		if err != nil || len(raw) > max {
			bad()
			return nil, nil, false
		}
		form[name] = strings.TrimSpace(string(raw))
	}
}

func (h *handlers) outFax(w http.ResponseWriter, r *http.Request) (fax.Fax, bool) {
	f, b, ok := h.pathFax(w, r)
	if !ok {
		return f, false
	}
	if f.Direction != fax.DirectionOut {
		fail(w, r, "", fax.ErrNotRetryable)
		return f, false
	}
	return f, h.resendable(w, r, b)
}

// resendable checks that the request may send a fax of a box again or
// stop it: whoever may send from the box, and fax.edit in its department,
// which helps when a fax fails (decision P107).
func (h *handlers) resendable(w http.ResponseWriter, r *http.Request, b fax.Box) bool {
	return h.allows(w, r, b, mayResend)
}

func (h *handlers) retry(w http.ResponseWriter, r *http.Request) {
	f, ok := h.outFax(w, r)
	if !ok {
		return
	}
	got, err := h.s.Retry(r.Context(), f, accountID(r), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "fax.retried", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": f.BoxName, "to": f.RemoteNumber}})
	})
	if err != nil {
		fail(w, r, "retry fax", err)
		return
	}
	h.answerFax(w, r, http.StatusOK, got)
}

func (h *handlers) cancel(w http.ResponseWriter, r *http.Request) {
	f, b, ok := h.pathFax(w, r)
	if !ok || !h.resendable(w, r, b) {
		return
	}
	got, err := h.s.Cancel(r.Context(), f, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "fax.cancelled", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": f.BoxName, "to": f.RemoteNumber}})
	})
	if err != nil {
		fail(w, r, "cancel fax", err)
		return
	}
	h.answerFax(w, r, http.StatusOK, got)
}

// Limits, detection, settings.

type limitsAnswer struct {
	MaxUploadBytes    int      `json:"max_upload_bytes"`
	MaxPages          int      `json:"max_pages"`
	PDF               bool     `json:"pdf"`
	Types             []string `json:"types"`
	CoverPlaceholders []string `json:"cover_placeholders"`
	// Forward is where a fax may be forwarded by mail (any, domains,
	// off), so pages offer forwarding only where it works.
	Forward          string   `json:"forward"`
	ForwardDomains   []string `json:"forward_domains"`
	ForwardAddresses int      `json:"forward_addresses"`
}

func (h *handlers) limits(w http.ResponseWriter, r *http.Request) {
	set := h.s.Settings()
	types := []string{string(document.KindPNG), string(document.KindJPEG), string(document.KindGIF), string(document.KindWebP),
		string(document.KindBMP), string(document.KindTIFF)}
	pdf := h.s.PDFSupported()
	if pdf {
		types = append([]string{string(document.KindPDF)}, types...)
	}
	kit.OK(w, r, limitsAnswer{MaxUploadBytes: set.MaxUploadBytes, MaxPages: set.MaxPages, PDF: pdf, Types: types, CoverPlaceholders: fax.CoverPlaceholders,
		Forward: set.Forward, ForwardDomains: set.ForwardDomainList, ForwardAddresses: set.ForwardAddresses})
}

func (h *handlers) listDetection(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := fax.ListDetection(r.Context(), h.d.Store, authn.Grants(r).Scope("number.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list detection", err)
		return
	}
	kit.OK(w, r, kit.Page[fax.Detection]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// did reads a DID for a change of its detection: number.edit in its
// department, 404 where number.view does not reach.
func (h *handlers) did(w http.ResponseWriter, r *http.Request) (calling.DID, bool) {
	id, ok := routeutil.ParseID(r.PathValue("did"))
	if !ok {
		fail(w, r, "", fax.ErrDIDNotFound)
		return calling.DID{}, false
	}
	d, err := calling.GetDID(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read did", err)
		return d, false
	}
	g := authn.Grants(r)
	if !g.HasIn("number.view", d.DepartmentID) && !g.HasIn("number.edit", d.DepartmentID) {
		fail(w, r, "", fax.ErrDIDNotFound)
		return d, false
	}
	if !g.HasIn("number.edit", d.DepartmentID) {
		routeutil.Forbidden(w, r, "number.edit")
		return d, false
	}
	return d, true
}

type detectionBody struct {
	BoxID string `json:"box_id"`
}

func (h *handlers) setDetection(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r)
	if !ok {
		return
	}
	var in detectionBody
	if !kit.BindOptional(w, r, &in) {
		return
	}
	var b fax.Box
	if in.BoxID == "" {
		// Without a box: the person's own when the number leads straight
		// to one, else the box of the number's department.
		if !h.ensure(w, r) {
			return
		}
		picked, err := fax.DetectionBox(r.Context(), h.d.Store, d)
		if err != nil {
			fail(w, r, "pick box", err)
			return
		}
		// The own box of the person the number leads to takes their
		// faxes without the request reading it; any other box it picks
		// must be one the request may choose.
		if picked.Kind == fax.KindUser {
			b = picked
		} else if b, ok = h.box(w, r, picked.ID); !ok {
			return
		}
	} else {
		id, ok := routeutil.ParseID(in.BoxID)
		if !ok {
			fail(w, r, "", fax.ErrBoxNotFound)
			return
		}
		if b, ok = h.box(w, r, id); !ok {
			return
		}
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		set := fax.SetDetection
		if in.BoxID == "" {
			// A box the server picked follows the number from now on.
			set = fax.PickDetection
		}
		if err := set(r.Context(), tx, d, b, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_detection.set", TargetType: "did", TargetID: idText(d.ID), DepartmentID: d.DepartmentID,
			Details: map[string]any{"did": d.Number, "box": b.Name, "picked": in.BoxID == ""}})
	})
	if err != nil {
		fail(w, r, "set detection", err)
		return
	}
	h.s.Changed(r.Context())
	x, _, err := fax.GetDetection(r.Context(), h.d.Store, d.ID)
	if err != nil {
		routeutil.Internal(w, r, "read detection", err)
		return
	}
	kit.OK(w, r, x)
}

func (h *handlers) deleteDetection(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		removed, err := fax.DeleteDetection(r.Context(), tx, d.ID)
		if err != nil {
			return err
		}
		if !removed {
			return fax.ErrDIDNotFound
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_detection.removed", TargetType: "did", TargetID: idText(d.ID), DepartmentID: d.DepartmentID,
			Details: map[string]any{"did": d.Number}})
	})
	if err != nil {
		fail(w, r, "remove detection", err)
		return
	}
	h.s.Changed(r.Context())
	kit.OK(w, r, nil)
}

func (h *handlers) listLineDetection(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := fax.ListLineDetection(r.Context(), h.d.Store, authn.Grants(r).Scope("number.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list line detection", err)
		return
	}
	kit.OK(w, r, kit.Page[fax.LineDetection]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// line reads a trunk for a change of its fax detection. The detection
// takes the calls of every department that may use the trunk, so a change
// needs number.edit in all of them (fax.LineCovered): a department admin
// of a shared trunk cannot send the other departments' faxes into a box
// of their own. A trunk number.view and number.edit reach in none of its
// departments answers 404.
func (h *handlers) line(w http.ResponseWriter, r *http.Request) (calling.Trunk, bool) {
	id, ok := routeutil.ParseID(r.PathValue("trunk"))
	if !ok {
		fail(w, r, "", calling.ErrTrunkNotFound)
		return calling.Trunk{}, false
	}
	t, err := calling.GetTrunk(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read trunk", err)
		return t, false
	}
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read trunk", err)
		return t, false
	}
	g := authn.Grants(r)
	edit := g.Scope("number.edit")
	if !calling.TrunkVisible(t, g.Scope("number.view"), multi) && !calling.TrunkVisible(t, edit, multi) {
		fail(w, r, "", calling.ErrTrunkNotFound)
		return t, false
	}
	if !fax.LineCovered(edit, t) {
		fail(w, r, "", fax.ErrLineNotCovered)
		return t, false
	}
	return t, true
}

func (h *handlers) setLineDetection(w http.ResponseWriter, r *http.Request) {
	t, ok := h.line(w, r)
	if !ok {
		return
	}
	var in detectionBody
	if !kit.Bind(w, r, &in) {
		return
	}
	id, ok := routeutil.ParseID(in.BoxID)
	if !ok {
		fail(w, r, "", fax.ErrBoxNotFound)
		return
	}
	b, ok := h.box(w, r, id)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := fax.SetLineDetection(r.Context(), tx, t, b, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_detection.set", TargetType: "trunk", TargetID: idText(t.ID), DepartmentID: b.DepartmentID,
			Details: map[string]any{"line": t.Name, "box": b.Name}})
	})
	if err != nil {
		fail(w, r, "set line detection", err)
		return
	}
	h.s.Changed(r.Context())
	x, _, err := fax.GetLineDetection(r.Context(), h.d.Store, t.ID)
	if err != nil {
		routeutil.Internal(w, r, "read line detection", err)
		return
	}
	kit.OK(w, r, x)
}

func (h *handlers) deleteLineDetection(w http.ResponseWriter, r *http.Request) {
	t, ok := h.line(w, r)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		x, found, err := fax.GetLineDetection(r.Context(), tx, t.ID)
		if err != nil {
			return err
		}
		if !found {
			return calling.ErrTrunkNotFound
		}
		if _, err := fax.DeleteLineDetection(r.Context(), tx, t.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_detection.removed", TargetType: "trunk", TargetID: idText(t.ID), DepartmentID: x.DepartmentID,
			Details: map[string]any{"line": t.Name}})
	})
	if err != nil {
		fail(w, r, "remove line detection", err)
		return
	}
	h.s.Changed(r.Context())
	kit.OK(w, r, nil)
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	set, err := fax.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	h.answerSettings(w, r, set)
}

// settingsOut are the settings with how the archive's last run went.
type settingsOut struct {
	fax.Settings
	Archive copies.Status `json:"archive"`
}

// archiveFailed and removalFailed stand for the errors for a reader without
// backup.view from a system role: the error may name the target's path,
// host or bucket, which only backup.view shows.
const (
	archiveFailed = "The last archive run failed."
	removalFailed = "Copies could not be removed."
)

func (h *handlers) answerSettings(w http.ResponseWriter, r *http.Request, set fax.Settings) {
	st, err := fax.ReadArchiveStatus(r.Context(), h.d.Store, h.a.Now())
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

type settingsFields struct {
	ECM            *bool   `json:"ecm"`
	MaxRateBPS     *int    `json:"max_rate_bps"`
	T38            *bool   `json:"t38"`
	AdapterT38     *bool   `json:"adapter_t38"`
	Resolution     *string `json:"resolution"`
	RetentionDays  *int    `json:"retention_days"`
	MaxUploadBytes *int    `json:"max_upload_bytes"`
	MaxPages       *int    `json:"max_pages"`
	Attempts       *int    `json:"attempts"`
	RetryMinutes   *int    `json:"retry_minutes"`
	DetectSeconds  *int    `json:"detect_seconds"`
	// MaxFaxesPer10Minutes limits a person's faxes from the console or
	// the API.
	MaxFaxesPer10Minutes *int    `json:"max_faxes_per_10_minutes"`
	CoverTemplate        *string `json:"cover_template"`
	// DetectNewNumbers is what newly entered numbers do; numbers entered
	// before keep what they have.
	DetectNewNumbers *string `json:"detect_new_numbers"`
	// Forward says where a fax may be forwarded by mail; ForwardDomains
	// are the domains of "domains", as typed.
	Forward          *string   `json:"forward"`
	ForwardDomains   *[]string `json:"forward_domains"`
	ForwardAddresses *int      `json:"forward_addresses"`
	ForwardsPerHour  *int      `json:"forwards_per_hour"`
	// The backup target faxes are copied to, from which age, and whether
	// the copies stay when the retention deletes the faxes.
	ArchiveTargetID  *string `json:"archive_target_id"`
	ArchiveAfterDays *int    `json:"archive_after_days"`
	ArchiveKeep      *bool   `json:"archive_keep"`
}

func (h *handlers) setSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsFields
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	set, err := fax.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	before := set
	changed := []string{}
	setBool := func(dst *bool, v *bool, name string) {
		if v != nil && *v != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	setInt := func(dst *int, v *int, name string) {
		if v != nil && *v != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	setBool(&set.ECM, in.ECM, "ecm")
	setInt(&set.MaxRateBPS, in.MaxRateBPS, "max_rate_bps")
	setBool(&set.T38, in.T38, "t38")
	setBool(&set.AdapterT38, in.AdapterT38, "adapter_t38")
	if in.Resolution != nil && *in.Resolution != set.Resolution {
		set.Resolution = *in.Resolution
		changed = append(changed, "resolution")
	}
	setInt(&set.RetentionDays, in.RetentionDays, "retention_days")
	setInt(&set.MaxUploadBytes, in.MaxUploadBytes, "max_upload_bytes")
	setInt(&set.MaxPages, in.MaxPages, "max_pages")
	setInt(&set.Attempts, in.Attempts, "attempts")
	setInt(&set.RetryMinutes, in.RetryMinutes, "retry_minutes")
	setInt(&set.DetectSeconds, in.DetectSeconds, "detect_seconds")
	setInt(&set.MaxFaxesPer10Minutes, in.MaxFaxesPer10Minutes, "max_faxes_per_10_minutes")
	if in.CoverTemplate != nil && *in.CoverTemplate != set.CoverTemplate {
		set.CoverTemplate = *in.CoverTemplate
		changed = append(changed, "cover_template")
	}
	if in.DetectNewNumbers != nil && *in.DetectNewNumbers != set.DetectNewNumbers {
		set.DetectNewNumbers = *in.DetectNewNumbers
		changed = append(changed, "detect_new_numbers")
	}
	if in.Forward != nil && *in.Forward != set.Forward {
		set.Forward = *in.Forward
		changed = append(changed, "forward")
	}
	if in.ForwardDomains != nil {
		list := fax.ForwardDomainsOf(*in.ForwardDomains)
		if bad := fax.BadForwardDomain(list); bad != "" {
			// Name the entry, so the person knows what to change
			kit.FailCode(w, r, http.StatusUnprocessableEntity, kit.T(r, "api_errors.fax_forward_domain_invalid", kit.Vars{"domain": bad}),
				"fax_forward_domain_invalid")
			return
		}
		if !slices.Equal(list, set.ForwardDomainList) {
			set.ForwardDomainList = list
			changed = append(changed, "forward_domains")
		}
	}
	setInt(&set.ForwardAddresses, in.ForwardAddresses, "forward_addresses")
	setInt(&set.ForwardsPerHour, in.ForwardsPerHour, "forwards_per_hour")
	if in.ArchiveTargetID != nil && *in.ArchiveTargetID != set.ArchiveTargetID {
		// The archive sends every fax to a backup target, so choosing one
		// takes the right to see them
		if !authn.Grants(r).HasSystem("backup.view") {
			routeutil.Forbidden(w, r, "backup.view")
			return
		}
		if set.ArchiveTargetID = *in.ArchiveTargetID; set.ArchiveTargetID != "" {
			id, ok := routeutil.ParseID(set.ArchiveTargetID)
			if ok {
				_, err = h.backups.CopyTarget(r.Context(), id)
			}
			if !ok || err != nil {
				fail(w, r, "", fax.ErrArchiveTarget)
				return
			}
		}
		changed = append(changed, "archive_target_id")
	}
	setInt(&set.ArchiveAfterDays, in.ArchiveAfterDays, "archive_after_days")
	setBool(&set.ArchiveKeep, in.ArchiveKeep, "archive_keep")
	keep := []authn.Keep{authn.KeepDays("retention_days", before.RetentionDays, set.RetentionDays),
		authn.KeepFlag("archive_keep", before.ArchiveKeep, set.ArchiveKeep),
		authn.KeepArchive("archive_target_id", before.ArchiveTargetID, set.ArchiveTargetID)}
	if set.RetentionDays >= 0 && !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
		return
	}
	details := map[string]any{"changed": changed}
	authn.KeepAudit(details, keep...)
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if before.ArchiveTargetID != "" && set.ArchiveTargetID == "" {
			st, err := fax.ReadArchiveStatus(r.Context(), tx, h.a.Now())
			if err != nil {
				return err
			}
			details["without_copy"] = st.WithoutCopy
		}
		if err := fax.SaveSettings(r.Context(), tx, set, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_settings.updated", TargetType: "settings", TargetID: "fax",
			Details: details})
	})
	if err != nil {
		fail(w, r, "save settings", err)
		return
	}
	h.s.Changed(r.Context())
	h.answerSettings(w, r, set)
}
