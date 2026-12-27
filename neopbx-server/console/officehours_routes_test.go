package console

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The routes of office hours and IVR menus, through the whole pipeline.

func TestOfficeHoursRoutesSwitchByHandAndKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "rita", sales, "receptionist")
		s.addUser(owner, "gina", sales, "group_admin")
		rita := s.login("rita", "rita-password", "192.0.2.171")
		gina := s.login("gina", "gina-password", "192.0.2.172")

		body := map[string]any{"name": "Office", "time_zone": "Europe/Berlin", "holiday_sets": []string{"de", "de-be"},
			"hours": []any{map[string]any{"day": "monday", "start": "08:00", "end": "17:00"}}}
		head := owner.do("POST", "/api/schedules", body).want(t, 201, "head office hours").data()
		if head["state"] == nil || head["holiday_sets"].([]any)[1] != "de-be" {
			t.Fatalf("created %v", head)
		}
		body["department_id"], body["name"] = sales, "Sales hours"
		salesHours := gina.do("POST", "/api/schedules", body).want(t, 201, "sales hours").data()["id"].(string)
		// The group admin of Sales sees the Sales hours only.
		if list := gina.do("GET", "/api/schedules", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Fatalf("gina lists %v", list)
		}
		if a := gina.do("GET", "/api/schedules/"+head["id"].(string), nil); a.status != 404 {
			t.Fatalf("another department's hours: %d", a.status)
		}
		// The receptionist closes the Sales hours by hand but may not
		// change them.
		if a := rita.do("PATCH", "/api/schedules/"+salesHours, map[string]any{"name": "Mine"}); a.status != 403 {
			t.Fatalf("a receptionist changed office hours: %d %s", a.status, a.raw)
		}
		closed := rita.do("PUT", "/api/schedules/"+salesHours+"/override", map[string]any{"state": "closed"}).want(t, 200, "close").data()
		if st := closed["state"].(map[string]any); st["state"] != "closed" || st["reason"] != "override" {
			t.Fatalf("state %v", st)
		}
		if closed["override"].(map[string]any)["set_by"] != "rita" {
			t.Fatalf("override %v", closed["override"])
		}
		if a := rita.do("PUT", "/api/schedules/"+salesHours+"/override", map[string]any{"state": "lunch"}); a.code() != "schedule_override_invalid" {
			t.Fatalf("a state that is none: %d %s", a.status, a.raw)
		}
		rita.do("DELETE", "/api/schedules/"+salesHours+"/override", nil).want(t, 200, "resume")
		// Bad input is refused with its code and a sentence.
		bad := owner.do("POST", "/api/schedules", map[string]any{"name": "Bad", "hours": []any{map[string]any{"day": "monday", "start": "17:00", "end": "08:00"}}})
		if bad.status != 400 || bad.code() != "schedule_range_invalid" || bad.body["error"] == "" {
			t.Fatalf("a range that ends before it starts: %d %s", bad.status, bad.raw)
		}
		cal := owner.do("GET", "/api/schedules/"+head["id"].(string)+"/holidays?year=2027", nil).want(t, 200, "holidays").items()
		if len(cal) < 10 || cal[0].(map[string]any)["date"] != "2027-01-01" {
			t.Fatalf("holidays %v", cal)
		}
		// An open day takes the place of the holiday on its date; two on one
		// date are refused by name.
		day := func(name, end string) map[string]any {
			return map[string]any{"name": name, "date": "2027-12-25", "end_date": end, "yearly": false,
				"hours": []any{map[string]any{"start": "09:00", "end": "24:00"}}}
		}
		headPath := "/api/schedules/" + head["id"].(string)
		twice := owner.do("PATCH", headPath, map[string]any{"open_days": []any{day("Market", ""), day("Late shift", "2027-12-27")}})
		if text, _ := twice.body["error"].(string); twice.status != 400 || twice.code() != "schedule_open_day_twice" ||
			!strings.Contains(text, "Market") || !strings.Contains(text, "Late shift") || !strings.Contains(text, "2027") {
			t.Fatalf("two open days on one date: %d %s", twice.status, twice.raw)
		}
		owner.do("PATCH", headPath, map[string]any{"open_days": []any{day("Market", "")}}).want(t, 200, "open day")
		if got := owner.do("GET", headPath, nil).want(t, 200, "read").data()["open_days"].([]any); len(got) != 1 || got[0].(map[string]any)["name"] != "Market" {
			t.Fatalf("open days %v", got)
		}
		for _, d := range owner.do("GET", headPath+"/holidays?year=2027", nil).want(t, 200, "holidays").items() {
			if d.(map[string]any)["date"] == "2027-12-25" {
				t.Fatalf("the open day is among the holidays: %v", d)
			}
		}
		set := owner.do("GET", "/api/holiday-sets/de-sn?year=2026", nil).want(t, 200, "set").data()
		if !strings.Contains(string(mustJSON(t, set["days"])), "2026-11-18") || len(set["sources"].([]any)) == 0 {
			t.Fatalf("set %v", set)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"schedule.created", "schedule.override_set", "schedule.override_cleared"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if !strings.Contains(string(log.raw), `"changed":["open_days"]`) {
			t.Errorf("the audit entry does not name the open days: %s", log.raw)
		}
	})
}

