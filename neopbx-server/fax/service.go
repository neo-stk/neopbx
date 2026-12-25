package fax

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// systemActor writes the audit entries of what the server does on its own.
var systemActor = auditlog.Actor{Via: auditlog.ViaSystem}

// Sender places fax calls: the call engine (pbx.Service).
type Sender interface {
	SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error)
}

// Canceller ends a fax call the Sender placed (pbx.Service); a Sender
// without it can stop a fax only while it waits in the queue.
type Canceller interface {
	CancelFax(ctx context.Context, callID string) error
}

// SessionChecker tells whether Asterisk still runs a fax on a file, and how
// far it got: after a restart, a fax whose call ran on is followed until its
// result comes back, one that is gone is finished (docs/fax.md, A restart
// while a fax runs).
type SessionChecker interface {
	FaxState(ctx context.Context, file string) (st engine.FaxSessionState, runs bool, err error)
}

// ResultStore holds the results Asterisk wrote at the end of sent faxes'
// calls (astconf.FaxDBFamily, by engine.FaxDBKey): a fax whose call ended
// while the server was down ends as it went (#1554).
type ResultStore interface {
	// FaxResults are the stored results by key.
	FaxResults(ctx context.Context) (map[string]string, error)
	ForgetFaxResult(ctx context.Context, key string) error
}

// SetResults gives the service the results Asterisk keeps.
func (s *Service) SetResults(r ResultStore) { s.o.Results = r }

// resultsKeptFor is how long a stored result no fax took is kept.
const resultsKeptFor = 24 * time.Hour

// parseStoredResult reads a value of astconf.FaxDBFamily: the time it was
// written, then res_fax's status, error, pages, rate, ECM, mode and the
// remote station, separated by |.
func parseStoredResult(v string) (engine.FaxResult, time.Time, bool) {
	f := strings.SplitN(v, "|", 8)
	if len(f) != 8 || f[1] == "" {
		return engine.FaxResult{}, time.Time{}, false
	}
	at, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return engine.FaxResult{}, time.Time{}, false
	}
	pages, _ := strconv.Atoi(f[3])
	rate, _ := strconv.Atoi(f[4])
	return engine.FaxResult{Success: f[1] == "SUCCESS", Status: f[1], Error: f[2], Pages: pages, RateBPS: rate,
		ECM: f[5] == "yes", T38: strings.EqualFold(f[6], "T38"), RemoteStationID: f[7]}, time.Unix(at, 0), true
}

// Options are what a Service is made of.
type Options struct {
	DB *store.DB
	// MediaDir is the media folder; faxes are kept in its folder "fax".
	MediaDir string
	// DataDir is the server's data folder, where faxes wait while the drive
	// with the others is away (WaitingDir); "" is MediaDir. DiskFull reports
	// whether its disk would be full with more bytes; nil is never.
	DataDir  string
	DiskFull func(ctx context.Context, more int64) bool
	// SpoolDir is Asterisk's spool; Asterisk writes received faxes into
	// its folder "fax".
	SpoolDir string
	// Mail sends received faxes and delivery reports; nil sends none.
	Mail *mail.Service
	I18n *i18n.Bundle
	// DefaultLanguage is the language of mails to addresses without an
	// account.
	DefaultLanguage func() string
	// Zone is the time zone of times in mails and on cover pages.
	Zone *time.Location
	// Rasterizer draws uploaded PDFs; nil refuses them.
	Rasterizer document.Rasterizer
	Bus        *events.Bus
	Now        func() time.Time
	// Concurrent is how many faxes go out at once; zero means two.
	Concurrent int
	// Sealer seals the password of the fax mailbox and the persons'
	// secrets of mail to fax; nil keeps mail to fax off.
	Sealer *auth.Sealer
	// MailRootCAs are the certificates the fax mailbox's must chain to;
	// nil is the system's. Tests set their own.
	MailRootCAs *x509.CertPool
	// MailAllAuthHeaders reads every Authentication-Results header of the
	// trusted mail server, not only its top one (serverProof).
	MailAllAuthHeaders bool
	// Sessions tells whether a fax runs in Asterisk after a restart; nil
	// waits for such a fax up to StaleAfter.
	Sessions SessionChecker
	// Results holds what Asterisk wrote at the end of a sent fax's call;
	// nil leaves a fax whose call ended while the server was down
	// MAYBE_SENT.
	Results ResultStore
	// StaleAfter is how long a fax a previous run left sending or
	// receiving is waited for when Sessions cannot tell; zero means an
	// hour, the longest a fax may run.
	StaleAfter time.Duration
	// Conversions is how many uploads are turned into fax pages at once;
	// zero means two. An upload waits up to ConvertWait (zero: 30
	// seconds) for its turn and is then refused with ErrBusy (#490).
	Conversions int
	ConvertWait time.Duration
	// ConvertTime is how long turning one fax's uploads into pages may
	// take; zero goes by the setting max_pages (convertTime).
	ConvertTime time.Duration
}

