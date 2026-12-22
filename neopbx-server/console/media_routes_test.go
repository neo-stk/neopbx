package console

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/mediasettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

func TestMediaSettingsThroughTheAPI(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()

		got := owner.do("GET", "/api/media/settings", nil).want(t, 200, "read").data()
		kinds := got["kinds"].(map[string]any)
		if desk := kinds["desk_phone"].(map[string]any); desk["tls"] != "optional" || got["tone_zone_in_use"] != "de" || len(got["tone_zones"].([]any)) != 43 {
			t.Fatalf("settings %v", got)
		}
		body := map[string]any{"tone_zone": "at", "stun_server": "stun.example.net:3478",
			"kinds": map[string]any{"desk_phone": map[string]any{"codecs": []string{"g722", "alaw"}, "srtp": "required", "tls": "required", "dtmf": "rfc4733", "nat": "auto"}}}
		if r := owner.do("PATCH", "/api/media/settings", body); r.status != 403 || r.code() != "step_up_required" {
			t.Fatalf("save without a step-up: %d %s", r.status, r.raw)
		}
		owner.stepUp(ownerPassword)
		// Adding a device hands out a SIP login: it needs the step-up too
		// (#372).
		dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk", "kind": "desk_phone"}).
			want(t, 201, "device").data()["id"].(string)
		saved := owner.do("PATCH", "/api/media/settings", body).want(t, 200, "save").data()
		if saved["tone_zone"] != "at" || saved["tone_zone_in_use"] != "at" || saved["stun_server"] != "stun.example.net:3478" {
			t.Fatalf("saved %v", saved)
		}
		// The UDP desk phone cannot meet TLS required: the answer says so,
		// with a sentence, and warns about the combination.
		held := saved["held"].([]any)
		if len(held) != 1 || held[0].(map[string]any)["id"] != dev || held[0].(map[string]any)["reason"] != "tls_required" ||
			held[0].(map[string]any)["message"] == "" {
			t.Fatalf("held %v", held)
		}
		if !strings.Contains(string(owner.do("GET", "/api/media/settings", nil).raw), `"code":"tls_required"`) {
			t.Error("no tls_required warning")
		}
		// SRTP without TLS is refused.
		bad := map[string]any{"kinds": map[string]any{"sip": map[string]any{"codecs": []string{"alaw"}, "srtp": "optional", "tls": "off", "dtmf": "rfc4733", "nat": "auto"}}}
		if r := owner.do("PATCH", "/api/media/settings", bad); r.status != 400 || r.code() != "media_srtp_needs_tls" {
			t.Fatalf("SRTP without TLS: %d %s", r.status, r.raw)
		}

		// The phone gets settings of its own that let it work again.
		if r := owner.do("PUT", "/api/media/devices/"+dev, map[string]any{}); r.status != 400 || r.code() != "media_override_empty" {
			t.Fatalf("empty override: %d %s", r.status, r.raw)
		}
		o := owner.do("PUT", "/api/media/devices/"+dev, map[string]any{"tls": "optional", "srtp": "off", "dtmf": "info"}).want(t, 200, "override").data()
		if o["target"] != "device" || o["kind"] != "desk_phone" || o["dtmf"] != "info" {
			t.Fatalf("override %v", o)
		}
		if h := owner.do("GET", "/api/media/settings", nil).want(t, 200, "read").data()["held"].([]any); len(h) != 0 {
			t.Fatalf("still held %v", h)
		}
		if list := owner.do("GET", "/api/media/overrides", nil).want(t, 200, "overrides").items(); len(list) != 1 {
			t.Fatalf("overrides %v", list)
		}
		owner.do("DELETE", "/api/media/devices/"+dev, nil).want(t, 200, "remove")
		if r := owner.do("DELETE", "/api/media/devices/"+dev, nil); r.status != 404 || r.code() != "media_override_not_found" {
			t.Fatalf("remove twice: %d %s", r.status, r.raw)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"media.settings_updated", "media.override_set", "media.override_removed"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}

		// A department role does not read the server's media settings.
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.172")
		if r := gina.do("GET", "/api/media/settings", nil); r.status != 403 {
			t.Fatalf("group admin read: %d", r.status)
		}
	})
}

