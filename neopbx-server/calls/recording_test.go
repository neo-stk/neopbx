//go:build calls

package calls_test

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// noticeTone is the recording notice of these tests: a tone that is no
// tone of the phone farm, so a phone and the recording tell it apart.
const noticeTone = 1250.0

const noticeFile = "/var/lib/neopbx/notice/notice"

// recordingPBX starts a phone system whose calls are recorded by the rules
// given, with the recording service on a store of the test.
func recordingPBX(t *testing.T, rules []recording.RuleRow, settings func(*recording.Settings)) (*calls.PBX, *recordingSvc) {
	t.Helper()
	return recordingPBXFor(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}, rules, settings)
}

// recordingPBXFor is recordingPBX with the extensions given.
func recordingPBXFor(t *testing.T, exts []calls.Extension, rules []recording.RuleRow, settings func(*recording.Settings)) (*calls.PBX, *recordingSvc) {
	t.Helper()
	return recordingPBXWith(t, exts, rules, settings, nil)
}

// recordingPBXWith is recordingPBXFor with a last change to the setup, such
// as more destination kinds.
func recordingPBXWith(t *testing.T, exts []calls.Extension, rules []recording.RuleRow, settings func(*recording.Settings),
	change func(*calls.Setup)) (*calls.PBX, *recordingSvc) {
	t.Helper()
	ctx := context.Background()
	db := storetest.Migrated(t)
	now := store.TimeValue(time.Now())
	for _, ext := range exts {
		_, err := db.Exec(ctx, `INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (?, ?, 1, ?, ?, ?)`,
			ext.ID, ext.Number, ext.Name, now, now)
		must(t, err)
	}
	set := recording.DefaultSettings()
	set.MinFreeBytes = 0
	if settings != nil {
		settings(&set)
	}
	if err := recording.SaveSettings(ctx, db, set, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		r.Enabled = true
		// A rule asking the caller to agree belongs to a queue; these
		// tests keep the call plain and leave that check to the store's
		// own test (TestOnlyAQueueRuleAsksTheCallerToAgree)
		if r.Announcement == recording.AnnounceNoticeOptIn {
			if r.Direction == "" {
				r.Direction = recording.DirectionAll
			}
		} else if err := recording.CheckRule(ctx, db, &r); err != nil {
			t.Fatal(err)
		}
		if _, err := recording.CreateRule(ctx, db, r, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := recording.New(recording.Options{Store: db, MediaDir: t.TempDir(), Secret: "test-only-secret-0123456789",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Notice: func(key, _ string) ([]string, error) {
			if key == "recording.notice" || key == "recording.notice_key" || key == "recording.ask_key" {
				return []string{"sound:" + noticeFile}, nil
			}
			return nil, nil // the other notices stay quiet in these tests
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	svc.CheckStorage(ctx)
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { svc.Run(runCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	setup := calls.Setup{
		Extensions: exts,
		Companions: svc.Companions,
		Observe:    svc.Observe,
		Uploads: []sandbox.Upload{{Dir: "/var/lib", Files: map[string][]byte{
			"neopbx/notice/notice.wav": sandbox.ToneWAV([]float64{noticeTone}, 3*time.Second)}}},
	}
	if change != nil {
		change(&setup)
	}
	pbx := calls.Start(t, setup)
	svc.SetPort(pbx.ARI())
	svc.SetFileTime(keepsTime(pbx.ARI()))
	return pbx, &recordingSvc{Service: svc, db: db}
}

type slowBridgeReply struct {
	asterisk.Port
	bridge   asterisk.BridgeID
	failStop bool
}

func (port *slowBridgeReply) StopRecording(ctx context.Context, name string) error {
	if port.failStop {
		port.failStop = false
		time.Sleep(500 * time.Millisecond)
		return context.DeadlineExceeded
	}
	return port.Port.StopRecording(ctx, name)
}

func (port *slowBridgeReply) Record(ctx context.Context, req asterisk.RecordRequest) error {
	if port.bridge == "" {
		port.bridge = req.Bridge
	}
	return port.Port.Record(ctx, req)
}

func (port *slowBridgeReply) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, channel asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	err := port.Port.AddToBridge(ctx, bridge, channel, opts)
	if err == nil && bridge == port.bridge {
		time.Sleep(700 * time.Millisecond)
	}
	return err
}

func TestMixedRecordingEndsBeforeTheNextConversation(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"park", "transfer", "join", "merge", "stop_retry"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			parking := parkSetup(time.Minute)
			// The recording store keeps extensions by number ids.
			parking.Extensions = []calls.Extension{
				{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
				{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
				{ID: "3", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
			}
			pbx, service := recordingPBXWith(t, parking.Extensions, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}},
				func(settings *recording.Settings) { settings.Stereo = false }, func(setup *calls.Setup) {
					setup.Resolve = parking.Resolve
					setup.Engine = func(pbx *calls.PBX, config *engine.Config) {
						parking.Engine(pbx, config)
						config.Asterisk = &slowBridgeReply{Port: config.Asterisk, failStop: operation == "stop_retry"}
					}
				})
			ctx := pbx.Context()
			caller, agent := answered(t, pbx)
			alice, bob, carol := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
			waitSegment(t, pbx, "recording")
			talk(t, pbx, caller, agent, alice.Tone(), bob.Tone(), 2*time.Second)
			switch operation {
			case "park":
				must(t, agent.Transfer(ctx, "700"))
				must(t, agent.WaitEnded(ctx))
				must(t, caller.HearsOtherAudio(ctx))
				waitSegment(t, pbx, "park")
				time.Sleep(2 * time.Second)
				retrieved, err := carol.Dial(ctx, "700")
				must(t, err)
				must(t, retrieved.WaitAnswered(ctx))
			case "transfer", "stop_retry":
				must(t, agent.Transfer(ctx, "203"))
				target, err := carol.WaitCall(ctx)
				must(t, err)
				must(t, target.Answer(ctx))
			default:
				must(t, agent.Hold(ctx))
				consult, err := bob.Dial(ctx, "203")
				must(t, err)
				target, err := carol.WaitCall(ctx)
				must(t, err)
				must(t, target.Answer(ctx))
				must(t, consult.HearsOnly(ctx, carol.Tone()))
				if operation == "merge" {
					must(t, pbx.Engine().Merge(ctx, "c1", "c2", "2"))
					must(t, agent.Resume(ctx))
				} else {
					must(t, pbx.Engine().JoinCalls(ctx, "c1", "c2", "2"))
				}
			}
			must(t, caller.Hears(ctx, carol.Tone()))
			must(t, caller.Hangup(ctx))
			if operation == "merge" {
				must(t, agent.Hangup(ctx))
			}
			journal, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			var first, park engine.Segment
			for _, segment := range journal.Segments {
				if segment.Kind == "recording" && first.RecordingID == "" {
					first = segment
				}
				if segment.Kind == "park" {
					park = segment
				}
			}
			if operation == "park" && first.EndedAt.After(park.StartedAt) {
				t.Errorf("recording continued for %v after parking", first.EndedAt.Sub(park.StartedAt))
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				row, err := recording.Get(ctx, service.db, first.RecordingID)
				must(t, err)
				if row.State == recording.StateReady {
					audio := channels(t, service, row)
					if row.DurationMS > first.EndedAt.Sub(first.StartedAt).Milliseconds()+1 {
						t.Errorf("recording of %v lasts %d ms", first.EndedAt.Sub(first.StartedAt), row.DurationMS)
					}
					if len(audio) != 1 {
						t.Fatalf("expected a mono recording, got %d channels", len(audio))
					}
					if !anyHeard(audio[0], bob.Tone()) || anyHeard(audio[0], carol.Tone()) {
						t.Error("the first recording must include Bob but not Carol")
					}
					if operation == "park" && anyHeard(audio[0], calls.MusicOnHoldTones[0]) {
						t.Error("park music in the conversation")
					}
					break
				}
				if time.Now().After(deadline) || row.State == recording.StateFailed {
					t.Fatalf("first recording: %s", row.State)
				}
				service.Changed()
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// recordingSvc is the service with its store.
type recordingSvc struct {
	*recording.Service
	db *store.DB
}

// waitReady waits until the call's recording has its file.
func waitReady(t *testing.T, svc *recordingSvc, callID string) recording.Row {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		rows, _, err := recording.List(context.Background(), svc.db, recording.Filter{Scope: "1=1", CallID: callID, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].State == recording.StateReady {
			return rows[0]
		}
		if len(rows) == 1 && rows[0].State == recording.StateFailed {
			t.Fatalf("the recording failed: %+v", rows[0])
		}
		if time.Now().After(deadline) {
			t.Fatalf("no ready recording of %s: %+v", callID, rows)
		}
		svc.Changed() // wakes the service's loop
		time.Sleep(100 * time.Millisecond)
	}
}

// talk lets the two phones talk for at least d, checking all along that
// each hears the other: the recording gets that much of both.
func talk(t *testing.T, pbx *calls.PBX, out, in *phonefarm.Call, aliceTone, bobTone float64, d time.Duration) {
	t.Helper()
	until := time.Now().Add(d)
	for time.Now().Before(until) {
		must(t, out.HearsOnly(pbx.Context(), bobTone))
		must(t, in.HearsOnly(pbx.Context(), aliceTone))
	}
}

// waitSegment waits until call c1's record has an open segment of kind.
func waitSegment(t *testing.T, pbx *calls.PBX, kind string) {
	t.Helper()
	if _, err := pbx.WaitRecord(pbx.Context(), "c1", func(r engine.CallRecord) bool {
		for _, s := range r.Segments {
			if s.Kind == kind && s.EndedAt.IsZero() {
				return true
			}
		}
		return false
	}); err != nil {
		t.Fatalf("no open %s segment: %v", kind, err)
	}
}

// waitPauseEnded waits until call c1's pause segment is closed.
func waitPauseEnded(t *testing.T, pbx *calls.PBX) {
	t.Helper()
	if _, err := pbx.WaitRecord(pbx.Context(), "c1", func(r engine.CallRecord) bool {
		for _, s := range r.Segments {
			if s.Kind == "recording_paused" && !s.EndedAt.IsZero() {
				return true
			}
		}
		return false
	}); err != nil {
		t.Fatalf("the pause did not end: %v", err)
	}
}

// channels reads a recording's file as one sample slice per channel.
func channels(t *testing.T, svc *recordingSvc, r recording.Row) [][]int16 {
	t.Helper()
	rs, _, err := svc.Open(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	data, err := io.ReadAll(rs)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 44 || string(data[:4]) != "RIFF" {
		t.Fatalf("no WAV file: %d bytes", len(data))
	}
	n := int(binary.LittleEndian.Uint16(data[22:]))
	pcm := data[44:]
	out := make([][]int16, n)
	for i := 0; i+2*n <= len(pcm); i += 2 * n {
		for c := 0; c < n; c++ {
			out[c] = append(out[c], int16(binary.LittleEndian.Uint16(pcm[i+2*c:])))
		}
	}
	return out
}

// share is the part of the energy of a stretch of samples at freq.
func share(samples []int16, freq float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	var energy float64
	for _, s := range samples {
		energy += float64(s) * float64(s)
	}
	if energy < float64(len(samples))*100*100 {
		return 0 // silence
	}
	k := 2 * math.Cos(2*math.Pi*freq/8000)
	var s1, s2 float64
	for _, s := range samples {
		s0 := float64(s) + k*s1 - s2
		s2, s1 = s1, s0
	}
	power := s1*s1 + s2*s2 - k*s1*s2
	return 2 * power / (float64(len(samples)) * energy)
}

// heard reports whether freq is a clear part of most 100 ms blocks of the
// samples.
func heard(samples []int16, freq float64) bool {
	blocks, hits := 0, 0
	for i := 0; i+800 <= len(samples); i += 800 {
		blocks++
		if share(samples[i:i+800], freq) > 0.25 {
			hits++
		}
	}
	return blocks > 0 && hits*2 >= blocks
}

// anyHeard reports whether freq is a clear part of any 100 ms block.
func anyHeard(samples []int16, freq float64) bool {
	for i := 0; i+800 <= len(samples); i += 800 {
		if share(samples[i:i+800], freq) > 0.25 {
			return true
		}
	}
	return false
}

// The recording of a call between an Opus phone and a G.711 phone holds
// both sides, each in its own channel (#29).
func TestRecordingOfAnOpusCallHoldsBothSides(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBXFor(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.Opus}}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Codecs: []phonefarm.Codec{phonefarm.PCMA}}}},
	}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil)
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	ch := channels(t, svc, waitReady(t, svc, "c1"))
	if len(ch) != 2 || len(ch[0]) < 8000 {
		t.Fatalf("the recording has %d channels", len(ch))
	}
	if !heard(ch[0], alice.Tone()) || anyHeard(ch[0], bob.Tone()) {
		t.Errorf("the first channel does not hold only Alice (%.0f Hz)", alice.Tone())
	}
	if !heard(ch[1], bob.Tone()) || anyHeard(ch[1], alice.Tone()) {
		t.Errorf("the second channel does not hold only Bob (%.0f Hz)", bob.Tone())
	}
}

func TestRecordingHoldsEachPartyInItsOwnChannel(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBX(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil)
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	r := waitReady(t, svc, "c1")
	if r.Channels != 2 || !r.Stereo {
		t.Fatalf("recording %+v", r)
	}
	ch := channels(t, svc, r)
	if len(ch[0]) < 8000 {
		t.Fatalf("the recording holds %d samples", len(ch[0]))
	}
	// The caller's channel holds the caller, the callee's the callee.
	if !heard(ch[0], alice.Tone()) || anyHeard(ch[0], bob.Tone()) {
		t.Errorf("the first channel does not hold only Alice (%.0f Hz)", alice.Tone())
	}
	if !heard(ch[1], bob.Tone()) || anyHeard(ch[1], alice.Tone()) {
		t.Errorf("the second channel does not hold only Bob (%.0f Hz)", bob.Tone())
	}
	pbx.AssertIdle(pbx.Context())
}

func TestPausedSpanOfARecordingHoldsNeitherParty(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBX(t, []recording.RuleRow{{Name: "On demand", AppliesTo: recording.AppliesServer, Mode: recording.ModeOnDemand}}, nil)
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.SendDTMF(ctx, "*1")) // start
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.SendDTMF(ctx, "*2")) // pause, as for a card number
	waitSegment(t, pbx, "recording_paused")
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.SendDTMF(ctx, "*2")) // resume
	waitPauseEnded(t, pbx)
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	r := waitReady(t, svc, "c1")
	if r.Reason != recording.ReasonOnDemand || r.StartedByExtensionID != "1" || len(r.Pauses) != 1 {
		t.Fatalf("recording %+v", r)
	}
	ch := channels(t, svc, r)
	p := r.Pauses[0]
	cut := func(s []int16, fromMS, toMS int64) []int16 {
		a, b := int(fromMS*8), int(toMS*8)
		if a < 0 {
			a = 0
		}
		if b > len(s) {
			b = len(s)
		}
		if a > b {
			return nil
		}
		return s[a:b]
	}
	if p.ToMS-p.FromMS < 1000 {
		t.Fatalf("the pause lasted %d ms", p.ToMS-p.FromMS)
	}
	// Leave a little room at the edges for the commands' delay.
	for c, tone := range []float64{alice.Tone(), bob.Tone()} {
		if !heard(cut(ch[c], 0, p.FromMS-300), tone) {
			t.Errorf("channel %d: no party before the pause", c)
		}
		mid := cut(ch[c], p.FromMS+300, p.ToMS-300)
		if anyHeard(mid, alice.Tone()) || anyHeard(mid, bob.Tone()) {
			t.Errorf("channel %d: the paused span holds a party", c)
		}
		if !heard(cut(ch[c], p.ToMS+300, int64(len(ch[c])/8)), tone) {
			t.Errorf("channel %d: no party after the pause", c)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

func TestAnnouncementPlaysBeforeTheRecordingStarts(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBX(t, []recording.RuleRow{{Name: "With notice", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways,
		Announcement: recording.AnnounceNotice}}, func(s *recording.Settings) { s.Stereo = false })
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	// Both sides hear the notice.
	must(t, out.Hears(ctx, noticeTone))
	must(t, in.Hears(ctx, noticeTone))
	must(t, out.StopsHearing(ctx, noticeTone))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	r := waitReady(t, svc, "c1")
	if r.Channels != 1 {
		t.Fatalf("recording %+v", r)
	}
	ch := channels(t, svc, r)
	if anyHeard(ch[0], noticeTone) {
		t.Error("the recording holds the notice: it started before the notice ended")
	}
	if !anyHeard(ch[0], alice.Tone()) || !anyHeard(ch[0], bob.Tone()) {
		t.Error("the mixed recording does not hold both parties")
	}
	pbx.AssertIdle(pbx.Context())
}

// A queue's caller who agrees in the pause after the question is recorded
// (#416), through the real Asterisk: the question, then three seconds of
// silence (tone:!0/3000) in which the caller's key still counts.
func TestACallerWhoAgreesAfterTheQuestionIsRecorded(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBX(t, []recording.RuleRow{{Name: "Consent", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways,
		Announcement: recording.AnnounceNoticeOptIn, ObjectionKey: "1"}}, func(s *recording.Settings) { s.Stereo = false })
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.Hears(ctx, noticeTone))
	must(t, out.StopsHearing(ctx, noticeTone))
	// The question is over; the pause after it still takes the key
	must(t, out.SendDTMF(ctx, "1"))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	r := waitReady(t, svc, "c1")
	ch := channels(t, svc, r)
	if !anyHeard(ch[0], alice.Tone()) || !anyHeard(ch[0], bob.Tone()) {
		t.Error("the recording does not hold both parties")
	}
	pbx.AssertIdle(pbx.Context())
}