// SendWindow is the time the setting max_faxes_per_10_minutes counts a
// person's faxes from the console or the API in (#490). Mail to fax has
// its own limit (max_per_hour).
const SendWindow = 10 * time.Minute

// Service runs fax: the boxes the engine resolves, the faxes received,
// the queue of faxes to send, mails and retention.
type Service struct {
	o Options

	cache  atomic.Pointer[cache]
	sender atomic.Pointer[senderBox]

	mu      sync.Mutex
	jobs    []job
	wake    chan struct{}
	changed []func()

	running sync.WaitGroup

	// noRoom are faxes received while the disk had no room for them
	// (errNoRoom), by token. Run tries them again each minute with how they
	// went, else one that arrived whole would count as cut off. Only Run's
	// goroutine uses it.
	noRoom map[string]job

	// waitMu keeps a move of a waiting fax and the removal of its files apart.
	waitMu sync.Mutex

	mail     mailState
	mailWake chan struct{}

	prog progressState
	// runStart is when Run began: a fax sending or receiving from before
	// is a previous run's.
	runStart time.Time
	// stale is set while such faxes may wait.
	stale atomic.Bool
	// converting holds a token per upload being turned into pages;
	// converters gives each account one of them at a time (#1486).
	converting chan struct{}
	converters holderTurns

	// pages draws page pictures and previews (pages.go).
	pages pageState

	// push wakes phones at the end of a fax (push.go).
	push atomic.Pointer[PushFunc]
	// arrivedPush tells the browsers of a fax that arrived (push.go).
	arrivedPush atomic.Pointer[PushFunc]
	// printWake wakes the prints that are due (prints.go); printBusy are the
	// printers a print is under way on, under printMu, and printing waits for
	// them.
	printWake chan struct{}
	printMu   sync.Mutex
	printBusy map[int64]bool
	printing  sync.WaitGroup
	// archive is the backup part's targets (archive.go).
	archive atomic.Pointer[copies.Targets]
}

type senderBox struct{ s Sender }

// cache is what the engine's loop reads without the database: the boxes
// and the settings.
type cache struct {
	settings Settings
	boxes    map[int64]Box
	// detect maps a DID's number to the box its fax machines go to.
	detect map[string]int64
	// lines maps a trunk's id to the box the fax machines go to that call
	// it for a number no DID knows.
	lines map[string]int64
}

type jobKind int

const (
	jobStart jobKind = iota
	jobReceived
	jobSent
	// jobPaging: the first page of a fax received began (StatusConnecting).
	jobPaging
)

type job struct {
	kind   jobKind
	token  string
	boxID  int64
	faxID  int64
	from   string
	callID string
	at     time.Time
	result engine.FaxResult
}

// New returns a service. Load its cache with Reload and start it with
// Run.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Concurrent <= 0 {
		o.Concurrent = 2
	}
	if o.Zone == nil {
		o.Zone = time.UTC
	}
	if o.StaleAfter <= 0 {
		o.StaleAfter = time.Hour
	}
	if o.Conversions <= 0 {
		o.Conversions = 2
	}
	if o.ConvertWait <= 0 {
		o.ConvertWait = 30 * time.Second
	}
	s := &Service{o: o, wake: make(chan struct{}, 1), mailWake: make(chan struct{}, 1),
		printWake: make(chan struct{}, 1), printBusy: map[int64]bool{},
		converting: make(chan struct{}, o.Conversions), converters: holderTurns{busy: ErrBusy, yours: ErrBusy}}
	s.prog.init()
	s.cache.Store(&cache{settings: DefaultSettings(), boxes: map[int64]Box{}, detect: map[string]int64{}, lines: map[string]int64{}})
	s.SetMail(o.Mail)
	return s
}

func (s *Service) now() time.Time { return s.o.Now().UTC() }

// SetMail gives the service the mail service. Call it before Run.
func (s *Service) SetMail(m *mail.Service) {
	s.o.Mail = m
	if m != nil {
		m.SetAttachmentSource("fax", s.attachment)
	}
}

