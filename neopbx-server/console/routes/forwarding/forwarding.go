// Package forwarding holds the routes of statuses and forwarding rules:
// the status of an extension, its forwarding settings per status, its
// forwarding exceptions and status schedule, the list of statuses, the
// feature code table and the names of the custom statuses.
// docs/forwarding.md describes them.
//
// A person reads and changes the status and forwarding of their own
// extension without a permission. Another extension's status needs
// to be in the account's directory (its own departments, those
// presence.view reaches, the published and shared ones) to read, and
// status.edit (or extension.edit) in its department to change; its
// forwarding needs
// status.edit or extension.view to read. An extension the permission does
// not reach answers 404.
package forwarding

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

type handlers struct {
	d *kit.Deps
	s *forwarding.Store
}

// Register adds the group's routes. The dial codes and the status names
// are settings of the whole server: a browser session proves the password
// again before it changes them, an API token with server.config does not
// (decisions P26 and P34, #370).
func Register(d *kit.Deps, a *authn.Service) {
	if d.Forwarding == nil || d.Store == nil {
		return
	}
	h := &handlers{d: d, s: d.Forwarding}
	r := d.Router
	r.Get("/api/me/status", h.myStatus, d.RequireAuth)
	r.Get("/api/statuses", h.listStatuses, d.RequireAuth)
	r.Get("/api/extensions/{id}/status", h.getStatus, d.RequireAuth)
	r.Put("/api/extensions/{id}/status", h.setStatus, d.RequireAuth)
	r.Get("/api/extensions/{id}/forwarding", h.getForwarding, d.RequireAuth)
	r.Patch("/api/extensions/{id}/forwarding", h.updateForwarding, d.RequireAuth)
	r.Put("/api/extensions/{id}/forwarding/calls/{case}", h.setForward, d.RequireAuth)
	r.Get("/api/extensions/{id}/forwarding/exceptions", h.listExceptions, d.RequireAuth)
	r.Post("/api/extensions/{id}/forwarding/exceptions", h.createException, d.RequireAuth)
	r.Patch("/api/extensions/{id}/forwarding/exceptions/{exception_id}", h.updateException, d.RequireAuth)
	r.Delete("/api/extensions/{id}/forwarding/exceptions/{exception_id}", h.deleteException, d.RequireAuth)
	r.Get("/api/extensions/{id}/forwarding/targets", h.listTargets, d.RequireAuth)
	r.Get("/api/extensions/{id}/status-schedule", h.listSchedule, d.RequireAuth)
	r.Post("/api/extensions/{id}/status-schedule", h.createSchedule, d.RequireAuth)
	r.Delete("/api/extensions/{id}/status-schedule/{entry_id}", h.deleteSchedule, d.RequireAuth)
	r.Get("/api/feature-codes", h.listCodes, d.RequireAuth)
	r.Patch("/api/feature-codes/{id}", h.updateCode, d.RequirePermission("server.config"), a.StepUpForSessions)
	r.Get("/api/status-settings", h.getSettings, d.RequireAuth)
	r.Patch("/api/status-settings", h.updateSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// The reach of a request on an extension.
const (
	readStatus = iota
	writeStatus
	readForwarding
	// writeRules is the status schedule and what a rule may name
	writeRules
	// writeForwarding decides where calls go, which may open a door
	writeForwarding
)

// extension reads the extension in the path and checks the request may
// do what it asks: its own extension always, another one by permission in
// the extension's department.
func (h *handlers) extension(w http.ResponseWriter, r *http.Request, need int) (calling.Extension, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", calling.ErrExtensionNotFound)
		return calling.Extension{}, false
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	if p := authn.From(r); p != nil && p.Grants.ActsForSelf() && x.AccountID != nil && *x.AccountID == p.Account.ID {
		// Not an admin's signed in as the person (doors.MayForward)
		if need == writeForwarding && p.Impersonator != nil {
			if err := doors.MayForward(r.Context(), h.d.Store, x.ID); err != nil {
				fail(w, r, "read", err)
				return x, false
			}
		}
		return x, true
	}
	g := authn.Grants(r)
	has := func(perms ...string) bool {
		for _, p := range perms {
			if g.HasIn(p, x.DepartmentID) {
				return true
			}
		}
		return false
	}
	sees := has("presence.view", "extension.view", "status.edit", "forwarding.edit", "extension.edit")
	ok := false
	switch need {
	case readStatus:
		// What a person does takes presence.view, or a place in the
		// account's directory (#2629)
		ok = has("presence.view")
	case readForwarding:
		// Whoever sets a status sees where the calls go with it
		ok = has("status.edit", "forwarding.edit", "extension.view", "extension.edit")
	case writeStatus:
		ok = has("status.edit", "extension.edit")
	case writeRules, writeForwarding:
		ok = has("forwarding.edit", "extension.edit")
	}
	if !ok && (!sees || need == readStatus) {
		// A status in the account's directory is seen, also without a
		// permission in its department.
		dir, err := h.directory(r)
		if err != nil {
			routeutil.Internal(w, r, "directory", err)
			return x, false
		}
		ok = need == readStatus && dir.Contains(x.DepartmentID)
		sees = sees || dir.Contains(x.DepartmentID)
	}
	switch {
	case ok && need == writeForwarding:
		if err := doors.MayForward(r.Context(), h.d.Store, x.ID); err != nil {
			fail(w, r, "read", err)
			return x, false
		}
		return x, true
	case ok:
		return x, true
	case sees:
		switch need {
		case writeForwarding, writeRules:
			routeutil.Forbidden(w, r, "forwarding.edit")
		case readStatus:
			routeutil.Forbidden(w, r, "presence.view")
		default:
			routeutil.Forbidden(w, r, "status.edit")
		}
	default:
		fail(w, r, "", calling.ErrExtensionNotFound)
	}
	return x, false
}

// directory is the departments whose statuses the account sees: those of the
// presence list (presence.World.SeenBy), published and shared ones included.
// A scoped token without presence.view sees none.
func (h *handlers) directory(r *http.Request) (access.Scope, error) { return directory(h.d, r) }

func directory(d *kit.Deps, r *http.Request) (access.Scope, error) {
	if d.Presence == nil {
		return access.Scope{}, nil
	}
	w, err := d.Presence.World(r.Context())
	if err != nil {
		return access.Scope{}, err
	}
	seen := w.SeenBy(authn.Grants(r))
	return access.Scope{All: seen.All, IDs: seen.IDs}, nil
}

// onCall returns the extensions that are on a call now.
func (h *handlers) onCall(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if h.d.PBX == nil {
		return out
	}
	calls, err := h.d.PBX.Calls(ctx)
	if err != nil {
		return out
	}
	for _, c := range calls {
		// Whoever handed a call on is no longer on it (decision P144)
		for _, ext := range c.OnCall() {
			out[ext] = true
		}
	}
	return out
}

func (h *handlers) answerStatus(w http.ResponseWriter, r *http.Request, id int64) {
	info, err := h.s.GetStatus(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	info.OnCall = h.onCall(r.Context())[idText(id)]
	kit.OK(w, r, info)
}

func (h *handlers) myStatus(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p == nil {
		routeutil.Forbidden(w, r, "")
		return
	}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err == nil && !found {
		if routeutil.RefuseTokenNotForSelf(w, r) {
			return
		}
		err = forwarding.ErrNoExtension
	}
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	h.answerStatus(w, r, x.ID)
}

func (h *handlers) listStatuses(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	status := forwarding.Status(r.URL.Query().Get("status"))
	if status != "" && !status.Valid() {
		routeutil.BadFilter(w, r, "status")
		return
	}
	scope, err := h.directory(r)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	items, total, err := h.s.ListStatuses(r.Context(), h.d.Store, scope, status, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	busy := h.onCall(r.Context())
	for i := range items {
		items[i].OnCall = busy[idText(items[i].ExtensionID)]
	}
	kit.OK(w, r, kit.Page[forwarding.StatusInfo]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getStatus(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, readStatus)
	if !ok {
		return
	}
	h.answerStatus(w, r, x.ID)
}

type statusBody struct {
	Status          string  `json:"status"`
	Message         *string `json:"message"`
	Until           *string `json:"until"`
	DurationSeconds *int    `json:"duration_seconds"`
	RevertTo        *string `json:"revert_to"`
}

func (h *handlers) setStatus(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, writeStatus)
	if !ok {
		return
	}
	var in statusBody
	if !kit.Bind(w, r, &in) {
		return
	}
	ch := forwarding.StatusChange{Status: forwarding.Status(in.Status), By: "api"}
	if in.Message != nil {
		ch.Message = *in.Message
	}
	if in.Until != nil && in.DurationSeconds != nil {
		fail(w, r, "", forwarding.ErrUntilInvalid)
		return
	}
	if in.Until != nil && *in.Until != "" {
		t, err := time.Parse(time.RFC3339, *in.Until)
		if err != nil {
			fail(w, r, "", forwarding.ErrUntilInvalid)
			return
		}
		ch.Until = t
	}
	if in.DurationSeconds != nil {
		if *in.DurationSeconds < 60 {
			fail(w, r, "", forwarding.ErrUntilInvalid)
			return
		}
		ch.Until = time.Now().Add(time.Duration(*in.DurationSeconds) * time.Second)
	}
	if in.RevertTo != nil {
		ch.RevertTo = forwarding.Status(*in.RevertTo)
	}
	var info forwarding.StatusInfo
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		before, err := h.s.SetStatus(r.Context(), tx, x.ID, ch)
		if err != nil {
			return err
		}
		details := map[string]any{"status": in.Status, "previous": string(before.Status), "message": ch.Message}
		if !ch.Until.IsZero() {
			details["until"] = ch.Until.UTC().Format("2006-01-02T15:04:05.000Z")
		}
		if err := audit(r, tx, auditlog.Entry{Action: "extension.status_changed", TargetType: "extension", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: details}); err != nil {
			return err
		}
		info, err = h.s.GetStatus(r.Context(), tx, x.ID)
		return err
	}); err != nil {
		fail(w, r, "set status", err)
		return
	}
	h.s.Changed()
	h.s.Publish(info, "api")
	// The answer says what was set; whether the person is on a call only to
	// who sees them
	if dir, err := h.directory(r); err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	} else if own := authn.From(r); dir.Contains(x.DepartmentID) || own != nil && own.Grants.ActsForSelf() && x.AccountID != nil && *x.AccountID == own.Account.ID {
		info.OnCall = h.onCall(r.Context())[idText(x.ID)]
	}
	kit.OK(w, r, info)
}

func (h *handlers) getForwarding(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, readForwarding)
	if !ok {
		return
	}
	h.answerForwarding(w, r, x)
}

