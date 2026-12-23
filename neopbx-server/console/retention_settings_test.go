package console

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/openapi"
)

// keepName is what a member that says how long, or how much of, something
// is kept is called.
var keepName = regexp.MustCompile(`retention|(^|_)keep(_|$)|(^|_)days($|_)|purge|delete_after|expire_after|max_total`)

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
	// code refuses a token, retention_token when empty.
	code string
	// stepUp: the route asks a session for a step-up for every change.
	stepUp bool
}

// Whatever sets how long the server keeps something: an API token can only
// keep more, and a person needs the step-up to keep less, which "for ever"
// to a number is too. The audit log has both numbers (#2791). A member of
// openapi.json that is named like such a setting is in one of the two
// lists, so a new one cannot miss the guard (authn.MayKeepLess).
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
		schedule := func(count, days int) map[string]any {
			return map[string]any{"enabled": false, "frequency": "daily", "time": "02:30", "weekday": 1, "keep_count": count, "keep_days": days,
				"leave_out": []string{}, "target_ids": []string{}}
		}
		settings := map[string]keepSetting{
			"PATCH /api/calling/settings journal_retention_days": {more: 900, less: 30, forever: true},
			"PATCH /api/voicemail/settings retention_days":       {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/voicemail/settings archive_keep":         {more: true, less: false, stepUp: true},
			"PATCH /api/fax/settings retention_days":             {more: 900, less: 30, forever: true, stepUp: true},
			"PATCH /api/fax/settings archive_keep":               {more: true, less: false, stepUp: true},
			"PATCH /api/recordings/settings retention_days":      {more: 900, less: 30, forever: true, stepUp: true},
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
		}
		for _, name := range keepMembers(t) {
			c, there := settings[name]
			if _, not := keepsNothing[name]; there == not {
				t.Errorf("%s says how long something is kept: put it behind authn.MayKeepLess and into this test, or into keepsNothing with the reason", name)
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
			for k, v := range map[string]any{member: c.less, "previous_" + member: before} {
				if want := fmt.Sprintf(`"%s":%v`, k, v); !strings.Contains(log, want) {
					t.Errorf("%s: the audit log lacks %s: %s", name, want, log)
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(settings)) {
			t.Errorf("%s is not in openapi.json", name)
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
