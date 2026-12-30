package console

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The routes the console pages of trunks, numbers and call rules use
// besides the records. Numbers come from the Bundesnetzagentur's range
// for made-up numbers in Berlin.

// A new trunk takes at most as many numbers as a range, and one answer
// names every number that is taken or given twice (#2668).
func TestANewTrunkNamesEveryNumberItCannotHave(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		owner := newServer(t, db, nil).setup()
		add := func(name string, numbers []string) answer {
			return owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
				"numbers": numbers, "settings": map[string]any{"mode": "address", "host": "192.0.2.10"}})
		}
		block := func(first, count int) []string {
			var out []string
			for i := range count {
				out = append(out, fmt.Sprintf("+493023125%03d", first+i))
			}
			return out
		}
		add("First", append(block(100, 10), "+493023125200")).want(t, 201, "first")
		a := add("Second", append(append(block(105, 20), block(195, 10)...), block(120, 3)...))
		if a.status != 409 || a.code() != "did_taken" ||
			!strings.Contains(string(a.raw), "+493023125105 - +493023125109, +493023125120 - +493023125122, +493023125200.") {
			t.Errorf("overlapping blocks: %d %s", a.status, a.raw)
		}
		if a := add("Third", append(block(0, 1000), block(0, 1)...)); a.status != 400 || a.code() != "too_many_dids" || !strings.Contains(string(a.raw), "1000") {
			t.Errorf("1001 numbers: %d %s", a.status, a.raw)
		}
		if n := len(owner.do("GET", "/api/trunks", nil).want(t, 200, "trunks").items()); n != 1 {
			t.Errorf("%d trunks, want the first only", n)
		}
	})
}

func TestDIDRangeAddsEveryNumberOrNone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"numbers":  []string{"+493023125105"},
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		got := owner.do("POST", "/api/dids/range", map[string]any{"first": "+493023125100", "last": "+493023125104", "trunk_id": trunk, "name": "Block"}).
			want(t, 201, "range").data()["items"].([]any)
		if len(got) != 5 || got[0].(map[string]any)["number"] != "+493023125100" || got[4].(map[string]any)["number"] != "+493023125104" {
			t.Fatalf("range made %v", got)
		}
		// 105 is on the trunk already: the whole range is refused.
		if a := owner.do("POST", "/api/dids/range", map[string]any{"first": "+493023125106", "last": "+493023125110", "trunk_id": trunk}); a.status != 201 {
			t.Fatalf("a free range: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/dids/range", map[string]any{"first": "+493023125103", "last": "+493023125120", "trunk_id": trunk}); a.code() != "did_taken" {
			t.Fatalf("a range over taken numbers: %d %s", a.status, a.raw)
		}
		for _, bad := range [][2]string{{"+493023125200", "+493023125199"}, {"+49302312520", "+493023125299"}, {"+493000000000", "+493000001000"}} {
			if a := owner.do("POST", "/api/dids/range", map[string]any{"first": bad[0], "last": bad[1], "trunk_id": trunk}); a.code() != "did_range_invalid" {
				t.Errorf("range %v: %d %s", bad, a.status, a.raw)
			}
		}
		list := owner.do("GET", "/api/dids?limit=100", nil).want(t, 200, "list")
		if n := len(list.items()); n != 11 {
			t.Fatalf("%d DIDs after the ranges", n)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw), `"did.range_created"`) {
			t.Error("no audit entry did.range_created")
		}
		// The list filters by the digits and the name.
		if items := owner.do("GET", "/api/dids?q=125104", nil).want(t, 200, "search").items(); len(items) != 1 {
			t.Errorf("search by digits: %v", items)
		}
		if items := owner.do("GET", "/api/dids?q=block", nil).want(t, 200, "search").items(); len(items) != 5 {
			t.Errorf("search by name: %d", len(items))
		}
	})
}

