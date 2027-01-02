// Package engine is NeoPBX's call engine: a state machine fed by the
// events of Asterisk's application "neopbx" that decides what every call
// does.
//
// Everything it needs is passed in through Config: the Asterisk port, the
// clock, the Directory (who is this number, which devices does an extension
// have), the Journal (call records) and the Sink (live state). It has no
// HTTP API and no store of its own.
//
// # One loop
//
// The engine runs one loop in one goroutine (Run). Every Asterisk event,
// every timer and every question from outside (Calls, Sync) is handled
// there, one after the other, and every call's state belongs to it. There
// are no locks around call state, and the race detector has nothing to
// find.
//
// This was chosen over one goroutine per call because the features ahead
// work across calls: transfers join two calls, pickup takes a leg from
// another call, queues hand callers to agents that other calls compete
// for, and BLF follows every call of a device. With one loop these are
// plain function calls on plain data. The cost is that a slow Asterisk
// command holds up every call; ARI runs on 127.0.0.1 and answers in about
// a millisecond, and every command has a timeout (Config.CommandTimeout).
//
// # Calls, legs, applications
//
// A call starts when a device's channel enters the application. Each
// channel of the call is a Leg: the caller's leg, and one leg per device
// the engine dials. A call is in one Application at a time: RingExtension rings
// every device of an extension, Talk is the answered call. New features are new
// applications; see Application.
//
// # Connection to Asterisk
//
// When the connection drops, Asterisk keeps every channel and bridge, and
// calls that are bridged go on talking. The engine keeps its timers
// running; commands fail with asterisk.ErrUnavailable while it is down.
// When the connection is back, the engine asks Asterisk about every leg
// it knows: a leg that is gone counts as hung up, a leg that was answered
// counts as answered, and calls that ended in the meantime finish their
// clean-up. Channels and bridges in the application that no call knows
// are hung up and destroyed after Config.OrphanGrace, except after another
// client had taken the application over: those may be its calls. New calls cannot
// reach the engine while the connection is down; Asterisk's dialplan
// sends them to the failsafe.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// Config is what the engine is made of. Asterisk, Directory and Journal
// are required.
type Config struct {
	Asterisk  asterisk.Port
	Directory Directory
	Journal   Journal
	// FaxReturned gets the result of a fax whose channel came back from
	// the fax helper to an engine that does not know it: the fax ran on in
	// Asterisk while the server restarted. file is the fax's file. It runs
	// outside the loop. Nil drops the result; the channel is hung up
	// either way.
	FaxReturned func(file string, r FaxResult)
	// FaxSessions reads how far a running fax got (docs/fax.md). Nil
	// leaves a fax call without its pages while it runs: its stage and
	// its result still come.
	FaxSessions FaxSessionReader
	// HasNow lists the extensions a person has now who had the given one at
	// that time: the emergency service calling back rings their devices
	// too (#2858). It must not block. Nil knows nobody.
	HasNow func(extensionID string, at time.Time) []string
	// CalledForText is what a phone shows for a call that came in for
	// another extension, by that extension's number: "For 201". Nil shows
	// the number alone. It must not block.
	CalledForText func(number string) string
	// FromBlocked reports whether a device's call came from a blocked address,
	// and from which; that is "" when it can't tell where a web caller or an
	// app called from. source is the address Asterisk took the call from, ""
	// when it doesn't say. Such a call may only be an emergency call
	// (blocked.go). It must not block. Nil is no address.
	FromBlocked func(dev Device, source string) (address string, blocked bool)
	// BlockedCall hears of each emergency call from a blocked address. It must
	// not block. Nil drops it.
	BlockedCall func(BlockedCall)
	// EmergencyNoted hears that EmergencyMemory changed: a device joined or
	// left an emergency call. It must not block. Nil drops it.
	EmergencyNoted func()
	// KeepEmergencyAt writes when an emergency call was last up into Asterisk's
	// database, for the failsafe (astconf.EmergencyAtKey). It runs beside the
	// loop. Nil leaves it out.
	KeepEmergencyAt func(ctx context.Context, at time.Time) error
	// FailsafeEmergencyAt reads from Asterisk's database when the failsafe's last
	// emergency call ended, zero for none (astconf.FailsafeEmergencyKey). It runs
	// beside the loop. Nil reads the global variable only, which an Asterisk that
	// started again has forgotten.
	FailsafeEmergencyAt func(ctx context.Context) (time.Time, error)
	// EmergencyDialled hears of each call to an emergency number, also one a
	// transfer makes, once its first line was dialled (#2696). It runs in the
	// loop and must not block. A help line such as 988 tells nobody. Nil drops
	// it.
	EmergencyDialled func(EmergencyDial)
	// EmergencyLocation is the civic address of a device for an emergency
	// call, "" for one nobody knows. It runs in the loop and must not block.
	// Nil sends none.
	EmergencyLocation func(deviceID string) string
	// Sink receives live state. Nil drops it.
	Sink Sink
	// Wakeable reports whether an offline device may receive a mobile wake.
	// It must never block the engine.
	Wakeable func(deviceID string) bool
	// PushOff reports whether the extension's status now leaves its phone
	// apps without a push for incoming calls (EXT-14): no app of it is
	// woken then, whatever brings the call. The emergency service calling
	// back wakes them all the same. It must never block the engine.
	PushOff func(extensionID string) bool
	// Silent reports whether a registered device has not been heard from
	// lately (a phone app the phone froze): it rings and is offered a wake
	// as well when Wakeable takes it.
	Silent func(deviceID string) bool
	// ListsContacts says the port's events bring Asterisk's contacts after
	// every connection (asterisk.ContactsListed). Until they are there, a
	// device Asterisk calls offline is dialled: it may be registered (#3064).
	ListsContacts bool
	// Clock is the source of time. Nil means the real clock.
	Clock clock.Clock
	// Logger gets warnings and errors. Nil means slog.Default.
	Logger *slog.Logger

	// RingTimeout is how long devices ring when the extension has no ring
	// time of their own. The default is 30 seconds.
	RingTimeout time.Duration
	// CommandTimeout limits each Asterisk command. The default is five
	// seconds.
	CommandTimeout time.Duration
	// OrphanGrace is how long after a reconnect the engine waits before
	// it removes channels and bridges no call knows. The default is two
	// seconds.
	OrphanGrace time.Duration
	// OrphanScan is how often the engine checks Asterisk's channel list
	// against the channels it knows. A channel that two scans in a row
	// found unknown, the first of them more than orphanAge ago, is ended;
	// channels already there when the engine connected are left alone. The
	// default is 60 seconds; a negative value turns the scan off.
	OrphanScan time.Duration

	// NewID makes call ids. Ids must be unique and made of lowercase
	// letters, digits and dashes. The default makes 16 random hex
	// digits.
	NewID func() string
	// Routing gives the trunks, DIDs, rules and the number plan for calls
	// to and from the outside world. Nil means internal calls only.
	Routing RoutingSource
	// Destinations resolves typed destinations ({kind, id}) to
	// applications. The default is NewDestinations(RingTimeout).
	Destinations *Destinations
	// TrunkDown reports a trunk whose registration is down, so outbound
	// calls skip it (emergency calls try it all the same). Nil treats
	// every trunk as up.
	TrunkDown func(trunkID string) bool
	// OnSecondServer reports a line that runs on its second server
	// (#213): an emergency call tries that server first and the line's
	// first right after it. Nil for none.
	OnSecondServer func(trunkID string) bool
	// TrunkHeld reports a trunk a connection test holds while it sends
	// the trunk's sign-in again (pbx.Service.HoldTrunk): the provider may
	// refuse calls on it for a few seconds, so an outside call refused on
	// it tries the next trunk, as for a trunk that is down (#899). Nil
	// holds none.
	TrunkHeld func(trunkID string) bool
	// LineAnswers has Asterisk check a line at once whose last check got no
	// answer, and reports whether its provider answers now (#3224): Asterisk
	// refuses to dial such a line, also for an emergency call. It runs beside
	// the loop until ctx ends, for several lines at once. An error says that
	// Asterisk stood still, so nobody knows. With anew what Asterisk knew before
	// does not count: the line said nothing to a call (#3262). Nil checks none.
	LineAnswers func(ctx context.Context, endpoint string, anew bool) (bool, error)
	// OutboundRingTimeout is how long an outside number may ring. The
	// default is two minutes.
	OutboundRingTimeout time.Duration
	// Route picks the application for a dialled internal number. The
	// default resolves it through Destinations.
	Route Route
	// Next picks what follows when an application gives up. The default
	// ends the call.
	Next Next
	// AnswersItself are the channel variables with the SIP headers that ask
	// a device's phone to answer a call its own person placed from elsewhere
	// (CallRequest.AnswersItself), nil when the phone rings. Nil asks none.
	AnswersItself func(dev Device) map[string]string
	// DialCodes runs dial codes (*30 and the like) a device dials. Nil
	// means no number is a feature code.
	DialCodes *DialCodes
	// Pickup sets the pickup codes; the zero value turns them off.
	Pickup Pickup
	// Features gives the settings for hold and transfer. Nil means
	// DefaultFeatures.
	Features FeatureSource
	// Announcements resolves the prompts a refused call plays to its
	// caller before it ends (Call.Refuse). Nil refuses calls without one.
	Announcements Announcements
	// Parking sets up shared parking slots (park.go); nil turns it off.
	Parking *Parking
	// Conferences sets up conference rooms (conference.go); nil turns
	// them off.
	Conferences *Conferences
	// Discord sets up Discord voice channels (discord.go); nil turns them
	// off.
	Discord *Discord
	// Companions picks what runs next to an answered call, such as call
	// recording (Companion). Nil means nothing.
	Companions Companions
	// Doors answers whether an extension is a door station, and its door
	// (door.go). The engine asks from its loop: it answers from memory. Nil
	// means there are none. Set, it makes the calls' bridges as BridgeDTMF
	// does: a native bridge would carry every key to the station.
	Doors func(extensionID string) (Door, bool)
	// DoorOpened hears of every opening by a key in the call, from the
	// loop. OpenDoor's caller knows of its own.
	DoorOpened func(DoorOpening)
	// BridgeDTMF makes the calls' bridges pass the parties' DTMF to the
	// engine, for dial codes during a call (recording's). It keeps media
	// out of native RTP bridging, which would carry the digits past
	// Asterisk's core unseen.
	BridgeDTMF bool
	// Recordings reads and deletes Asterisk's stored recordings, for
	// recordings a call drops (Call.DiscardRecording). Nil uses the port
	// when it offers them (the fake does); the server's and the call
	// tests' ports wrap the ARI client and hand it in here.
	Recordings asterisk.Recordings
	// CallerNames names the outside party of a call (callernames.go);
	// nil keeps the name the provider sent.
	CallerNames CallerNames
	// CallerNameTimeout is how long a name may take. The default is
	// DefaultCallerNameTimeout.
	CallerNameTimeout time.Duration
	// Guests admits the calls of website visitors (guest.go); nil
	// refuses them.
	Guests GuestSource
}

