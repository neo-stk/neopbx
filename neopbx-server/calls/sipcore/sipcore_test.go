//go:build calls

// Package sipcore proves the apps' native SIP engine
// (apps/mobile/packages/sip_core) against NeoPBX's Asterisk as an ordinary
// SIP account: registration over UDP and over TLS with SDES-SRTP, calls
// out and in with the audio checked by frequency both ways, hold, DTMF
// both ways, blind and attended transfer, a local conference, the busy
// lamp and the message lamp. The engine runs as its command line tool,
// sipcore-cli, in the sandbox's test container; phones of the farm are the
// other ends.
//
// NEOPBX_SIPCORE_DIR names the folder with sipcore-cli and libsipcore,
// built for Debian with TEST_AUDIO_ONLY=1 (native/build.sh). Without it
// the tests skip.
package sipcore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

const envDir = "NEOPBX_SIPCORE_DIR"

func TestMain(m *testing.M) {
	dir := os.Getenv(envDir)
	if dir == "" {
		fmt.Println("sipcore: " + envDir + " is not set, skipping")
		os.Exit(0)
	}
	os.Exit(sandbox.MainWith(m, sandbox.Options{ReadOnly: []string{dir}}))
}

// spikeTone is what the engine plays: a table tone no farm phone of these
// tests has (the farm hands out its tones in order from the first).
const spikeTone = 2500

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// event is one line of the engine's output.
type event map[string]any

func (e event) str(k string) string { s, _ := e[k].(string); return s }

// sipcore drives one sipcore-cli process.
type sipcore struct {
	t      *testing.T
	in     io.WriteCloser
	mu     sync.Mutex
	events []event
	notify chan struct{}
	stdout bytes.Buffer
	stderr bytes.Buffer
}

// startEngine runs sipcore-cli with the test audio driver; args are its
// options, such as --ca.
func startEngine(t *testing.T, args ...string) *sipcore {
	t.Helper()
	bin := filepath.Join(os.Getenv(envDir), "sipcore-cli")
	cmd := exec.Command(bin, args...)
	s := &sipcore{t: t, notify: make(chan struct{})}
	var err error
	s.in, err = cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	cmd.Stderr = &lockedWriter{w: &s.stderr, mu: &s.mu}
	must(t, cmd.Start())
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "{") {
				s.mu.Lock()
				s.stdout.WriteString(line + "\n")
				s.mu.Unlock()
				continue
			}
			var e event
			if json.Unmarshal([]byte(line), &e) != nil {
				continue
			}
			s.mu.Lock()
			s.events = append(s.events, e)
			close(s.notify)
			s.notify = make(chan struct{})
			s.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_, _ = io.WriteString(s.in, "quit\n")
		_ = s.in.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		if t.Failed() {
			s.mu.Lock()
			t.Logf("sipcore events:\n%s", s.dump())
			t.Logf("sipcore non-JSON output:\n%s", s.stdout.String())
			t.Logf("sipcore log:\n%s", s.stderr.String())
			s.mu.Unlock()
		}
	})
	// A program that cannot start (a library missing in the container)
	// fails the test with its output instead of hanging it.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.waitFrom(ctx, 0, "start", func(e event) bool { return e.str("type") == "started" }); err != nil {
		t.Fatal(err)
	}
	return s
}

