package console

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The routes of statuses and forwarding, through the whole pipeline: a
// person changes their own extension without a permission, an admin
// changes the extensions of the departments status.edit, forwarding.edit or
// extension.edit reaches, and nobody else.
func TestStatusAndForwardingRoutesFollowOwnershipAndDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		uma := s.addUser(owner, "uma", sales, "user")
		s.addUser(owner, "una", sales, "user")
		s.addUser(owner, "rita", sales, "receptionist")
		s.addUser(owner, "gus", support, "group_admin")

		mine := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma", "department_id": sales, "account_id": uma}).
			want(t, 201, "extension of uma").data()["id"].(string)
		other := owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Desk", "department_id": sales}).
			want(t, 201, "second extension").data()["id"].(string)

		u := s.login("uma", "uma-password", "192.0.2.180")
		n := s.login("una", "una-password", "192.0.2.181")
		r := s.login("rita", "rita-password", "192.0.2.182")
		g := s.login("gus", "gus-password", "192.0.2.183")

		// Uma's own status and rules.
		if got := u.do("GET", "/api/me/status", nil).want(t, 200, "my status").data(); got["extension_id"] != mine || got["status"] != "available" {
			t.Fatalf("my status %v", got)
		}
		set := u.do("PUT", "/api/extensions/"+mine+"/status", map[string]any{"status": "custom_1", "message": "Back at 1 pm", "duration_seconds": 3600}).
			want(t, 200, "own status").data()
		if set["status"] != "custom_1" || set["until"] == nil || set["revert_to"] != "available" {
			t.Fatalf("set %v", set)
		}
		fw := u.do("PATCH", "/api/extensions/"+mine+"/forwarding", map[string]any{"mobile_number": "030 23125090"}).want(t, 200, "own forwarding").data()
		if fw["mobile_number"] != "+493023125090" || len(fw["profiles"].([]any)) != 5 {
			t.Fatalf("forwarding %v", fw)
		}
		u.do("POST", "/api/extensions/"+mine+"/forwarding/exceptions", map[string]any{"caller_pattern": "anonymous",
			"destination": map[string]any{"kind": "my_mobile", "id": ""}}).want(t, 201, "own exception")
		u.do("POST", "/api/extensions/"+mine+"/status-schedule", map[string]any{"days": []int{1, 2, 3, 4, 5}, "time": "12:00", "status": "custom_1"}).
			want(t, 201, "own schedule")

		// Una, a user of the same department, sees Uma's status
		// (presence.view) but neither changes it nor reads the rules.
		n.do("GET", "/api/extensions/"+mine+"/status", nil).want(t, 200, "presence")
		for _, req := range []struct{ method, path string }{
			{"PUT", "/api/extensions/" + mine + "/status"}, {"GET", "/api/extensions/" + mine + "/forwarding"},
			{"PATCH", "/api/extensions/" + mine + "/forwarding"}, {"GET", "/api/extensions/" + mine + "/forwarding/exceptions"},
		} {
			var body any
			if req.method != "GET" {
				body = map[string]any{"status": "dnd"}
			}
			if a := n.do(req.method, req.path, body); a.status != 403 {
				t.Errorf("una %s %s: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		if a := n.do("GET", "/api/me/status", nil); a.status != 404 || a.code() != "no_extension" {
			t.Errorf("una has no extension: %d %s", a.status, a.raw)
		}

		// Rita, receptionist with status.edit in Sales, sets Uma's status and
		// changes no rules (#2722).
		r.do("PUT", "/api/extensions/"+mine+"/status", map[string]any{"status": "dnd"}).want(t, 200, "receptionist sets status")
		if a := r.do("PATCH", "/api/extensions/"+other+"/forwarding", map[string]any{"mobile_confirm": true}); a.status != 403 {
			t.Errorf("a receptionist changes rules: %d %s", a.status, a.raw)
		}

		// Gus, group admin of Support, reaches nothing in Sales: 404.
		for _, path := range []string{"/api/extensions/" + mine + "/status", "/api/extensions/" + mine + "/forwarding"} {
			if a := g.do("GET", path, nil); a.status != 404 {
				t.Errorf("gus GET %s: %d %s", path, a.status, a.raw)
			}
		}
		if a := g.do("PUT", "/api/extensions/"+mine+"/status", map[string]any{"status": "away"}); a.status != 404 {
			t.Errorf("gus sets Uma's status: %d %s", a.status, a.raw)
		}
		list := g.do("GET", "/api/statuses", nil).want(t, 200, "gus list").items()
		if len(list) != 0 {
			t.Errorf("gus lists statuses of Sales: %v", list)
		}
		// A published department is in everyone's directory: Gus sees
		// the statuses of Sales then, and still changes nothing there.
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": true}).want(t, 200, "publish Sales")
		if got := g.do("GET", "/api/statuses", nil).want(t, 200, "gus list published").items(); len(got) != 2 {
			t.Errorf("gus lists %d statuses of a published department", len(got))
		}
		g.do("GET", "/api/extensions/"+mine+"/status", nil).want(t, 200, "gus reads a published status")
		if a := g.do("PUT", "/api/extensions/"+mine+"/status", map[string]any{"status": "away"}); a.status != 403 {
			t.Errorf("gus sets a published status: %d %s", a.status, a.raw)
		}
		list = n.do("GET", "/api/statuses?status=dnd", nil).want(t, 200, "una list").items()
		if len(list) != 1 || list[0].(map[string]any)["extension_id"] != mine {
			t.Errorf("una lists %v", list)
		}

		// A forward to Gus's department's extension in single-company mode
		// is fine; one to an emergency number or a help line never is, and
		// the refusal says which (#1402).
		for number, code := range map[string]string{"112": "forward_target_emergency", "116 123": "forward_target_help_line", "+49": "forward_target_invalid"} {
			if a := u.do("PATCH", "/api/extensions/"+mine+"/forwarding", map[string]any{"profiles": []any{map[string]any{
				"status": "away", "no_answer_seconds": 0, "ring_devices": true, "ring_mobile": false, "accept_multiple_calls": true,
				"push": true, "ignore_ring_group_calls": false, "queues": "keep",
				"forward": map[string]any{"no_answer": map[string]any{"internal": map[string]any{"kind": "external_number", "id": number}, "external": nil},
					"busy": map[string]any{"internal": nil, "external": nil}, "unregistered": map[string]any{"internal": nil, "external": nil}},
			}}}); a.status != 400 || a.code() != code {
				t.Errorf("forward to %s: %d %s, want %s", number, a.status, a.raw, code)
			}
		}
		for number, code := range map[string]string{"112": "forward_target_emergency", "116123": "forward_target_help_line", "+49": "phone_number_invalid"} {
			if a := u.do("PATCH", "/api/extensions/"+mine+"/forwarding", map[string]any{"mobile_number": number}); a.status != 400 || a.code() != code {
				t.Errorf("mobile number %s: %d %s, want %s", number, a.status, a.raw, code)
			}
		}

		// Dial codes: everyone reads, only server.config changes.
		codes := u.do("GET", "/api/feature-codes", nil).want(t, 200, "codes").items()
		// The status codes, pickup, the parking and hot desking codes,
		// voicemail's, listen-in's, office hours', intercom's and the take code's
		if len(codes) != 26 {
			t.Fatalf("codes %v", codes)
		}
		id := codes[4].(map[string]any)["id"].(string) // *31
		if a := r.do("PATCH", "/api/feature-codes/"+id, map[string]any{"code": "*70"}); a.status != 403 {
			t.Errorf("receptionist changes a dial code: %d", a.status)
		}
		// A settings write: a browser session proves its password first
		// (#370).
		if a := owner.do("PATCH", "/api/feature-codes/"+id, map[string]any{"code": "*70"}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("dial code without a step-up: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/status-settings", map[string]any{"custom1_name": "Workshop"}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("status names without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/feature-codes/"+id, map[string]any{"code": "*70"}).want(t, 200, "owner changes a dial code")

		log := string(owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"extension.status_changed", "extension.forwarding_updated", "extension.forward_exception_created",
			"extension.status_schedule_created", "settings.feature_code_updated"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// A rule newly sends calls only to places of departments the person sees:
// the ring group of Support, which Uma does not, is refused in an exception
// and in a status rule. One an admin gave her stays when she saves.
func TestAForwardGoesOnlyToPlacesTheAccountSees(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		uma := s.addUser(owner, "uma", sales, "user")
		mine := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma", "department_id": sales, "account_id": uma}).
			want(t, 201, "extension of uma").data()["id"].(string)
		group := func(number, department string) map[string]any {
			id := owner.do("POST", "/api/ring-groups", map[string]any{"number": number, "name": "Group " + number, "department_id": department,
				"member_ids": []string{mine}}).want(t, 201, "ring group").data()["id"].(string)
			return map[string]any{"kind": "ring_group", "id": id}
		}
		seen, hidden := group("600", sales), group("601", support)
		u := s.login("uma", "uma-password", "192.0.2.180")
		exceptions := "/api/extensions/" + mine + "/forwarding/exceptions"
		listed := u.do("GET", "/api/extensions/"+mine+"/forwarding/targets?kind=ring_group", nil).want(t, 200, "targets").items()
		if len(listed) != 1 || listed[0].(map[string]any)["id"] != seen["id"] {
			t.Errorf("uma is offered %v", listed)
		}
		targets := "/api/extensions/" + mine + "/forwarding/targets"
		if items := u.do("GET", targets+"?ref=ring_group:"+seen["id"].(string)+"&ref=ring_group:"+hidden["id"].(string), nil).
			want(t, 200, "targets by reference").items(); len(items) != 1 || items[0].(map[string]any)["id"] != seen["id"] {
			t.Errorf("by reference uma sees %v", items)
		}
		// A shared mailbox of a department she does not see, which she is a member of
		member := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "690", "name": "Support mailbox", "department_id": support,
			"members": []string{mine}}).want(t, 201, "shared mailbox").data()["id"].(string)
		owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "691", "name": "Other mailbox", "department_id": support}).want(t, 201, "another one")
		var boxes []string
		for _, b := range u.do("GET", targets+"?kind=voicemail", nil).want(t, 200, "mailboxes").items() {
			boxes = append(boxes, b.(map[string]any)["id"].(string))
		}
		if !slices.Contains(boxes, member) || len(boxes) != 2 {
			t.Errorf("uma is offered the mailboxes %v, want her own and %s", boxes, member)
		}
		if a := u.do("POST", exceptions, map[string]any{"destination": hidden}); a.status != 400 || a.code() != "forward_target_invalid" {
			t.Errorf("an exception to Support's ring group: %d %s", a.status, a.raw)
		}
		rule := func(to map[string]any) map[string]any {
			none := map[string]any{"internal": nil, "external": nil}
			return map[string]any{"profiles": []any{map[string]any{"status": "away", "no_answer_seconds": 0, "ring_devices": true, "ring_mobile": false,
				"accept_multiple_calls": true, "push": true, "ignore_ring_group_calls": false, "queues": "keep",
				"forward": map[string]any{"no_answer": map[string]any{"internal": nil, "external": to}, "busy": none, "unregistered": none}}}}
		}
		if a := u.do("PATCH", "/api/extensions/"+mine+"/forwarding", rule(hidden)); a.status != 400 || a.code() != "forward_target_invalid" {
			t.Errorf("a status rule to Support's ring group: %d %s", a.status, a.raw)
		}
		u.do("PATCH", "/api/extensions/"+mine+"/forwarding", rule(seen)).want(t, 200, "a rule to her own department's")
		u.do("POST", exceptions, map[string]any{"destination": seen}).want(t, 201, "an exception to her own department's")

		id := owner.do("POST", exceptions, map[string]any{"destination": hidden}).want(t, 201, "the owner's").data()["id"].(string)
		owner.do("PATCH", "/api/extensions/"+mine+"/forwarding", rule(hidden)).want(t, 200, "the owner's rule")
		u.do("PATCH", exceptions+"/"+id, map[string]any{"name": "Evenings", "destination": hidden}).want(t, 200, "uma renames it")
		u.do("PATCH", "/api/extensions/"+mine+"/forwarding", rule(hidden)).want(t, 200, "uma saves the form")
	})
}

