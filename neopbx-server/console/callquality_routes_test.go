package console

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// qualityReport is a summary as the web caller sends it, of a call that
// lasted durationMS.
func qualityReport(device string, durationMS int64, level string) map[string]any {
	reason := any(nil)
	if level != "good" {
		reason = "packet_loss"
	}
	return map[string]any{
		"device_id": device, "direction": "outgoing", "duration_ms": durationMS, "samples": durationMS / 2000,
		"codec": "opus", "mos": map[string]float64{"good": 4.38, "fair": 3.8, "poor": 2.1}[level], "level": level, "reason": reason,
		"average":        map[string]any{"packets_lost_percent": 12.5, "jitter_ms": 8, "rtt_ms": 42, "bitrate_kbps": 31.2, "concealed_percent": 12},
		"worst":          map[string]any{"offset_ms": 4000, "duration_ms": 10000, "mos": 1.6, "reason": reason, "packets_lost_percent": 25, "jitter_ms": 9, "rtt_ms": 44},
		"levels_percent": map[string]any{"good": 20, "fair": 10, "poor": 70},
		"recoveries":     1, "relayed": true,
	}
}

// writeLeg puts a call of the device into the journal: answered `talk`
// before `end`, with the device's leg on channel "ch-<id>".
func writeLeg(t *testing.T, db *store.DB, dept, id, device string, end time.Time, talk time.Duration, open bool) {
	t.Helper()
	answered := end.Add(-talk)
	leg := engine.LegRecord{Channel: asterisk.ChannelID("ch-" + id), Role: engine.RoleCaller, DeviceID: device, Number: "201",
		StartedAt: answered.Add(-3 * time.Second), AnsweredAt: answered, EndedAt: end}
	rec := engine.CallRecord{ID: id, DepartmentID: dept, Direction: engine.DirectionInternal, StartedAt: leg.StartedAt, AnsweredAt: answered, EndedAt: end,
		From: engine.Party{Number: "201", DeviceID: device}, To: engine.Party{Number: "202"}, Outcome: engine.OutcomeAnswered,
		Legs: []engine.LegRecord{leg, {Channel: asterisk.ChannelID("ch-far-" + id), Role: engine.RoleCallee, Number: "202", StartedAt: leg.StartedAt, AnsweredAt: answered, EndedAt: end}}}
	if open {
		rec.EndedAt, rec.Legs[0].EndedAt, rec.Legs[1].EndedAt, rec.Outcome = time.Time{}, time.Time{}, time.Time{}, ""
	}
	if err := db.InTx(context.Background(), func(tx *store.Tx) error {
		return calling.WriteCalls(context.Background(), tx, []engine.CallRecord{rec})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestACallsQualityIsStoredOnTheDevicesLeg(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		owner := s.setup()
		devices.Add(accountID(t, owner), "web1", "201", "Olivia", "pw-web1")
		dept := defaultDepartment(t, owner)
		now := time.Now()
		// Two calls of the device: 60 seconds ended now, 20 seconds ended
		// ten seconds ago; and one of another device.
		writeLeg(t, db, dept, "q1", "web1", now, 60*time.Second, false)
		writeLeg(t, db, dept, "q2", "web1", now.Add(-10*time.Second), 20*time.Second, false)
		writeLeg(t, db, dept, "q3", "web2", now, 60*time.Second, false)

		// A report the device's clock cannot spoil: only its length counts
		got := owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 20_500, "poor")).want(t, 201, "report").data()
		if got["device_id"] != "web1" || got["level"] != "poor" || got["mos"] != 2.1 || !strings.HasSuffix(got["reported_at"].(string), "Z") {
			t.Fatalf("stored %v", got)
		}
		leg := owner.do("GET", "/api/calls/q2", nil).want(t, 200, "call").data()["legs"].([]any)
		q, _ := leg[0].(map[string]any)["quality"].(map[string]any)
		if q == nil || q["level"] != "poor" || q["worst"].(map[string]any)["reason"] != "packet_loss" || q["relayed"] != true {
			t.Fatalf("the leg of q2: %v", leg[0])
		}
		if leg[1].(map[string]any)["quality"] != nil {
			t.Errorf("the far end's leg got a summary: %v", leg[1])
		}
		if q := owner.do("GET", "/api/calls/q1", nil).want(t, 200, "call").data()["legs"].([]any)[0].(map[string]any)["quality"]; q != nil {
			t.Errorf("q1 got the summary of q2: %v", q)
		}
		// The second report of 60 seconds goes to q1; a third finds no leg left
		owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 59_000, "good")).want(t, 201, "second")
		if r := owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 59_000, "good")); r.status != 404 || r.code() != "call_quality_no_call" {
			t.Fatalf("a third report: %d %s", r.status, r.raw)
		}
		// A length no call of the device had
		writeLeg(t, db, dept, "q4", "web1", now, 5*time.Minute, false)
		if r := owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 30_000, "good")); r.status != 404 {
			t.Fatalf("a length that fits no call: %d %s", r.status, r.raw)
		}
		// An earlier call that sent none, as its page closed: the summary of the
		// next one, as long and not in the journal yet, is not put on it
		writeLeg(t, db, dept, "q9", "web1", now.Add(-15*time.Second), 10*time.Second, false)
		if r := owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 10_000, "good")); r.status != 404 || r.code() != "call_quality_no_call" {
			t.Fatalf("a call that is not written yet: %d %s", r.status, r.raw)
		}
		writeLeg(t, db, dept, "q10", "web1", now, 10*time.Second, false)
		owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 10_000, "good")).want(t, 201, "asked again")
		if q := owner.do("GET", "/api/calls/q9", nil).want(t, 200, "call").data()["legs"].([]any)[0].(map[string]any)["quality"]; q != nil {
			t.Errorf("the earlier call got the next one's summary: %v", q)
		}
		// A call the journal still has open counts until now
		writeLeg(t, db, dept, "q5", "web1", now, 10*time.Second, true)
		owner.do("POST", "/api/webcaller/quality", qualityReport("web1", 10_000, "fair")).want(t, 201, "open call")

		// Another person's device: the same answer as no call
		if r := owner.do("POST", "/api/webcaller/quality", qualityReport("web2", 60_000, "good")); r.status != 404 || r.code() != "call_quality_no_call" {
			t.Fatalf("someone else's device: %d %s", r.status, r.raw)
		}
		// Numbers out of range and unknown words are refused
		for name, change := range map[string]func(m map[string]any){
			"mos":       func(m map[string]any) { m["mos"] = 7 },
			"level":     func(m map[string]any) { m["level"] = "great" },
			"reason":    func(m map[string]any) { m["reason"] = "the moon" },
			"loss":      func(m map[string]any) { m["average"].(map[string]any)["packets_lost_percent"] = 140 },
			"codec":     func(m map[string]any) { m["codec"] = "<script>" },
			"direction": func(m map[string]any) { m["direction"] = "sideways" },
			"samples":   func(m map[string]any) { m["samples"] = 0 },
			"shares":    func(m map[string]any) { m["levels_percent"] = map[string]any{"good": 90, "fair": 90, "poor": 0} },
		} {
			m := qualityReport("web1", 10_000, "fair")
			change(m)
			if r := owner.do("POST", "/api/webcaller/quality", m); r.status != 400 {
				t.Errorf("%s: %d %s", name, r.status, r.raw)
			}
		}
		if r := s.client("192.0.2.81").do("POST", "/api/webcaller/quality", qualityReport("web1", 10_000, "fair")); r.status != 401 {
			t.Errorf("signed out: %d", r.status)
		}

		// A phone app of the person's own extension reports with a token;
		// a desk phone of it does not
		owner.stepUp(ownerPassword)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "210", "name": "Olivia", "account_id": strconvID(accountID(t, owner))}).
			want(t, 201, "extension").data()["id"]
		app := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Phone", "kind": "app"}).want(t, 201, "app").data()["id"].(string)
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "desk").data()["id"].(string)
		writeLeg(t, db, dept, "q6", app, now, 40*time.Second, false)
		writeLeg(t, db, dept, "q7", desk, now, 40*time.Second, false)
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "phone app", "full": true}).want(t, 201, "token").data()["token"].(string)
		phone := s.client("198.51.100.31")
		phone.bearer = tok
		phone.do("POST", "/api/webcaller/quality", qualityReport(app, 40_000, "good")).want(t, 201, "app report")
		if r := phone.do("POST", "/api/webcaller/quality", qualityReport(desk, 40_000, "good")); r.status != 404 {
			t.Errorf("a desk phone's report: %d %s", r.status, r.raw)
		}
		// An app of someone else's extension: the same answer as no call
		ulla := s.addUser(owner, "ulla", dept, "user")
		other := owner.do("POST", "/api/extensions", map[string]any{"number": "211", "name": "Ulla", "account_id": ulla}).
			want(t, 201, "other extension").data()["id"]
		theirs := owner.do("POST", "/api/devices", map[string]any{"extension_id": other, "name": "Phone", "kind": "app"}).want(t, 201, "their app").data()["id"].(string)
		writeLeg(t, db, dept, "q8", theirs, now, 40*time.Second, false)
		if r := phone.do("POST", "/api/webcaller/quality", qualityReport(theirs, 40_000, "good")); r.status != 404 || r.code() != "call_quality_no_call" {
			t.Errorf("an app of someone else's extension: %d %s", r.status, r.raw)
		}
	})
}

