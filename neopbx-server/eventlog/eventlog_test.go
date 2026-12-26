package eventlog

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
)

func codes(t *testing.T, db *store.DB, f Filter) []string {
	t.Helper()
	list, _, err := List(context.Background(), db, f, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(list))
	for i, e := range list {
		out[len(list)-1-i] = e.Code
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTheWatcherWritesLinkAndTrunkChangesOnce(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	w := &Watcher{DB: db, Now: func() time.Time { at = at.Add(time.Second); return at }}
	link := func(up bool) events.Event {
		return events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeLink, Link: &live.LinkState{Connected: up}}}
	}
	trunk := func(state string) events.Event {
		return events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeTrunk, Trunk: &live.Trunk{ID: "1", Name: "Main line", State: state}}}
	}
	for _, ev := range []events.Event{
		link(true), link(true), // the same state twice is one event
		trunk(live.TrunkUnknown), trunk(live.TrunkUp), // the first up is no change
		trunk(live.TrunkUp), trunk(live.TrunkDown), trunk(live.TrunkDown), trunk(live.TrunkUp),
		link(false),
		{Type: BackupFailed, Data: map[string]string{"trigger": "schedule", "backup_id": "b1", "error": "backup_upload_failed"}},
		{Type: security.EventAddressBlocked, Data: map[string]string{"address": "192.0.2.77", "source": "sip_scan"}},
	} {
		w.Observe(ctx, ev)
	}
	want := []string{CodeAsteriskConnected, CodeTrunkDown, CodeTrunkUp, CodeAsteriskLost, CodeBackupFailed, CodeAddressBlocked}
	if got := codes(t, db, Filter{}); !eq(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
	if got := codes(t, db, Filter{Level: LevelError}); !eq(got, []string{CodeAsteriskLost, CodeBackupFailed}) {
		t.Errorf("errors %v", got)
	}
	if got := codes(t, db, Filter{Source: SourceTrunk}); !eq(got, []string{CodeTrunkDown, CodeTrunkUp}) {
		t.Errorf("trunk events %v", got)
	}
	if got := codes(t, db, Filter{Search: "MAIN LINE"}); !eq(got, []string{CodeTrunkDown, CodeTrunkUp}) {
		t.Errorf("search by a detail %v", got)
	}
	if got := codes(t, db, Filter{Search: "backup_upload_failed"}); !eq(got, []string{CodeBackupFailed}) {
		t.Errorf("search with an underscore %v", got)
	}
	if _, total, _ := List(ctx, db, Filter{}, 2, 0); total != 6 {
		t.Errorf("total %d, want 6", total)
	}
	list, _, _ := List(ctx, db, Filter{Source: SourceBackup}, 10, 0)
	if len(list) != 1 || list[0].Details["error"] != "backup_upload_failed" || list[0].Level != LevelError {
		t.Errorf("backup event %+v", list)
	}
	n, err := Purge(ctx, db)
	if err != nil || n != 6 {
		t.Errorf("purged %d: %v", n, err)
	}
	if got := codes(t, db, Filter{}); len(got) != 0 {
		t.Errorf("after the purge: %v", got)
	}
}

// A line Asterisk has not heard from yet says Unregistered (a new line,
// or every line after a start): that is no outage, and its first answer
// is no recovery. A provider that never answers turns it into Rejected,
// which is (#877). A testing message changes nothing.
func TestTheWatcherWaitsForTheFirstAnswerOfANewLine(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	w := &Watcher{DB: db}
	trunk := func(id, state, reg string, testing bool) events.Event {
		return events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeTrunk,
			Trunk: &live.Trunk{ID: id, Name: "Line " + id, State: state, Registration: reg, Testing: testing}}}
	}
	for _, ev := range []events.Event{
		trunk("1", live.TrunkDown, "Unregistered", false), trunk("1", live.TrunkUp, "Registered", false),
		trunk("1", live.TrunkUp, "Registered", true), trunk("1", live.TrunkUp, "Registered", false),
		trunk("2", live.TrunkDown, "Unregistered", false), trunk("2", live.TrunkDown, "Rejected", false),
	} {
		w.Observe(ctx, ev)
	}
	list, _, err := List(ctx, db, Filter{}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Code != CodeTrunkDown || list[0].Details["trunk_id"] != "2" || list[0].Details["registration"] != "Rejected" {
		t.Errorf("events %+v, want one trunk.down of line 2", list)
	}
}

func TestTheWatcherWritesTheStartAndTheStop(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, cancel := context.WithCancel(context.Background())
		bus := events.NewBus()
		w := &Watcher{DB: db, Bus: bus, Version: "0.0.66"}
		done := make(chan struct{})
		go func() { w.Run(ctx); close(done) }()
		deadline := time.Now().Add(30 * time.Second)
		for len(codes(t, db, Filter{})) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no start written")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		<-done
		got := codes(t, db, Filter{})
		if !eq(got, []string{CodeServerStarted, CodeServerStopped}) {
			t.Errorf("events %v", got)
		}
		list, _, _ := List(context.Background(), db, Filter{Search: "0.0.66"}, 10, 0)
		if len(list) != 1 || list[0].Details["version"] != "0.0.66" {
			t.Errorf("the start names the version: %+v", list)
		}
	})
}