// PDFSupported reports whether uploaded PDFs can be drawn.
func (s *Service) PDFSupported() bool {
	if s.o.Rasterizer == nil {
		return false
	}
	if a, ok := s.o.Rasterizer.(interface{ Available() bool }); ok {
		return a.Available()
	}
	return true
}

// SetSessions gives the service what tells whether a fax runs in
// Asterisk after a restart. Call it before Run.
func (s *Service) SetSessions(c SessionChecker) { s.o.Sessions = c }

// Attach gives the service the engine that sends faxes.
func (s *Service) Attach(sender Sender) {
	if sender == nil {
		s.sender.Store(nil)
		return
	}
	s.sender.Store(&senderBox{s: sender})
	s.Wake()
}

// OnChange adds a function that runs after Changed: the link to Asterisk
// (the settings write T.38 on adapters) and core calling (a box's
// number).
func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, fn)
}

// Changed reloads the cache after a change of boxes, settings or
// detection and tells the parts that follow it.
func (s *Service) Changed(ctx context.Context) {
	if err := s.Reload(ctx); err != nil {
		logging.Logf("fax", "WARN: reload: %v", err)
	}
	s.mu.Lock()
	fns := append([]func(){}, s.changed...)
	s.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Ensure makes the boxes of people and departments that have none yet
// (EnsureBoxes) and reads the boxes again when it made one.
func (s *Service) Ensure(ctx context.Context) error {
	made, err := EnsureBoxes(ctx, s.o.DB, s.now())
	if err != nil || !made {
		return err
	}
	return s.Reload(ctx)
}

// SendWait says whether an account may send another fax from the console
// or the API now: zero when it may, else how long until the window of
// its faxes is over. Only faxes the server took count (countSend), in
// the database, so a restart or a second server process does not forget
// them (#1486).
func (s *Service) SendWait(ctx context.Context, accountID int64) (time.Duration, error) {
	now := s.now()
	var start httpx.Time
	var n int
	err := s.o.DB.QueryRow(ctx, `SELECT window_start, sends FROM fax_send_counts WHERE account_id = ?`, accountID).Scan(&start, &n)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	end := start.Time.Add(SendWindow)
	if !end.After(now) || n < s.Settings().MaxFaxesPer10Minutes {
		return 0, nil
	}
	return max(time.Second, end.Sub(now)), nil
}

// countSend counts a fax the server takes for an account in its window,
// in the transaction that stores the fax: past the setting
// max_faxes_per_10_minutes it refuses it with ErrRateLimited, and the
// fax is not stored. One statement per account row, so two requests at
// once, also of two server processes, both count.
func countSend(ctx context.Context, tx *store.Tx, accountID int64, limit int, now time.Time) error {
	cutoff := store.TimeValue(now.Add(-SendWindow))
	var n int
	err := tx.QueryRow(ctx, `INSERT INTO fax_send_counts (account_id, window_start, sends) VALUES (?, ?, 1)
		ON CONFLICT (account_id) DO UPDATE SET
			sends = CASE WHEN fax_send_counts.window_start <= ? THEN 1 ELSE fax_send_counts.sends + 1 END,
			window_start = CASE WHEN fax_send_counts.window_start <= ? THEN excluded.window_start ELSE fax_send_counts.window_start END
		RETURNING sends`, accountID, store.TimeValue(now), cutoff, cutoff).Scan(&n)
	if err != nil {
		return err
	}
	if n > limit {
		return ErrRateLimited
	}
	return nil
}

// forgetSends deletes the counts of windows that are over.
func forgetSends(ctx context.Context, q store.Querier, now time.Time) error {
	_, err := q.Exec(ctx, `DELETE FROM fax_send_counts WHERE window_start <= ?`, store.TimeValue(now.Add(-SendWindow)))
	return err
}

// convertTurn waits for a converter: one per holder (an account with all
// its sessions and tokens) and one of the server's few, so one person's
// uploads cannot take every converter (#1486). It fails with ErrBusy when
// none is free within wait (0 is ConvertWait). An empty holder takes only
// the server's turn.
func (s *Service) convertTurn(ctx context.Context, holder string, wait time.Duration) (release func(), err error) {
	if wait <= 0 {
		wait = s.o.ConvertWait
	}
	return s.converters.take(ctx, holder, s.converting, wait)
}

// convertTime is how long turning one fax's uploads into pages may take: a
// start and a time for each page a fax may have, so a long document has it
// on a slow server too.
func (s *Service) convertTime(set Settings) time.Duration {
	if s.o.ConvertTime > 0 {
		return s.o.ConvertTime
	}
	return convertStart + time.Duration(set.MaxPages)*convertPage
}

// convertStart and convertPage are the parts of convertTime.
const (
	convertStart = 2 * time.Minute
	convertPage  = 15 * time.Second
)

// Settings returns the cached settings.
func (s *Service) Settings() Settings { return s.cache.Load().settings }

// Reload reads the boxes, the settings and the detection again.
func (s *Service) Reload(ctx context.Context) error {
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return err
	}
	c := &cache{settings: set, boxes: map[int64]Box{}, detect: map[string]int64{}, lines: map[string]int64{}}
	rows, err := s.o.DB.Query(ctx, `SELECT `+boxColumns+` FROM fax_boxes b`)
	if err != nil {
		return err
	}
	for rows.Next() {
		b, err := scanBox(rows)
		if err != nil {
			rows.Close()
			return err
		}
		c.boxes[b.ID] = b
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	drows, err := s.o.DB.Query(ctx, `SELECT d.number, x.box_id FROM fax_detection x JOIN dids d ON d.id = x.did_id`)
	if err != nil {
		return err
	}
	for drows.Next() {
		var number string
		var box int64
		if err := drows.Scan(&number, &box); err != nil {
			drows.Close()
			return err
		}
		c.detect[number] = box
	}
	drows.Close()
	if err := drows.Err(); err != nil {
		return err
	}
	lrows, err := s.o.DB.Query(ctx, `SELECT trunk_id, box_id FROM fax_line_detection`)
	if err != nil {
		return err
	}
	for lrows.Next() {
		var trunk, box int64
		if err := lrows.Scan(&trunk, &box); err != nil {
			lrows.Close()
			return err
		}
		c.lines[idText(trunk)] = box
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return err
	}
	s.cache.Store(c)
	return nil
}

// Wake makes the queue look for faxes to send now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) enqueue(j job) {
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	s.mu.Unlock()
	s.Wake()
}