func strconvID(id int64) string { return strconv.FormatInt(id, 10) }

// A desktop install (the native app on a computer, #1097) gets a calling
// device of kind web that belongs to its app session. It reports the
// quality of its calls for that device; another install, of a person in
// another department, gets the same answer as a call the journal lacks (#1156).
func TestADesktopInstallReportsTheQualityOfItsOwnCalls(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		dept := defaultDepartment(t, owner)
		owner.do("POST", "/api/extensions", map[string]any{"number": "209", "name": "Olivia", "department_id": dept, "account_id": ownerID}).
			want(t, 201, "extension")
		sales := s.department(owner, "Sales")
		ullaID := s.addUser(owner, "ulla", sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ulla", "department_id": sales, "account_id": ullaID}).
			want(t, 201, "ulla's extension")

		signIn := func(username, password, name string) (*phoneApp, appsession.Pair, string) {
			app := newPhoneApp(s)
			p := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
				"username": username, "password": password,
				"install": map[string]string{"name": name, "kind": "desktop"},
			}))
			cred := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, name+" sip credentials").data()
			if cred["client_kind"] != "desktop" {
				t.Fatalf("%s: %v", name, cred)
			}
			return app, p, cred["device_id"].(string)
		}
		laptop, lp, device := signIn("olivia", ownerPassword, "Olivia Laptop")
		ulla, up, ullaDevice := signIn("ulla", "ulla-password", "Ulla Laptop")

		now := time.Now()
		writeLeg(t, db, dept, "d1", device, now, 40*time.Second, false)
		writeLeg(t, db, sales, "d2", ullaDevice, now, 40*time.Second, false)

		got := laptop.request("POST", "/api/webcaller/quality", lp.AccessToken, "", qualityReport(device, 40_000, "good")).
			want(t, 201, "the laptop's report").data()
		if got["device_id"] != device || got["level"] != "good" {
			t.Fatalf("stored %v", got)
		}
		leg := owner.do("GET", "/api/calls/d1", nil).want(t, 200, "call").data()["legs"].([]any)[0].(map[string]any)
		if q, _ := leg["quality"].(map[string]any); q == nil || q["level"] != "good" {
			t.Fatalf("the desktop's leg: %v", leg)
		}

		// Ulla's install, in another department, for Olivia's device: no
		// such call. Her own device: stored.
		if r := ulla.request("POST", "/api/webcaller/quality", up.AccessToken, "", qualityReport(device, 40_000, "good")); r.status != 404 || r.code() != "call_quality_no_call" {
			t.Fatalf("another person's desktop device: %d %s", r.status, r.raw)
		}
		ulla.request("POST", "/api/webcaller/quality", up.AccessToken, "", qualityReport(ullaDevice, 40_000, "fair")).want(t, 201, "ulla's own report")
	})
}