type lockedWriter struct {
	w  io.Writer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (s *sipcore) dump() string {
	var b strings.Builder
	for _, e := range s.events {
		j, _ := json.Marshal(e)
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.String()
}

// mark is where the next wait starts looking.
func (s *sipcore) mark() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func (s *sipcore) send(cmd string) {
	s.t.Helper()
	if _, err := io.WriteString(s.in, cmd+"\n"); err != nil {
		s.t.Fatalf("send %q: %v", cmd, err)
	}
}

// waitFrom waits for the first event at or after index from that matches.
func (s *sipcore) waitFrom(ctx context.Context, from int, what string, match func(event) bool) (event, error) {
	for {
		s.mu.Lock()
		for i := from; i < len(s.events); i++ {
			if match(s.events[i]) {
				e := s.events[i]
				s.mu.Unlock()
				return e, nil
			}
		}
		from = len(s.events)
		ch := s.notify
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, fmt.Errorf("sipcore: %s: %w", what, ctx.Err())
		}
	}
}

// do sends a command and waits for an event of its result.
func (s *sipcore) do(ctx context.Context, cmd, what string, match func(event) bool) event {
	s.t.Helper()
	m := s.mark()
	s.send(cmd)
	name, _, _ := strings.Cut(cmd, " ")
	e, err := s.waitFrom(ctx, m, what, func(e event) bool {
		if e.str("type") == "error" && e.str("command") == name {
			return true
		}
		return match(e)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	if e.str("type") == "error" {
		s.t.Fatalf("sipcore: %s: %v", cmd, e)
	}
	return e
}

// ok sends a command and waits for its result.
func (s *sipcore) ok(ctx context.Context, cmd string) event {
	s.t.Helper()
	name, _, _ := strings.Cut(cmd, " ")
	return s.do(ctx, cmd, name, func(e event) bool { return e.str("type") == "ok" && e.str("command") == name })
}

func isType(typ string) func(event) bool {
	return func(e event) bool { return e.str("type") == typ }
}

func callEvent(typ, call string) func(event) bool {
	return func(e event) bool { return e.str("type") == typ && (call == "" || e.str("call") == call) }
}

// waitCallEvent waits for a call event from mark m on.
func (s *sipcore) waitCall(ctx context.Context, m int, typ, call string) event {
	s.t.Helper()
	e, err := s.waitFrom(ctx, m, typ, callEvent(typ, call))
	if err != nil {
		s.t.Fatal(err)
	}
	return e
}

// player is one open audio player in the engine's "hears" report.
type player struct {
	Blocks int                `json:"blocks"`
	AgeMS  int                `json:"age_ms"`
	MaxDB  float64            `json:"max_dbfs"`
	Tones  map[string]float64 `json:"tones"`
	Max    map[string]float64 `json:"max"`
}

func (p player) hears(hz int, only bool) bool {
	if p.Blocks < 8 || p.AgeMS > 100 {
		return false
	}
	k := strconv.Itoa(hz)
	if !only {
		return p.Tones[k] >= 0.25
	}
	if p.Tones[k] < 0.8 {
		return false
	}
	for tone, share := range p.Max {
		if tone != k && share > 0.05 {
			return false
		}
	}
	return true
}

func (p player) silent() bool { return p.Blocks >= 8 && p.AgeMS <= 100 && p.MaxDB < -47 }

// listen asks the engine what it hears until cond holds for one of its
// players, the way the farm's Hears checks wait.
func (s *sipcore) listen(ctx context.Context, what string, cond func(player) bool) error {
	var last string
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		m := s.mark()
		s.send("hears")
		e, err := s.waitFrom(ctx, m, "hears", isType("hears"))
		if err != nil {
			return fmt.Errorf("sipcore did not hear %s: %w; last report %s", what, err, last)
		}
		raw, _ := json.Marshal(e["players"])
		last = string(raw)
		var ps []player
		_ = json.Unmarshal(raw, &ps)
		for _, p := range ps {
			if cond(p) {
				return nil
			}
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return fmt.Errorf("sipcore did not hear %s: %w; last report %s", what, ctx.Err(), last)
		}
	}
}

func (s *sipcore) hearsOnly(ctx context.Context, hz float64) error {
	return s.listen(ctx, fmt.Sprintf("only %.0f Hz", hz), func(p player) bool { return p.hears(int(hz), true) })
}

func (s *sipcore) hears(ctx context.Context, hz float64) error {
	return s.listen(ctx, fmt.Sprintf("%.0f Hz", hz), func(p player) bool { return p.hears(int(hz), false) })
}

// callInfo is the engine's view of one call ("calls").
func (s *sipcore) callInfo(ctx context.Context, call string) event {
	s.t.Helper()
	e := s.do(ctx, "calls", "calls", isType("calls"))
	list, _ := e["calls"].([]any)
	for _, c := range list {
		if m, ok := c.(map[string]any); ok && m["call"] == call {
			return event(m)
		}
	}
	s.t.Fatalf("sipcore has no call %s: %v", call, e)
	return nil
}

// register adds an account and waits until the registrar took it.
func (s *sipcore) register(ctx context.Context, id, line string) {
	s.t.Helper()
	m := s.mark()
	s.send("account " + id + " " + line)
	e, err := s.waitFrom(ctx, m, "registration", func(e event) bool {
		typ := e.str("type")
		return typ == "error" || (e.str("account") == id && (typ == "registered" || typ == "register_failed"))
	})
	if err != nil {
		s.t.Fatal(err)
	}
	if e.str("type") != "registered" {
		s.t.Fatalf("registration of %s: %v", id, e)
	}
}

// office: the engine is extension 201's only device; bob and carol are
// phones of the farm.
func office(engineDevice calls.Device) []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{engineDevice}},
		{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1"}}},
	}
}

