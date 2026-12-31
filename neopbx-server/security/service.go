// Package security is NeoPBX's attack protection: the address list of
// allowed and blocked addresses, networks and ranges (IPv4 and IPv6), the
// automatic blocks after failed SIP requests and sign-ins, address lists
// fetched from feeds, the password rules, the limits of outside calls
// against toll fraud, and the notices to admins. docs/security.md
// describes it.
//
// The list is enforced in two places: the console's request pipeline
// (Service.CheckConsole) for the console, the API, the web caller and
// provisioning, and Asterisk's SIP ACL, which Part writes into
// pjsip_acl.conf. The ACL stays in Asterisk when the server stops. Every
// block holds for SIP; one after failed SIP requests for SIP alone (Reach).
package security

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// keyRevision is the server_config row every change of the list renews,
// so a server notices changes another process (a command on the server)
// made.
const keyRevision = "security.list_revision"

// Bus event types the protection publishes.
const (
	EventAddressBlocked   events.Type = "security_address_blocked"
	EventAddressUnblocked events.Type = "security_address_unblocked"
	// EventRequestsLimited: an address or a phone sends more SIP requests
	// than allowed; Data has address and user.
	EventRequestsLimited events.Type = "security_requests_limited"
	// EventOutsideLimited: the server's limit of outside calls at once
	// refused a call without a department (limit), once a day at most.
	EventOutsideLimited events.Type = "security_outside_limited"
)

// Options are what New needs.
type Options struct {
	DB *store.DB
	// Bus gets EventAddressBlocked and EventAddressUnblocked; nil is
	// fine.
	Bus *events.Bus
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Notifier mails the admins about blocks; nil sends nothing.
	Notifier Notifier
	// Fetch fetches a feed; nil uses an HTTP client that refuses private
	// addresses (DefaultFetcher).
	Fetch Fetcher
	// Logger gets warnings; nil is slog.Default.
	Logger *slog.Logger
}

// Service is the attack protection of one server.
type Service struct {
	o   Options
	now func() time.Time
	log *slog.Logger

	matcher  atomic.Pointer[Matcher]
	settings atomic.Pointer[Settings]
	revision atomic.Value // string

	// incomplete are the security events left out since the log said so at
	// incompleteTold (HandleManagerEvent); guarded by mu.
	incomplete     int
	incompleteTold time.Time

	mu       sync.Mutex
	counters map[counterKey]*attempts
	known    map[netip.Prefix]time.Time
	spared   map[netip.Prefix]time.Time
	// phones are the addresses phones were registered from within a day,
	// phonesSaved when they were kept in the store last; remembered says
	// that those from before the start were read (inuse.go).
	phones      map[netip.Addr]time.Time
	phonesSaved time.Time
	remembered  bool
	// deviceAt is where each phone registered from last, by device, and tried
	// the blocked address somebody signed in tried from, by account (hits.go)
	deviceAt, tried map[string]lastSeen
	devicesSaved    time.Time
	// devicesChanged: a phone may have been removed since the last look
	devicesChanged atomic.Bool
	notices        []Notice
	// noticeSeq is the number of the last notice made.
	noticeSeq uint64
	// limited are the sources of too many SIP requests (limits.go);
	// limitedAt are the times of the last events about new ones.
	limited   map[limitedKey]*limitedSource
	limitedAt []time.Time
	// unprovenAt are the times of the last EventKindUnproven events.
	unprovenAt []time.Time

	listenersMu sync.Mutex
	listeners   []func()

	notifier   atomic.Pointer[notifierBox]
	sipWatcher atomic.Pointer[func() bool]
	sipBlocker atomic.Pointer[SIPBlocker]
	gateways   atomic.Pointer[func(context.Context) ([]netip.Addr, error)]
	webPhones  atomic.Pointer[webPhones]
	moduleList atomic.Pointer[blockedList]

	feedMu sync.Mutex
	// listMu orders the readings of the list (Load) and the blocks added
	// to it (block), so neither loses the other.
	listMu sync.Mutex
	// loads counts the readings of the whole list, for tests.
	loads atomic.Int64
}