type forwardingBody struct {
	MobileNumber  *string                   `json:"mobile_number"`
	MobileConfirm *bool                     `json:"mobile_confirm"`
	Custom1Name   *string                   `json:"custom_1_name"`
	Custom2Name   *string                   `json:"custom_2_name"`
	Profiles      []forwarding.Profile      `json:"profiles"`
	OfficeHours   *forwarding.HoursStatuses `json:"office_hours"`
	// ForwardedCaller: server, own or caller (#3188)
	ForwardedCaller *string `json:"forwarded_caller"`
	// PhoneOutside: server, on or off, for an extension without a person (#3260)
	PhoneOutside *string `json:"phone_forwards_outside"`
}

// forwardingAnswer is the forwarding settings with the lines on which a call
// that goes on outside shows our number although the caller's is chosen, here or
// on the server.
type forwardingAnswer struct {
	forwarding.Forwarding
	LinesWithOwnNumber []routeutil.NamedLine `json:"lines_with_own_number,omitempty"`
}

// answerForwarding answers the forwarding settings of x as they are now.
func (h *handlers) answerForwarding(w http.ResponseWriter, r *http.Request, x calling.Extension) {
	f, err := forwarding.GetForwarding(r.Context(), h.d.Store, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	x.ForwardedCaller = f.ForwardedCaller
	lines, err := routeutil.LinesWithOwnNumberOnly(r, h.d.Calling, x)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	kit.OK(w, r, forwardingAnswer{f, lines})
}

func (h *handlers) updateForwarding(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, writeForwarding)
	if !ok {
		return
	}
	var in forwardingBody
	if !kit.Bind(w, r, &in) {
		return
	}
	// A change made on a copy loaded before someone else's save is refused
	// (If-Match, #890)
	cur, err := forwarding.GetForwarding(r.Context(), h.d.Store, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !routeutil.Unchanged(w, r, cur.UpdatedAt) {
		return
	}
	ch := forwarding.ForwardingChange{MobileNumber: in.MobileNumber, MobileConfirm: in.MobileConfirm,
		Custom1Name: in.Custom1Name, Custom2Name: in.Custom2Name, Profiles: in.Profiles, OfficeHours: in.OfficeHours,
		ForwardedCaller: in.ForwardedCaller, PhoneOutside: in.PhoneOutside}
	var ended []forwarding.EndedForward
	if !h.write(w, r, "update forwarding", func(tx *store.Tx) error {
		// Again inside the transaction, with the extension held: two
		// saves on one copy that arrive together do not both pass (#892)
		if err := routeutil.LockRow(r.Context(), tx, "extensions", x.ID); err != nil {
			return err
		}
		if now, err := forwarding.GetForwarding(r.Context(), tx, x.ID); err != nil {
			return err
		} else if !routeutil.Matches(r, now.UpdatedAt) {
			return routeutil.ErrChangedMeanwhile
		} else if err := CheckPlaces(h.d, r, tx, x, Targets(now.Profiles), Targets(in.Profiles)); err != nil {
			return err
		}
		if err := h.s.UpdateForwarding(r.Context(), tx, x.ID, ch); err != nil {
			return err
		}
		changed := []string{}
		for name, set := range map[string]bool{"mobile_number": in.MobileNumber != nil, "mobile_confirm": in.MobileConfirm != nil,
			"custom_1_name": in.Custom1Name != nil, "custom_2_name": in.Custom2Name != nil, "office_hours": in.OfficeHours != nil,
			"forwarded_caller": in.ForwardedCaller != nil, "phone_forwards_outside": in.PhoneOutside != nil} {
			if set {
				changed = append(changed, name)
			}
		}
		for _, p := range in.Profiles {
			changed = append(changed, "profile."+string(p.Status))
		}
		details := map[string]any{"changed": changed}
		if in.PhoneOutside != nil {
			details["phone_forwards_outside"] = *in.PhoneOutside
		}
		if err := audit(r, tx, auditlog.Entry{Action: "extension.forwarding_updated", TargetType: "extension", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: details}); err != nil || in.PhoneOutside == nil {
			return err
		}
		if ended, err = h.s.EndPhoneForwards(r.Context(), tx, x.ID); err != nil {
			return err
		}
		for _, e := range ended {
			if err := audit(r, tx, e.Audit()); err != nil {
				return err
			}
		}
		return nil
	}) {
		return
	}
	h.s.PhoneForwardsEnded(ended)
	if in.ForwardedCaller != nil && h.d.Calling != nil {
		// The extension's own setting lives in the call directory
		h.d.Calling.Changed()
	}
	h.answerForwarding(w, r, x)
}

// setForward switches one of the extension's call forwards (#3187) on or off,
// as its dial codes do. The number is read as the extension would dial it;
// without one the forward keeps the number it had.
func (h *handlers) setForward(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, writeForwarding)
	if !ok {
		return
	}
	name := r.PathValue("case")
	if !slices.Contains(forwarding.Cases, name) {
		fail(w, r, "", forwarding.ErrForwardCase)
		return
	}
	var in struct {
		Enabled *bool   `json:"enabled"`
		Number  *string `json:"number"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.enabled_missing", "enabled_missing")
		return
	}
	var target forwarding.Target
	if in.Number != nil && strings.TrimSpace(*in.Number) != "" {
		var err error
		if target, err = h.forwardTarget(r.Context(), x, *in.Number); err != nil {
			fail(w, r, "forward number", err)
			return
		}
	}
	if !h.write(w, r, "set call forward", func(tx *store.Tx) error {
		if target.Kind == calling.KindExtension {
			if err := CheckPlaces(h.d, r, tx, x, nil, []forwarding.Target{target}); err != nil {
				return err
			}
		}
		f, err := h.s.SetForward(r.Context(), tx, x.ID, name, *in.Enabled, target)
		if err != nil {
			return err
		}
		return audit(r, tx, forwarding.ForwardAudit(x.ID, x.DepartmentID, name, f, nil))
	}) {
		return
	}
	h.s.PublishForward(x.ID, x.DepartmentID, "api")
	h.answerForwarding(w, r, x)
}

// forwardTarget reads the number of a call forward as the extension dials it,
// with the settings as they are now.
func (h *handlers) forwardTarget(ctx context.Context, x calling.Extension, number string) (forwarding.Target, error) {
	if h.d.Calling == nil {
		return forwarding.Target{}, forwarding.ErrTargetInvalid
	}
	dir, err := h.d.Calling.Directory().Fresh(ctx)
	if err != nil {
		return forwarding.Target{}, err
	}
	routing, err := dir.Routing(ctx)
	if err == nil {
		routing, err = bridges.AddTo(ctx, h.d.Store, routing)
	}
	if err != nil {
		return forwarding.Target{}, err
	}
	from, err := dir.Extension(ctx, idText(x.ID))
	if err != nil {
		// A switched-off extension calls nobody, and its forwards wait
		// until it is on
		from = engine.Extension{ID: idText(x.ID), Number: x.Number, Name: x.Name, DepartmentID: idText(x.DepartmentID),
			OutboundCallerID: x.OutboundCallerID, EmergencyCallerID: x.EmergencyCallerID, OutboundCalls: x.OutboundCalls}
	}
	return forwarding.ResolveForward(ctx, dir, routing, from, engine.Device{}, number)
}

// write runs a change and its audit entry in one transaction and empties
// the engine's cache after the commit.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.s.Changed()
	return true
}

// targetViews are the permissions whose pages list destinations.
var targetViews = []string{"number.view", "route.view", "trunk.view", "extension.view"}

// listTargets lists the places in the phone system a rule of the extension
// may send calls to, for whoever changes its rules: queues, ring groups,
// IVR menus, fax boxes and the rest of the number space, as
// GET /api/destinations lists them. A person sees those of the departments
// their directory shows and their permissions reach, in multi-company mode
// of the extension's company only. Whoever only reads the rules gets the
// names of the places they send calls to, asked for with ref.
func (h *handlers) listTargets(w http.ResponseWriter, r *http.Request) {
	need := writeRules
	if r.URL.Query().Has("ref") {
		need = readForwarding
	}
	x, ok := h.extension(w, r, need)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	scope, err := targetScope(h.d, r, h.d.Store, x)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	f, ok := routeutil.DestinationQuery(w, r)
	if !ok {
		return
	}
	if need == readForwarding && !changesRules(r, x) {
		if f.Refs, err = h.namedInRules(r.Context(), x, f.Refs); err != nil {
			routeutil.Internal(w, r, "rules", err)
			return
		}
	}
	boxes, err := boxesOffered(r, h.d.Store, x)
	if err != nil {
		routeutil.Internal(w, r, "mailboxes", err)
		return
	}
	f.Also = []calling.Reach{boxes}
	items, total, err := calling.ListDestinations(r.Context(), h.d.Store, scope, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[calling.DestinationOption]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// changesRules says whether the request may change the rules of extension x: its
// own, or by permission in its department.
func changesRules(r *http.Request, x calling.Extension) bool {
	g := authn.Grants(r)
	if p := authn.From(r); p != nil && g.ActsForSelf() && x.AccountID != nil && *x.AccountID == p.Account.ID {
		return true
	}
	return g.HasIn("forwarding.edit", x.DepartmentID) || g.HasIn("extension.edit", x.DepartmentID)
}

// namedInRules keeps the references the rules and exceptions of extension x name.
func (h *handlers) namedInRules(ctx context.Context, x calling.Extension, refs []calling.Destination) ([]calling.Destination, error) {
	f, err := forwarding.GetForwarding(ctx, h.d.Store, x.ID)
	if err != nil {
		return nil, err
	}
	named := Targets(f.Profiles)
	exceptions, err := forwarding.ListExceptions(ctx, h.d.Store, x.ID)
	if err != nil {
		return nil, err
	}
	for _, e := range exceptions {
		named = append(named, e.Destination)
	}
	out := []calling.Destination{}
	for _, ref := range refs {
		if slices.Contains(named, forwarding.Target{Kind: ref.Kind, ID: ref.ID}) {
			out = append(out, ref)
		}
	}
	return out, nil
}

// targetScope is the departments whose places listTargets offers for the
// rules of extension x.
func targetScope(d *kit.Deps, r *http.Request, q store.Querier, x calling.Extension) (access.Scope, error) {
	multi, err := access.MultiCompany(r.Context(), q)
	if err != nil {
		return access.Scope{}, err
	}
	if multi {
		return access.Scope{IDs: []int64{x.DepartmentID}}, nil
	}
	scope, err := directory(d, r)
	if err != nil {
		return access.Scope{}, err
	}
	g := authn.Grants(r)
	ids := append([]int64{x.DepartmentID}, scope.IDs...)
	all := scope.All
	for _, p := range targetViews {
		s := g.Scope(p)
		all = all || s.All
		ids = append(ids, s.IDs...)
	}
	return access.Scope{All: all, IDs: ids}, nil
}

// CheckPlaces refuses a rule of extension x that newly sends calls to a
// place, a person or a mailbox listTargets does not offer the account, such
// as a queue or a colleague of a department it does not see. Targets the rules had stay: whoever saves the form
// need not see all of them.
func CheckPlaces(d *kit.Deps, r *http.Request, q store.Querier, x calling.Extension, had, want []forwarding.Target) error {
	var refs []calling.Destination
	for _, t := range want {
		switch t.Kind {
		case forwarding.KindExternal, forwarding.KindMyMobile, forwarding.KindBusy:
			continue
		}
		ref := calling.Destination{Kind: t.Kind, ID: t.ID}
		if !slices.Contains(had, t) && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	scope, err := targetScope(d, r, q, x)
	if err != nil {
		return err
	}
	seen, _, err := calling.ListDestinations(r.Context(), q, scope, calling.DestinationQuery{Refs: refs}, len(refs), 0)
	if err != nil {
		return err
	}
	var boxes []int64
	for _, ref := range refs {
		if slices.ContainsFunc(seen, func(o calling.DestinationOption) bool { return o.Kind == ref.Kind && o.ID == ref.ID }) {
			continue
		}
		id, ok := routeutil.ParseID(ref.ID)
		own, isOwn, err := routeutil.OwnExtension(r, q)
		switch {
		case err != nil:
			return err
		case ok && ref.Kind == calling.KindExtension && isOwn && own.ID == id:
		case ok && ref.Kind == voicemail.KindVoicemail:
			boxes = append(boxes, id)
		default:
			return forwarding.ErrTargetInvalid
		}
	}
	if len(boxes) == 0 {
		return nil
	}
	return boxesSeen(r, q, boxes)
}

// boxesOffered are the mailboxes boxesSeen accepts for a rule of extension x,
// for listTargets: with several companies those of its own.
func boxesOffered(r *http.Request, q store.Querier, x calling.Extension) (calling.Reach, error) {
	multi, err := access.MultiCompany(r.Context(), q)
	if err != nil {
		return calling.Reach{}, err
	}
	scope, account := boxReach(r)
	within := access.Scope{All: true}
	if multi {
		within = access.Scope{IDs: []int64{x.DepartmentID}}
		if !scope.Contains(x.DepartmentID) {
			scope = access.Scope{}
		} else {
			scope = within
		}
	}
	out := calling.Reach{Kind: voicemail.KindVoicemail, Scope: scope}
	if account == 0 {
		return out, nil
	}
	own, _, err := voicemail.ListBoxes(r.Context(), q, within, voicemail.BoxFilter{AccountID: account}, 500, 0)
	for _, b := range own {
		out.IDs = append(out.IDs, b.ID)
	}
	return out, err
}

// boxReach is the departments whose mailboxes the account reads, and the account
// whose own and shared ones it reads too, 0 when it does not act for itself.
func boxReach(r *http.Request) (access.Scope, int64) {
	g := authn.Grants(r)
	view, edit := g.Scope("voicemail.view"), g.Scope("voicemail.edit")
	scope := access.Scope{All: view.All || edit.All, IDs: append(slices.Clone(view.IDs), edit.IDs...)}
	if p := authn.From(r); p != nil && g.ActsForSelf() {
		return scope, p.Account.ID
	}
	return scope, 0
}

// boxesSeen refuses mailboxes the account does not read: those of the
// departments voicemail.view and voicemail.edit reach, its own and the
// shared ones it is a member of.
func boxesSeen(r *http.Request, q store.Querier, boxes []int64) error {
	scope, account := boxReach(r)
	for _, id := range boxes {
		seen, err := voicemail.SeesBox(r.Context(), q, scope, account, id)
		if err != nil {
			return err
		}
		if !seen {
			return forwarding.ErrTargetInvalid
		}
	}
	return nil
}

// Targets lists where the rules of profiles send calls.
func Targets(profiles []forwarding.Profile) []forwarding.Target {
	var out []forwarding.Target
	for _, p := range profiles {
		for _, cond := range forwarding.Conditions {
			for _, c := range []forwarding.Caller{forwarding.Internal, forwarding.External} {
				if t := p.Forward.For(cond).For(c); t != nil {
					out = append(out, *t)
				}
			}
		}
	}
	return out
}

// Exceptions.

func (h *handlers) listExceptions(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, readForwarding)
	if !ok {
		return
	}
	list, err := forwarding.ListExceptions(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[forwarding.Exception]{Items: list, Total: len(list), Limit: forwarding.MaxExceptions, Offset: 0})
}

type exceptionBody struct {
	Name          *string                `json:"name"`
	Position      *int                   `json:"position"`
	CallerPattern *string                `json:"caller_pattern"`
	DID           *string                `json:"did"`
	Hours         *forwarding.HoursPatch `json:"hours"`
	Destination   *forwarding.Target     `json:"destination"`
	Rebound       *bool                  `json:"rebound"`
}

func (b exceptionBody) apply(x *forwarding.Exception) {
	if b.Name != nil {
		x.Name = *b.Name
	}
	if b.Position != nil {
		x.Position = *b.Position
	}
	if b.CallerPattern != nil {
		x.CallerPattern = *b.CallerPattern
	}
	if b.DID != nil {
		x.DID = *b.DID
	}
	if b.Hours != nil {
		x.Hours = b.Hours.Apply(x.Hours)
	}
	if b.Destination != nil {
		x.Destination = *b.Destination
	}
	if b.Rebound != nil {
		x.Rebound = *b.Rebound
	}
}

func (h *handlers) createException(w http.ResponseWriter, r *http.Request) {
	ext, ok := h.extension(w, r, writeForwarding)
	if !ok {
		return
	}
	var in exceptionBody
	if !kit.Bind(w, r, &in) {
		return
	}
	x := forwarding.Exception{ExtensionID: ext.ID}
	in.apply(&x)
	var id int64
	if !h.write(w, r, "create exception", func(tx *store.Tx) error {
		err := CheckPlaces(h.d, r, tx, ext, nil, []forwarding.Target{x.Destination})
		if err != nil {
			return err
		}
		if id, err = h.s.CreateException(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.forward_exception_created", TargetType: "extension", TargetID: idText(ext.ID),
			DepartmentID: ext.DepartmentID, Details: map[string]any{"exception_id": idText(id), "caller_pattern": x.CallerPattern,
				"destination_kind": x.Destination.Kind}})
	}) {
		return
	}
	saved, err := forwarding.GetException(r.Context(), h.d.Store, ext.ID, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, saved)
}

func (h *handlers) exception(w http.ResponseWriter, r *http.Request, ext calling.Extension) (forwarding.Exception, bool) {
	id, err := strconv.ParseInt(r.PathValue("exception_id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", forwarding.ErrExceptionNotFound)
		return forwarding.Exception{}, false
	}
	x, err := forwarding.GetException(r.Context(), h.d.Store, ext.ID, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	return x, true
}

func (h *handlers) updateException(w http.ResponseWriter, r *http.Request) {
	ext, ok := h.extension(w, r, writeForwarding)
	if !ok {
		return
	}
	x, ok := h.exception(w, r, ext)
	if !ok {
		return
	}
	var in exceptionBody
	if !kit.Bind(w, r, &in) {
		return
	}
	had := []forwarding.Target{x.Destination}
	in.apply(&x)
	if !h.write(w, r, "update exception", func(tx *store.Tx) error {
		if err := CheckPlaces(h.d, r, tx, ext, had, []forwarding.Target{x.Destination}); err != nil {
			return err
		}
		if err := h.s.UpdateException(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.forward_exception_updated", TargetType: "extension", TargetID: idText(ext.ID),
			DepartmentID: ext.DepartmentID, Details: map[string]any{"exception_id": idText(x.ID)}})
	}) {
		return
	}
	saved, err := forwarding.GetException(r.Context(), h.d.Store, ext.ID, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, saved)
}

func (h *handlers) deleteException(w http.ResponseWriter, r *http.Request) {
	ext, ok := h.extension(w, r, writeForwarding)
	if !ok {
		return
	}
	x, ok := h.exception(w, r, ext)
	if !ok {
		return
	}
	if !h.write(w, r, "delete exception", func(tx *store.Tx) error {
		if err := forwarding.DeleteException(r.Context(), tx, ext.ID, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.forward_exception_deleted", TargetType: "extension", TargetID: idText(ext.ID),
			DepartmentID: ext.DepartmentID, Details: map[string]any{"exception_id": idText(x.ID)}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// The schedule.

func (h *handlers) listSchedule(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, readForwarding)
	if !ok {
		return
	}
	list, err := forwarding.ListSchedule(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[forwarding.ScheduleEntry]{Items: list, Total: len(list), Limit: forwarding.MaxScheduleEntries, Offset: 0})
}

func (h *handlers) createSchedule(w http.ResponseWriter, r *http.Request) {
	ext, ok := h.extension(w, r, writeRules)
	if !ok {
		return
	}
	var in struct {
		Days   []int  `json:"days"`
		Time   string `json:"time"`
		Status string `json:"status"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	e := forwarding.ScheduleEntry{ExtensionID: ext.ID, Days: in.Days, Time: in.Time, Status: forwarding.Status(in.Status)}
	var id int64
	if !h.write(w, r, "create schedule entry", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateScheduleEntry(r.Context(), tx, e); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.status_schedule_created", TargetType: "extension", TargetID: idText(ext.ID),
			DepartmentID: ext.DepartmentID, Details: map[string]any{"entry_id": idText(id), "time": e.Time, "status": in.Status}})
	}) {
		return
	}
	saved, err := forwarding.GetScheduleEntry(r.Context(), h.d.Store, ext.ID, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, saved)
}

