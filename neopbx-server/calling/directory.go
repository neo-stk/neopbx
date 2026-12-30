package calling

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// Directory is the engine's directory and routing data, read from the
// store. The engine asks it from its loop, so with Run going it answers
// from memory only: a write (Store.Changed) makes Run read the tables
// again in the background and swap the new reading in when it is
// complete. While the database is slow or down the engine keeps the last
// good reading, so no call waits for the database, an emergency call
// least of all. Without Run (tests, tools) a question after a change
// reads the tables itself.
type Directory struct {
	s *Store
	// load reads the tables; tests replace it.
	load func(ctx context.Context) (*snapshot, error)

	snap atomic.Pointer[snapshot]

	mu sync.Mutex
	// want counts the changes; have is the count the current reading
	// includes. A reading started after change n includes it.
	want, have uint64
	running    bool
	lag        refresh.Lag
	kick       chan struct{}
	// loaded is closed and replaced after every attempt to read.
	loaded  chan struct{}
	lastErr error
	// saved says lines were saved whose names are to be looked up
	// (HostsSaved).
	saved chan struct{}
}

var (
	_ engine.Directory     = (*Directory)(nil)
	_ engine.RoutingSource = (*Directory)(nil)
)

// ErrNotLoaded is what the directory answers before it could read the
// store once. The engine hands device calls to Asterisk's failsafe then.
var ErrNotLoaded = errors.New("calling: the directory has not been read yet")

// snapshot is one reading of the tables.
type snapshot struct {
	// others are the internal numbers of kinds other than extensions
	// (IVR menus, office hours codes, ring groups, queues, ...).
	others     map[string]engine.Ref
	extensions map[string]engine.Extension
	devices    map[string]engine.Device
	byNumber   map[string]string
	// holders is who has and had which extension (#2098).
	holders map[int64][]holder
	routing *engine.Routing
	// handling are the settings for hold, transfer and dial by name.
	handling CallHandling
	// unanswered are the host names the resolver gave no answer for.
	unanswered []string
	// undecided are the lines with new names that had no answer yet, by id.
	undecided map[string]bool
	// sameHosts are the pairs of host names that agreed at a save, agreed
	// those that do now.
	sameHosts []hostPair
	agreed    map[hostPair]bool
	// parted is when the server saw the names of a pair stop agreeing; a
	// pair that did before it started is not in it.
	parted map[hostPair]time.Time
	// For the configuration part.
	model partModel
}

// partModel is what the pbx.Part writes into Asterisk's configuration.
type partModel struct {
	logins     map[string]pbx.LoginChange
	devices    []astconf.Device
	trunks     []astconf.Trunk
	hints      []astconf.Hint
	emergency  astconf.Emergency
	fallback   astconf.InboundFallback
	blocks     astconf.CallerBlocks
	extensions []engine.Extension
	engDevs    []engine.Device
}

// Directory returns the store's directory. Writes through Changed make it
// read the tables again.
func (s *Store) Directory() *Directory {
	s.dirOnce.Do(func() {
		s.dir = &Directory{s: s, load: s.load, want: 1, kick: make(chan struct{}, 1), loaded: make(chan struct{}), saved: make(chan struct{}, 1)}
		s.OnChange(s.dir.Invalidate)
	})
	return s.dir
}

