package sites

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// The emergency line of a site's own (docs/sbc.md, "A line of the site's own"):
// the server keeps its settings, gives them to a gateway that knows such a line,
// and hears from it how the line is and which calls went over it.

// Line is a site's own emergency line as the API answers it.
type Line struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	// HasPassword says that a password is set; nothing gives it out again.
	HasPassword bool `json:"has_password"`
	// Calls is how many calls the line takes at once.
	Calls int `json:"calls"`

	sealed string
}

// lineRow is the line as the store has it.
type lineRow struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user,omitempty"`
	Sealed  string `json:"password,omitempty"`
	Calls   int    `json:"calls"`
}

func readLine(text string) *Line {
	var r lineRow
	if text == "" || json.Unmarshal([]byte(text), &r) != nil {
		return nil
	}
	return &Line{Address: r.Address, Port: r.Port, User: r.User, HasPassword: r.Sealed != "", Calls: r.Calls, sealed: r.Sealed}
}

// Secrets seals the line's password for the store.
type Secrets interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// The refusals of a line.
var (
	ErrLineAddress     = invalid("site_line_address_invalid")
	ErrLineInvalid     = invalid("site_line_invalid")
	ErrLineNone        = &Problem{Status: http.StatusNotFound, Code: "site_line_none"}
	ErrLineGateway     = conflict("site_line_gateway")
	ErrLineTestNumber  = invalid("site_line_test_number")
	ErrLineTestRunning = conflict("site_line_test_running")
	ErrLineTestLimit   = &Problem{Status: http.StatusTooManyRequests, Code: "site_line_test_limit"}
)

// LineInput is what a request sets. A nil Password keeps the one that is saved
// for the same device and user.
type LineInput struct {
	Address  string  `json:"address"`
	Port     int     `json:"port"`
	User     string  `json:"user"`
	Password *string `json:"password"`
	Calls    int     `json:"calls"`
}

const defaultLinePort = 5060

// SaveLine sets a site's own emergency line.
func SaveLine(ctx context.Context, tx *store.Tx, secrets Secrets, s Site, in LineInput) error {
	in.Address, in.User = strings.TrimSpace(in.Address), strings.TrimSpace(in.User)
	if in.Port == 0 {
		in.Port = defaultLinePort
	}
	if in.Calls == 0 {
		in.Calls = 1
	}
	row := lineRow{Address: in.Address, Port: in.Port, User: in.User, Calls: in.Calls}
	line := sbc.EmergencyLine{Address: in.Address, Port: in.Port, User: in.User, Calls: in.Calls}
	switch {
	case in.Password != nil:
		line.Password = *in.Password
	case s.EmergencyLine != nil && s.EmergencyLine.Address == in.Address && s.EmergencyLine.Port == in.Port && s.EmergencyLine.User == in.User:
		// Not for another device: the password would go to it
		row.Sealed = s.EmergencyLine.sealed
	}
	switch line.Validate() {
	case "":
	case "address":
		return ErrLineAddress
	default:
		return ErrLineInvalid
	}
	if line.Password != "" {
		var err error
		if row.Sealed, err = secrets.Seal(line.Password); err != nil {
			return err
		}
	}
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	return saveLine(ctx, tx, s.ID, string(b))
}

// DeleteLine takes a site's own emergency line away.
func DeleteLine(ctx context.Context, tx *store.Tx, s Site) error {
	if s.EmergencyLine == nil {
		return ErrLineNone
	}
	return saveLine(ctx, tx, s.ID, "")
}