func (h *handlers) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	ext, ok := h.extension(w, r, writeRules)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("entry_id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", forwarding.ErrScheduleNotFound)
		return
	}
	e, err := forwarding.GetScheduleEntry(r.Context(), h.d.Store, ext.ID, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !h.write(w, r, "delete schedule entry", func(tx *store.Tx) error {
		if err := forwarding.DeleteScheduleEntry(r.Context(), tx, ext.ID, e.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.status_schedule_deleted", TargetType: "extension", TargetID: idText(ext.ID),
			DepartmentID: ext.DepartmentID, Details: map[string]any{"entry_id": idText(e.ID)}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// Feature codes and settings.

func (h *handlers) listCodes(w http.ResponseWriter, r *http.Request) {
	list, err := forwarding.ListFeatureCodes(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[forwarding.FeatureCodeRow]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) updateCode(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", forwarding.ErrFeatureCodeMissing)
		return
	}
	c, err := forwarding.GetFeatureCode(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	var in struct {
		Code    *string `json:"code"`
		Enabled *bool   `json:"enabled"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	before := c
	if in.Code != nil {
		c.Code = *in.Code
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if !h.write(w, r, "update feature code", func(tx *store.Tx) error {
		if err := h.s.UpdateFeatureCode(r.Context(), tx, c); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "settings.feature_code_updated", TargetType: "settings", TargetID: idText(c.ID),
			Details: map[string]any{"feature": c.Feature, "dial_code": c.Code, "previous": before.Code, "enabled": c.Enabled}})
	}) {
		return
	}
	// Intercom's and office hours' codes live in the call directory and
	// the paging part, which follow core calling's changes (#395).
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	saved, err := forwarding.GetFeatureCode(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, saved)
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	n, err := forwarding.ServerNames(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, n)
}

func (h *handlers) updateSettings(w http.ResponseWriter, r *http.Request) {
	cur, err := forwarding.ServerNames(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	var in struct {
		Custom1 *string `json:"custom_1"`
		Custom2 *string `json:"custom_2"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Custom1 != nil {
		cur.Custom1 = *in.Custom1
	}
	if in.Custom2 != nil {
		cur.Custom2 = *in.Custom2
	}
	if !h.write(w, r, "update status names", func(tx *store.Tx) error {
		if err := forwarding.SetServerNames(r.Context(), tx, cur, time.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "settings.status_names_updated", TargetType: "settings", TargetID: "statuses",
			Details: map[string]any{"custom_1": cur.Custom1, "custom_2": cur.Custom2}})
	}) {
		return
	}
	kit.OK(w, r, cur)
}