func (s *Service) takeJobs() []job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.jobs
	s.jobs = nil
	return out
}

// engineSettings are the settings of a fax of a box.
func (s *Service) engineSettings(set Settings, b Box) engine.FaxSettings {
	station := b.StationID
	if station == "" {
		station = b.FaxNumber
	}
	return engine.FaxSettings{
		ECM: set.ECM, MaxRate: set.MaxRateBPS, StationID: station,
		Header: b.Header, AudioOnly: !set.T38, MaxDuration: time.Hour,
	}
}

// Resolver is the engine's resolver of the destination kind "fax": the
// call is answered and the fax lands in the box.
func (s *Service) Resolver() engine.Resolver {
	return engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		id, ok := parseID(ref.ID)
		cc := s.cache.Load()
		b, found := cc.boxes[id]
		if !ok || !found {
			return nil, ErrBoxNotFound
		}
		rec := c.Record()
		from := rec.From.Number
		if from == "" {
			from = rec.From.Extension
		}
		if rec.Anonymous {
			from = ""
		}
		token := newToken()
		s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: from, callID: c.ID, at: c.Now()})
		return engine.NewFaxReceive(engine.FaxReceiveSpec{
			Box:      idText(b.ID),
			File:     s.spoolFile(token),
			Settings: s.engineSettings(cc.settings, b),
			Done: func(r engine.FaxResult) {
				s.enqueue(job{kind: jobReceived, token: token, result: r})
			},
			Progress: s.progressIn(token),
		}), nil
	})
}

// DetectNumbers lists the DIDs (E.164) that listen for fax machines
// before their calls go on.
func (s *Service) DetectNumbers() map[string]bool {
	out := map[string]bool{}
	if c := s.cache.Load(); c != nil {
		for number := range c.detect {
			out[number] = true
		}
	}
	return out
}

// Routing gives the engine the routing data of inner with fax detection
// on the DIDs and trunks that listen for fax machines.
func (s *Service) Routing(inner engine.RoutingSource) engine.RoutingSource {
	return &detectRouting{s: s, inner: inner}
}

type detectRouting struct {
	s     *Service
	inner engine.RoutingSource

	mu       sync.Mutex
	lastIn   *engine.Routing
	lastC    *cache
	lastDone *engine.Routing
}