func saveLine(ctx context.Context, tx *store.Tx, id int64, text string) error {
	res, err := tx.Exec(ctx, `UPDATE sites SET emergency_line = ?, updated_at = ? WHERE id = ?`, text, store.TimeValue(time.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// The states of a site's own line in the API besides those its gateway tells.
const (
	// LineUnknown: the gateway is away, or has not said how the line is.
	LineUnknown = "unknown"
	// LineOutdated: the gateway is too old for a line.
	LineOutdated = "outdated_gateway"
)

// LineStatus is how a site's own line is.
type LineStatus struct {
	// State is sbc.LineOK, LineSilent, LineRefused, LineUnknown or LineOutdated.
	State string `json:"state"`
	// Status is the SIP status the device refused the account with, 0 for none.
	Status    int         `json:"status"`
	CheckedAt *httpx.Time `json:"checked_at"`
	// Test is the last test call since the server started, nil for none.
	Test *LineTest `json:"test"`
}

// LineTest is a test call over the line.
type LineTest struct {
	Number string     `json:"number"`
	At     httpx.Time `json:"at"`
	// Outcome is "" while the call runs, sbc.LineAnswered or sbc.LineFailed.
	Outcome string `json:"outcome"`
	// Reason says why there was no call: "busy", "no_line" or
	// "emergency_number"; Status is the SIP status the line refused it with.
	Reason string `json:"reason"`
	Status int    `json:"status"`

	id string
}

// lineConn is what a site's gateway told about its line; siteConn.mu guards it.
type lineConn struct {
	knows  bool // the gateway knows such a line
	marks  bool // its mark on a CANCEL is its own (sbc.CanGiveUp)
	state  *sbc.LineState
	pushed string // the line the gateway has
	// forgets and forgot wait for the gateway to have dropped its line (takeLine).
	forgets []byte
	forgot  chan struct{}
}

// TestsPerDay is how many test calls a site makes within 24 hours: they cost
// money, and ring somebody. The audit log counts them (ActionLineTested).
const TestsPerDay = 10

// ActionLineTested is the audit log's word for a test call.
const ActionLineTested = "site.emergency_line_tested"

// testOver is after how long a test call nobody told the end of is over.
const testOver = 2 * time.Minute

// LineStatus is how the line of a site is.
func (s *Service) LineStatus(id int64) LineStatus {
	out := LineStatus{State: LineUnknown}
	if s == nil {
		return out
	}
	s.mu.Lock()
	sc := s.live[id]
	if t := s.tests[id]; t != nil {
		c := *t
		out.Test = &c
	}
	s.mu.Unlock()
	if out.Test != nil && out.Test.Outcome == "" && s.o.Now().Sub(out.Test.At.Time) > testOver {
		out.Test.Outcome = sbc.LineFailed
	}
	if sc == nil {
		return out
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	switch {
	case sc.link == nil:
	case !sc.line.knows:
		out.State = LineOutdated
	case sc.line.state != nil:
		out.State, out.Status = sc.line.state.State, sc.line.state.Status
		out.CheckedAt = ptr(httpx.TimeOf(time.Unix(sc.line.state.At, 0)))
	}
	return out
}

// lineOf is the line as the gateway gets it, nil for none. An error says that it
// could not be read, which is not the same.
func (s *Service) lineOf(ctx context.Context, site Site) (*sbc.EmergencyLine, error) {
	l := site.EmergencyLine
	if l == nil || s.o.Secrets == nil {
		return nil, nil
	}
	out := &sbc.EmergencyLine{Address: l.Address, Port: l.Port, User: l.User, Calls: l.Calls, CallerID: site.EmergencyCallerID}
	var err error
	if l.sealed != "" {
		if out.Password, err = s.o.Secrets.Open(l.sealed); err != nil {
			return nil, fmt.Errorf("its password cannot be read, enter it again: %w", err)
		}
	}
	if out.Forms, out.Codes, out.Outside, err = calling.SiteNumbers(ctx, s.o.DB, site.Country); err != nil {
		return nil, fmt.Errorf("its emergency numbers: %w", err)
	}
	return out, nil
}

// lineChanged pushes the settings again when the line is another one than the
// gateway has, such as after a change of the outbound rules.
func (sc *siteConn) lineChanged(ctx context.Context) {
	sc.mu.Lock()
	knows, pushed := sc.link != nil && sc.line.knows, sc.line.pushed
	sc.mu.Unlock()
	if !knows {
		return
	}
	site, err := Get(ctx, sc.s.o.DB, sc.id)
	if err != nil {
		return
	}
	if line, err := sc.s.lineOf(ctx, site); err == nil && lineText(line) != pushed {
		sc.s.Push(ctx, sc.id)
	}
}

// pushedText names the line of a welcome for lineChanged; one the gateway was told
// to keep is pushed again once it can be read.
func pushedText(w sbc.Welcome) string {
	if w.KeepLine {
		return "kept"
	}
	return lineText(w.Line)
}

func lineText(l *sbc.EmergencyLine) string {
	if l == nil {
		return ""
	}
	b, _ := json.Marshal(l)
	return string(b)
}

// Forget is for a site that was deleted or whose gateway was forgotten: a connected
// gateway drops the emergency line with its password, and then the tunnel ends. One
// that is away drops it when it asks for the site again and the server does not know
// it (sbc.ReasonUnknownGateway).
func (s *Service) Forget(site Site) {
	s.takeLine(site)
	s.Drop(site.ID)
}

// takeLine has the gateway drop its line and returns once it did, at the latest
// after forgetLimit: what is written into a tunnel that ends at once is lost.
func (s *Service) takeLine(site Site) {
	s.mu.Lock()
	sc := s.live[site.ID]
	s.mu.Unlock()
	if sc == nil {
		return
	}
	token, forgot := []byte(sbc.NewSecret()[:32]), make(chan struct{})
	sc.mu.Lock()
	l, knows := sc.link, sc.line.knows
	sc.line.forgets, sc.line.forgot = token, forgot
	sc.mu.Unlock()
	if l == nil || !knows {
		return
	}
	site.EmergencyLine = nil
	go func() {
		// The answer to the ping says that the settings before it were saved
		if l.WriteFrame(jsonFrame(sbc.FrameConfig, s.welcome(sc.ctx, site, knows))) == nil {
			_ = l.WriteFrame(sbc.Frame{Type: sbc.FramePing, Body: token})
		}
	}()
	select {
	case <-forgot:
	case <-l.Done():
	case <-time.After(forgetLimit):
	}
}

// forgetLimit is how long a site that goes waits for its gateway.
const forgetLimit = 2 * time.Second

func (sc *siteConn) lineForgotten(token []byte) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.line.forgot != nil && bytes.Equal(token, sc.line.forgets) {
		close(sc.line.forgot)
		sc.line.forgot = nil
	}
}

// CheckLineTest reports whether a site may make a test call to a number now, and
// gives the number back as it is dialled. The route writes the audit entry, which
// counts the calls, in the same transaction, and only then starts the call.
func (s *Service) CheckLineTest(ctx context.Context, q store.Querier, site Site, number string) (string, error) {
	if site.EmergencyLine == nil {
		return "", ErrLineNone
	}
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return "", err
	}
	forms, codes, outside, err := calling.SiteNumbers(ctx, q, site.Country)
	if err != nil {
		return "", err
	}
	number = strings.NewReplacer(" ", "", "-", "", "/", "", "(", "", ")", "").Replace(number)
	if !testNumber(number) || numbering.EmergencyAnywhere(number) {
		return "", ErrLineTestNumber
	}
	if _, emergency := plan.Emergency(number); emergency {
		return "", ErrLineTestNumber
	}
	if _, emergency := numbering.EmergencyReadingFrom(forms, codes, outside)(number); emergency {
		return "", ErrLineTestNumber
	}
	if _, err := s.testable(site.ID); err != nil {
		return "", err
	}
	var made int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ? AND target_id = ? AND at > ?`,
		ActionLineTested, itoa(site.ID), store.TimeValue(s.o.Now().Add(-24*time.Hour))).Scan(&made); err != nil {
		return "", err
	}
	if made >= TestsPerDay {
		return "", ErrLineTestLimit
	}
	return number, nil
}

// testable is the tunnel a test call can be asked for over.
func (s *Service) testable(id int64) (sbc.Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.testLink(id)
}

// testLink is testable with s.mu held.
func (s *Service) testLink(id int64) (sbc.Link, error) {
	sc := s.live[id]
	if sc == nil {
		return nil, ErrLineGateway
	}
	sc.mu.Lock()
	l, knows := sc.link, sc.line.knows
	sc.mu.Unlock()
	if l == nil || !knows {
		return nil, ErrLineGateway
	}
	if t := s.tests[id]; t != nil && t.Outcome == "" && s.o.Now().Sub(t.At.Time) <= testOver {
		return nil, ErrLineTestRunning
	}
	return l, nil
}

// StartLineTest has a site's gateway call a number CheckLineTest allowed over its
// line.
func (s *Service) StartLineTest(id int64, number string) error {
	t := &LineTest{Number: number, At: httpx.TimeOf(s.o.Now()), id: sbc.NewSecret()[:16]}
	s.mu.Lock()
	l, err := s.testLink(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if s.tests == nil {
		s.tests = map[int64]*LineTest{}
	}
	s.tests[id] = t
	s.mu.Unlock()
	if err := l.WriteFrame(jsonFrame(sbc.FrameLine, sbc.LineMessage{Test: &sbc.LineTest{ID: t.id, Number: number}})); err != nil {
		s.mu.Lock()
		delete(s.tests, id)
		s.mu.Unlock()
		return ErrLineGateway
	}
	return nil
}

// testNumber takes a number as a phone dials it: digits, with a + in front.
func testNumber(n string) bool {
	d := strings.TrimPrefix(n, "+")
	return len(d) >= 3 && len(d) <= 20 && strings.Trim(d, "0123456789") == ""
}

// fromLine takes what a gateway says about its line.
func (sc *siteConn) fromLine(body []byte) {
	var m sbc.LineMessage
	if json.Unmarshal(body, &m) != nil {
		return
	}
	switch {
	case m.State != nil:
		if slices.Contains([]string{sbc.LineOK, sbc.LineSilent, sbc.LineRefused}, m.State.State) {
			sc.mu.Lock()
			sc.line.state = m.State
			sc.mu.Unlock()
		}
	case m.Test != nil:
		sc.s.mu.Lock()
		if t := sc.s.tests[sc.id]; t != nil && t.id == m.Test.ID && t.Outcome == "" {
			if t.Outcome = sbc.LineFailed; m.Test.Outcome == sbc.LineAnswered {
				t.Outcome = sbc.LineAnswered
			}
			t.Reason, t.Status = clip(m.Test.Reason), m.Test.Status
		}
		sc.s.mu.Unlock()
	case m.Call != nil:
		if sc.s.o.LineCalled == nil {
			return
		}
		sc.report(clean(*m.Call))
	}
}

const (
	// reportsAtOnce is how many calls over its line a site's gateway may tell at
	// once, more than twice what it keeps while the server is away. Further ones are
	// written down one every reportEvery. None is dropped for that.
	reportsAtOnce = 500
	reportEvery   = 10 * time.Second
	// reportsWait is how many wait for their turn here. The gateway keeps each until
	// it is written down, and tells it again over its next tunnel.
	reportsWait = 1000
)

// reportShare is what a site may still tell at once, as of a time.
type reportShare struct {
	left int
	at   time.Time
}

// report has a call written down in its turn. One that waits already is not taken
// twice, as when the gateway tells it again over a new tunnel.
func (sc *siteConn) report(call sbc.LineCall) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.reports == nil {
		sc.reports, sc.waits = make(chan sbc.LineCall, reportsWait), map[string]bool{}
		go sc.writeReports(sc.reports)
	}
	if sc.waits[call.ID] {
		return
	}
	select {
	case sc.reports <- call:
		sc.waits[call.ID] = true
	default:
	}
}

// writeReports writes the calls a gateway tells down, one after the other.
func (sc *siteConn) writeReports(in <-chan sbc.LineCall) {
	var warned time.Time
	for {
		var call sbc.LineCall
		select {
		case <-sc.ctx.Done():
			return
		case call = <-in:
		}
		for wait := sc.s.reportWait(sc.id, time.Now()); wait > 0; wait = sc.s.reportWait(sc.id, time.Now()) {
			if time.Since(warned) > time.Hour {
				warned = time.Now()
				log.Printf("WARN: sites: the gateway of %q told of more than %d emergency calls at once; further ones are written down one every %s", sc.name, reportsAtOnce, reportEvery)
			}
			select {
			case <-sc.ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		err := sc.s.o.LineCalled(sc.ctx, sc.id, call)
		sc.mu.Lock()
		delete(sc.waits, call.ID)
		l := sc.link
		sc.mu.Unlock()
		switch {
		case err == nil && l != nil:
			_ = l.WriteFrame(jsonFrame(sbc.FrameLine, sbc.LineMessage{Noted: call.ID}))
		case err != nil && sc.ctx.Err() == nil:
			// The gateway tells it again until the server says it is written down
			log.Printf("ERROR: sites: write down an emergency call over the line of %q: %v", sc.name, err)
		}
	}
}

// reportWait is how long a site's next report waits, 0 for not at all, which takes
// one of its share.
func (s *Service) reportWait(id int64, now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reports == nil {
		s.reports = map[int64]*reportShare{}
	}
	r := s.reports[id]
	if r == nil {
		r = &reportShare{left: reportsAtOnce, at: now}
		s.reports[id] = r
	}
	if n := int(now.Sub(r.at) / reportEvery); n > 0 {
		r.left, r.at = min(r.left+n, reportsAtOnce), r.at.Add(time.Duration(n)*reportEvery)
	}
	if r.left == 0 {
		return r.at.Add(reportEvery).Sub(now)
	}
	if r.left == reportsAtOnce {
		r.at = now // nothing to win back until now
	}
	r.left--
	return 0
}

// clean cuts what a gateway says about a call to what such a call can have.
func clean(c sbc.LineCall) sbc.LineCall {
	c.Number = strings.Map(func(r rune) rune {
		if strings.ContainsRune("+*#0123456789", r) {
			return r
		}
		return -1
	}, c.Number)
	c.Number = c.Number[:min(len(c.Number), 32)]
	c.User = clip(c.User)
	if a, err := netip.ParseAddr(c.LANAddress); err == nil {
		c.LANAddress = a.String()
	} else {
		c.LANAddress = ""
	}
	return c
}
