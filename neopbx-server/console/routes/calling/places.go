package calling

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// The places emergency calls come from (package onsite, docs/calling.md,
// "Emergency calls"). An address may be somebody's home, so only who may
// change the server's lines sees them.

func (h *handlers) registerPlaces() {
	d := h.d
	d.Router.Get("/api/emergency/places", h.getPlaces, d.RequirePermission("trunk.edit"))
	d.Router.Put("/api/emergency/places/{id}", h.setPlace, d.RequirePermission("trunk.edit"))
	d.Router.Put("/api/emergency/phones/{id}", h.setPhonePlace, d.RequirePermission("trunk.edit"))
}

// mainOffice is the id of the place of phones at no site.
const mainOffice = "main"

type placePerson struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
}

type placeAnswer struct {
	// ID is the site's id, or "main".
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Location onsite.Location `json:"location"`
	// People are called and get a message in the app.
	People    []placePerson `json:"people"`
	Addresses []string      `json:"addresses"`
}

type placedPhone struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	placePerson
	Location onsite.Location `json:"location"`
}

type placesAnswer struct {
	Places []placeAnswer `json:"places"`
	// Phones are those with a location of their own.
	Phones []placedPhone `json:"phones"`
}

// serverLines reports whether the person may change the server's lines, and
// answers the request when not.
func (h *handlers) serverLines(w http.ResponseWriter, r *http.Request) bool {
	if !authn.Grants(r).Scope("trunk.edit").All {
		routeutil.ForbiddenServer(w, r, "trunk.edit")
		return false
	}
	return true
}

func (h *handlers) getPlaces(w http.ResponseWriter, r *http.Request) {
	if !h.serverLines(w, r) {
		return
	}
	ctx := r.Context()
	fail := func(err error) { routeutil.Internal(w, r, "places", err) }
	places, err := onsite.Read(ctx, h.d.Store)
	if err != nil {
		fail(err)
		return
	}
	list, err := sites.List(ctx, h.d.Store, authn.Grants(r).Scope("trunk.edit"))
	if err != nil {
		fail(err)
		return
	}
	out := placesAnswer{Places: []placeAnswer{}, Phones: []placedPhone{}}
	add := func(id, name string, p onsite.Place) error {
		a := placeAnswer{ID: id, Name: name, Location: p.Location, People: []placePerson{}, Addresses: append([]string{}, p.Addresses...)}
		for _, ext := range p.Extensions {
			n, _ := routeutil.ParseID(ext)
			x, err := calling.GetExtension(ctx, h.d.Store, n)
			if errors.Is(err, calling.ErrExtensionNotFound) {
				continue // removed since
			} else if err != nil {
				return err
			}
			a.People = append(a.People, placePerson{ExtensionID: ext, Number: x.Number, Name: x.Name})
		}
		out.Places = append(out.Places, a)
		return nil
	}
	if err := add(mainOffice, "", places.Main); err != nil {
		fail(err)
		return
	}
	for _, s := range list {
		if err := add(idText(s.ID), s.Name, places.Sites[s.ID]); err != nil {
			fail(err)
			return
		}
	}
	ids := make([]int64, 0, len(places.Devices))
	for id := range places.Devices {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		dev, err := calling.GetDevice(ctx, h.d.Store, id)
		if errors.Is(err, calling.ErrDeviceNotFound) {
			continue
		} else if err != nil {
			fail(err)
			return
		}
		x, err := calling.GetExtension(ctx, h.d.Store, dev.ExtensionID)
		if err != nil {
			fail(err)
			return
		}
		out.Phones = append(out.Phones, placedPhone{DeviceID: idText(id), Name: dev.Name, Location: places.Devices[id],
			placePerson: placePerson{ExtensionID: idText(x.ID), Number: x.Number, Name: x.Name}})
	}
	kit.OK(w, r, out)
}

// placeProblem answers a place that does not check.
func placeProblem(w http.ResponseWriter, r *http.Request, err error) error {
	var p *onsite.Problem
	if !errors.As(err, &p) {
		return err
	}
	kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.emergency_place_invalid", i18n.Vars{"field": p.Field}), "emergency_place_invalid")
	return routeutil.ErrAnswered
}

func (h *handlers) setPlace(w http.ResponseWriter, r *http.Request) {
	if !h.serverLines(w, r) {
		return
	}
	var site int64
	if v := r.PathValue("id"); v != mainOffice {
		id, ok := routeutil.ParseID(v)
		if ok {
			_, err := sites.Get(r.Context(), h.d.Store, id)
			if ok = err == nil; err != nil && !errors.Is(err, sites.ErrNotFound) {
				routeutil.Internal(w, r, "place", err)
				return
			}
		}
		if !ok {
			kit.FailCode(w, r, http.StatusNotFound, kit.T(r, "api_errors.site_not_found", nil), "site_not_found")
			return
		}
		site = id
	}
	// What the request leaves out stays
	var in struct {
		Location     *onsite.Location `json:"location"`
		ExtensionIDs *[]string        `json:"extension_ids"`
		Addresses    *[]string        `json:"addresses"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !h.write(w, r, "emergency", func(tx *store.Tx) error {
		places, err := onsite.Read(r.Context(), tx)
		if err != nil {
			return err
		}
		p := places.Of(site)
		if in.Location != nil {
			p.Location = *in.Location
		}
		if in.ExtensionIDs != nil {
			p.Extensions = *in.ExtensionIDs
		}
		if in.Addresses != nil {
			p.Addresses = *in.Addresses
		}
		if err := onsite.SavePlace(r.Context(), tx, site, p, time.Now()); err != nil {
			return placeProblem(w, r, err)
		}
		if in.ExtensionIDs != nil {
			for _, v := range p.Extensions {
				id, _ := routeutil.ParseID(v)
				if _, err := calling.GetExtension(r.Context(), tx, id); err != nil {
					return err
				}
			}
		}
		// The address stands in no log: the entry says only that there is one
		return audit(r, tx, auditlog.Entry{Action: "emergency.place_updated", TargetType: "emergency", TargetID: r.PathValue("id"),
			Details: map[string]any{"with_location": p.Location.HasAddress(), "extensions": len(p.Extensions), "addresses": len(p.Addresses)}})
	}) {
		return
	}
	h.getPlaces(w, r)
}

func (h *handlers) setPhonePlace(w http.ResponseWriter, r *http.Request) {
	if !h.serverLines(w, r) {
		return
	}
	id, ok := pathID(w, r, "id", calling.ErrDeviceNotFound)
	if !ok {
		return
	}
	if _, err := calling.GetDevice(r.Context(), h.d.Store, id); err != nil {
		fail(w, r, "device", err)
		return
	}
	var in struct {
		Location onsite.Location `json:"location"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !h.write(w, r, "emergency", func(tx *store.Tx) error {
		if err := onsite.SaveDevice(r.Context(), tx, id, in.Location, time.Now()); err != nil {
			return placeProblem(w, r, err)
		}
		return audit(r, tx, auditlog.Entry{Action: "emergency.phone_place_updated", TargetType: "device", TargetID: idText(id),
			Details: map[string]any{"with_location": !in.Location.Empty()}})
	}) {
		return
	}
	h.getPlaces(w, r)
}
