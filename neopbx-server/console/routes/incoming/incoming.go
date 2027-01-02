// Package incoming holds the routes of incoming paths: what happens when
// someone calls each number from outside, for the console's Incoming
// calls page (package incoming computes them; docs/incoming-paths.md).
//
// Every route needs number.view in the number's department: the list
// holds the numbers of the departments it reaches, and one number outside
// them answers 404, as GET /api/dids/{id} does. The steps of a path are
// named and followed only as far as the person's other permissions reach.
package incoming

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/incoming"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

type handlers struct {
	d      *kit.Deps
	mobile *mobilepush.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service, mobile ...*mobilepush.Service) {
	if d.Calling == nil {
		return
	}
	var mp *mobilepush.Service
	if len(mobile) > 0 {
		mp = mobile[0]
	}
	h := &handlers{d: d, mobile: mp}
	d.Router.Get("/api/incoming-paths", h.list, d.RequirePermission("number.view"))
	d.Router.Get("/api/incoming-paths/{did_id}", h.get, d.RequirePermission("number.view"))
	d.Router.Post("/api/incoming-paths/{did_id}/preview", h.preview, d.RequirePermission("number.view"))
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// sources reads what the paths are computed from: a reading of the
// routing data that includes every change made before this request.
func (h *handlers) sources(r *http.Request) (incoming.Sources, error) {
	ctx := r.Context()
	view, err := h.d.Calling.Directory().Fresh(ctx)
	if err != nil {
		return incoming.Sources{}, err
	}
	routing, err := view.Routing(ctx)
	if err != nil {
		return incoming.Sources{}, err
	}
	g := authn.Grants(r)
	s := incoming.Sources{Q: h.d.Store, Routing: routing, Grants: g, Now: time.Now()}
	if h.d.Forwarding != nil {
		s.Statuses = func(ctx context.Context, id string) (forwarding.State, error) {
			return h.d.Forwarding.FreshState(ctx, id)
		}
	}
	if h.d.Presence != nil {
		entries, err := h.d.Presence.Entries(ctx)
		if err != nil {
			return s, err
		}
		world, err := h.d.Presence.World(ctx)
		if err != nil {
			return s, err
		}
		seen := world.SeenBy(g)
		online := map[int64]int{}
		for _, e := range entries {
			online[e.ExtensionID] = e.DevicesOnline
		}
		s.Sees = seen.Contains
		s.Online = func(id, department int64) (int, bool) {
			n, ok := online[id]
			return n, ok && seen.Contains(department)
		}
	}
	if h.mobile != nil {
		s.Wakeable = func(id int64) bool {
			devs, err := view.Devices(ctx, strconv.FormatInt(id, 10))
			if err != nil {
				return false
			}
			return slices.ContainsFunc(devs, func(d engine.Device) bool { return h.mobile.Wakeable(d.ID) })
		}
	}
	if h.d.Queues != nil && h.d.Queues.Manager != nil {
		// While the phone engine does not run the queues, the paths count the
		// logins the store has
		if live, err := h.d.Queues.Manager.Summaries(ctx); err == nil {
			s.OnDuty = func(id string) (int, bool) {
				q, ok := live[id]
				return q.OnDuty(), ok
			}
		}
	}
	if h.d.Fax != nil {
		s.FaxDetect = h.d.Fax.DetectNumbers()
	}
	return s, nil
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := calling.DIDFilter{Search: q.Get("q")}
	for name, into := range map[string]*int64{"trunk_id": &f.TrunkID, "department_id": &f.DepartmentID} {
		if v := q.Get(name); v != "" {
			if *into, ok = routeutil.ParseID(v); !ok {
				routeutil.BadFilter(w, r, name)
				return
			}
		}
	}
	dids, total, err := calling.ListDIDsBy(r.Context(), h.d.Store, authn.Grants(r).Scope("number.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	s, err := h.sources(r)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	items, err := incoming.Paths(r.Context(), s, dids)
	if err != nil {
		routeutil.Internal(w, r, "paths", err)
		return
	}
	kit.OK(w, r, kit.Page[incoming.Path]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// did reads the number in the path; one outside the departments
// number.view reaches answers 404.
func (h *handlers) did(w http.ResponseWriter, r *http.Request) (calling.DID, bool) {
	id, err := strconv.ParseInt(r.PathValue("did_id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", calling.ErrDIDNotFound)
		return calling.DID{}, false
	}
	d, err := calling.GetDID(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return d, false
	}
	if !authn.Grants(r).HasIn("number.view", d.DepartmentID) {
		fail(w, r, "", calling.ErrDIDNotFound)
		return d, false
	}
	return d, true
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r)
	if !ok {
		return
	}
	h.answer(w, r, d, incoming.Overrides{})
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, d calling.DID, o incoming.Overrides) {
	s, err := h.sources(r)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	paths, err := incoming.PathsWith(r.Context(), s, []calling.DID{d}, o)
	if err != nil {
		routeutil.Internal(w, r, "paths", err)
		return
	}
	kit.OK(w, r, paths[0])
}

// previewIn is a number's path as an editor has it before saving: the
// number's destination and office hours, and the settings of the menu,
// ring group or queue that decide what happens when nobody answers. A
// member that is missing keeps what is saved.
type previewIn struct {
	Destination calling.DestPatch `json:"destination"`
	calling.HoursPatch
	Menu *struct {
		ID                 string            `json:"id"`
		Options            *[]ivr.Option     `json:"options"`
		TimeoutSeconds     *int              `json:"timeout_seconds"`
		TimeoutDestination calling.DestPatch `json:"timeout_destination"`
	} `json:"menu"`
	RingGroup *struct {
		ID                  string            `json:"id"`
		RingSeconds         *int              `json:"ring_seconds"`
		NoAnswerDestination calling.DestPatch `json:"no_answer_destination"`
	} `json:"ring_group"`
	Queue *struct {
		ID                 string            `json:"id"`
		MaxWaitSeconds     *int              `json:"max_wait_seconds"`
		TimeoutDestination calling.DestPatch `json:"timeout_destination"`
	} `json:"queue"`
}

// preview answers the path a number would have with the settings sent,
// without saving anything. A menu, ring group or queue the person may not
// see answers 404, as its own page does.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r)
	if !ok {
		return
	}
	var in previewIn
	if !kit.Bind(w, r, &in) {
		return
	}
	g := authn.Grants(r)
	ctx := r.Context()
	if in.Destination.Set {
		d.Destination = in.Destination.Value
	}
	in.HoursPatch.Apply(&d.OfficeHours)
	o := incoming.Overrides{DID: &d}
	notFound := func(code string) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors."+code, code)
	}
	if m := in.Menu; m != nil {
		id, _ := routeutil.ParseID(m.ID)
		menu, err := ivr.Get(ctx, h.d.Store, id)
		if errors.Is(err, ivr.ErrNotFound) || (err == nil && !g.HasIn("ivr.view", menu.DepartmentID)) {
			notFound(ivr.ErrNotFound.Code)
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "menu", err)
			return
		}
		if m.Options != nil {
			menu.Options = *m.Options
		}
		if m.TimeoutSeconds != nil {
			menu.TimeoutSeconds = *m.TimeoutSeconds
		}
		if m.TimeoutDestination.Set {
			menu.TimeoutDestination = m.TimeoutDestination.Value
		}
		o.Menu = &menu
	}
	if x := in.RingGroup; x != nil {
		id, _ := routeutil.ParseID(x.ID)
		rg, err := ringgroups.GetRingGroup(ctx, h.d.Store, id)
		if errors.Is(err, ringgroups.ErrRingGroupNotFound) || (err == nil && !g.HasIn("ringgroup.view", rg.DepartmentID)) {
			fail(w, r, "", ringgroups.ErrRingGroupNotFound)
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "ring group", err)
			return
		}
		if x.RingSeconds != nil {
			rg.RingSeconds = *x.RingSeconds
		}
		if x.NoAnswerDestination.Set {
			rg.NoAnswer = x.NoAnswerDestination.Value
		}
		o.RingGroup = &rg
	}
	if x := in.Queue; x != nil {
		id, _ := routeutil.ParseID(x.ID)
		q, err := queuestore.Get(ctx, h.d.Store, id)
		if errors.Is(err, queuestore.ErrQueueNotFound) || (err == nil && !g.HasIn("queue.view", q.DepartmentID)) {
			fail(w, r, "", queuestore.ErrQueueNotFound)
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "queue", err)
			return
		}
		if x.MaxWaitSeconds != nil {
			q.MaxWaitSeconds = *x.MaxWaitSeconds
		}
		if x.TimeoutDestination.Set {
			q.TimeoutDestination = x.TimeoutDestination.Value
		}
		o.Queue = &q
	}
	h.answer(w, r, d, o)
}
