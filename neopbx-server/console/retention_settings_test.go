package console

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/openapi"
)

// keepName is what a member that says how long, or how much of, something
// is kept is called, and what an archive or a schedule takes.
var keepName = regexp.MustCompile(`retention|(^|_)keep(_|$)|(^|_)days($|_)|purge|delete_after|expire_after|max_total|^archive_t|^frequency$`)

// keepsNothing are the members of such a name that delete nothing, each
// with what it does.
var keepsNothing = map[string]string{
	"PATCH /api/certificates/settings warn_days":                                 "when a warning comes",
	"POST /api/settings/oidc/providers fresh_sign_in_days":                       "how old a sign-in may be",
	"PATCH /api/settings/oidc/providers/{id} fresh_sign_in_days":                 "how old a sign-in may be",
	"POST /api/extensions/{id}/status-schedule days":                             "days of the week",
	"POST /api/extensions/{id}/forwarding/exceptions hours.days":                 "days of the week",
	"PATCH /api/extensions/{id}/forwarding/exceptions/{exception_id} hours.days": "days of the week",
	"POST /api/call-flows document.nodes.config.times.days":                      "days of the week",
	"POST /api/call-flows/check document.nodes.config.times.days":                "days of the week",
	"PUT /api/call-flows/{id}/draft document.nodes.config.times.days":            "days of the week",
	"PATCH /api/media/settings ice_host_candidates.keep_local":                   "which address a browser hears",
	"POST /api/queues followup_days":                                             "how long a missed call is listed; its call stays",
	"PATCH /api/queues/{id} followup_days":                                       "how long a missed call is listed; its call stays",
	"PATCH /api/voicemail/settings archive_after_days":                           "when a copy is made",
	"PATCH /api/recordings/settings archive_after_days":                          "when a copy is made",
	"PATCH /api/fax/settings archive_after_days":                                 "when a copy is made",
	"PATCH /api/chat/settings close_after_days":                                  "when a chat is closed; it stays",
	"PATCH /api/recordings/settings archive_target_id":                           "a recording does not wait for its copy",
	"POST /api/report-schedules frequency":                                       "when a report is mailed",
	"PATCH /api/report-schedules/{id} frequency":                                 "when a report is mailed",
	"POST /api/schedules open_days":                                              "dates with hours of their own",
	"PATCH /api/schedules/{id} open_days":                                        "dates with hours of their own",
	"POST /api/settings/call-records/test keep_days":                             "a test that saves nothing",
	"POST /api/settings/call-records/test max_total_mb":                          "a test that saves nothing",
}

// keepSetting is a setting of how long something is kept.
type keepSetting struct {
	// path is the address to write to, where it is not the route's own.
	path string
	// with are the members the route needs besides.
	with map[string]any
	// more and less are two values that keep more and less; less is below
	// what the server starts with too.
	more, less any
	// forever is set where 0 keeps for ever.
	forever bool
	// logged is what the audit entry calls the member, where not the same.
	logged string
	// code refuses a token, retention_token when empty.
	code string
	// stepUp: the route asks a session for a step-up for every change.
	stepUp bool
}

