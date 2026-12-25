package console

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A box's `allowed` says what the request may do with the box and its
// faxes, and the routes agree with it: for every role of two departments
// and every box it sees, each action is tried against its route, and the
// route lets it through exactly when `allowed` says so. Decision P107
// shows in it: fax.edit on a colleague's own box manages it and retries
// and cancels its faxes but sends from none, a front desk with fax.view and
// fax.send does not see that box, a person without an extension reads
// their box and sends nothing, a token follows the send rule, and an admin
// signed in as a person forwards nothing; with forwarding off on the
// server, nobody does. Whoever reads a box's faxes prints them on any printer
// the box may use, without fax.edit (#3049), and a token only with fax.send.
func TestAFaxBoxSaysWhatTheRoutesAllow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		owner := w.owner

		// Sales: a manager (fax.edit), a front desk (fax.view and fax.send),
		// and Paul, who reads his own box but lost his extension
		s.addUser(owner, "mia", w.sales, "manager")
		rita := s.addUser(owner, "rita", w.sales, "receptionist")
		paul := s.addUser(owner, "paul", w.sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "403", "name": "Rita", "account_id": rita, "department_id": w.sales}).want(t, 201, "rita's extension")
		paulExt := owner.do("POST", "/api/extensions", map[string]any{"number": "404", "name": "Paul", "account_id": paul, "department_id": w.sales}).want(t, 201, "paul's extension").data()["id"].(string)
		owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "make the boxes")
		owner.do("DELETE", "/api/extensions/"+paulExt, nil).want(t, 200, "paul without an extension")

		clients := map[string]*client{
			"owner": owner,
			"ben":   w.ben,
			"tina":  w.tina,
			"vera":  w.vera,
			"mia":   s.login("mia", "mia-password", "192.0.2.231"),
			"rita":  s.login("rita", "rita-password", "192.0.2.232"),
			"paul":  s.login("paul", "paul-password", "192.0.2.233"),
			// A token of vera's that only reads, and one of the owner's that only sends
			"vera-token":  w.token(t, w.vera, "192.0.2.234", map[string]any{"name": "reader", "permissions": []string{"fax.view"}}),
			"owner-token": w.token(t, owner, "192.0.2.235", map[string]any{"name": "sender", "permissions": []string{"fax.send"}}),
			// Read-only tokens: the server refuses every write of theirs
			// before a route runs, whatever they hold
			"owner-look":      w.token(t, owner, "192.0.2.238", map[string]any{"name": "look", "read_only": true, "permissions": []string{"fax.view", "fax.send", "fax.edit"}}),
			"owner-read-only": w.token(t, owner, "192.0.2.239", map[string]any{"name": "look all", "read_only": true, "full": true}),
		}
		// An admin signed in as tina
		as := s.login("olivia", ownerPassword, "192.0.2.236")
		as.stepUp(ownerPassword)
		as.do("POST", "/api/impersonation/start", map[string]string{"user_id": w.tinaID, "reason": "help with a fax"}).want(t, 200, "sign in as tina")
		clients["as-tina"] = as

		for _, name := range []string{"Hall", "Upstairs"} {
			addPrinter(t, db, name, nil)
		}

		report, probes := compareAllowed(t, db, owner, clients, "888", map[string]string{"Hall": "", "Upstairs": ""})
		sort.Strings(report)
		got := strings.Join(report, "\n") + "\n"

		// Decision P107, in words
		want := []string{
			// fax.edit on a colleague's own box: manage, retry, cancel, delete; no send
			"mia tina: read retry cancel delete unread forward edit",
			// A person without an extension reads their box and sends nothing
			"paul paul: read retry cancel delete unread forward",
			// A front desk sends from the department box
			"rita Sales fax: read send retry cancel delete unread forward pick_printer\n",
			// Their own box: no fax.edit, and any printer
			"tina tina: read send retry cancel delete unread forward pick_printer\n",
			// A token that only reads may only read
			"vera-token Sales fax: read unread\n",
			// A read-only token reads, whatever it holds
			"owner-look Sales fax: read\n",
			"owner-read-only Sales fax: read\n",
			// Signed in as tina: what tina may do, but forwarding
			"as-tina tina: read send retry cancel delete unread",
		}
		for _, line := range want {
			if !strings.Contains(got, line) {
				t.Errorf("want %q in\n%s", line, got)
			}
		}
		// The front desk does not see a colleague's own box
		for _, line := range report {
			if strings.HasPrefix(line, "rita tina:") || strings.HasPrefix(line, "rita paul:") {
				t.Errorf("the front desk sees a person's own box: %s", line)
			}
		}

		// With forwarding off on the server, no box offers it and no route lets it through
		owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "off"}).want(t, 200, "forwarding off")
		for name, c := range clients {
			for _, it := range c.do("GET", "/api/fax/boxes?limit=500", nil).want(t, 200, name+"'s boxes").items() {
				b := it.(map[string]any)
				id := b["id"].(string)
				if b["allowed"].(map[string]any)["forward"] != false {
					t.Errorf("%s on %s: allowed offers forward while it is off", name, b["name"])
				}
				if a := c.do("POST", "/api/faxes/"+probes[id].in+"/forward", map[string]any{"to": []string{"a@example.com"}}); through(a) {
					t.Errorf("%s forwards from %s while it is off: %d", name, b["name"], a.status)
				}
			}
		}
	})
}