// Engine is the call engine. Make one with New and start it with Run.
type Engine struct {
	cfg   Config
	port  asterisk.Port
	clock clock.Clock
	log   *slog.Logger
	sink  Sink
	// doorTimes are the openings of each door in the last minute
	doorTimes map[string][]doorUse
	// seen is the last routing data read with a number plan
	// (helpline.go): calls the failsafe takes are judged by it.
	seen atomic.Pointer[Routing]
	// unjudged are the final records of calls handed to the failsafe
	// before any routing data was read; judgeTimer looks for the data
	// (helpline.go, #329).
	unjudged   []*Call
	judgeTimer *timer

	inbox   chan func()
	done    chan struct{}
	started atomic.Bool
	// leaving is set once the server stops (Leaving).
	leaving atomic.Bool
	// snaps keeps the calls' adoption snapshots (snapstore.go); writesOut
	// counts its writes out, for Sync.
	snaps     snapStore
	writesOut atomic.Int64
	// stopsOut counts the Asterisk requests sent outside the loop
	// (recording stops, the SIP Call-ID reads) whose answer has not been
	// handled (Sync waits for them).
	stopsOut atomic.Int64

	// Owned by the loop.
	runCtx context.Context
	// began is when Run did.
	began time.Time
	calls map[string]*Call
	// keeperMoves are the devices the server moves to another SIP keeper,
	// with the timer that ends their move; keeperWaits are the dials that
	// wait for it (keepermove.go, #2319)
	keeperMoves map[string]*timer
	keeperWaits map[string][]deferredDial
	// kept are the devices the SIP keeper holds without their app since the
	// server's restart (kept.go, #3247)
	kept map[string]*keptDevice
	// transferAnswers are the answers to phones about their transfers, by
	// channel: the first is on its way, the others wait for it (transfer.go)
	transferAnswers map[asterisk.ChannelID][]transferAnswer
	// transferPauses are the channels whose phones could not be told and are
	// left alone for a while (transfer.go)
	transferPauses map[asterisk.ChannelID]*timer
	// goneINVITEs are the INVITEs of clients that are gone and whose call
	// is not here yet, by SIP Call-ID (keepermove.go)
	goneINVITEs map[string]goneINVITE
	order       []*Call
	legs        map[asterisk.ChannelID]*Leg
	bridges     map[asterisk.BridgeID]*Call
	media       map[string]*mediaRef
	// givenUp are the recordings that must not be, late those that may begin
	// later than asked for, settled the ones whose variable is being removed
	// (unconfirmed.go).
	givenUp map[string]*givenUp
	late    map[string]recordingTarget
	settled map[string]int
	settles int
	// unheard are the recordings whose start was asked for and not reported
	// (unheard.go).
	unheard   map[string]*unheard
	askSlots  chan struct{}
	snoops    map[asterisk.ChannelID]*snoopRef
	timers    map[*timer]struct{}
	connected bool
	// connects counts the connects to Asterisk (whileConnected).
	connects int
	// guardAgain and guardWaits belong to the change of parties guarded
	// runs (companion.go).
	guardAgain bool
	guardWaits []*Call
	// replaced is set when another client took the application over
	// (ApplicationReplaced). The reconnect after it does not remove
	// channels and bridges no call knows: they may be that client's calls.
	replaced bool
	// adopted is set once the engine looked for calls a former engine
	// left talking (adopt.go).
	adopted bool
	// held are the takeovers that wait for their destination's
	// configuration (Destinations.Wait), heldChans and heldBridges what
	// they keep from the orphan clean-up meanwhile.
	held      []adoptSnapshot
	heldTimer *timer
	// retrying are the held takeovers whose resolver could not read its
	// configuration (ErrNotReady); retryTimer tries them again.
	retrying   map[string]bool
	retryTimer *timer
	heldChans  map[asterisk.ChannelID]bool
	// unmarked are channels of a former engine whose emergency mark could not be
	// read: only endUnpaired decides about them.
	unmarked    map[asterisk.ChannelID]bool
	heldBridges map[asterisk.BridgeID]bool
	// doubts are the takeovers Asterisk gave no answer about; what each keeps
	// is in heldChans and heldBridges. waits is until when an emergency call
	// in doubt waits for the answers, by its id, and answeredHeld are the
	// channels of heldChans and unmarked that were answered meanwhile.
	doubts       map[*doubt]struct{}
	waits        map[string]time.Time
	answeredHeld map[asterisk.ChannelID]bool
	// theirs says that the last connect came after another client had the
	// application: channels no call knows may be that client's.
	theirs bool
	// stockAt is when the engine last compared its calls with Asterisk
	// (takeStock).
	stockAt time.Time
	// silences counts the commands in a row that ran out while the engine looks for
	// calls to take over (command), nil at any other time.
	silences *int
	// pairUntil is how long marked channels may wait for a partner after the
	// pairFor-th connect (emergencyPairWait)
	pairFor   int
	pairUntil time.Time
	// contacts are the registered contacts of PJSIP endpoints;
	// offlineChecked is the device endpointState last found offline,
	// for the Dial that follows it (#255).
	contacts       asterisk.Contacts
	offlineChecked string
	// scanTimer is the orphan scan's next tick (scheduleOrphanScan). It is
	// not in timers, which count what calls hold, and stops with the
	// engine. scanUnknown holds the channels the last scan did not know,
	// each with the engine's time of the first scan in a row that did not
	// know it. scanBefore holds the channels that were in the application
	// when the engine connected; the scan never touches them, since another
	// client may own them. scanBaselined says scanBefore is taken; a change
	// of the connection clears all three.
	scanTimer     clock.Timer
	scanUnknown   map[asterisk.ChannelID]time.Time
	scanBefore    map[asterisk.ChannelID]struct{}
	scanBaselined bool

	dests         *Destinations
	trunkFailures map[string]trunkFailure
	// stepWaited is how long this step of the loop waited for answers of soon, soonOut since when
	// those are out that it did not get.
	stepWaited time.Duration
	soonOut    map[chan error]time.Time
	// placeWaits look again whether their line has a place (takePlace).
	placeWaits []func()
	// telling is set while the time of the last emergency call is on its way to Asterisk,
	// tellNext the last one asked for (tellEmergencyAt).
	telling  bool
	tellNext string
	// linesDown says since when a line's check gets no answer, by its endpoint.
	linesDown map[string]time.Time
	// endWatchers run when any call ends (OnCallEnd), moveWatchers after
	// each move (OnMove).
	endWatchers []func(*Call)
	// pickups are the calls that ring a picker's own devices, by id (PickUp).
	pickups map[string]*pickupCall
	// connectWatchers run after each connect (OnConnect).
	connectWatchers []func()
	// busyWatchers run after a step in which an extension became busy or
	// free (OnBusyChange); busyDue says a leg came or went, and busy is the
	// busy set they last saw.
	busyWatchers []func(changed []string, busy map[string]bool)
	busyDue      bool
	busy         map[string]bool
	moveWatchers []func(c *Call, from, to *Leg)
	// emergenciesUnread: the journal has not said yet which emergency calls
	// the last window had (readJournal). histories are the journal's calls that
	// were up, for the takeover; no other one is read once noHistory is set, and
	// the journal adds what is missing (CallRecord.Continued).
	emergenciesUnread bool
	// unshownAt is when an emergency call was last up of which nobody knows the
	// number it showed: one the failsafe placed, or one whose record names none. It
	// counts for the limits of outside calls only (inCallBackWindow).
	// failsafeUnread: Asterisk has not said yet when the failsafe had one.
	unshownAt      time.Time
	failsafeUnread bool
	histories      map[string]CallHistory
	noHistory      bool
	// emergencyWatchers run when a call becomes an emergency call
	// (OnEmergency).
	emergencyWatchers []func(*Call)
	// emergencies are the emergency calls of the last
	// EmergencyCallBackWindow, whose call-backs no longest internal or
	// incoming call ends (#2581).
	emergencies []recentEmergency
	// emergencyDevices are the devices of those calls, by id
	// (emergencydevices.go)
	emergencyDevices map[string]emergencyDevice

	// park holds the parked calls (park.go), conf the conference rooms
	// that have people in them (conference.go). seq numbers playbacks
	// that belong to no call.
	park *parkState
	// parkLater collects the slots that changed while a parked call goes to ring
	// somebody (parkApp.rings); nil tells of them at once.
	parkLater map[string]ParkSlot
	conf      *confState
	dc        *discordState
	seq       int

	// places holds what the places of the called number carried on each
	// trunk's last inbound calls (CalledPlaces); the console reads it.
	places calledLog
}