// Whatever sets how long the server keeps something: an API token can only
// keep more, and a person needs the step-up to keep less, which "for ever"
// to a number is too. The audit log has both numbers (#2791). A member of
// openapi.json that is named like such a setting is in one of the two
// lists, so a new one cannot miss the guard (Keeping.MayKeepLess). What ends
// or moves an archive (#2820) and a schedule whose backups go back less far
// (#2821) are such settings too. A change is held against what is saved when
// it is written, not when it came (#2818).
func TestOnlyASignedInPersonKeepsAnythingForLess(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		// Signed in without a step-up; every write to a list of its own
		person := s.login("olivia", ownerPassword, "192.0.2.82")
		rule := owner.do("POST", "/api/recording-rules", map[string]any{"name": "All", "applies_to": "server", "mode": "always"}).
			want(t, 201, "rule").data()["id"].(string)
		var targets []string
		for _, name := range []string{"NAS", "Cellar"} {
			targets = append(targets, owner.do("POST", "/api/backup-targets", map[string]any{"name": name, "kind": "folder", "path": t.TempDir(), "own_disk": true}).
				want(t, 201, "target").data()["id"].(string))
		}
		schedule := func(count, days int) map[string]any {
			return map[string]any{"enabled": false, "frequency": "daily", "time": "02:30", "weekday": 1, "keep_count": count, "keep_days": days,
				"leave_out": []string{}, "target_ids": []string{}}
		}
		settings := map[string]keepSetting{
			"PATCH /api/calling/settings journal_retention_days":    {more: 900, less: 30, forever: true},
			"PATCH /api/voicemail/settings retention_days":          {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/voicemail/settings archive_keep":            {more: true, less: false, stepUp: true},
			"PATCH /api/fax/settings retention_days":                {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/fax/settings archive_keep":                  {more: true, less: false, stepUp: true},
			"PATCH /api/recordings/settings retention_days":         {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/recordings/settings message_retention_days": {more: 900, less: 20, forever: true, stepUp: true},
			"POST /api/recording-rules retention_days": {more: 3650, less: 7,
				with: map[string]any{"name": "Another", "applies_to": "server", "mode": "always"}},
			"PATCH /api/recording-rules/{id} retention_days":    {path: "/api/recording-rules/" + rule, more: 3650, less: 7},
			"PATCH /api/chat/settings retention_days":           {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/chat/settings visitor_retention_days":   {more: 900, less: 30, stepUp: true},
			"PUT /api/settings/logs event_retention_days":       {more: 900, less: 30, stepUp: true},
			"PUT /api/settings/logs agent_state_retention_days": {more: 900, less: 30, stepUp: true},
			"PUT /api/settings/logs report_run_retention_days":  {more: 900, less: 30, stepUp: true},
			"PATCH /api/settings/call-records keep_days":        {more: 900, less: 5, code: "call_records_keep_token", stepUp: true},
			"PATCH /api/settings/call-records max_total_mb":     {more: 5000, less: 20, code: "call_records_keep_token", stepUp: true},
			"PUT /api/backups/schedule keep_count":              {with: schedule(7, 30), more: 20, less: 3, forever: true},
			"PUT /api/backups/schedule keep_days":               {with: schedule(7, 30), more: 200, less: 3, forever: true},
			"PUT /api/meetings/settings recording_retention_days": {with: map[string]any{"max_participants": 50, "dial_in_number": ""}, more: 900, less: 30,
				forever: true, stepUp: true},
			"PUT /api/backups/schedule frequency":             {with: schedule(7, 30), more: "daily", less: "hourly"},
			"PATCH /api/voicemail/settings archive_target_id": {more: targets[0], less: "", stepUp: true},
			"PATCH /api/fax/settings archive_target_id":       {more: targets[0], less: "", stepUp: true},
			"PATCH /api/chat/settings archive_target_id":      {more: targets[0], less: "", logged: "target_id", stepUp: true},
			"PATCH /api/chat/settings archive_team_chats": {with: map[string]any{"archive_target_id": targets[0]}, more: true, less: false,
				logged: "team_chats", stepUp: true},
		}
		for _, name := range keepMembers(t) {
			c, there := settings[name]
			if _, not := keepsNothing[name]; there == not {
				t.Errorf("%s says how long something is kept: put it behind Keeping.MayKeepLess and into this test, or into keepsNothing with the reason", name)
				continue
			} else if not {
				continue
			}
			delete(settings, name)
			f := strings.Fields(name)
			path, member, code := f[1], f[2], "retention_token"
			if c.path != "" {
				path = c.path
			}
			if c.code != "" {
				code = c.code
			}
			set := func(who *client, v any) answer {
				if f[0] == "POST" {
					// Each new rule meets the setting alone. How it meets other
					// rules: TestARuleTakesCallsFromALongerOneOnlyByASignedInPerson
					if _, err := db.Exec(t.Context(), `UPDATE recording_rules SET enabled = 0`); err != nil {
						t.Fatal(err)
					}
				}
				body := map[string]any{member: v}
				for k, w := range c.with {
					if k != member {
						body[k] = w
					}
				}
				return who.do(f[0], path, body)
			}
			ok := func(what string, a answer) {
				t.Helper()
				if a.status != 200 && a.status != 201 {
					t.Errorf("%s: %s: %d %s", name, what, a.status, a.raw)
				}
			}
			refused := func(what string, a answer, code string) {
				t.Helper()
				if a.status != 403 || a.code() != code {
					t.Errorf("%s: %s: %d %s", name, what, a.status, a.raw)
				}
			}
			ok("the start", set(owner, c.less))
			ok("a token keeps more", set(script, c.more))
			ok("a token keeps the same", set(script, c.more))
			refused("a token keeps less", set(script, c.less), code)
			refused("a session without a step-up", set(person, c.less), "step_up_required")
			before := c.more
			if c.forever {
				ok("a token keeps for ever", set(script, 0))
				refused("a token ends for ever", set(script, c.more), code)
				refused("a session ends for ever", set(person, c.more), "step_up_required")
				before = 0
			} else if !c.stepUp {
				ok("a session keeps more", set(person, c.more))
			}
			ok("after a step-up", set(owner, c.less))
			log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw)
			if f[0] == "POST" {
				before = 90 // a new rule against the server's setting
				if v := owner.do("GET", "/api/recordings/settings", nil).want(t, 200, "settings").data()["retention_days"]; v != nil {
					before = v
				}
			}
			logged := member
			if c.logged != "" {
				logged = c.logged
			}
			for k, v := range map[string]any{logged: c.less, "previous_" + logged: before} {
				v, _ := json.Marshal(v)
				if want := fmt.Sprintf(`"%s":%s`, k, v); !strings.Contains(log, want) {
					t.Errorf("%s: the audit log lacks %s: %s", name, want, log)
				}
			}
			if member == "archive_target_id" {
				ok("the archive on", set(owner, targets[0]))
				refused("a token moves the archive", set(script, targets[1]), code)
				refused("a session moves the archive", set(person, targets[1]), "step_up_required")
				ok("the archive moves after a step-up", set(owner, targets[1]))
				ok("the archive off", set(owner, c.less))
			}
			if f[0] == "POST" {
				continue // nothing is saved yet that another request changes
			}
			// Another request saves more while this one, which would keep as
			// much as was saved when it came, waits its turn
			shorter := savedSettings(t, db)
			ok("more again", set(owner, before))
			longer := savedSettings(t, db)
			longer.write(t, db, shorter)
			keeping := s.srv.Auth().Keeping()
			answers := make(chan answer)
			go func() { answers <- set(script, c.less) }()
			select {
			case a := <-answers:
				t.Errorf("%s: a change did not wait for the one under way: %d", name, a.status)
				keeping.Done()
				continue
			case <-time.After(30 * time.Millisecond):
			}
			shorter.write(t, db, longer)
			keeping.Done()
			refused("a token keeps less than another request just saved", <-answers, code)
			longer.write(t, db, shorter)
		}
		for _, name := range slices.Sorted(maps.Keys(settings)) {
			t.Errorf("%s is not in openapi.json", name)
		}
	})
}

// settingsRows are the saved settings: the rows of server_config by key, and
// the days of each recording rule.
type settingsRows struct {
	config map[string]string
	rules  map[int64]sql.Null[int64]
}

func savedSettings(t *testing.T, db *store.DB) settingsRows {
	t.Helper()
	out := settingsRows{map[string]string{}, map[int64]sql.Null[int64]{}}
	config, err := db.AllConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(out.config, config)
	rows, err := db.Query(t.Context(), `SELECT id, retention_days FROM recording_rules`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var days sql.Null[int64]
		if err := rows.Scan(&id, &days); err != nil {
			t.Fatal(err)
		}
		out.rules[id] = days
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// write changes what is saved from s to next.
func (s settingsRows) write(t *testing.T, db *store.DB, next settingsRows) {
	t.Helper()
	if err := db.InTx(t.Context(), func(tx *store.Tx) error {
		for k, v := range next.config {
			if s.config[k] != v {
				if err := store.PutConfig(t.Context(), tx, k, v, time.Now()); err != nil {
					return err
				}
			}
		}
		for id, days := range next.rules {
			if _, err := tx.Exec(t.Context(), `UPDATE recording_rules SET retention_days = ? WHERE id = ?`, days, id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A recording rule's days hold for the messages of call flows too, whose
// setting is another one: a rule that keeps recordings longer and messages
// shorter than before is one that keeps something for less (#2827).
func TestARuleKeepsMessagesForLess(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"retention_days": 10}).want(t, 200, "settings")
		rule := func(days int) map[string]any {
			return map[string]any{"name": "All", "applies_to": "server", "mode": "always", "retention_days": days}
		}
		if a := script.do("POST", "/api/recording-rules", rule(20)); a.status != 403 || a.code() != "retention_token" {
			t.Errorf("a token's rule: %d %s", a.status, a.raw)
		}
		id := script.do("POST", "/api/recording-rules", rule(0)).want(t, 201, "a rule without days").data()["id"].(string)
		if a := script.do("PATCH", "/api/recording-rules/"+id, map[string]any{"retention_days": 20}); a.status != 403 || a.code() != "retention_token" {
			t.Errorf("a token's change: %d %s", a.status, a.raw)
		}
		script.do("PATCH", "/api/recording-rules/"+id, map[string]any{"retention_days": 40}).want(t, 200, "longer for both")
	})
}

// A rule that keeps longer than the settings holds only while it is there, is
// on and applies to the same calls: what ends that keeps new recordings for
// less, and so does switching on a rule with fewer days (#2861).
func TestARuleThatKeepsLongerEndsOnlyByASignedInPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		person := s.login("olivia", ownerPassword, "192.0.2.82")
		dept := defaultDepartment(t, owner)
		rule := func(days int, enabled bool) string {
			return "/api/recording-rules/" + owner.do("POST", "/api/recording-rules", map[string]any{"name": "All", "applies_to": "server",
				"mode": "always", "retention_days": days, "enabled": enabled}).want(t, 201, "rule").data()["id"].(string)
		}
		off := map[string]any{"enabled": false}
		// Recordings go after 90 days, messages from call flows after 30
		for _, c := range []struct {
			name, method string
			days         int
			off          bool // the rule starts switched off
			body         map[string]any
			less         bool
			previous     string
			now          string
		}{
			{"delete", "DELETE", 3650, false, nil, true, `"previous_retention_days":3650`, `"retention_days":90`},
			{"switch off", "PATCH", 3650, false, off, true, `"previous_retention_days":3650`, `"retention_days":90`},
			{"another department only", "PATCH", 3650, false, map[string]any{"applies_to": "department", "department_id": dept}, true, `"previous_retention_days":3650`, `"retention_days":90`},
			{"another direction only", "PATCH", 3650, false, map[string]any{"direction": "inbound"}, true, `"previous_retention_days":3650`, `"retention_days":90`},
			{"delete, less for messages", "DELETE", 60, false, nil, true, `"previous_message_retention_days":60`, `"message_retention_days":30`},
			{"switch on fewer days", "PATCH", 7, true, map[string]any{"enabled": true}, true, `"previous_retention_days":90`, `"retention_days":7`},
			{"delete fewer days", "DELETE", 7, false, nil, false, "", ""},
			{"delete without days", "DELETE", 0, false, nil, false, "", ""},
			{"delete one that is off", "DELETE", 3650, true, nil, false, "", ""},
			{"switch on more days", "PATCH", 3650, true, map[string]any{"enabled": true}, false, "", ""},
			{"another name", "PATCH", 3650, false, map[string]any{"name": "Every call"}, false, "", ""},
		} {
			path := rule(c.days, !c.off)
			if !c.less {
				script.do(c.method, path, c.body).want(t, 200, c.name)
				continue
			}
			if a := script.do(c.method, path, c.body); a.status != 403 || a.code() != "retention_token" {
				t.Errorf("%s: a token: %d %s", c.name, a.status, a.raw)
			}
			if a := person.do(c.method, path, c.body); a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s: a session without a step-up: %d %s", c.name, a.status, a.raw)
			}
			owner.do(c.method, path, c.body).want(t, 200, c.name)
			log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw)
			if !strings.Contains(log, c.previous) || !strings.Contains(log, c.now) {
				t.Errorf("%s: the audit log lacks %s or %s: %s", c.name, c.previous, c.now, log)
			}
		}
		// A conference room is recorded only by a rule of its own; the next one
		// would be compared with the settings
		room := owner.do("POST", "/api/conference-rooms", map[string]any{"number": "8790", "name": "Board", "department_id": dept}).
			want(t, 201, "room").data()["id"].(string)
		id := owner.do("POST", "/api/recording-rules", map[string]any{"name": "Board", "applies_to": "conference_room", "target_id": room,
			"mode": "always", "retention_days": 3650}).want(t, 201, "a room's rule").data()["id"].(string)
		if a := script.do("DELETE", "/api/recording-rules/"+id, nil); a.status != 403 || a.code() != "retention_token" {
			t.Errorf("a room's rule deleted by a token: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/recording-rules/"+id, nil).want(t, 200, "a room's rule deleted")
	})
}

