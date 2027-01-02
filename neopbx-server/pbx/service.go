package pbx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// Link is the ARI connection: the call engine's port to Asterisk, plus
// the connection loop and Asterisk's own information. *ari.Client is one.
type Link interface {
	asterisk.Port
	// Run keeps the connection up until ctx ends.
	Run(ctx context.Context) error
	// Info asks Asterisk for its version and start time.
	Info(ctx context.Context) (ari.Info, error)
}

var _ Link = (*ari.Client)(nil)

// Options are what a Service is made of. ConfigDir, Source and Link are
// required.
type Options struct {
	// ConfigDir is Asterisk's configuration folder.
	ConfigDir string
	Source    Source
	Link      Link
	// Control is Asterisk's remote console. It restarts Asterisk, and
	// reloads modules while the ARI connection is down. Nil leaves both
	// to ARI: a restart is then refused.
	Control Controller
	// Kept asks the SIP keeper which devices it holds without their app, and
	// for how much longer (package sipkeep). Nil when there is no keeper.
	Kept func(ctx context.Context) map[string]time.Duration
	// Journal gets the engine's call records. Nil keeps the newest 1000
	// in memory.
	Journal engine.Journal
	// Sink gets the engine's live events. Nil drops them.
	Sink engine.Sink
	// Live hears the registrations of devices and trunks. Nil drops them.
	Live LiveListener
	// Features are the settings for hold and transfer; nil means
	// engine.DefaultFeatures.
	Features engine.FeatureSource
	// Directory is the engine's directory; nil uses the users and devices
	// of the model, as they were at the last apply.
	Directory engine.Directory
	// Routing gives the engine its trunks, DIDs and rules; nil means
	// internal calls only.
	Routing engine.RoutingSource
	// Bus, when set, makes a change of the saved settings
	// (events.SettingsConfig) count as a change of the model.
	Bus     *events.Bus
	Metrics *metrics.AsteriskMetrics
	// Clock times the debounce and stamps the status. Nil means the real
	// clock.
	Clock clock.Clock
	// Debounce is how long the service waits after a change for more
	// changes before it applies them. Zero means 500 ms.
	Debounce time.Duration
	// MaxDelay is the longest a change waits while more changes keep
	// coming. Zero means 5 s.
	MaxDelay time.Duration
	// Lookup resolves the trunks' host names before every apply, which
	// refuses a configuration whose names lead to the server itself
	// (#112). Nil leaves names unresolved.
	Lookup astconf.Lookup
	// HasRoute reports whether the machine has a way to an address, for
	// the IP version a line reaches its provider's name over
	// (astconf.WithTrunkFamilies). Nil takes every address as reachable.
	HasRoute func(netip.Addr) bool
	// LookupEvery is how often the external address and the lines' names are
	// looked up again. Zero means a minute.
	LookupEvery time.Duration
	// SendsFrom is the address the machine sends from towards another, for the
	// check of the NAT settings (NATProblems). Nil checks nothing.
	SendsFrom func(netip.Addr) (netip.Addr, bool)
	// RingTimeout is the engine's ring time when a user has none. Zero
	// means the engine's default.
	RingTimeout time.Duration
	// Destinations is the engine's registry of destination kinds; nil
	// gives the engine its default (an extension rings its devices).
	// Later features (statuses, ring groups, queues) register their
	// resolvers in it.
	Destinations *engine.Destinations
	// DialCodes runs dial codes; nil means none.
	DialCodes *engine.DialCodes
	// Announcements resolves the prompts a refused call plays; nil
	// refuses calls without one.
	Announcements engine.Announcements
	// Pickup sets the engine's pickup codes; the zero value turns them
	// off.
	Pickup engine.Pickup
	// Observe, when set, sees every event from Asterisk before the engine
	// does, ConnectionRestored and EndpointStateChange included. It must
	// not block.
	Observe func(asterisk.Event)
	// Companions picks what runs next to an answered call (call
	// recording); nil means nothing.
	Companions engine.Companions
	// BridgeDTMF passes the parties' DTMF of a call to the engine
	// (engine.Config.BridgeDTMF).
	BridgeDTMF bool
	// Resolvers are the destination kinds of later features (IVR menus,
	// ring groups, queues) besides the extension, by kind.
	Resolvers map[engine.DestinationKind]engine.Resolver
	// KeptDevices keeps the devices of emergency calls over a restart; nil
	// forgets them with the server.
	KeptDevices KeptDevices
	// Tune, when set, changes the engine's configuration before the engine
	// is made: later parts add their destination kinds, parking and
	// conference rooms there.
	Tune func(*engine.Config)
	// Next picks what follows when an application gives up (voicemail
	// after no answer); nil ends the call.
	Next engine.Next
	// Outdated, when set, hears once per start that the Asterisk the
	// server talks to is an older build than it expects (the event log
	// writes it).
	Outdated func(AsteriskBuild)
}

// RestartWhen says when Asterisk restarts.
type RestartWhen string

// The ways to restart.
const (
	// RestartWhenIdle restarts once no call is up ("core restart when
	// convenient"). Asterisk keeps taking calls until then.
	RestartWhenIdle RestartWhen = "idle"
	// RestartNow restarts at once and drops every call ("core restart
	// now").
	RestartNow RestartWhen = "now"
)

// The codes of an ApplyError.
const (
	// ErrCodeSource: the model could not be built (the store did not
	// answer).
	ErrCodeSource = "source_failed"
	// ErrCodeInvalid: the model does not pass astconf.Validate. Nothing
	// was written.
	ErrCodeInvalid = "config_invalid"
	// ErrCodeWrite: the files could not be written. The old files stay.
	ErrCodeWrite = "write_failed"
	// ErrCodeReload: the files were written, but a module did not reload.
	ErrCodeReload       = "reload_failed"
	ErrCodeLoginPending = "login_change_pending"
)

// ApplyError is a failed apply.
type ApplyError struct {
	Code string
	// Detail is the technical reason: field names, file names, Asterisk's
	// answer. It never holds a password.
	Detail string
	At     time.Time
}

func (e *ApplyError) Error() string { return e.Code + ": " + e.Detail }

// ApplyResult is what an apply changed.
type ApplyResult struct {
	astconf.Result
	// Revision is the applied configuration's revision.
	Revision string
}

// Status is the state of the link to Asterisk.
type Status struct {
	// Enabled is false when NEOPBX_ASTERISK is off; nothing else is set
	// then.
	Enabled bool
	// Connected is whether the ARI connection is up, Since when it came
	// up or went down (the service's start before the first attempt).
	Connected bool
	Since     time.Time
	// Reconnects counts the times the connection came back.
	Reconnects int64
	// LinkError is why the last connection attempt failed or the
	// connection broke; "" while connected.
	LinkError string
	// Asterisk is what Asterisk said about itself at the last connect,
	// nil before the first.
	Asterisk *AsteriskInfo
	Config   ConfigStatus
	Restart  RestartStatus
	// RegisteredDevices counts the devices whose endpoint is online.
	RegisteredDevices int
	// ActiveCalls counts the calls the engine handles now.
	ActiveCalls int
	// Emergency is the failsafe's emergency route of the last apply that
	// wrote the files; nil before the first.
	Emergency *EmergencyStatus
}

// EmergencyStatus is the first trunk of the server's emergency route, the
// one the failsafe tries first for a device without a route of its own.
type EmergencyStatus struct {
	// TrunkID is "" when no trunk is usable: the route is empty.
	TrunkID string
	// CarriesCallerID is false when that trunk cannot send the
	// emergency caller ID (from_user without send_pai): emergency calls
	// go out with the trunk's own number (decision P42).
	CarriesCallerID bool
}

// emergencyStatus reads the first trunk of a configuration's server
// emergency route.
func emergencyStatus(cfg astconf.Config) *EmergencyStatus {
	st := &EmergencyStatus{}
	if len(cfg.Emergency.Route) > 0 {
		st.TrunkID = cfg.Emergency.Route[0].TrunkID
		st.CarriesCallerID = astconf.FirstHopWithoutCallerID(cfg.Emergency.Route, cfg.Trunks) == ""
	}
	return st
}

// AsteriskInfo is Asterisk's version and start.
type AsteriskInfo struct {
	Version    string
	StartedAt  time.Time
	ReloadedAt time.Time
	// Build is the build the server read at the connect; nil until then.
	Build *AsteriskBuild
}

// ConfigStatus is the state of Asterisk's configuration files.
type ConfigStatus struct {
	Folder string
	// NATMediaWarning flags configurations that may advertise private audio outside the local networks.
	NATMediaWarning bool
	// Revision is a hash of the files of the last apply that wrote them;
	// "" before the first.
	Revision  string
	AppliedAt time.Time
	// Checked is false when the files on disk could not be compared (no
	// apply yet, or the folder was busy). MatchesDisk and Drift are then
	// unknown.
	Checked bool
	// MatchesDisk says the files on disk are still the ones of Revision.
	// Drift lists those that are not: changed by hand ("changed") or gone
	// ("added": an apply would write them again). The next apply
	// overwrites them. custom/ is never compared and never touched.
	MatchesDisk bool
	Drift       []astconf.Change
	// LastError is the last failed apply, nil when the last apply worked.
	LastError *ApplyError
	// ReloadPending lists modules whose files changed while Asterisk could
	// not be reached; they reload at the next connect.
	ReloadPending []string
	LoginPending  int
}

