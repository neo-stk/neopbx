package console

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// upload sends a file as multipart/form-data in the field name.
func (c *client) upload(path, field, filename string, data []byte) answer {
	c.t.Helper()
	return c.uploadWith("PUT", path, field, filename, data)
}

// uploadWith sends a file as multipart/form-data with method.
func (c *client) uploadWith(method, path, field, filename string, data []byte) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	tok := ""
	if c.bearer == "" {
		tok = c.token()
	}
	r := httptest.NewRequest(method, path, &body)
	r.RemoteAddr = c.ip + ":40000"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	for _, ck := range c.cookies {
		r.AddCookie(ck)
	}
	if tok != "" {
		r.Header.Set("X-CSRF-Token", tok)
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	out := answer{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

// speechWAV is a second of a speech-like sound: a 200 Hz buzz with
// harmonics whose loudness rises and falls like syllables, between half
// a second of silence on each side.
func speechWAV(rate int) []byte {
	var s []float64
	s = append(s, make([]float64, rate/2)...)
	for i := range rate {
		t := float64(i) / float64(rate)
		env := 0.5 + 0.5*math.Sin(2*math.Pi*4*t-math.Pi/2)
		v := 0.0
		for h := 1; h <= 8; h++ {
			v += math.Sin(2*math.Pi*200*float64(h)*t) / float64(h)
		}
		s = append(s, 0.15*env*v)
	}
	s = append(s, make([]float64, rate/2)...)
	return audio.WAV(audio.Signal{Rate: rate, Samples: s})
}

func TestPromptRoutesNeedTheirPermissions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		home := defaultDepartment(t, owner)
		s.addUser(owner, "ursula", home, "user")
		user := s.login("ursula", "ursula-password", "192.0.2.21")
		anon := s.client("192.0.2.22")
		routes := []struct{ method, path string }{
			{"GET", "/api/prompts/languages"}, {"GET", "/api/prompts/packs"}, {"GET", "/api/prompts/groups"},
			{"GET", "/api/prompts/sets"}, {"POST", "/api/prompts/sets"}, {"GET", "/api/prompts/sets/1"},
			{"PATCH", "/api/prompts/sets/1"}, {"DELETE", "/api/prompts/sets/1"}, {"GET", "/api/prompts"},
			{"GET", "/api/prompts/sounds/queue.full/audio"}, {"DELETE", "/api/prompts/sets/1/sounds/queue.full"},
			{"GET", "/api/prompts/sets/1/sounds/queue.full/original"},
		}
		for _, r := range routes {
			var body any
			if r.method == "POST" || r.method == "PATCH" {
				body = map[string]any{"name": "x"}
			}
			if a := anon.do(r.method, r.path, body); a.status != 401 {
				t.Errorf("%s %s signed out: %d %s", r.method, r.path, a.status, a.raw)
			}
			if a := user.do(r.method, r.path, body); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("%s %s as a user: %d %s", r.method, r.path, a.status, a.raw)
			}
		}
		if a := user.upload("/api/prompts/sets/1/sounds/queue.full?language=de", "file", "x.wav", speechWAV(8000)); a.status != 403 {
			t.Errorf("upload as a user: %d %s", a.status, a.raw)
		}

		// A group admin of another department sees neither the default set
		// nor its recordings; its own sets it may change
		other := s.department(owner, "Branch")
		s.addUser(owner, "gina", other, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.23")
		if items := gina.do("GET", "/api/prompts/sets", nil).want(t, 200, "sets").items(); len(items) != 0 {
			t.Errorf("a group admin of another department lists %v", items)
		}
		gina.do("GET", "/api/prompts/sets/1", nil).want(t, 404, "the default set from another department")
		gina.do("GET", "/api/prompts?set_id=1", nil).want(t, 404, "list with another department's set")
		if a := gina.upload("/api/prompts/sets/1/sounds/queue.full?language=de", "file", "x.wav", speechWAV(8000)); a.status != 404 {
			t.Errorf("upload into another department's set: %d %s", a.status, a.raw)
		}
		gina.do("POST", "/api/prompts/sets", map[string]any{"name": "Branch", "department_id": home}).want(t, 404, "a set in another department")
		mine := gina.do("POST", "/api/prompts/sets", map[string]any{"name": "Branch", "department_id": other}).want(t, 201, "own set").data()
		if mine["department_id"] != other || mine["is_default"] != false {
			t.Errorf("created %v", mine)
		}
		// Without a department the set goes to the default one, which
		// gina may not change
		gina.do("POST", "/api/prompts/sets", map[string]any{"name": "Nowhere"}).want(t, 403, "a set in the default department")
	})
}

