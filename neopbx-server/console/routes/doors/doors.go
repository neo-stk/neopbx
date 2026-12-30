// Package doors holds the routes of door stations: which extensions are
// one, with the code, the people and the camera, and what a person on a
// call with a door does: open it and see the camera's picture.
// docs/doors.md describes the feature.
package doors

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

type handlers struct {
	d *kit.Deps
	s *doors.Store
}

// A person has the server read maxCertificates cameras' certificates in
// certificatesIn: each one is a connection to an address they enter.
const (
	maxCertificates = 20
	certificatesIn  = 5 * time.Minute
)

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, s: doors.For(d.Calling)}
	if d.Secret != "" {
		if err := h.s.UseSecret(d.Secret); err != nil {
			logging.Logf("doors", "WARN: door codes: %v", err)
		}
	}
	if d.Config != nil && d.Store != nil {
		// The local networks as they are saved now, not as the start read
		// them
		h.s.UseNetworks(func(ctx context.Context) []string {
			saved, err := d.Store.AllConfig(ctx)
			if err != nil {
				return nil
			}
			cfg, _ := d.Config.Reload(saved)
			if cfg == nil {
				return nil
			}
			return cfg.LocalNetworks
		})
	}
	d.Router.Get("/api/doors", h.list, d.RequirePermission("extension.view"))
	d.Router.Get("/api/doors/{extension_id}", h.get, d.RequirePermission("extension.view"))
	// Whoever sets a door up decides who gets into the building: a right of
	// its own, which changing extensions does not bring, and a browser
	// session proves the password first, as for a phone's login
	d.Router.Put("/api/doors/{extension_id}", h.save, d.RequirePermission("door.edit"), a.StepUpForSessions)
	// Connects to an address somebody enters, so it takes the same right and
	// the password
	reads := limits.New(limits.Config{Name: "door_camera_certificate", WindowMs: certificatesIn.Milliseconds(), Max: maxCertificates, Now: a.Now,
		KeyKind: "person", Key: func(r *http.Request) string { return idText(authn.From(r).Account.ID) },
		MessageFor: func(r *http.Request) any {
			return map[string]any{"success": false, "error": kit.T(r, "api_errors.door_camera_certificate_rate_limited", nil), "code": "door_camera_certificate_rate_limited"}
		}})
	d.Router.Post("/api/doors/{extension_id}/camera-certificate", h.cameraCertificate, d.RequirePermission("door.edit"), a.StepUpForSessions, reads.Middleware)
	d.Router.Delete("/api/doors/{extension_id}", h.remove, d.RequirePermission("door.edit"), a.StepUpForSessions)
	// On one's own call, for whoever the door lists
	d.Router.Post("/api/calls/{id}/door/open", h.open, d.RequireAuth)
	d.Router.Get("/api/calls/{id}/door/picture", h.picture, d.RequireAuth)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// seen takes out of a door what the reader may not see: the people of