// RestartStatus says whether Asterisk runs older files than the ones on
// disk.
type RestartStatus struct {
	// Needed is true when a file that Asterisk reads only at its start
	// changed after it started. Files names them.
	Needed bool
	Files  []string
	// Since is when the oldest of those files changed.
	Since time.Time
	// Scheduled is the restart asked for and not yet seen, "" for none.
	Scheduled   RestartWhen
	ScheduledAt time.Time
}

// Service owns the server's link to Asterisk. It writes Asterisk's
// configuration from the Source, keeps the ARI connection up, runs the
// call engine on it and reports the state of all three.
type Service struct {
	o     Options
	clock clock.Clock
	dir   *directory
	tap   *tap
	eng   *engine.Engine
	// busy replaces callsUp in tests.
	busy func(context.Context) bool
	// firewallCovers says whether the firewall drops a network's SIP
	// packets now (SetFirewallCovers); guarded by mu
	firewallCovers func(netip.Prefix) bool

	changed  chan struct{}
	requests chan applyRequest
	linkUp   chan struct{}
	// contactsDue gets the number of each new connection (watchContacts).
	contactsDue chan int
	// backDue says that back has a device (watchBack).
	backDue chan struct{}
	// files guards the configuration folder: an apply and the status's
	// comparison take turns.
	files chan struct{}

	mu sync.Mutex
	st state

	// onApplied runs after each successful apply (OnApplied), under hmu.
	hmu       sync.Mutex
	onApplied []func(Model)

	// The pending change: when the first and the last change since the
	// last apply came. Changed sets them, the loop reads them, so the
	// debounce depends only on when changes came.
	cmu        sync.Mutex
	dirty      bool
	firstDirty time.Time
	lastDirty  time.Time
	loginRetry time.Time
	// aclRetry is when to look again whether the calls a held ACL reload
	// waits for have ended (holdACL).
	aclRetry time.Time
	// keptRetry is when to look again whether a device kept for an
	// emergency call may leave (keepEmergencyDevices)
	keptRetry    time.Time
	loginBackoff time.Duration
	// reloadRetry is when an apply runs again after a module did not
	// reload, so a reload is never left owed (the failsafe's emergency
	// numbers among it); reloadBackoff grows to a minute while it fails.
	reloadRetry   time.Time
	reloadBackoff time.Duration
	// logins is what each registering line sends to sign in, by trunk
	// id, as Asterisk has it since the last reload of res_pjsip.so
	// (signInNewLogins). Only applies touch it, and they run one at a time.
	logins map[string]string

	// regMu serializes registration queries so an older background poll
	// cannot overwrite a fresher on-demand status check.
	regMu sync.Mutex
	// lineOut wakes watchRegistrations when an answer names a line that is out.
	lineOut chan struct{}
	// regs holds the outbound registrations' states, by endpoint name.
	regs atomic.Pointer[map[string]string]
	// seconds holds the lines with a second server, by trunk id, under
	// secMu (second.go, #213).
	secMu   sync.Mutex
	seconds map[string]*secondServer
	// signsIn are the trunks that sign in, by endpoint name, under secMu.
	signsIn map[string]bool
	// written holds the lines on their second server in the configuration
	// found at the start, read once (writtenSeconds), under secMu.
	written map[string]time.Time
	// reach is the last trunkReach liveTrunks saw, under secMu.
	reach map[string]bool
	// leftOut holds the trunks the last written apply left out, with the
	// refused address their host name led to (#112).
	leftOut atomic.Pointer[map[string]netip.Addr]
	// refused holds the host names the lines in leftOut are out for, by
	// trunk id. Only applies touch it, and they run one at a time.
	refused map[string][]string
	// noSource holds Trunk.NoSource of the last written apply, by trunk
	// id, in the same way.
	noSource map[string][]string
	// localName holds which names led into the local networks, in the same way
	localName map[string]bool
	nat       natCheck
	external  externalAddress
	// names is what the server knows about the lines' host names (#2991);
	// readNames says that the written ones were read, only applies touch it.
	names     astconf.Names
	readNames bool
	// ledTo are the records of the names Asterisk has, for followNames
	ledTo    map[string]astconf.NameRecords
	families atomic.Pointer[lineFamilies]
	// withoutAddress are the lines that take emergency calls only while
	// the external address is unknown (noteLinesWithoutAddress).
	withoutAddress atomic.Pointer[[]string]
	// linesCut are the lines whose names lead to more addresses than Asterisk
	// takes (astconf.LinesCut).
	linesCut atomic.Pointer[[]string]
	// lastDevices holds the devices of the last model Asterisk got, by id, and
	// keptDevices those of them that left the phone system and stay for an
	// emergency call (keepEmergencyDevices). Only applies touch them.
	lastDevices map[string]astconf.Device
	keptDevices map[string]bool
	memory      emergencyMemory
	// silent holds the lines' names the last written apply got no answer
	// for; watchNames looks them up again (#2810).
	silent     atomic.Pointer[[]string]
	namesWatch chan struct{}
	// blocksAsk has the module asked for the address list (blocks.go);
	// blocksMoved runs after the list moved, guarded by mu
	blocksAsk   chan struct{}
	blocksMoved func()
	// testing counts the connection tests running on each trunk, by
	// endpoint name (HoldTrunk).
	testMu  sync.Mutex
	testing map[string]int
	// watching names the trunks whose registration WatchRegistration
	// follows, by endpoint name; life is the service's lifetime, which
	// ends those watches (Start sets it).
	watching map[string]bool
	life     context.Context
	// gaveUp is when a watch last ended with the trunk's sign-in still
	// dropped, by endpoint name: the poll leaves it alone for
	// registrationRetryAfter.
	gaveUp map[string]time.Time
	// trunkLocks let one sign-in of a trunk through at a time; signIns
	// holds the sign-ins still waiting for their answer. Both by endpoint
	// name, under signMu (signin.go, #1867).
	signMu     sync.Mutex
	trunkLocks map[string]chan struct{}
	signIns    map[string]*signIn
	// outdatedSaid is set once the server said an older Asterisk build
	// (Options.Outdated): once per start.
	outdatedSaid bool

	// Counters for the tests.
	applies  atomic.Int64
	connects atomic.Int64

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type state struct {
	connected     bool
	everConnected bool
	since         time.Time
	reconnects    int64
	linkError     string
	info          *ari.Info
	// build is the running Asterisk's build (AsteriskBuild), read again
	// after every connect.
	build AsteriskBuild

	revision        string
	appliedAt       time.Time
	applied         astconf.Files
	emergency       *EmergencyStatus
	natConfigured   bool
	natMediaWarning bool
	lastError       *ApplyError
	pending         map[string]bool
	pendingAt       time.Time
	// aclHeld says the pending res_pjsip.so reload is one the address
	// list alone asked for, held while calls are up (holdACL).
	aclHeld bool
	// blocks is where the address list is held (blocks.go)
	blocks blockState
	// aclStart says that hold was made before the server started: it
	// waits for calls in the failsafe only (P154e)
	aclStart bool
	// engFailing and astFailing are when the looks at the engine's and
	// at Asterisk's calls began to fail, zero while they answer;
	// engStuck and astStuck say they failed for failsafeLookStuck
	// (noteLook).
	engFailing, astFailing time.Time
	engStuck, astStuck     bool
	// aclStartFile is the address list the start hold is for: a later
	// list follows the ordinary rule (P154f)
	aclStartFile []byte
	// aclLoaded is pjsip_acl.conf as Asterisk last loaded it
	aclLoaded    []byte
	loginPending int

	restartFiles []string
	restartSince time.Time
	// servesTLS says the running Asterisk has the TLS transport
	// (learnTransports, transports.go); writesTLS says the applied
	// configuration writes it.
	servesTLS, writesTLS bool
	// noBulkRegistration says the running Asterisk cannot sign a line in
	// for a block of numbers (learnBulkRegistration, bulkreg.go)
	noBulkRegistration bool
	// noLocations says the running Asterisk cannot send a caller's location
	// (learnLocations, locations.go)
	noLocations bool
	// noOpus says the running Asterisk does not translate Opus
	// (learnOpus, opus.go)
	noOpus bool
	// running are the transports Asterisk said it runs, nil while that is
	// not known (transports.go)
	running     map[string]astconf.TransportBind
	scheduled   RestartWhen
	scheduledAt time.Time

	// online are the devices' endpoints Asterisk calls online, heard those
	// an event told of since the connect; contacts are the contacts
	// (reach.go). connection counts the connects, and devicesKnown says the
	// contacts of this one are read.
	online, heard map[string]bool
	contacts      asterisk.Contacts
	// lineAt is where the requests of each line go that Asterisk has, by
	// endpoint (lineAddresses)
	lineAt       map[string]string
	connection   int
	devicesKnown bool
	// back are the devices whose app attached its socket again, by endpoint
	// (DeviceBack).
	back map[string]*backDevice
	// kept are the devices the SIP keeper holds without their app since the
	// server's restart, by endpoint, and until when (keepDevices).
	kept map[string]time.Time
	// before is who was registered as the connection went, away whom Asterisk's
	// restart at awaySince cost and who is not back (away.go).
	before    before
	away      map[string]bool
	awaySince time.Time
	// trunkReach is whether Asterisk reaches each trunk's provider, by
	// endpoint name, from the endpoint events and the contacts
	// (readTrunkReach); reachEvents counts those events.
	trunkReach  map[string]bool
	reachEvents int
	// trunkUnqualified names the trunks whose contacts Asterisk does not
	// qualify (NonQual), from the last "pjsip show contacts": their
	// endpoint state says nothing about the provider (#428, #510).
	trunkUnqualified map[string]bool
	// freshUntil is until when a sign-in without an answer is one that has not
	// had its answer since Asterisk started; answered are the trunks whose
	// provider answered it since, by endpoint name (#3106).
	freshUntil time.Time
	answered   map[string]bool
}

type applyRequest struct {
	done chan applyOutcome
}

type applyOutcome struct {
	res ApplyResult
	err error
}

// New returns a service. It does nothing until Start.
func New(o Options) (*Service, error) {
	if o.ConfigDir == "" || o.Source == nil || o.Link == nil {
		return nil, errors.New("pbx: ConfigDir, Source and Link are required")
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Debounce <= 0 {
		o.Debounce = 500 * time.Millisecond
	}
	if o.MaxDelay < o.Debounce {
		o.MaxDelay = 5 * time.Second
		if o.MaxDelay < o.Debounce {
			o.MaxDelay = o.Debounce
		}
	}
	if o.LookupEvery <= 0 {
		o.LookupEvery = lookupEvery
	}
	if o.Journal == nil {
		o.Journal = newRecentJournal(1000)
	}
	s := &Service{
		o:           o,
		clock:       o.Clock,
		dir:         newDirectory(),
		changed:     make(chan struct{}, 1),
		namesWatch:  make(chan struct{}, 1),
		blocksAsk:   make(chan struct{}, 1),
		requests:    make(chan applyRequest),
		linkUp:      make(chan struct{}, 1),
		contactsDue: make(chan int, 1),
		backDue:     make(chan struct{}, 1),
		lineOut:     make(chan struct{}, 1),
		files:       make(chan struct{}, 1),
	}
	if o.Routing != nil {
		o.Routing = &addressRouting{RoutingSource: o.Routing, s: s}
		s.o.Routing = o.Routing
	}
	s.memory.noted = make(chan struct{}, 1)
	s.st.since = o.Clock.Now()
	s.st.online = map[string]bool{}
	s.st.pending = map[string]bool{}
	s.tap = &tap{Link: o.Link, out: make(chan asterisk.Event, 1024), listed: make(chan listing), svc: s}
	var dir engine.Directory = s.dir
	if o.Directory != nil {
		dir = o.Directory
	}
	// Resolvers join the registry the caller gave, or one of their own.
	dests := o.Destinations
	if len(o.Resolvers) > 0 {
		if dests == nil {
			ring := o.RingTimeout
			if ring <= 0 {
				ring = 30 * time.Second
			}
			dests = engine.NewDestinations(ring)
		}
		for kind, r := range o.Resolvers {
			dests.Register(kind, r)
		}
	}
	ecfg := engine.Config{
		Destinations:   dests,
		Features:       o.Features,
		Asterisk:       s.tap,
		Routing:        o.Routing,
		TrunkDown:      s.trunkDown,
		OnSecondServer: s.onSecond,
		TrunkHeld:      s.TrunkHeld,
		Directory:      dir,
		Journal:        o.Journal,
		Sink:           o.Sink,
		Clock:          o.Clock,
		RingTimeout:    o.RingTimeout,
		Pickup:         o.Pickup,
		DialCodes:      o.DialCodes,
		// A refused call says why before it ends (#276).
		Announcements:  o.Announcements,
		Companions:     o.Companions,
		BridgeDTMF:     o.BridgeDTMF,
		Next:           o.Next,
		EmergencyNoted: s.noteEmergency,
		ListsContacts:  o.Control != nil,
	}
	if r, ok := o.Link.(asterisk.Recordings); ok {
		// A recording a call drops is removed over the same connection.
		ecfg.Recordings = r
	}
	if o.Control != nil {
		ecfg.KeepEmergencyAt = KeepEmergencyAt(o.Control)
		ecfg.FailsafeEmergencyAt = FailsafeEmergencyAt(o.Control)
		ecfg.LineAnswers = LineAnswers(o.Control)
	}
	if o.Tune != nil {
		o.Tune(&ecfg)
	}
	eng, err := engine.New(ecfg)
	if err != nil {
		return nil, err
	}
	s.eng = eng
	o.Metrics.SetConnected(false)
	return s, nil
}

// Start applies the configuration and starts the connection, the engine
// and the loop that follows changes, all in the background. It returns at
// once: the server serves its console while Asterisk is unreachable.
func (s *Service) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	s.testMu.Lock()
	s.life = ctx
	s.testMu.Unlock()
	run := func(f func()) {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			f()
		}()
	}
	s.recallEmergencies(ctx)
	s.recallBefore()
	run(func() { s.rememberEmergencies(ctx) })
	run(func() { s.loop(ctx) })
	run(func() {
		// Before the connection, so the first call knows them
		s.keepDevices(ctx)
		run(func() { s.watchKept(ctx) })
		_ = s.o.Link.Run(ctx)
	})
	run(func() { s.tap.run(ctx) })
	run(func() { s.watchContacts(ctx) })
	run(func() { s.watchDownLines(ctx) })
	run(func() { s.watchBack(ctx) })
	run(func() { s.watchRegistrations(ctx) })
	run(func() { s.watchNames(ctx) })
	run(func() { s.watchBlocks(ctx) })
	run(func() { s.watchAddresses(ctx) })
	run(func() {
		if err := s.eng.Run(ctx); err != nil {
			logging.Logf("pbx", "ERROR: the call engine stopped: %v", err)
		}
	})
	if s.o.Bus != nil {
		sub := s.o.Bus.Subscribe(events.TypeSettingsChanged)
		run(func() {
			defer s.o.Bus.Unsubscribe(sub)
			for {
				select {
				case <-ctx.Done():
					return
				case ev, ok := <-sub.Ch:
					if !ok {
						return
					}
					if ev.Data["what"] == events.SettingsConfig {
						s.Changed()
					}
				}
			}
		})
	}
}