func (d *detectRouting) Routing(ctx context.Context) (*engine.Routing, error) {
	r, err := d.inner.Routing(ctx)
	if err != nil || r == nil {
		return r, err
	}
	c := d.s.cache.Load()
	if len(c.detect) == 0 && len(c.lines) == 0 {
		return r, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lastIn == r && d.lastC == c {
		return d.lastDone, nil
	}
	out := *r
	out.DIDs = make(map[string]engine.DID, len(r.DIDs))
	for k, v := range r.DIDs {
		if box, ok := c.detect[k]; ok {
			v.FaxDetect = engine.Ref{Kind: engine.DestinationFax, ID: idText(box)}
			v.FaxDetectSeconds = c.settings.DetectSeconds
		}
		out.DIDs[k] = v
	}
	if len(c.lines) > 0 {
		out.Trunks = make(map[string]engine.Trunk, len(r.Trunks))
		for k, v := range r.Trunks {
			if box, ok := c.lines[k]; ok && lineMayUse(r, v, c.boxes[box]) {
				v.FaxDetect = engine.Ref{Kind: engine.DestinationFax, ID: idText(box)}
				v.FaxDetectSeconds = c.settings.DetectSeconds
			}
			out.Trunks[k] = v
		}
	}
	d.lastIn, d.lastC, d.lastDone = r, c, &out
	return &out, nil
}

// lineMayUse reports whether a trunk's calls may go into a box by fax
// detection. In multi-company mode the box must be of a department the
// trunk is assigned to now: one assigned when detection was set up may
// have been taken off the trunk since, and its box must not take the
// calls of the departments that remain.
func lineMayUse(r *engine.Routing, t engine.Trunk, b Box) bool {
	if b.ID == 0 {
		return false
	}
	if !r.MultiCompany {
		return true
	}
	_, ok := t.Departments[idText(b.DepartmentID)]
	return ok
}

// Run works the queue until ctx ends: received faxes, results of faxes
// sent, the faxes due to go out, and once an hour retention.
func (s *Service) Run(ctx context.Context) {
	s.running.Add(1)
	defer s.running.Done()
	s.runStart = s.now()
	s.stale.Store(true)
	go s.runProgress(ctx)
	go s.runResumed(ctx)
	if err := s.Ensure(ctx); err != nil {
		logging.Logf("fax", "WARN: making the fax boxes: %v", err)
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	minute := time.NewTicker(time.Minute)
	defer minute.Stop()
	s.sweep(ctx)
	for {
		s.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick.C:
		case <-minute.C:
			s.tryNoRoom()
			if _, err := s.bringBack(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("fax", "WARN: looking after the faxes that wait for their drive: %v", err)
			}
		case <-hourly.C:
			s.sweep(ctx)
			if err := s.Reload(ctx); err != nil {
				logging.Logf("fax", "WARN: reload: %v", err)
			}
		}
	}
}

// tryNoRoom takes in again what the disk had no room for.
func (s *Service) tryNoRoom() {
	for _, j := range s.noRoom {
		s.enqueue(j)
	}
}

// RunOnce handles the waiting jobs and starts the faxes that are due.
func (s *Service) RunOnce(ctx context.Context) {
	for _, j := range s.takeJobs() {
		var err error
		switch j.kind {
		case jobStart:
			err = s.started(ctx, j)
		case jobReceived:
			err = s.received(ctx, j)
			_, again := s.noRoom[j.token]
			if delete(s.noRoom, j.token); errors.Is(err, errNoRoom) {
				if s.noRoom == nil {
					s.noRoom = map[string]job{}
				}
				if s.noRoom[j.token] = j; again {
					err = nil // logged the first time
				}
			}
		case jobSent:
			err = s.sent(ctx, j)
		case jobPaging:
			err = s.paging(ctx, j)
		}
		if err != nil {
			logging.Logf("fax", "ERROR: %v", err)
		}
	}
	if s.stale.Load() {
		s.finishStale(ctx)
	}
	if err := s.dispatch(ctx); err != nil && ctx.Err() == nil {
		logging.Logf("fax", "ERROR: send: %v", err)
	}
}

// started writes the row of a fax being received.
func (s *Service) started(ctx context.Context, j job) error {
	b, err := GetBox(ctx, s.o.DB, j.boxID)
	if err != nil {
		return fmt.Errorf("fax for box %d: %w", j.boxID, err)
	}
	f := Fax{BoxID: b.ID, DepartmentID: b.DepartmentID, Direction: DirectionIn, Status: StatusConnecting, RemoteNumber: j.from,
		CallID: j.callID, file: j.token, MaxAttempts: 1, CreatedAt: httpx.TimeOf(j.at), StartedAt: httpx.TimeOf(j.at)}
	id, err := insertFax(ctx, s.o.DB, f)
	if err != nil {
		return err
	}
	s.linkToken(j.token, id)
	return nil
}

// paging shows a fax received whose first page began: from connecting it
// becomes receiving, on the socket and for the webhooks.
func (s *Service) paging(ctx context.Context, j job) error {
	var id int64
	if err := s.o.DB.QueryRow(ctx, `SELECT id FROM faxes WHERE file = ? AND direction = 'in'`, j.token).Scan(&id); err != nil {
		return fmt.Errorf("the fax being received into %s: %w", j.token, err)
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE faxes SET status = 'receiving' WHERE id = ? AND status = 'connecting'`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	f, err := GetFax(ctx, s.o.DB, id)
	if err != nil {
		return err
	}
	s.notify(ctx, f, EventProgress)
	return nil
}

// received turns the TIFF Asterisk wrote into the fax's PDF, records how
// the fax went and mails it.
func (s *Service) received(ctx context.Context, j job) error {
	var id int64
	err := s.o.DB.QueryRow(ctx, `SELECT id FROM faxes WHERE file = ? AND direction = 'in'`, j.token).Scan(&id)
	if err != nil {
		return fmt.Errorf("the fax of call %s: %w", j.result.CallID, err)
	}
	f, err := GetFax(ctx, s.o.DB, id)
	if err != nil {
		return err
	}
	if f.Status != StatusReceiving && f.Status != StatusConnecting {
		return nil
	}
	r := j.result
	path := s.spoolFile(j.token)
	pdf, pages, convErr := s.convertReceived(path)
	if f.Status == StatusConnecting && pages == 0 && !r.PageStarted {
		// No page began: the call only sounded like a fax, or the machines
		// never agreed. Nobody saw it, and it leaves no fax; a call the
		// detection took from ringing phones is a missed call instead.
		if _, err := s.o.DB.Exec(ctx, `DELETE FROM faxes WHERE id = ? AND status = 'connecting'`, id); err != nil {
			return err
		}
		_ = os.Remove(path)
		_ = s.removeFolder(j.token)
		s.forget(id, j.token)
		return nil
	}
	now := s.now()
	status, code := StatusReceived, errorCode(r)
	if pages == 0 {
		status = StatusFailed
		if code == "" || code == ReasonFailed {
			code = ReasonNoPages
		}
	} else if !r.Success {
		code = ReasonIncomplete
	}
	if convErr != nil && pages == 0 {
		logging.Logf("fax", "WARN: fax %d: %v", id, convErr)
		if errors.Is(convErr, document.ErrTooLarge) {
			code = "too_large"
		}
	}
	var size int64
	if pages > 0 {
		if err := s.writeFiles(ctx, j.token, map[string][]byte{pdfName: pdf}); err != nil {
			return fmt.Errorf("fax %d: %w", id, err)
		}
		size = int64(len(pdf))
	}
	detail := r.Error
	if r.Success {
		detail = ""
	}
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE faxes SET status = ?, pages = ?, pages_done = ?, rate_bps = ?, ecm = ?, t38 = ?, remote_station_id = ?,
			error = ?, detail = ?, file_bytes = ?, finished_at = ? WHERE id = ? AND status IN ('receiving', 'connecting')`,
			status, pages, pages, r.RateBPS, boolInt(r.ECM), boolInt(r.T38), r.RemoteStationID, code, detail, size, store.TimeValue(now), id); err != nil {
			return err
		}
		details := map[string]any{"box": f.BoxName, "pages": pages, "from": f.RemoteNumber, "error": code}
		if status == StatusReceived {
			if err := s.queueReceived(ctx, tx, id, f.BoxID, now); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax.received", TargetType: "fax",
				TargetID: idText(id), DepartmentID: f.DepartmentID, Details: details})
		}
		return auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax.receive_failed", TargetType: "fax",
			TargetID: idText(id), DepartmentID: f.DepartmentID, Details: details})
	})
	if err != nil {
		return err
	}
	_ = os.Remove(path)
	s.forget(id, j.token)
	f, err = GetFax(ctx, s.o.DB, id)
	if err != nil {
		return err
	}
	hook := EventReceived
	if status != StatusReceived {
		hook = EventFailed
	}
	s.notify(ctx, f, hook)
	if status == StatusReceived {
		s.WakePrints()
		if err := s.mailReceived(ctx, f, pdf); err != nil {
			logging.Logf("fax", "WARN: fax %d: mail: %v", id, err)
		}
	}
	return nil
}