// mediaRef ties a playback or recording to its call and target leg.
type mediaRef struct {
	call *Call
	leg  *Leg
	// comp is the companion that started it; its events go there instead
	// of to the application.
	comp Companion
	// room is the conference room whose companion started it instead of a
	// call. bridge is the bridge such a recording runs on.
	room   *confRoom
	bridge asterisk.BridgeID
	// ended runs once the recording is over (afterRecording).
	ended func()
}

// ErrStopped is returned by Sync and Calls when the engine does not run.
var ErrStopped = errors.New("engine: stopped")

// ErrCallsUnknown is returned by OwnCalls while the engine may not know every
// call that is up ([Engine.callsUnknown]).
var ErrCallsUnknown = errors.New("engine: the calls that are up are not known yet")

// New returns an engine. It does nothing until Run.
func New(cfg Config) (*Engine, error) {
	if cfg.Asterisk == nil || cfg.Directory == nil || cfg.Journal == nil {
		return nil, errors.New("engine: Asterisk, Directory and Journal are required")
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.Real()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Sink == nil {
		cfg.Sink = discardSink{}
	}
	if cfg.RingTimeout <= 0 {
		cfg.RingTimeout = 30 * time.Second
	}
	if cfg.CommandTimeout <= 0 {
		cfg.CommandTimeout = 5 * time.Second
	}
	if cfg.OrphanGrace <= 0 {
		cfg.OrphanGrace = 2 * time.Second
	}
	if cfg.OrphanScan == 0 {
		cfg.OrphanScan = 60 * time.Second
	}
	if cfg.NewID == nil {
		cfg.NewID = randomID
	}
	if cfg.Destinations == nil {
		cfg.Destinations = NewDestinations(cfg.RingTimeout)
	}
	if cfg.OutboundRingTimeout <= 0 {
		cfg.OutboundRingTimeout = 2 * time.Minute
	}
	if cfg.Route == nil {
		dests := cfg.Destinations
		cfg.Route = func(c *Call, dest Destination) Application {
			id := dest.ID
			if id == "" {
				id = dest.Extension.ID
			}
			app, err := dests.Application(c, Ref{Kind: dest.Kind, ID: id})
			if err != nil {
				c.Logger().Warn("destination does not resolve", "kind", dest.Kind, "id", id, "err", err)
				return nil
			}
			return app
		}
	}
	e := &Engine{
		dests:         cfg.Destinations,
		trunkFailures: map[string]trunkFailure{},
		linesDown:     map[string]time.Time{},
		cfg:           cfg,
		port:          cfg.Asterisk,
		clock:         cfg.Clock,
		log:           cfg.Logger,
		sink:          cfg.Sink,
		inbox:         make(chan func(), 1024),
		done:          make(chan struct{}),
		calls:         map[string]*Call{},
		legs:          map[asterisk.ChannelID]*Leg{},
		bridges:       map[asterisk.BridgeID]*Call{},
		media:         map[string]*mediaRef{},
		snoops:        map[asterisk.ChannelID]*snoopRef{},
		timers:        map[*timer]struct{}{},
		connected:     true,
		runCtx:        context.Background(),
	}
	e.registerParking()
	e.snaps.e = e
	e.registerConferences()
	e.registerDiscord()
	return e, nil
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run runs the engine until ctx ends. It returns nil when ctx ends and an
// error when the event stream closes. It may be called once.
//
// Calls that are up when Run returns stay up in Asterisk; the next Run
// clears them away as orphans after its first ConnectionRestored.
func (e *Engine) Run(ctx context.Context) error {
	if !e.started.CompareAndSwap(false, true) {
		return errors.New("engine: Run called twice")
	}
	e.runCtx, e.began = ctx, e.now()
	defer close(e.done)
	defer e.stopTimers()
	e.readJournal(ctx)
	e.scanBaseline()
	e.scheduleOrphanScan()
	events := e.port.Events()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-events:
			if !ok {
				return errors.New("engine: the Asterisk event stream closed")
			}
			e.handle(ev)
			e.stepDone()
		case fn := <-e.inbox:
			fn()
			e.stepDone()
		}
		e.stepWaited = 0
	}
}

