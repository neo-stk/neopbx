package voicemail

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// In multi-company mode the mail about a new message of a shared box goes
// to the members of the box's company only (#766).
func TestANewMessageMailsNoMemberOfAnotherCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now := store.TimeValue(start)
		insert := func(query string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, query, args...)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		other := insert(`INSERT INTO departments (name, created_at, updated_at) VALUES ('Company B', ?, ?)`, now, now)
		person := func(name, number string, dept int64) int64 {
			account := insert(`INSERT INTO accounts (username, email, created_at, updated_at) VALUES (?, ?, ?, ?)`,
				name, name+"@example.org", now, now)
			exec(`INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, account, dept, now)
			return insert(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
				number, dept, account, name, now, now)
		}
		ana := person("ana", "201", 1)
		carl := person("carl", "301", other)
		box := insert(`INSERT INTO voicemail_boxes (kind, department_id, name, created_at, updated_at) VALUES ('shared', 1, 'Team', ?, ?)`, now, now)
		for _, ext := range []int64{ana, carl} {
			exec(`INSERT INTO voicemail_box_members (box_id, extension_id) VALUES (?, ?)`, box, ext)
		}
		b, err := GetBox(ctx, db, box)
		if err != nil {
			t.Fatal(err)
		}
		to := func() []string {
			t.Helper()
			list, err := recipients(ctx, db, b)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, r := range list {
				out = append(out, r.address)
			}
			slices.Sort(out)
			return out
		}
		if got := to(); !slices.Equal(got, []string{"ana@example.org", "carl@example.org"}) {
			t.Errorf("with one company the mail goes to %v", got)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		if got := to(); !slices.Equal(got, []string{"ana@example.org"}) {
			t.Errorf("in multi-company mode the mail goes to %v, want ana alone", got)
		}
	})
}

// In multi-company mode the code that leaves a message reaches the boxes of
// the caller's own company; a number of another one is an unknown number.
func TestTheCodeToLeaveAMessageStaysInTheCompany(t *testing.T) {
	routing := &engine.Routing{MultiCompany: true, Departments: map[engine.Ref]string{},
		DepartmentKinds: map[engine.DestinationKind]bool{KindVoicemail: true}}
	h := newHarnessWith(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: routing} })
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carl, _ := h.extension("301", "Carl Example", "c1", fake.Behaviour{})
	routing.Departments[engine.Ref{Kind: KindVoicemail, ID: idText(h.box(bob).ID)}] = "1"
	routing.Departments[engine.Ref{Kind: KindVoicemail, ID: idText(h.box(carl).ID)}] = "2"
	for i, number := range []string{"301", "999"} { // another company's, nobody's
		a1.Dial("*4" + number)
		h.advance(6 * time.Second)
		rec, ok := h.journal.Get([]string{"c1", "c2"}[i])
		if !ok || rec.Outcome != engine.OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated || !rec.AnsweredAt.IsZero() || len(rec.Segments) != 0 {
			t.Fatalf("*4%s: %+v", number, rec)
		}
	}
	a1.Dial("*4202")
	h.advance(6 * time.Second)
	if !h.recordingStarted("c3") {
		t.Fatalf("no message in the own company: %v", h.ast.Actions())
	}
}