// A rule newly names only people and mailboxes the person sees (#2707): a
// colleague of Support, which Uma does not, and that colleague's mailbox are
// refused in an exception, in a status rule and when several extensions are
// changed at once. What an admin set stays, and her own mailbox and a shared
// one she reads are hers to name.
func TestAForwardNamesOnlyPeopleAndMailboxesTheAccountSees(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		uma := s.addUser(owner, "uma", sales, "user")
		reception, _ := auth.BuiltIn("receptionist")
		owner.do("POST", "/api/roles", map[string]any{"key": "front_desk", "name": "Front desk", "base_role": "receptionist",
			"permissions": append([]string{"forwarding.edit"}, reception.Defaults...)}).want(t, 201, "role")
		s.addUser(owner, "rita", sales, "front_desk")
		extension := func(number, department string, more map[string]any) string {
			body := map[string]any{"number": number, "name": "Extension " + number, "department_id": department}
			for k, v := range more {
				body[k] = v
			}
			return owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
		}
		mine := extension("301", sales, map[string]any{"account_id": uma})
		near, far := extension("302", sales, nil), extension("401", support, nil)
		shared := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "701", "name": "Support team", "department_id": support,
			"members": []string{mine}}).want(t, 201, "shared box").data()["id"].(string)
		boxes := map[string]string{}
		for _, b := range owner.do("GET", "/api/voicemail/boxes?limit=100", nil).want(t, 200, "boxes").items() {
			b := b.(map[string]any)
			boxes[b["number"].(string)] = b["id"].(string)
		}
		to := func(kind, id string) map[string]any {
			if id == "" {
				t.Fatalf("no %s to name", kind)
			}
			return map[string]any{"kind": kind, "id": id}
		}
		rule := func(target map[string]any) map[string]any {
			none := map[string]any{"internal": nil, "external": nil}
			return map[string]any{"profiles": []any{map[string]any{"status": "away", "no_answer_seconds": 0, "ring_devices": true, "ring_mobile": false,
				"accept_multiple_calls": true, "push": true, "ignore_ring_group_calls": false, "queues": "keep",
				"forward": map[string]any{"no_answer": map[string]any{"internal": nil, "external": target}, "busy": none, "unregistered": none}}}}
		}
		u, r := s.login("uma", "uma-password", "192.0.2.181"), s.login("rita", "rita-password", "192.0.2.182")
		forwarding := "/api/extensions/" + mine + "/forwarding"
		for name, hidden := range map[string]map[string]any{"a person of Support": to("extension", far), "their mailbox": to("voicemail", boxes["401"])} {
			for by, c := range map[string]*client{"uma": u, "rita": r} {
				if a := c.do("POST", forwarding+"/exceptions", map[string]any{"destination": hidden}); a.status != 400 || a.code() != "forward_target_invalid" {
					t.Errorf("%s: an exception to %s: %d %s", by, name, a.status, a.raw)
				}
				if a := c.do("PATCH", forwarding, rule(hidden)); a.status != 400 || a.code() != "forward_target_invalid" {
					t.Errorf("%s: a status rule to %s: %d %s", by, name, a.status, a.raw)
				}
			}
			id := owner.do("POST", forwarding+"/exceptions", map[string]any{"destination": hidden}).want(t, 201, "the owner's").data()["id"].(string)
			owner.do("PATCH", forwarding, rule(hidden)).want(t, 200, "the owner's rule")
			u.do("PATCH", forwarding+"/exceptions/"+id, map[string]any{"name": "Evenings", "destination": hidden}).want(t, 200, "uma renames it")
			u.do("PATCH", forwarding, rule(hidden)).want(t, 200, "uma saves the form")
		}
		for name, seen := range map[string]map[string]any{"a person of Sales": to("extension", near), "their mailbox": to("voicemail", boxes["302"]),
			"her own mailbox": to("voicemail", boxes["301"]), "a shared mailbox she reads": to("voicemail", shared)} {
			if a := u.do("POST", forwarding+"/exceptions", map[string]any{"destination": seen}); a.status != 201 {
				t.Errorf("an exception to %s: %d %s", name, a.status, a.raw)
			}
		}
		// Published, Support is in everyone's directory
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": true}).want(t, 200, "publish Support")
		u.do("POST", forwarding+"/exceptions", map[string]any{"destination": to("extension", far)}).want(t, 201, "a person of a published department")
	})
}

