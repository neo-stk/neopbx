// Package presence holds the routes of BLF and presence: who is doing
// what (GET /api/presence), the programmable keys of a device and the
// extensions a key may show, and a department's presence rules.
// docs/presence.md describes the model.
//
// Presence is a directory view: a signed-in account sees the extensions
// of its departments, of the departments presence.view reaches, and
// outside multi-company mode of the published departments and those
// shared with its departments. A device's keys belong to the device's
// person too: they read and change them without device.view or
// device.edit.
package presence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

type handlers struct {
	d *kit.Deps
	s *presence.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Presence == nil || d.Calling == nil {
		return
	}
	h := &handlers{d: d, s: d.Presence}
	d.Router.Get("/api/presence", h.list, d.RequireAuth)
	d.Router.Get("/api/presence/{extension_id}", h.get, d.RequireAuth)
	d.Router.Get("/api/me/favourites", h.favourites, d.RequireAuth)
	d.Router.Put("/api/me/favourites", h.setFavourites, d.RequireAuth)
	d.Router.Get("/api/devices/{id}/keys", h.keys, d.RequireAuth)
	d.Router.Put("/api/devices/{id}/keys", h.setKeys, d.RequireAuth)
	d.Router.Get("/api/devices/{id}/keys/targets", h.targets, d.RequireAuth)
	d.Router.Get("/api/departments/{id}/presence", h.rules, d.RequirePermission("department.view"))
	d.Router.Patch("/api/departments/{id}/presence", h.setRules, d.RequirePermission("department.edit"))
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := presence.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// list serves GET /api/presence. Any signed-in account may call it and
// sees only extensions in departments of its presence directory (own
// departments, presence.view, and outside multi-company mode published
// departments and presence_shares). Each entry includes department_name
// and extra numbers the caller may already see: direct DIDs of visible
// departments, forwarding mobile_number only for own extension or
// status.edit/extension.view/extension.edit, and phonebook numbers from
// the caller's own personal book or company books under phonebook.view.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	var f presence.Filter
	if v := r.URL.Query().Get("department_id"); v != "" {
		if f.DepartmentID, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	f.Search = r.URL.Query().Get("search")
	items, total, err := h.s.List(r.Context(), authn.Grants(r), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	if items == nil {
		items = []presence.Entry{}
	}
	kit.OK(w, r, kit.Page[presence.Entry]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// get serves GET /api/presence/{extension_id} with the same visibility
// and extra-number rules as GET /api/presence. Extensions outside the
// caller's presence directory answer 404.
func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "extension_id", "api_errors.extension_not_found", "extension_not_found")
	if !ok {
		return
	}
	e, found, err := h.s.Get(r.Context(), authn.Grants(r), id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.extension_not_found", "extension_not_found")
		return
	}
	kit.OK(w, r, e)
}

// device reads the device of the path for a request that needs
// permission: it belongs to the signed-in person, or permission reaches its
// department. A device that device.view does not reach answers 404.
func (h *handlers) device(w http.ResponseWriter, r *http.Request, permission string) (calling.Device, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.device_not_found", "device_not_found")
	if !ok {
		return calling.Device{}, false
	}
	dev, err := calling.GetDevice(r.Context(), h.d.Store, id)
	if err != nil {
		if _, ok := calling.AsProblem(err); ok {
			fail(w, r, "", calling.ErrDeviceNotFound)
		} else {
			routeutil.Internal(w, r, "read", err)
		}
		return dev, false
	}
	if h.owns(r, dev) {
		return dev, true
	}
	g := authn.Grants(r)
	if !g.HasIn("device.view", dev.DepartmentID) && !g.HasIn(permission, dev.DepartmentID) {
		fail(w, r, "", calling.ErrDeviceNotFound)
		return dev, false
	}
	if !g.HasIn(permission, dev.DepartmentID) {
		routeutil.Forbidden(w, r, permission)
		return dev, false
	}
	return dev, true
}

// owns reports whether the device is on the signed-in account's own
// extension.
func (h *handlers) owns(r *http.Request, dev calling.Device) bool {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	return err == nil && found && x.ID == dev.ExtensionID
}

// deviceKeys is the answer of the keys routes: the keys and what the
// console shows about the device, also to a person who may not read the
// device itself.
type deviceKeys struct {
	DeviceID        int64  `json:"device_id,string"`
	DeviceName      string `json:"device_name"`
	DeviceKind      string `json:"device_kind"`
	ExtensionID     int64  `json:"extension_id,string"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
	CanEdit         bool   `json:"can_edit"`
	MaxKeys         int    `json:"max_keys"`
	// Revision names the keys below. A save on an older list is refused.
	Revision string         `json:"revision"`
	Keys     []presence.Key `json:"keys"`
}

// keysRevision is the same for the same keys as the reader sees them,
// whatever their targets are called.
func keysRevision(keys []presence.Key) string {
	sum := sha256.New()
	for _, k := range keys {
		target := int64(0)
		if k.ExtensionID != nil {
			target = *k.ExtensionID
		}
		fmt.Fprintf(sum, "%s %d %d %q %q\n", k.Kind, k.Line, target, k.Label, k.Value)
	}
	return hex.EncodeToString(sum.Sum(nil)[:16])
}

// cover blanks what the reader may not see of the keys' targets.
func cover(keys []presence.Key, hidden func(int64) bool) {
	for i, k := range keys {
		if k.ExtensionID != nil && hidden(*k.ExtensionID) {
			keys[i].Number, keys[i].Name, keys[i].Label = "", "", ""
		}
	}
}

func (h *handlers) keys(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.view")
	if !ok {
		return
	}
	h.answerKeys(w, r, dev)
}

// answerKeys answers the device's keys. A key whose target the reader may
// not see (keyReach) keeps its extension id, so saving the list keeps it,
// but shows neither number nor name (#351), nor its label, which people
// fill with the target's name (#1052).
func (h *handlers) answerKeys(w http.ResponseWriter, r *http.Request, dev calling.Device) {
	keys, err := presence.Keys(r.Context(), h.d.Store, dev.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	world, err := h.s.World(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	reach := h.keyReach(r, world, dev)
	cover(keys, func(id int64) bool {
		x, ok := world.Extensions[id]
		return !ok || !reach(x.DepartmentID)
	})
	x, err := calling.GetExtension(r.Context(), h.d.Store, dev.ExtensionID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, deviceKeys{DeviceID: dev.ID, DeviceName: dev.Name, DeviceKind: dev.Kind, ExtensionID: x.ID,
		ExtensionNumber: x.Number, ExtensionName: x.Name, MaxKeys: presence.MaxKeys, Revision: keysRevision(keys), Keys: keys,
		CanEdit: h.owns(r, dev) || authn.Grants(r).HasIn("device.edit", dev.DepartmentID)})
}

type keyInput struct {
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	ExtensionID *string `json:"extension_id"`
	Value       string  `json:"value"`
	Line        int     `json:"line"`
}

func (h *handlers) setKeys(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	var in struct {
		Keys []keyInput `json:"keys"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	world, err := h.s.FreshWorld(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	old, err := presence.Keys(r.Context(), h.d.Store, dev.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kept := map[int64]bool{}
	// The labels of the keys of each target, in their order: a key whose
	// target the reader may not see was answered without its label, so it
	// comes back with an empty one and keeps the label it had (#1052)
	labels := map[int64][]string{}
	for _, k := range old {
		if k.ExtensionID != nil {
			kept[*k.ExtensionID] = true
			labels[*k.ExtensionID] = append(labels[*k.ExtensionID], k.Label)
		}
	}
	reach := h.keyReach(r, world, dev)
	hidden := func(id int64) bool {
		x, ok := world.Extensions[id]
		return !ok || !reach(x.DepartmentID)
	}
	keys := make([]presence.Key, len(in.Keys))
	for i, k := range in.Keys {
		keys[i] = presence.Key{Kind: presence.KeyKind(k.Kind), Label: k.Label, Value: k.Value, Line: k.Line}
		if k.ExtensionID != nil && *k.ExtensionID != "" {
			id, ok := routeutil.ParseID(*k.ExtensionID)
			if !ok {
				fail(w, r, "", presence.ErrKeyTargetHidden)
				return
			}
			keys[i].ExtensionID = &id
			if strings.TrimSpace(k.Label) == "" && hidden(id) && len(labels[id]) > 0 {
				keys[i].Label, labels[id] = labels[id][0], labels[id][1:]
			}
		}
	}
	checked, err := presence.CheckKeys(keys, func(id int64) bool {
		x, ok := world.Extensions[id]
		return ok && (reach(x.DepartmentID) || (kept[id] && world.SeenFrom(dev.ExtensionID).Contains(x.DepartmentID)))
	})
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		// The save replaces all the keys, so one made on an older list would
		// undo what somebody else changed since
		// The device's own extension too: when that one moves to another company,
		// the keys here would cross companies
		targets := map[int64]int64{dev.ExtensionID: dev.DepartmentID}
		for _, k := range checked {
			if k.ExtensionID != nil {
				targets[*k.ExtensionID] = world.Extensions[*k.ExtensionID].DepartmentID
			}
		}
		if there, err := presence.HoldTargets(r.Context(), tx, targets); err != nil {
			return err
		} else if !there {
			return routeutil.ErrChangedMeanwhile
		}
		if err := routeutil.LockRow(r.Context(), tx, "devices", dev.ID); err != nil {
			return err
		}
		if err := presence.HoldKeys(r.Context(), tx, dev.ID); err != nil {
			return err
		}
		now, err := presence.Keys(r.Context(), tx, dev.ID)
		if err != nil {
			return err
		}
		// A revision says nothing of the labels its reader may not see, and the
		// ones kept above are from before the lock
		if !sameKeys(old, now) {
			return routeutil.ErrChangedMeanwhile
		}
		if cover(now, hidden); !routeutil.MatchesVersion(r, keysRevision(now)) {
			return routeutil.ErrChangedMeanwhile
		}
		if err := presence.SetKeys(r.Context(), tx, dev.ID, checked); err != nil {
			return err
		}
		if dev.Kind == calling.DeviceWeb {
			if ext, err := calling.GetExtension(r.Context(), tx, dev.ExtensionID); err == nil && ext.AccountID != nil {
				if err := presence.SyncFavouritesFromKeys(r.Context(), tx, *ext.AccountID, checked); err != nil {
					return err
				}
			}
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "device.keys_updated", TargetType: "device",
			TargetID: routeutil.IDText(dev.ID), DepartmentID: dev.DepartmentID, Details: map[string]any{"entries": len(checked)}})
	}); err != nil {
		fail(w, r, "update", err)
		return
	}
	h.d.Calling.Changed()
	// The phone of the device fetches the new keys now (#293)
	if h.d.KeysChanged != nil && !sameKeys(old, checked) {
		h.d.KeysChanged(r, dev.ID)
	}
	h.answerKeys(w, r, dev)
}

// sameKeys reports whether two lists hold the same keys, apart from the
// names and numbers of the targets, which only answers carry.
func sameKeys(a, b []presence.Key) bool {
	return slices.EqualFunc(a, b, func(x, y presence.Key) bool {
		target := func(k presence.Key) int64 {
			if k.ExtensionID == nil {
				return 0
			}
			return *k.ExtensionID
		}
		return x.Kind == y.Kind && x.Label == y.Label && x.Value == y.Value && x.Line == y.Line && target(x) == target(y)
	})
}

// target is an extension a key may point at.
type target struct {
	ExtensionID  int64  `json:"extension_id,string"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
}

func (h *handlers) targets(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.view")
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	world, err := h.s.FreshWorld(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	reach := h.keyReach(r, world, dev)
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	g := authn.Grants(r)
	var all []target
	for _, x := range world.Extensions {
		if !x.Enabled || !reach(x.DepartmentID) || x.Hidden && !g.HasIn("extension.view", x.DepartmentID) {
			continue
		}
		if q != "" && !strings.Contains(x.Number, q) && !strings.Contains(strings.ToLower(x.Name), q) {
			continue
		}
		all = append(all, target{ExtensionID: x.ID, Number: x.Number, Name: x.Name, DepartmentID: x.DepartmentID})
	}
	sortTargets(all)
	total := len(all)
	if offset > total {
		offset = total
	}
	items := append([]target{}, all[offset:min(offset+limit, total)]...)
	kit.OK(w, r, kit.Page[target]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// keyReach says which departments a key of the device may point at in
// this request: those the device's person sees, and when someone else
// asks, only those the signed-in account sees too. An admin with
// device.view or device.edit learns nothing through another person's
// phone that their own view hides.
func (h *handlers) keyReach(r *http.Request, world *presence.World, dev calling.Device) func(department int64) bool {
	person := world.SeenFrom(dev.ExtensionID)
	if h.owns(r, dev) {
		return person.Contains
	}
	asker := world.DirectoryOf(authn.Grants(r))
	return func(department int64) bool { return person.Contains(department) && asker.Contains(department) }
}

func sortTargets(t []target) {
	for i := 1; i < len(t); i++ {
		for j := i; j > 0 && t[j].Number < t[j-1].Number; j-- {
			t[j], t[j-1] = t[j-1], t[j]
		}
	}
}

// department checks the department of the path like the department
// routes do: one department.view does not reach answers 404.
func (h *handlers) department(w http.ResponseWriter, r *http.Request, permission string) (int64, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.department_not_found", "department_not_found")
	if !ok {
		return 0, false
	}
	g := authn.Grants(r)
	notFound := func() {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
	}
	if !g.HasIn("department.view", id) && !g.HasIn(permission, id) {
		notFound()
		return 0, false
	}
	if _, found, err := access.GetDepartment(r.Context(), h.d.Store, id); err != nil {
		routeutil.Internal(w, r, "read", err)
		return 0, false
	} else if !found {
		notFound()
		return 0, false
	}
	if !g.HasIn(permission, id) {
		routeutil.Forbidden(w, r, permission)
		return 0, false
	}
	return id, true
}

func (h *handlers) rules(w http.ResponseWriter, r *http.Request) {
	id, ok := h.department(w, r, "department.view")
	if !ok {
		return
	}
	rules, err := presence.GetRules(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, rules)
}

func (h *handlers) setRules(w http.ResponseWriter, r *http.Request) {
	id, ok := h.department(w, r, "department.edit")
	if !ok {
		return
	}
	var in struct {
		Pickup     *string   `json:"pickup"`
		SharedWith *[]string `json:"shared_with"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	rules, err := presence.GetRules(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if in.Pickup != nil {
		rules.Pickup = *in.Pickup
	}
	if in.SharedWith != nil {
		rules.SharedWith = presence.IDs{}
		for _, s := range *in.SharedWith {
			d, ok := routeutil.ParseID(s)
			if !ok {
				fail(w, r, "", presence.ErrShareInvalid)
				return
			}
			rules.SharedWith = append(rules.SharedWith, d)
		}
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := presence.SetRules(r.Context(), tx, rules, time.Now()); err != nil {
			return err
		}
		shared := make([]string, len(rules.SharedWith))
		for i, d := range rules.SharedWith {
			shared[i] = routeutil.IDText(d)
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "department.presence_updated", TargetType: "department",
			TargetID: routeutil.IDText(id), DepartmentID: id, Details: map[string]any{"pickup": rules.Pickup, "shared_with": shared}})
	}); err != nil {
		fail(w, r, "update", err)
		return
	}
	// Shares change who sees whom: the hints' scopes, and the pickup rule
	// the engine asks.
	h.d.Calling.Changed()
	h.rules(w, r)
}
