package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func TestAlwaysRuleRecordsTheCallInStereo(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 10 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !h.ast.Did("snoop npr-") {
		t.Fatalf("no snoop channels for a stereo recording: %v", h.ast.Actions())
	}
	if n := h.ast.Count("record npr-"); n != 2 {
		t.Fatalf("%d recordings started, want one per party: %v", n, h.ast.Actions())
	}
	h.advance(10 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 {
		t.Fatalf("%d recordings", len(rows))
	}
	r := rows[0]
	if r.State != StateReady || r.Channels != 2 || !r.Stereo || r.Reason != ReasonRule {
		t.Fatalf("recording: %+v", r)
	}
	if len(r.ExtensionIDs) != 2 {
		t.Errorf("parties %v", r.ExtensionIDs)
	}
	info, pcm := h.file(r)
	if info.Channels != 2 || info.Rate != 8000 {
		t.Fatalf("file: %+v", info)
	}
	if d := len(pcm) / 2; d < 8*8000 || d > 10*8000 {
		t.Errorf("the file is %d samples long, the call talked about 9 seconds", d)
	}
	segs := h.segments("c1", "recording")
	if len(segs) != 1 || segs[0].RecordingID != r.ID || segs[0].EndedAt.IsZero() {
		t.Errorf("journal segments: %+v", segs)
	}
	if len(h.ast.Stored()) != 0 {
		t.Errorf("Asterisk keeps the tracks: %v", h.ast.Stored())
	}
	h.assertClean()
}

func TestStereoOffRecordsTheBridgeMixed(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
	a1.Dial("202")
	h.advance(10 * time.Second)
	if h.ast.Did("snoop") {
		t.Error("snooped although stereo is off")
	}
	if !h.ast.Did("record npr-") || !h.ast.Did("record npr-") {
		t.Fatalf("no recording: %v", h.ast.Actions())
	}
	rows := h.recordings()
	if len(rows) != 1 || rows[0].Channels != 1 || rows[0].Stereo {
		t.Fatalf("recordings: %+v", rows)
	}
	h.assertClean()
}

func TestNeverAndNoRuleRecordNothing(t *testing.T) {
	for _, rules := range [][]Rule{nil, {serverRule(ModeNever)}, {serverRule(ModeAlways, func(r *Rule) { r.Direction = DirectionExternal })}} {
		h := newHarness(t, rules)
		a := h.ext("1", "201", "10")
		b := h.ext("2", "202", "10")
		a1 := h.phone(a, "a1", fake.Behaviour{})
		h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
		a1.Dial("202")
		h.advance(10 * time.Second)
		if h.ast.Did("record") || len(h.recordings()) != 0 {
			t.Errorf("rules %+v recorded an internal call", rules)
		}
		h.assertClean()
	}
}

func TestAnnouncementPlaysBeforeTheRecordingStarts(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice })})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 20 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !h.ast.Did("play c1-p") {
		t.Fatalf("no announcement: %v", h.ast.Actions())
	}
	if h.ast.Did("record") || h.ast.Did("snoop") {
		t.Fatal("the recording started before the announcement ended")
	}
	h.advance(4 * time.Second) // the fake's playback lasts 4 seconds
	if !h.ast.Did("snoop") {
		t.Fatalf("no recording after the announcement: %v", h.ast.Actions())
	}
	acts := h.ast.Actions()
	playAt, snoopAt := -1, -1
	for i, a := range acts {
		if playAt < 0 && len(a) > 4 && a[:4] == "play" {
			playAt = i
		}
		if snoopAt < 0 && len(a) > 5 && a[:5] == "snoop" {
			snoopAt = i
		}
	}
	if playAt > snoopAt {
		t.Errorf("order: %v", acts)
	}
	h.advance(20 * time.Second)
	h.assertClean()
}

func TestObjectionKeyKeepsTheCallUnrecorded(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNoticeKey; r.ObjectionKey = "5" })})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 20 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	a1.SendDTMF("5")
	h.advance(25 * time.Second)
	if h.ast.Did("record") || h.ast.Did("snoop") {
		t.Fatalf("recorded after the objection: %v", h.ast.Actions())
	}
	if !h.ast.Did("stop-playback") {
		t.Error("the notice went on after the objection")
	}
	segs := h.segments("c1", "recording")
	if len(segs) != 1 || segs[0].Result != "objected" || segs[0].ExtensionID != "1" {
		t.Errorf("segments: %+v", segs)
	}
	h.assertClean()
}

