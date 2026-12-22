package conferences

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// listCaller notes who a schedule called.
type listCaller struct{ calls []engine.ConferenceCall }

func (c *listCaller) ConferenceCallIn(_ context.Context, _ string, req engine.ConferenceCall) (string, error) {
	c.calls = append(c.calls, req)
	return "c1", nil
}

var opens = time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)

// planned is a room that opens at opens and calls extension 202 and a
// number, set up by an owner with extension 201.
type planned struct {
	*fixture
	account, ext, other int64
	room                int64
}

func newPlanned(t *testing.T, change ...func(*Input)) *planned {
	t.Helper()
	p := &planned{fixture: newFixture(t, storetest.Migrated(t))}
	now := store.TimeValue(opens.Add(-24 * time.Hour))
	var err error
	if p.account, err = p.db.Insert(p.ctx, `INSERT INTO accounts (username, first_name, password_hash, system_role, created_at, updated_at)
		VALUES ('olga', 'Olga Owner', '', 'owner', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := p.try(func(tx *store.Tx) error {
		if p.ext, err = p.calls.CreateExtension(p.ctx, tx, calling.Extension{Number: "201", DepartmentID: p.main, Name: "Olga", Enabled: true, AccountID: &p.account}); err != nil {
			return err
		}
		p.other, err = p.calls.CreateExtension(p.ctx, tx, calling.Extension{Number: "202", DepartmentID: p.main, Name: "Bob", Enabled: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	in := Input{Number: str("800"), Name: str("Weekly call"), OpensAt: str(opens.Format(time.RFC3339)),
		CallList: &[]CallListEntry{{ExtensionID: idText(p.other)}, {Number: "+493023125990", Name: "Dana", Role: "moderator"}}}
	for _, fn := range change {
		fn(&in)
	}
	x := NewRoom()
	x.DepartmentID = idText(p.main)
	pc, err := Apply(&x, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := Plan(nil, &x, p.owner()); err != nil {
		t.Fatal(err)
	}
	if err := p.try(func(tx *store.Tx) error {
		p.room, err = p.s.Create(p.ctx, tx, x, pc)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *planned) owner() Planner { return Planner{AccountID: p.account, ExtensionID: idText(p.ext)} }

func (p *planned) callOut(at time.Time) []engine.ConferenceCall {
	p.t.Helper()
	c := &listCaller{}
	if err := p.s.CallOut(p.ctx, c, at); err != nil {
		p.t.Fatal(err)
	}
	return c.calls
}

// audited counts the audit entries of an action, with a reason when given.
func (p *planned) audited(action, reason string) int {
	p.t.Helper()
	var n int
	if err := p.db.QueryRow(p.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ? AND details LIKE ?`, action, "%"+reason+"%").Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

func (p *planned) exec(q string, args ...any) {
	p.t.Helper()
	if _, err := p.db.Exec(p.ctx, q, args...); err != nil {
		p.t.Fatal(err)
	}
	p.s.Changed()
}

func TestAScheduledRoomCallsItsPeopleOnceWhenItOpens(t *testing.T) {
	p := newPlanned(t)
	if got := p.callOut(opens.Add(-time.Second)); len(got) != 0 {
		t.Fatalf("called before it opened: %+v", got)
	}
	got := p.callOut(opens.Add(3 * time.Second))
	want := []engine.ConferenceCall{
		{ExtensionID: idText(p.other), AsExtensionID: idText(p.ext), Role: engine.ConferenceParticipant, Scheduled: true},
		{Number: "+493023125990", Name: "Dana", AsExtensionID: idText(p.ext), Role: engine.ConferenceModerator, Scheduled: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("called %+v, want %+v", got, want)
	}
	// Not again, also not by a server that starts fresh
	p.s.Invalidate()
	if got := p.callOut(opens.Add(time.Minute)); len(got) != 0 {
		t.Errorf("called twice: %+v", got)
	}
	if p.audited("conference.called_out", "+493023125990") != 1 {
		t.Error("the audit log does not name who was called")
	}
	// A new opening time calls them again
	x, err := Get(p.ctx, p.db, p.room)
	if err != nil {
		t.Fatal(err)
	}
	before := x
	pc, _ := Apply(&x, Input{OpensAt: str(opens.Add(time.Hour).Format(time.RFC3339))})
	if err := Plan(&before, &x, p.owner()); err != nil {
		t.Fatal(err)
	}
	if err := p.try(func(tx *store.Tx) error { return p.s.Update(p.ctx, tx, x, pc) }); err != nil {
		t.Fatal(err)
	}
	if got := p.callOut(opens.Add(time.Hour)); len(got) != 2 {
		t.Errorf("the next opening called %d people", len(got))
	}
}

// A schedule never calls anyone once the person who set it up may not.
func TestAScheduleCallsNobodyWithoutItsPersonsRights(t *testing.T) {
	for name, c := range map[string]struct {
		change func(p *planned)
		reason string
	}{
		"the account is disabled": {func(p *planned) { p.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ?`, p.account) }, "permission"},
		"the account lost its role": {func(p *planned) {
			p.exec(`UPDATE accounts SET system_role = '' WHERE id = ?`, p.account)
		}, "permission"},
		"the account is deleted": {func(p *planned) {
			p.exec(`UPDATE extensions SET account_id = NULL WHERE id = ?`, p.ext)
			p.exec(`DELETE FROM accounts WHERE id = ?`, p.account)
		}, "account"},
		"the extension is switched off":       {func(p *planned) { p.exec(`UPDATE extensions SET enabled = 0 WHERE id = ?`, p.ext) }, "extension"},
		"the extension is someone else's now": {func(p *planned) { p.exec(`UPDATE extensions SET account_id = NULL WHERE id = ?`, p.ext) }, "extension"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlanned(t)
			c.change(p)
			if got := p.callOut(opens); len(got) != 0 {
				t.Fatalf("called %+v", got)
			}
			if p.audited("conference.call_out_refused", c.reason) != 1 {
				t.Error("the audit log does not say why nobody was called")
			}
		})
	}
}

func TestAScheduleKeepsToTheTimeAndTheLimitPerDay(t *testing.T) {
	p := newPlanned(t)
	if got := p.callOut(opens.Add(callOutGrace + time.Second)); len(got) != 0 {
		t.Errorf("a server that was down called %d people long after the opening", len(got))
	}
	p = newPlanned(t)
	if err := p.try(func(tx *store.Tx) error {
		return p.s.SaveSettings(p.ctx, tx, Settings{MaxParticipants: 20, MaxScheduledCalls: 1})
	}); err != nil {
		t.Fatal(err)
	}
	if got := p.callOut(opens); len(got) != 1 {
		t.Errorf("%d people called with a limit of one", len(got))
	}
	if left, err := callsLeft(p.ctx, p.db, p.main, opens.Add(23*time.Hour)); err != nil || left != 0 {
		t.Errorf("%d calls left on the same day (%v)", left, err)
	}
	if left, err := callsLeft(p.ctx, p.db, p.main, opens.Add(25*time.Hour)); err != nil || left != 1 {
		t.Errorf("%d calls left a day later (%v)", left, err)
	}
	// The server's size limit holds for every room
	if r, _, err := p.s.ConferenceRoom(p.ctx, idText(p.room)); err != nil || r.MaxParticipants != 20 {
		t.Errorf("the engine lets %d people in (%v)", r.MaxParticipants, err)
	}
	if err := p.fixture.update(p.room, Input{Name: str("Renamed")}); err != nil {
		t.Errorf("a room from before the limit cannot be renamed: %v", err)
	}
	if err := p.fixture.update(p.room, Input{MaxParticipants: num(60)}); !errors.Is(err, ErrSizeLimited) {
		t.Errorf("a room past the limit: %v", err)
	}
}

func num(n int) *int { return &n }

func TestACallListTakesOnlyPeopleARoomMayCall(t *testing.T) {
	p := newPlanned(t)
	for name, c := range map[string]struct {
		list []CallListEntry
		want error
	}{
		"an emergency number":    {[]CallListEntry{{Number: "112"}}, ErrCallListNumber},
		"a help line":            {[]CallListEntry{{Number: "116 123"}}, ErrCallListNumber},
		"no number":              {[]CallListEntry{{Number: "sip:x@example.org"}}, ErrCallListInvalid},
		"nobody":                 {[]CallListEntry{{}}, ErrCallListInvalid},
		"both":                   {[]CallListEntry{{ExtensionID: idText(p.other), Number: "+493023125990"}}, ErrCallListInvalid},
		"an unknown extension":   {[]CallListEntry{{ExtensionID: "999"}}, ErrCallListInvalid},
		"the same person twice":  {[]CallListEntry{{ExtensionID: idText(p.other)}, {ExtensionID: idText(p.other)}}, ErrCallListInvalid},
		"a role nobody can have": {[]CallListEntry{{Number: "+493023125990", Role: "owner"}}, ErrCallListInvalid},
	} {
		if err := p.fixture.update(p.room, Input{CallList: &c.list}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if err := p.fixture.update(p.room, Input{OpensAt: str("")}); !errors.Is(err, ErrCallListStart) {
		t.Errorf("a list without an opening time: %v", err)
	}
	// Whoever changes who is called or when answers for the calls; numbers
	// need their extension
	x, err := Get(p.ctx, p.db, p.room)
	if err != nil {
		t.Fatal(err)
	}
	renamed := x
	renamed.Name = "Other"
	if err := Plan(&x, &renamed, Planner{AccountID: 99}); err != nil || renamed.callOutAccount != p.account {
		t.Errorf("a rename by someone else took the calls over: %d (%v)", renamed.callOutAccount, err)
	}
	moved := x
	if _, err := Apply(&moved, Input{OpensAt: str(opens.Add(time.Hour).Format(time.RFC3339))}); err != nil {
		t.Fatal(err)
	}
	if err := Plan(&x, &moved, Planner{AccountID: 99}); !errors.Is(err, ErrCallOutExtension) {
		t.Errorf("someone without an extension moved the calls: %v", err)
	}
	if err := Plan(&x, &moved, Planner{AccountID: 99, ExtensionID: "7"}); err != nil || moved.callOutAccount != 99 || moved.CallOutExtensionID != "7" {
		t.Errorf("the calls are not those of whoever moved them: %+v (%v)", moved, err)
	}
}