func TestPromptSetsAndRecordings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ctx := context.Background()

		sets := owner.do("GET", "/api/prompts/sets", nil).want(t, 200, "sets")
		if len(sets.items()) != 1 || sets.items()[0].(map[string]any)["is_default"] != true {
			t.Fatalf("sets %s", sets.raw)
		}
		def := sets.items()[0].(map[string]any)["id"].(string)
		owner.do("DELETE", "/api/prompts/sets/"+def, nil).want(t, 409, "delete the default set")

		// Sets: name rules
		owner.do("POST", "/api/prompts/sets", map[string]any{"name": " "}).want(t, 400, "empty name")
		owner.do("POST", "/api/prompts/sets", map[string]any{"name": strings.Repeat("x", 61)}).want(t, 400, "long name")
		set := owner.do("POST", "/api/prompts/sets", map[string]any{"name": "Christmas"}).want(t, 201, "create").data()["id"].(string)
		owner.do("POST", "/api/prompts/sets", map[string]any{"name": "christmas"}).want(t, 409, "same name")
		if a := owner.do("PATCH", "/api/prompts/sets/"+set, map[string]any{"name": "Christmas 2026"}).want(t, 200, "rename"); a.data()["name"] != "Christmas 2026" {
			t.Errorf("rename: %s", a.raw)
		}

		// Uploads: what is refused
		base := "/api/prompts/sets/" + set + "/sounds/"
		for _, tc := range []struct {
			path, field string
			data        []byte
			status      int
			code        string
		}{
			{base + "queue.full?language=de", "other", speechWAV(8000), 400, "prompt_upload_missing"},
			{base + "queue.full?language=de", "file", []byte("this is not audio"), 400, "prompt_upload_format"},
			{base + "queue.full?language=de", "file", audio.WAV(audio.Silence(16000, 2000)), 400, "prompt_upload_silent"},
			{base + "queue.full?language=fr", "file", speechWAV(8000), 400, "prompt_language_unknown"},
			{base + "queue.lost?language=de", "file", speechWAV(8000), 404, "prompt_sound_not_found"},
			{base + "ivr.option_language_en?language=de", "file", speechWAV(8000), 404, "prompt_sound_not_found"},
			{"/api/prompts/sets/999999/sounds/queue.full?language=de", "file", speechWAV(8000), 404, "prompt_set_not_found"},
		} {
			if a := owner.upload(tc.path, tc.field, "x.wav", tc.data); a.status != tc.status || a.code() != tc.code {
				t.Errorf("%s: %d %s, want %d %s", tc.path, a.status, a.raw, tc.status, tc.code)
			}
		}
		// A file to a route that takes JSON is refused by the JSON rule
		if a := owner.uploadWith("PATCH", "/api/prompts/sets/"+set, "file", "x.wav", speechWAV(8000)); a.status != 415 {
			t.Errorf("a file to a route that takes JSON: %d %s", a.status, a.raw)
		}

		// An upload becomes the set's recording, in every format
		original := speechWAV(44100)
		a := owner.upload(base+"queue.full?language=de", "file", "warteschlange-voll.wav", original).want(t, 200, "upload")
		rec := a.data()["recording"].(map[string]any)
		if a.data()["source"] != "custom" || rec["original_name"] != "warteschlange-voll.wav" || rec["original_type"] != "audio/wav" {
			t.Errorf("upload answer %s", a.raw)
		}
		// Trimmed: the second of sound with its margins, not the two
		// seconds of the file
		if d := a.data()["duration_ms"].(float64); d < 1000 || d > 1300 {
			t.Errorf("duration %v ms after trimming", d)
		}
		lib := s.srv.Deps().Media.Library()
		path, src := lib.File(mustID(t, set), "de", "queue.full")
		if src != prompts.SourceCustom {
			t.Fatalf("the library plays %s from %s", path, src)
		}
		for _, f := range audio.Formats {
			if st, err := os.Stat(path + "." + f); err != nil || st.Size() == 0 || st.Mode().Perm() != 0o640 {
				t.Errorf("%s file: %v %v", f, st, err)
			}
		}
		// The default set does not get it
		if _, src := lib.File(mustID(t, def), "de", "queue.full"); src != prompts.SourceMissing {
			t.Errorf("the default set plays it from %s", src)
		}

		// Listen and download the original
		wav := owner.send("GET", "/api/prompts/sounds/queue.full/audio?language=de&set_id="+set, nil, "")
		if wav.status != 200 || wav.header.Get("Content-Type") != "audio/wav" {
			t.Fatalf("listen: %d %s", wav.status, wav.header)
		}
		sig, err := audio.ReadWAV(wav.raw, 0)
		if err != nil || sig.Rate != 16000 || sig.DurationMS() < 1000 {
			t.Errorf("listen: %v %v", sig.DurationMS(), err)
		}
		if l := audio.Loudness(sig); math.Abs(l-media.UploadLUFS) > 1 {
			t.Errorf("the recording plays at %.1f LUFS, want %d", l, media.UploadLUFS)
		}
		owner.send("GET", "/api/prompts/sounds/queue.full/audio?language=de", nil, "").want(t, 404, "listen without the set, no pack")
		got := owner.send("GET", base+"queue.full/original?language=de", nil, "")
		if got.status != 200 || !bytes.Equal(got.raw, original) {
			t.Errorf("original: %d, %d bytes of %d", got.status, len(got.raw), len(original))
		}

		// The list shows it
		list := owner.do("GET", "/api/prompts?language=de&set_id="+set+"&source=custom", nil).want(t, 200, "list custom")
		if list.data()["total"].(float64) != 1 || list.items()[0].(map[string]any)["key"] != "queue.full" {
			t.Errorf("list of custom sounds: %s", list.raw)
		}
		search := owner.do("GET", "/api/prompts?language=de&search=WARTESCHLANGE&group=queue", nil).want(t, 200, "search")
		if n := search.data()["total"].(float64); n < 3 {
			t.Errorf("searching Warteschlange finds %v prompts", n)
		}
		owner.do("GET", "/api/prompts?language=xx", nil).want(t, 400, "unknown language")

		// Replacing removes the old files
		oldDir := filepath.Dir(path)
		owner.upload(base+"queue.full?language=de", "file", "again.mp3", mustRead(t, "../audio/testdata/tone-440.mp3")).want(t, 200, "replace with MP3")
		if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
			t.Error("the replaced recording's folder is still there")
		}
		newPath, _ := lib.File(mustID(t, set), "de", "queue.full")

		// Revert: the pack's sound plays again (here: none)
		a = owner.do("DELETE", base+"queue.full?language=de", nil).want(t, 200, "revert")
		if a.data()["source"] != "missing" || a.data()["recording"] != nil {
			t.Errorf("after revert: %s", a.raw)
		}
		if _, err := os.Stat(filepath.Dir(newPath)); !os.IsNotExist(err) {
			t.Error("the reverted recording's folder is still there")
		}
		owner.do("DELETE", base+"queue.full?language=de", nil).want(t, 404, "revert twice")

		// Deleting a set removes its recordings' files
		owner.upload(base+"general.goodbye?language=en", "file", "bye.wav", speechWAV(16000)).want(t, 200, "upload in English")
		byePath, _ := lib.File(mustID(t, set), "en", "general.goodbye")
		owner.do("DELETE", "/api/prompts/sets/"+set, nil).want(t, 200, "delete set")
		if _, err := os.Stat(filepath.Dir(byePath)); !os.IsNotExist(err) {
			t.Error("the deleted set's recording is still there")
		}
		if _, src := lib.File(mustID(t, set), "en", "general.goodbye"); src != prompts.SourceMissing {
			t.Error("the library still plays the deleted set's recording")
		}

		// Every change is in the audit log
		rows, _, err := auditlog.List(ctx, db, auditlog.Filter{}, 200, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		for _, r := range rows {
			seen[r.Action]++
		}
		for action, n := range map[string]int{"prompt_set.created": 1, "prompt_set.updated": 1, "prompt_set.deleted": 1,
			"prompt.recording_uploaded": 3, "prompt.recording_reverted": 1} {
			if seen[action] != n {
				t.Errorf("audit %s: %d entries, want %d", action, seen[action], n)
			}
		}
	})
}

