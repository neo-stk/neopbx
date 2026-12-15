package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// seededRecording is one recording of the sample data with its call.
type seededRecording struct {
	id, call         string
	start            time.Time
	talk             time.Duration
	channels         int
	encrypted        bool
	state, reason    string
	by               string
	pauses           []recording.Pause
	dept, direction  string
	from, to         recording.CallParty
	trunk            string
	extensions       []string
	ruleName, errMsg string
}

// seedRecordings is the "recordings" step: recording rules of Fernhill IT,
// the settings, and five recorded calls in the journal with their
// recordings (the files are written after the steps, seedRecordingFiles).
func seedRecordings(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	ext := func(n string) string { return fmt.Sprint(s.extensions[n]) }
	dept := func(n string) string { return fmt.Sprint(s.departments[n]) }
	rules := []recording.RuleRow{
		{Name: "Support hotline", AppliesTo: recording.AppliesDepartment, DepartmentID: dept("Support"), Direction: recording.DirectionExternal,
			Mode: recording.ModeAlways, Announcement: recording.AnnounceNoticeKey, ObjectionKey: "5", RetentionDays: 30},
		{Name: "Sales on demand", AppliesTo: recording.AppliesDepartment, DepartmentID: dept("Sales"), Direction: recording.DirectionAll,
			Mode: recording.ModeOnDemand, Announcement: recording.AnnounceNotice, AllowControl: true},
		{Name: "Works council", AppliesTo: recording.AppliesExtension, TargetID: ext("500"), Direction: recording.DirectionAll,
			Mode: recording.ModeOnDemand, Protect: true},
		{Name: "Reception, external calls", AppliesTo: recording.AppliesExtension, TargetID: ext("202"), Direction: recording.DirectionExternal,
			Mode: recording.ModeAlways, Announcement: recording.AnnounceNotice, AllowControl: true},
		{Name: "Sales line calls", AppliesTo: recording.AppliesTrunk, TargetID: fmt.Sprint(s.trunks["telekom"]), Direction: recording.DirectionOutbound,
			Mode: recording.ModeAlways, Announcement: recording.AnnounceNotice},
		{Name: "Emergency calls", AppliesTo: recording.AppliesServer, Direction: recording.DirectionEmergency, Mode: recording.ModeNever},
	}
	ruleIDs := map[string]string{}
	for i, r := range rules {
		r.Enabled = r.Name != "Sales line calls"
		r.Position = i
		if err := recording.CheckRule(ctx, tx, &r); err != nil {
			return "", fmt.Errorf("rule %s: %w", r.Name, err)
		}
		row, err := recording.CreateRule(ctx, tx, r, s.now)
		if err != nil {
			return "", err
		}
		ruleIDs[r.Name] = row.ID
	}
	set := recording.DefaultSettings()
	set.RetentionDays = 90
	if err := recording.SaveSettings(ctx, tx, set, s.now); err != nil {
		return "", err
	}

	at := s.now.Add(-2 * time.Hour).Truncate(time.Second)
	plusnet, telekom := fmt.Sprint(s.trunks["plusnet"]), fmt.Sprint(s.trunks["telekom"])
	list := []seededRecording{
		{id: "5eed000000000001", call: "seed0101", start: at, talk: 32 * time.Second, channels: 2, state: recording.StateReady,
			reason: recording.ReasonRule, ruleName: "Support hotline", dept: dept("Support"), direction: "inbound", trunk: plusnet,
			from: recording.CallParty{Number: "+493023125992", Name: "Caller from Berlin"},
			to:   recording.CallParty{Number: "+493023125003", Name: "Mira Novak", ExtensionID: ext("300")}, extensions: []string{ext("300")}},
		{id: "5eed000000000002", call: "seed0102", start: at.Add(25 * time.Minute), talk: 41 * time.Second, channels: 2,
			state: recording.StateReady, reason: recording.ReasonOnDemand, by: ext("400"), dept: dept("Sales"), direction: "outbound",
			trunk: telekom, pauses: []recording.Pause{{FromMS: 8000, ToMS: 14000}},
			from: recording.CallParty{Number: "400", Name: "Tobias Lang", ExtensionID: ext("400")},
			to:   recording.CallParty{Number: "+493023125993", Name: "Spreeblick GmbH"}, extensions: []string{ext("400")}},
		{id: "5eed000000000003", call: "seed0103", start: at.Add(50 * time.Minute), talk: 18 * time.Second, channels: 1,
			state: recording.StateReady, reason: recording.ReasonOnDemand, by: ext("301"), dept: dept("Support"), direction: "internal",
			from: recording.CallParty{Number: "301", Name: "Ben Schulz", ExtensionID: ext("301")},
			to:   recording.CallParty{Number: "300", Name: "Mira Novak", ExtensionID: ext("300")}, extensions: []string{ext("301"), ext("300")}},
		{id: "5eed000000000004", call: "seed0104", start: at.Add(70 * time.Minute), talk: 26 * time.Second, channels: 2, encrypted: true,
			state: recording.StateReady, reason: recording.ReasonRule, ruleName: "Reception, external calls", dept: dept("Fernhill IT"),
			direction: "inbound", trunk: plusnet,
			from: recording.CallParty{Number: "+493023125994", Name: "Hausverwaltung Kranich"},
			to:   recording.CallParty{Number: "+493023125000", Name: "Lea Brandt", ExtensionID: ext("202")}, extensions: []string{ext("202")}},
		{id: "5eed000000000005", call: "seed0105", start: at.Add(95 * time.Minute), talk: 12 * time.Second, channels: 2,
			state: recording.StateFailed, errMsg: "no_audio", reason: recording.ReasonRule, ruleName: "Support hotline", dept: dept("Support"),
			direction: "inbound", trunk: plusnet,
			from: recording.CallParty{Number: "+493023125995", Name: ""},
			to:   recording.CallParty{Number: "+493023125003", Name: "Mira Novak", ExtensionID: ext("300")}, extensions: []string{ext("300")}},
	}
	var calls []engine.CallRecord
	for _, r := range list {
		answered := r.start.Add(5 * time.Second)
		ended := answered.Add(r.talk)
		c := engine.CallRecord{ID: r.call, Direction: engine.Direction(r.direction), DepartmentID: r.dept, TrunkID: r.trunk,
			StartedAt: r.start, AnsweredAt: answered, EndedAt: ended, Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
			Cause: asterisk.CauseNormal,
			From:  engine.Party{Number: r.from.Number, Name: r.from.Name, ExtensionID: r.from.ExtensionID, TrunkID: r.trunk},
			To:    engine.Party{Number: r.to.Number, Name: r.to.Name, ExtensionID: r.to.ExtensionID}}
		if r.direction == "outbound" {
			c.From.TrunkID, c.To.TrunkID = "", r.trunk
		}
		c.Segments = []engine.Segment{
			{Kind: "ring", ExtensionID: r.to.ExtensionID, StartedAt: r.start, EndedAt: answered, Result: "answered"},
			{Kind: "talk", ExtensionID: r.to.ExtensionID, StartedAt: answered, EndedAt: ended, Result: "answered"},
			{Kind: "recording", RecordingID: r.id, ExtensionID: r.by, StartedAt: answered, EndedAt: ended, Result: "call_ended"},
		}
		for _, p := range r.pauses {
			c.Segments = append(c.Segments, engine.Segment{Kind: "recording_paused", RecordingID: r.id, ExtensionID: r.by,
				StartedAt: answered.Add(time.Duration(p.FromMS) * time.Millisecond), EndedAt: answered.Add(time.Duration(p.ToMS) * time.Millisecond),
				Result: "resumed"})
		}
		calls = append(calls, c)
	}
	if err := calling.WriteCalls(ctx, tx, calls); err != nil {
		return "", err
	}
	for _, r := range list {
		answered := r.start.Add(5 * time.Second)
		ended := answered.Add(r.talk)
		pauses, _ := json.Marshal(r.pauses)
		var paused int64
		for _, p := range r.pauses {
			paused += p.ToMS - p.FromMS
		}
		file, size := "", int64(0)
		if r.state == recording.StateReady {
			file = filepath.Join(recording.Dir, answered.UTC().Format("2006"), answered.UTC().Format("01"), r.id+".wav")
			if r.encrypted {
				file += ".enc"
			}
			size = 44 + int64(r.talk.Seconds())*8000*2*int64(r.channels)
		}
		var rule any
		if id, ok := ruleIDs[r.ruleName]; ok {
			rule = id
		}
		days := set.RetentionDays
		if r.ruleName == "Support hotline" {
			days = 30
		}
		if _, err := tx.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, direction, emergency, from_number, from_name,
			from_extension_id, to_number, to_name, to_extension_id, trunk_id, reason, rule_id, started_by_extension_id, started_at,
			ended_at, duration_ms, paused_ms, pauses, state, error, tracks, channels, stereo, encrypted, file, size_bytes, location,
			keep_until, created_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?, ?, ?, ?, 'local', ?, ?)`,
			r.id, r.call, r.dept, r.direction, r.from.Number, r.from.Name, r.from.ExtensionID, r.to.Number, r.to.Name, r.to.ExtensionID,
			r.trunk, r.reason, rule, r.by, store.TimeValue(answered), store.TimeValue(ended), r.talk.Milliseconds(), paused, string(pauses),
			r.state, r.errMsg, r.channels, boolInt(r.channels == 2), boolInt(r.encrypted), file, size,
			store.TimeValue(answered.AddDate(0, 0, days)), store.TimeValue(answered)); err != nil {
			return "", err
		}
		for _, e := range r.extensions {
			if _, err := tx.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, ?)`, r.id, e); err != nil {
				return "", err
			}
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.recordings_seeded", TargetType: "recording",
		Details: map[string]any{"rules": len(rules), "recordings": len(list)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d recording rules, %d recordings", len(rules), len(list)), nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The tones of the seeded recordings: one per party, so a stereo file
// sounds different on each side.
var partyTones = []float64{440, 660}

// recordingWAV makes a WAV file of a seeded recording: a soft tone per
// party on its own channel that comes and goes like speech, silent in
// the paused spans.
func recordingWAV(seconds int, channels int, pauses []recording.Pause) []byte {
	const rate = 8000
	n := seconds * rate
	var b bytes.Buffer
	data := int64(n * 2 * channels)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+data))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(channels), uint32(rate), uint32(rate * 2 * channels), uint16(2 * channels), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(data))
	frame := make([]int16, channels)
	for i := 0; i < n; i++ {
		ms := int64(i) * 1000 / rate
		paused := false
		for _, p := range pauses {
			if ms >= p.FromMS && ms < p.ToMS {
				paused = true
			}
		}
		for c := 0; c < channels; c++ {
			frame[c] = 0
			if paused {
				continue
			}
			// Each party talks in turns of three seconds.
			turn := (i / (3 * rate)) % channels
			if channels > 1 && turn != c {
				continue
			}
			env := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i%(3*rate))/float64(3*rate))
			frame[c] = int16(6000 * env * math.Sin(2*math.Pi*partyTones[c%len(partyTones)]*float64(i)/rate))
		}
		_ = binary.Write(&b, binary.LittleEndian, frame)
	}
	return b.Bytes()
}

