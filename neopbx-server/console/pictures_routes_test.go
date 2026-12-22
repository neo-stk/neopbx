package console

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// Profile pictures through the whole pipeline: from the provider, the
// directory and an upload; served only to people who see the person.

// colourField is a plain picture of one colour, drawn here.
func colourField(t *testing.T, c color.Color, side int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// avatarVersion polls /api/me until the picture's version is set (it is
// taken beside the sign-in), "" after a second without one.
func avatarVersion(t *testing.T, c *client) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if v, _ := c.do("GET", "/api/me", nil).want(t, 200, "me").data()["avatar_version"].(string); v != "" {
			return v
		}
	}
	return ""
}

// upload sends a picture as the body.
func upload(c *client, path string, data []byte) answer {
	c.t.Helper()
	tok := c.token()
	c.headers["Content-Type"] = "image/png"
	defer delete(c.headers, "Content-Type")
	return c.send("PUT", path, data, tok)
}

func TestProviderPictureIsFetchedReencodedAndServedByTheServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		// Registered first, so it runs after the server waited for its fetches
		t.Cleanup(func() { pictures.SetTestTLS(nil) })
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)

		// The picture's host is https on 127.0.0.1, which the provider's
		// allowed networks open
		var hits atomic.Int32
		host := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			var buf bytes.Buffer
			img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
			for i := range img.Pix {
				img.Pix[i] = 0xc0
			}
			_ = jpeg.Encode(&buf, img, nil)
			_, _ = w.Write(append(append([]byte{}, buf.Bytes()[:2]...), append([]byte("\xff\xfe\x00\x10PROVIDER-SECRET"), buf.Bytes()[2:]...)...))
		}))
		defer host.Close()
		pictures.SetTestTLS(host.Client().Transport.(*http.Transport).TLSClientConfig)

		person := mira
		person.Picture = host.URL + "/avatars/mira.jpg"
		c := s.client("192.0.2.41")
		if a := providerSignIn(t, c, p, id, person); a.status != http.StatusFound {
			t.Fatalf("sign-in: %d %s", a.status, a.raw)
		}
		v := avatarVersion(t, c)
		if v == "" {
			t.Fatal("no picture after the sign-in")
		}
		me := c.do("GET", "/api/me", nil).data()
		if me["avatar_source"] != "provider" {
			t.Errorf("source: %v", me["avatar_source"])
		}
		myID := me["id"].(string)
		pic := c.do("GET", "/api/users/"+myID+"/avatar?v="+v+"&size=small", nil).want(t, 200, "picture")
		if pic.header.Get("Content-Type") != "image/jpeg" || !strings.Contains(pic.header.Get("Cache-Control"), "immutable") ||
			!strings.Contains(pic.header.Get("Cache-Control"), "private") {
			t.Errorf("headers: %v", pic.header)
		}
		if bytes.Contains(pic.raw, []byte("PROVIDER-SECRET")) {
			t.Error("the served picture is the provider's file")
		}
		if img, _, err := image.Decode(bytes.NewReader(pic.raw)); err != nil || img.Bounds().Dx() != 96 || img.Bounds().Dy() != 96 {
			t.Errorf("small picture: %v", err)
		}
		if a := c.do("GET", "/api/users/"+myID+"/avatar?v=old", nil).want(t, 200, "old version"); strings.Contains(a.header.Get("Cache-Control"), "immutable") {
			t.Error("an old version is kept for a year")
		}
		// Nobody without a session gets it
		if a := s.client("192.0.2.49").do("GET", "/api/users/"+myID+"/avatar?v="+v, nil); a.status != 401 {
			t.Errorf("without a session: %d", a.status)
		}
		boot := c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()["user"].(map[string]any)
		if boot["avatar_version"] != v {
			t.Errorf("bootstrap: %v", boot["avatar_version"])
		}

		// The next sign-in with the same claim fetches nothing
		providerSignIn(t, s.client("192.0.2.42"), p, id, person)
		time.Sleep(100 * time.Millisecond)
		if n := hits.Load(); n != 1 {
			t.Errorf("the picture was fetched %d times", n)
		}

		// A data: address is decoded in place
		person.Picture = "data:image/png;base64," + base64.StdEncoding.EncodeToString(colourField(t, color.NRGBA{G: 200, A: 255}, 64))
		c3 := s.client("192.0.2.43")
		providerSignIn(t, c3, p, id, person)
		deadline := time.Now().Add(5 * time.Second)
		for avatarVersion(t, c3) == v && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if nv := avatarVersion(t, c3); nv == v || nv == "" {
			t.Errorf("the data: picture was not taken: %q", nv)
		}
	})
}