// A rule also takes calls from one that keeps them longer, by being more
// specific or by standing before it: each way to get there takes a signed-in
// person, and none that keeps them as long or longer does (#2866).
func TestARuleTakesCallsFromALongerOneOnlyByASignedInPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		person := s.login("olivia", ownerPassword, "192.0.2.82")
		dept := defaultDepartment(t, owner)
		const path = "/api/recording-rules"
		rule := func(days int, more map[string]any) map[string]any {
			body := map[string]any{"name": "Rule", "applies_to": "server", "mode": "always", "retention_days": days}
			maps.Copy(body, more)
			return body
		}
		member := map[string]any{"applies_to": "department", "department_id": dept}
		with := func(more map[string]any) map[string]any {
			out := maps.Clone(member)
			maps.Copy(out, more)
			return out
		}
		owner.do("POST", path, rule(3650, map[string]any{"position": 5})).want(t, 201, "the rule that keeps longest")
		for _, c := range []struct {
			name   string
			begin  map[string]any // the rule before the change, nil for a new one
			change map[string]any
			less   bool
		}{
			{"a new rule for a department", nil, rule(400, member), true},
			{"one without days", nil, rule(0, member), true},
			{"one before the other", nil, rule(400, map[string]any{"position": 1}), true},
			{"one behind the other", nil, rule(400, map[string]any{"position": 9}), false},
			{"one that keeps as long", nil, rule(3650, member), false},
			{"moved before the other", rule(400, map[string]any{"position": 9}), map[string]any{"position": 1}, true},
			{"switched on", rule(400, with(map[string]any{"enabled": false})), map[string]any{"enabled": true}, true},
			{"for a department only", rule(400, map[string]any{"position": 9}), member, true},
			{"for more calls", rule(400, map[string]any{"position": 1, "direction": "inbound"}), map[string]any{"direction": "all"}, true},
			{"more days", rule(3700, member), map[string]any{"retention_days": 7000}, false},
		} {
			method, at, status := "POST", path, 201
			if c.begin != nil {
				id := owner.do("POST", path, c.begin).want(t, 201, c.name).data()["id"].(string)
				method, at, status = "PATCH", path+"/"+id, 200
			}
			if c.less {
				if a := script.do(method, at, c.change); a.status != 403 || a.code() != "retention_token" {
					t.Errorf("%s: a token: %d %s", c.name, a.status, a.raw)
				}
				if a := person.do(method, at, c.change); a.status != 403 || a.code() != "step_up_required" {
					t.Errorf("%s: a session without a step-up: %d %s", c.name, a.status, a.raw)
				}
			}
			by := script
			if c.less {
				by = owner
			}
			id := by.do(method, at, c.change).want(t, status, c.name).data()["id"].(string)
			log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw)
			if now := strings.Contains(log, `"previous_retention_days":3650`); now != c.less {
				t.Errorf("%s: the days before in the audit log: %v, want %v: %s", c.name, now, c.less, log)
			}
			owner.do("DELETE", path+"/"+id, nil).want(t, 200, "clean up")
		}
		// The rule of an extension that moved to another department since: its
		// calls go to that department's rule
		other := owner.do("POST", "/api/departments", map[string]any{"name": "Moved to"}).want(t, 201, "department").data()["id"].(string)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "377", "name": "Mover", "department_id": dept}).want(t, 201, "extension").data()["id"].(string)
		id := owner.do("POST", path, rule(3650, map[string]any{"applies_to": "extension", "target_id": ext})).want(t, 201, "its rule").data()["id"].(string)
		owner.do("POST", path, rule(100, map[string]any{"applies_to": "department", "department_id": other})).want(t, 201, "the other department's rule")
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": other}).want(t, 200, "move")
		if a := script.do("DELETE", path+"/"+id, nil); a.status != 403 || a.code() != "retention_token" {
			t.Errorf("the rule of an extension that moved, deleted by a token: %d %s", a.status, a.raw)
		}
	})
}

