package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// rejectRows makes the database refuse new recordings until the returned
// function is called.
func (h *harness) rejectRows() (accept func()) {
	h.t.Helper()
	if _, err := h.db.Exec(h.t.Context(), `CREATE TRIGGER no_rows BEFORE INSERT ON recordings BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		h.t.Fatal(err)
	}
	return func() {
		if _, err := h.db.Exec(h.t.Context(), `DROP TRIGGER no_rows`); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *harness) wavFiles() (out []string) {
	_ = filepath.WalkDir(h.svc.Dir(), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// A row the database refused at the start and in the queue is written once
// it takes rows again, with its end, before the file is made: no file is on
// the server that no row names, and nobody hears of a recording that has
// none (#2803).
func TestARecordingWithoutARowWaitsForIt(t *testing.T) {
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, nil)
	a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	var ready []string
	h.svc.SetReady(func(_ context.Context, id string) { ready = append(ready, id) })
	accept := h.rejectRows()
	a.Dial("202")
	h.settle()
	b.Answer()
	h.advance(5 * time.Second)
	a.HangUp()
	h.advance(5 * time.Second)
	if files := h.wavFiles(); len(files) != 0 || len(ready) != 0 {
		t.Fatalf("files %v, ready %v without a row", files, ready)
	}
	// Nobody can delete it before it has a row, and trying stops nothing
	for id := range h.svc.pend {
		if err := h.svc.Remove(t.Context(), Row{ID: id}); !errors.Is(err, ErrRecordingNotFound) {
			t.Errorf("deleted without a row: %v", err)
		}
	}
	accept()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].EndedAt == nil || len(ready) != 1 || len(h.wavFiles()) != 1 {
		t.Fatalf("rows %+v, ready %v, files %v", rows, ready, h.wavFiles())
	}
	h.assertClean()
	if err := h.svc.Remove(t.Context(), rows[0]); err != nil || len(h.wavFiles()) != 0 || len(h.recordings()) != 0 {
		t.Errorf("deleted once it had one: %v, files %v", err, h.wavFiles())
	}
}

// The end of a recording whose row came only from the queue reaches the row,
// also when the engine wrote the end before there was one (#2803).
func TestTheEndReachesARowThatCameLate(t *testing.T) {
	h := newEngineHarness(t, nil, nil)
	at := h.clk.Now()
	m := started{ID: newID(), CallID: "c1", At: at, Tracks: []string{"rec-x-m"}}
	e := ended{ID: m.ID, At: at.Add(time.Second), LimitMS: 700, Tracks: []trackInfo{{Name: "rec-x-m"}}}
	h.svc.saveEnd(&e)
	h.svc.enqueue(m)
	h.svc.enqueue(e)
	h.svc.Sync(t.Context())
	var state string
	var limit int64
	if err := h.db.QueryRow(t.Context(), `SELECT state, limit_ms FROM recordings WHERE id = ?`, m.ID).Scan(&state, &limit); err != nil {
		t.Fatal(err)
	}
	if state != StateProcessing || limit != 700 {
		t.Errorf("state %s, limit %d", state, limit)
	}
}

// A recording deleted before its file was made leaves no file.
func TestADeletedRecordingGetsNoFile(t *testing.T) {
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, nil)
	a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	var ready []string
	h.svc.SetReady(func(_ context.Context, id string) { ready = append(ready, id) })
	a.Dial("202")
	h.settle()
	b.Answer()
	h.advance(5 * time.Second)
	for _, r := range h.recordings() {
		if err := h.svc.Remove(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	a.HangUp()
	h.advance(5 * time.Second)
	if files := h.wavFiles(); len(files) != 0 || len(ready) != 0 {
		t.Errorf("files %v, ready %v of a deleted recording", files, ready)
	}
	h.assertClean()
}

// The limit of a room's recording does not hold the engine while the
// database stalls.
func TestALimitDoesNotWaitForTheDatabase(t *testing.T) {
	h := newEngineHarness(t, nil, nil)
	release := make(chan struct{})
	defer h.db.SetQueryHook(func(_ context.Context, query string) {
		if strings.HasPrefix(query, "UPDATE recordings SET limit_ms") {
			<-release
		}
	})()
	done := make(chan struct{})
	go func() { h.svc.saveLimit(roomLimit{ID: "x", LimitMS: 5}); close(done) }()
	select {
	case <-done:
	case <-time.After(rowWriteTimeout + 3*time.Second):
		t.Error("the limit waits for the database")
	}
	close(release)
	<-done
}