// withCodecs lets the engine's endpoint take Opus and G.722 besides G.711.
func withCodecs(device string, codecs ...string) func(*calls.PBX, *astconf.Config) error {
	return func(_ *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == device {
				cfg.Devices[i].Codecs = codecs
				return nil
			}
		}
		return fmt.Errorf("no device %s", device)
	}
}

// Over UDP with Opus: registration, a call out and one in with the audio
// checked both ways, hold, DTMF both ways, the busy lamp, the message lamp
// and a blind transfer.
func TestEngineOverUDP(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: office(calls.Device{ID: "s1", Offline: true, Mailbox: true}),
		Presence:   true,
		Configure:  withCodecs("s1", "opus", "g722", "ulaw", "alaw"),
	})
	ctx := pbx.Context()
	for _, n := range []string{"201", "202", "203"} {
		must(t, presence.PushStatus(ctx, pbx.ARI(), n, presence.Status{State: presence.StatusAvailable}))
	}
	ast := pbx.Asterisk.IP
	b1, c1 := pbx.Phone("b1"), pbx.Phone("c1")

	s := startEngine(t)
	s.ok(ctx, fmt.Sprintf("tone %d", spikeTone))
	s.register(ctx, "s1", fmt.Sprintf("aor=sip:dev-s1@%s password=%s register=300 mwi=1 codecs=opus,G722,PCMU,PCMA",
		ast, pbx.DevicePassword("s1")))
	must(t, pbx.WaitOnline(ctx, "s1"))

	// The busy lamp of 202: idle first.
	m := s.mark()
	s.send("blf s1 sip:202@" + ast)
	idle, err := s.waitFrom(ctx, m, "busy lamp", func(e event) bool {
		return e.str("type") == "dialog" && strings.Contains(e.str("text"), "dialog-info")
	})
	must(t, err)
	if strings.Contains(idle.str("text"), "confirmed") {
		t.Errorf("the lamp of an idle extension: %s", idle.str("text"))
	}

	// A call out to bob.
	m = s.mark()
	dial := s.ok(ctx, "dial s1 sip:202@"+ast)
	call := dial.str("call")
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	s.waitCall(ctx, m, "call_ringing", call)
	must(t, in.Answer(ctx))
	s.waitCall(ctx, m, "call_established", call)
	must(t, in.HearsOnly(ctx, spikeTone))
	must(t, s.hearsOnly(ctx, b1.Tone()))
	if c := s.callInfo(ctx, call); c.str("codec") != "opus" {
		t.Errorf("the call used %q, want Opus", c.str("codec"))
	}
	// The lamp shows bob in a call.
	if _, err := s.waitFrom(ctx, m, "busy lamp in a call", func(e event) bool {
		return e.str("type") == "dialog" && strings.Contains(e.str("text"), "confirmed")
	}); err != nil {
		t.Fatal(err)
	}

	ctx = pbx.Context()
	// Hold: Asterisk plays bob music on hold, not the engine; then back.
	s.ok(ctx, "hold "+call)
	must(t, in.HearsOtherAudio(ctx))
	s.ok(ctx, "resume "+call)
	must(t, in.HearsOnly(ctx, spikeTone))
	must(t, s.hearsOnly(ctx, b1.Tone()))

	// DTMF both ways, RFC 4733.
	s.do(ctx, "dtmf "+call+" 123#", "dtmf sent", isType("dtmf_sent"))
	must(t, in.WaitDTMF(ctx, "123#"))
	m = s.mark()
	must(t, in.SendDTMF(ctx, "47"))
	var keys string
	_, err = s.waitFrom(ctx, m, "keys 47", func(e event) bool {
		if e.str("type") == "call_dtmf" {
			v, _ := e["value"].(float64)
			keys += string(rune(int(v)))
		}
		return keys == "47"
	})
	must(t, err)

	// Bob holds: Asterisk plays the engine music on hold instead of bob.
	must(t, in.Hold(ctx))
	must(t, s.listen(ctx, "music on hold instead of bob", func(p player) bool {
		return p.Blocks >= 8 && p.AgeMS <= 100 && p.MaxDB > -40 && p.Max[strconv.Itoa(int(b1.Tone()))] < 0.05
	}))
	must(t, in.Resume(ctx))
	must(t, s.hearsOnly(ctx, b1.Tone()))

	ctx = pbx.Context()
	// Blind transfer of bob to carol.
	m = s.mark()
	s.send("transfer " + call + " sip:203@" + ast)
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	must(t, target.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	s.waitCall(ctx, m, "call_closed", call)
	must(t, target.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("the transferred call: %s", rec.Outcome)
	}

	ctx = pbx.Context()
	// A call in from carol, which carol ends.
	m = s.mark()
	out, err := c1.Dial(ctx, "201")
	must(t, err)
	inc := s.waitCall(ctx, m, "call_incoming", "")
	call = inc.str("call")
	must(t, out.WaitRinging(ctx))
	s.do(ctx, "answer "+call, "answered", callEvent("call_established", call))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, spikeTone))
	must(t, s.hearsOnly(ctx, c1.Tone()))
	must(t, out.Hangup(ctx))
	s.waitCall(ctx, m, "call_closed", call)
	if _, err := pbx.WaitEnded(ctx, "c2"); err != nil {
		t.Fatal(err)
	}

	ctx = pbx.Context()
	// The message lamp.
	m = s.mark()
	must(t, pbx.ARI().SetMailbox(ctx, presence.Mailbox("201"), asterisk.MailboxState{New: 2, Old: 1}))
	if _, err := s.waitFrom(ctx, m, "message lamp", func(e event) bool {
		return e.str("type") == "message_waiting" && strings.Contains(e.str("text"), "Messages-Waiting: yes") &&
			e["value"] == 2.0 && e["value2"] == 1.0
	}); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