// A schedule without a zone of its own follows its department's zone, and
// a change of that zone reaches the engine at once.
func TestTheEngineFollowsADepartmentsNewTimeZone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		calls, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		s := newServerWith(t, db, nil, func(o *Options) { o.Calling = calls })
		owner := s.setup()
		sales := s.department(owner, "Sales")
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"time_zone": "Europe/Berlin"}).want(t, 200, "zone")
		id := owner.do("POST", "/api/schedules", map[string]any{"name": "Sales hours", "department_id": sales,
			"hours": []any{map[string]any{"day": "monday", "start": "09:00", "end": "17:00"}}}).want(t, 201, "hours").data()["id"].(string)
		// Monday 10:00 UTC is 11:00 in Berlin and 05:00 in New York.
		at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
		if st, err := calls.Schedules().HoursState(context.Background(), id, at); err != nil || st != engine.HoursOpen {
			t.Fatalf("in Berlin: %s %v", st, err)
		}
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"time_zone": "America/New_York"}).want(t, 200, "zone")
		if st, err := calls.Schedules().HoursState(context.Background(), id, at); err != nil || st != engine.HoursClosed {
			t.Fatalf("in New York: %s %v", st, err)
		}
	})
}

// wav is half a second of a 16-bit mono tone at 16 kHz.
func wav() []byte {
	var data bytes.Buffer
	for i := 0; i < 8000; i++ {
		_ = binary.Write(&data, binary.LittleEndian, int16((i%16)*1000))
	}
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	put(uint32(36 + data.Len()))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(1))
	put(uint32(16000))
	put(uint32(32000))
	put(uint16(2))
	put(uint16(16))
	b.WriteString("data")
	put(uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

// upload sends a file as multipart/form-data.
func (c *client) uploadWAV(method, path, field string, content []byte) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, "greeting.wav")
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	r := httptest.NewRequest(method, path, &body)
	r.RemoteAddr = c.ip + ":40000"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("X-CSRF-Token", c.token())
	for _, ck := range c.cookies {
		r.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	return answer{status: res.StatusCode, header: res.Header, raw: raw}
}

// A greeting upload whose change cannot be saved keeps the greeting the
// menu had: the new file waits under a temporary name until the change is
// saved, and only that file goes (#385).
func TestAFailedGreetingUploadKeepsTheGreetingThereWas(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		media := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": media})
		owner := s.setup()
		id := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main menu"}).want(t, 201, "menu").data()["id"].(string)
		path := "/api/ivr-menus/" + id + "/greetings/de/recording"
		if up := owner.uploadWAV("PUT", path, "file", wav()); up.status != 200 {
			t.Fatalf("upload: %d %s", up.status, up.raw)
		}
		before := owner.do("GET", path, nil)
		if before.status != 200 {
			t.Fatalf("listen: %d", before.status)
		}
		// The change's audit entry cannot be written: the change fails
		if _, err := db.Exec(t.Context(), `DROP TABLE audit_log`); err != nil {
			t.Fatal(err)
		}
		other := wav()
		other = other[:len(other)-8000]
		binary.LittleEndian.PutUint32(other[4:], uint32(len(other)-8))
		binary.LittleEndian.PutUint32(other[40:], uint32(len(other)-44))
		if up := owner.uploadWAV("PUT", path, "file", other); up.status != 500 {
			t.Fatalf("an upload whose change fails: %d %s", up.status, up.raw)
		}
		if got := owner.do("GET", path, nil); got.status != 200 || !bytes.Equal(got.raw, before.raw) {
			t.Fatalf("after the failed upload: %d, %d bytes, want the %d there were", got.status, len(got.raw), len(before.raw))
		}
		_ = filepath.WalkDir(media, func(p string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasPrefix(d.Name(), ".upload-") {
				t.Errorf("a temporary file is left: %s", p)
			}
			return nil
		})
	})
}

