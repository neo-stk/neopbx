package recording

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Kept for less than before is what a call would show, whichever rule it was
// about: a rule that takes calls from one that keeps them longer counts, and
// two that never meet do not (#2866).
func TestAChangeOfTheRulesThatKeepsACallForLess(t *testing.T) {
	rule := func(id, applies, target string, days int, change ...func(*Rule)) Rule {
		r := Rule{ID: id, Enabled: true, AppliesTo: applies, TargetID: target, Direction: DirectionAll, Mode: ModeAlways, RetentionDays: days}
		if applies == AppliesDepartment {
			r.DepartmentID, r.TargetID = target, ""
		}
		for _, fn := range change {
			fn(&r)
		}
		return r
	}
	in := func(dept string) func(*Rule) { return func(r *Rule) { r.DepartmentID = dept } }
	to := func(direction string) func(*Rule) { return func(r *Rule) { r.Direction = direction } }
	at := func(position int) func(*Rule) { return func(r *Rule) { r.Position = position } }
	mode := func(m string) func(*Rule) { return func(r *Rule) { r.Mode = m } }
	off := func(r *Rule) { r.Enabled = false }
	long := rule("1", AppliesServer, "", 3650)
	const setting = 90
	for _, c := range []struct {
		name          string
		rules         []Rule
		before, after *Rule
		want          *Kept
	}{
		{"a new rule for a department with fewer days", []Rule{long}, nil, new(rule("", AppliesDepartment, "10", 180)), &Kept{3650, 180}},
		{"one without days", []Rule{long}, nil, new(rule("", AppliesExtension, "1", 0, in("10"))), &Kept{3650, 90}},
		{"one for a queue", []Rule{long}, nil, new(rule("", AppliesQueue, "5", 120)), &Kept{3650, 120}},
		{"one for a line", []Rule{long}, nil, new(rule("", AppliesTrunk, "7", 120)), &Kept{3650, 120}},
		{"one that never records", []Rule{long}, nil, new(rule("", AppliesExtension, "1", 0, mode(ModeNever))), &Kept{3650, 90}},
		{"one that keeps longer", []Rule{rule("1", AppliesServer, "", 100)}, nil, new(rule("", AppliesDepartment, "10", 200)), nil},
		{"fewer days than the setting, more than the rule it takes from", []Rule{rule("1", AppliesServer, "", 7)}, nil, new(rule("", AppliesDepartment, "10", 30)), nil},
		{"one that keeps for ever", []Rule{long}, nil, new(rule("", AppliesDepartment, "10", 36500)), nil},
		{"one that is off", []Rule{long}, nil, new(rule("", AppliesDepartment, "10", 7, off)), nil},
		{"one of the same kind behind it", []Rule{long}, nil, new(rule("", AppliesServer, "", 7)), nil},
		{"one of the same kind before it", []Rule{rule("1", AppliesServer, "", 3650, at(5))}, nil, new(rule("", AppliesServer, "", 180)), &Kept{3650, 180}},
		{"other directions", []Rule{rule("1", AppliesServer, "", 3650, to(DirectionInbound))}, nil, new(rule("", AppliesDepartment, "10", 100, to(DirectionOutbound))), nil},
		{"a call between two departments", []Rule{rule("1", AppliesDepartment, "20", 3650)}, nil, new(rule("", AppliesDepartment, "10", 100)), &Kept{3650, 100}},
		{"behind the other department's", []Rule{rule("1", AppliesDepartment, "20", 3650)}, nil, new(rule("", AppliesDepartment, "10", 100, at(1))), nil},
		{"another line", []Rule{rule("1", AppliesTrunk, "7", 3650)}, nil, new(rule("", AppliesTrunk, "8", 100)), nil},
		{"a more specific rule keeps its calls", []Rule{rule("1", AppliesQueue, "5", 3650)}, nil, new(rule("", AppliesServer, "", 100)), nil},
		{"emergency calls only", []Rule{long}, nil, new(rule("", AppliesServer, "", 100, to(DirectionEmergency))), nil},
		{"moved before the longer one", []Rule{rule("1", AppliesTrunk, "7", 3650, at(1)), rule("2", AppliesTrunk, "7", 100, at(2))},
			new(rule("2", AppliesTrunk, "7", 100, at(2))), new(rule("2", AppliesTrunk, "7", 100)), &Kept{3650, 100}},
		{"moved behind it", []Rule{rule("1", AppliesTrunk, "7", 3650, at(5)), rule("2", AppliesTrunk, "7", 100)},
			new(rule("2", AppliesTrunk, "7", 100)), new(rule("2", AppliesTrunk, "7", 100, at(9))), nil},
		{"the longer one moved behind", []Rule{rule("1", AppliesTrunk, "7", 3650), rule("2", AppliesTrunk, "7", 100, at(2))},
			new(rule("1", AppliesTrunk, "7", 3650)), new(rule("1", AppliesTrunk, "7", 3650, at(3))), &Kept{3650, 100}},
		{"a call through two queues", []Rule{rule("1", AppliesQueue, "5", 3650, at(1)), rule("2", AppliesQueue, "6", 100, at(2))},
			new(rule("2", AppliesQueue, "6", 100, at(2))), new(rule("2", AppliesQueue, "6", 100)), &Kept{3650, 100}},
		{"switched on", []Rule{long, rule("2", AppliesDepartment, "10", 180, off)},
			new(rule("2", AppliesDepartment, "10", 180, off)), new(rule("2", AppliesDepartment, "10", 180)), &Kept{3650, 180}},
		{"for another extension", []Rule{rule("1", AppliesExtension, "1", 3650, in("10"))},
			new(rule("1", AppliesExtension, "1", 3650, in("10"))), new(rule("1", AppliesExtension, "2", 3650, in("10"))), &Kept{3650, 90}},
		{"deleted, a longer one takes over", []Rule{long, rule("2", AppliesDepartment, "10", 100)}, new(rule("2", AppliesDepartment, "10", 100)), nil, nil},
		{"deleted, a shorter one takes over", []Rule{rule("1", AppliesServer, "", 100), rule("2", AppliesDepartment, "10", 3650)},
			new(rule("2", AppliesDepartment, "10", 3650)), nil, &Kept{3650, 100}},
		// Agents of 10 are recorded for ten years, everybody else for a
		// hundred days; a call between both is kept as the first rule says
		{"the other party's rule takes over", []Rule{rule("1", AppliesServer, "", 100), rule("2", AppliesDepartment, "10", 3650)},
			new(rule("2", AppliesDepartment, "10", 3650)), new(rule("2", AppliesDepartment, "10", 3650, mode(ModeNever))), &Kept{3650, 100}},
		{"a room's rule", []Rule{rule("1", AppliesConferenceRoom, "3", 3650)}, nil, new(rule("", AppliesConferenceRoom, "4", 100)), nil},
		{"a second one before it", []Rule{rule("1", AppliesConferenceRoom, "3", 3650, at(1))}, nil, new(rule("", AppliesConferenceRoom, "3", 100)), &Kept{3650, 100}},
	} {
		got, less := KeepsLess(c.rules, c.before, c.after, setting)
		if less != (c.want != nil) || less && got != *c.want {
			t.Errorf("%s: %v %+v, want %+v", c.name, less, got, c.want)
		}
	}
}