// Over TLS with SDES-SRTP and G.722: a call out and one in with the audio
// checked both ways, an attended transfer and a local conference of three.
func TestEngineOverTLSWithSRTP(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: office(calls.Device{ID: "s2", Offline: true, SRTP: true, Mailbox: true}),
		Configure:  withCodecs("s2", "g722", "ulaw", "alaw"),
	})
	ctx := pbx.Context()
	ast := pbx.Asterisk.IP
	b1, c1 := pbx.Phone("b1"), pbx.Phone("c1")
	ca := filepath.Join(t.TempDir(), "ca.pem")
	must(t, os.WriteFile(ca, pbx.TLSCertificate(), 0o600))

	s := startEngine(t, "--ca", ca)
	s.ok(ctx, fmt.Sprintf("tone %d", spikeTone))
	s.ok(ctx, "trace on")
	// Every request goes to the outbound proxy over TLS, also the message
	// lamp's SUBSCRIBE.
	s.register(ctx, "s2", fmt.Sprintf("aor=sip:dev-s2@%s transport=tls password=%s register=300 mwi=1 media=sdes "+
		"outbound=sip:%s:5061;transport=tls codecs=G722,PCMU,PCMA",
		ast, pbx.DevicePassword("s2"), ast))
	must(t, pbx.WaitOnline(ctx, "s2"))
	m := s.mark()
	must(t, pbx.ARI().SetMailbox(ctx, presence.Mailbox("201"), asterisk.MailboxState{New: 1}))
	if _, err := s.waitFrom(ctx, m, "message lamp", func(e event) bool {
		return e.str("type") == "message_waiting" && strings.Contains(e.str("text"), "Messages-Waiting: yes")
	}); err != nil {
		t.Fatal(err)
	}

	// A call in from bob.
	m = s.mark()
	out, err := b1.Dial(ctx, "201")
	must(t, err)
	call := s.waitCall(ctx, m, "call_incoming", "").str("call")
	s.do(ctx, "answer "+call, "answered", callEvent("call_established", call))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, spikeTone))
	must(t, s.hearsOnly(ctx, b1.Tone()))
	if info := s.callInfo(ctx, call); info["secure"] != true {
		t.Errorf("the call: %v, want SRTP", info)
	}

	ctx = pbx.Context()
	// Attended transfer: bob waits on hold, the engine asks carol first,
	// then connects bob and carol.
	s.ok(ctx, "hold "+call)
	must(t, out.HearsOtherAudio(ctx))
	m = s.mark()
	consult := s.ok(ctx, "dial s2 sip:203@"+ast).str("call")
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	s.waitCall(ctx, m, "call_established", consult)
	must(t, target.HearsOnly(ctx, spikeTone))
	must(t, s.hearsOnly(ctx, c1.Tone()))
	// A call the engine places takes its first codec, G.722.
	if info := s.callInfo(ctx, consult); info.str("codec") != "G722" || info["secure"] != true {
		t.Errorf("the consultation call: %v, want G.722 over SRTP", info)
	}
	s.send("attended " + call + " " + consult)
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, target.HearsOnly(ctx, b1.Tone()))
	s.waitCall(ctx, m, "call_closed", call)
	s.waitCall(ctx, m, "call_closed", consult)
	must(t, out.Hangup(ctx))
	must(t, target.WaitEnded(ctx))

	ctx = pbx.Context()
	// A conference of three: carol calls, bob is called, the engine mixes.
	m = s.mark()
	out, err = c1.Dial(ctx, "201")
	must(t, err)
	first := s.waitCall(ctx, m, "call_incoming", "").str("call")
	s.do(ctx, "answer "+first, "answered", callEvent("call_established", first))
	s.ok(ctx, "hold "+first)
	second := s.ok(ctx, "dial s2 sip:202@"+ast).str("call")
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	s.waitCall(ctx, m, "call_established", second)
	s.ok(ctx, "conference on")
	must(t, out.Hears(ctx, spikeTone))
	must(t, out.Hears(ctx, b1.Tone()))
	must(t, in.Hears(ctx, spikeTone))
	must(t, in.Hears(ctx, c1.Tone()))
	must(t, s.hears(ctx, b1.Tone()))
	must(t, s.hears(ctx, c1.Tone()))
	s.send("hangup " + first)
	s.send("hangup " + second)
	must(t, out.WaitEnded(ctx))
	must(t, in.WaitEnded(ctx))

	s.mu.Lock()
	log := s.stderr.String()
	traceOnOutput := strings.Contains(s.stdout.String(), "SIP/2.0/")
	s.mu.Unlock()
	if traceOnOutput {
		t.Error("the engine wrote a SIP trace among the CLI's JSON replies")
	}
	// The attended transfer named carol's number in Refer-To, as baresip
	// does by itself, and the server joined the calls all the same (#1091).
	for _, want := range []string{"SIP/2.0/TLS", "RTP/SAVP", "a=crypto:", "Refer-To: <sip:203@"} {
		if !strings.Contains(log, want) {
			t.Errorf("the engine's SIP trace lacks %q", want)
		}
	}
	pbx.AssertIdle(ctx)
}