// Who may report for a desktop install's device (#1156), in two
// departments and, with multi-company mode on, two companies: only that
// install. Another install of the same person, a person of another
// department or company, the person's browser session and both kinds of
// API token get the answer of a call the journal lacks, as before; a phone
// install still reports for its own device. A report stores only the
// summary's own fields.
func TestOnlyTheDesktopInstallReportsForItsDevice(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(map[bool]string{false: "departments", true: "companies"}[multi], func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, nil)
				owner := s.setup()
				owner.https = true
				ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
				dept := defaultDepartment(t, owner)
				owner.do("POST", "/api/extensions", map[string]any{"number": "209", "name": "Olivia", "department_id": dept, "account_id": ownerID}).
					want(t, 201, "extension")
				sales := s.department(owner, "Sales")
				ullaID := s.addUser(owner, "ulla", sales, "user")
				owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ulla", "department_id": sales, "account_id": ullaID}).
					want(t, 201, "ulla's extension")
				full := owner.do("POST", "/api/tokens", map[string]any{"name": "cli", "full": true}).want(t, 201, "full token").data()["token"].(string)
				scoped := owner.do("POST", "/api/tokens", map[string]any{"name": "scoped", "permissions": []string{"account.view"}}).
					want(t, 201, "scoped token").data()["token"].(string)
				if multi {
					if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
						access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
						t.Fatal(err)
					}
				}

				signIn := func(username, password, name, kind string) (func(body map[string]any) answer, string) {
					app := newPhoneApp(s)
					p := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
						"username": username, "password": password,
						"install": map[string]string{"name": name, "kind": kind},
					}))
					cred := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, name+" sip credentials").data()
					report := func(body map[string]any) answer {
						return app.request("POST", "/api/webcaller/quality", p.AccessToken, "", body)
					}
					return report, cred["device_id"].(string)
				}
				laptop, device := signIn("olivia", ownerPassword, "Olivia Laptop", "desktop")
				otherLaptop, otherDevice := signIn("olivia", ownerPassword, "Olivia Desk", "desktop")
				ulla, _ := signIn("ulla", "ulla-password", "Ulla Laptop", "desktop")
				phone, phoneDevice := signIn("olivia", ownerPassword, "Olivia Phone", "mobile")
				if device == otherDevice {
					t.Fatalf("two installs share device %s", device)
				}

				now := time.Now()
				writeLeg(t, db, dept, "d1", device, now, 40*time.Second, false)
				writeLeg(t, db, dept, "p1", phoneDevice, now, 30*time.Second, false)

				noCall := func(who string, r answer) {
					t.Helper()
					if r.status != 404 || r.code() != "call_quality_no_call" {
						t.Fatalf("%s for the laptop's device: %d %s", who, r.status, r.raw)
					}
				}
				noCall("the same person's other install", otherLaptop(qualityReport(device, 40_000, "fair")))
				noCall("an install in another department or company", ulla(qualityReport(device, 40_000, "fair")))
				noCall("the person's browser session", owner.do("POST", "/api/webcaller/quality", qualityReport(device, 40_000, "fair")))
				for name, tok := range map[string]string{"a full API token": full, "a scoped API token": scoped} {
					c := secureClient(s, "198.51.100.90")
					c.bearer = tok
					noCall(name, c.do("POST", "/api/webcaller/quality", qualityReport(device, 40_000, "fair")))
				}

				// A report with a call id or another field the summary does not
				// have is refused, as is a number out of its range; the laptop's
				// own report lands on its own call, not on the named one.
				bad := qualityReport(device, 40_000, "fair")
				bad["mos"] = 9.9
				if r := laptop(bad); r.status != 400 || r.code() != "call_quality_invalid" {
					t.Fatalf("a mos of 9.9: %d %s", r.status, r.raw)
				}
				body := qualityReport(device, 40_000, "fair")
				body["note"] = "written by the app"
				body["call_id"] = "p1"
				if r := laptop(body); r.status != 400 || r.code() != "invalid_body" {
					t.Fatalf("a report with fields of its own: %d %s", r.status, r.raw)
				}
				laptop(qualityReport(device, 40_000, "fair")).want(t, 201, "the laptop's own report")
				phone(qualityReport(phoneDevice, 30_000, "fair")).want(t, 201, "the phone's own report")

				for _, id := range []string{"d1", "p1"} {
					raw := string(owner.do("GET", "/api/calls/"+id, nil).want(t, 200, "call").raw)
					if !strings.Contains(raw, `"level":"fair"`) || strings.Contains(raw, "written by the app") {
						t.Fatalf("call %s: %s", id, raw)
					}
				}
			})
		})
	}
}
