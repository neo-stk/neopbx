package recording

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Whether a change of the rules keeps something for less (#2866). A rule also
// takes calls from another one, by being more specific or by standing before
// it, so its own days do not say it. KeepsLess goes through the calls the rule
// can take, before and after the change, with Decide itself, and compares how
// long each kind would be kept.
//
// What a kind of call is kept for depends on the rules alone, also while
// nothing is recorded: then it is what the rule in charge says (keptFor). So a
// change in two steps cannot come out shorter than the same one in a single
// step, such as a rule that is set to never and back.

// elsewhere stands for a department, line or queue no rule names.
const elsewhere = "-"

// Kept is how long something is kept before and after a change, in days; 0 is
// for ever.
type Kept struct{ Before, After int }

func (k Kept) less() bool { return k.After != 0 && (k.Before == 0 || k.After < k.Before) }

// worse reports whether k loses more than o: it ends sooner, else it was kept
// for longer.
func (k Kept) worse(o Kept) bool {
	if k.After != o.After {
		return k.After < o.After
	}
	return k.Before == 0 && o.Before != 0 || k.Before > o.Before && o.Before != 0
}

// KeepsLess compares the rules (all of them, as they are) with those after a
// change of one: before is nil for a new rule, after for a deleted one.
// setting is the server's days for what no rule gives days. It answers the
// worst case, and false when nothing the rules cover is kept for less.
func KeepsLess(rules []Rule, before, after *Rule, setting int) (Kept, bool) {
	next := slices.Clone(rules)
	if before != nil {
		// As it is among the rules: AllRules knows its extension's department
		if i := slices.IndexFunc(rules, func(r Rule) bool { return r.ID == before.ID }); i >= 0 {
			before = &rules[i]
		}
		next = slices.DeleteFunc(next, func(r Rule) bool { return r.ID == before.ID })
	}
	if after != nil {
		a := *after
		if a.ID == "" {
			a.ID = strings.Repeat("9", 19) // the last one, as a new rule is
		}
		next = append(next, a)
	}
	was, is := indexRules(rules), indexRules(next)
	var worst Kept
	found := false
	look := func(before, after int) {
		if k := (Kept{before, after}); k.less() && (!found || k.worse(worst)) {
			worst, found = k, true
		}
	}
	for _, r := range []*Rule{before, after} {
		if r == nil || !r.Enabled {
			continue
		}
		if r.AppliesTo == AppliesConferenceRoom {
			look(was.roomKept(r.TargetID, setting), is.roomKept(r.TargetID, setting))
			continue
		}
		eachCall(*r, was, is, func(f Facts, before, after []Rule) {
			look(keptFor(before, f, setting), keptFor(after, f, setting))
		})
	}
	return worst, found
}

// keptFor is how long the recording of a call is kept: as the rule that
// records it says, or, when none does, the most specific of the rules in
// charge of its parties.
func keptFor(rules []Rule, f Facts, setting int) int {
	d := Decide(rules, f)
	if d.Auto {
		return cmp.Or(d.RetentionDays, setting)
	}
	var best *Rule
	for _, p := range f.Parties {
		if r := d.Winners[p.ExtensionID]; r != nil && (best == nil || r.rank() < best.rank() || r.rank() == best.rank() && r.Position < best.Position) {
			best = r
		}
	}
	if best == nil {
		return setting
	}
	return cmp.Or(best.RetentionDays, setting)
}

// ruleIndex finds the enabled rules that may match a call.
type ruleIndex struct {
	byTarget map[string][]Rule // appliesTo and target, in Sort's order
}

func ruleKey(r Rule) string {
	switch r.AppliesTo {
	case AppliesDepartment:
		return r.AppliesTo + " " + r.DepartmentID
	case AppliesServer:
		return r.AppliesTo + " "
	}
	return r.AppliesTo + " " + r.TargetID
}

func indexRules(rules []Rule) ruleIndex {
	x := ruleIndex{byTarget: map[string][]Rule{}}
	sorted := slices.Clone(rules)
	Sort(sorted)
	for _, r := range sorted {
		if r.Enabled {
			x.byTarget[ruleKey(r)] = append(x.byTarget[ruleKey(r)], r)
		}
	}
	return x
}

// winner is the rule in charge of a party of a call, as Decide finds it: the
// first in Sort's order that covers the party and the direction.
func (x ruleIndex) winner(f Facts, p Party) *Rule {
	first := func(applies, target string) *Rule {
		rules := x.byTarget[applies+" "+target]
		for i := range rules {
			if rules[i].matchesDirection(f) {
				return &rules[i]
			}
		}
		return nil
	}
	if r := first(AppliesExtension, p.ExtensionID); r != nil {
		return r
	}
	var best *Rule
	for _, q := range f.QueueIDs {
		if r := first(AppliesQueue, q); r != nil && (best == nil || before(*r, *best)) {
			best = r
		}
	}
	if best != nil {
		return best
	}
	if r := first(AppliesTrunk, f.TrunkID); r != nil {
		return r
	}
	if r := first(AppliesDepartment, p.DepartmentID); r != nil {
		return r
	}
	return first(AppliesServer, "")
}

func (x ruleIndex) roomKept(room string, setting int) int {
	if rules := x.byTarget[AppliesConferenceRoom+" "+room]; len(rules) > 0 {
		return cmp.Or(rules[0].RetentionDays, setting)
	}
	return setting
}

// targets are the targets of the rules of a kind in either index, one of those
// whose rules say the same.
func targets(applies string, was, is ruleIndex) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range []ruleIndex{was, is} {
		for key, rules := range x.byTarget {
			target, ok := strings.CutPrefix(key, applies+" ")
			if !ok {
				continue
			}
			same := ""
			for _, r := range rules {
				same += fmt.Sprintln(r.Direction, r.Mode, r.Protect, r.Position, r.RetentionDays)
			}
			if !seen[same] {
				seen[same] = true
				out = append(out, target)
			}
		}
	}
	slices.Sort(out)
	return out
}