// A person who removed their picture at the provider loses the copy here at
// the next sign-in (#1147); a picture they set here stays.
func TestAProvidersPictureGoesWithItsClaim(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		person := mira
		person.Picture = "data:image/png;base64," + base64.StdEncoding.EncodeToString(colourField(t, color.NRGBA{G: 200, A: 255}, 64))
		c := s.client("192.0.2.44")
		providerSignIn(t, c, p, id, person)
		first := avatarVersion(t, c)
		if first == "" {
			t.Fatal("no picture after the sign-in")
		}
		person.Picture = ""
		c = s.client("192.0.2.45")
		providerSignIn(t, c, p, id, person)
		if v := c.do("GET", "/api/me", nil).data()["avatar_version"]; v != nil {
			t.Errorf("the picture stayed: %v", v)
		}
		// The same picture named again is taken again
		person.Picture = "data:image/png;base64," + base64.StdEncoding.EncodeToString(colourField(t, color.NRGBA{G: 200, A: 255}, 64))
		c = s.client("192.0.2.46")
		providerSignIn(t, c, p, id, person)
		if v := avatarVersion(t, c); v != first {
			t.Errorf("the picture did not come back: %q, want %q", v, first)
		}
		upload(c, "/api/me/avatar", colourField(t, color.NRGBA{R: 200, A: 255}, 40)).want(t, 200, "own picture")
		person.Picture = ""
		c = s.client("192.0.2.47")
		providerSignIn(t, c, p, id, person)
		if src := c.do("GET", "/api/me", nil).data()["avatar_source"]; src != "upload" {
			t.Errorf("the own picture is %v", src)
		}
	})
}

func TestProviderSignInDoesNotWaitForASlowPictureHost(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		t.Cleanup(func() { pictures.SetTestTLS(nil) })
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		release := make(chan struct{})
		host := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer host.Close()
		defer close(release)
		pictures.SetTestTLS(host.Client().Transport.(*http.Transport).TLSClientConfig)

		person := ben
		person.Picture = host.URL + "/hangs.png"
		start := time.Now()
		c := s.client("192.0.2.51")
		if a := providerSignIn(t, c, p, id, person); a.status != http.StatusFound || strings.Contains(a.header.Get("Location"), "error") {
			t.Fatalf("sign-in: %d %s", a.status, a.header.Get("Location"))
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("the sign-in waited %s for the picture", d)
		}
		c.do("GET", "/api/me", nil).want(t, 200, "signed in")

		// A host that is down: the sign-in works as well
		person.Picture = "https://127.0.0.1:1/gone.png"
		if a := providerSignIn(t, s.client("192.0.2.52"), p, id, person); a.status != http.StatusFound || strings.Contains(a.header.Get("Location"), "error") {
			t.Fatalf("sign-in with the host down: %d %s", a.status, a.header.Get("Location"))
		}
	})
}

func TestDirectoryPhotoBecomesThePicture(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		photo := colourField(t, color.NRGBA{R: 30, G: 90, B: 200, A: 255}, 80)
		d, err := fakeldap.Start("127.0.0.1",
			fakeldap.Entry{DN: dirService, Password: dirPassword},
			fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "lea-directory-pass", Attrs: map[string][]string{
				"uid": {"lea"}, "displayName": {"Lea Brandt"}, "objectClass": {"person"}, "jpegPhoto": {string(photo)},
			}},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "save")
		lea := s.client("192.0.2.61")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		if avatarVersion(t, lea) == "" {
			t.Fatal("no picture from the directory")
		}
		if src := lea.do("GET", "/api/me", nil).data()["avatar_source"]; src != "directory" {
			t.Errorf("source %v", src)
		}

		// The job takes a photo changed in the directory without a sign-in,
		// and removes one that is gone there (#1100)
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		job := func() {
			t.Helper()
			got, err := identity.CheckEntries(t.Context(), db, sealer, s.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			if err := identity.RefreshPhotos(t.Context(), db, sealer, pictures.New(db, s.clock.Now), got); err != nil {
				t.Fatal(err)
			}
		}
		entry := func(attrs map[string][]string) {
			attrs["uid"], attrs["displayName"], attrs["objectClass"] = []string{"lea"}, []string{"Lea Brandt"}, []string{"person"}
			d.Put(fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "lea-directory-pass", Attrs: attrs})
		}
		version := func() any { return lea.do("GET", "/api/me", nil).data()["avatar_version"] }
		first := version()
		job()
		if v := version(); v != first {
			t.Errorf("an unchanged photo changed the picture: %v", v)
		}
		entry(map[string][]string{"jpegPhoto": {string(colourField(t, color.NRGBA{R: 200, G: 90, B: 20, A: 255}, 80))}})
		job()
		if v := version(); v == first || v == nil {
			t.Errorf("the changed photo was not taken: %v", v)
		}
		entry(map[string][]string{})
		job()
		if v := version(); v != nil {
			t.Errorf("the removed photo stayed: %v", v)
		}
		entry(map[string][]string{"jpegPhoto": {string(photo)}})
		job()
		if v := version(); v != first {
			t.Errorf("the photo did not come back: %v", v)
		}

		// Switched off, the taken pictures go
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"pictures_from_sign_in": false}).want(t, 200, "switch off")
		if on := owner.do("GET", "/api/settings/accounts", nil).data()["pictures_from_sign_in"]; on != false {
			t.Errorf("switch: %v", on)
		}
		if v := lea.do("GET", "/api/me", nil).data()["avatar_version"]; v != nil {
			t.Errorf("after the switch: %v", v)
		}
	})
}