func TestWebCallersGetTURNCredentialsOfTheirOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/media/settings", map[string]any{"stun_server": "stun.example.net", "turn_server": "turn.example.net:3478",
			"turn_username": "asterisk", "turn_password": "test-only-turn-password", "turn_secret": "test-only-turn-secret"}).want(t, 200, "save")
		got := owner.do("GET", "/api/media/settings", nil).want(t, 200, "read")
		if strings.Contains(string(got.raw), "test-only-turn") || got.data()["has_turn_secret"] != true || got.data()["has_turn_password"] != true {
			t.Fatalf("settings show a secret or miss it: %s", got.raw)
		}
		sales := s.department(owner, "Sales")
		s.addUser(owner, "ulla", sales, "user")
		ulla := s.login("ulla", "ulla-password", "192.0.2.173")
		servers := ulla.do("GET", "/api/media/ice-servers", nil).want(t, 200, "ice servers").data()["ice_servers"].([]any)
		if len(servers) != 2 {
			t.Fatalf("servers %v", servers)
		}
		turn := servers[1].(map[string]any)
		user, _ := turn["username"].(string)
		expiry, account, _ := strings.Cut(user, ":")
		until, _ := time.Parse("2006-01-02", "2000-01-01")
		if n, err := strconv.ParseInt(expiry, 10, 64); err == nil {
			until = time.Unix(n, 0)
		}
		// The credential is the TURN REST scheme's: it ends in a day and
		// is the HMAC of the user under the shared secret. Asterisk's own
		// password never goes out.
		if _, want := mediasettings.TURNCredential("test-only-turn-secret", account, until); turn["credential"] != want ||
			time.Until(until) < 23*time.Hour || time.Until(until) > 25*time.Hour {
			t.Fatalf("turn %v", turn)
		}
		if strings.Contains(string(ulla.do("GET", "/api/media/ice-servers", nil).raw), "test-only-turn-password") {
			t.Fatal("a web caller got Asterisk's TURN password")
		}
		if r := s.client("192.0.2.175").do("GET", "/api/media/ice-servers", nil); r.status != 401 {
			t.Fatalf("signed out: %d", r.status)
		}
	})
}

func TestTURNOverTCPAndTLSForWebCallersAndApps(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		// Without TURN the answer has no expiry
		if got := owner.do("GET", "/api/media/ice-servers", nil).want(t, 200, "no turn").data(); got["expires_at"] != nil {
			t.Fatalf("expiry without TURN %v", got)
		}
		for _, bad := range []any{[]string{"udp", "sctp"}, []string{"tls", "tls"}, []string{}} {
			if r := owner.do("PATCH", "/api/media/settings", map[string]any{"turn_server": "turn.example.net", "turn_transports": bad}); r.status != 400 ||
				r.code() != "media_turn_transport_invalid" {
				t.Fatalf("transports %v: %d %s", bad, r.status, r.raw)
			}
		}
		if r := owner.do("PATCH", "/api/media/settings", map[string]any{"turn_tls_server": "turns.example.net:443"}); r.status != 400 || r.code() != "media_turn_incomplete" {
			t.Fatalf("a TLS address without a TURN server: %d %s", r.status, r.raw)
		}
		// Asterisk's own TURN account without a shared secret: web callers
		// and apps get no relay, since there are no credentials to give
		owner.do("PATCH", "/api/media/settings", map[string]any{"turn_server": "turn.example.net:3478", "turn_username": "asterisk",
			"turn_password": "test-only-turn-password"}).want(t, 200, "turn without secret")
		if got := owner.do("GET", "/api/media/ice-servers", nil).want(t, 200, "turn without secret").data(); len(got["ice_servers"].([]any)) != 0 || got["expires_at"] != nil {
			t.Fatalf("a relay without a shared secret: %v", got)
		}
		saved := owner.do("PATCH", "/api/media/settings", map[string]any{"turn_server": "turn.example.net:3478", "turn_secret": "test-only-turn-secret",
			"turn_transports": []string{"tcp", "tls"}}).want(t, 200, "save").data()
		if got := saved["turn_transports"].([]any); len(got) != 2 || got[0] != "tcp" || got[1] != "tls" || saved["turn_tls_server"] != "" {
			t.Fatalf("saved %v", saved)
		}
		// A phone app signs in with a token: it gets the same relay
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "phone app", "full": true}).want(t, 201, "token").data()["token"].(string)
		app := s.client("198.51.100.30")
		app.bearer = tok
		got := app.do("GET", "/api/media/ice-servers", nil).want(t, 200, "app").data()
		turn := got["ice_servers"].([]any)[0].(map[string]any)
		urls := turn["urls"].([]any)
		if len(urls) != 2 || urls[0] != "turn:turn.example.net:3478?transport=tcp" || urls[1] != "turns:turn.example.net:5349?transport=tcp" {
			t.Fatalf("urls %v", urls)
		}
		expiry, _, _ := strings.Cut(turn["username"].(string), ":")
		n, _ := strconv.ParseInt(expiry, 10, 64)
		at, err := time.Parse(time.RFC3339, got["expires_at"].(string))
		if err != nil || at.Unix() != n || !strings.HasSuffix(got["expires_at"].(string), ".000Z") {
			t.Fatalf("expires_at %v, user %v", got["expires_at"], turn["username"])
		}
		// The TLS listener can have an address of its own
		owner.do("PATCH", "/api/media/settings", map[string]any{"turn_tls_server": "turns.example.net:443"}).want(t, 200, "tls address")
		urls = app.do("GET", "/api/media/ice-servers", nil).want(t, 200, "app").data()["ice_servers"].([]any)[0].(map[string]any)["urls"].([]any)
		if urls[1] != "turns:turns.example.net:443?transport=tcp" {
			t.Fatalf("urls %v", urls)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		if !strings.Contains(log, `"turn_transports"`) || !strings.Contains(log, `"turn_tls_server"`) {
			t.Errorf("audit entries do not name the TURN changes: %s", log)
		}
	})
}