// Leaving tells the engine that the server stops, before Stop, which comes last:
// the requests and jobs still out need the engine (engine.Engine.Leaving).
func (s *Service) Leaving() {
	if s != nil && s.eng != nil {
		s.eng.Leaving()
	}
}

// Stop ends the connection, the engine and the loop, and waits for them.
// It sends nothing to Asterisk: calls that are up stay up, and new calls
// take the failsafe dialplan until a server connects again.
func (s *Service) Stop() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
	s.keepBefore()
}

// Changed tells the service that the model changed. It applies the change
// once no further change came for Options.Debounce, and at the latest
// after Options.MaxDelay; changes in between are applied together.
func (s *Service) Changed() {
	if s == nil {
		return
	}
	now := s.clock.Now()
	s.cmu.Lock()
	if !s.dirty {
		s.dirty, s.firstDirty = true, now
	}
	s.lastDirty = now
	s.cmu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// due is when the pending change is applied: Debounce after the last
// change, at the latest MaxDelay after the first.
func (s *Service) due() (time.Time, bool) {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	var at time.Time
	if s.dirty {
		at = s.lastDirty.Add(s.o.Debounce)
		if latest := s.firstDirty.Add(s.o.MaxDelay); latest.Before(at) {
			at = latest
		}
	}
	for _, retry := range []time.Time{s.loginRetry, s.reloadRetry, s.aclRetry, s.keptRetry} {
		if !retry.IsZero() && (at.IsZero() || retry.Before(at)) {
			at = retry
		}
	}
	return at, !at.IsZero()
}

// take marks the pending change as being applied. Changes after this
// moment wait for the next apply.
func (s *Service) take() {
	s.cmu.Lock()
	s.dirty = false
	s.loginRetry, s.reloadRetry, s.aclRetry, s.keptRetry = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	s.cmu.Unlock()
}

// Apply builds, writes and reloads the configuration now, after any apply
// that runs, and returns what changed. A failure is an *ApplyError.
func (s *Service) Apply(ctx context.Context) (ApplyResult, error) {
	req := applyRequest{done: make(chan applyOutcome, 1)}
	select {
	case s.requests <- req:
	case <-ctx.Done():
		return ApplyResult{}, ctx.Err()
	}
	select {
	case out := <-req.done:
		return out.res, out.err
	case <-ctx.Done():
		return ApplyResult{}, ctx.Err()
	}
}

// Restart asks Asterisk to restart through its remote console. It is the
// one way the service brings changes to the files Asterisk reads only at
// start into effect, and the service never does it by itself: a restart
// ends the calls that are up ("now"), or waits until none is ("idle").
// Asterisk restarts in place, in the same process and container, so this
// works the same in Docker and under systemd.
func (s *Service) Restart(ctx context.Context, when RestartWhen) error {
	var command string
	switch when {
	case RestartWhenIdle:
		command = "core restart when convenient"
	case RestartNow:
		command = "core restart now"
	default:
		return fmt.Errorf("pbx: restart %q: use idle or now", when)
	}
	if s.o.Control == nil {
		return fmt.Errorf("pbx: no control socket to restart Asterisk with: %w", ErrNotRunning)
	}
	// Compared with Asterisk's start time, so the wall clock.
	at := time.Now()
	if err := s.o.Control.Send(ctx, command); err != nil {
		return err
	}
	s.o.Metrics.Restarted()
	logging.Logf("pbx", "Asked Asterisk to restart (%s)", when)
	s.mu.Lock()
	s.st.scheduled, s.st.scheduledAt = when, at
	s.mu.Unlock()
	return nil
}

// How often ReadAgain asks again while Asterisk still does another reload, a
// second apart.
const readAgainTries = 60

var readAgainWait = time.Second

// ReadAgain has Asterisk read all of its configuration again, the custom/ folder
// too, which an apply alone does not look at. Asterisk refuses it while it does
// another reload, such as those of the apply right before.
func (s *Service) ReadAgain(ctx context.Context) error {
	if s.o.Control == nil {
		return ErrNotRunning
	}
	for range readAgainTries {
		out, err := s.o.Control.Command(ctx, "core reload")
		if err != nil || !strings.Contains(strings.ToLower(out), "already in progress") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readAgainWait):
		}
	}
	return errors.New("core reload: another reload did not end")
}