// One person's uploads, for themselves and for others together, stop at ten
// a minute, so that nobody keeps both decoding places busy (#1148).
func TestOnePersonsPictureUploadsAreLimited(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		benID := s.addUser(owner, "ben", main, "user")
		pic := colourField(t, color.NRGBA{R: 200, A: 255}, 40)
		for i := range 10 {
			path := "/api/me/avatar"
			if i%2 == 1 {
				path = "/api/users/" + benID + "/avatar"
			}
			upload(owner, path, pic).want(t, 200, "picture")
		}
		for _, path := range []string{"/api/me/avatar", "/api/users/" + benID + "/avatar"} {
			if a := upload(owner, path, pic); a.status != 429 || a.code() != "avatar_rate_limited" || a.header.Get("Retry-After") == "" {
				t.Errorf("%s: %d %s", path, a.status, a.raw)
			}
		}
		upload(s.login("ben", "ben-password", "192.0.2.72"), "/api/me/avatar", pic).want(t, 200, "another person's picture")
	})
}

func TestOwnAndAdminPicturesAndWhoMayChangeThem(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		benID := s.addUser(owner, "ben", main, "user")
		adaID := s.addUser(owner, "ada", main, "user")
		b := s.login("ben", "ben-password", "192.0.2.71")

		set := upload(b, "/api/me/avatar", colourField(t, color.NRGBA{R: 200, A: 255}, 40)).want(t, 200, "own picture").data()
		v, _ := set["avatar_version"].(string)
		if v == "" || set["avatar_source"] != "upload" {
			t.Fatalf("own picture: %v", set)
		}
		for _, bad := range []struct {
			data []byte
			code string
		}{
			{[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "avatar_type"},
			{append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...), "avatar_broken"},
			{make([]byte, pictures.MaxUploadBytes+1), "avatar_too_large"},
		} {
			if a := upload(b, "/api/me/avatar", bad.data); a.code() != bad.code {
				t.Errorf("want %s: %d %s", bad.code, a.status, a.raw)
			}
		}
		// A colleague may not set another person's picture
		if a := upload(b, "/api/users/"+adaID+"/avatar", colourField(t, color.NRGBA{B: 200, A: 255}, 40)); a.status != 403 {
			t.Errorf("ben set ada's picture: %d %s", a.status, a.raw)
		}
		// An admin may, and remove it
		upload(owner, "/api/users/"+adaID+"/avatar", colourField(t, color.NRGBA{B: 200, A: 255}, 40)).want(t, 200, "admin sets")
		list := b.do("GET", "/api/users/avatars", nil).want(t, 200, "avatars").items()
		if len(list) != 2 {
			t.Fatalf("avatars: %v", list)
		}
		owner.do("DELETE", "/api/users/"+benID+"/avatar", nil).want(t, 200, "admin removes")
		if v := b.do("GET", "/api/me", nil).data()["avatar_version"]; v != nil {
			t.Errorf("after the admin removed it: %v", v)
		}
		if a := b.do("GET", "/api/users/"+benID+"/avatar", nil); a.status != 404 || a.code() != "avatar_not_found" {
			t.Errorf("a removed picture: %d", a.status)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"account.picture_set", "account.picture_removed"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		// The picture goes with the account
		owner.stepUp(ownerPassword)
		owner.do("DELETE", "/api/users/"+adaID, nil).want(t, 200, "delete ada")
		var n int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM account_pictures WHERE account_id = ?`, adaID).Scan(&n)
		if n != 0 {
			t.Error("the picture outlived its account")
		}
	})
}

// A colleague's app hears that a picture changed and reads the list of
// pictures again at once (#1102). The message names nobody.
func TestAPictureChangeReachesColleaguesWithoutNamingAnyone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		main := defaultDepartment(t, owner)
		ls.addUser(owner, "ben", main, "user")
		adaID := ls.addUser(owner, "ada", main, "user")
		b := ls.login("ben", "ben-password", "192.0.2.71")
		a := ls.login("ada", "ada-password", "192.0.2.72")
		sock, _ := ls.dial(a)
		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 1 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		changed := func(ev map[string]any) bool { return ev["type"] == live.TypePicturesChanged }

		upload(b, "/api/me/avatar", colourField(t, color.NRGBA{R: 200, A: 255}, 40)).want(t, 200, "own picture")
		ev := waitLiveEvent(t, sock, 3*time.Second, changed)
		if ev == nil {
			t.Fatal("ada heard nothing of ben's new picture")
		}
		for k := range ev {
			if k != "type" && k != "at" {
				t.Errorf("the message names more than the change: %v", ev)
			}
		}
		b.do("DELETE", "/api/me/avatar", nil).want(t, 200, "own picture removed")
		if waitLiveEvent(t, sock, 3*time.Second, changed) == nil {
			t.Error("ada heard nothing of ben's removed picture")
		}
		// Removing a picture that is not there changes nothing
		b.do("DELETE", "/api/me/avatar", nil).want(t, 200, "nothing to remove")
		assertNoLiveEvent(t, sock, 400*time.Millisecond, changed, "a removal of no picture")
		upload(owner, "/api/users/"+adaID+"/avatar", colourField(t, color.NRGBA{B: 200, A: 255}, 40)).want(t, 200, "admin sets")
		if waitLiveEvent(t, sock, 3*time.Second, changed) == nil {
			t.Error("ada heard nothing of the picture the admin set")
		}
	})
}

// A picture is seen by whoever sees the person's name: the presence
// directory and account.view. Two departments of one company see each
// other only when one is published; two companies never through that.
func TestPicturesAreSeenOnlyWhereTheNameIs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		benID := s.addUser(owner, "ben", main, "user")
		adaID := s.addUser(owner, "ada", main, "user")
		samID := s.addUser(owner, "sam", sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": benID}).want(t, 201, "201")
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ada", "account_id": adaID}).want(t, 201, "202")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sam", "account_id": samID, "department_id": sales}).want(t, 201, "301")
		for i, name := range []string{"ada", "sam"} {
			c := s.login(name, name+"-password", "192.0.2.8"+strconv.Itoa(1+i))
			upload(c, "/api/me/avatar", colourField(t, color.NRGBA{R: uint8(100 + 50*i), A: 255}, 40)).want(t, 200, name+" picture")
		}
		b := s.login("ben", "ben-password", "192.0.2.89")
		sees := func(id string) bool {
			a := b.do("GET", "/api/users/"+id+"/avatar", nil)
			if a.status != 200 && a.status != 404 {
				t.Fatalf("avatar: %d %s", a.status, a.raw)
			}
			return a.status == 200
		}
		listed := func() string {
			var out []string
			for _, it := range b.do("GET", "/api/users/avatars", nil).want(t, 200, "avatars").items() {
				e := it.(map[string]any)
				out = append(out, e["username"].(string)+"="+strings.Join(stringsOf(e["extension_numbers"]), "+"))
			}
			return strings.Join(out, ",")
		}

		// Two departments of one company: Sales is not published
		if !sees(adaID) || sees(samID) || listed() != "ada=202" {
			t.Errorf("one company, Sales unpublished: ada %v sam %v list %s", sees(adaID), sees(samID), listed())
		}
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": true}).want(t, 200, "publish Sales")
		if !sees(samID) || listed() != "ada=202,sam=301" {
			t.Errorf("Sales published: sam %v list %s", sees(samID), listed())
		}
		// Two companies: a published department stays inside its company
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
		if sees(samID) || listed() != "ada=202" {
			t.Errorf("two companies: sam %v list %s", sees(samID), listed())
		}
		// The owner sees every account, with or without an extension
		if a := owner.do("GET", "/api/users/"+samID+"/avatar", nil); a.status != 200 {
			t.Errorf("owner: %d", a.status)
		}
	})
}

func stringsOf(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