// departments extension.view does not reach, and the camera's address when
// they may not change the door.
func seen(r *http.Request, d doors.Door) doors.Door {
	g := authn.Grants(r)
	visible := []doors.Person{}
	for _, p := range d.People {
		if g.HasIn("extension.view", p.Department) {
			visible = append(visible, p)
		}
	}
	d.OtherPeople, d.People = len(d.People)-len(visible), visible
	if dept, _ := routeutil.ParseID(d.DepartmentID); !g.HasIn("door.edit", dept) {
		d.CameraURL, d.CameraUser, d.CameraCertificate, d.CameraChangedAt = "", "", "", nil
	}
	return d
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var extension int64
	if v := r.URL.Query().Get("extension_id"); v != "" {
		if extension, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "extension_id")
			return
		}
	}
	items, total, err := doors.List(r.Context(), h.d.Store, authn.Grants(r).Scope("extension.view"), extension, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	for i := range items {
		items[i] = seen(r, items[i])
	}
	kit.OK(w, r, kit.Page[doors.Door]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// extension reads the extension of the path, which need must reach in its
// department.
func (h *handlers) extension(w http.ResponseWriter, r *http.Request, need string) (calling.Extension, bool) {
	id, ok := routeutil.ID(w, r, "extension_id", "api_errors.extension_not_found", "extension_not_found")
	if !ok {
		return calling.Extension{}, false
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	g := authn.Grants(r)
	if !g.HasIn("extension.view", x.DepartmentID) && !g.HasIn(need, x.DepartmentID) {
		fail(w, r, "", calling.ErrExtensionNotFound)
		return x, false
	}
	if !g.HasIn(need, x.DepartmentID) {
		routeutil.Forbidden(w, r, need)
		return x, false
	}
	return x, true
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, "extension.view")
	if !ok {
		return
	}
	h.answer(w, r, x.ID)
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, id int64) {
	d, err := doors.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, seen(r, d))
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code              *string   `json:"code"`
		OpenKey           *string   `json:"open_key"`
		Tones             *string   `json:"tones"`
		Outside           *bool     `json:"outside"`
		CameraURL         *string   `json:"camera_url"`
		CameraUser        *string   `json:"camera_user"`
		CameraPassword    *string   `json:"camera_password"`
		CameraCertificate *string   `json:"camera_certificate"`
		People            *[]string `json:"people"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	x, ok := h.extension(w, r, "door.edit")
	if !ok {
		return
	}
	change := doors.Change{Code: in.Code, OpenKey: in.OpenKey, Tones: in.Tones, Outside: in.Outside,
		CameraURL: in.CameraURL, CameraUser: in.CameraUser, CameraPassword: in.CameraPassword, CameraCertificate: in.CameraCertificate}
	if !h.write(w, r, func(tx *store.Tx) error {
		before, err := doors.Get(r.Context(), tx, x.ID)
		if err != nil && !errors.Is(err, doors.ErrNotDoor) {
			return err
		}
		if in.People != nil {
			people, unseen, err := h.people(r, tx, before, *in.People)
			if err != nil {
				return err
			}
			change.People, change.Unseen = &people, unseen
		}
		created, err := h.s.Save(r.Context(), tx, x, change)
		if err != nil {
			return err
		}
		after, err := doors.Get(r.Context(), tx, x.ID)
		if err != nil {
			return err
		}
		e := auditlog.Entry{Action: "door.updated", TargetType: "extension", TargetID: idText(x.ID), DepartmentID: x.DepartmentID,
			Details: changes(x, before, after, in.Code != nil, in.CameraPassword != nil)}
		if created {
			e.Action = "door.added"
			return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
	}) {
		return
	}
	h.tellStation(r, x.ID)
	h.answer(w, r, x.ID)
}

// people are the extensions a save lists: those the reader may see, and
// the ones the door has that they may not see, which stay.
func (h *handlers) people(r *http.Request, tx *store.Tx, before doors.Door, list []string) (out, unseen []int64, err error) {
	g := authn.Grants(r)
	for _, p := range before.People {
		if !g.HasIn("extension.view", p.Department) {
			id, _ := routeutil.ParseID(p.ExtensionID)
			out, unseen = append(out, id), append(unseen, id)
		}
	}
	for _, v := range list {
		id, ok := routeutil.ParseID(v)
		if !ok {
			return nil, nil, doors.ErrPersonInvalid
		}
		x, err := calling.GetExtension(r.Context(), tx, id)
		if _, known := calling.AsProblem(err); known || err == nil && !g.HasIn("extension.view", x.DepartmentID) {
			return nil, nil, doors.ErrPersonInvalid
		}
		if err != nil {
			return nil, nil, err
		}
		out = append(out, id)
	}
	return out, unseen, nil
}

// changes are the details of the audit entry: what changed, never a code,
// a password or an address that may hold one. Their names avoid "code" and
// "key", whose values the audit log blanks.
func changes(x calling.Extension, before, after doors.Door, code, password bool) map[string]any {
	d := map[string]any{"extension": x.Number, "pressed": after.OpenKey, "tones": after.Tones, "outside": after.Outside}
	if code {
		d["opening_changed"], d["opening_removed"] = true, !after.HasCode
	}
	if before.CameraURL != after.CameraURL || before.CameraUser != after.CameraUser || before.CameraCertificate != after.CameraCertificate || password {
		d["camera_changed"], d["camera_host"] = true, ""
		if u, err := url.Parse(after.CameraURL); err == nil {
			d["camera_host"] = u.Host
		}
		if before.CameraCertificate != after.CameraCertificate {
			d["camera_certificate"] = after.CameraCertificate
		}
	}
	numbers := func(list []doors.Person) (out []string) {
		for _, p := range list {
			out = append(out, p.Number)
		}
		return out
	}
	was, is := numbers(before.People), numbers(after.People)
	added := slices.DeleteFunc(slices.Clone(is), func(n string) bool { return slices.Contains(was, n) })
	removed := slices.DeleteFunc(slices.Clone(was), func(n string) bool { return slices.Contains(is, n) })
	if len(added) > 0 {
		d["people_added"] = added
	}
	if len(removed) > 0 {
		d["people_removed"] = removed
	}
	return d
}

// cameraCertificate answers the certificate a camera shows now, for whoever
// sets the door up to compare and take.
func (h *handlers) cameraCertificate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CameraURL string `json:"camera_url"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if _, ok := h.extension(w, r, "door.edit"); !ok {
		return
	}
	sum, err := h.s.CameraCertificate(r.Context(), in.CameraURL)
	if err != nil {
		fail(w, r, "camera certificate", err)
		return
	}
	kit.OK(w, r, map[string]string{"camera_certificate": sum})
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, "door.edit")
	if !ok {
		return
	}
	if !h.write(w, r, func(tx *store.Tx) error {
		if err := doors.Remove(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "door.removed", TargetType: "extension",
			TargetID: idText(x.ID), DepartmentID: x.DepartmentID, Details: map[string]any{"extension": x.Number}})
	}) {
		return
	}
	h.tellStation(r, x.ID)
	kit.OK(w, r, nil)
}