// addPrinter stores a printer nobody asks, for a department or for all.
func addPrinter(t *testing.T, db *store.DB, name string, department any) {
	t.Helper()
	now := store.TimeValue(time.Now())
	if _, err := db.Insert(t.Context(), `INSERT INTO fax_printers (name, department_id, host, port, path, created_at, updated_at) VALUES (?, ?, 'printer.example.com', 631, '/ipp/print', ?, ?)`,
		name, department, now, now); err != nil {
		t.Fatal(err)
	}
}

// printsOn tries each printer on a fax and answers how many took it: those of
// the box's department and those for all, given with their department ("" for
// all). Another company's answers like one that is not there, and the list of
// printers names none of them and tells nothing but ids and names.
func printsOn(t *testing.T, db *store.DB, who string, c *client, box map[string]any, faxID string, printers map[string]string) int {
	t.Helper()
	if _, err := db.Exec(t.Context(), `DELETE FROM fax_prints WHERE fax_id = ?`, faxID); err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, it := range c.do("GET", "/api/faxes/"+faxID+"/printers", nil).want(t, 200, who+"'s printers").items() {
		p := it.(map[string]any)
		if listed[fmt.Sprint(p["name"])] = true; len(p) != 2 || p["id"] == nil {
			t.Errorf("%s on %s learns %v of a printer", who, box["name"], p)
		}
	}
	missing := c.do("POST", "/api/faxes/"+faxID+"/print", map[string]any{"printer_id": "999999"})
	took := 0
	for name, department := range printers {
		var id int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM fax_printers WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		may := department == "" || department == box["department_id"]
		if listed[name] != may {
			t.Errorf("%s on %s: the list names %s %v, want %v", who, box["name"], name, listed[name], may)
		}
		a := c.do("POST", "/api/faxes/"+faxID+"/print", map[string]any{"printer_id": fmt.Sprint(id)})
		if through(a) {
			if took++; a.status != 200 {
				t.Errorf("%s on %s: printing on %s answers %d %s", who, box["name"], name, a.status, a.raw)
			}
		}
		if !may && (a.status != missing.status || a.code() != missing.code()) {
			t.Errorf("%s on %s: another company's %s answers %d %s, one that is not there %d %s", who, box["name"], name, a.status, a.code(), missing.status, missing.code())
		}
	}
	return took
}

// faxProbe are the faxes of a box the comparison tries the routes on.
type faxProbe struct{ in, out, busy string }

// through is what a route answered: let through (true), refused (false).
func through(a answer) bool {
	if a.status == 403 || a.status == 404 {
		return false
	}
	// Sending needs an extension of one's own as well
	return a.code() != "fax_no_extension"
}