// Invalidate says the tables changed: the next reading includes the
// change.
func (d *Directory) Invalidate() {
	d.mu.Lock()
	d.want++
	d.lag.Changed()
	d.mu.Unlock()
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

// Behind is since when calls run on a directory that lacks a change, and why
// (refresh.Lag).
func (d *Directory) Behind() (since time.Time, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running || d.snap.Load() == nil {
		return since, nil
	}
	return d.lag.Behind()
}

// refreshTimeout bounds one reading of the tables.
const refreshTimeout = 30 * time.Second

// Run keeps the directory up to date until ctx ends: it reads the tables
// at once and after every change, and tries again with a growing pause
// (up to 30 seconds) while the database fails. The server runs it as a
// job.
func (d *Directory) Run(ctx context.Context) {
	d.mu.Lock()
	d.running = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.running = false
		d.mu.Unlock()
	}()
	go d.watchSameHosts(ctx)
	backoff := time.Duration(0)
	for {
		d.mu.Lock()
		behind := d.have < d.want
		d.mu.Unlock()
		if behind {
			if err := d.refresh(ctx); err != nil && ctx.Err() == nil {
				backoff = min(max(2*backoff, time.Second), 30*time.Second)
				logging.Logf("calling", "WARN: the directory could not be read again, calls use the last reading: %v", err)
			} else {
				backoff = 0
			}
		}
		var wait <-chan time.Time
		var timer *time.Timer
		if backoff > 0 {
			timer = time.NewTimer(backoff)
			wait = timer.C
		}
		select {
		case <-ctx.Done():
		case <-d.kick:
		case <-wait:
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// refresh reads the tables and swaps the reading in.
func (d *Directory) refresh(ctx context.Context) error {
	d.mu.Lock()
	gen, load := d.want, d.load
	d.mu.Unlock()
	began := time.Now()
	lctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	snap, err := load(lctx)
	cancel()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err == nil && gen > d.have {
		noteSameHosts(d.snap.Load(), snap, d.s.now())
		d.snap.Store(snap)
		d.have = gen
	}
	d.lag.Read(began, err, d.have == d.want)
	d.lastErr = err
	close(d.loaded)
	d.loaded = make(chan struct{})
	return err
}

// current is the reading the engine's questions answer from. With Run
// going it never waits for the database; without Run it reads the tables
// when they changed.
func (d *Directory) current(ctx context.Context) (*snapshot, error) {
	d.mu.Lock()
	running, behind := d.running, d.have < d.want
	d.mu.Unlock()
	if !running && behind {
		if err := d.refresh(ctx); err != nil {
			if snap := d.snap.Load(); snap != nil {
				logging.Logf("calling", "WARN: the directory could not be read again, calls use the last reading: %v", err)
				return snap, nil
			}
			return nil, err
		}
	}
	if snap := d.snap.Load(); snap != nil {
		return snap, nil
	}
	return nil, ErrNotLoaded
}

// Fresh returns a reading that includes every change made before the
// call, waiting for Run to read it (or reading itself without Run). The
// configuration part and the API's dry runs use it; the engine does not.
func (d *Directory) Fresh(ctx context.Context) (*View, error) {
	d.mu.Lock()
	target := d.want
	running := d.running
	d.mu.Unlock()
	if !running {
		if err := d.refresh(ctx); err != nil {
			return nil, err
		}
		return &View{snap: d.snap.Load()}, nil
	}
	select {
	case d.kick <- struct{}{}:
	default:
	}
	for {
		d.mu.Lock()
		done, ch, lastErr := d.have >= target, d.loaded, d.lastErr
		d.mu.Unlock()
		if done {
			return &View{snap: d.snap.Load()}, nil
		}
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return nil, fmt.Errorf("%w (last reading: %v)", ctx.Err(), lastErr)
			}
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

// View is one reading of the directory, for a dry run that must agree
// with itself.
type View struct{ snap *snapshot }

var (
	_ engine.Directory     = (*View)(nil)
	_ engine.RoutingSource = (*View)(nil)
)

// ResolveNumber finds what owns a number: an extension, or a record of a
// kind a later feature registered.
func (v *View) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	return resolveNumber(v.snap, number)
}

// DeviceByResource finds a device by its endpoint name.
func (v *View) DeviceByResource(ctx context.Context, resource string) (engine.Device, error) {
	return deviceByResource(v.snap, resource)
}

// Extension returns an extension.
func (v *View) Extension(ctx context.Context, id string) (engine.Extension, error) {
	return extension(v.snap, id)
}

// Devices lists an extension's devices by id.
func (v *View) Devices(ctx context.Context, extensionID string) ([]engine.Device, error) {
	return devicesOf(v.snap, extensionID), nil
}

// Routing returns the routing data.
func (v *View) Routing(context.Context) (*engine.Routing, error) { return v.snap.routing, nil }

// ResolveNumber finds what owns a number: an extension, or a record of a
// kind a later feature registered.
func (d *Directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return engine.Destination{}, err
	}
	return resolveNumber(snap, number)
}

// DeviceByResource finds a device by its endpoint name.
func (d *Directory) DeviceByResource(ctx context.Context, resource string) (engine.Device, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return engine.Device{}, err
	}
	return deviceByResource(snap, resource)
}

// Extension returns an extension.
func (d *Directory) Extension(ctx context.Context, id string) (engine.Extension, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return engine.Extension{}, err
	}
	return extension(snap, id)
}

// Devices lists an extension's devices by id.
func (d *Directory) Devices(ctx context.Context, extensionID string) ([]engine.Device, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return nil, err
	}
	return devicesOf(snap, extensionID), nil
}

// Holder is the account that had an extension at a time, 0 for nobody.
func (d *Directory) Holder(ctx context.Context, extensionID string, at time.Time) (int64, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return 0, err
	}
	for _, h := range snap.holders[extInt(extensionID)] {
		if (Held{Since: h.since, Until: h.until}).has(at) {
			return h.account, nil
		}
	}
	return 0, nil
}