// Port returns the port to Asterisk, for parts that set device, presence
// and mailbox states. A nil service returns nil.
func (s *Service) Port() asterisk.Port {
	if s == nil {
		return nil
	}
	return s.o.Link
}

// OnlineDevices returns the endpoint names (dev-<id>) of the devices that
// are registered now. A nil service returns none.
func (s *Service) OnlineDevices() map[string]bool { return s.RegisteredEndpoints() }

// Connected reports whether the ARI connection is up. A nil service
// (NEOPBX_ASTERISK off) is never connected.
func (s *Service) Connected() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.connected
}

// ConnectedSince is when the ARI connection came up the last time, zero
// while it is down: the web caller's socket moves no device for an hour
// after it (#2319).
func (s *Service) ConnectedSince() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.st.connected {
		return time.Time{}
	}
	return s.st.since
}

// Status reports the state of the link. A nil service reports Enabled
// false.
func (s *Service) Status(ctx context.Context) Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	st := Status{
		Enabled:    true,
		Connected:  s.st.connected,
		Since:      s.st.since,
		Reconnects: s.st.reconnects,
		LinkError:  s.st.linkError,
		Config: ConfigStatus{
			Folder:          s.o.ConfigDir,
			NATMediaWarning: s.st.natMediaWarning || (s.st.natConfigured && slices.Contains(s.st.restartFiles, astconf.FilePJSIPTransport)),
			Revision:        s.st.revision,
			AppliedAt:       s.st.appliedAt,
			LastError:       s.st.lastError,
			ReloadPending:   sortedKeys(s.st.pending),
			LoginPending:    s.st.loginPending,
		},
		Restart: RestartStatus{
			Needed:      len(s.st.restartFiles) > 0,
			Files:       append([]string{}, s.st.restartFiles...),
			Since:       s.st.restartSince,
			Scheduled:   s.st.scheduled,
			ScheduledAt: s.st.scheduledAt,
		},
	}
	if e := s.st.emergency; e != nil {
		c := *e
		st.Emergency = &c
	}
	if s.st.info != nil {
		st.Asterisk = &AsteriskInfo{Version: s.st.info.Version, StartedAt: s.st.info.StartedAt, ReloadedAt: s.st.info.ReloadedAt}
		if s.st.build.Read {
			b := s.st.build
			st.Asterisk.Build = &b
		}
	}
	applied := s.st.applied
	for _, r := range s.dir.resources() {
		if s.registered(r) {
			st.RegisteredDevices++
		}
	}
	s.mu.Unlock()

	// An apply holds the folder while it reloads, which can take long
	// when Asterisk hangs; the status then answers without the comparison.
	fctx, fcancel := context.WithTimeout(ctx, statusFilesWait)
	if applied != nil && s.lockFiles(fctx) {
		plan, err := astconf.Plan(s.o.ConfigDir, applied)
		s.unlockFiles()
		if err == nil {
			st.Config.Checked = true
			st.Config.Drift = plan.Changes
			st.Config.MatchesDisk = len(plan.Changes) == 0
		}
	}
	fcancel()
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if calls, err := s.eng.Calls(cctx); err == nil {
		st.ActiveCalls = len(calls)
	}
	return st
}

// statusFilesWait is how long Status waits for an apply to let go of the
// configuration folder.
const statusFilesWait = time.Second

func (s *Service) lockFiles(ctx context.Context) bool {
	select {
	case s.files <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) unlockFiles() { <-s.files }

// loop applies at the start and after changes, one apply at a time, and
// handles each new connect.
func (s *Service) loop(ctx context.Context) {
	s.take()
	// What the running Asterisk serves decides where devices on TLS run
	s.learnTransports(ctx)
	s.learnBulkRegistration(ctx)
	s.learnLocations(ctx)
	s.learnOpus(ctx)
	_, _ = s.apply(ctx, "start")
	var timer clock.Timer
	var fire <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
		}
		timer, fire = nil, nil
	}
	defer stopTimer()
	for {
		stopTimer()
		if at, ok := s.due(); ok {
			if at.After(s.clock.Now()) {
				// At at itself: a duration read before the timer is made
				// lands late when the clock moves in between, and a
				// manual clock then never reaches it (#2342)
				timer = clock.NewTimerAt(s.clock, at)
				fire = timer.C()
			}
			// Checked again once the timer is set: a clock that moves on
			// between the reading and the timer (a test's manual clock)
			// leaves the timer waiting past the time it was for (#249)
			if !s.clock.Now().Before(at) {
				s.take()
				_, _ = s.apply(ctx, "change")
				continue
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.changed:
		case <-fire:
		case req := <-s.requests:
			s.take()
			res, err := s.apply(ctx, "request")
			req.done <- applyOutcome{res, err}
		case <-s.linkUp:
			s.onConnect(ctx)
			// A restart brings up the transports written since the last
			// one: the TLS listener moves the devices set to TLS onto it
			moved := s.learnTransports(ctx)
			moved = s.learnBulkRegistration(ctx) || moved
			moved = s.learnLocations(ctx) || moved
			moved = s.learnOpus(ctx) || moved
			s.mu.Lock()
			pending := s.st.loginPending > 0 || s.st.pending["res_pjsip.so"]
			s.mu.Unlock()
			if pending || moved {
				s.take()
				_, _ = s.apply(ctx, "reconnect")
			}
			s.connects.Add(1)
		}
	}
}

// apply builds the model, renders it, writes what changed and reloads
// what it touches. A failure before the write leaves the old files and
// the old directory.
func (s *Service) apply(ctx context.Context, why string) (ApplyResult, error) {
	defer s.applies.Add(1)
	for pass := 0; pass < 2; pass++ {
		s.mu.Lock()
		served, noBulk, noOpus, noLocations := s.st.servesTLS, s.st.noBulkRegistration, s.st.noOpus, s.st.noLocations
		s.mu.Unlock()
		model, sourceErr := s.o.Source.Model(WithOpus(WithBulkRegistration(WithServesTLS(ctx, served), !noBulk), !noOpus))
		if noOpus {
			model.Asterisk = astconf.WithoutOpus(model.Asterisk)
		}
		if noLocations {
			model.Asterisk = astconf.WithoutLocations(model.Asterisk)
		}
		s.mu.Lock()
		pending := s.st.loginPending
		s.mu.Unlock()
		if sourceErr == nil {
			pending = len(model.LoginChanges)
			s.pendingLogins(pending)
		}
		result, err := s.applyModel(ctx, why, model, sourceErr)
		if errors.Is(err, errGeneration) {
			return s.loginFailure(errGeneration)
		}
		if err != nil {
			if pending > 0 || sourceErr != nil {
				s.retryLogins()
			}
			return result, err
		}
		if pending == 0 {
			return result, nil
		}
		s.mu.Lock()
		skipped := s.st.pending["res_pjsip.so"]
		s.mu.Unlock()
		if skipped {
			return s.loginFailure(errFence)
		}
		publish, err := s.advanceLogins(ctx, model)
		if err != nil {
			return s.loginFailure(err)
		}
		if !publish {
			s.pendingLogins(0)
			return result, nil
		}
	}
	return s.loginFailure(errFence)
}

// LeftOut returns the trunks the last written apply left out because a
// host name of theirs led to the server itself, with the address it led
// to (#112). They are not in Asterisk: not registered and not dialled.
func (s *Service) LeftOut() map[string]netip.Addr {
	if m := s.leftOut.Load(); m != nil {
		return *m
	}
	return nil
}

// nameRecheck is how long after an apply the names it got no answer for are
// looked up again, and how often while none answers.
const nameRecheck = 15 * time.Second

// watchNames looks the lines' names up again the last apply got no answer
// for, and applies again once one answers: a line whose name leads to this
// server is left out then (#2810). It looks up beside the loop, so a name
// that never answers holds up no apply more than its own lookup there.
func (s *Service) watchNames(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.namesWatch:
		}
		for {
			t := s.clock.NewTimer(nameRecheck)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C():
			}
			names := *s.silent.Load()
			if len(names) == 0 {
				break
			}
			if astconf.AnyAnswers(ctx, names, s.o.Lookup) && ctx.Err() == nil {
				s.Changed()
				break
			}
		}
	}
}

func (s *Service) loginFailure(err error) (ApplyResult, error) {
	s.retryLogins()
	logging.Logf("pbx", "WARN: login change pending: %s", err)
	return ApplyResult{}, &ApplyError{Code: ErrCodeLoginPending, Detail: err.Error(), At: s.clock.Now().UTC()}
}