// convertReceived reads the TIFF of a received fax and writes it as PDF.
// It returns the pages it could read, also when the file breaks off
// later.
func (s *Service) convertReceived(path string) ([]byte, int, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	if fi.Size() > int64(document.ReceiveLimits.MaxBytes) {
		return nil, 0, fmt.Errorf("%w: %d bytes", document.ErrTooLarge, fi.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var out bytes.Buffer
	w := document.NewPDF(&out)
	_, readErr := document.ReadTIFF(data, document.ReceiveLimits, w.AddPage)
	if w.Pages() == 0 {
		return nil, 0, readErr
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		return nil, 0, err
	}
	return out.Bytes(), w.Pages(), readErr
}

// finishStale ends faxes a previous run left sending or receiving (docs/fax.md,
// A restart while a fax runs). Their calls ran in Asterisk's dialplan, which
// a restart does not stop: a fax still running there is waited for, and its
// result comes back through Returned when it ends. One that runs no more,
// or one waited for longer than StaleAfter when Asterisk cannot be asked,
// is finished: a fax sent counts the try as interrupted and is tried again
// as its tries allow, a fax received keeps the pages that arrived.
func (s *Service) finishStale(ctx context.Context) {
	rows, err := s.o.DB.Query(ctx, `SELECT id, direction, status, file, call_id, pages, started_at FROM faxes WHERE status IN ('sending', 'receiving', 'connecting')
		AND started_at < ?`, store.TimeValue(s.runStart))
	if err != nil {
		return
	}
	type stale struct {
		id        int64
		direction string
		status    string
		file      string
		callID    string
		pages     int
		started   httpx.Time
	}
	var list []stale
	for rows.Next() {
		var x stale
		if err := rows.Scan(&x.id, &x.direction, &x.status, &x.file, &x.callID, &x.pages, &x.started); err == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	waiting := false
	var stored map[string]string
	var unread error
	if s.o.Results != nil && len(list) > 0 {
		stored, unread = s.o.Results.FaxResults(ctx)
	}
	for _, x := range list {
		file := s.spoolFile(x.file)
		if x.direction == DirectionOut {
			file = filepath.Join(s.folder(x.file), tifName)
		}
		overdue := s.now().Sub(x.started.Time) > s.o.StaleAfter
		gone := overdue
		if !gone && s.o.Sessions != nil {
			_, runs, err := s.o.Sessions.FaxState(ctx, file)
			gone = err == nil && !runs
			if runs {
				s.resume(x.id, x.direction, x.file, file, x.pages, x.status == StatusReceiving)
			}
		}
		if !gone || unread != nil && !overdue && x.direction == DirectionOut && x.callID != "" {
			// Also while Asterisk does not say how it went
			waiting = true
			continue
		}
		logging.Logf("fax", "fax %d: its call ended while the server restarted", x.id)
		result := engine.FaxResult{Status: "FAILED", Error: "INTERRUPTED"}
		if x.direction == DirectionOut && x.callID != "" {
			// Its result went with the call, and the far end may have the
			// pages: not sent again on its own, the person decides (#1497).
			// A fax whose call was never placed goes again.
			result.Error = "MAYBE_SENT"
			// Unless Asterisk kept how it went (#1554)
			if r, _, ok := parseStoredResult(stored[x.file]); ok {
				result = r
			}
		}
		if x.direction == DirectionOut {
			s.enqueue(job{kind: jobSent, faxID: x.id, result: result})
		} else {
			s.enqueue(job{kind: jobReceived, token: x.file, result: result})
		}
	}
	s.stale.Store(waiting)
}

// Returned takes the result of a fax whose call ran on in Asterisk while
// the server restarted (engine.Config.FaxReturned): file names the fax.
func (s *Service) Returned(file string, r engine.FaxResult) {
	base := filepath.Base(file)
	if token := strings.TrimSuffix(base, ".tif"); base != tifName && reToken.MatchString(token) {
		s.enqueue(job{kind: jobReceived, token: token, result: r})
		return
	}
	token := filepath.Base(filepath.Dir(file))
	if !reToken.MatchString(token) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var id int64
	if err := s.o.DB.QueryRow(ctx, `SELECT id FROM faxes WHERE file = ? AND direction = 'out'`, token).Scan(&id); err != nil {
		return
	}
	s.enqueue(job{kind: jobSent, faxID: id, result: r})
}

// sweep ends faxes in receipt that no call will finish, deletes faxes past
// retention and the forward counts of hours that are over, and removes
// files no fax names.
func (s *Service) sweep(ctx context.Context) {
	now := s.now()
	s.sweepStoredResults(ctx, now)
	stale, err := folders(ctx, s.o.DB, `SELECT file FROM faxes WHERE status IN ('receiving', 'connecting') AND started_at < ?`, store.TimeValue(now.Add(-2*time.Hour)))
	if err == nil {
		for _, token := range stale {
			if _, waits := s.noRoom[token]; waits {
				continue
			}
			s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{Status: "FAILED", Error: "INTERRUPTED"}})
		}
	}
	if err := forgetSends(ctx, s.o.DB, now); err != nil {
		logging.Logf("fax", "WARN: send counts: %v", err)
	}
	if err := forgetForwards(ctx, s.o.DB, now); err != nil {
		logging.Logf("fax", "WARN: forget forward counts: %v", err)
	}
	set := s.Settings()
	// Nothing goes for its age while the drive with the documents is away
	here, err := s.filesHere(ctx, true)
	if err != nil {
		logging.Logf("fax", "WARN: looking for the documents: %v", err)
	} else if !here {
		logging.Logf("fax", "WARN: the folder %s does not hold the documents the server expects, is its drive away? No fax is deleted for its age", filepath.Join(s.o.MediaDir, Dir))
	}
	// After a restore files without an entry stay for a while, and what is
	// from the time the database lost does not go for its age (#2801)
	gap, held, gerr := found.Held(ctx, s.o.DB, now)
	if gerr != nil {
		logging.Logf("fax", "WARN: looking for a restore: %v", gerr)
		held = true
	}
	if here && gerr == nil && set.RetentionDays > 0 {
		if n, err := s.expire(ctx, set, now, gap, held); err != nil {
			logging.Logf("fax", "WARN: retention: %v", err)
		} else if n > 0 {
			logging.Logf("fax", "deleted %d faxes older than %d days", n, set.RetentionDays)
		}
	}
	if files, n, err := s.removeOrphanBoxes(ctx); err != nil {
		logging.Logf("fax", "WARN: the boxes of deleted extensions: %v", err)
	} else if n > 0 {
		s.RemoveFolders(files)
		logging.Logf("fax", "deleted %d fax boxes of deleted extensions", n)
		if err := s.Reload(ctx); err != nil {
			logging.Logf("fax", "WARN: reload: %v", err)
		}
	}
	if err := s.Ensure(ctx); err != nil {
		logging.Logf("fax", "WARN: making the fax boxes: %v", err)
	}
	if !held {
		s.removeOrphans(ctx, now, here)
	}
	s.pruneMail(ctx)
}

// removeOrphans removes folders in the media folder and files in the
// spool that no fax names and that are older than an hour. here is false
// while the drive of the media folder is away.
func (s *Service) removeOrphans(ctx context.Context, now time.Time, here bool) {
	known := map[string]bool{}
	all, err := folders(ctx, s.o.DB, `SELECT file FROM faxes`)
	if err != nil {
		return
	}
	for _, t := range all {
		known[t] = true
	}
	var dirs []string
	if s.o.MediaDir != "" {
		if dirs = []string{s.waitingFolder("")}; here {
			dirs = append(dirs, filepath.Join(s.o.MediaDir, Dir))
		}
	}
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || !reToken.MatchString(e.Name()) || known[e.Name()] || now.Sub(info.ModTime()) < time.Hour {
				continue
			}
			_ = s.removeFolder(e.Name())
		}
	}
	if s.o.SpoolDir != "" {
		entries, _ := os.ReadDir(filepath.Join(s.o.SpoolDir, Dir))
		for _, e := range entries {
			token := strings.TrimSuffix(e.Name(), ".tif")
			info, err := e.Info()
			if err != nil || !reToken.MatchString(token) || known[token] || now.Sub(info.ModTime()) < 24*time.Hour {
				continue
			}
			_ = os.Remove(filepath.Join(s.o.SpoolDir, Dir, e.Name()))
		}
	}
}

// sweepStoredResults removes the stored results no fax took within a day,
// so nothing piles up in Asterisk's database (#1554).
func (s *Service) sweepStoredResults(ctx context.Context, now time.Time) {
	if s.o.Results == nil {
		return
	}
	stored, err := s.o.Results.FaxResults(ctx)
	if err != nil {
		return
	}
	for key, v := range stored {
		if _, at, ok := parseStoredResult(v); !ok || now.Sub(at) > resultsKeptFor {
			_ = s.o.Results.ForgetFaxResult(ctx, key)
		}
	}
}