// Leaving tells the engine that the server stops, before Run's context ends. All
// goes on until then, but no emergency call is given up any more: one that no
// line took stays for the next server (staysForNext).
func (e *Engine) Leaving() { e.leaving.Store(true) }

// isLeaving reports whether the server stops, or the engine has already.
func (e *Engine) isLeaving() bool { return e.leaving.Load() || e.runCtx.Err() != nil }

// post queues fn for the loop. It reports false when the engine stopped.
func (e *Engine) post(fn func()) bool {
	select {
	case <-e.done:
		return false
	default:
	}
	select {
	case e.inbox <- fn:
		return true
	case <-e.done:
		return false
	}
}

// Sync returns once the loop has handled every event and every timer that
// was waiting when it was called, and everything they caused in turn,
// including the answers of recording stops sent outside the loop. A test
// calls it after it made a phone act or moved the clock.
//
// It returns only after a drain that found nothing to do while nothing was
// out beside the loop: work that comes back through the inbox (a pickup's
// answer, #1053) sends commands whose events the loop handles after it,
// and a drain that ran before them would return too early.
func (e *Engine) Sync(ctx context.Context) error {
	for {
		done := make(chan struct{})
		var handled int
		quiet := false
		if !e.post(func() {
			quiet = e.stopsOut.Load() == 0 && e.writesOut.Load() == 0
			handled = e.drain()
			close(done)
		}) {
			return ErrStopped
		}
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		case <-e.done:
			return ErrStopped
		}
		if quiet && handled == 0 && e.stopsOut.Load() == 0 && e.writesOut.Load() == 0 {
			return nil
		}
		if handled > 0 {
			continue
		}
		// A request is out: wait for its answer to be handled.
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// drain handles events and queued work until both queues are empty, and
// says how many it handled.
func (e *Engine) drain() int {
	events := e.port.Events()
	n := 0
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return n
			}
			e.handle(ev)
			e.stepDone()
			n++
		case fn := <-e.inbox:
			fn()
			e.stepDone()
			n++
		default:
			return n
		}
	}
}

// handleWaiting handles the events that are here already, before what comes from
// a request beside the loop counts.
func (e *Engine) handleWaiting() {
	for {
		select {
		case ev, ok := <-e.port.Events():
			if !ok {
				return
			}
			e.handle(ev)
			e.stepDone()
		default:
			return
		}
	}
}

// Calls returns the live calls, oldest first. Ended calls are not in it.
func (e *Engine) Calls(ctx context.Context) ([]CallSnapshot, error) {
	out := make(chan []CallSnapshot, 1)
	if !e.post(func() {
		var list []CallSnapshot
		for _, c := range e.order {
			if !c.ended {
				list = append(list, c.snapshot())
			}
		}
		out <- list
	}) {
		return nil, ErrStopped
	}
	select {
	case l := <-out:
		return l, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.done:
		return nil, ErrStopped
	}
}

// Stats counts what the engine holds, for leak tests and metrics.
type Stats struct {
	Calls   int // calls, including ended ones still cleaning up
	Legs    int
	Bridges int
	Media   int // playbacks and recordings that run
	Timers  int
	Snoops  int // snoop channels of companions
}

// Stats returns what the engine holds now.
func (e *Engine) Stats(ctx context.Context) (Stats, error) {
	out := make(chan Stats, 1)
	if !e.post(func() {
		out <- Stats{Calls: len(e.calls), Legs: len(e.legs), Bridges: len(e.bridges), Media: len(e.media), Timers: len(e.timers), Snoops: len(e.snoops)}
	}) {
		return Stats{}, ErrStopped
	}
	select {
	case s := <-out:
		return s, nil
	case <-ctx.Done():
		return Stats{}, ctx.Err()
	case <-e.done:
		return Stats{}, ErrStopped
	}
}

// timer is a timer whose callback runs in the loop.
type timer struct {
	t    clock.Timer
	done bool
}

// after runs fn in the loop once d has passed, unless the timer is
// cancelled first.
func (e *Engine) after(d time.Duration, fn func()) *timer {
	return e.timer(fn, func(f func()) clock.Timer { return e.clock.AfterFunc(d, f) })
}

// timer runs fn in the loop when the clock timer that start makes fires.
func (e *Engine) timer(fn func(), start func(func()) clock.Timer) *timer {
	tm := &timer{}
	e.timers[tm] = struct{}{}
	tm.t = start(func() {
		e.post(func() {
			if tm.done {
				return
			}
			tm.done = true
			delete(e.timers, tm)
			fn()
		})
	})
	return tm
}

func (e *Engine) cancel(tm *timer) {
	if tm == nil || tm.done {
		return
	}
	tm.done = true
	tm.t.Stop()
	delete(e.timers, tm)
}

func (e *Engine) stopTimers() {
	for tm := range e.timers {
		e.cancel(tm)
	}
	if e.scanTimer != nil {
		e.scanTimer.Stop()
	}
}

// takeoverSilences is how many commands of one look for calls to take over may run
// out in a row before the rest of it gets a brief time each: Asterisk stands still,
// and the loop serves no other call until the look is over.
const takeoverSilences = 2

// questionTime gives one question its context: command, lookup or besideLoop.
type questionTime func() (context.Context, context.CancelFunc)

// lookup returns a context for a question to the database, which an Asterisk that
// stands still does not shorten (command).
func (e *Engine) lookup() (context.Context, context.CancelFunc) {
	return context.WithTimeout(e.runCtx, e.cfg.CommandTimeout)
}

// besideLoop returns a context for one Asterisk command that runs beside the loop,
// where command must not be called.
func (e *Engine) besideLoop() (context.Context, context.CancelFunc) { return e.lookup() }