// A person sets their call forwards (#3187) as they would dial the number; an
// emergency number, a help line, their own number and a wrong case are
// refused, and a forward switched off keeps its number. Whoever may not change
// the extension's rules may not set them either.
func TestCallForwardRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		uma := s.addUser(owner, "uma", sales, "user")
		s.addUser(owner, "rita", sales, "receptionist")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).
			want(t, 201, "trunk").data()["id"].(string)
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{trunk}}).want(t, 201, "rule")
		mine := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma", "department_id": sales, "account_id": uma}).
			want(t, 201, "extension of uma").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Desk", "department_id": sales}).want(t, 201, "second extension")
		u, r := s.login("uma", "uma-password", "192.0.2.184"), s.login("rita", "rita-password", "192.0.2.185")
		path := "/api/extensions/" + mine + "/forwarding/calls/"
		forward := func(a map[string]any, name string) map[string]any {
			return a["forwards"].(map[string]any)[name].(map[string]any)
		}
		if a := u.do("PUT", path+"all", map[string]any{"enabled": true}); a.status != 400 || a.code() != "forward_number_missing" {
			t.Errorf("on without a number: %d %s", a.status, a.raw)
		}
		got := forward(u.do("PUT", path+"all", map[string]any{"enabled": true, "number": "0171 39200001"}).want(t, 200, "all calls").data(), "all")
		if got["enabled"] != true || got["number"] != "+4917139200001" || got["kind"] != "external_number" {
			t.Errorf("all calls %v", got)
		}
		if got = forward(u.do("PUT", path+"busy", map[string]any{"enabled": true, "number": "302"}).want(t, 200, "busy").data(), "busy"); got["number"] != "302" || got["kind"] != "extension" {
			t.Errorf("busy %v", got)
		}
		if got = forward(u.do("PUT", path+"all", map[string]any{"enabled": false}).want(t, 200, "off").data(), "all"); got["enabled"] != false || got["number"] != "+4917139200001" {
			t.Errorf("off %v", got)
		}
		for number, code := range map[string]string{"112": "forward_target_emergency", "0800 1110111": "forward_target_help_line", "301": "forward_target_invalid", "999": "forward_target_invalid"} {
			if a := u.do("PUT", path+"all", map[string]any{"enabled": true, "number": number}); a.status != 400 || a.code() != code {
				t.Errorf("%s: %d %s", number, a.status, a.raw)
			}
		}
		if a := u.do("PUT", path+"never", map[string]any{"enabled": false}); a.status != 404 || a.code() != "forward_case_not_found" {
			t.Errorf("a wrong case: %d %s", a.status, a.raw)
		}
		if a := r.do("PUT", path+"all", map[string]any{"enabled": false}); a.status != 403 {
			t.Errorf("a receptionist: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/extensions/"+mine, map[string]any{"outbound_calls": "internal"}).want(t, 200, "bar outside calls")
		if a := u.do("PUT", path+"all", map[string]any{"enabled": true, "number": "0171 39200002"}); a.status != 400 || a.code() != "forward_target_barred" {
			t.Errorf("a barred number: %d %s", a.status, a.raw)
		}
	})
}