func (s *Service) applyModel(ctx context.Context, why string, model Model, sourceErr error) (ApplyResult, error) {
	fail := func(code string, err error) (ApplyResult, error) {
		e := &ApplyError{Code: code, Detail: err.Error(), At: s.clock.Now().UTC()}
		if ctx.Err() != nil {
			// The server is stopping: no failure, the next start applies it
			logging.Logf("pbx", "Asterisk's configuration was not applied (%s): the server is stopping", why)
			return ApplyResult{}, e
		}
		s.mu.Lock()
		s.st.lastError = e
		s.mu.Unlock()
		s.o.Metrics.Applied(true)
		logging.Logf("pbx", "ERROR: Asterisk's configuration was not applied (%s): %s", why, e.Detail)
		return ApplyResult{}, e
	}
	if sourceErr != nil {
		return fail(ErrCodeSource, sourceErr)
	}
	devicesNow := s.keepEmergencyDevices(ctx, &model)
	// A line whose host name now leads to the server itself is left out
	// of this apply, and the rest applies: one provider's DNS must not
	// hold back every change (#112). The line's state says why, and it
	// comes back at the first apply that finds the name right again.
	leftOut := map[string]netip.Addr{}
	refused := map[string][]string{}
	wasOut := s.LeftOut()
	lookup := s.lookNames(ctx, model.Asterisk)
	names := astconf.TrunkNames(model.Asterisk.Trunks)
	problems := astconf.TrunkNameProblems(ctx, model.Asterisk, lookup)
	unanswered := astconf.Unanswered(ctx, model.Asterisk.Trunks, lookup)
	for _, p := range problems {
		refused[p.TrunkID] = append(refused[p.TrunkID], p.Name)
		if _, seen := leftOut[p.TrunkID]; !seen {
			leftOut[p.TrunkID] = p.Address
			if _, was := wasOut[p.TrunkID]; !was {
				logging.Logf("pbx", "WARN: trunk %s is left out of Asterisk's configuration: %s %s", p.TrunkID, p.Field, p.Problem)
			}
		}
	}
	var silent []string
	for id, names := range unanswered {
		silent = append(silent, names...)
		// A line that is out for a name stays out while nothing says that
		// the name leads elsewhere now (#2810)
		for _, name := range names {
			if slices.Contains(s.refused[id], name) {
				refused[id] = append(refused[id], name)
				if _, seen := leftOut[id]; !seen {
					leftOut[id] = wasOut[id]
				}
			}
		}
	}
	for id := range wasOut {
		if _, still := leftOut[id]; !still {
			logging.Logf("pbx", "trunk %s is back in Asterisk's configuration: its host names no longer lead to the server", id)
		}
	}
	if len(leftOut) > 0 {
		out := map[string]bool{}
		for id := range leftOut {
			out[id] = true
		}
		model.Asterisk = astconf.WithoutTrunks(model.Asterisk, out)
	}
	slices.Sort(silent)
	silent = slices.Compact(silent)
	model.Asterisk.System.ExternalIP = s.externalIP(ctx, model.Asterisk.System, lookup)
	model.Asterisk = astconf.WithTrunkSources(ctx, model.Asterisk, lookup)
	var overIPv6 map[string]bool
	families := &lineFamilies{names: names, cfg: astconf.Config{System: model.Asterisk.System, Trunks: model.Asterisk.Trunks}}
	model.Asterisk, overIPv6 = astconf.WithTrunkFamilies(ctx, model.Asterisk, lookup, s.o.HasRoute, s.overIPv6(), true)
	model.Asterisk = astconf.WithPublicAddress(ctx, model.Asterisk, lookup, s.o.SendsFrom)
	families.public = model.Asterisk.System.PublicAddress
	var localName map[string]bool
	model.Asterisk, localName = astconf.WithLocalTrunks(ctx, model.Asterisk, lookup, s.localName)
	noSource := map[string][]string{}
	for i := range model.Asterisk.Trunks {
		t := &model.Asterisk.Trunks[i]
		for _, name := range unanswered[t.ID] {
			// The same for a proxy that is no source of the line's calls
			if slices.Contains(s.noSource[t.ID], name) && !slices.Contains(t.NoSource, name) {
				t.NoSource = append(t.NoSource, name)
			}
		}
		noSource[t.ID] = t.NoSource
	}
	// A line on its second server registers there (#213)
	model.Asterisk.Trunks = s.noteSecondServers(model.Asterisk.Trunks)
	// and the failsafe tries it there first, as the engine does
	model.Asterisk = s.secondFirst(model.Asterisk)
	nctx, ncancel := context.WithTimeout(ctx, natCheckBudget)
	withoutAddress := astconf.NATView{Lookup: lookup, Source: s.o.SendsFrom}.LinesWithoutAddress(nctx, model.Asterisk)
	ncancel()
	model.Asterisk = astconf.WithoutFallbackOver(model.Asterisk, withoutAddress)
	if s.o.Lookup != nil {
		model.Asterisk.Names = s.names.Records(model.Asterisk.System, model.Asterisk.Trunks)
	}
	s.placeBlocks(&model.Asterisk)
	files, err := astconf.Render(model.Asterisk)
	if err != nil {
		return fail(ErrCodeInvalid, err)
	}
	rev := revision(files)

	if !s.lockFiles(ctx) {
		return fail(ErrCodeWrite, ctx.Err())
	}
	// A new block in the address list changes pjsip_acl.conf alone. Its
	// reload of res_pjsip waits while calls are up, since a reload of the
	// SIP module touches every call, but only where the firewall set
	// already drops the new blocks and the change adds blocks and nothing
	// else. A removed block, a new allowed network, or a block the
	// firewall does not drop yet reloads at once (decisions P154, P154a).
	s.mu.Lock()
	first := s.st.applied == nil
	s.mu.Unlock()
	// A reload the server held for calls before it restarted waits, at
	// its first apply, while a call is up in the failsafe (P154e): the
	// moment the server starts is the moment calls are there
	startHeld := first && s.heldBeforeStart(files)
	s.mu.Lock()
	before := s.st.applied
	if startHeld {
		s.st.aclHeld, s.st.aclStart, s.st.aclStartFile = true, true, files[astconf.FilePJSIPACL]
	}
	if s.st.aclStart && !bytes.Equal(s.st.aclStartFile, files[astconf.FilePJSIPACL]) {
		// The list changed since the start: the ordinary rule decides
		s.st.aclStart = false
	}
	aclOnly := len(model.LoginChanges) == 0 && before != nil && pjsipOthersEqual(before, files) &&
		(s.st.aclHeld || (!s.st.pending["res_pjsip.so"] && !bytes.Equal(before[astconf.FilePJSIPACL], files[astconf.FilePJSIPACL])))
	// Held since the start: only for calls in the failsafe, whether the
	// firewall drops the blocks or not
	waitFailsafe := s.st.aclStart && len(model.LoginChanges) == 0 && (startHeld || aclOnly)
	mayHold := !s.st.aclStart && aclOnly && s.onlyDropped(s.st.aclLoaded, files[astconf.FilePJSIPACL])
	s.mu.Unlock()
	// Asked only when it decides: it may ask Asterisk (applies run one at
	// a time, lockFiles)
	var hold bool
	var recheck func(context.Context) bool
	switch {
	case waitFailsafe:
		recheck = func(ctx context.Context) bool { return s.failsafeUp(ctx, true) }
	case mayHold:
		recheck = s.callsUp
	}
	if recheck != nil {
		hold = recheck(ctx)
	}
	s.mu.Lock()
	var opts astconf.Options
	if (s.st.pending["res_pjsip.so"] && !(s.st.aclHeld && hold)) || len(model.LoginChanges) > 0 {
		opts.Reload = append(opts.Reload, "res_pjsip.so")
		if s.st.pending["pbx_config.so"] {
			opts.Reload = append(opts.Reload, "pbx_config.so")
		}
	}
	s.mu.Unlock()
	var handEdited map[string]bool
	if before != nil {
		if plan, err := astconf.Plan(s.o.ConfigDir, before); err == nil {
			handEdited = map[string]bool{}
			for _, c := range plan.Changes {
				handEdited[c.File] = true
			}
		}
	}
	rl := &reloader{s: s, locations: astconf.SendsLocations(model.Asterisk), holdPJSIP: hold, recheck: recheck, current: func() bool {
		return model.PublicationsCurrent == nil || model.PublicationsCurrent(ctx, model.LoginChanges)
	}}
	if !rl.current() {
		s.unlockFiles()
		return ApplyResult{}, errGeneration
	}
	var reload astconf.Reloader = rl
	if l, ok := s.o.Control.(astconf.EndpointLister); ok {
		reload = listingReloader{reloader: rl, list: l, files: files}
	}
	res, err := astconf.Apply(ctx, s.o.ConfigDir, files, reload, opts)
	s.unlockFiles()
	if errors.Is(err, errGeneration) {
		return ApplyResult{}, errGeneration
	}
	if err != nil && len(rl.failed) == 0 && !errors.Is(err, astconf.ErrEndpointCheck) {
		return fail(ErrCodeWrite, err)
	}

	// The files are in place.
	s.noteLinesWithoutAddress(withoutAddress)
	s.noteLinesCut(astconf.LinesCut(model.Asterisk))
	s.lastDevices = devicesNow
	s.keptEndpoints(devicesNow)
	now := s.clock.Now().UTC()
	var overwritten []string
	for _, c := range res.Changes {
		if handEdited[c.File] {
			overwritten = append(overwritten, c.File)
		}
	}
	if len(overwritten) > 0 {
		logging.Logf("pbx", "WARN: replaced files that were changed by hand since the last apply: %s (keep local changes in %s)",
			strings.Join(overwritten, ", "), filepath.Join(s.o.ConfigDir, astconf.CustomDir))
	}
	s.dir.set(model.Extensions, model.Devices)
	// The first device or line makes the PJSIP endpoint event source
	// that a fresh server's subscription waits for (#175).
	if r, ok := s.o.Link.(interface{ Resubscribe() }); ok {
		r.Resubscribe()
	}
	s.mu.Lock()
	if before == nil && !s.st.pending["res_pjsip.so"] {
		// Asterisk reads the files at hand
		s.st.aclLoaded = files[astconf.FilePJSIPACL]
	}
	s.st.applied, s.st.revision = files, rev
	s.st.emergency = emergencyStatus(model.Asterisk)
	s.leftOut.Store(&leftOut)
	s.refused, s.noSource, s.localName = refused, noSource, localName
	families.over6 = overIPv6
	s.families.Store(families)
	s.silent.Store(&silent)
	s.st.natConfigured = model.Asterisk.System.ExternalAddress != ""
	moving := s.otherVersion(model.Asterisk.Trunks)
	s.nat.applied(model.Asterisk)
	s.st.writesTLS = model.Asterisk.System.TLS.Enabled
	s.st.natMediaWarning = model.Asterisk.System.NATMayAdvertisePrivateMedia()
	if len(res.Changes) > 0 || s.st.appliedAt.IsZero() {
		s.st.appliedAt = now
	}
	if err == nil {
		s.noteLinesLocked(model.Asterisk.Trunks)
		for _, module := range res.Reloaded {
			delete(s.st.pending, module)
			// A held reload counts as done for astconf; Asterisk still
			// has the list it had, and the hold goes on
			if module == "res_pjsip.so" && !rl.held {
				s.st.aclHeld, s.st.aclStart = false, false
				s.st.aclLoaded = files[astconf.FilePJSIPACL]
			}
		}
	}
	if rl.held || (hold && s.st.aclHeld) {
		s.st.pending["res_pjsip.so"] = true
		s.st.aclHeld = true
		s.st.pendingAt = time.Now()
	}
	for _, m := range rl.skipped {
		s.st.pending[m] = true
		// Compared with Asterisk's start time, so the wall clock.
		s.st.pendingAt = time.Now()
	}
	held := s.st.aclHeld
	s.mu.Unlock()
	if err == nil && slices.Contains(res.Reloaded, "res_pjsip.so") && !rl.held {
		// A reload nobody took leaves the address untold: the one that
		// follows signs the lines in again
		moved := !slices.Contains(rl.skipped, "res_pjsip.so") && s.externalTold(files)
		s.signInNewLogins(model.Asterisk.Trunks, moved)
		for _, name := range moving {
			s.WatchRegistration(name)
		}
	}
	if err == nil && slices.Contains(res.Reloaded, astconf.ModuleNames) && !slices.Contains(rl.skipped, astconf.ModuleNames) {
		s.followNames(model.Asterisk)
	}
	if held {
		s.cmu.Lock()
		s.aclRetry = s.clock.Now().Add(aclRecheck)
		s.cmu.Unlock()
		logging.Logf("pbx", "The address list's reload of res_pjsip.so waits until no call is up")
	}
	if len(silent) > 0 {
		select {
		case s.namesWatch <- struct{}{}:
		default:
		}
	}
	s.recheckRestart()
	if len(res.Changes) > 0 || res.CustomCreated {
		logging.Logf("pbx", "Applied Asterisk's configuration %s (%s): %s", rev, why, res.Summary())
	}
	if err != nil {
		s.retryReload()
		return fail(ErrCodeReload, err)
	}
	s.cmu.Lock()
	s.reloadBackoff = 0
	s.cmu.Unlock()
	s.mu.Lock()
	s.st.lastError = nil
	s.mu.Unlock()
	s.o.Metrics.Applied(false)
	// Asterisk runs this model now
	s.applied(model)
	if model.Asterisk.Blocked != nil && !s.ModuleHoldsBlocks() {
		s.askBlocks()
	}
	// A reload of res_pjsip may bring up a transport: the next apply
	// moves the devices onto it
	if slices.Contains(res.Reloaded, "res_pjsip.so") && s.learnTransports(ctx) {
		s.Changed()
	}
	if len(res.Reloaded) > 0 && s.learnOpus(ctx) {
		s.Changed()
	}
	return ApplyResult{Result: res, Revision: rev}, nil
}