func TestPausedSpanHoldsNoAudio(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeOnDemand)}, func(s *Settings) { s.Stereo = false })
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 30 * time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if h.ast.Did("record") {
		t.Fatal("an on-demand rule recorded on its own")
	}
	a1.SendDTMF("*1") // start: plays "recording.started" first
	h.advance(5 * time.Second)
	if !h.ast.Did("record npr-") {
		t.Fatalf("*1 did not start the recording: %v", h.ast.Actions())
	}
	h.advance(3 * time.Second)
	a1.SendDTMF("*2") // pause for the card number
	h.advance(5 * time.Second)
	a1.SendDTMF("*2") // resume
	h.advance(3 * time.Second)
	a1.SendDTMF("*1") // stop
	h.advance(25 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].Reason != ReasonOnDemand || rows[0].StartedByExtensionID != "1" {
		t.Fatalf("recordings: %+v", rows)
	}
	r := rows[0]
	if len(r.Pauses) != 1 || r.PausedMS != 5000 {
		t.Fatalf("pauses %+v, paused %d ms", r.Pauses, r.PausedMS)
	}
	_, pcm := h.file(r)
	at := func(ms int64) int { return int(ms * 8) }
	p := r.Pauses[0]
	if !loud(pcm[:at(p.FromMS)]) {
		t.Error("no audio before the pause")
	}
	if loud(pcm[at(p.FromMS)+80 : at(p.ToMS)-80]) {
		t.Error("the paused span holds audio")
	}
	if !loud(pcm[at(p.ToMS):]) {
		t.Error("no audio after the pause")
	}
	paused := h.segments("c1", "recording_paused")
	if len(paused) != 1 || paused[0].RecordingID != r.ID || paused[0].Result != "resumed" {
		t.Errorf("paused segments: %+v", paused)
	}
	h.assertClean()
}