// command returns a context for one Asterisk command. Loop only: it counts the
// silences of a takeover.
func (e *Engine) command() (context.Context, context.CancelFunc) {
	timeout, silences := e.cfg.CommandTimeout, e.silences
	if silences == nil {
		return context.WithTimeout(e.runCtx, timeout)
	}
	if *silences >= takeoverSilences {
		timeout = max(timeout/20, min(timeout, 50*time.Millisecond))
	}
	ctx, cancel := context.WithTimeout(e.runCtx, timeout)
	return ctx, func() {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			*silences++
		} else {
			*silences = 0
		}
		cancel()
	}
}

func (e *Engine) now() time.Time { return e.clock.Now() }

// handle is the entry for every event.
func (e *Engine) handle(ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.ContactStatusChange:
		e.contacts.Note(ev)
		if res := ev.Endpoint.Resource; strings.HasPrefix(res, TrunkEndpointPrefix) {
			if ev.Contact.Status != asterisk.ContactUnreachable {
				delete(e.linesDown, res)
			} else if _, known := e.linesDown[res]; !known {
				e.linesDown[res] = e.now()
			}
		}
		if id, ok := strings.CutPrefix(ev.Endpoint.Resource, EndpointPrefix); ok {
			e.keptReached(id)
		}
	case asterisk.ContactsListed:
		if ev.Failed {
			e.contacts.Fail(ev.Contacts)
		} else {
			e.contacts.List(ev.Contacts)
		}
		e.allKeptReached()
		return
	case asterisk.ConnectionRestored:
		e.contacts.Forget()
		clear(e.linesDown)
	case asterisk.ChannelDestroyed:
		e.resumeTransferAnswers(ev.Channel.ID)
	case asterisk.StasisEnd:
		e.resumeTransferAnswers(ev.Channel.ID)
	}
	switch ev := ev.(type) {
	case asterisk.ConnectionLost:
		e.connected = false
		e.scanForget()
		e.log.Warn("lost the connection to Asterisk", "err", ev.Err)
		e.sink.Publish(LiveEvent{Type: LiveAsteriskLost, At: e.now()})
		return
	case asterisk.ApplicationReplaced:
		// The port drops the connection after this and connects again.
		e.connected = false
		e.scanForget()
		e.replaced = true
		e.log.Error("another client took over the Asterisk application", "app", asterisk.AppName)
		e.sink.Publish(LiveEvent{Type: LiveAsteriskLost, At: e.now()})
		return
	case asterisk.ConnectionRestored:
		e.connected = true
		e.connects++
		for _, r := range e.confs().rooms {
			// Before the calls that ended meanwhile leave their rooms. A
			// notice may have ended too: no answer to a key waits for it
			r.unseen, r.notice = true, ""
			e.forgetGreetings(r)
		}
		e.scanBaseline()
		e.sink.Publish(LiveEvent{Type: LiveAsteriskRestored, At: e.now()})
		e.takeStock(!e.replaced)
		for _, r := range e.confs().rooms {
			r.unseen, r.companionDue = true, true
		}
		e.discordReconcile()
		e.replaced = false
		e.syncParkLamps()
		// Snapshot writes that waited for the connection
		e.snaps.next()
		e.tellFailsafe() // an Asterisk that started again has forgotten it
		e.askFailsafe(0)
		for name, g := range e.givenUp {
			e.lookFor(name, g) // it may have begun unseen
		}
		for name, u := range e.unheard {
			e.askRuns(name, u)
		}
		for _, fn := range e.connectWatchers {
			fn()
		}
		return
	case asterisk.ChannelTransfer:
		e.phoneTransfer(ev)
		return
	case asterisk.StasisStart:
		if e.snoopEvent(ev.Channel.ID, ev) || e.discordEvent(ev.Channel.ID, ev) {
			return
		}
		if leg, ok := e.legs[ev.Channel.ID]; ok {
			e.dispatch(leg, ev)
			return
		}
		if ev.Replaced != nil {
			if old, ok := e.legs[ev.Replaced.ID]; ok {
				old.call.transferred(old, ev)
				return
			}
		}
		if e.discordStray(ev.Channel.ID) {
			return
		}
		if len(ev.Args) > 0 && ev.Args[0] == astconf.FaxDoneArg {
			// A fax that ran on while the server restarted: no call.
			e.faxReturned(ev.Channel)
			return
		}
		if len(ev.Args) > 0 && (ev.Args[0] == "leg" || ev.Args[0] == "snoop") {
			e.lateChannel(ev.Channel.ID, ev.Args[0])
			return
		}
		e.newCall(ev)
		return
	case asterisk.BridgeDestroyed:
		if c, ok := e.bridges[ev.Bridge.ID]; ok {
			c.bridgeGone(ev.Bridge.ID)
		}
		return
	case asterisk.PlaybackStarted:
		e.mediaEvent(playbackKey(ev.Playback.ID), false, ev)
		return
	case asterisk.PlaybackFinished:
		e.mediaEvent(playbackKey(ev.Playback.ID), true, ev)
		return
	case asterisk.RecordingStarted:
		e.recordingSeen(ev.Recording.Name, true)
		e.mediaEvent(recordingKey(ev.Recording.Name), false, ev)
		return
	case asterisk.RecordingFinished:
		e.recordingSeen(ev.Recording.Name, false)
		e.mediaEvent(recordingKey(ev.Recording.Name), true, ev)
		return
	case asterisk.RecordingFailed:
		e.recordingSeen(ev.Recording.Name, false)
		e.mediaEvent(recordingKey(ev.Recording.Name), true, ev)
		return
	}
	if ch, ok := asterisk.ChannelOf(ev); ok {
		if leg, ok := e.legs[ch.ID]; ok {
			e.dispatch(leg, ev)
			return
		}
		e.doubtEvent(ch.ID, ev)
		if !e.snoopEvent(ch.ID, ev) {
			e.discordEvent(ch.ID, ev)
		}
	}
}

// dispatch updates a leg from an event and hands the event to the call's
// application.
func (e *Engine) dispatch(leg *Leg, ev asterisk.Event) {
	c := leg.call
	if leg.asking {
		leg.early = append(leg.early, ev)
		return
	}
	wasHeld := leg.held
	leg.apply(ev, e.now())
	if left, ok := ev.(asterisk.ChannelLeftBridge); ok && leg == c.caller && c.leavingHold != "" && left.Bridge.ID == c.leavingHold {
		defer c.leftHold()
	}
	if leg.held != wasHeld && !c.ended {
		c.phoneHold(leg)
	}
	if leg.bridged != nil && leg.Gone {
		// After the application heard that the leg is gone
		defer c.bridgeDone(leg)
	}
	if c.ended {
		// Late events of an ended call only complete its record.
		if c.dirty {
			c.save()
		}
		e.maybeRemove(c)
		return
	}
	if leg.bridged != nil && c.bridgedEvent(leg, ev) {
		return
	}
	if c.listen != nil && c.faxEvent(leg, ev) {
		// The jump to the fax extension: the call is the fax's now.
		if !c.ended && c.dirty {
			c.save()
		}
		return
	}
	if c.move != nil && c.move.leg == leg {
		// The leg that rings for a move is the move's, not the
		// application's.
		c.moveEvent(leg, ev)
		if !c.ended && c.dirty {
			c.save()
		}
		return
	}
	if c.adding != nil && c.adding.owns(leg) {
		// So is the leg that rings to join the call.
		c.addEvent(leg)
		if !c.ended && c.dirty {
			c.save()
		}
		return
	}
	if pa := c.pendingAnswers[leg]; pa != nil {
		c.pendingAnswerEvent(pa, ev)
		if !c.ended && c.dirty {
			c.save()
		}
		return
	}
	if d, ok := ev.(asterisk.ChannelDTMF); ok {
		c.doorKey(leg, d.Digit)
	}
	if c.app != nil {
		c.app.Event(c, leg, ev)
	}
	if !c.ended {
		c.companionEvent(leg, ev)
	}
	if !c.ended && !c.precall && !c.keepOpen && c.caller.Gone {
		// The application did not end the call although the caller is
		// gone: end it here so nothing is left behind.
		outcome := OutcomeCancelled
		if !c.rec.AnsweredAt.IsZero() {
			outcome = OutcomeAnswered
		}
		c.End(outcome, EndedByCaller, asterisk.CauseNormal)
	}
	if !c.ended && c.dirty {
		c.save()
	}
}