func TestDIDRangeStaysInTheDepartmentRoleOwnTrunksAndDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.173")
		mine := owner.do("POST", "/api/trunks", map[string]any{"name": "Sales line", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "sales trunk").data()["id"].(string)
		theirs := owner.do("POST", "/api/trunks", map[string]any{"name": "Support line", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.11"}}).want(t, 201, "support trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+mine+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}, map[string]any{"department_id": support}}}).
			want(t, 200, "assign sales")
		owner.do("PUT", "/api/trunks/"+theirs+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": support}}}).
			want(t, 200, "assign support")
		// Another department's numbers, even on a trunk both may use.
		if a := gina.do("POST", "/api/dids/range", map[string]any{"first": "+493023125400", "last": "+493023125401", "trunk_id": mine, "department_id": support}); a.status != 403 {
			t.Errorf("a range for another department: %d %s", a.status, a.raw)
		}
		if a := gina.do("POST", "/api/dids/range", map[string]any{"first": "+493023125400", "last": "+493023125401", "trunk_id": theirs, "department_id": sales}); a.code() != "trunk_not_assigned" {
			t.Errorf("a range on a trunk the department may not use: %d %s", a.status, a.raw)
		}
		gina.do("POST", "/api/dids/range", map[string]any{"first": "+493023125400", "last": "+493023125401", "trunk_id": mine, "department_id": sales}).
			want(t, 201, "a range of the department on its trunk")
		// A range over another department's numbers does not say which they are
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125405", "trunk_id": mine, "department_id": support}).want(t, 201, "support's number")
		over := map[string]any{"first": "+493023125403", "last": "+493023125409", "trunk_id": mine, "department_id": sales}
		if a := gina.do("POST", "/api/dids/range", over); a.code() != "did_taken" || strings.Contains(string(a.raw), "125405") {
			t.Errorf("a range over another department's number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/dids/range", over); a.code() != "did_taken" || !strings.Contains(string(a.raw), "125405") {
			t.Errorf("the same range by the owner: %d %s", a.status, a.raw)
		}
		if n := len(owner.do("GET", "/api/dids", nil).want(t, 200, "list").items()); n != 3 {
			t.Errorf("%d DIDs after the refused ranges, one range of two and one number", n)
		}
	})
}

func TestDIDsFilterByDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125300", "trunk_id": trunk}).want(t, 201, "head office")
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125301", "trunk_id": trunk, "department_id": sales}).want(t, 201, "sales")
		items := owner.do("GET", "/api/dids?department_id="+sales, nil).want(t, 200, "sales").items()
		if len(items) != 1 || items[0].(map[string]any)["number"] != "+493023125301" {
			t.Errorf("Sales lists %v", items)
		}
		if a := owner.do("GET", "/api/dids?department_id=x", nil); a.code() != "filter_invalid" || !strings.Contains(string(a.raw), "The filter department_id") {
			t.Errorf("a bad filter: %d %s", a.status, a.raw)
		}
	})
}