func mustID(t *testing.T, s string) int64 {
	t.Helper()
	var id int64
	for _, c := range s {
		id = id*10 + int64(c-'0')
	}
	return id
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// writeTestPack writes an archive of lang with every sound of the
// catalogue as a short tone.
func writeTestPack(t *testing.T, dir, lang string) {
	t.Helper()
	c := prompts.MustLoad()
	m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: lang + "-test", Version: "00000000000a", Language: lang,
		Formats: audio.Formats, Voice: &pack.Voice{Name: "Test", Licence: "CC0-1.0"}}
	files := map[string][]byte{}
	enc := audio.Encode(audio.Signal{Rate: 16000, Samples: make([]float64, 1600)})
	for i := range enc.Files[audio.FormatSLN16] {
		enc.Files[audio.FormatSLN16][i] = byte(i % 7)
	}
	for _, s := range c.Sounds(lang) {
		m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Key: s.Key, Text: s.Text, DurationMS: enc.DurationMS})
		for f, b := range enc.Files {
			files[m.FilePath(s.ID, f)] = b
		}
	}
	var b bytes.Buffer
	if err := pack.Write(&b, m, files); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, m.Dir()+".tar.gz"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPromptsFromInstalledPacks(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		packs := t.TempDir()
		writeTestPack(t, packs, "de")
		data := t.TempDir()
		s := newServerWith(t, db, map[string]string{"NEOPBX_DATA_DIR": data, "NEOPBX_SOUND_PACKS_DIR": packs}, func(o *Options) {
			m, err := media.Open(context.Background(), o.Config, db, prompts.MustLoad())
			if err != nil {
				t.Fatal(err)
			}
			o.Media = m
		})
		owner := s.setup()
		langs := owner.do("GET", "/api/prompts/languages", nil).want(t, 200, "languages").items()
		if len(langs) != 2 {
			t.Fatalf("languages %v", langs)
		}
		for _, l := range langs {
			m := l.(map[string]any)
			switch m["code"] {
			case "de":
				if m["pack"] == nil || m["missing_sounds"].(float64) != 0 || m["pack"].(map[string]any)["name"] != "de-test" {
					t.Errorf("de: %v", m)
				}
			case "en":
				if m["pack"] != nil || m["missing_sounds"] != m["sounds"] {
					t.Errorf("en: %v", m)
				}
			}
		}
		if packs := owner.do("GET", "/api/prompts/packs", nil).want(t, 200, "packs").items(); len(packs) != 1 {
			t.Errorf("packs %v", packs)
		}
		// The pack's sound plays without a set
		wav := owner.send("GET", "/api/prompts/sounds/say.number.21/audio?language=de", nil, "")
		if wav.status != 200 || !bytes.HasPrefix(wav.raw, []byte("RIFF")) {
			t.Errorf("listen to a pack's sound: %d", wav.status)
		}
		item := owner.do("GET", "/api/prompts?language=de&search=say.number.21", nil).want(t, 200, "list").items()[0].(map[string]any)
		snd := item["sounds"].([]any)[0].(map[string]any)
		if snd["source"] != "pack" || snd["duration_ms"].(float64) != 100 {
			t.Errorf("sound %v", snd)
		}
		// No music pack: music on hold is the chime, so Asterisk has a file
		cfg := s.srv.Deps().Config
		if _, err := os.Stat(filepath.Join(cfg.MediaDir, "moh", "default", "chime.ulaw")); err != nil {
			t.Errorf("no music on hold file: %v", err)
		}
		if st, err := os.Stat(cfg.MediaDir); err != nil || st.Mode()&os.ModeSetgid == 0 || st.Mode().Perm() != 0o750 {
			t.Errorf("media folder mode %v %v", st.Mode(), err)
		}
	})
}

