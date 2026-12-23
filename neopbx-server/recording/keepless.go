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
		for _, f := range callsOf(*r, was, is) {
			look(keptFor(was.of(f), f, setting), keptFor(is.of(f), f, setting))
		}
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

// of are the rules that may match a call, in Sort's order.
func (x ruleIndex) of(f Facts) []Rule {
	var out []Rule
	add := func(applies, target string) { out = append(out, x.byTarget[applies+" "+target]...) }
	for _, p := range f.Parties {
		add(AppliesExtension, p.ExtensionID)
	}
	for _, q := range f.QueueIDs {
		add(AppliesQueue, q)
	}
	add(AppliesTrunk, f.TrunkID)
	for i, p := range f.Parties {
		if i == 0 || p.DepartmentID != f.Parties[0].DepartmentID {
			add(AppliesDepartment, p.DepartmentID)
		}
	}
	add(AppliesServer, "")
	Sort(out)
	return out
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

// callsOf are the calls r can be in charge of, one for each way the other
// rules may meet it: by direction, line and queue, alone and with a second
// party. Of three parties and queues two already show every difference, as the
// most specific rule decides.
func callsOf(r Rule, was, is ruleIndex) []Facts {
	type where struct {
		trunk  string
		queues []string
	}
	depts := append(targets(AppliesDepartment, was, is), elsewhere)
	trunks := append(targets(AppliesTrunk, was, is), elsewhere)
	queues := targets(AppliesQueue, was, is)
	anyDept := func() (out []Party) {
		for _, d := range depts {
			out = append(out, Party{ExtensionID: "first", DepartmentID: d})
		}
		return out
	}
	var firsts []Party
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
		firsts = anyDept()
		places = nil
		for _, t := range trunks {
			places = append(places, where{t, []string{r.TargetID}})
		}
		for _, q := range queues {
			places = append(places, where{elsewhere, []string{r.TargetID, q}})
		}
	case AppliesTrunk:
		firsts = anyDept()
		places = []where{{trunk: r.TargetID}}
	case AppliesDepartment:
		firsts = []Party{{ExtensionID: "first", DepartmentID: r.DepartmentID}}
	default:
		firsts = anyDept()
	}
	seconds := []Party{{}}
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
	var out []Facts
	for _, dir := range []string{DirectionInternal, DirectionInbound, DirectionOutbound, DirectionEmergency} {
		if !r.matchesDirection(Facts{Direction: dir}) {
			continue
		}
		for _, at := range places {
			for _, first := range firsts {
				f := Facts{Direction: dir, Emergency: dir == DirectionEmergency, TrunkID: at.trunk, QueueIDs: at.queues, DepartmentID: first.DepartmentID}
				alone := f
				alone.Parties = []Party{first}
				if !was.inCharge(r, alone) && !is.inCharge(r, alone) {
					continue // another rule is, before and after
				}
				for _, second := range seconds {
					if second.ExtensionID == first.ExtensionID {
						continue
					}
					if second.ExtensionID == "" {
						out = append(out, alone)
						continue
					}
					// Of two rules alike the first party's counts
					one, two := f, f
					one.Parties, two.Parties = []Party{first, second}, []Party{second, first}
					out = append(out, one, two)
				}
			}
		}
	}
	return out
}

// inCharge reports whether a rule for the target of r is in charge of the
// call's only party.
func (x ruleIndex) inCharge(r Rule, f Facts) bool {
	w := Decide(x.of(f), f).Winners[f.Parties[0].ExtensionID]
	return w != nil && ruleKey(*w) == ruleKey(r)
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

// Moved is an extension, a queue or a number that gets another department.
// One of ExtensionID and QueueID is set, or neither for a number, whose line
// is TrunkID.
type Moved struct {
	ExtensionID, QueueID, TrunkID string
	From, To                      string
}

// MoveKeepsLess compares what the rules do with the calls of something before
// and after it moved to another department (#2891): before and after are the
// rules at both times, since a move to another company can take rules with it.
// It answers the worst case of calls kept for less, as KeepsLess does, and
// whether there are calls the rules record before the move and not after it.
func MoveKeepsLess(before, after []Rule, m Moved, setting int) (worst Kept, less, unrecorded bool) {
	was, is := indexRules(before), indexRules(after)
	for _, f := range movedCalls(m, was, is) {
		then, now := f(m.From), f(m.To)
		old, next := was.of(then), is.of(now)
		if k := (Kept{keptFor(old, then, setting), keptFor(next, now, setting)}); k.less() && (!less || k.worse(worst)) {
			worst, less = k, true
		}
		unrecorded = unrecorded || Decide(old, then).Auto && !Decide(next, now).Auto
	}
	return worst, less, unrecorded
}

// movedCalls are the calls a move can change, one for each way the rules may
// meet them (callsOf), as they are with what moves in a department. An
// extension is a party with its department; a queue and a number give theirs to
// a call that has no extension on it, such as one a mobile took.
func movedCalls(m Moved, was, is ruleIndex) (out []func(department string) Facts) {
	trunks := append(targets(AppliesTrunk, was, is), elsewhere)
	queues := append(targets(AppliesQueue, was, is), "")
	if m.QueueID != "" {
		queues = []string{m.QueueID}
	} else if m.ExtensionID == "" {
		trunks = []string{m.TrunkID}
	}
	seconds := []Party{{}}
	if m.ExtensionID != "" {
		for _, d := range append(targets(AppliesDepartment, was, is), elsewhere, m.From, m.To) {
			seconds = append(seconds, Party{ExtensionID: "second", DepartmentID: d})
		}
		for _, e := range append(targets(AppliesExtension, was, is), was.moved(is)...) {
			if e == m.ExtensionID {
				continue
			}
			rules := was.byTarget[AppliesExtension+" "+e]
			if len(rules) == 0 {
				rules = is.byTarget[AppliesExtension+" "+e]
			}
			seconds = append(seconds, Party{ExtensionID: e, DepartmentID: rules[0].DepartmentID})
		}
	}
	for _, dir := range []string{DirectionInternal, DirectionInbound, DirectionOutbound, DirectionEmergency} {
		for _, trunk := range trunks {
			for _, queue := range queues {
				for _, second := range seconds {
					for _, first := range []bool{true, false} {
						if second.ExtensionID == "" && !first {
							continue
						}
						out = append(out, func(department string) Facts {
							f := Facts{Direction: dir, Emergency: dir == DirectionEmergency, TrunkID: trunk, DepartmentID: department}
							if queue != "" {
								f.QueueIDs = []string{queue}
							}
							f.Parties = []Party{{ExtensionID: m.ExtensionID, DepartmentID: department}}
							if second.ExtensionID != "" && first {
								f.Parties = append(f.Parties, second)
							} else if second.ExtensionID != "" {
								f.Parties = []Party{second, f.Parties[0]}
							}
							return f
						})
					}
				}
			}
		}
	}
	return out
}