func TestDestinationsListTheNumberSpaceInScope(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Head office"}).want(t, 201, "head office")
		mine := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).
			want(t, 201, "sales").data()["id"].(string)

		all := owner.do("GET", "/api/destinations", nil).want(t, 200, "owner")
		if n := len(all.items()); n != 2 {
			t.Fatalf("the owner sees %d destinations", n)
		}
		first := all.items()[0].(map[string]any)
		if first["kind"] != "extension" || first["number"] != "201" || first["name"] != "Head office" {
			t.Errorf("first destination %v", first)
		}
		items := gina.do("GET", "/api/destinations", nil).want(t, 200, "group admin").items()
		if len(items) != 1 || items[0].(map[string]any)["id"] != mine {
			t.Errorf("the group admin sees %v", items)
		}
		if items := owner.do("GET", "/api/destinations?q=sales", nil).want(t, 200, "search").items(); len(items) != 1 {
			t.Errorf("search: %v", items)
		}
		group := owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Sales team", "department_id": sales,
			"member_ids": []string{mine}}).want(t, 201, "ring group").data()["id"].(string)
		if items := owner.do("GET", "/api/destinations?kind=ring_group&kind=queue", nil).want(t, 200, "two kinds").items(); len(items) != 1 ||
			items[0].(map[string]any)["id"] != group {
			t.Errorf("ring groups and queues: %v", items)
		}
		// Somebody who sees ring groups and nothing else picks among them, and only when asked for them
		owner.do("POST", "/api/roles", map[string]any{"key": "groups", "name": "Groups", "base_role": "group_admin",
			"permissions": []string{"ringgroup.view"}}).want(t, 201, "role")
		s.addUser(owner, "gus", sales, "groups")
		gus := s.login("gus", "gus-password", "192.0.2.172")
		if items := gus.do("GET", "/api/destinations?kind=ring_group&kind=extension", nil).want(t, 200, "a kind of his own").items(); len(items) != 1 ||
			items[0].(map[string]any)["id"] != group {
			t.Errorf("who sees only ring groups is offered %v", items)
		}
		for _, q := range []string{"", "?kind=extension", "?kind=queue"} {
			if a := gus.do("GET", "/api/destinations"+q, nil); a.status != 403 {
				t.Errorf("who sees only ring groups asks for %q: %d %s", q, a.status, a.raw)
			}
		}
		if items := owner.do("GET", "/api/destinations?ref=extension:"+mine, nil).want(t, 200, "refs").items(); len(items) != 1 ||
			items[0].(map[string]any)["number"] != "301" {
			t.Errorf("by reference: %v", items)
		}
		if items := owner.do("GET", "/api/destinations?kind=queue", nil).want(t, 200, "unknown kind").items(); len(items) != 0 {
			t.Errorf("a kind that does not exist: %v", items)
		}
		// What a record of Sales may point at: with several companies its own
		forSales := func() int {
			return len(owner.do("GET", "/api/destinations?kind=extension&for_department="+sales, nil).want(t, 200, "for Sales").items())
		}
		if n := forSales(); n != 2 {
			t.Errorf("one company: a record of Sales may use %d destinations", n)
		}
		if err := db.InTx(t.Context(), func(tx *store.Tx) error { return access.SetMultiCompany(t.Context(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		if n := forSales(); n != 1 {
			t.Errorf("several companies: a record of Sales may use %d destinations", n)
		}
		if items := gina.do("GET", "/api/destinations?for_department="+defaultDepartment(t, owner), nil).want(t, 200, "for another company").items(); len(items) != 0 {
			t.Errorf("the group admin sees another company's: %v", items)
		}
		if a := owner.do("GET", "/api/destinations?for_department=x", nil); a.code() != "filter_invalid" {
			t.Errorf("a bad department: %d %s", a.status, a.raw)
		}
		if a := owner.do("GET", "/api/destinations?ref=nothing", nil); a.code() != "filter_invalid" {
			t.Errorf("a bad reference: %d %s", a.status, a.raw)
		}
	})
}

func TestOutboundRulesTakeANewOrder(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+trunk+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}}}).
			want(t, 200, "assign")
		var ids []string
		for i, name := range []string{"Mobile", "National", "Sales"} {
			body := map[string]any{"name": name, "position": (i + 1) * 10, "trunk_ids": []string{trunk}}
			if name == "Sales" {
				body["department_id"] = sales
			}
			ids = append(ids, owner.do("POST", "/api/outbound-rules", body).want(t, 201, name).data()["id"].(string))
		}
		order := []string{ids[2], ids[0], ids[1]}
		got := owner.do("PUT", "/api/outbound-rules/order", map[string]any{"ids": order}).want(t, 200, "order").items()
		var names []string
		for _, x := range got {
			names = append(names, x.(map[string]any)["name"].(string))
		}
		if strings.Join(names, ",") != "Sales,Mobile,National" {
			t.Fatalf("order after the move: %v", names)
		}
		// The engine sees the same order.
		dir := s.srv.Deps().Calling.Directory()
		r, err := dir.Routing(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if r.Outbound[0].ID != ids[2] {
			t.Errorf("the engine's first rule is %q", r.Outbound[0].ID)
		}
		// An order made from an old list is refused.
		if a := owner.do("PUT", "/api/outbound-rules/order", map[string]any{"ids": order[:2]}); a.code() != "rule_order_stale" {
			t.Errorf("an order without every rule: %d %s", a.status, a.raw)
		}
		if a := owner.do("PUT", "/api/outbound-rules/order", map[string]any{"ids": []string{ids[0], ids[0], ids[1]}}); a.code() != "rule_order_stale" {
			t.Errorf("an order with a rule twice: %d %s", a.status, a.raw)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw), `"outbound_rule.reordered"`) {
			t.Error("no audit entry outbound_rule.reordered")
		}
		// A group admin sees the server's rules but may not move them.
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.172")
		if a := gina.do("PUT", "/api/outbound-rules/order", map[string]any{"ids": []string{ids[0], ids[2], ids[1]}}); a.status != 403 {
			t.Errorf("a department role moved the server's rules: %d %s", a.status, a.raw)
		}
		// Its own rules it may swap: only their positions change.
		other := owner.do("POST", "/api/outbound-rules", map[string]any{"name": "Sales two", "position": 100, "department_id": sales, "trunk_ids": []string{trunk}}).
			want(t, 201, "second sales rule").data()["id"].(string)
		got = gina.do("PUT", "/api/outbound-rules/order", map[string]any{"ids": []string{other, ids[0], ids[1], ids[2]}}).want(t, 200, "own rules").items()
		names = nil
		for _, x := range got {
			names = append(names, x.(map[string]any)["name"].(string))
		}
		if strings.Join(names, ",") != "Sales two,Mobile,National,Sales" {
			t.Errorf("order after the department role's move: %v", names)
		}
		// The move belongs to Sales, so Sales's own audit log shows it.
		if !strings.Contains(string(gina.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "department audit").raw), `"outbound_rule.reordered"`) {
			t.Error("the department role's audit log lacks its own reorder")
		}
	})
}