// Random rules, changes and calls: whenever a call is recorded before and after
// a change and its recording ends sooner, KeepsLess says so.
func TestNoCallIsKeptForLessUnseen(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2866))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	random := func(id string) Rule {
		x := Rule{ID: id, Enabled: r.IntN(5) > 0, Position: r.IntN(3), RetentionDays: []int{0, 7, 100, 3650}[r.IntN(4)],
			AppliesTo: pick(AppliesExtension, AppliesQueue, AppliesTrunk, AppliesDepartment, AppliesServer),
			Direction: pick(DirectionAll, DirectionAll, DirectionExternal, DirectionInbound, DirectionInternal, DirectionEmergency),
			Mode:      pick(ModeAlways, ModeAlways, ModeOnDemand, ModeNever)}
		switch x.AppliesTo {
		case AppliesExtension:
			x.TargetID = pick("1", "2", "3")
			x.DepartmentID = map[string]string{"1": "10", "2": "10", "3": "20"}[x.TargetID]
			x.Protect = r.IntN(4) == 0
		case AppliesQueue, AppliesTrunk:
			x.TargetID = pick("5", "6")
		case AppliesDepartment:
			x.DepartmentID = pick("10", "20")
		}
		return x
	}
	people := []Party{{"1", "10"}, {"2", "10"}, {"3", "20"}, {"4", "10"}, {"5", "20"}, {"6", "30"}}
	checked := 0
	for range 5000 {
		var rules []Rule
		for i := range 1 + r.IntN(5) {
			rules = append(rules, random(fmt.Sprint(i+1)))
		}
		before := rules[r.IntN(len(rules))]
		after := random(before.ID)
		if r.IntN(2) == 0 {
			after = before
			switch r.IntN(4) {
			case 0:
				after.Position = r.IntN(3)
			case 1:
				after.Enabled = !after.Enabled
			case 2:
				after.Mode = pick(ModeAlways, ModeOnDemand, ModeNever)
			case 3:
				after.Direction = pick(DirectionAll, DirectionInbound, DirectionInternal)
			}
		}
		next := append([]Rule{after}, rules...)
		next = append(next[:1], removed(next[1:], before.ID)...)
		sorted := append([]Rule{}, rules...)
		Sort(sorted)
		Sort(next)
		_, less := KeepsLess(rules, &before, &after, 90)
		for range 40 {
			f := Facts{Direction: pick(DirectionInternal, DirectionInbound, DirectionOutbound, DirectionEmergency), TrunkID: pick("", "5", "6", "7")}
			for _, q := range []string{"5", "6", "7"} {
				if r.IntN(3) == 0 {
					f.QueueIDs = append(f.QueueIDs, q)
				}
			}
			for _, i := range r.Perm(len(people))[:1+r.IntN(3)] {
				f.Parties = append(f.Parties, people[i])
			}
			a, b := Decide(sorted, f), Decide(next, f)
			ended := func(x, y int) bool { return Kept{orSetting(x), orSetting(y)}.less() }
			bad := a.Auto && b.Auto && ended(a.RetentionDays, b.RetentionDays)
			for _, p := range f.Parties {
				// Started by hand, and a message a caller leaves
				if x, y := a.Winners[p.ExtensionID], b.Winners[p.ExtensionID]; x != nil && y != nil {
					bad = bad || ended(x.RetentionDays, y.RetentionDays)
				}
			}
			if bad {
				checked++
				if !less {
					t.Fatalf("not seen: %+v\nbefore %+v\nafter %+v\ncall %+v", sorted, before, after, f)
				}
			}
		}
	}
	if checked < 1000 {
		t.Errorf("only %d calls were kept for less", checked)
	}
}