// The music pack becomes the default class's folder.
func TestMusicOnHoldLinksTheMusicPack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		packs := t.TempDir()
		m := &pack.Manifest{Format: pack.Format, Kind: pack.KindMusic, Name: media.DefaultMusic, Version: "00000000000b", Formats: audio.Formats}
		files := map[string][]byte{}
		enc := audio.Encode(audio.Signal{Rate: 16000, Samples: make([]float64, 16000)})
		m.Sounds = []pack.Sound{{ID: "piece", DurationMS: enc.DurationMS, Title: "Piece", Source: "test", Licence: "CC0-1.0"}}
		for f, b := range enc.Files {
			files[m.FilePath("piece", f)] = b
		}
		var b bytes.Buffer
		if err := pack.Write(&b, m, files); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(packs, m.Dir()+".tar.gz"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		data := t.TempDir()
		cfg, err := config.Load(func(k string) string {
			return map[string]string{"NEOPBX_DATA_DIR": data, "NEOPBX_SOUND_PACKS_DIR": packs}[k]
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		// First without the pack: the chime; then with it: the link
		empty := cfg
		emptyCfg := *empty
		emptyCfg.SoundPacksDir = t.TempDir()
		if _, err := media.Open(context.Background(), &emptyCfg, db, prompts.MustLoad()); err != nil {
			t.Fatal(err)
		}
		svc, err := media.Open(context.Background(), cfg, db, prompts.MustLoad())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(svc.MusicOnHoldDir(), "piece.ulaw")); err != nil {
			t.Errorf("the default class does not play the music pack: %v", err)
		}
		if target, err := os.Readlink(svc.MusicOnHoldDir()); err != nil || filepath.IsAbs(target) {
			t.Errorf("the class folder is not a relative link: %q %v", target, err)
		}
		if _, err := os.Stat(filepath.Join(svc.MusicOnHoldDir(), "chime.ulaw")); err == nil {
			t.Error("the chime is still there")
		}
		_ = http.StatusOK
	})
}

// Deleting a department removes the files of its prompt sets' recordings
// with it, not only at the next start (#260).
func TestDeletingADepartmentRemovesItsRecordings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := s.department(owner, "Support")
		set := owner.do("POST", "/api/prompts/sets", map[string]any{"name": "Support", "department_id": dept}).want(t, 201, "create").data()["id"].(string)
		owner.upload("/api/prompts/sets/"+set+"/sounds/general.goodbye?language=en", "file", "bye.wav", speechWAV(16000)).want(t, 200, "upload")
		lib := s.srv.Deps().Media.Library()
		path, src := lib.File(mustID(t, set), "en", "general.goodbye")
		if src != prompts.SourceCustom {
			t.Fatalf("the upload is not the set's recording: %s", src)
		}
		owner.do("DELETE", "/api/departments/"+dept, nil).want(t, 200, "delete department")
		if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
			t.Error("the deleted department's recording is still there")
		}
		if _, src := lib.File(mustID(t, set), "en", "general.goodbye"); src != prompts.SourceMissing {
			t.Error("the library still plays the deleted department's recording")
		}
	})
}