func musicWAV(hz float64) []byte {
	const rate = 16000
	s := make([]float64, 2*rate)
	for i := range s {
		s[i] = 0.3 * math.Sin(2*math.Pi*hz*float64(i)/rate)
	}
	return audio.WAV(audio.Signal{Rate: rate, Samples: s})
}

func TestMusicOnHoldThroughTheAPI(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServerWith(t, db, map[string]string{"NEOPBX_DATA_DIR": data}, func(o *Options) {
			m, err := media.Open(context.Background(), o.Config, db, prompts.MustLoad())
			if err != nil {
				t.Fatal(err)
			}
			o.Media = m
		})
		owner := s.setup()
		list := owner.do("GET", "/api/music/classes", nil).want(t, 200, "list").items()
		if len(list) != 1 || list[0].(map[string]any)["name"] != "default" || list[0].(map[string]any)["source"] != "pack" {
			t.Fatalf("classes %v", list)
		}
		owner.do("POST", "/api/music/classes", map[string]any{"name": "fernhill-lobby", "sort": "alpha"}).want(t, 201, "create")
		if r := owner.do("POST", "/api/music/classes", map[string]any{"name": "Lobby"}); r.status != 400 || r.code() != "music_class_name_invalid" {
			t.Fatalf("bad name: %d %s", r.status, r.raw)
		}
		first := owner.uploadWith("POST", "/api/music/classes/fernhill-lobby/files", "file", "morning.wav", musicWAV(440)).want(t, 201, "upload").data()
		second := owner.uploadWith("POST", "/api/music/classes/fernhill-lobby/files", "file", "evening.wav", musicWAV(660)).want(t, 201, "upload").data()
		if first["title"] != "morning.wav" || second["position"] != float64(2) {
			t.Fatalf("files %v %v", first, second)
		}
		if r := owner.uploadWith("POST", "/api/music/classes/fernhill-lobby/files", "file", "notes.txt", []byte("no music")); r.status != 400 || r.code() != "prompt_upload_format" {
			t.Fatalf("text upload: %d %s", r.status, r.raw)
		}
		c := owner.do("PUT", "/api/music/classes/fernhill-lobby/order", map[string]any{"file_ids": []any{second["id"], first["id"]}}).
			want(t, 200, "order").data()
		files := c["file_list"].([]any)
		if len(files) != 2 || files[0].(map[string]any)["id"] != second["id"] || c["files"] != float64(2) {
			t.Fatalf("class %v", c)
		}
		if a := owner.do("GET", "/api/music/classes/fernhill-lobby/files/"+first["id"].(string)+"/audio", nil); a.status != 200 ||
			a.header.Get("Content-Type") != "audio/wav" || !audio.IsWAV(a.raw) {
			t.Fatalf("listen: %d %s", a.status, a.header)
		}
		main := defaultDepartment(t, owner)
		d := owner.do("PUT", "/api/music/departments/"+main, map[string]any{"class": "fernhill-lobby"}).want(t, 200, "department").data()
		if d["class"] != "fernhill-lobby" {
			t.Fatalf("department %v", d)
		}
		if r := owner.do("DELETE", "/api/music/classes/fernhill-lobby", nil); r.status != 409 || r.code() != "music_class_in_use" {
			t.Fatalf("delete in use: %d %s", r.status, r.raw)
		}
		if r := owner.do("DELETE", "/api/music/classes/default", nil); r.status != 409 || r.code() != "music_class_pack" {
			t.Fatalf("delete the pack's class: %d %s", r.status, r.raw)
		}

		// A group admin of another department neither makes classes nor
		// sets this department's class.
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.174")
		if r := gina.do("POST", "/api/music/classes", map[string]any{"name": "own"}); r.status != 403 {
			t.Fatalf("group admin made a class: %d", r.status)
		}
		if r := gina.do("PUT", "/api/music/departments/"+main, map[string]any{"class": ""}); r.status != 404 {
			t.Fatalf("group admin set another department's class: %d %s", r.status, r.raw)
		}

		owner.do("PUT", "/api/music/departments/"+main, map[string]any{"class": ""}).want(t, 200, "back to default")
		owner.do("DELETE", "/api/music/classes/fernhill-lobby/files/"+first["id"].(string), nil).want(t, 200, "delete file")
		owner.do("DELETE", "/api/music/classes/fernhill-lobby", nil).want(t, 200, "delete")
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"music.class_created", "music.file_uploaded", "music.files_ordered", "music.department_class_set",
			"music.file_deleted", "music.class_deleted"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// A queue, a parking slot and the call handling take only a music on hold
// class that exists: an unknown one would play the default class without
// a word (#2297). "" (the default) and the pack's class pass, and an
// unchanged class is not asked about again.
func TestAMusicClassThatDoesNotExistIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServerWith(t, db, map[string]string{"NEOPBX_DATA_DIR": data}, func(o *Options) {
			m, err := media.Open(context.Background(), o.Config, db, prompts.MustLoad())
			if err != nil {
				t.Fatal(err)
			}
			o.Media = m
		})
		owner := s.setup()
		owner.do("POST", "/api/music/classes", map[string]any{"name": "fernhill-lobby", "sort": "alpha"}).want(t, 201, "class")
		unknown := func(what string, a answer) {
			t.Helper()
			if a.status != 400 || a.code() != "music_class_not_found" {
				t.Errorf("%s with an unknown class: %d %s", what, a.status, a.raw)
			}
		}
		unknown("a new queue", owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support", "music_class": "jazz-night"}))
		queue := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support", "music_class": "fernhill-lobby"}).
			want(t, 201, "queue").data()["id"].(string)
		unknown("a changed queue", owner.do("PATCH", "/api/queues/"+queue, map[string]any{"music_class": "jazz-night"}))
		owner.do("PATCH", "/api/queues/"+queue, map[string]any{"music_class": "default"}).want(t, 200, "the pack's class")

		unknown("a new parking slot", owner.do("POST", "/api/park-slots", map[string]any{"number": "701", "name": "Front desk", "music_class": "jazz-night"}))
		slot := owner.do("POST", "/api/park-slots", map[string]any{"number": "701", "name": "Front desk", "music_class": "fernhill-lobby"}).
			want(t, 201, "slot").data()["id"].(string)
		unknown("a changed parking slot", owner.do("PATCH", "/api/park-slots/"+slot, map[string]any{"music_class": "jazz-night"}))
		owner.do("PATCH", "/api/park-slots/"+slot, map[string]any{"music_class": ""}).want(t, 200, "the default")

		unknown("the call handling", owner.do("PATCH", "/api/calling/call-handling", map[string]any{"music_on_hold_class": "jazz-night"}))
		// A name that is no class name says so, not that the class is missing
		for path, body := range map[string]map[string]any{
			"/api/queues":                {"number": "802", "name": "Sales", "music_class": "Jazz Night"},
			"/api/park-slots":            {"number": "702", "name": "Back desk", "music_class": "Jazz Night"},
			"/api/calling/call-handling": {"music_on_hold_class": "Jazz Night"},
		} {
			method := "POST"
			if path == "/api/calling/call-handling" {
				method = "PATCH"
			}
			if a := owner.do(method, path, body); a.status != 400 || a.code() == "music_class_not_found" {
				t.Errorf("%s with a bad name: %d %s", path, a.status, a.raw)
			}
		}
		owner.do("PATCH", "/api/calling/call-handling", map[string]any{"music_on_hold_class": "fernhill-lobby"}).want(t, 200, "call handling")
	})
}