// Emptying the event log deletes for good too (#2820).
func TestOnlyASignedInPersonEmptiesTheEventLog(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		if err := eventlog.Write(t.Context(), db, eventlog.CodeFailoverSyncFailed, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
		if a := script.do("DELETE", "/api/event-log", nil); a.status != 403 || a.code() != "retention_token" {
			t.Errorf("a token: %d %s", a.status, a.raw)
		}
		if a := s.login("olivia", ownerPassword, "192.0.2.82").do("DELETE", "/api/event-log", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		if n := owner.do("DELETE", "/api/event-log", nil).want(t, 200, "after a step-up").data()["deleted"]; n == 0.0 {
			t.Error("the event was gone before")
		}
	})
}

// keepMembers are the members of every request body named like a setting of
// how long something is kept, as "PATCH /api/x member", also of the objects
// and lists in it ("hours.days").
func keepMembers(t *testing.T) []string {
	t.Helper()
	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openapi.Raw(), &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(route, in string, schema map[string]any, refs ...string)
	walk = func(route, in string, schema map[string]any, refs ...string) {
		if ref, ok := schema["$ref"].(string); ok {
			if slices.Contains(refs, ref) {
				return // a schema that holds itself
			}
			refs = append(slices.Clone(refs), ref)
			schema = doc.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
		}
		for _, k := range []string{"allOf", "oneOf", "anyOf"} {
			list, _ := schema[k].([]any)
			for _, x := range list {
				walk(route, in, x.(map[string]any), refs...)
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for name, v := range props {
			if keepName.MatchString(name) {
				out = append(out, route+" "+in+name)
			}
			if inner, ok := v.(map[string]any); ok {
				walk(route, in+name+".", inner, refs...)
			}
		}
		if items, ok := schema["items"].(map[string]any); ok {
			walk(route, in, items, refs...)
		}
	}
	for path, methods := range doc.Paths {
		for method, raw := range methods {
			var op struct {
				RequestBody struct {
					Content map[string]struct {
						Schema map[string]any `json:"schema"`
					} `json:"content"`
				} `json:"requestBody"`
			}
			if json.Unmarshal(raw, &op) != nil {
				continue // parameters, a list
			}
			for _, c := range op.RequestBody.Content {
				walk(strings.ToUpper(method)+" "+path, "", c.Schema)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