// compareAllowed gives every box a fax in, a fax sent (retry and cancel
// find it not retryable, once the rule let them through) and one being
// sent (delete finds it in use), then for each client and each box it
// lists tries every action against its route and fails where `allowed`
// says otherwise. A box or a fax of a box a client does not list answers
// it 404. sendTo is the internal number of a box, which a sender
// without an extension reaches too, printers are the server's with their
// department (printsOn). It returns one line per client and box with what `allowed`
// says yes to, and the probes.
func compareAllowed(t *testing.T, db *store.DB, owner *client, clients map[string]*client, sendTo string, printers map[string]string) ([]string, map[string]faxProbe) {
	t.Helper()
	// Every box gets a fax in, a fax sent (retry and cancel find it not
	// retryable, once the rule let them through) and one being sent
	// (delete finds it in use)
	boxes := owner.do("GET", "/api/fax/boxes?limit=500", nil).want(t, 200, "every box").items()
	probes := map[string]faxProbe{}
	now := store.TimeValue(time.Now())
	for _, it := range boxes {
		b := it.(map[string]any)
		id := b["id"].(string)
		add := func(direction, status string) string {
			fx, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, remote_number, pages, file, file_bytes, created_at)
				SELECT id, department_id, ?, ?, '03023125950', 1, 'fax/probe.pdf', 1, ? FROM fax_boxes WHERE id = ?`, direction, status, now, id)
			if err != nil {
				t.Fatal(err)
			}
			return fmt.Sprint(fx)
		}
		probes[id] = faxProbe{in: add("in", "received"), out: add("out", "sent"), busy: add("out", "sending")}
	}

	var report []string
	for name, c := range clients {
		seen := map[string]bool{}
		for _, it := range c.do("GET", "/api/fax/boxes?limit=500", nil).want(t, 200, name+"'s boxes").items() {
			b := it.(map[string]any)
			id := b["id"].(string)
			seen[id] = true
			allowed, ok := b["allowed"].(map[string]any)
			if !ok {
				t.Fatalf("%s: box %s answers no allowed: %v", name, id, b)
			}
			p := probes[id]
			got := map[string]bool{
				"read": through(c.do("GET", "/api/fax/boxes/"+id, nil)),
				// A box's internal number: past the extension's check, and no fax goes out without a file
				"send":   through(c.faxForm("/api/faxes", map[string]string{"box_id": id, "number": sendTo})),
				"retry":  through(c.do("POST", "/api/faxes/"+p.out+"/retry", nil)),
				"cancel": through(c.do("POST", "/api/faxes/"+p.out+"/cancel", nil)),
				"delete": through(c.do("DELETE", "/api/faxes/"+p.busy, nil)),
				"unread": through(c.do("POST", "/api/faxes/"+p.in+"/unread", nil)),
				// No box here has a printer
				"print":   through(c.do("POST", "/api/faxes/"+p.in+"/print", nil)) && b["printer_id"] != nil,
				"forward": through(c.do("POST", "/api/faxes/"+p.in+"/forward", map[string]any{"to": []string{}})),
				"edit":    through(c.do("PATCH", "/api/fax/boxes/"+id, map[string]any{})),
				// Offered where there is a choice
				"pick_printer": printsOn(t, db, name, c, b, p.in, printers) > 1,
			}
			for action, route := range got {
				if allowed[action] != route {
					t.Errorf("%s on %s (%s): allowed says %s %v, the route %v", name, b["name"], id, action, allowed[action], route)
				}
			}
			var yes []string
			for _, a := range []string{"read", "send", "retry", "cancel", "delete", "unread", "forward", "print", "edit", "pick_printer"} {
				if allowed[a] == true {
					yes = append(yes, a)
				}
			}
			report = append(report, fmt.Sprintf("%s %s: %s", name, b["name"], strings.Join(yes, " ")))
		}
		// It adds no knowledge: a box not listed and its faxes answer 404
		for id, p := range probes {
			if seen[id] {
				continue
			}
			if a := c.do("GET", "/api/fax/boxes/"+id, nil); a.status != 404 {
				t.Errorf("%s reads box %s it does not see: %d", name, id, a.status)
			}
			for _, fx := range []string{p.in, p.out} {
				if a := c.do("GET", "/api/faxes/"+fx, nil); a.status != 404 {
					t.Errorf("%s reads fax %s of box %s it does not see: %d", name, fx, id, a.status)
				}
				if a := c.do("GET", "/api/faxes/"+fx+"/printers", nil); a.status != 404 {
					t.Errorf("%s reads the printers of fax %s of box %s it does not see: %d", name, fx, id, a.status)
				}
				if a := c.do("POST", "/api/faxes/"+fx+"/print", map[string]any{"printer_id": "1"}); through(a) {
					t.Errorf("%s prints fax %s of box %s it does not see: %d", name, fx, id, a.status)
				}
			}
		}
	}
	return report, probes
}

// In multi-company mode each department is a company (#1546): the same
// comparison of `allowed` with the routes, with a company admin, a system
// admin, a person with a system role, a front desk and a person in each
// of two companies, and a team box in each. The company's people list no
// box of the other company, and such a box and its faxes answer them 404;
// a system role belongs to the host and reaches both.
func TestAFaxBoxSaysWhatTheRoutesAllowInMultiCompanyMode(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		companies := map[string]string{"sales": s.department(owner, "Sales"), "support": s.department(owner, "Support")}
		owner.do("PATCH", "/api/departments/"+companies["sales"], map[string]any{"number_range_start": "200", "number_range_end": "299"}).want(t, 200, "sales range")
		owner.do("PATCH", "/api/departments/"+companies["support"], map[string]any{"number_range_start": "300", "number_range_end": "399"}).want(t, 200, "support range")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")

		clients := map[string]*client{"owner": owner}
		company := map[string]string{}
		ip := 40
		for name, dept := range companies {
			first := map[string]int{"sales": 200, "support": 300}[name]
			var members []string
			for i, role := range []string{"group_admin", "system_admin", "receptionist", "user"} {
				user := name + "-" + role
				id := s.addUser(owner, user, dept, map[string]string{"system_admin": "user"}[role]+map[bool]string{true: role}[role != "system_admin"])
				if role == "system_admin" {
					// A person of the company who holds the system role
					owner.do("PUT", "/api/users/"+id+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, user+"'s system role")
				}
				owner.do("POST", "/api/extensions", map[string]any{"number": fmt.Sprint(first + 1 + i), "name": user, "account_id": id, "department_id": dept}).
					want(t, 201, user+"'s extension")
				ip++
				clients[user] = s.login(user, user+"-password", fmt.Sprintf("192.0.2.%d", ip))
				company[user] = dept
				members = append(members, id)
			}
			owner.do("POST", "/api/fax/boxes", map[string]any{"name": name + " team", "kind": "shared", "department_id": dept, "member_ids": members[2:],
				"number": fmt.Sprint(first + 50)}).
				want(t, 201, name+"'s team box")
		}
		owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "make the boxes")

		addPrinter(t, db, "Hall", nil)
		addPrinter(t, db, "Sales office", companies["sales"])

		report, _ := compareAllowed(t, db, owner, clients, "250", map[string]string{"Hall": "", "Sales office": companies["sales"]})
		sort.Strings(report)
		got := strings.Join(report, "\n") + "\n"
		for _, line := range []string{
			// A company admin manages the company's boxes, a person's own included
			"sales-group_admin sales-user: read retry cancel delete unread forward edit pick_printer\n",
			// A member of a team box reads it. Sales has a printer of its own
			// besides the one for all, support does not and is not told
			"sales-user sales team: read send retry cancel delete unread forward pick_printer\n",
			"support-user support team: read send retry cancel delete unread forward\n",
			// Nor is there a choice for the owner on a box of support
			"owner support team: read send retry cancel delete unread forward edit\n",
		} {
			if !strings.Contains(got, line) {
				t.Errorf("want %q in\n%s", line, got)
			}
		}
		// An internal number of the other company is no box to fax to
		if a := clients["support-receptionist"].sendFax(map[string]string{"number": "250"}, faxPNG()); a.status == 201 {
			t.Errorf("support faxes the sales team box: %d %s", a.status, a.raw)
		}
		// A company's people list no box of the other company; a system
		// role belongs to the host and reaches every company (docs/chat.md)
		for name, c := range clients {
			others := 0
			for _, it := range c.do("GET", "/api/fax/boxes?limit=500", nil).want(t, 200, name+"'s boxes").items() {
				if b := it.(map[string]any); b["department_id"] != company[name] {
					others++
					if name != "owner" && !strings.HasSuffix(name, "-system_admin") {
						t.Errorf("%s lists %s of another company", name, b["name"])
					}
				}
			}
			if strings.HasSuffix(name, "-system_admin") && others == 0 {
				t.Errorf("%s, a host role, lists no box of the other company", name)
			}
		}
	})
}