// recheckRestart compares the files Asterisk reads only at start with
// Asterisk's start time: a file that changed after Asterisk started is
// not in effect. It adds the restart astconf owes for an option read only
// at start (#113). It needs Asterisk's start time, so it does nothing
// before the first connect.
func (s *Service) recheckRestart() {
	// What astconf owes besides: a file Asterisk reloads, but with an
	// option it reads only at start (pjsip.conf's endpoint_identifier_order)
	owed, err := astconf.ReadPending(s.o.ConfigDir)
	if err != nil {
		owed = astconf.Pending{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.info == nil || s.st.info.StartedAt.IsZero() || s.st.applied == nil {
		return
	}
	started := s.st.info.StartedAt
	var files []string
	var since time.Time
	for _, name := range s.st.applied.Names() {
		if !astconf.NeedsRestart(name) {
			continue
		}
		fi, err := os.Stat(filepath.Join(s.o.ConfigDir, name))
		if err != nil || !fi.ModTime().After(started) {
			continue
		}
		files = append(files, name)
		if since.IsZero() || fi.ModTime().Before(since) {
			since = fi.ModTime()
		}
	}
	// The transports reload, but Asterisk keeps a running one as it was: a
	// transport it runs with another protocol or address than the file, or
	// one the file no longer has, waits for a restart. While its list is not
	// known, a file newer than its start does (#2587).
	if path := filepath.Join(s.o.ConfigDir, astconf.FilePJSIPTransport); !slices.Contains(files, astconf.FilePJSIPTransport) {
		if fi, err := os.Stat(path); err == nil && fi.ModTime().After(started) && transportsWait(s.st.running, path) {
			files = append(files, astconf.FilePJSIPTransport)
			if since.IsZero() || fi.ModTime().Before(since) {
				since = fi.ModTime()
			}
		}
	}
	owedAt := owed.RestartWrittenAt
	if owedAt.IsZero() {
		owedAt = owed.WrittenAt
	}
	for _, name := range owed.RestartFiles {
		if slices.Contains(files, name) {
			continue
		}
		files = append(files, name)
		if !owedAt.IsZero() && (since.IsZero() || owedAt.Before(since)) {
			since = owedAt
		}
	}
	sort.Strings(files)
	s.st.restartFiles = files
	s.st.restartSince = since.UTC()
	if len(files) == 0 {
		s.st.restartSince = time.Time{}
	}
	if s.st.scheduled != "" && started.After(s.st.scheduledAt) {
		s.st.scheduled, s.st.scheduledAt = "", time.Time{}
	}
}

// OweReload notes that a module's files changed outside the
// configuration folder, now: the next connect reloads it unless Asterisk
// started after this (the media folder's music after a repair, #1885).
func (s *Service) OweReload(module string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.pending[module] = true
	s.st.pendingAt = time.Now()
}

// onConnect runs after every connect: it learns Asterisk's start time,
// reloads what changed while Asterisk could not be reached, checks
// whether a restart is needed, and counts the registered devices.
func (s *Service) onConnect(ctx context.Context) {
	ictx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.readBuild(ictx)
	info, err := s.o.Link.Info(ictx)
	if err != nil {
		logging.Logf("pbx", "WARN: Asterisk did not say when it started: %v", err)
	} else {
		// astconf keeps what it still owes Asterisk next to the files; an
		// Asterisk that started after they were written read them all.
		if s.lockFiles(ictx) {
			if _, err := astconf.AsteriskStarted(s.o.ConfigDir, info.StartedAt); err != nil {
				logging.Logf("pbx", "WARN: Asterisk's start time did not reach the configuration folder: %v", err)
			}
			s.unlockFiles()
		}
		s.mu.Lock()
		restarted := s.st.info != nil && !s.st.info.StartedAt.Equal(info.StartedAt)
		up := s.clock.Now().Sub(info.StartedAt)
		s.st.info = &info
		s.asteriskAnswered(info.StartedAt)
		if s.o.Control != nil && (restarted || up >= 0 && up < recheckFor) {
			// Whom the last Asterisk reached stays: a line on its second server
			// does not go back to a first one that nothing says is there
			s.st.freshUntil, s.st.answered = s.clock.Now().Add(recheckFor), map[string]bool{}
			s.regs.Store(nil)
		}
		var pending []string
		read := info.StartedAt.After(s.st.pendingAt)
		if read {
			// Asterisk started after the files were written and read
			// them then, the address list too: nothing is held any more
			s.st.pending = map[string]bool{}
			s.st.aclHeld, s.st.aclStart = false, false
			s.st.aclLoaded = s.st.applied[astconf.FilePJSIPACL]
		} else {
			pending = sortedKeys(s.st.pending)
		}
		s.mu.Unlock()
		if read {
			s.cmu.Lock()
			s.aclRetry = time.Time{}
			s.cmu.Unlock()
		}
		if len(pending) > 0 {
			for _, m := range astconf.ReloadOrder(pending) {
				if m == "res_pjsip.so" {
					break
				}
				if err := s.reloadLink(ictx, m); err != nil {
					logging.Logf("pbx", "WARN: reload %s after the reconnect: %v", m, err)
					continue
				}
				s.mu.Lock()
				delete(s.st.pending, m)
				s.mu.Unlock()
			}
		}
		s.recheckRestart()
	}
	s.blocksAfterConnect()
	s.seedTrunkReach(ictx)
	if s.o.Control != nil {
		// Now, not with the next look of watchRegistrations
		_, _ = s.pollRegistrations(ictx)
	}
}

// seedTrunkReach learns after a connect whether Asterisk reaches each
// trunk's provider, from its contacts: the endpoint events tell only
// changes, so after a start a line whose provider never answers would stay
// unknown (#876). A trunk whose contacts Asterisk does not qualify
// (NonQual) has no reachability (#428).
func (s *Service) seedTrunkReach(ctx context.Context) {
	if s.o.Control == nil {
		return
	}
	if s.readTrunkReach(ctx) {
		s.liveTrunks()
	}
}

// readTrunkReach reads the trunks' contacts and reports whether Asterisk has
// checked one. After its start it has not for some seconds, and it sends no event
// for a server that is still gone then: the next looks of the background poll
// tell.
func (s *Service) readTrunkReach(ctx context.Context) (seen bool) {
	s.mu.Lock()
	before := s.st.reachEvents
	s.mu.Unlock()
	text, err := s.o.Control.Command(ctx, listContacts)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unqualified := unqualifiedTrunks(ParseContacts(text))
	if !s.st.freshUntil.IsZero() && s.clock.Now().Before(s.st.freshUntil) {
		// Asterisk says so of every contact it has not checked since its start
		maps.DeleteFunc(unqualified, func(name string, _ bool) bool {
			_, known := s.st.trunkReach[name]
			return known && !s.st.trunkUnqualified[name]
		})
	}
	s.st.trunkUnqualified = unqualified
	if s.st.reachEvents != before {
		return false // an event is newer than the answer
	}
	for name, c := range ParseContactLines(text) {
		if !strings.HasPrefix(name, engine.TrunkEndpointPrefix) || (c.Status != "Avail" && c.Status != "Unavail") {
			continue
		}
		if s.st.trunkReach == nil {
			s.st.trunkReach = map[string]bool{}
		}
		s.st.trunkReach[name] = c.Status == "Avail"
		seen = true
	}
	return seen
}

// listingReloader is the reloader with the check that a reload of
// res_pjsip.so took effect (astconf.EndpointLister, #113): Asterisk keeps
// its old objects when it refuses pjsip.conf, for example for an object
// defined twice, and still reports the reload as done. The control socket
// lists the endpoints (Control.PJSIPEndpoints): ARI's GET /endpoints/PJSIP
// still names an endpoint a reload removed.
type listingReloader struct {
	*reloader
	list  astconf.EndpointLister
	files astconf.Files
}

func (r listingReloader) PJSIPEndpoints(ctx context.Context) ([]string, error) {
	if slices.Contains(r.skipped, "res_pjsip.so") {
		// Asterisk does not run and reads the files when it starts
		return astconf.RenderedEndpoints(r.files), nil
	}
	return r.list.PJSIPEndpoints(ctx)
}

// reloader reloads a module over ARI while the connection is up, else
// through the control socket. When Asterisk does not run at all the
// module is skipped: Asterisk reads the new files when it starts.
type reloader struct {
	s       *Service
	current func() bool
	failed  []string
	skipped []string
	// locations says a line sends locations (loadLocations)
	locations bool
	// holdPJSIP leaves res_pjsip.so's reload out, held tells it was
	// (holdACL). recheck, for a reload that could have waited, looks once
	// more right before it goes out, so a call that came meanwhile holds
	// it too (P154f).
	holdPJSIP bool
	held      bool
	recheck   func(context.Context) bool
}

// reloadLink reloads a module over ARI. An Asterisk from before the module
// that limits SIP requests (LevelRequestLimit) or the one with the lines'
// names (LevelNames) does not know it, and there is nothing to reload.
func (s *Service) reloadLink(ctx context.Context, name string) error {
	err := s.o.Link.ReloadModule(ctx, name)
	if err != nil && name == astconf.ModuleLimits {
		s.askBlocks()
	}
	if ownModule(name) && errors.Is(err, asterisk.ErrNotFound) {
		return nil
	}
	return err
}

// ownModule reports whether a module is one of ours, which an older build
// lacks.
func ownModule(name string) bool { return name == astconf.ModuleLimits || name == astconf.ModuleNames }

func (r *reloader) ReloadModule(ctx context.Context, name string) error {
	if name == "res_pjsip.so" && !r.holdPJSIP && r.recheck != nil && r.recheck(ctx) {
		r.holdPJSIP = true
	}
	if name == "res_pjsip.so" && r.holdPJSIP {
		// It stays owed in Asterisk's configuration folder, so a restart of
		// the server does not forget it
		r.held = true
		return astconf.ErrReloadHeld
	}
	if name == "res_pjsip.so" && !r.current() {
		r.failed = append(r.failed, name)
		return errGeneration
	}
	if name == "res_pjsip.so" && r.locations {
		r.s.loadLocations(ctx)
	}
	if r.s.Connected() {
		err := r.s.reloadLink(ctx, name)
		if err == nil {
			return nil
		}
		if !errors.Is(err, asterisk.ErrUnavailable) {
			r.failed = append(r.failed, name)
			return err
		}
		if name == "res_pjsip.so" && !r.current() {
			return errGeneration
		}
	}
	if r.s.o.Control == nil {
		r.skipped = append(r.skipped, name)
		return nil
	}
	out, err := r.s.o.Control.Command(ctx, "module reload "+name)
	if errors.Is(err, ErrNotRunning) {
		r.skipped = append(r.skipped, name)
		return nil
	}
	if err == nil && !reloaded(out) && !(ownModule(name) && strings.Contains(strings.ToLower(out), "no such module")) {
		err = fmt.Errorf("module reload %s not confirmed", name)
	}
	if err != nil {
		r.failed = append(r.failed, name)
		return err
	}
	return nil
}

// reloaded reads the remote console's answer to "module reload": a module
// says "reloaded successfully", Asterisk's own parts (logger, http, cdr)
// print nothing or their new settings. What Asterisk prints when it
// cannot reload names the failure.
func reloaded(out string) bool {
	lower := strings.ToLower(out)
	for _, bad := range []string{"could not be found", "not found", "failed", "error", "unable", "not running", "declined", "already in progress"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	return true
}

// revision is the hash of a set of files: the first 16 hex digits of the
// SHA-256 over each name and content. The same files give the same
// revision.
func revision(files astconf.Files) string {
	h := sha256.New()
	for _, name := range files.Names() {
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(files[name]))
		h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// tap sits between the ARI connection and the engine: it hands every
// event on and notes what the status needs (connection, registrations).
type tap struct {
	Link
	out chan asterisk.Event
	// listed brings the contacts read after a connect, so they come after
	// its ConnectionRestored and in order with the events.
	listed chan listing
	svc    *Service
}

type listing struct {
	conn  int
	ev    asterisk.ContactsListed
	taken chan struct{}
}

// tell sends the contacts of a connection with the events and returns once
// the service has them.
func (t *tap) tell(ctx context.Context, conn int, ev asterisk.ContactsListed) {
	l := listing{conn, ev, make(chan struct{})}
	select {
	case t.listed <- l:
	case <-ctx.Done():
		return
	}
	select {
	case <-l.taken:
	case <-ctx.Done():
	}
}

// Events is the stream the engine reads.
func (t *tap) Events() <-chan asterisk.Event { return t.out }

func (t *tap) run(ctx context.Context) {
	in := t.Link.Events()
	for {
		var ev asterisk.Event
		var taken chan struct{}
		select {
		case <-ctx.Done():
			return
		case l := <-t.listed:
			if !t.svc.sameConnection(l.conn) {
				close(l.taken)
				continue
			}
			ev, taken = l.ev, l.taken
		case next, ok := <-in:
			if !ok {
				return
			}
			ev = next
		}
		t.svc.observe(ev)
		if taken != nil {
			close(taken)
		}
		if t.svc.o.Observe != nil {
			t.svc.o.Observe(ev)
		}
		select {
		case t.out <- ev:
		case <-ctx.Done():
			return
		}
	}
}

func (s *Service) observe(ev asterisk.Event) {
	switch e := ev.(type) {
	case asterisk.ConnectionLost:
		s.mu.Lock()
		if s.st.connected {
			s.noteBefore()
		}
		if s.st.connected || s.st.linkError == "" {
			s.st.since = s.clock.Now().UTC()
		}
		s.st.connected = false
		s.st.linkError = "the connection failed"
		if e.Err != nil {
			s.st.linkError = e.Err.Error()
		}
		s.st.online, s.st.heard = map[string]bool{}, map[string]bool{}
		s.st.contacts.Forget()
		// The Asterisk that answers next may be another build: the guard
		// asks it again rather than use this one's level
		s.st.build = AsteriskBuild{}
		s.mu.Unlock()
		s.o.Metrics.SetConnected(false)
		logging.Logf("pbx", "WARN: no connection to Asterisk (%v); new calls take the failsafe dialplan until it is back", e.Err)
	case asterisk.ConnectionRestored:
		s.mu.Lock()
		s.st.connected = true
		s.st.since = s.clock.Now().UTC()
		s.st.linkError = ""
		again := s.st.everConnected
		s.st.everConnected = true
		s.st.connection++
		s.st.devicesKnown = false
		s.st.online, s.st.heard = map[string]bool{}, map[string]bool{}
		s.st.contacts.Forget()
		// Only the newest connection matters
		select {
		case <-s.contactsDue:
		default:
		}
		s.contactsDue <- s.st.connection
		if again {
			s.st.reconnects++
		}
		s.mu.Unlock()
		s.o.Metrics.SetConnected(true)
		if again {
			s.o.Metrics.Reconnected()
		}
		logging.Logf("pbx", "Connected to Asterisk")
		select {
		case s.linkUp <- struct{}{}:
		default:
		}
	case asterisk.EndpointStateChange:
		defer s.liveEndpoint(e)
		if e.Endpoint.Tech != "PJSIP" || !strings.HasPrefix(e.Endpoint.Resource, engine.EndpointPrefix) {
			return
		}
		s.mu.Lock()
		if s.st.heard == nil {
			s.st.heard = map[string]bool{}
		}
		s.st.heard[e.Endpoint.Resource] = true
		if e.Endpoint.State == asterisk.EndpointOnline {
			s.st.online[e.Endpoint.Resource] = true
			delete(s.st.away, e.Endpoint.Resource)
		} else {
			delete(s.st.online, e.Endpoint.Resource)
		}
		s.mu.Unlock()
	case asterisk.ContactStatusChange:
		s.noteContact(e)
	case asterisk.ContactsListed:
		s.takeContacts(e)
	}
}

// aclRecheck is how often a held ACL reload looks whether the calls have
// ended.
const aclRecheck = 30 * time.Second

// ACLHeld reports whether a reload of Asterisk's address list waits for a
// moment without calls (holdACL): the firewall's table is then the only
// wall for the new blocks, so the security service looks for it more often
// (decision P154d).
func (s *Service) ACLHeld() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.aclHeld
}

// The reasons ACLHeldReason gives.
const (
	// ACLHeldForCalls: a call is up, the engine's or one in the failsafe.
	ACLHeldForCalls = "calls"
	// ACLHeldNoAnswer: Asterisk has not answered the look for calls in
	// its failsafe for failsafeLookStuck; the reload stays held (P154e).
	ACLHeldNoAnswer = "no_answer"
	// ACLHeldNoEngine: the call engine has not answered for its calls for
	// failsafeLookStuck; the reload stays held (P154f).
	ACLHeldNoEngine = "no_engine"
)

// ACLHeldReason says why a reload of Asterisk's address list is held, ""
// when none is.
func (s *Service) ACLHeldReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.st.aclHeld:
		return ""
	case s.st.engStuck:
		return ACLHeldNoEngine
	case s.st.astStuck:
		return ACLHeldNoAnswer
	}
	return ACLHeldForCalls
}

// SetFirewallCovers tells the service whether the firewall drops every
// SIP packet from a network now (security.SIPBlocker.Covers).
func (s *Service) SetFirewallCovers(covers func(netip.Prefix) bool) {
	s.mu.Lock()
	s.firewallCovers = covers
	s.mu.Unlock()
}

// onlyDropped reports whether the address list now differs from the one
// Asterisk loaded only by blocks the firewall drops already: no block
// gone, no allowed network added or gone. Called with s.mu held.
func (s *Service) onlyDropped(loaded, now []byte) bool {
	if loaded == nil || s.firewallCovers == nil {
		return false
	}
	oldDeny, oldPermit := aclLists(loaded)
	newDeny, newPermit := aclLists(now)
	if !maps.Equal(oldPermit, newPermit) {
		return false
	}
	added := 0
	for n := range oldDeny {
		if !newDeny[n] {
			return false
		}
	}
	for n := range newDeny {
		if oldDeny[n] {
			continue
		}
		p, err := netip.ParsePrefix(n)
		if err != nil {
			if a, aerr := netip.ParseAddr(n); aerr == nil {
				p = netip.PrefixFrom(a, a.BitLen())
			} else {
				return false
			}
		}
		if !s.firewallCovers(p) {
			return false
		}
		added++
	}
	return added > 0
}

// aclLists reads the networks of pjsip_acl.conf's deny and permit lines.
func aclLists(b []byte) (deny, permit map[string]bool) {
	deny, permit = map[string]bool{}, map[string]bool{}
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "deny":
			deny[strings.TrimSpace(v)] = true
		case "permit":
			permit[strings.TrimSpace(v)] = true
		}
	}
	return deny, permit
}

