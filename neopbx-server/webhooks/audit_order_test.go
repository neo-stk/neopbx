package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// openAudit is a transaction that wrote an audit entry and waits for the
// test to commit or roll it back.
type openAudit struct {
	id   int64
	end  chan bool // true commits, false rolls back
	done chan error
}

var errRollBack = errors.New("rolled back by the test")

// beginAudit writes an audit entry in a transaction it keeps open.
func beginAudit(t *testing.T, db *store.DB, action string) *openAudit {
	t.Helper()
	o := &openAudit{end: make(chan bool), done: make(chan error, 1)}
	written := make(chan error, 1)
	go func() {
		o.done <- db.InTx(context.Background(), func(tx *store.Tx) error {
			err := auditlog.Write(context.Background(), tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetType: "trunk", TargetID: "1"})
			if err == nil {
				err = tx.QueryRow(context.Background(), `SELECT MAX(id) FROM audit_log`).Scan(&o.id)
			}
			written <- err
			if err != nil {
				return err
			}
			if !<-o.end {
				return errRollBack
			}
			return nil
		})
	}()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case o.end <- false:
			<-o.done
		default:
		}
	})
	return o
}

func (o *openAudit) finish(t *testing.T, commit bool) {
	t.Helper()
	o.end <- commit
	if err := <-o.done; err != nil && !(errors.Is(err, errRollBack) && !commit) {
		t.Fatal(err)
	}
}

// writeAudit writes an audit entry in a transaction of its own.
func writeAudit(t *testing.T, db *store.DB, action string) {
	t.Helper()
	if err := auditlog.Write(context.Background(), db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetType: "trunk", TargetID: "1"}); err != nil {
		t.Fatal(err)
	}
}

// auditEvents counts the audit.entry events queued per audit entry id.
func auditEvents(t *testing.T, db *store.DB) map[string]int {
	t.Helper()
	rows, err := db.Query(context.Background(), `SELECT body FROM webhook_events WHERE type = ?`, TypeAuditEntry)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			t.Fatal(err)
		}
		var r auditlog.Row
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatal(err)
		}
		out[r.ID]++
	}
	return out
}

// checkOnce fails unless each of the entries was sent exactly once and
// nothing else was sent.
func checkOnce(t *testing.T, db *store.DB, ids ...int64) {
	t.Helper()
	got := auditEvents(t, db)
	for _, id := range ids {
		if n := got[idString(id)]; n != 1 {
			t.Errorf("entry %d was sent %d times, want once (all: %v)", id, n, got)
		}
	}
	if len(got) != len(ids) {
		t.Errorf("sent %v, want exactly %v", got, ids)
	}
}

func idString(id int64) string { return *idText(&id) }

func lastAuditID(t *testing.T, db *store.DB) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(context.Background(), `SELECT MAX(id) FROM audit_log`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// auditFeedRig is a service on a migrated PostgreSQL database with a
// webhook for every audit entry and the feed's cursor set. SQLite has one
// writer at a time, so an entry there always commits before any entry
// with a higher id is written: the feed cannot pass one by.
func auditFeedRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t, storetest.PostgresMigrated(t))
	r.create("Audit", newReceiver(t).URL, []string{TypeAuditEntry}, 0)
	r.s.FollowAudit(context.Background()) // sets the cursor
	return r
}

// #532: the entry of a transaction that commits after one with a higher
// id is still sent, once.
func TestTheAuditFeedSendsAnEntryCommittedAfterAHigherOne(t *testing.T) {
	r := auditFeedRig(t)
	ctx := context.Background()
	a := beginAudit(t, r.db, "trunk.updated")
	writeAudit(t, r.db, "trunk.created")
	b := lastAuditID(t, r.db)
	if b <= a.id {
		t.Fatalf("ids %d and %d are not in the order the test needs", a.id, b)
	}
	r.s.FollowAudit(ctx)
	checkOnce(t, r.db, b)
	a.finish(t, true)
	r.s.FollowAudit(ctx)
	r.s.FollowAudit(ctx)
	checkOnce(t, r.db, a.id, b)
}

// A transaction open across many reads of the feed still gets its entry
// sent once when it commits, and the entries around it once each, also
// while another one stays open.
func TestTheAuditFeedWaitsForALongTransaction(t *testing.T) {
	r := auditFeedRig(t)
	ctx := context.Background()
	a := beginAudit(t, r.db, "trunk.updated")
	longer := beginAudit(t, r.db, "trunk.updated")
	var ids []int64
	for range 10 {
		writeAudit(t, r.db, "trunk.created")
		ids = append(ids, lastAuditID(t, r.db))
		r.s.FollowAudit(ctx)
	}
	checkOnce(t, r.db, ids...)
	a.finish(t, true)
	ids = append(ids, a.id)
	for range 3 {
		r.s.FollowAudit(ctx)
	}
	checkOnce(t, r.db, ids...)
	longer.finish(t, true)
	ids = append(ids, longer.id)
	for range 3 {
		r.s.FollowAudit(ctx)
	}
	checkOnce(t, r.db, ids...)
	if c := savedAuditCursor(t, r); len(c.Gaps) != 0 {
		t.Errorf("still waits for %+v", c.Gaps)
	}
}

// A feed that starts again (a restart of the server) reads its gaps from
// the saved cursor: the late entry is sent once and nothing it sent
// before goes out again.
func TestTheAuditFeedSendsNothingTwiceAcrossARestart(t *testing.T) {
	r := auditFeedRig(t)
	ctx := context.Background()
	a := beginAudit(t, r.db, "trunk.updated")
	writeAudit(t, r.db, "trunk.created")
	b := lastAuditID(t, r.db)
	r.s.FollowAudit(ctx)
	checkOnce(t, r.db, b)

	again := newRig(t, r.db)
	again.s.FollowAudit(ctx)
	checkOnce(t, r.db, b)
	a.finish(t, true)
	writeAudit(t, r.db, "trunk.deleted")
	c := lastAuditID(t, r.db)
	again.s.FollowAudit(ctx)
	again.s.FollowAudit(ctx)
	checkOnce(t, r.db, a.id, b, c)
}

// The id of a transaction that rolled back is waited for only until every
// transaction open when it was passed by has ended.
func TestTheAuditFeedStopsWaitingForARollback(t *testing.T) {
	r := auditFeedRig(t)
	ctx := context.Background()
	a := beginAudit(t, r.db, "trunk.updated")
	writeAudit(t, r.db, "trunk.created")
	b := lastAuditID(t, r.db)
	r.s.FollowAudit(ctx)
	r.s.FollowAudit(ctx)
	if c := savedAuditCursor(t, r); len(c.Gaps) != 1 || c.Gaps[0].ID != a.id {
		t.Fatalf("waits for %+v, want entry %d", c.Gaps, a.id)
	}
	a.finish(t, false)
	r.s.FollowAudit(ctx)
	if c := savedAuditCursor(t, r); len(c.Gaps) != 0 || c.After != b {
		t.Errorf("cursor %+v, want after %d without gaps", c, b)
	}
	checkOnce(t, r.db, b)
}

func savedAuditCursor(t *testing.T, r *rig) auditCursor {
	t.Helper()
	raw, _, err := r.db.GetConfig(context.Background(), auditCursorKey)
	if err != nil {
		t.Fatal(err)
	}
	return readAuditCursor(raw)
}
