package engine

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// singleCompanyEmergencyOrder is the order every emergency call had
// before multi-company mode sorted the trunks by company (decision P71):
// the department's emergency trunk, the server's, then every trunk that
// is on, those that can carry the caller ID first, each part by id; the
// trunks with outgoing calls off after all others, in the same two parts
// (#1997).
func singleCompanyEmergencyOrder(r *Routing, department string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		t, ok := r.Trunks[id]
		if id == "" || seen[id] || !ok || !t.Enabled || t.Bridge != nil {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	add(r.emergencyRoute(department).TrunkID)
	add(r.Emergency.TrunkID)
	ids := sortedKeys(r.Trunks)
	for _, outbound := range []bool{true, false} {
		for _, id := range ids {
			if t := r.Trunks[id]; t.Outbound == outbound && !t.HidesCallerID {
				add(id)
			}
		}
		for _, id := range ids {
			if r.Trunks[id].Outbound == outbound {
				add(id)
			}
		}
	}
	return out
}

// randomRouting is a server with up to 12 trunks (some off, some bridges,
// some that hide the caller ID, each assigned to none, one or several of
// four departments) and emergency routes that may name a trunk that is
// off, a bridge or none at all.
func randomRouting(rng *rand.Rand) *Routing {
	depts := []string{"d1", "d2", "d3", "d4"}
	r := &Routing{Trunks: map[string]Trunk{}, DepartmentEmergency: map[string]EmergencyRoute{}}
	n := rng.Intn(13)
	pick := func() string {
		if n == 0 || rng.Intn(4) == 0 {
			return []string{"", "missing"}[rng.Intn(2)]
		}
		return fmt.Sprint(1 + rng.Intn(n))
	}
	for i := 1; i <= n; i++ {
		t := Trunk{ID: fmt.Sprint(i), Enabled: rng.Intn(4) != 0, Outbound: rng.Intn(4) != 0, MainNumber: "+493023125000",
			HidesCallerID: rng.Intn(3) == 0, Departments: map[string]int{}}
		if rng.Intn(8) == 0 {
			t.Bridge = &BridgeLink{Prefix: "95"}
		}
		for _, d := range depts {
			if rng.Intn(3) == 0 {
				t.Departments[d] = 0
			}
		}
		r.Trunks[t.ID] = t
	}
	r.Emergency.TrunkID = pick()
	for _, d := range depts {
		if rng.Intn(2) == 0 {
			r.DepartmentEmergency[d] = EmergencyRoute{TrunkID: pick()}
		}
	}
	return r
}

// The order of an emergency call over random servers: single-company mode
// keeps the order it had, and multi-company mode tries exactly the same
// trunks, the chosen ones first as before, then the company's own, then
// those of no company, then other companies', each group with the trunks
// that hide the caller ID at its end, and the trunks with outgoing calls
// off after all of those in the same groups. Only other companies' trunks
// nobody chose are a last resort; trunks with outgoing calls off nobody
// chose are marked as such.
func TestEmergencyOrderKeepsEveryTrunkOverRandomServers(t *testing.T) {
	rng := rand.New(rand.NewSource(911))
	plan := germany(t)
	for i := 0; i < 5000; i++ {
		r := randomRouting(rng)
		r.Plan = plan
		for _, dept := range []string{"", "d1", "d2", "d3", "d4", "d5"} {
			want := singleCompanyEmergencyOrder(r, dept)
			r.MultiCompany = false
			if got := r.EmergencyOrder(dept); !slices.Equal(got, want) {
				t.Fatalf("server %d, %q, single-company: order %v, want %v (%+v)", i, dept, got, want, r)
			}
			r.MultiCompany = true
			got := r.EmergencyOrder(dept)
			if len(got) != len(want) || !sameSet(got, want) {
				t.Fatalf("server %d, %q: multi-company tries %v, single-company %v (%+v)", i, dept, got, want, r)
			}
			chosen := r.EmergencyChosen(dept)
			k := 0
			for k < len(want) && chosen[want[k]] {
				k++
			}
			if !slices.Equal(got[:k], want[:k]) {
				t.Fatalf("server %d, %q: chosen trunks %v, want %v first", i, dept, got[:k], want[:k])
			}
			rank := func(id string) int {
				tr := r.Trunks[id]
				g := 2
				switch {
				case r.usable(tr, dept):
					g = 0
				case len(tr.Departments) == 0:
					g = 1
				}
				h := 0
				if tr.HidesCallerID {
					h = 1
				}
				o := 0
				if !tr.Outbound {
					o = 1
				}
				return o*6 + g*2 + h
			}
			for j := k + 1; j < len(got); j++ {
				a, b := got[j-1], got[j]
				if rank(a) > rank(b) || rank(a) == rank(b) && a > b {
					t.Fatalf("server %d, %q: %s before %s in %v", i, dept, a, b, got)
				}
			}
			u := Extension{ID: "x", Number: "201", DepartmentID: dept}
			d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, Device{}, "112", false)
			if err != nil || d.Kind != DecideEmergency {
				t.Fatalf("decide %+v %v", d, err)
			}
			var ids []string
			for _, c := range d.Trunks {
				ids = append(ids, c.TrunkID)
				tr := r.Trunks[c.TrunkID]
				last := len(tr.Departments) > 0 && !r.usable(tr, dept) && !chosen[c.TrunkID]
				if c.LastResort != last {
					t.Fatalf("server %d, %q: trunk %s last resort %v, want %v", i, dept, c.TrunkID, c.LastResort, last)
				}
				if off := !tr.Outbound && !chosen[c.TrunkID]; c.OutgoingOff != off {
					t.Fatalf("server %d, %q: trunk %s outgoing off %v, want %v", i, dept, c.TrunkID, c.OutgoingOff, off)
				}
			}
			if !slices.Equal(ids, got) {
				t.Fatalf("server %d, %q: Decide tries %v, EmergencyOrder %v", i, dept, ids, got)
			}
		}
	}
}