// With several companies a rule is offered the mailboxes of its extension's
// company alone, also to somebody who reads those of the others, and what is
// offered can be saved.
func TestAForwardIsOfferedTheMailboxesOfItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		uma := s.addUser(owner, "uma", sales, "user")
		mine := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma", "department_id": sales, "account_id": uma}).
			want(t, 201, "extension of uma").data()["id"].(string)
		box := func(number, department string) string {
			return owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": number, "name": "Mailbox " + number, "department_id": department}).
				want(t, 201, "shared mailbox").data()["id"].(string)
		}
		own, other := box("690", sales), box("691", support)
		offered := func() (ids []string) {
			for _, b := range owner.do("GET", "/api/extensions/"+mine+"/forwarding/targets?kind=voicemail", nil).want(t, 200, "mailboxes").items() {
				ids = append(ids, b.(map[string]any)["id"].(string))
			}
			return ids
		}
		if ids := offered(); !slices.Contains(ids, own) || !slices.Contains(ids, other) {
			t.Fatalf("one company: the owner is offered %v, want %s and %s among them", ids, own, other)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "several companies")
		owner.do("GET", "/api/voicemail/boxes/"+other, nil).want(t, 200, "the owner reads the other company's mailbox")
		ids := offered()
		if !slices.Contains(ids, own) || slices.Contains(ids, other) {
			t.Errorf("the owner is offered %v, want %s and not %s", ids, own, other)
		}
		for i, id := range ids {
			owner.do("POST", "/api/extensions/"+mine+"/forwarding/exceptions", map[string]any{"name": "Rule", "caller_pattern": "0302312503" + strconv.Itoa(i),
				"destination": map[string]any{"kind": "voicemail", "id": id}}).want(t, 201, "a rule to an offered mailbox")
		}
	})
}