// New makes the service. Call Load before it answers from the store.
func New(o Options) *Service {
	s := &Service{o: o, now: o.Now, log: o.Logger, counters: map[counterKey]*attempts{},
		known: map[netip.Prefix]time.Time{}, spared: map[netip.Prefix]time.Time{},
		phones: map[netip.Addr]time.Time{}, limited: map[limitedKey]*limitedSource{},
		deviceAt: map[string]lastSeen{}, tried: map[string]lastSeen{}}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.o.Fetch == nil {
		s.o.Fetch = DefaultFetcher
	}
	def := DefaultSettings()
	s.settings.Store(&def)
	s.matcher.Store(NewMatcher(nil))
	s.revision.Store("")
	return s
}

type notifierBox struct{ n Notifier }

// SetNotifier sets who tells the admins about blocks (MailNotifier); the
// console sets it once it has its mail queue.
func (s *Service) SetNotifier(n Notifier) { s.notifier.Store(&notifierBox{n}) }

func (s *Service) notifierOf() Notifier {
	if b := s.notifier.Load(); b != nil && b.n != nil {
		return b.n
	}
	return s.o.Notifier
}

// SetSIPWatcher names the function that says whether the server reads
// Asterisk's security events now, for the status.
func (s *Service) SetSIPWatcher(connected func() bool) { s.sipWatcher.Store(&connected) }

// SIPWatching reports whether Asterisk's security events reach the
// server: false without a watcher or while it is not connected.
func (s *Service) SIPWatching() (configured, connected bool) {
	f := s.sipWatcher.Load()
	if f == nil {
		return false, false
	}
	return true, (*f)()
}

// SetSIPBlocker gives the service the firewall set's keeper, for the
// status (SIPBlockStatus).
func (s *Service) SetSIPBlocker(b *SIPBlocker) { s.sipBlocker.Store(b) }

// SIPBlockStatus says how blocked SIP addresses are kept out now.
func (s *Service) SIPBlockStatus() SIPBlockStatus {
	if b := s.sipBlocker.Load(); b != nil {
		return b.Status()
	}
	return SIPBlockStatus{Mode: SIPBlockACL, Reason: FirewallOff, Left: []string{}}
}

// OnChange runs fn after every change of the list: the link to Asterisk
// hangs here (pbx.Service.Changed).
func (s *Service) OnChange(fn func()) {
	s.listenersMu.Lock()
	s.listeners = append(s.listeners, fn)
	s.listenersMu.Unlock()
}

// BlocksMoved runs the listeners after the list moved between the firewall
// and Asterisk's module, so the firewall follows at once.
func (s *Service) BlocksMoved() { s.fire() }

func (s *Service) fire() {
	s.listenersMu.Lock()
	l := append([]func(){}, s.listeners...)
	s.listenersMu.Unlock()
	for _, fn := range l {
		fn()
	}
}

// Load reads the list and the settings from the store.
func (s *Service) Load(ctx context.Context) error {
	if s.o.DB == nil {
		return nil
	}
	saved, err := s.o.DB.AllConfig(ctx)
	if err != nil {
		return err
	}
	set := settingsFrom(saved)
	s.settings.Store(&set)
	if err := s.remember(ctx, saved); err != nil {
		// The list holds without them; the next Load asks again
		s.log.Warn("security: read the addresses known before the start", "err", err)
	}
	s.listMu.Lock()
	defer s.listMu.Unlock()
	s.loads.Add(1)
	rules, err := activeRules(ctx, s.o.DB, s.now())
	if err != nil {
		return err
	}
	s.matcher.Store(NewMatcher(rules))
	s.revision.Store(saved[keyRevision])
	return nil
}