func playbackKey(id asterisk.PlaybackID) string { return "playback:" + string(id) }
func recordingKey(name string) string           { return "recording:" + name }

// mediaEvent hands a playback or recording event to the call that started
// it. final is set for the event that ends the playback or recording.
func (e *Engine) mediaEvent(key string, final bool, ev asterisk.Event) {
	ref, ok := e.media[key]
	if !ok {
		return
	}
	if final {
		delete(e.media, key)
		if ref.ended != nil {
			defer ref.ended()
		}
	}
	if r := ref.room; r != nil {
		over := final && r.notice != "" && key == playbackKey(r.notice)
		if over {
			r.notice = ""
		}
		if r.companion != nil {
			r.companion.Event(e.liveRoom(r), ev)
		}
		if over {
			e.noticeEnded(r)
		}
		return
	}
	c := ref.call
	if ref.comp != nil {
		// A companion hears about its media also after the call ended,
		// while the engine still knows the call.
		if _, known := e.calls[c.ID]; known {
			ref.comp.Event(c, nil, ev)
			if c.dirty {
				c.save()
			}
		}
		return
	}
	if c.ended || c.app == nil {
		return
	}
	c.app.Event(c, ref.leg, ev)
	if !c.ended && c.dirty {
		c.save()
	}
}

// leftGrace is how long the engine waits for the ChannelDestroyed of a
// leg that left the application before it forgets the call anyway.
const leftGrace = 2 * time.Second

// maybeRemove forgets a call once it ended and Asterisk has nothing of it
// left: its bridge is gone and every leg is destroyed or left the
// application.
//
// Asterisk sends ChannelDestroyed after StasisEnd only for channels the
// application still has a subscription for: channels the engine made
// (Originate), and PJSIP channels while the application is subscribed to
// endpoint:PJSIP. A phone's channel without that subscription, and the
// Local channels a transfer brings in, send nothing after StasisEnd. So
// a leg that left counts as finished; when its ChannelDestroyed has not
// come, the engine waits leftGrace for it, to keep the cause it carries,
// and then forgets the call.
func (e *Engine) maybeRemove(c *Call) {
	if !c.ended || c.bridgeAlive || c.holdBridgeAlive {
		return
	}
	waiting := false
	for _, l := range c.legs {
		switch {
		case l.Destroyed:
		case l.Gone && l.left:
			waiting = waiting || !c.forgetDue
		default:
			return
		}
	}
	if _, ok := e.calls[c.ID]; !ok {
		return
	}
	if waiting {
		if c.forget == nil {
			c.forget = e.after(leftGrace, func() {
				c.forget = nil
				c.forgetDue = true
				e.maybeRemove(c)
			})
		}
		return
	}
	e.forgetCall(c)
}

// forgetCall drops a call and everything the engine keeps of it.
func (e *Engine) forgetCall(c *Call) {
	e.cancel(c.forget)
	c.forget = nil
	e.cancel(c.retry)
	c.retry = nil
	delete(e.calls, c.ID)
	for i, oc := range e.order {
		if oc == c {
			e.order = append(e.order[:i:i], e.order[i+1:]...)
			break
		}
	}
	for _, l := range c.legs {
		// A leg that moved to another call (pickup) stays known there.
		if e.legs[l.Channel] == l && l.call == c {
			delete(e.legs, l.Channel)
		}
	}
	if c.bridge != "" {
		delete(e.bridges, c.bridge)
	}
	for id, oc := range e.bridges {
		if oc == c {
			delete(e.bridges, id)
		}
	}
	for key, ref := range e.media {
		if ref.call == c {
			delete(e.media, key)
		}
	}
	e.forgetSnoops(c)
}

// ringsAtMost is how long a phone rings for a call at most: the apps, and the
// phones' own call screens, end it after two minutes.
const ringsAtMost = 2 * time.Minute

// callsUnknown says that a call may be up of which the engine knows nothing. After
// a start until it has taken the calls over from Asterisk, also when Asterisk
// answers only later or not at all. Then, for as long as such a call may ring:
// after another client had the application, and while Asterisk does not say which
// call a channel belongs to. A single call that is not taken over yet is known by
// what was saved of it (savedOwnCalls). Loop only.
func (e *Engine) callsUnknown() bool {
	if !e.adopted {
		return true
	}
	return e.now().Sub(e.stockAt) < ringsAtMost && (e.theirs || e.untoldChannels())
}

// stockAgain is how long the engine waits before it asks Asterisk again for
// what it could not read after a connect.
const stockAgain = 5 * time.Second

// takeStock compares what the engine knows with Asterisk after a connect. What
// ended meanwhile was not reported, so a call that Asterisk gave no answer about
// is asked about again until it did or the connection goes: else whoever is left
// in it would stay there (#3013). ours says the channels are this engine's and
// not another client's: only then it takes calls over and removes orphans.
func (e *Engine) takeStock(ours bool) {
	e.theirs = !ours
	e.stockAt = e.now()
	// The questions about what is in doubt went with the last connection
	about := slices.Collect(maps.Keys(e.doubts))
	if ours && len(about) > 0 {
		e.adopted = false
	}
	if !ours {
		for _, d := range about {
			// What the other client did with the call nobody knows: only what
			// Asterisk tells from now on counts
			d.known, d.saved = nil, nil
			e.askDoubt(d)
		}
	}
	if !e.adopted {
		// A fresh engine takes over the talking calls a former one
		// left before anything counts as an orphan (#2016). After a
		// takeover the channels may be the other client's: no
		// adoption then, as no orphan clean-up.
		if ours && !e.adopt(about...) {
			e.onceAnswered(nil, askApplication, func() { e.takeStock(ours) })
			return
		}
		e.adopted = true
		if ours {
			e.findUnconfirmed()
		}
	}
	e.reconcile(append([]*Call(nil), e.order...))
	if ours {
		e.findOrphans()
	}
}

// whileConnected runs fn after d if the connection to Asterisk stayed up until
// then; the next connect takes stock anew.
func (e *Engine) whileConnected(d time.Duration, fn func()) {
	n := e.connects
	e.after(d, func() {
		if e.connected && e.connects == n {
			fn()
		}
	})
}