func orSetting(days int) int {
	if days == 0 {
		return 90
	}
	return days
}

func removed(rules []Rule, id string) (out []Rule) {
	for _, r := range rules {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return out
}

// Moving something to another department keeps its calls for less when the rules
// there do, or when nothing is recorded there; a rule of its own, and rules
// that say the same in both, keep it out (#2891).
func TestAMoveToAnotherDepartmentThatKeepsCallsForLess(t *testing.T) {
	rule := func(id, applies, target string, days int, mode string) Rule {
		r := Rule{ID: id, Enabled: true, AppliesTo: applies, TargetID: target, Direction: DirectionAll, Mode: mode, RetentionDays: days}
		if applies == AppliesDepartment {
			r.DepartmentID, r.TargetID = target, ""
		}
		return r
	}
	long, short := rule("1", AppliesDepartment, "10", 3650, ModeAlways), rule("2", AppliesDepartment, "20", 100, ModeAlways)
	line := func(id, target string, days int, mode string) Rule { return rule(id, AppliesTrunk, target, days, mode) }
	outbound := func(r Rule) Rule { r.Direction = DirectionOutbound; return r }
	lines := Moved{TrunkID: "7", ToTrunkID: "8", From: "10", To: "10"}
	both := Moved{TrunkID: "7", ToTrunkID: "8", From: "10", To: "20"}
	extension, queue, number := Moved{ExtensionID: "1", From: "10", To: "20"}, Moved{QueueID: "5", From: "10", To: "20"}, Moved{TrunkID: "7", From: "10", To: "20"}
	back := func(m Moved) Moved { m.From, m.To = m.To, m.From; return m }
	own := rule("3", AppliesExtension, "1", 200, ModeAlways)
	own.DepartmentID = "10"
	for _, c := range []struct {
		name          string
		before, after []Rule // after nil: as before
		move          Moved
		want          *Kept
		unrecorded    bool
	}{
		{"an extension", []Rule{long, short}, nil, extension, &Kept{3650, 100}, false},
		{"back", []Rule{long, short}, nil, back(extension), nil, false},
		{"a queue", []Rule{long, short}, nil, queue, &Kept{3650, 100}, false},
		{"a number", []Rule{long, short}, nil, number, &Kept{3650, 100}, false},
		{"a number back", []Rule{long, short}, nil, back(number), nil, false},
		{"where no rule is", []Rule{long}, nil, extension, &Kept{3650, 90}, true},
		{"where a rule keeps as long and never records", []Rule{long, rule("2", AppliesDepartment, "20", 3650, ModeNever)}, nil, extension, nil, true},
		{"to the first rule", []Rule{short}, nil, back(extension), &Kept{100, 90}, true},
		{"a rule of its own", []Rule{long, short, own}, nil, extension, nil, false},
		{"its own rule stays with the old company", []Rule{own}, []Rule{}, extension, &Kept{200, 90}, true},
		{"the queue's own rule", []Rule{long, short, rule("3", AppliesQueue, "5", 200, ModeAlways)}, nil, queue, nil, false},
		{"the line's own rule", []Rule{long, short, rule("3", AppliesTrunk, "7", 200, ModeAlways)}, nil, number, nil, false},
		{"to a line without a rule", []Rule{line("3", "7", 400, ModeAlways)}, nil, lines, &Kept{400, 90}, true},
		{"to a line whose rule keeps for less", []Rule{line("3", "7", 400, ModeAlways), line("4", "8", 200, ModeAlways)}, nil, lines, &Kept{400, 200}, false},
		{"to a line whose rule never records", []Rule{line("3", "7", 400, ModeAlways), line("4", "8", 400, ModeNever)}, nil, lines, nil, true},
		{"to a line whose rule keeps longer", []Rule{line("3", "7", 100, ModeAlways), line("4", "8", 200, ModeAlways)}, nil, lines, nil, false},
		// Its calls may ring in any department, whose rule the line's no longer hides
		{"to a line without a rule, and whoever answers has a short one",
			[]Rule{line("3", "7", 400, ModeAlways), short, rule("5", AppliesServer, "", 5000, ModeAlways)}, nil, lines, &Kept{400, 100}, false},
		{"to a line without a rule, with rules for extensions", []Rule{line("3", "7", 50, ModeAlways), own}, nil, lines, nil, true},
		{"to a line that keeps the calls of a queue as long", []Rule{line("3", "7", 100, ModeAlways), line("4", "8", 100, ModeAlways),
			outbound(rule("5", AppliesQueue, "5", 400, ModeAlways)), rule("6", AppliesServer, "", 5000, ModeAlways)}, nil, lines, nil, false},
		{"line and department together", []Rule{line("3", "7", 400, ModeAlways), short}, nil, both, &Kept{400, 90}, true},
		{"line and department together, the new line's rule hides both", []Rule{line("4", "8", 5000, ModeAlways), long, short}, nil, both, nil, false},
		{"line and department together, from a department that keeps longer", []Rule{line("4", "8", 200, ModeAlways), long, short}, nil, both, &Kept{3650, 200}, false},
		{"one rule for everybody", []Rule{rule("1", AppliesServer, "", 3650, ModeAlways)}, nil, extension, nil, false},
	} {
		if c.after == nil {
			c.after = c.before
		}
		got, less, unrecorded := MoveKeepsLess(c.before, c.after, c.move, 90)
		if less != (c.want != nil) || less && got != *c.want || unrecorded != c.unrecorded {
			t.Errorf("%s: %v %+v, not recorded any more %v; want %+v, %v", c.name, less, got, unrecorded, c.want, c.unrecorded)
		}
	}
}

// Every change of a rule compares them inside its transaction, so hundreds of
// rules must not hold the database.
func TestHundredsOfRulesAreComparedQuickly(t *testing.T) {
	var rules []Rule
	add := func(applies, target, dept string) {
		n := len(rules) + 1
		rules = append(rules, Rule{ID: fmt.Sprint(n), Enabled: true, AppliesTo: applies, TargetID: target, DepartmentID: dept,
			Direction: DirectionAll, Mode: ModeAlways, RetentionDays: 30 + n%7, Position: n})
	}
	for i := range 200 {
		n := fmt.Sprint(i)
		add(AppliesExtension, n, fmt.Sprint(i%40))
		if i < 40 {
			add(AppliesDepartment, "", n)
			add(AppliesQueue, n, n)
			add(AppliesTrunk, n, "")
		}
	}
	begin := time.Now()
	for _, r := range rules[:4] {
		shorter := r
		shorter.RetentionDays = 7
		if k, less := KeepsLess(rules, &r, &shorter, 90); !less || k.After != 7 {
			t.Errorf("%s: %v %+v", r.AppliesTo, less, k)
		}
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("four changes of %d rules took %v", len(rules), took)
	}
	begin = time.Now()
	line := rules[3]
	for i := range rules {
		if rules[i].AppliesTo == AppliesTrunk && rules[i].RetentionDays < line.RetentionDays {
			line = rules[i]
		}
	}
	if k, less, _ := MoveKeepsLess(rules, rules, Moved{TrunkID: rules[3].TargetID, ToTrunkID: line.TargetID, From: "1", To: "1"}, 90); !less || k.After != line.RetentionDays {
		t.Errorf("a number on another line: %v %+v, want %d days", less, k, line.RetentionDays)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("a number on another line with %d rules took %v", len(rules), took)
	}
}

// The rule of an extension and of a queue goes with it to its new department,
// whose people then see and change it; so do once those of what moved before
// (#2898).
func TestARuleMovesWithWhatItIsFor(t *testing.T) { storetest.EachMigrated(t, ruleMoves) }

func ruleMoves(t *testing.T, db *store.DB) {
	svc, err := New(Options{Store: db, MediaDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	at := httpx.ISOTime(start)
	for _, q := range []string{
		`INSERT INTO departments (id, name, created_at, updated_at) VALUES (20, 'Sales', '` + at + `', '` + at + `'), (30, 'Support', '` + at + `', '` + at + `')`,
		`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (5, '205', 20, 'Emma Example', '` + at + `', '` + at + `')`,
		`INSERT INTO queues (id, number, name, strategy, escalation, department_id, created_at, updated_at) VALUES (6, '806', 'Support', 'ring_all', '', 20, '` + at + `', '` + at + `')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]string{}
	for applies, target := range map[string]string{AppliesExtension: "5", AppliesQueue: "6"} {
		row := RuleRow{Name: applies, Enabled: true, AppliesTo: applies, TargetID: target, Mode: ModeAlways, RetentionDays: 400}
		if err := CheckRule(ctx, db, &row); err != nil {
			t.Fatal(err)
		}
		row, err := CreateRule(ctx, db, row, start)
		if err != nil || row.DepartmentID != "20" {
			t.Fatal(row, err)
		}
		ids[applies] = row.ID
	}
	want := func(dept, when string) {
		t.Helper()
		for applies, id := range ids {
			if r, err := GetRule(ctx, db, id); err != nil || r.DepartmentID != dept {
				t.Errorf("%s: the rule of the %s is in department %s, want %s (%v)", when, applies, r.DepartmentID, dept, err)
			}
		}
	}
	// As an earlier version left them
	for _, table := range []string{"extensions", "queues"} {
		if _, err := db.Exec(ctx, `UPDATE `+table+` SET department_id = 30`); err != nil {
			t.Fatal(err)
		}
	}
	want("20", "before")
	for range 2 {
		if err := svc.rulesFollow(ctx); err != nil {
			t.Fatal(err)
		}
		want("30", "after the update")
	}
	var audited int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'recording_rule.updated' AND details LIKE '%"department_id_before":"20"%'`).Scan(&audited); err != nil || audited != 2 {
		t.Errorf("%d audit entries, want one for each rule (%v)", audited, err)
	}
}