func TestRuleOrderMovesAsFewRulesAsItCan(t *testing.T) {
	list := []calling.OutboundRule{{ID: 1, Position: 10}, {ID: 2, Position: 20}, {ID: 3, Position: 30}, {ID: 4, Position: 40}}
	moves, err := calling.RuleOrder(list, []string{"1", "3", "2", "4"})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(moves) != "map[2:30 3:20]" {
		t.Errorf("moves %v", moves)
	}
	// Equal positions are spread out first.
	same := []calling.OutboundRule{{ID: 1}, {ID: 2}, {ID: 3}}
	if moves, _ := calling.RuleOrder(same, []string{"3", "1", "2"}); fmt.Sprint(moves) != "map[1:20 2:30 3:10]" {
		t.Errorf("moves of equal positions %v", moves)
	}
	if _, err := calling.RuleOrder(list, []string{"1", "2", "3", "9"}); err != calling.ErrOrderStale {
		t.Errorf("an unknown rule: %v", err)
	}
}

func TestTrunkRegisterNeedsAsterisk(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		if a := owner.do("POST", "/api/trunks/"+trunk+"/register", nil); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("register without Asterisk: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/trunks/999999/register", nil); a.status != 404 {
			t.Errorf("register of no trunk: %d %s", a.status, a.raw)
		}
	})
}

// signInControl shows one registered line and counts the sign-ins sent.
type signInControl struct {
	mu    sync.Mutex
	shows string
	sent  int
	// version is what "core show version" says: NeoPBX's build of level
	// 1 when empty
	version string
}

func (c *signInControl) Command(_ context.Context, cmd string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case cmd == "core show version":
		if c.version != "" {
			return c.version, nil
		}
		return "Asterisk 24.0.0 built by neopbx level 15 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", nil
	case cmd == "pjsip show registrations":
		return c.shows, nil
	case strings.HasPrefix(cmd, "pjsip send register "):
		c.sent++
	}
	return "", nil
}

func (c *signInControl) Send(ctx context.Context, cmd string) error {
	_, err := c.Command(ctx, cmd)
	return err
}

// While a line's sign-in waits for Asterisk's answer, Register again and
// the connection test send none and say when to try again (#1867).
func TestASecondSignInWaitsForTheFirst(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		control := &signInControl{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = pbx.NewControlOnly(control, nil) })
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "192.0.2.10", "username": "acct-1"}}).
			want(t, 201, "trunk").data()["id"].(string)
		control.mu.Lock()
		control.shows = " trk-" + trunk + "/sip:192.0.2.10   trk-" + trunk + "   Registered   (exp. 3500s)\n"
		control.mu.Unlock()
		owner.do("POST", "/api/trunks/"+trunk+"/register", nil).want(t, 200, "register")
		for _, path := range []string{"/register", "/test"} {
			a := owner.do("POST", "/api/trunks/"+trunk+path, nil)
			if a.status != 409 || a.code() != "trunk_sign_in_under_way" {
				t.Errorf("%s while the sign-in waits: %d %s", path, a.status, a.raw)
			}
			if after, _ := strconv.Atoi(a.header.Get("Retry-After")); after < 60 || after > 70 {
				t.Errorf("%s: Retry-After %q", path, a.header.Get("Retry-After"))
			}
		}
		control.mu.Lock()
		sent := control.sent
		control.shows = " trk-" + trunk + "/sip:192.0.2.10   trk-" + trunk + "   Registered   (exp. 3600s)\n"
		control.mu.Unlock()
		if sent != 1 {
			t.Errorf("%d sign-ins sent, want 1", sent)
		}
		// Asterisk shows the answer: the next one goes through. The test
		// refused above did not count against the tests' pace (no 429)
		if a := owner.do("POST", "/api/trunks/"+trunk+"/test", nil); a.status != 200 {
			t.Errorf("a test after the answer: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/trunks/"+trunk+"/register", nil).want(t, 200, "register after the answer")
	})
}