// onceAnswered runs fn in the loop once Asterisk answers what ask asks, also
// when it says that there is no such thing. It asks beside the loop, every
// stockAgain while the connection stays up, so no call waits for an Asterisk
// that is silent, or silent about one channel only. It stops once wanted says
// that nobody needs the answer any more; nil always does.
func (e *Engine) onceAnswered(wanted func() bool, ask func(ctx context.Context, p asterisk.Port) error, fn func()) {
	n := e.connects
	e.whileConnected(stockAgain, func() {
		if wanted != nil && !wanted() {
			return
		}
		e.beside(ask, func(err error) {
			switch {
			case !e.connected || e.connects != n:
			case err == nil || errors.Is(err, asterisk.ErrNotFound):
				fn()
			default:
				e.onceAnswered(wanted, ask, fn)
			}
		})
	})
}

func askApplication(ctx context.Context, p asterisk.Port) error {
	_, err := p.Application(ctx)
	return err
}

// askAbout asks for channels and a bridge ("" for none): the first question
// without an answer is the error.
func askAbout(chans []asterisk.ChannelID, bridge asterisk.BridgeID) func(ctx context.Context, p asterisk.Port) error {
	return func(ctx context.Context, p asterisk.Port) error {
		for _, id := range chans {
			if _, err := p.Channel(ctx, id); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				return err
			}
		}
		if bridge == "" {
			return nil
		}
		_, err := p.Bridge(ctx, bridge)
		return err
	}
}

// silence reports whether a question or request failed because Asterisk said
// nothing, or that something went wrong with it (5xx), not because it refused.
func silence(err error) bool {
	var a *asterisk.Error
	return err != nil && (!errors.As(err, &a) || a.Status == 0 || a.Status >= 500)
}

// silentMax is how many calls in a row of work the loop waits for without an
// answer before it leaves the others to be asked about beside it.
const silentMax = 2

// reconcile compares calls the engine knows with Asterisk. A channel it cannot
// ask about is skipped with the rest of its call, which it asks about again
// later; the other calls are still checked, unless Asterisk is silent about
// silentMax of them.
func (e *Engine) reconcile(calls []*Call) {
	silent := 0
	again := func(c *Call) {
		silent++
		var chans []asterisk.ChannelID
		for _, l := range c.legs {
			if !l.Destroyed {
				chans = append(chans, l.Channel)
			}
		}
		var bridge asterisk.BridgeID
		if c.bridgeAlive {
			bridge = c.bridge
		}
		e.onceAnswered(func() bool { return e.calls[c.ID] == c }, askAbout(chans, bridge), func() { e.reconcile([]*Call{c}) })
	}
calls:
	for _, c := range calls {
		if e.calls[c.ID] != c {
			continue
		}
		if silent >= silentMax {
			again(c)
			continue
		}
		for _, leg := range append([]*Leg(nil), c.legs...) {
			if leg.Destroyed || leg.unmade {
				continue // no channel, or none yet: its dial is tried again
			}
			ctx, cancel := e.command()
			ch, err := e.port.Channel(ctx, leg.Channel)
			cancel()
			switch {
			case errors.Is(err, asterisk.ErrNotFound) && c.unsure != nil && c.unsure.leg == leg:
				c.unsure.gone(c)
			case errors.Is(err, asterisk.ErrNotFound):
				cause := leg.Cause
				if cause == 0 {
					cause = asterisk.CauseNormal
				}
				e.dispatch(leg, asterisk.ChannelDestroyed{At: asterisk.At{At: e.now()}, Channel: asterisk.Channel{ID: leg.Channel}, Cause: cause})
			case err != nil:
				e.log.Warn("could not check a channel after the reconnect", "channel", leg.Channel, "err", err)
				again(c)
				continue calls
			case ch.State == asterisk.StateUp && leg.State != LegUp && !leg.Gone:
				e.dispatch(leg, asterisk.ChannelStateChange{At: asterisk.At{At: e.now()}, Channel: ch})
			case ch.State == asterisk.StateRinging && leg.State == LegNew && !leg.Gone:
				e.dispatch(leg, asterisk.ChannelStateChange{At: asterisk.At{At: e.now()}, Channel: ch})
			}
		}
		if c.ended {
			c.cleanup()
			e.maybeRemove(c)
			continue
		}
		switch l, err := e.outOfBridge(c); {
		case err != nil:
			again(c)
		case l != nil:
			e.whileConnected(e.cfg.OrphanGrace, func() { e.rejoin(c) })
		}
	}
}

// outOfBridge returns the party of a talking call of two that Asterisk no
// longer has in the call's bridge although the engine never heard that it left,
// nil when both are there, and an error when Asterisk does not say. A call
// somebody holds through the API is meant to be so, and one that the emergency
// service is on, or may be, is never touched for it.
func (e *Engine) outOfBridge(c *Call) (*Leg, error) {
	if !c.adoptable() || c.holder != nil || c.rec.Emergency || c.MayBeCallBack() {
		return nil, nil
	}
	ctx, cancel := e.command()
	br, err := e.port.Bridge(ctx, c.bridge)
	cancel()
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		return nil, err
	}
	for _, l := range c.parties {
		if !slices.Contains(br.Channels, l.Channel) {
			return l, nil
		}
	}
	return nil, nil
}

// rejoin puts the party that is still out of the bridge of a call of two back
// into it: Asterisk may have carried out a hold after the engine gave it up,
// and both people are there. When Asterisk refuses, the call ends as if that
// party had hung up.
func (e *Engine) rejoin(c *Call) {
	if e.calls[c.ID] != c {
		return
	}
	l, err := e.outOfBridge(c)
	if l != nil {
		l.bridge = ""
		if err = c.addToBridge(l); err == nil {
			c.Logger().Warn("put a party back into the bridge of its call", "channel", l.Channel)
			return
		}
		l.bridge = c.bridge // as the engine knew it, for the next look
	}
	switch {
	case silence(err):
		e.onceAnswered(func() bool { return e.calls[c.ID] == c }, askAbout(nil, c.bridge), func() { e.rejoin(c) })
	case l != nil:
		c.Logger().Warn("ended a call with only one party left in its bridge", "gone", l.Channel)
		by := EndedByCallee
		if l == c.caller {
			by = EndedByCaller
		}
		c.End(OutcomeAnswered, by, asterisk.CauseNormal)
	}
}

// findOrphans removes channels and bridges of the application that no
// call knows, after OrphanGrace. The grace lets events that were queued
// behind ConnectionRestored claim their channels first. While the others may be
// another client's (theirs), it looks only at what the doubts were about.
func (e *Engine) findOrphans(about ...*doubt) {
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	if err != nil {
		e.log.Warn("could not list the application's channels", "err", err)
		e.onceAnswered(nil, askApplication, func() { e.findOrphans(about...) })
		return
	}
	if e.theirs {
		app.Channels = slices.DeleteFunc(app.Channels, func(id asterisk.ChannelID) bool {
			return !slices.ContainsFunc(about, func(d *doubt) bool { return slices.Contains(d.chans, id) })
		})
		app.Bridges = slices.DeleteFunc(app.Bridges, func(id asterisk.BridgeID) bool {
			return !slices.ContainsFunc(about, func(d *doubt) bool { return slices.Contains(d.bridges, id) })
		})
	}
	var chans []asterisk.ChannelID
	var bridges []asterisk.BridgeID
	for _, id := range app.Channels {
		if e.unknownChannel(id) {
			chans = append(chans, id)
		}
	}
	for _, id := range app.Bridges {
		if _, ok := e.bridges[id]; !ok && !e.confBridge(id) && !e.discordBridge(id) && !e.heldBridges[id] {
			bridges = append(bridges, id)
		}
	}
	if len(chans) == 0 && len(bridges) == 0 {
		return
	}
	found := e.connects
	e.after(e.cfg.OrphanGrace, func() { e.endOrphans(found, chans, bridges) })
}