func TestIVRMenuRoutesKeepGreetingsAndReleaseWhatSendsCallsToADeletedMenu(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		media := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": media})
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()["id"].(string)
		menu := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main menu", "direct_dial": true,
			"options": []any{map[string]any{"key": "1", "action": "destination", "destination": map[string]any{"kind": "extension", "id": ext}}}}).
			want(t, 201, "menu").data()
		id := menu["id"].(string)
		if menu["greetings"].([]any)[0].(map[string]any)["prompt"] != "ivr.welcome" {
			t.Fatalf("a new menu's greeting %v", menu["greetings"])
		}
		if menu["repeats"] != float64(2) {
			t.Errorf("a new menu that names no repeats plays %v more times, want 2", menu["repeats"])
		}
		if lookup := owner.do("GET", "/api/numbers/500", nil).want(t, 200, "number").data(); lookup["free"] != false {
			t.Fatalf("500 in the number space: %v", lookup)
		}
		// The greeting in German is uploaded, listened to and removed.
		if a := owner.uploadWAV("PUT", "/api/ivr-menus/"+id+"/greetings/de/recording", "file", []byte("not audio")); a.status != 400 {
			t.Fatalf("not audio: %d %s", a.status, a.raw)
		}
		up := owner.uploadWAV("PUT", "/api/ivr-menus/"+id+"/greetings/de/recording", "file", wav())
		if up.status != 200 || !strings.Contains(string(up.raw), `"has_recording":true`) {
			t.Fatalf("upload: %d %s", up.status, up.raw)
		}
		// Every backup holds it (#2948)
		inBackup := false
		for _, it := range backup.Items() {
			if path := it.Path(s.srv.Deps().Config); it.Dir && !it.Optional && path != "" {
				if _, err := os.Stat(filepath.Join(path, "ivr-"+id+"-de.wav")); err == nil {
					inBackup = true
				}
			}
		}
		if !inBackup {
			t.Error("no backup has the uploaded greeting")
		}
		got := owner.do("GET", "/api/ivr-menus/"+id+"/greetings/de/recording", nil)
		if got.status != 200 || got.header.Get("Content-Type") != "audio/wav" || len(got.raw) != 44+2*4000 {
			t.Fatalf("listen: %d %s, %d bytes", got.status, got.header.Get("Content-Type"), len(got.raw))
		}
		owner.do("DELETE", "/api/ivr-menus/"+id+"/greetings/de/recording", nil).want(t, 200, "remove")
		if a := owner.do("GET", "/api/ivr-menus/"+id+"/greetings/de/recording", nil); a.status != 404 {
			t.Fatalf("after remove: %d", a.status)
		}
		// A DID that sends calls to the menu loses the destination when the
		// menu goes; a DID to a menu that does not exist is refused.
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).want(t, 201, "trunk").data()["id"].(string)
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125100", "trunk_id": trunk,
			"destination": map[string]any{"kind": "ivr_menu", "id": id}}).want(t, 201, "did").data()["id"].(string)
		if a := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125101", "trunk_id": trunk,
			"destination": map[string]any{"kind": "ivr_menu", "id": "999"}}); a.code() != "destination_invalid" {
			t.Fatalf("a DID to a menu that does not exist: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/ivr-menus/"+id, nil).want(t, 200, "delete")
		if d := owner.do("GET", "/api/dids/"+did, nil).want(t, 200, "did").data(); d["destination"] != nil {
			t.Fatalf("the DID still goes to the deleted menu: %v", d["destination"])
		}
		if lookup := owner.do("GET", "/api/numbers/500", nil).want(t, 200, "number").data(); lookup["free"] != true {
			t.Fatalf("500 after the delete: %v", lookup)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"ivr_menu.created", "ivr_menu.greeting_uploaded", "ivr_menu.greeting_removed", "ivr_menu.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Office hours created without sets take the nationwide public holidays of
// the server's country, through the route; a country change through the
// calling settings moves the default.
func TestNewOfficeHoursTakeTheHolidaysOfTheServersCountry(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		for _, tc := range []struct{ country, area, want string }{{"DE", "30", "de"}, {"AT", "1", "at"}, {"CH", "", "ch"}} {
			owner.do("PATCH", "/api/calling/settings", map[string]any{"country": tc.country, "area_code": tc.area}).want(t, 200, "country "+tc.country)
			got := owner.do("POST", "/api/schedules", map[string]any{"name": "Office " + tc.country, "time_zone": "Europe/Vienna"}).
				want(t, 201, "office hours").data()["holiday_sets"]
			if sets, _ := got.([]any); len(sets) != 1 || sets[0] != tc.want {
				t.Errorf("%s: holiday sets %v, want [%s]", tc.country, got, tc.want)
			}
			// Sets the request names stay as they are.
			got = owner.do("POST", "/api/schedules", map[string]any{"name": "None " + tc.country, "time_zone": "Europe/Vienna", "holiday_sets": []string{}}).
				want(t, 201, "office hours without holidays").data()["holiday_sets"]
			if sets, _ := got.([]any); len(sets) != 0 {
				t.Errorf("%s: an empty list became %v", tc.country, got)
			}
		}
	})
}