// callsUp reports whether a call is up now: one of the engine's, or one
// in Asterisk's failsafe, which the engine handed over or which came while
// the server was away (FailsafeCallsUp). An engine that cannot be asked
// may have calls, and so may an Asterisk that does not answer (P154e); an
// Asterisk that is not running has none (P154f).
func (s *Service) callsUp(ctx context.Context) bool {
	if s.busy != nil {
		return s.busy(ctx)
	}
	if s.eng != nil {
		calls, err := s.eng.Calls(ctx)
		s.noteLook(&s.st.engFailing, &s.st.engStuck, err, "the call engine cannot be asked for its calls")
		if err != nil || len(calls) > 0 {
			return true
		}
	}
	return s.failsafeUp(ctx, false)
}

// failsafeLookTimeout is how long the look for calls in the failsafe may
// take: it runs while the configuration's files are locked.
const failsafeLookTimeout = 3 * time.Second

// failsafeLookStuck is how long looks may fail before the server says
// that the reload is held because the engine or Asterisk cannot be asked
// (P154e, P154f).
const failsafeLookStuck = 10 * time.Minute

// failsafeUp reports whether a call is up in Asterisk's failsafe; with
// emergencyOnly, only a call one of the PBX's own phones placed to an
// emergency number counts, not one that came in on a line (P154f). A look
// that fails counts as a call up; an Asterisk that is not running has no
// call.
func (s *Service) failsafeUp(ctx context.Context, emergencyOnly bool) bool {
	if s.o.Control == nil {
		return false
	}
	lctx, cancel := context.WithTimeout(ctx, failsafeLookTimeout)
	any, emergency, err := s.failsafeLook(lctx)
	cancel()
	if errors.Is(err, ErrNotRunning) {
		// Nothing to reload into; Asterisk reads the files at its start
		s.noteLook(&s.st.astFailing, &s.st.astStuck, nil, "")
		return false
	}
	s.noteLook(&s.st.astFailing, &s.st.astStuck, err, "Asterisk does not answer the look for calls in its failsafe")
	switch {
	case err != nil:
		return true
	case emergencyOnly:
		return emergency
	}
	return any
}