// EmergencyNumber reports whether a number dialled from an extension of a
// department is an emergency number, as the engine reads it: from any of the
// extension's devices, also after an outside line that applies to them. Like
// every answer of the directory it comes from memory.
func (d *Directory) EmergencyNumber(ctx context.Context, extensionID, department, number string) (bool, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return false, err
	}
	for _, dev := range append(devicesOf(snap, extensionID), snap.routing.DepartmentDevice(department)) {
		if _, ok := snap.routing.EmergencyNumber(number, department, dev); ok {
			return true, nil
		}
	}
	return false, nil
}

// OwnEmergency is the extension an account has when number is an emergency
// number from there: a person who calls one waits for no database (#2937). ok is
// false for any other number, and when the directory does not know.
func (d *Directory) OwnEmergency(ctx context.Context, account int64, number string) (x engine.Extension, ok bool) {
	snap, err := d.current(ctx)
	if err != nil || account == 0 {
		return x, false
	}
	for id, list := range snap.holders {
		if !slices.ContainsFunc(list, func(h holder) bool { return h.account == account && h.until == nil }) {
			continue
		}
		if x, ok = snap.extensions[idText(id)]; !ok {
			continue
		}
		emergency, err := d.EmergencyNumber(ctx, x.ID, x.DepartmentID, number)
		return x, emergency && err == nil
	}
	return engine.Extension{}, false
}