// On an Asterisk without the patch the guard needs (a stock one, or
// NeoPBX's from before the build level), Register again sends at once as
// before (P159), and Test connection right after it is not refused.
func TestOnAnOlderAsteriskSignInsAreNotHeld(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		control := &signInControl{version: "Asterisk 24.0.0 built by neopbx @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n"}
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = pbx.NewControlOnly(control, nil) })
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "192.0.2.10", "username": "acct-1"}}).
			want(t, 201, "trunk").data()["id"].(string)
		control.mu.Lock()
		control.shows = " trk-" + trunk + "/sip:192.0.2.10   trk-" + trunk + "   Registered   (exp. 3500s)\n"
		control.mu.Unlock()
		owner.do("POST", "/api/trunks/"+trunk+"/register", nil).want(t, 200, "register")
		owner.do("POST", "/api/trunks/"+trunk+"/register", nil).want(t, 200, "register again at once")
		if a := owner.do("POST", "/api/trunks/"+trunk+"/test", nil); a.status == 409 {
			t.Errorf("a test right after Register again: %d %s", a.status, a.raw)
		}
		control.mu.Lock()
		defer control.mu.Unlock()
		if control.sent < 2 {
			t.Errorf("%d sign-ins sent, want 2 and the test's", control.sent)
		}
	})
}

func TestCountriesNameTheirEmergencyNumbers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		items := owner.do("GET", "/api/calling/countries", nil).want(t, 200, "countries").items()
		want := map[string]string{
			"DE": "49 [110 112]",
			"AT": "43 [112 122 128 133 140 141 142 144 147]",
			"CH": "41 [112 117 118 142 143 144 145 147 1414 1415]",
			"FR": "33 [112 15 17 18 114 115 119 191 196 197 116000 116117]",
			"IT": "39 [112 113 114 115 118 1530]",
			"LU": "352 [112 113]",
			"BE": "32 [112 100 101 102 103 104 106 107 108 110 1813 1712]",
			"CZ": "420 [112 150 155 156 158]",
			"DK": "45 [112]",
			"ES": "34 [112 061 062 080 085 088 091 092 1006]",
			"GB": "44 [999 112 18000]",
			"IE": "353 [112 999]",
			"LI": "423 [112 117 118 143 144 145 147 1414]",
			"NL": "31 [112]",
			"PL": "48 [112 984 985 986 987 991 992 993 994 995 996 997 998 999]",
			"US": "1 [911 988]",
		}
		for _, it := range items {
			c := it.(map[string]any)
			country, _ := c["country"].(string)
			if w, ok := want[country]; ok {
				if got := fmt.Sprint(c["country_code"], " ", c["emergency_numbers"]); got != w {
					t.Errorf("%s: %s, want %s", country, got, w)
				}
				delete(want, country)
			}
		}
		if len(want) > 0 {
			t.Errorf("countries %v lack %v", items, want)
		}
	})
}

// lateControl is a remote console whose line starts a sign-in of its own
// when the connection test asks the provider (pjsip qualify): after the
// test's early check and before its own sign-in.
type lateControl struct {
	signInControl
	onQualify func()
	once      sync.Once
}

func (c *lateControl) Command(ctx context.Context, cmd string) (string, error) {
	if strings.HasPrefix(cmd, "pjsip qualify ") && c.onQualify != nil {
		c.once.Do(c.onQualify)
	}
	return c.signInControl.Command(ctx, cmd)
}

func (c *lateControl) Send(ctx context.Context, cmd string) error {
	_, err := c.Command(ctx, cmd)
	return err
}

// A sign-in that starts while a connection test runs, after its early
// check, still makes the test answer that a sign-in is under way (the
// route's late check), not an error, and the test sends none of its own.
func TestATestMeetsASignInThatStartedLate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		control := &lateControl{}
		s := newConnectedHomeServerWith(t, db, control)
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "192.0.2.10", "username": "acct-1"}}).
			want(t, 201, "trunk").data()["id"].(string)
		resource := "trk-" + trunk
		control.mu.Lock()
		control.shows = " " + resource + "/sip:192.0.2.10   " + resource + "   Registered   (exp. 3500s)\n"
		control.mu.Unlock()
		control.onQualify = func() {
			if err := s.srv.deps.PBX.RefreshRegistration(context.Background(), resource); err != nil {
				t.Errorf("the line's own sign-in: %v", err)
			}
		}
		a := owner.do("POST", "/api/trunks/"+trunk+"/test", nil)
		if a.status != 409 || a.code() != "trunk_sign_in_under_way" || a.header.Get("Retry-After") == "" {
			t.Errorf("the test: %d %s", a.status, a.raw)
		}
		control.mu.Lock()
		defer control.mu.Unlock()
		if control.sent != 1 {
			t.Errorf("%d sign-ins sent, want the line's own one", control.sent)
		}
	})
}