// seedRecordingFiles writes the files of the seeded recordings into the
// media folder, the encrypted one with the server's key.
func seedRecordingFiles(ctx context.Context, db *store.DB, cfg *config.Config, out io.Writer) error {
	secret, err := cfg.LoadSecret()
	if err != nil {
		return err
	}
	key, err := recording.NewKey(secret)
	if err != nil {
		return err
	}
	rows, _, err := recording.List(ctx, db, recording.Filter{Scope: "1=1", State: recording.StateReady, Limit: 100})
	if err != nil {
		return err
	}
	written := 0
	for _, r := range rows {
		if r.File == "" {
			continue
		}
		wav := recordingWAV(int(r.DurationMS/1000), r.Channels, r.Pauses)
		path := filepath.Join(cfg.MediaDir, filepath.Clean("/"+r.File))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		var body bytes.Buffer
		if r.Encrypted {
			if err := key.Encrypt(&body, bytes.NewReader(wav), int64(len(wav))); err != nil {
				return err
			}
		} else {
			body.Write(wav)
		}
		if err := os.WriteFile(path, body.Bytes(), 0o640); err != nil {
			return err
		}
		sum := sha256.Sum256(body.Bytes())
		if _, err := db.Exec(ctx, `UPDATE recordings SET size_bytes = ?, sha256 = ? WHERE id = ?`, body.Len(), hex.EncodeToString(sum[:]), r.ID); err != nil {
			return err
		}
		written++
	}
	fmt.Fprintf(out, "devseed: recording files: %d in %s\n", written, filepath.Join(cfg.MediaDir, recording.Dir))
	return nil
}
