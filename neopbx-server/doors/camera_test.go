package doors

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"

	"github.com/neodeskapp/neopbx/neopbx-server/httplogin"
)

func jpg(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 6)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// watch is a store with one door whose camera is at url, which Alice may
// see, and a clock a test moves.
func watch(url string) (*Store, *time.Time) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	s := &Store{snap: map[string]saved{"7": {Door: engine.Door{ExtensionID: "7", People: map[string]bool{"alice": true, "ann": true}},
		camera: Camera{URL: url, User: "viewer", Password: "secret-of-the-camera"}}}, now: func() time.Time { return now }}
	s.cameras.allow = func(netip.Addr, bool) error { return nil }
	return s, &now
}

func TestThePictureComesOnceASecondWhoeverLooks(t *testing.T) {
	var asked atomic.Int32
	pic := jpg(t)
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		_, _ = w.Write(pic)
	}))
	defer cam.Close()
	s, now := watch(cam.URL)
	ctx := context.Background()
	for _, who := range []string{"alice", "ann", "alice"} {
		got, err := s.Picture(ctx, "7", who)
		if err != nil || got.Type != "image/jpeg" || !bytes.Equal(got.Body, pic) {
			t.Fatalf("%s: %v %s", who, err, got.Type)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the camera was asked %d times in one second", n)
	}
	*now = now.Add(time.Second)
	if _, err := s.Picture(ctx, "7", "alice"); err != nil || asked.Load() != 2 {
		t.Errorf("a second later: %v, asked %d times", err, asked.Load())
	}
	for range perPerson {
		_, _ = s.Picture(ctx, "7", "ann")
	}
	if _, err := s.Picture(ctx, "7", "ann"); !errors.Is(err, ErrTooManyPictures) {
		t.Errorf("too many of one person: %v", err)
	}
	if _, err := s.Picture(ctx, "7", "bob"); !errors.Is(err, ErrNotDoor) {
		t.Errorf("somebody not listed: %v", err)
	}
	if _, err := s.Picture(ctx, "8", "alice"); !errors.Is(err, ErrNotDoor) {
		t.Errorf("no door: %v", err)
	}
}

func TestTheServerSignsInAtTheCamera(t *testing.T) {
	sum := func(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	pic := jpg(t)
	for name, handler := range map[string]http.HandlerFunc{
		"digest": func(w http.ResponseWriter, r *http.Request) {
			p := httplogin.Parameters(strings.TrimPrefix(r.Header.Get("Authorization"), "Digest "))
			want := sum(sum("viewer:cam, one:secret-of-the-camera") + ":n0nce:00000001:" + p["cnonce"] + ":auth:" + sum("GET:/snap.jpg?channel=1"))
			if p["username"] != "viewer" || p["uri"] != "/snap.jpg?channel=1" || p["opaque"] != "xyz" || p["response"] != want {
				w.Header().Add("WWW-Authenticate", `Basic realm="cam"`)
				w.Header().Add("WWW-Authenticate", `Digest realm="cam, one", nonce="n0nce", qop="auth,auth-int", opaque="xyz"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write(pic)
		},
		"basic": func(w http.ResponseWriter, r *http.Request) {
			if u, p, _ := r.BasicAuth(); u != "viewer" || p != "secret-of-the-camera" {
				w.Header().Set("WWW-Authenticate", `Basic realm="cam"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write(pic)
		},
	} {
		cam := httptest.NewServer(handler)
		s, _ := watch(cam.URL + "/snap.jpg?channel=1")
		if got, err := s.Picture(context.Background(), "7", "alice"); err != nil || !bytes.Equal(got.Body, pic) {
			t.Errorf("%s: %v", name, err)
		}
		cam.Close()
	}
}

// Only a picture gets through: no page, no redirect to another address, no
// oversized answer, and the first picture of a stream.
func TestOnlyAPictureGetsThrough(t *testing.T) {
	pic := jpg(t)
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pic) }))
	defer elsewhere.Close()
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		ok      bool
	}{
		"a page":     {func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, "<html>admin</html>") }, false},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL, http.StatusFound) }, false},
		"too large": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(append(bytes.Clone(pic), make([]byte, maxPicture)...))
		}, false},
		"a stream": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=--frame")
			for range 2 {
				_, _ = fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n%s\r\n", len(pic), pic)
			}
		}, true},
	} {
		cam := httptest.NewServer(tc.handler)
		s, _ := watch(cam.URL)
		got, err := s.Picture(context.Background(), "7", "alice")
		if tc.ok && (err != nil || !bytes.Equal(got.Body, pic)) || !tc.ok && !errors.Is(err, ErrCameraFailed) {
			t.Errorf("%s: %v, %d bytes", name, err, len(got.Body))
		}
		cam.Close()
	}
}

// The address: https anywhere, http inside the server's networks, and never
// the server itself or a link-local address, whatever a name leads to.
func TestWhereACameraMayBe(t *testing.T) {
	s := &Store{now: time.Now, networks: func(context.Context) []string { return []string{"198.51.100.0/24"} }}
	for ip, want := range map[string][2]bool{ // over https, over http
		"192.168.7.20":             {true, true},
		"10.0.0.9":                 {true, true},
		"198.51.100.4":             {true, true},
		"203.0.113.5":              {true, false},
		"127.0.0.1":                {false, false},
		"::1":                      {false, false},
		"::ffff:127.0.0.1":         {false, false},
		"169.254.169.254":          {false, false},
		"::ffff:169.254.169.254":   {false, false},
		"64:ff9b::a9fe:a9fe":       {false, false},
		"64:ff9b::7f00:1":          {false, false},
		"64:ff9b:1:a9fe:a9:fe00::": {false, false},
		"64:ff9b::cb00:7105":       {true, false},
		"fe80::1":                  {false, false},
		"0.0.0.0":                  {false, false},
		"224.0.1.75":               {false, false},
	} {
		addr := netip.MustParseAddr(ip)
		if got := s.checkAddress(context.Background(), addr, false) == nil; got != want[0] {
			t.Errorf("https to %s: %v", ip, got)
		}
		if got := s.checkAddress(context.Background(), addr, true) == nil; got != want[1] {
			t.Errorf("http to %s: %v", ip, got)
		}
	}
	for raw, ok := range map[string]bool{
		"https://cam.example.com/snap.jpg": true, "http://192.168.7.20/snapshot/view0.jpg": true, "http://[fd00::7]:8080/": true,
		"https://viewer:pw@cam.example.com/": false, "ftp://cam.example.com/": false, "rtsp://192.168.7.20/": false, "file:///etc/passwd": false,
		"http://127.0.0.1:8088/ari": false, "http://169.254.169.254/latest": false, "https://": false, "https://cam.example.com/#x": false, "http://cam .example.com": false,
	} {
		if got := CheckCamera(raw) == nil; got != ok {
			t.Errorf("CheckCamera(%q) allows it: %v, want %v", raw, got, ok)
		}
	}
	// A name that leads to the server itself is refused when the
	// connection is made
	s.snap = map[string]saved{"7": {Door: engine.Door{ExtensionID: "7", People: map[string]bool{"alice": true}}, camera: Camera{URL: "http://localhost:9/"}}}
	if _, err := s.fetch(context.Background(), s.snap["7"].camera); !errors.Is(err, errAddress) {
		t.Errorf("a name for the server itself: %v", err)
	}
}