// write runs a change and its audit entry in one transaction, and tells
// the engine and Asterisk after it was committed.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, "save", err)
		return false
	}
	h.d.Calling.Changed()
	return true
}

// tellStation tells the station's phone record to fetch its file, which
// holds the code on the models NeoPBX writes it for.
func (h *handlers) tellStation(r *http.Request, extension int64) {
	if h.d.DoorChanged != nil {
		h.d.DoorChanged(r, extension)
	}
}

// on finds the signed-in person's own live call of the path with a door
// they are listed for. Anything else is a call that is not there.
func (h *handlers) on(w http.ResponseWriter, r *http.Request) (engine.Person, engine.OwnCall, bool) {
	missing := func() { routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found") }
	// A door is opened by a person, not by a token an integration holds
	// for a department
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return nil, engine.OwnCall{}, false
	}
	_, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return nil, engine.OwnCall{}, false
	}
	if !found || h.d.Moves == nil {
		missing()
		return nil, engine.OwnCall{}, false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return nil, engine.OwnCall{}, false
	}
	list, err := h.d.Moves.OwnCalls(r.Context(), person)
	if err != nil && !errors.Is(err, engine.ErrStopped) && !errors.Is(err, engine.ErrCallsUnknown) && !errors.Is(err, pbx.ErrOff) {
		routeutil.Internal(w, r, "own calls", err)
		return nil, engine.OwnCall{}, false
	}
	for _, c := range list {
		if c.Call.ID == r.PathValue("id") && c.DoorID != "" {
			return person, c, true
		}
	}
	missing()
	return nil, engine.OwnCall{}, false
}

func (h *handlers) open(w http.ResponseWriter, r *http.Request) {
	who, call, ok := h.on(w, r)
	if !ok {
		return
	}
	if h.d.PBX == nil || h.d.PBX.Engine() == nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.asterisk_off", "asterisk_off")
		return
	}
	person := call.ExtensionID
	door, err := h.d.PBX.Engine().OpenDoor(r.Context(), call.Call.ID, person, engine.As(who))
	switch {
	case errors.Is(err, engine.ErrDoorNotAllowed), errors.Is(err, engine.ErrNoDoor), errors.Is(err, engine.ErrNotParty), errors.Is(err, engine.ErrCallNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	case errors.Is(err, engine.ErrNotAnswered):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_answered", "call_not_answered")
		return
	case errors.Is(err, engine.ErrDoorOnHold), errors.Is(err, engine.ErrAddInProgress):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_on_hold", "call_on_hold")
		return
	case errors.Is(err, engine.ErrDoorNoCode):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.door_no_code", "door_no_code")
		return
	case errors.Is(err, engine.ErrDoorTooFast):
		routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.door_too_fast", "door_too_fast")
		return
	case errors.Is(err, engine.ErrStopped):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.asterisk_off", "asterisk_off")
		return
	}
	// The code may have gone out also when Asterisk's answer is an error
	routeutil.AuditAfter(r, h.d, "door.opened", call.Call.ID, func(tx *store.Tx) error {
		return doors.Audit(r.Context(), tx, authn.Actor(r), door, call.Call.ID, person, err, map[string]any{"via": "api"})
	})
	if err != nil {
		logging.Logf("doors", "WARN: the code did not go to door %s: %v", door, err)
		routeutil.Fail(w, r, http.StatusBadGateway, "api_errors.door_not_opened", "door_not_opened")
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) picture(w http.ResponseWriter, r *http.Request) {
	_, call, ok := h.on(w, r)
	if !ok {
		return
	}
	pic, err := h.s.Picture(r.Context(), call.DoorID, call.ExtensionID)
	if err != nil {
		fail(w, r, "picture", err)
		return
	}
	head := w.Header()
	head.Set("Content-Type", pic.Type)
	head.Set("Content-Length", strconv.Itoa(len(pic.Body)))
	head.Set("Cache-Control", "no-store")
	head.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(pic.Body)
}