// block puts an entry the server just committed into the list in memory,
// without reading the list again: during a distributed scan that blocks
// hundreds of addresses, each block costs a small copy instead of a read
// of every entry and feed network (#462). The revision row is renewed so
// other processes read the list again, and the listeners run. When the
// row is not the one this list was read at, another process changed the
// list, and it is read again as a whole.
func (s *Service) block(ctx context.Context, r Rule) {
	s.listMu.Lock()
	s.matcher.Store(s.matcher.Load().With(r))
	ours := s.o.DB == nil
	if !ours {
		cur, _ := s.revision.Load().(string)
		rev := newRevision()
		var err error
		if ours, err = store.SwapConfig(ctx, s.o.DB, keyRevision, cur, rev, s.now()); err != nil {
			s.log.Warn("security: renew the list revision", "err", err)
		} else if ours {
			s.revision.Store(rev)
		}
	}
	s.listMu.Unlock()
	if !ours {
		s.Changed(ctx)
		return
	}
	s.fire()
}

// Settings are the current thresholds.
func (s *Service) Settings() Settings { return *s.settings.Load() }

// Matcher is the current list.
func (s *Service) Matcher() *Matcher { return s.matcher.Load() }

// Check says what the list does with a client address on SIP, which every
// block shuts off. Loopback addresses are never blocked.
func (s *Service) Check(ip string) Verdict {
	a, ok := ParseIP(ip)
	if !ok || a.IsLoopback() || a.IsUnspecified() {
		return Verdict{}
	}
	return s.matcher.Load().Check(a)
}

// CheckConsole is Check for the console, the API, the web caller and the
// apps: a block after failed SIP requests does not hold there.
func (s *Service) CheckConsole(ip string) Verdict {
	a, ok := ParseIP(ip)
	if !ok || a.IsLoopback() || a.IsUnspecified() {
		return Verdict{}
	}
	return s.matcher.Load().CheckConsole(a)
}

// Changed says a change of the list was committed: the revision row is
// renewed, the list read again, and the listeners run.
func (s *Service) Changed(ctx context.Context) {
	if s.o.DB != nil {
		if err := s.o.DB.SetConfig(ctx, keyRevision, newRevision()); err != nil {
			s.log.Warn("security: renew the list revision", "err", err)
		}
		if err := s.Load(ctx); err != nil {
			s.log.Warn("security: read the address list", "err", err)
		}
	}
	s.fire()
}

// SettingsChanged reads the settings again after a save, and runs the
// listeners when a limit changed that Asterisk's configuration holds, or
// when the list read with them is another one.
func (s *Service) SettingsChanged(ctx context.Context) {
	old, rev := s.Settings(), s.revision.Load()
	if err := s.Load(ctx); err != nil {
		s.log.Warn("security: read the settings", "err", err)
	}
	if now := s.Settings(); now.SIPAddressRequests != old.SIPAddressRequests || now.SIPPhoneRequests != old.SIPPhoneRequests ||
		rev != s.revision.Load() {
		s.fire()
	}
}

func newRevision() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// SaveSettings checks and saves the thresholds in a transaction and
// writes the audit entry. Call SettingsChanged after the commit.
func (s *Service) SaveSettings(ctx context.Context, tx *store.Tx, actor auditlog.Actor, set Settings) error {
	if err := set.Check(); err != nil {
		return err
	}
	old := s.Settings()
	if err := saveSettings(ctx, tx, set, s.now()); err != nil {
		return err
	}
	return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "security.settings_changed", TargetType: "settings",
		TargetID: "security", Details: map[string]any{"changed": set.Changed(old)}})
}