// noteLook keeps when looks of one kind began to fail; after
// failsafeLookStuck the log says once what it is (what) and
// ACLHeldReason names it.
func (s *Service) noteLook(failing *time.Time, stuck *bool, err error, what string) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		*failing, *stuck = time.Time{}, false
		return
	}
	if failing.IsZero() {
		*failing = now
	}
	if !*stuck && now.Sub(*failing) >= failsafeLookStuck {
		*stuck = true
		logging.Logf("pbx", "WARN: the address list's reload of res_pjsip.so stays held: %s since %s: %v",
			what, failing.UTC().Format(time.RFC3339), err)
	}
}

// FailsafeCallsUp reports whether Asterisk has a channel in a context of
// the failsafe: a call the engine handed to the failsafe, or one that
// came in or was dialled while the server was away. The engine's own list
// no longer has such a call. It asks Asterisk's control socket ("core
// show channels concise", one channel a line, the context second).
func (s *Service) FailsafeCallsUp(ctx context.Context) (bool, error) {
	any, _, err := s.failsafeLook(ctx)
	return any, err
}

func (s *Service) failsafeLook(ctx context.Context) (any, emergency bool, err error) {
	if s == nil || s.o.Control == nil {
		return false, false, ErrNotRunning
	}
	out, err := s.o.Control.Command(ctx, "core show channels concise")
	if err != nil {
		return false, false, err
	}
	any, emergency = failsafeChannels(out)
	return any, emergency, nil
}

// failsafeChannelIn reads "core show channels concise" for a channel in a
// context of the failsafe.
func failsafeChannelIn(out string) bool {
	any, _ := failsafeChannels(out)
	return any
}

// inboundFailsafe are the contexts of the failsafe that take calls coming
// in on a line; every other one serves the PBX's own phones, which reach
// only emergency numbers there.
var inboundFailsafe = map[string]bool{astconf.FailsafeInboundContext: true, astconf.FailsafeBlocksContext: true,
	astconf.FailsafeLoopContext: true}

// failsafeChannels reads "core show channels concise": whether a channel
// is in a context of the failsafe, and whether one is in a context of an
// emergency call from the PBX's own phones (by the context column only).
func failsafeChannels(out string) (any, emergency bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "!")
		if len(f) < 2 || !strings.HasPrefix(f[1], astconf.FailsafeContextPrefix) {
			continue
		}
		any = true
		if !inboundFailsafe[f[1]] {
			emergency = true
		}
	}
	return any, emergency
}

// heldBeforeStart reports whether the server before this one held the
// res_pjsip.so reload for calls (the pending file's Held) and the SIP files
// but the address list are as Asterisk has them: the reload then still
// only refreshes the address list.
func (s *Service) heldBeforeStart(files astconf.Files) bool {
	p, err := astconf.ReadPending(s.o.ConfigDir)
	if err != nil || !slices.Contains(p.Held, "res_pjsip.so") || !slices.Contains(p.Reload, "res_pjsip.so") {
		return false
	}
	plan, err := astconf.Plan(s.o.ConfigDir, files)
	if err != nil {
		return false
	}
	for _, c := range plan.Changes {
		switch c.File {
		case astconf.FilePJSIP, astconf.FilePJSIPTransport, astconf.FilePJSIPDevices, astconf.FilePJSIPTrunks:
			return false
		}
	}
	return true
}

// pjsipOthersEqual reports whether the files res_pjsip.so reads, but for
// pjsip_acl.conf, are the same in the applied and the new files.
func pjsipOthersEqual(before, after astconf.Files) bool {
	for _, name := range []string{astconf.FilePJSIP, astconf.FilePJSIPTransport, astconf.FilePJSIPDevices, astconf.FilePJSIPTrunks} {
		if !bytes.Equal(before[name], after[name]) {
			return false
		}
	}
	return true
}

// retryReload runs the apply again after a module did not reload: the
// next apply reloads what this one owes (astconf.Apply), every 2 seconds
// at first and at most a minute apart while it fails.
func (s *Service) retryReload() {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.reloadBackoff = min(max(2*time.Second, 2*s.reloadBackoff), time.Minute)
	s.reloadRetry = s.clock.Now().Add(s.reloadBackoff)
}