// The five groups of the order (#1997): the chosen emergency line as
// chosen, also with outgoing calls off; lines with outgoing calls on that
// carry the caller ID, those that cannot; then the lines with outgoing
// calls off in the same two parts, as a last resort. A line that cannot
// carry the caller ID is never dropped. A last-resort line sends the
// emergency caller ID the rules give, not its own number, and a line with
// outgoing calls off that is the only one still takes the call.
func TestEmergencyCallsTryLinesWithOutgoingCallsOffLast(t *testing.T) {
	line := func(id string, outbound, hides bool) Trunk {
		return Trunk{ID: id, Enabled: true, Outbound: outbound, HidesCallerID: hides, MainNumber: "+49302312510" + id}
	}
	r := &Routing{Plan: germany(t), Trunks: map[string]Trunk{
		"1": line("1", false, false), // off, carries
		"2": line("2", false, true),  // off, hides
		"3": line("3", true, true),   // on, hides
		"4": line("4", true, false),  // on, carries
		"5": line("5", false, false), // off, carries, chosen
	}, Emergency: EmergencyRoute{TrunkID: "5", CallerID: "+493023125099"}}
	if got := r.EmergencyOrder(""); !slices.Equal(got, []string{"5", "4", "3", "1", "2"}) {
		t.Fatalf("order %v, want 5 (chosen), 4, 3, then 1, 2", got)
	}
	u := Extension{ID: "x", Number: "201"}
	d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, Device{}, "112", false)
	if err != nil || d.Kind != DecideEmergency || len(d.Trunks) != 5 {
		t.Fatalf("decide %+v %v", d, err)
	}
	for _, c := range d.Trunks {
		off := c.TrunkID == "1" || c.TrunkID == "2"
		if c.OutgoingOff != off || c.LastResort {
			t.Errorf("line %s outgoing off %v (last resort %v), want %v", c.TrunkID, c.OutgoingOff, c.LastResort, off)
		}
		if c.CallerIDE164 != "+493023125099" {
			t.Errorf("line %s sends %s, want the emergency caller ID", c.TrunkID, c.CallerIDE164)
		}
	}

	only := &Routing{Plan: germany(t), Trunks: map[string]Trunk{"1": line("1", false, false)}}
	d, err = Decide(context.Background(), NewMemoryDirectory(), only, u, Device{}, "112", false)
	if err != nil || d.Kind != DecideEmergency || len(d.Trunks) != 1 || d.Trunks[0].TrunkID != "1" {
		t.Fatalf("the only line, with outgoing calls off: %+v %v", d, err)
	}
	if d.Trunks[0].CallerIDE164 != "+493023125101" {
		t.Errorf("without an emergency caller ID the line sends %s, want its own number", d.Trunks[0].CallerIDE164)
	}
}