// Expire deletes entries whose time ran out, writes an event for each
// and reads the list again when one went. It also reads the list again
// when another process changed it.
func (s *Service) Expire(ctx context.Context) error {
	if s.o.DB == nil {
		return nil
	}
	var gone []Entry
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if gone, err = expireEntries(ctx, tx, s.now()); err != nil {
			return err
		}
		for _, e := range gone {
			if err := writeEvent(ctx, tx, s.now(), eventIn{Kind: EventKindExpired, Address: e.Address, EntryID: e.ID,
				Detail: e.Action}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, e := range gone {
		if e.Action == ActionBlock && s.o.Bus != nil {
			s.o.Bus.Publish(events.Event{Type: EventAddressUnblocked, Data: map[string]string{"address": e.Address, "entry_id": e.ID}})
		}
	}
	if len(gone) > 0 {
		s.Changed(ctx)
		return nil
	}
	rev, _, err := s.o.DB.GetConfig(ctx, keyRevision)
	if err != nil {
		return err
	}
	if cur, _ := s.revision.Load().(string); rev != cur {
		if err := s.Load(ctx); err != nil {
			return err
		}
		s.fire()
	}
	return nil
}

// Run keeps the list current until ctx ends: it expires entries every
// 15 seconds, notices changes of other processes, sends the notices and
// forgets old counters. The feeds that are due are fetched on a loop of
// their own (RunFeeds), because a fetch may take up to 30 seconds and an
// expired block must not wait for slow feeds (#462).
func (s *Service) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.RunFeeds(ctx)
	}()
	defer func() { <-done }()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunFeeds fetches the feeds that are due every 15 seconds until ctx
// ends.
func (s *Service) RunFeeds(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		if err := s.RefreshFeeds(ctx, false); err != nil && ctx.Err() == nil {
			s.log.Warn("security: refresh feeds", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	if err := s.Expire(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("security: expire entries", "err", err)
	}
	if err := s.SendNotices(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("security: send notices", "err", err)
	}
	s.prune()
}

// WouldBlock reports whether the list, changed by change, would block ip
// from the console.
// The console uses it so nobody shuts out their own address.
func (s *Service) WouldBlock(ctx context.Context, ip string, change func([]Rule) []Rule) (bool, error) {
	a, ok := ParseIP(ip)
	if !ok || a.IsLoopback() || a.IsUnspecified() {
		return false, nil
	}
	var rules []Rule
	if s.o.DB != nil {
		var err error
		if rules, err = activeRules(ctx, s.o.DB, s.now()); err != nil {
			return false, err
		}
	}
	return NewMatcher(change(rules)).CheckConsole(a).Blocked(), nil
}

// LocalUnblock is the escape on the server (neopbx-server security
// unblock): it deletes every block entry whose networks hold ip and adds
// an allow entry for it, so automatic rules and feeds cannot block it
// again. It returns the deleted entries.
func LocalUnblock(ctx context.Context, db *store.DB, now time.Time, actor auditlog.Actor, ip, reason string) ([]Entry, error) {
	a, ok := ParseIP(ip)
	if !ok {
		return nil, ErrAddress
	}
	var deleted []Entry
	err := db.InTx(ctx, func(tx *store.Tx) error {
		list, _, err := ListEntries(ctx, tx, now, Filter{Action: ActionBlock, Contains: a.String()}, 1000000, 0)
		if err != nil {
			return err
		}
		for _, e := range list {
			if err := DeleteEntry(ctx, tx, idNumber(e.ID)); err != nil {
				return err
			}
			deleted = append(deleted, e)
		}
		if _, err := CreateEntry(ctx, tx, now, NewEntry{Action: ActionAllow, Address: a.String(), Reason: reason,
			Source: SourceLocal, CreatedByName: actor.Name}); err != nil && !errors.Is(err, ErrExists) {
			return err
		}
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "security.address_unblocked_locally", TargetType: "security_address",
			TargetID: a.String(), Details: map[string]any{"deleted": len(deleted)}}); err != nil {
			return err
		}
		return setRevision(ctx, tx, now)
	})
	return deleted, err
}

// setRevision renews the revision row in a transaction.
func setRevision(ctx context.Context, tx *store.Tx, now time.Time) error {
	err := store.PutConfig(ctx, tx, keyRevision, newRevision(), now)
	return err
}

// idText writes a store id for the API.
func idText(id int64) string { return strconv.FormatInt(id, 10) }