func TestStorageFullSkipsTheRecordingAndNotTheCall(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.QuotaBytes = 1 })
	if _, err := h.db.Exec(context.Background(), `INSERT INTO recordings (id, call_id, reason, started_at, state, size_bytes, created_at)
		VALUES ('00000000000000aa', 'old', 'rule', '2026-12-01T00:00:00.000Z', 'ready', 10, '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	st := h.svc.CheckStorage(context.Background())
	if !st.Full || st.Reason != "quota" || h.svc.MayRecord() {
		t.Fatalf("storage %+v", st)
	}
	if len(h.alerts) != 1 || !h.alerts[0] {
		t.Errorf("alerts %v", h.alerts)
	}
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(3 * time.Second)
	if !a1.TalksTo(b1) {
		t.Fatal("the full storage held up the call")
	}
	if h.ast.Did("record") {
		t.Fatal("recorded while the storage is full")
	}
	a1.HangUp()
	h.advance(time.Second)
	if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "storage_full" {
		t.Errorf("segments %+v", segs)
	}
	h.assertClean()
}

func (h *harness) flowAnswer(answer string, after engine.Ref) {
	h.t.Helper()
	h.settle()
	if err := h.eng.WithCall(h.t.Context(), "c1", func(call *engine.Call) error {
		call.SetValue(engine.ValueRecording, answer)
		call.SetValue(engine.ValueAfterCall, after)
		return nil
	}); err != nil {
		h.t.Fatal(err)
	}
}

func TestFlowConsentRespectsProtectedParties(t *testing.T) {
	for _, test := range []struct{ protected, mode string }{{"2", ModeOnDemand}, {"3", ModeOnDemand}, {"2", ModeNever}, {"3", ModeNever}} {
		protected := test.protected
		t.Run(test.mode+"/"+protected, func(t *testing.T) {
			h := newHarness(t, []Rule{{ID: "1", Enabled: true, AppliesTo: AppliesExtension, TargetID: protected,
				Direction: DirectionAll, Mode: test.mode, Protect: true}})
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			next := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.flowAnswer("yes", engine.Ref{})
			h.advance(5 * time.Second)
			if !caller.TalksTo(agent) || h.ast.Did("record") != (protected != "2") {
				t.Fatal("the first recording ignored protection")
			}
			if !agent.Transfer("203") {
				t.Fatal("no transfer")
			}
			h.advance(5 * time.Second)
			if !caller.TalksTo(next) || h.ast.Count("record npr-") != 2 {
				t.Error("only the unprotected conversation should have been recorded")
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// Never without Protect only keeps that extension's own rule from
// recording; a caller's yes still records the call with it.
func TestFlowConsentRecordsAnUnprotectedNever(t *testing.T) {
	h := newHarness(t, []Rule{{ID: "1", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2",
		Direction: DirectionAll, Mode: ModeNever}})
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.flowAnswer("yes", engine.Ref{})
	h.advance(5 * time.Second)
	if !caller.TalksTo(agent) || !h.ast.Did("record") {
		t.Fatal("a caller's yes did not record an extension set to never without protection")
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

type survey struct{ engine.Talk }

func (*survey) Name() string            { return "survey" }
func (*survey) Enter(call *engine.Call) { _, _ = call.Play(call.Caller(), "sound:survey") }

func TestNoRecordingOrHoldDuringSurvey(t *testing.T) {
	for _, answer := range []string{"", "yes", "no"} {
		t.Run("answer="+answer, func(t *testing.T) {
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
				cfg.Destinations = engine.NewDestinations(cfg.RingTimeout)
				cfg.Destinations.Register("survey", engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
					return &survey{}, nil
				}))
			})
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.flowAnswer(answer, engine.Ref{Kind: "survey", ID: "1"})
			h.advance(5 * time.Second)
			if err := h.eng.Hold(t.Context(), "c1", "2"); err != nil {
				t.Fatal(err)
			}
			left := h.clk.Now()
			agent.HangUp()
			h.advance(5 * time.Second)
			if !h.ast.Did("play ") || caller.Hears() == "moh" {
				t.Errorf("survey: caller hears %q", caller.Hears())
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			spans := h.segments("c1", "recording")
			if answer == "no" {
				if len(spans) != 0 {
					t.Error("recorded despite refusal")
				}
			} else if len(spans) != 1 || !spans[0].EndedAt.Equal(left) {
				t.Errorf("recording should stop at %v: %+v", left, spans)
			}
			h.assertClean()
		})
	}
}

func TestProtectedExtensionIsNotRecordedByOthers(t *testing.T) {
	rules := []Rule{
		serverRule(ModeAlways),
		{ID: "2", Name: "Works council", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2", Direction: DirectionAll,
			Mode: ModeOnDemand, Protect: true},
	}
	h := newHarness(t, rules)
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(3 * time.Second)
	if h.ast.Did("record") {
		t.Fatal("recorded a protected extension's call")
	}
	a1.SendDTMF("*1")
	h.advance(5 * time.Second)
	if h.ast.Did("record") {
		t.Fatal("the other party started a recording of a protected extension")
	}
	b1.SendDTMF("*1")
	h.advance(5 * time.Second)
	if !h.ast.Did("record") {
		t.Fatal("the protected extension could not record its own call")
	}
	a1.HangUp()
	h.advance(10 * time.Second)
	h.assertClean()
}

func TestControlThroughTheEngineLoop(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeOnDemand, func(r *Rule) { r.AllowControl = false })})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(3 * time.Second)
	ctx := context.Background()
	if _, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionPause, "1", 0); err != ErrNotRecording {
		t.Fatalf("pause without a recording: %v", err)
	}
	st, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionStart, "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Announcing {
		t.Errorf("state %+v", st)
	}
	h.advance(5 * time.Second)
	st, err = h.svc.CallState(ctx, h.eng.WithCall, "c1", "1")
	if err != nil || !st.Recording || st.RecordingID == "" {
		t.Fatalf("state %+v, %v", st, err)
	}
	if _, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionStart, "", 7); err != ErrAlreadyRunning {
		t.Errorf("second start: %v", err)
	}
	if _, err := h.svc.Control(ctx, h.eng.WithCall, "nope", ActionStop, "", 7); err != engine.ErrCallNotFound {
		t.Errorf("unknown call: %v", err)
	}
	if _, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionStop, "", 7); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	a1.HangUp()
	h.advance(35 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady {
		t.Fatalf("recordings %+v", rows)
	}
	h.assertClean()
}

func TestEncryptedRecordingOpensWithTheKey(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Encrypt = true; s.Stereo = false })
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
	a1.Dial("202")
	h.advance(10 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || !rows[0].Encrypted {
		t.Fatalf("recordings %+v", rows)
	}
	info, pcm := h.file(rows[0])
	if info.Channels != 1 || !loud(pcm) {
		t.Fatalf("the decrypted file: %+v", info)
	}
	other, err := NewKey("another-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	h.svc.key = other
	rs, _, err := h.svc.Open(context.Background(), rows[0])
	if err == nil {
		buf := make([]byte, 10)
		_, err = rs.Read(buf)
		rs.Close()
	}
	if err == nil {
		t.Fatal("another server secret opened the recording")
	}
	h.assertClean()
}

// What a caller said in a call flow (engine.ValueRecording) wins over the
// rules: "no" records nothing although a rule records always, "yes"
// records although no rule does, with the reason call_flow.
func TestACallFlowsAnswerWinsOverTheRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rules  []Rule
		answer string
		want   int
	}{
		{"no under an always rule", []Rule{serverRule(ModeAlways)}, "no", 0},
		{"yes without a rule", nil, "yes", 1},
		{"nothing said under an always rule", []Rule{serverRule(ModeAlways)}, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.rules)
			a := h.ext("1", "201", "10")
			b := h.ext("2", "202", "10")
			a1 := h.phone(a, "a1", fake.Behaviour{})
			h.phone(b, "b1", fake.Behaviour{AnswerAfter: 2 * time.Second, HangUpAfter: 6 * time.Second})
			a1.Dial("202")
			h.settle()
			if tc.answer != "" {
				err := h.eng.WithCall(context.Background(), "c1", func(c *engine.Call) error {
					c.SetValue(engine.ValueRecording, tc.answer)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			h.advance(10 * time.Second)
			rows := h.recordings()
			if len(rows) != tc.want {
				t.Fatalf("%d recordings, want %d: %+v", len(rows), tc.want, rows)
			}
			if tc.answer == "yes" && rows[0].Reason != ReasonFlow {
				t.Errorf("reason %q, want %q", rows[0].Reason, ReasonFlow)
			}
			h.assertClean()
		})
	}
}

// A caller who said no in a call flow is not recorded on demand either:
// nobody may start a recording on the call, and the console offers none.
func TestACallerWhoSaidNoIsNotRecordedOnDemand(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeOnDemand)})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.settle()
	ctx := context.Background()
	if err := h.eng.WithCall(ctx, "c1", func(c *engine.Call) error {
		c.SetValue(engine.ValueRecording, "no")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	if st, err := h.svc.CallState(ctx, h.eng.WithCall, "c1", "2"); err != nil || st.MayControl {
		t.Errorf("state %+v, %v", st, err)
	}
	for _, ext := range []string{"2", ""} {
		if _, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionStart, ext, 7); err != ErrNotAllowed {
			t.Errorf("start by %q: %v", ext, err)
		}
	}
	h.advance(5 * time.Second)
	a1.HangUp()
	h.advance(35 * time.Second)
	if rows := h.recordings(); len(rows) != 0 {
		t.Errorf("%d recordings: %+v", len(rows), rows)
	}
	h.assertClean()
}

// A caller who said no and is then joined into a call the rules record
// (an attended transfer that keeps the consultation call) stops that
// recording and starts no other.
func TestACallerWhoSaidNoJoinedIntoARecordedCallIsNotRecorded(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	c := h.ext("3", "203", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	h.phone(c, "c1", fake.Behaviour{AnswerAfter: time.Second})
	ctx := context.Background()
	a1.Dial("202")
	h.settle()
	if err := h.eng.WithCall(ctx, "c1", func(c *engine.Call) error {
		c.SetValue(engine.ValueRecording, "no")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	b1.Hold()
	b1.Dial("203")
	h.advance(5 * time.Second)
	if err := h.eng.JoinCalls(ctx, "c2", "c1", "2"); err != nil {
		t.Fatal(err)
	}
	h.advance(10 * time.Second)
	a1.HangUp()
	h.advance(35 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 {
		t.Fatalf("%d recordings, want the consultation only: %+v", len(rows), rows)
	}
	for _, ext := range rows[0].ExtensionIDs {
		if ext == "1" {
			t.Errorf("the caller who said no is in the recording %+v", rows[0])
		}
	}
	h.assertClean()
}

// A recording that somebody starts, or that a caller agreed to, says in the
// journal that the storage was full.
func TestStorageFullIsInTheJournalHoweverItStarts(t *testing.T) {
	for _, by := range []string{"the code", "the API", "the caller's yes"} {
		t.Run(by, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeOnDemand)}, func(s *Settings) { s.QuotaBytes = 1 })
			if _, err := h.db.Exec(t.Context(), `INSERT INTO recordings (id, call_id, reason, started_at, state, size_bytes, created_at)
				VALUES ('00000000000000aa', 'old', 'rule', '2026-12-01T00:00:00.000Z', 'ready', 10, '2026-12-01T00:00:00.000Z')`); err != nil {
				t.Fatal(err)
			}
			h.svc.CheckStorage(t.Context())
			a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			a1.Dial("202")
			if by == "the caller's yes" {
				h.flowAnswer("yes", engine.Ref{})
			}
			h.advance(3 * time.Second)
			want := ""
			switch by {
			case "the code":
				a1.SendDTMF("*1")
				want = "1"
			case "the API":
				if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStart, "", 7); err != ErrStorageFull {
					t.Errorf("answered %v", err)
				}
			}
			h.advance(time.Second)
			a1.HangUp()
			h.advance(time.Second)
			if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "storage_full" || segs[0].ExtensionID != want {
				t.Errorf("segments %+v", segs)
			}
			h.assertClean()
		})
	}
}