// endOrphans ends the channels and bridges findOrphans found at the found-th connect,
// if still no call knows them. Another client may have had the application since: what
// it took over is left alone (takenSince). It may as well have been a connection this
// server had given up itself, and then nobody else ends what is left (#3013).
func (e *Engine) endOrphans(found int, chans []asterisk.ChannelID, bridges []asterisk.BridgeID) {
	if !e.connected {
		e.after(recheckEvery, func() { e.endOrphans(found, chans, bridges) })
		return
	}
	var later []asterisk.ChannelID
	ended := map[asterisk.ChannelID]bool{}
	for _, id := range chans {
		if !e.unknownChannel(id) {
			continue
		}
		if e.unmarked[id] || e.isEmergencyChannel(id) {
			e.log.Warn("left a channel of an emergency call that no call knows", "channel", id)
			continue
		}
		if taken, told := e.takenSince(found, id); !told {
			later = append(later, id)
			continue
		} else if taken {
			continue
		}
		ended[id] = true
		ctx, cancel := e.command()
		err := e.port.Hangup(ctx, id, asterisk.CauseNormal)
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not hang up a channel no call knows", "channel", id, "err", err)
		}
	}
	var laterBridges []asterisk.BridgeID
	for _, id := range bridges {
		if _, ok := e.bridges[id]; ok || e.confBridge(id) || e.discordBridge(id) || e.heldBridges[id] {
			continue
		}
		if e.theirs && found != e.connects {
			ctx, cancel := e.command()
			br, err := e.port.Bridge(ctx, id)
			cancel()
			if silence(err) || slices.ContainsFunc(br.Channels, func(ch asterisk.ChannelID) bool { return slices.Contains(later, ch) }) {
				laterBridges = append(laterBridges, id)
				continue
			} else if slices.ContainsFunc(br.Channels, func(ch asterisk.ChannelID) bool { return !ended[ch] }) {
				continue
			}
		}
		ctx, cancel := e.command()
		kept := e.adoptBridgeKept(ctx, id)
		cancel()
		if kept {
			continue
		}
		ctx, cancel = e.command()
		err := e.port.DestroyBridge(ctx, id)
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not destroy a bridge no call knows", "bridge", id, "err", err)
		}
	}
	if len(later)+len(laterBridges) > 0 {
		e.after(recheckEvery, func() { e.endOrphans(found, later, laterBridges) })
	}
}

// takenSince reports whether another client took a call over with a channel that no
// call knew at the found-th connect: the channel has a snapshot again, for this engine
// removed those of what it found (snapStore.sweep). told is false while Asterisk does
// not say, or that removal is still to come.
func (e *Engine) takenSince(found int, id asterisk.ChannelID) (taken, told bool) {
	if !e.theirs || found == e.connects {
		return false, true
	}
	ctx, cancel := e.command()
	v, err := e.port.GlobalVariable(ctx, SnapshotVar(id))
	cancel()
	return v != "", !silence(err) && (v == "" || !e.snaps.index[id])
}

// unknownChannel reports whether the engine has no call leg, snoop or
// Discord room for a channel of the application.
func (e *Engine) unknownChannel(id asterisk.ChannelID) bool {
	if _, ok := e.legs[id]; ok {
		return false
	}
	if _, ok := e.snoops[id]; ok {
		return false
	}
	if e.heldChans[id] {
		return false
	}
	return !e.discordChan(id)
}

// scheduleOrphanScan runs scanStasisOrphans every OrphanScan while the
// engine runs, each tick scheduling the next. A negative OrphanScan turns
// it off.
func (e *Engine) scheduleOrphanScan() {
	if e.cfg.OrphanScan <= 0 {
		return
	}
	e.scanTimer = e.clock.AfterFunc(e.cfg.OrphanScan, func() {
		e.post(func() {
			e.scanStasisOrphans()
			e.scheduleOrphanScan()
		})
	})
}

// orphanAge is how long the orphan scan finds a channel unknown before it
// ends it, measured on the engine's clock from the first scan that did.
const orphanAge = 30 * time.Second

// scanForget drops what the orphan scan knows; the next connection takes
// a new baseline.
func (e *Engine) scanForget() {
	e.scanUnknown, e.scanBefore, e.scanBaselined = nil, nil, false
}

// scanBaseline takes the channels in the application as the engine
// connects as ones from before, which the scan leaves alone. When the list
// cannot be read, the next scan takes it instead and ends nothing.
func (e *Engine) scanBaseline() {
	e.scanForget()
	if e.cfg.OrphanScan <= 0 {
		return
	}
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	if err == nil {
		e.takeBaseline(app.Channels)
	}
}

func (e *Engine) takeBaseline(chans []asterisk.ChannelID) {
	e.scanBefore = map[asterisk.ChannelID]struct{}{}
	for _, id := range chans {
		if e.unknownChannel(id) {
			e.scanBefore[id] = struct{}{}
		}
	}
	e.scanBaselined = true
}

// scanStasisOrphans ends a channel that sits in the application while the
// engine does not know it: one that two scans in a row found unknown, the
// first of them more than orphanAge ago, and that was not there when the
// engine connected. A channel whose call is still being set up is known
// before then. Ages are the engine's own: Asterisk's view of a channel is
// not read. The scan does nothing while the engine is not connected and
// never touches a bridge.
func (e *Engine) scanStasisOrphans() {
	if !e.connected {
		return
	}
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	if err != nil {
		e.log.Warn("could not list the application's channels for the orphan scan", "err", err)
		return
	}
	if !e.scanBaselined {
		e.takeBaseline(app.Channels)
		return
	}
	now := e.now()
	unknown := map[asterisk.ChannelID]time.Time{}
	before := map[asterisk.ChannelID]struct{}{}
	for _, id := range app.Channels {
		if !e.unknownChannel(id) {
			continue
		}
		if _, ok := e.scanBefore[id]; ok {
			before[id] = struct{}{}
			continue
		}
		first, ok := e.scanUnknown[id]
		switch {
		case !ok:
			unknown[id] = now
		case now.Sub(first) <= orphanAge:
			unknown[id] = first
		default:
			e.endUnreported(id)
		}
	}
	e.scanUnknown, e.scanBefore = unknown, before
}

// endUnreported ends a channel the orphan scan found unknown long enough.
func (e *Engine) endUnreported(id asterisk.ChannelID) {
	if e.isEmergencyChannel(id) {
		e.log.Warn("left a channel of an emergency call in the application that was never reported", "channel", id)
		return
	}
	ctx, cancel := e.command()
	err := e.port.Hangup(ctx, id, asterisk.CauseNormal)
	cancel()
	switch {
	case errors.Is(err, asterisk.ErrNotFound):
		// Already gone on its own; nothing to report.
	case err != nil:
		e.log.Warn("could not end a channel in the application that was never reported", "channel", id, "err", err)
	default:
		e.log.Warn("ended a channel in the application that was never reported", "channel", id)
	}
}