func TestRetentionSettings(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	s, err := ReadSettings(ctx, db)
	if err != nil || s.EventDays != DefaultRetentionDays || s.AgentStateDays != DefaultAgentStateDays {
		t.Fatalf("defaults %+v %v", s, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '30', '2026-12-07T09:00:00.000Z')`, KeyRetentionDays); err != nil {
		t.Fatal(err)
	}
	s, _ = ReadSettings(ctx, db)
	if s.EventDays != 30 {
		t.Errorf("saved retention %d", s.EventDays)
	}
	for _, r := range Rules(db) {
		if r.Table == "event_log" {
			if got := r.Keep(ctx); got != 30*24*time.Hour {
				t.Errorf("the rule keeps %s", got)
			}
		}
	}
	if f, ok := (Settings{EventDays: 0, AgentStateDays: 1, ReportRunDays: 1}).Valid(); ok || f != "event_retention_days" {
		t.Errorf("0 days passed: %s %v", f, ok)
	}
}

func TestACertificateWithoutAPublicHostIsNamedByItsOwnName(t *testing.T) {
	w := &Watcher{}
	cert := &certs.Info{Names: []string{"pbx.fernhill.example", "10.0.0.5"}, Subject: "CN=NeoPBX"}
	if got := w.certDetails(certs.Status{PublicHost: "desk.fernhill.example", Active: cert})["host"]; got != "desk.fernhill.example" {
		t.Errorf("with a public host: %q", got)
	}
	if got := w.certDetails(certs.Status{Active: cert})["host"]; got != "pbx.fernhill.example" {
		t.Errorf("without a public host: %q", got)
	}
	if got := w.certDetails(certs.Status{Active: &certs.Info{Subject: "CN=NeoPBX"}})["host"]; got != "CN=NeoPBX" {
		t.Errorf("without names: %q", got)
	}
}

func TestAFilterByCodesAndOneDetailKeepsOneTrunksEvents(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)
	write := func(code, trunk string) {
		at = at.Add(time.Minute)
		if err := Write(ctx, db, code, map[string]string{"trunk_id": trunk, "name": "Line " + trunk, "registration": ""}, at); err != nil {
			t.Fatal(err)
		}
	}
	write(CodeTrunkDown, "5")
	write(CodeTrunkDown, "15")
	write(CodeTrunkUp, "5")
	write(CodeServerStarted, "5")
	f := Filter{Codes: []string{CodeTrunkUp, CodeTrunkDown}, DetailKey: "trunk_id", DetailValue: "5"}
	if got := codes(t, db, f); !eq(got, []string{CodeTrunkDown, CodeTrunkUp}) {
		t.Errorf("trunk 5: %v", got)
	}
	f.DetailValue = "1"
	if got := codes(t, db, f); len(got) != 0 {
		t.Errorf("trunk 1 matched part of another id: %v", got)
	}
	f.DetailValue = "1_"
	if got := codes(t, db, f); len(got) != 0 {
		t.Errorf("a wildcard in the value matched: %v", got)
	}
}

// After a restart the watcher starts from each line's last state in the
// log: a line still down writes no second trunk.down, a line that came
// back writes trunk.up, and LastTrunkStates names each line's last change
// (#876).
func TestARestartDoesNotWriteALinesStateAgain(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	trunk := func(id, state, reg string) events.Event {
		return events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeTrunk,
			Trunk: &live.Trunk{ID: id, Name: "Line " + id, State: state, Registration: reg}}}
	}
	before := &Watcher{DB: db, Now: func() time.Time { at = at.Add(time.Minute); return at }}
	for _, ev := range []events.Event{
		trunk("1", live.TrunkUp, "Registered"), trunk("1", live.TrunkDown, "Rejected"),
		trunk("2", live.TrunkUp, "Registered"), trunk("2", live.TrunkDown, "Rejected"),
		trunk("2", live.TrunkUp, "Registered"),
	} {
		before.Observe(ctx, ev)
	}
	marks, err := LastTrunkStates(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(marks) != 2 || marks["1"].State != live.TrunkDown || !marks["1"].At.Equal(at.Add(-2*time.Minute)) ||
		marks["2"].State != live.TrunkUp || !marks["2"].At.Equal(at) {
		t.Errorf("last states %+v (now %s)", marks, at)
	}
	after := &Watcher{DB: db}
	after.loadTrunks(ctx)
	// Line 1 is still down, line 2 went down while the server was away.
	after.Observe(ctx, trunk("1", live.TrunkDown, "Rejected"))
	after.Observe(ctx, trunk("2", live.TrunkDown, "Rejected"))
	if got := codes(t, db, Filter{}); !eq(got, []string{CodeTrunkDown, CodeTrunkDown, CodeTrunkUp, CodeTrunkDown}) {
		t.Errorf("events %v", got)
	}
}

// A line's change keeps whether the provider answered Asterisk's checks,
// so its history tells a provider that does not answer from a refused
// sign-in, both of which Asterisk calls Rejected (#877).
func TestATrunkChangeKeepsWhetherTheProviderAnswered(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	w := &Watcher{DB: db}
	no := false
	for _, tr := range []*live.Trunk{
		{ID: "1", Name: "Line 1", State: live.TrunkUp, Registration: "Registered"},
		{ID: "1", Name: "Line 1", State: live.TrunkDown, Registration: "Rejected", Reachable: &no},
	} {
		w.Observe(ctx, events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeTrunk, Trunk: tr}})
	}
	list, _, err := List(ctx, db, Filter{Codes: []string{CodeTrunkDown}}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Details["reachable"] != "false" || list[0].Details["registration"] != "Rejected" {
		t.Errorf("events %+v", list)
	}
}

func TestTheWatcherWritesAWrongClockAndAFullRecordingStorageOnce(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	w := &Watcher{DB: db}
	checked := httpx.TimeOf(time.Now())
	clock := func(st timesync.Status) events.Event {
		st.LastCheckAt = checked
		return events.Event{Type: ClockChecked, Payload: st}
	}
	right := clock(timesync.Status{NTPServer: "ntp.example", Synced: true})
	wrong := clock(timesync.Status{NTPServer: "ntp.example", OffsetMS: -312400})
	silent := clock(timesync.Status{LastError: "no answer"})
	full := events.Event{Type: RecordingStorageFull, Data: map[string]string{"reason": "quota"}}
	for _, ev := range []events.Event{right, silent, wrong, silent, wrong, right, full, full, {Type: RecordingStorageFixed}} {
		w.Observe(ctx, ev)
	}
	if got := codes(t, db, Filter{}); !eq(got, []string{CodeClockWrong, CodeClockOK, CodeRecordingFull, CodeRecordingRoom}) {
		t.Errorf("events %v", got)
	}
	list, _, err := List(ctx, db, Filter{Codes: []string{CodeClockWrong}}, 1, 0)
	if err != nil || len(list) != 1 || list[0].Details["seconds"] != "312.4" {
		t.Errorf("the wrong clock: %+v %v", list, err)
	}
}

// Every certificate the server uses is named before it ends, a week and a
// day before, and once it has ended; a restart names none again, and a
// renewed one starts over.
func TestTheEndOfEachCertificateIsWrittenAtEachReminderOnce(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now := start
	end, ca := start.Add(40*24*time.Hour), start.Add(30*24*time.Hour)
	newWatcher := func() *Watcher {
		return &Watcher{DB: db, Now: func() time.Time { return now },
			Authority: func(context.Context) (string, time.Time, bool) { return "dc.fernhill.example", ca, true }}
	}
	w := newWatcher()
	at := func(day int) []string {
		t.Helper()
		if _, err := Purge(ctx, db); err != nil {
			t.Fatal(err)
		}
		now = start.Add(time.Duration(day) * 24 * time.Hour)
		st := certs.Status{Source: certs.SourceUploaded, ActiveSource: certs.SourceUploaded, PublicHost: "pbx.fernhill.example",
			WarnDays: 21, WarnWithin: 21 * 24 * time.Hour, Active: &certs.Info{NotAfter: end}}
		if now.After(end) {
			st.ActiveSource, st.Active = certs.SourceSelfSigned, &certs.Info{NotAfter: now.Add(300 * 24 * time.Hour)}
			st.Sources = []certs.SourceStatus{{Source: certs.SourceUploaded, Certificate: &certs.Info{NotAfter: end}, ErrorCode: certs.ProblemExpired}}
		}
		w.checkEnds(ctx, st)
		w.checkEnds(ctx, st)
		return codes(t, db, Filter{})
	}
	for _, c := range []struct {
		day  int
		want []string
	}{
		{5, nil}, {9, []string{CodeAuthorityExpiring}}, {19, []string{CodeCertificateExpiring}}, {22, nil},
		{23, []string{CodeAuthorityExpiring}}, {29, []string{CodeAuthorityExpiring}}, {31, []string{CodeAuthorityExpiring}},
		{33, []string{CodeCertificateExpiring}}, {39, []string{CodeCertificateExpiring}}, {41, []string{CodeCertificateExpiring}}, {50, nil},
	} {
		if c.day == 22 {
			w = newWatcher()
		}
		if got := at(c.day); !eq(got, c.want) {
			t.Errorf("day %d wrote %v, want %v", c.day, got, c.want)
		}
	}
	end = now.Add(10 * 24 * time.Hour)
	if got := at(50); !eq(got, []string{CodeCertificateExpiring}) {
		t.Errorf("another certificate wrote %v", got)
	}
}