// charge is the rules in charge of a party before and after the change.
type charge struct{ was, is *Rule }

// same reports whether the same rule is in charge of the party after the change
// as before.
func (c charge) same() bool {
	return c.was == c.is || c.was != nil && c.is != nil && *c.was == *c.is
}

// eachCall goes through the calls r can be in charge of, one for each way the
// other rules may meet it: by direction, line and queue, alone and with a second
// party. Of three parties and queues two already show every difference, as the
// most specific rule decides. Decide looks at nothing of a party but the rule in
// charge of it, so parties with the same ones are one, and two of them are looked
// at once in a direction: hundreds of rules stay quick. look gets each call with
// the rules in charge before and after.
func eachCall(r Rule, was, is ruleIndex, look func(f Facts, before, after []Rule)) {
	type where struct {
		trunk  string
		queues []string
	}
	depts := append(targets(AppliesDepartment, was, is), elsewhere)
	trunks := append(targets(AppliesTrunk, was, is), elsewhere)
	queues := targets(AppliesQueue, was, is)
	var firsts []Party
	for _, d := range depts {
		firsts = append(firsts, Party{ExtensionID: "first", DepartmentID: d})
	}
	places := []where{{trunk: elsewhere}}
	switch r.AppliesTo {
	case AppliesExtension:
		firsts = []Party{{ExtensionID: r.TargetID, DepartmentID: r.DepartmentID}}
		places = nil
		for _, t := range trunks {
			places = append(places, where{trunk: t})
		}
		for _, q := range queues {
			places = append(places, where{elsewhere, []string{q}})
		}
	case AppliesQueue:
		places = nil
		for _, t := range trunks {
			places = append(places, where{t, []string{r.TargetID}})
		}
		for _, q := range queues {
			places = append(places, where{elsewhere, []string{r.TargetID, q}})
		}
	case AppliesTrunk:
		places = []where{{trunk: r.TargetID}}
	case AppliesDepartment:
		firsts = []Party{{ExtensionID: "first", DepartmentID: r.DepartmentID}}
	}
	var seconds []Party
	for _, d := range append(depts, r.DepartmentID) {
		seconds = append(seconds, Party{ExtensionID: "second", DepartmentID: d})
	}
	exts := targets(AppliesExtension, was, is)
	if r.AppliesTo == AppliesExtension {
		// The rule may move from one extension to another on the same call
		exts = append(exts, was.moved(is)...)
	}
	for _, e := range exts {
		rules := was.byTarget[AppliesExtension+" "+e]
		if len(rules) == 0 {
			rules = is.byTarget[AppliesExtension+" "+e]
		}
		seconds = append(seconds, Party{ExtensionID: e, DepartmentID: rules[0].DepartmentID})
	}
	for _, dir := range []string{DirectionInternal, DirectionInbound, DirectionOutbound, DirectionEmergency} {
		if !r.matchesDirection(Facts{Direction: dir}) {
			continue
		}
		done := map[[2]charge]bool{}
		for _, at := range places {
			f := Facts{Direction: dir, Emergency: dir == DirectionEmergency, TrunkID: at.trunk, QueueIDs: at.queues}
			kinds := func(parties []Party, only func(charge) bool) (out []Party, of []charge) {
				seen := map[charge]bool{}
				for _, p := range parties {
					c := charge{was.winner(f, p), is.winner(f, p)}
					if seen[c] || !only(c) {
						continue
					}
					seen[c] = true
					out, of = append(out, p), append(of, c)
				}
				return out, of
			}
			mine := func(w *Rule) bool { return w != nil && ruleKey(*w) == ruleKey(r) }
			first, firstOf := kinds(firsts, func(c charge) bool { return mine(c.was) || mine(c.is) })
			if len(first) == 0 {
				continue // another rule is in charge, before and after
			}
			second, secondOf := kinds(seconds, func(charge) bool { return true })
			for i, one := range first {
				f.DepartmentID = one.DepartmentID
				a := firstOf[i]
				f.Parties = []Party{one}
				if alone := [2]charge{a}; !done[alone] {
					done[alone] = true
					look(f, rulesOf(a.was), rulesOf(a.is))
				}
				for j, two := range second {
					b := secondOf[j]
					if two.ExtensionID == one.ExtensionID || done[[2]charge{a, b}] {
						continue
					}
					done[[2]charge{a, b}] = true
					before, after := rulesOf(a.was, b.was), rulesOf(a.is, b.is)
					// Of two rules alike the first party's counts
					f.Parties = []Party{one, two}
					look(f, before, after)
					f.Parties = []Party{two, one}
					look(f, before, after)
				}
			}
		}
	}
}