// HasNow lists the other extensions a person has now who had the given one at
// that time, by id: whom the emergency service calls back at the number they
// called from (engine.Config.HasNow).
func (d *Directory) HasNow(extensionID string, at time.Time) []string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	snap, err := d.current(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, was := range snap.holders[extInt(extensionID)] {
		if !(Held{Since: was.since, Until: was.until}).has(at) {
			continue
		}
		for id, list := range snap.holders {
			x := idText(id)
			if _, on := snap.extensions[x]; on && x != extensionID && slices.ContainsFunc(list, func(h holder) bool { return h.account == was.account && h.until == nil }) {
				out = append(out, x)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Extensions lists the extensions that are on, by number.
func (d *Directory) Extensions(ctx context.Context) ([]engine.Extension, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]engine.Extension, 0, len(snap.extensions))
	for _, id := range sortedIDs(snap.extensions) {
		out = append(out, snap.extensions[id])
	}
	return out, nil
}

// Routing returns the routing data.
func (d *Directory) Routing(ctx context.Context) (*engine.Routing, error) {
	snap, err := d.current(ctx)
	if err != nil {
		return nil, err
	}
	return snap.routing, nil
}

func resolveNumber(snap *snapshot, number string) (engine.Destination, error) {
	id, ok := snap.byNumber[number]
	if !ok {
		if ref, ok := snap.others[number]; ok {
			return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
		}
		return engine.Destination{}, engine.ErrUnknown
	}
	u := snap.extensions[id]
	return engine.Destination{Kind: engine.DestinationExtension, ID: u.ID, Number: number, Extension: u}, nil
}

func deviceByResource(snap *snapshot, resource string) (engine.Device, error) {
	id, ok := strings.CutPrefix(resource, engine.EndpointPrefix)
	dev, found := snap.devices[id]
	if !ok || !found {
		return engine.Device{}, engine.ErrUnknown
	}
	return dev, nil
}

func extension(snap *snapshot, id string) (engine.Extension, error) {
	u, ok := snap.extensions[id]
	if !ok {
		return engine.Extension{}, engine.ErrUnknown
	}
	return u, nil
}

// disabledPeople are the disabled accounts that are an extension's person.
func disabledPeople(ctx context.Context, q store.Querier) (map[int64]bool, error) {
	rows, err := q.Query(ctx, `SELECT a.id FROM accounts a JOIN extensions x ON x.account_id = a.id WHERE a.status = 'disabled'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func devicesOf(snap *snapshot, extensionID string) []engine.Device {
	var out []engine.Device
	for _, id := range sortedIDs(snap.devices) {
		if dev := snap.devices[id]; dev.ExtensionID == extensionID {
			out = append(out, dev)
		}
	}
	return out
}

// load reads every table the engine and Asterisk need.
func (s *Store) load(ctx context.Context) (*snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var snap *snapshot
	err := s.db.InSnapshot(ctx, func(tx *store.Tx) error {
		var err error
		snap, err = s.read(ctx, tx)
		return err
	})
	if err == nil {
		// After the transaction, which a slow resolver must not hold
		s.joinSameHosts(ctx, snap)
	}
	return snap, err
}

func (s *Store) read(ctx context.Context, q store.Querier) (*snapshot, error) {
	all := access.Scope{All: true}
	plan, err := Plan(ctx, q)
	if err != nil {
		return nil, err
	}
	areaCode, err := config(ctx, q, KeyAreaCode)
	if err != nil {
		return nil, err
	}
	forwarded, err := config(ctx, q, KeyForwardedCaller)
	if err != nil {
		return nil, err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return nil, err
	}
	snap := &snapshot{extensions: map[string]engine.Extension{}, devices: map[string]engine.Device{}, byNumber: map[string]string{},
		others: map[string]engine.Ref{}}
	r := &engine.Routing{ForwardedCaller: forwarded == ForwardedCaller, Plan: plan, AreaCode: areaCode, MultiCompany: multi, Trunks: map[string]engine.Trunk{},
		DIDs: map[string]engine.DID{}, DepartmentEmergency: map[string]engine.EmergencyRoute{}, Hours: s.schedules, Guard: s.Guard()}
	snap.routing = r
	if snap.handling, err = GetCallHandling(ctx, q); err != nil {
		return nil, err
	}
	if snap.sameHosts, err = sameHosts(ctx, q); err != nil {
		return nil, err
	}
	if snap.unanswered, err = unansweredHosts(ctx, q); err != nil {
		return nil, err
	}
	waiting, err := waitingHosts(ctx, q)
	if err != nil {
		return nil, err
	}
	snap.undecided = map[string]bool{}
	for key, value := range waiting {
		if strings.HasPrefix(value, newNames) {
			snap.undecided[strings.TrimPrefix(key, keyHostsWaiting)] = true
		}
	}

	// The department of every record a call can reach, for the reach
	// rule of multi-company mode: every record of a registered kind, and
	// the owner of every number.
	r.Departments, r.DepartmentKinds = map[engine.Ref]string{}, map[engine.DestinationKind]bool{}
	for _, k := range RegisteredDestinationKinds() {
		r.DepartmentKinds[engine.DestinationKind(k.Name)] = true
		if k.Departments == nil {
			continue
		}
		depts, err := k.Departments(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("departments of %s: %w", k.Name, err)
		}
		for id, dept := range depts {
			r.Departments[engine.Ref{Kind: engine.DestinationKind(k.Name), ID: idText(id)}] = idText(dept)
		}
	}
	// The numbers of other kinds resolve to their destination; the
	// engine's registry finds the application.
	rows, err := q.Query(ctx, `SELECT number, kind, owner_id, department_id FROM numbers`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var number, kind string
		var owner, dept int64
		if err := rows.Scan(&number, &kind, &owner, &dept); err != nil {
			rows.Close()
			return nil, err
		}
		ref := engine.Ref{Kind: engine.DestinationKind(kind), ID: idText(owner)}
		r.DepartmentKinds[ref.Kind] = true
		if _, ok := r.Departments[ref]; !ok {
			r.Departments[ref] = idText(dept)
		}
		if kind != KindExtension {
			snap.others[number] = ref
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The dial codes of office hours (*51*<code> and the rest).
	scheds, _, err := schedules.List(ctx, q, all, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	hoursCodes, err := schedules.ReadOverrideCodes(ctx, q)
	if err != nil {
		return nil, err
	}
	schedDept := map[string]string{}
	r.DepartmentKinds[engine.DestinationSchedule] = true
	for _, x := range scheds {
		schedDept[idText(x.ID)] = idText(x.DepartmentID)
		r.Departments[engine.Ref{Kind: engine.DestinationSchedule, ID: idText(x.ID)}] = idText(x.DepartmentID)
	}
	for number, ref := range schedules.CodeNumbers(scheds, hoursCodes) {
		snap.others[number] = ref
		r.DepartmentKinds[ref.Kind] = true
		id, _, _ := strings.Cut(ref.ID, ":")
		r.Departments[ref] = schedDept[id]
	}

	exts, _, err := ListExtensions(ctx, q, all, ExtensionFilter{}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	if snap.holders, err = readHolders(ctx, q); err != nil {
		return nil, err
	}
	depts, _, err := access.ListDepartments(ctx, q, all, 1000000, 0)
	if err != nil {
		return nil, err
	}
	hides, video := map[int64]bool{}, map[int64]bool{}
	for _, d := range depts {
		hides[d.ID], video[d.ID] = d.HideNumber, d.VideoCallsOn()
	}
	people := peopleOf(snap.holders)
	disabled, err := disabledPeople(ctx, q)
	if err != nil {
		return nil, err
	}
	extByID := map[int64]Extension{}
	for _, x := range exts {
		extByID[x.ID] = x
		if !x.Enabled {
			continue
		}
		u := engine.Extension{ID: idText(x.ID), Number: x.Number, Name: x.Name, DepartmentID: idText(x.DepartmentID),
			OutboundCallerID: x.OutboundCallerID, EmergencyCallerID: x.EmergencyCallerID, OutboundCalls: x.OutboundCalls,
			HideNumber:  HidesNumber(x.ShowNumber, hides[x.DepartmentID]),
			RingTimeout: time.Duration(x.RingSeconds) * time.Second, HandedAt: handedAt(snap.holders[x.ID])}
		if x.ForwardedCaller != ForwardedServer {
			u.ForwardedCaller = x.ForwardedCaller
		}
		if x.AccountID != nil {
			u.Person = people[*x.AccountID]
			u.EmergencyOnly = disabled[*x.AccountID]
		}
		snap.extensions[u.ID] = u
		snap.byNumber[x.Number] = u.ID
		snap.model.extensions = append(snap.model.extensions, u)
	}
	emergency, err := GetEmergency(ctx, q)
	if err != nil {
		return nil, err
	}
	r.Emergency = engine.EmergencyRoute{TrunkID: emergency.TrunkID, CallerID: emergency.CallerID}
	r.EmergencyRing = time.Duration(emergency.RingSeconds) * time.Second
	for _, d := range emergency.Departments {
		r.DepartmentEmergency[idText(d.DepartmentID)] = engine.EmergencyRoute{TrunkID: d.TrunkID, CallerID: d.CallerID}
	}

	// Trunks with their DIDs.
	trunks, _, err := ListTrunks(ctx, q, all, 100000, 0)
	if err != nil {
		return nil, err
	}
	dids, _, err := ListDIDs(ctx, q, all, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	didsOf := map[int64][]string{}
	for _, d := range dids {
		didsOf[d.TrunkID] = append(didsOf[d.TrunkID], d.Number)
		ed := engine.DID{Number: d.Number, TrunkID: idText(d.TrunkID), DepartmentID: idText(d.DepartmentID), Name: d.Name, ShowName: engine.ShowName(d.ShowName), Hours: d.OfficeHours.Engine()}
		if d.Destination != nil {
			ed.Destination = engine.Ref{Kind: engine.DestinationKind(d.Destination.Kind), ID: d.Destination.ID}
		}
		r.DIDs[d.Number] = ed
	}
	formats := map[string]numbering.Format{}
	carries := map[string]bool{}
	for _, t := range trunks {
		password, err := s.TrunkPassword(t)
		if err != nil {
			logging.Logf("calling", "WARN: trunk %d is left out: its password does not open with this server's secret", t.ID)
			continue
		}
		at, profile, err := TrunkConfig(t, password, didsOf[t.ID])
		if err != nil {
			logging.Logf("calling", "WARN: trunk %d is left out: %v", t.ID, err)
			continue
		}
		at.SendsLocation = t.EmergencyLocation && overConnection(at)
		et := engine.Trunk{
			SendsLocation: at.SendsLocation, Connects: overConnection(at),
			Address: at.Address(false), SecondAddress: at.Address(true),
			ID: idText(t.ID), Name: t.Name, Enabled: t.Enabled, Inbound: t.Inbound, Outbound: t.Outbound,
			CallLimit: t.CallLimit, Departments: map[string]int{}, MainNumber: t.MainNumber, Numbers: didsOf[t.ID],
			Domain: orDefault(at.FromDomain, at.Host), Servers: append(at.Servers(), at.Match...), NetworkHeader: profile.NetworkHeader,
			CallerIDFormat: profile.CallerIDFormat, DialFormat: profile.DialFormat, InboundFormat: profile.InboundFormat,
			InboundSource: profile.InboundSource, InboundHeader: profile.InboundHeader,
			HidesCallerID:  !at.CarriesCallerID(),
			HideMode:       hideMode(profile),
			HidesOnPrivacy: profile.HidesOnPrivacy,
			ForeignNumbers: at.ForeignNumbers && (at.FromUser == "" || at.LineInFrom), ForeignDiversion: profile.ForeignDiversion,
			Second: at.Second != nil && at.Mode != astconf.TrunkPeer,
		}
		if at.LineInFrom {
			et.LineUser, et.LineUserHides = at.LineUser(), at.FromUser != ""
		}
		for _, u := range []string{at.Username, at.AuthUsername, at.FromUser, at.ContactUser} {
			if u != "" && !slices.Contains(et.AccountUsers, u) {
				et.AccountUsers = append(et.AccountUsers, u)
			}
		}
		if et.CallLimit == 0 {
			et.CallLimit = profile.CallLimit
		}
		if et.MainNumber == "" && len(et.Numbers) > 0 {
			et.MainNumber = et.Numbers[0]
		}
		if t.DefaultDestination != nil {
			et.Default = engine.Ref{Kind: engine.DestinationKind(t.DefaultDestination.Kind), ID: t.DefaultDestination.ID}
		}
		for _, d := range t.Departments {
			et.Departments[idText(d.DepartmentID)] = d.CallLimit
		}
		r.Trunks[et.ID] = et
		formats[et.ID] = profile.CallerIDFormat
		carries[et.ID] = at.CarriesCallerID()
		if t.Enabled {
			snap.model.trunks = append(snap.model.trunks, at)
			if profile.InboundFormat == numbering.FormatE164NoPlus {
				snap.model.blocks.TrunksWithoutPlus = append(snap.model.blocks.TrunksWithoutPlus, at.ID)
			}
		}
	}
	// The failsafe's emergency routes are the engine's own order
	// (engine.Routing.EmergencyOrder): the department's emergency trunk,
	// the server's, then every other trunk that is on, in multi-company
	// mode the company's own trunks before those of other companies, each
	// with the caller ID in that trunk's format. The trunks an admin chose
	// are marked; Part leaves out the trunks the server does not offer
	// (offeredHops).
	stale := map[string]bool{}
	route := func(country, department, callerID string) []astconf.EmergencyHop {
		var out []astconf.EmergencyHop
		chosen := r.EmergencyChosen(department)
		for _, id := range r.EmergencyOrder(department) {
			t := r.Trunks[id]
			cid := callerID
			if cid == "" {
				cid = t.MainNumber
			}
			// A chosen line that cannot carry the caller ID (chosen before
			// the check of the API, or changed by a template or a restore,
			// #921) stays first: where the call lands comes before the
			// caller ID (P42a). It is not marked chosen, so the rest of
			// the configuration still applies; its calls show the line's
			// own number, and the server says so once per line and read.
			hop := astconf.EmergencyHop{TrunkID: id, Chosen: chosen[id] && carries[id]}
			if chosen[id] && !carries[id] {
				stale[id] = true
			}
			if cid != "" {
				hop.CallerID = r.EmergencyPlan(country, department, id).Format(cid, formats[id])
			}
			out = append(out, hop)
		}
		return out
	}
	serverRoute := route("", "", emergency.CallerID)

	// Devices, with the emergency route the failsafe takes for each.
	devs, _, err := ListDevices(ctx, q, all, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	atSite, deptCountry, err := emergencyPlaces(ctx, q, plan.Country)
	if err != nil {
		return nil, err
	}
	// The failsafe reads the emergency numbers of every country in use
	// for every device (P156): with the server down nothing knows a
	// caller's site. With more than one, each device says which it reads
	// first (P156a).
	sc, err := SiteCountries(ctx, q)
	if err != nil {
		return nil, err
	}
	countries := []string{plan.Country}
	for _, c := range sc {
		if !slices.Contains(countries, c) {
			countries = append(countries, c)
		}
	}

	r.DepartmentCountry = deptCountry
	hints := map[int64]*astconf.Hint{}
	for _, d := range devs {
		x, ok := extByID[d.ExtensionID]
		if !ok || !x.Enabled || !d.Enabled {
			continue
		}
		id := idText(d.ID)
		place, at := atSite[d.ID]
		if !at && deptCountry[idText(x.DepartmentID)] != "" {
			place = siteEmergency{country: deptCountry[idText(x.DepartmentID)], department: idText(x.DepartmentID)}
		}
		ed := engine.Device{ID: id, ExtensionID: idText(x.ID), Name: d.Name, EmergencyCallerID: d.EmergencyCallerID,
			Country: place.country, EmergencyDepartment: place.department, AtSite: at, SiteEmergencyCallerID: place.callerID,
			Web: d.Transport == string(astconf.TransportWS), Video: d.Transport == string(astconf.TransportWS) && video[x.DepartmentID], NamesLine: d.ClientKind == ClientWeb || d.ClientKind == ClientDesktop}
		snap.devices[id] = ed
		snap.model.engDevs = append(snap.model.engDevs, ed)
		password, err := s.RevealPassword(d)
		if err != nil {
			logging.Logf("calling", "WARN: device %d is left out: its password does not open with this server's secret", d.ID)
			continue
		}
		ad := astconf.Device{
			ID: id, Extension: x.Number, DisplayName: x.Name, Password: password, Transport: astconf.Transport(d.Transport),
			Codecs: DeviceCodecs(d.Transport == string(astconf.TransportWS)),
		}
		if d.loginChange != "" {
			if snap.model.logins == nil {
				snap.model.logins = make(map[string]pbx.LoginChange)
			}
			snap.model.logins[id] = pbx.LoginChange{DeviceID: id, Generation: d.loginGeneration, Phase: d.loginChange}
			ad.PauseRegistration = d.loginChange == "retire"
		}
		if d.Transport == string(astconf.TransportWS) {
			ad.WebRTC = true
			ad.Video = ed.Video
		}
		// The caller ID and route the engine gives the device's emergency
		// calls: its own caller ID, else its extension's, its department's
		// or the server's; a device at a site takes the site department's
		// line and a caller ID of the site (P156b), and a device of a site
		// or department with its own country never the server's caller ID
		// (P156a). A device whose route is the server's takes it from the
		// dialplan; the others carry their own.
		ext := engine.Extension{DepartmentID: idText(x.DepartmentID), EmergencyCallerID: x.EmergencyCallerID}
		cid := r.EmergencyCallerID(ext, ed)
		if own := route(ed.Country, r.EmergencyDepartment(ext, ed), cid); !slices.Equal(own, serverRoute) {
			ad.EmergencyRoute = own
		}
		if len(countries) > 1 {
			ad.EmergencyCountry = plan.Country
			if ed.Country != "" {
				ad.EmergencyCountry = ed.Country
			}
		}
		snap.model.devices = append(snap.model.devices, ad)
		h := hints[x.ID]
		if h == nil {
			h = &astconf.Hint{Extension: x.Number}
			hints[x.ID] = h
		}
		if len(h.DeviceIDs) < astconf.MaxRingDevices {
			h.DeviceIDs = append(h.DeviceIDs, id)
		}
	}
	for _, x := range exts {
		if h := hints[x.ID]; h != nil {
			snap.model.hints = append(snap.model.hints, *h)
		}
	}
	for _, id := range sortedIDs(stale) {
		logging.Logf("calling", "WARN: the emergency line %q (%s) cannot carry the emergency caller ID: its emergency calls show the line's own number; choose another emergency line", r.Trunks[id].Name, id)
	}
	snap.model.emergency = astconf.Emergency{Countries: countries, Route: serverRoute, RingSeconds: emergency.RingSeconds}
	if fb, err := config(ctx, q, KeyFallbackExtension); err != nil {
		return nil, err
	} else if id, ok := parseID(fb); ok {
		if h := hints[id]; h != nil {
			snap.model.fallback = astconf.InboundFallback{DeviceIDs: append([]string(nil), h.DeviceIDs...)}
		}
	}

	// Rules, blocks and refused ranges.
	inbound, _, err := ListInboundRules(ctx, q, all, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	didNumber := map[int64]string{}
	for _, d := range dids {
		didNumber[d.ID] = d.Number
	}
	for _, rule := range inbound {
		r.Inbound = append(r.Inbound, engine.InboundRule{ID: idText(rule.ID), DID: didNumber[rule.DIDID], Pattern: rule.CallerPattern,
			Hours: rule.OfficeHours.Engine(), Destination: engine.Ref{Kind: engine.DestinationKind(rule.Destination.Kind), ID: rule.Destination.ID}})
	}
	outbound, _, err := ListOutboundRules(ctx, q, all, 100000, 0)
	if err != nil {
		return nil, err
	}
	for _, rule := range outbound {
		er := engine.OutboundRule{ID: idText(rule.ID), Prefix: rule.Prefix, MinLength: rule.MinLength, MaxLength: rule.MaxLength,
			Extensions: rule.Extensions, StripDigits: rule.StripDigits, Prepend: rule.Prepend, TrunkIDs: rule.TrunkIDs,
			Shown: rule.engineShown(), CallerID: rule.CallerID}
		if rule.DepartmentID != nil {
			er.DepartmentID = idText(*rule.DepartmentID)
		}
		r.Outbound = append(r.Outbound, er)
	}
	// The failsafe reads emergency numbers after the outside lines of
	// every company's rules: with the server down nothing knows the
	// caller's company, so it reads the widest (P152, P153a)
	snap.model.emergency.OutsideLines = engine.AllOutsideLines(r.Outbound)
	blocks, _, err := ListBlockedNumbers(ctx, q, all, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		eb := engine.Block{Pattern: b.Pattern, Direction: b.Direction}
		if b.DepartmentID != nil {
			eb.DepartmentID = idText(*b.DepartmentID)
		}
		r.Blocked = append(r.Blocked, eb)
		// The inbound failsafe applies the server's blocks: it does not
		// know the DID's department, and must never refuse a caller for a
		// department that did not block them
		if b.DepartmentID == nil && b.Direction != "outbound" && plan != nil {
			// Only the forms that can match the E.164 number the failsafe
			// reads: a form longer than E.164 allows would make the whole
			// configuration invalid, and one in national form never matches
			for _, p := range plan.E164Patterns(b.Pattern) {
				if !slices.Contains(snap.model.blocks.Patterns, p) {
					snap.model.blocks.Patterns = append(snap.model.blocks.Patterns, p)
				}
			}
		}
	}
	if plan != nil {
		snap.model.blocks.CountryCode = plan.CountryCode
		snap.model.blocks.NationalPrefix = plan.NationalPrefix
		if plan.NationalPrefixOptional {
			snap.model.blocks.NationalWithoutPrefix = plan.NationalMax
		}
		snap.model.blocks.InternationalPrefix = plan.InternationalPrefix
	}
	ranges, _, err := ListRefusedRanges(ctx, q, 100000, 0)
	if err != nil {
		return nil, err
	}
	for _, rr := range ranges {
		if rr.Allowed {
			r.AlwaysAllowed = append(r.AlwaysAllowed, rr.Prefix)
		} else {
			r.Refused = append(r.Refused, rr.Prefix)
		}
	}
	return snap, nil
}

func sortedIDs[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// Ids are digits: shorter first, then by text, which is numeric order.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (len(out[j]) < len(out[j-1]) || len(out[j]) == len(out[j-1]) && out[j] < out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// sortedKeys lists a map's keys in the order of their text, the order the
// engine tries the other trunks of an emergency call in.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// siteEmergency is a device's emergency country and the department whose
// line it takes (P156a).
type siteEmergency struct{ country, department, callerID string }

// emergencyPlaces works out where each device is for emergency calls
// (P156a, P156b): a device at a site takes the site's department, and
// the site's country when it has its own; a device at no site takes the
// country of its extension's department, when that department's sites
// have one. departments maps each department to that country. The
// server's own country is left out.
func emergencyPlaces(ctx context.Context, q store.Querier, server string) (atSite map[int64]siteEmergency, departments map[string]string, err error) {
	rows, err := q.Query(ctx, `SELECT sd.device_id, s.country, s.department_id, s.emergency_caller_id FROM site_devices sd JOIN sites s ON s.id = sd.site_id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	atSite = map[int64]siteEmergency{}
	departments = map[string]string{}
	for rows.Next() {
		var id int64
		var c, callerID string
		var dept *int64
		if err := rows.Scan(&id, &c, &dept, &callerID); err != nil {
			return nil, nil, err
		}
		e := siteEmergency{callerID: callerID}
		if dept != nil {
			e.department = idText(*dept)
		}
		if c != "" && c != server && dept != nil {
			e.country = c
		}
		atSite[id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	drows, err := q.Query(ctx, `SELECT DISTINCT department_id, country FROM sites WHERE country <> '' AND country <> ? AND department_id IS NOT NULL`, server)
	if err != nil {
		return nil, nil, err
	}
	defer drows.Close()
	for drows.Next() {
		var dept int64
		var c string
		if err := drows.Scan(&dept, &c); err != nil {
			return nil, nil, err
		}
		departments[idText(dept)] = c
	}
	return atSite, departments, drows.Err()
}

// hideMode is how the trunk's provider takes a hidden call, from its
// template (P161 (2)): an anonymous From where it takes one, else the real
// number with Privacy: id, else no way to hide.
func hideMode(p providers.Profile) string {
	switch {
	case p.AnonymousFrom:
		return engine.HideAnonymousFrom
	case p.PrivacyID:
		return engine.HidePrivacy
	}
	return engine.HideNone
}

// DeviceCodecs are the codecs core calling gives a device's endpoint
// before the media settings (package mediaconf) set theirs; an endpoint
// held to emergency calls keeps them. web is a web caller's device.
func DeviceCodecs(web bool) []string {
	if web {
		return []string{"opus", "g722", "alaw", "ulaw"}
	}
	return []string{"g722", "alaw", "ulaw"}
}