// rulesOf are the rules in charge of a call's parties, in Sort's order: Decide
// says the same with them as with all.
func rulesOf(list ...*Rule) []Rule {
	out := make([]Rule, 0, len(list))
	for i, r := range list {
		if r != nil && (i == 0 || r != list[0]) {
			out = append(out, *r)
		}
	}
	if len(out) == 2 && before(out[1], out[0]) {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

// moved are the extensions whose rules differ between the two.
func (x ruleIndex) moved(o ruleIndex) (out []string) {
	for _, pair := range [][2]ruleIndex{{x, o}, {o, x}} {
		for key, rules := range pair[0].byTarget {
			if e, ok := strings.CutPrefix(key, AppliesExtension+" "); ok && !slices.Equal(rules, pair[1].byTarget[key]) {
				out = append(out, e)
			}
		}
	}
	return out
}

// Moved is an extension, a queue or a number that gets another department, or a
// number that gets another line.
// One of ExtensionID and QueueID is set, or neither for a number, whose line
// is TrunkID.
type Moved struct {
	ExtensionID, QueueID, TrunkID string
	// ToTrunkID is the line a number moves to, "" for one that stays.
	ToTrunkID string
	From, To  string
}

// MoveKeepsLess compares what the rules do with the calls of something before
// and after it moved to another department (#2891) or line (#2908): before and after are the
// rules at both times, since a move to another company can take rules with it.
// It answers the worst case of calls kept for less, as KeepsLess does, and
// whether there are calls the rules record before the move and not after it.
//
// An extension is a party with its department. A queue and a number give theirs
// to a call that has no extension on it, such as one a mobile took. The line of a
// number counts for whoever is on its calls, so when it changes each kind of
// party is looked at.
func MoveKeepsLess(before, after []Rule, m Moved, setting int) (worst Kept, less, unrecorded bool) {
	was, is := indexRules(before), indexRules(after)
	look := func(then, now Facts, before, after []Rule) {
		if k := (Kept{keptFor(before, then, setting), keptFor(after, now, setting)}); k.less() && (!less || k.worse(worst)) {
			worst, less = k, true
		}
		unrecorded = unrecorded || Decide(before, then).Auto && !Decide(after, now).Auto
	}
	// The queue's rule goes before the line's, so a call with both is one with
	// the queue alone (eachCall)
	places := []Facts{{TrunkID: cmp.Or(m.TrunkID, elsewhere)}}
	if m.ExtensionID != "" || m.QueueID != "" {
		for _, t := range targets(AppliesTrunk, was, is) {
			places = append(places, Facts{TrunkID: t})
		}
	}
	toTrunk := ""
	if m.ExtensionID == "" && m.QueueID == "" && m.ToTrunkID != m.TrunkID {
		toTrunk = m.ToTrunkID
	}
	// The parties a call is about: what moves, and with another line each other one
	type mover struct{ from, to Party }
	var seconds []mover
	stays := func(extension, department string) {
		p := Party{ExtensionID: extension, DepartmentID: department}
		seconds = append(seconds, mover{p, p})
	}
	if m.QueueID != "" {
		for i := range places {
			places[i].QueueIDs = []string{m.QueueID}
		}
	} else if m.ExtensionID != "" || toTrunk != "" {
		for _, q := range targets(AppliesQueue, was, is) {
			places = append(places, Facts{TrunkID: cmp.Or(m.TrunkID, elsewhere), QueueIDs: []string{q}})
		}
		for _, d := range append(targets(AppliesDepartment, was, is), elsewhere, m.From, m.To) {
			stays("second", d)
		}
		for _, e := range append(targets(AppliesExtension, was, is), was.moved(is)...) {
			rules := was.byTarget[AppliesExtension+" "+e]
			if len(rules) == 0 {
				rules = is.byTarget[AppliesExtension+" "+e]
			}
			if e != m.ExtensionID {
				stays(e, rules[0].DepartmentID)
			}
		}
	}
	movers := []mover{{Party{ExtensionID: m.ExtensionID, DepartmentID: m.From}, Party{ExtensionID: m.ExtensionID, DepartmentID: m.To}}}
	if toTrunk != "" {
		for _, x := range seconds {
			p := x.from
			p.ExtensionID = cmp.Or(strings.TrimPrefix(p.ExtensionID, "second"), "first")
			movers = append(movers, mover{p, p})
		}
	}
	for _, dir := range []string{DirectionInternal, DirectionInbound, DirectionOutbound, DirectionEmergency} {
		done := map[[2]charge]bool{}
		for _, f := range places {
			f.Direction, f.Emergency = dir, dir == DirectionEmergency
			then, now := f, f
			then.DepartmentID, now.DepartmentID = m.From, m.To
			if toTrunk != "" {
				now.TrunkID = toTrunk
			}
			// Parties with the same rules in charge are one (eachCall), and a call
			// of which none has another one after the move stays as it was: only
			// pairs with one that has are looked at
			distinct := func(list []mover) (parties []mover, charges []charge) {
				seen := map[charge]bool{}
				for _, x := range list {
					if c := (charge{was.winner(then, x.from), is.winner(now, x.to)}); !seen[c] {
						seen[c] = true
						parties, charges = append(parties, x), append(charges, c)
					}
				}
				return parties, charges
			}
			firsts, as := distinct(movers)
			others, bs := distinct(seconds)
			var every, changed []int
			for j, b := range bs {
				every = append(every, j)
				if !b.same() {
					changed = append(changed, j)
				}
			}
			for i, x := range firsts {
				a := as[i]
				with := changed
				if !a.same() {
					with = every
					if alone := [2]charge{a}; !done[alone] {
						done[alone] = true
						then.Parties, now.Parties = []Party{x.from}, []Party{x.to}
						look(then, now, rulesOf(a.was), rulesOf(a.is))
					}
				}
				for _, j := range with {
					b, p := bs[j], others[j].from
					if p.ExtensionID == x.from.ExtensionID || done[[2]charge{a, b}] {
						continue
					}
					done[[2]charge{a, b}] = true
					before, after := rulesOf(a.was, b.was), rulesOf(a.is, b.is)
					// Of two rules alike the first party's counts
					then.Parties, now.Parties = []Party{x.from, p}, []Party{x.to, p}
					look(then, now, before, after)
					then.Parties, now.Parties = []Party{p, x.from}, []Party{p, x.to}
					look(then, now, before, after)
				}
			}
		}
	}
	return worst, less, unrecorded
}
