package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeParts are the uploads in parts of a fakeS3. stop answers a request
// instead of it, when it wants to.
type fakeParts struct {
	uploads map[string]*fakeUpload
	next    int
	stop    func(w http.ResponseWriter, r *http.Request, what string) bool
	single  int // how many objects came in one request
	asked   []string
}

type fakeUpload struct {
	key   string
	at    time.Time
	parts map[int][]byte
	times map[int]time.Time
}

// serve answers the requests of uploads in parts, like Amazon: all parts but
// the last have at least min bytes and the ETags have to fit.
func (p *fakeParts) serve(f *fakeS3, w http.ResponseWriter, r *http.Request, key string, body []byte) bool {
	q := r.URL.Query()
	id, what := q.Get("uploadId"), ""
	switch {
	case r.Method == http.MethodPost && q.Has("uploads"):
		what = "begin"
	case r.Method == http.MethodGet && q.Has("uploads"):
		what = "list"
	case id == "" && r.Method == http.MethodPut:
		p.single++
		return false
	case id == "":
		return false
	case r.Method == http.MethodPut:
		what = "part " + q.Get("partNumber")
	case r.Method == http.MethodPost:
		what = "end"
	case r.Method == http.MethodDelete:
		what = "drop"
	default:
		what = "parts"
	}
	p.asked = append(p.asked, what)
	if p.stop != nil && p.stop(w, r, what) {
		return true
	}
	if what == "begin" {
		p.next++
		id = fmt.Sprintf("up/load+%d", p.next)
		p.uploads[id] = &fakeUpload{key: key, at: time.Now(), parts: map[int][]byte{}, times: map[int]time.Time{}}
		fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>", id)
		return true
	}
	if what == "list" {
		fmt.Fprint(w, "<ListMultipartUploadsResult>")
		for id, u := range p.uploads {
			fmt.Fprintf(w, "<Upload><Key>%s</Key><UploadId>%s</UploadId><Initiated>%s</Initiated></Upload>", u.key, id, u.at.UTC().Format(time.RFC3339))
		}
		fmt.Fprint(w, "</ListMultipartUploadsResult>")
		return true
	}
	u := p.uploads[id]
	if u == nil || u.key != key {
		f.fail(w, http.StatusNotFound, "NoSuchUpload")
		return true
	}
	switch what {
	case "drop":
		delete(p.uploads, id)
		w.WriteHeader(http.StatusNoContent)
	case "parts":
		fmt.Fprint(w, "<ListPartsResult>")
		for n := range u.parts {
			fmt.Fprintf(w, "<Part><PartNumber>%d</PartNumber><LastModified>%s</LastModified></Part>", n, u.times[n].UTC().Format(time.RFC3339))
		}
		fmt.Fprint(w, "</ListPartsResult>")
	case "end":
		var in struct {
			Parts []s3Sent `xml:"Part"`
		}
		_ = xml.Unmarshal(body, &in)
		var all []byte
		for i, s := range in.Parts {
			b, there := u.parts[s.PartNumber]
			if !there || s.PartNumber != i+1 || s.ETag != etagOf(b) {
				f.fail(w, http.StatusBadRequest, "InvalidPart")
				return true
			}
			all = append(all, b...)
		}
		f.put(key, all)
		delete(p.uploads, id)
		fmt.Fprint(w, "<CompleteMultipartUploadResult/>")
	default:
		n, _ := strconv.Atoi(q.Get("partNumber"))
		u.parts[n], u.times[n] = body, time.Now()
		w.Header().Set("ETag", etagOf(body))
	}
	return true
}

func etagOf(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// partsTarget is a target on a fake storage that sends files over 1000 bytes in
// parts of 400, and a file of 1900.
func partsTarget(t *testing.T) (*s3Target, *fakeS3, string, []byte) {
	t.Helper()
	fake := &fakeS3{objects: map[string][]byte{}, bucket: "pbx-backups", secret: "s3cret", region: "eu-central-1",
		parts: &fakeParts{uploads: map[string]*fakeUpload{}}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	tg, err := Open(t.Context(), Settings{Kind: KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: "pbx-backups", Prefix: "fernhill",
		PathStyle: true, AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret", AllowedNetworks: []string{"127.0.0.1"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := tg.(*s3Target)
	s.single, s.part, s.tries = 1000, 400, []time.Duration{time.Millisecond, time.Millisecond}
	data := make([]byte, 1900)
	for i := range data {
		data[i] = byte(i * 7)
	}
	path := filepath.Join(t.TempDir(), "large")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return s, fake, path, data
}

// A large file goes in parts and is whole at the end, also when parts, the
// beginning and the end need a second try. Small files go as before.
func TestALargeFileGoesInParts(t *testing.T) {
	for what, stop := range map[string]func(times int, w http.ResponseWriter, r *http.Request, what string) bool{
		"all goes well": nil,
		"each request fails once": func(times int, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if times > 1 {
				return false
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		},
		"connections break": func(times int, _ http.ResponseWriter, _ *http.Request, what string) bool {
			if times == 1 && strings.HasPrefix(what, "part ") {
				panic(http.ErrAbortHandler)
			}
			return false
		},
		"the end fails after its 200": func(times int, w http.ResponseWriter, _ *http.Request, what string) bool {
			if what != "end" || times > 1 {
				return false
			}
			fmt.Fprint(w, "\n\n<Error><Code>InternalError</Code><Message>Try again.</Message></Error>")
			return true
		},
	} {
		t.Run(what, func(t *testing.T) {
			s, fake, path, data := partsTarget(t)
			seen := map[string]int{}
			if stop != nil {
				fake.parts.stop = func(w http.ResponseWriter, r *http.Request, what string) bool {
					seen[what]++
					return stop(seen[what], w, r, what)
				}
			}
			if err := s.Put(t.Context(), nameA, path); err != nil {
				t.Fatal(err)
			}
			if got := fake.objects["fernhill/"+nameA]; !bytes.Equal(got, data) || len(fake.parts.uploads) != 0 || fake.parts.single != 0 {
				t.Errorf("%d bytes, %d uploads left, %d in one request", len(got), len(fake.parts.uploads), fake.parts.single)
			}
		})
	}
	s, fake, path, _ := partsTarget(t)
	if err := os.Truncate(path, 1000); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(t.Context(), nameA, path); err != nil || fake.parts.single != 1 || len(fake.parts.asked) != 0 {
		t.Errorf("a small file: %v, %d in one request, %v", err, fake.parts.single, fake.parts.asked)
	}
}

// The end may have worked although its answer got lost: then the storage has a
// new object of the file's size. One that was there before does not count.
func TestAnUploadWhoseLastAnswerGotLostIsThere(t *testing.T) {
	for _, c := range []struct {
		what          string
		before, after int
		there         bool
	}{
		{"new", 0, 1900, true},
		{"over a cut one", 700, 1900, true},
		{"over the same", 1900, 1900, true},
		{"of another size", 0, 1500, false},
		{"none", 0, 0, false},
		{"only the one from before", 1900, 0, false},
	} {
		s, fake, path, data := partsTarget(t)
		if c.before > 0 {
			fake.put("fernhill/"+nameA, data[:c.before])
		}
		lost := false
		fake.parts.stop = func(_ http.ResponseWriter, _ *http.Request, what string) bool {
			if what != "end" || lost {
				return false
			}
			lost = true
			if c.after > 0 {
				fake.put("fernhill/"+nameA, data[:c.after])
			}
			clear(fake.parts.uploads)
			panic(http.ErrAbortHandler)
		}
		if err := s.Put(t.Context(), nameA, path); (err == nil) != c.there {
			t.Errorf("%s: %v", c.what, err)
		}
	}
}

// The end of the server waits for the uploads, so a storage that says nothing
// more must not hold it up.
func TestASilentStorageDoesNotHoldTheStopUp(t *testing.T) {
	s, fake, path, _ := partsTarget(t)
	s.stopping = 50 * time.Millisecond
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	fake.parts.stop = func(w http.ResponseWriter, r *http.Request, what string) bool {
		switch what {
		case "part 3":
			fake.fail(w, http.StatusForbidden, "AccessDenied")
			return true
		case "drop":
			stop()
			select {
			case <-r.Context().Done():
			case <-over:
			}
		}
		return what == "drop"
	}
	ended := make(chan error, 1)
	go func() { ended <- s.Put(ctx, nameA, path) }()
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "stay on the storage") {
			t.Errorf("the upload ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the upload still waits for the storage")
	}
	close(over)
}

// An upload that does not work leaves no parts, and its error says which part
// and why. Without the right to remove them it says that too.
func TestAnUploadThatBreaksOffLeavesNoParts(t *testing.T) {
	refuse := func(status int, code string, at ...string) func(http.ResponseWriter, *http.Request, string) bool {
		return func(w http.ResponseWriter, _ *http.Request, what string) bool {
			if !slices.Contains(at, what) {
				return false
			}
			w.WriteHeader(status)
			fmt.Fprintf(w, "<Error><Code>%s</Code><Message>no</Message></Error>", code)
			return true
		}
	}
	for _, c := range []struct {
		what  string
		stop  func(http.ResponseWriter, *http.Request, string) bool
		says  string
		tries int
		left  int
	}{
		{"a part is refused for good", refuse(403, "AccessDenied", "part 3"), "part 3 of 5: S3 answered 403 AccessDenied", 1, 0},
		{"a part never works", refuse(500, "InternalError", "part 3"), "part 3 of 5: S3 answered 500 InternalError", 3, 0},
		{"the storage knows no parts", refuse(501, "NotImplemented", "begin"), "begin the upload in parts, which files over", 3, 0},
		{"the parts may not go", refuse(403, "AccessDenied", "part 3", "drop"), "The parts that were sent stay on the storage", 1, 1},
	} {
		s, fake, path, _ := partsTarget(t)
		fake.parts.stop = c.stop
		err := s.Put(t.Context(), nameA, path)
		var e *S3Error
		if err == nil || !strings.Contains(err.Error(), c.says) || !errors.As(err, &e) {
			t.Errorf("%s: %v, want %q", c.what, err, c.says)
		}
		tries := 0
		for _, a := range fake.parts.asked {
			if a == "part 3" || a == "begin" && strings.Contains(c.says, "begin") {
				tries++
			}
		}
		if tries != c.tries || len(fake.parts.uploads) != c.left || len(fake.objects) != 0 {
			t.Errorf("%s: %d tries, %d uploads left, objects %v", c.what, tries, len(fake.parts.uploads), keysOf(fake.objects))
		}
	}
	// The server stops in the middle
	s, fake, path, _ := partsTarget(t)
	ctx, stop := context.WithCancel(t.Context())
	fake.parts.stop = func(_ http.ResponseWriter, _ *http.Request, what string) bool {
		if what == "part 3" {
			stop()
		}
		return false
	}
	if err := s.Put(ctx, nameA, path); !errors.Is(err, context.Canceled) || len(fake.parts.uploads) != 0 {
		t.Errorf("a stop: %v, %d uploads left", err, len(fake.parts.uploads))
	}
}

// What a server that was killed left goes with the next large upload. Uploads
// of others that still get parts, of other files and of other folders stay.
func TestPartsLeftBehindGo(t *testing.T) {
	s, fake, path, _ := partsTarget(t)
	old, now := time.Now().Add(-3*s3Left), time.Now()
	add := func(id, key string, begun, part time.Time) {
		u := &fakeUpload{key: key, at: begun, parts: map[int][]byte{}, times: map[int]time.Time{}}
		if !part.IsZero() {
			u.parts[1], u.times[1] = []byte("x"), part
		}
		fake.parts.uploads[id] = u
	}
	add("left", "fernhill/"+nameB, old, old)
	add("left without a part", "fernhill/"+nameB, old, time.Time{})
	add("goes on", "fernhill/"+nameB, old, now)
	add("just begun", "fernhill/"+nameB, now, time.Time{})
	add("another file", "fernhill/photos.zip", old, old)
	add("another folder", "fernhill/x/"+nameB, old, old)
	if err := s.Put(t.Context(), nameA, path); err != nil {
		t.Fatal(err)
	}
	var left []string
	for id := range fake.parts.uploads {
		left = append(left, id)
	}
	slices.Sort(left)
	if want := []string{"another file", "another folder", "goes on", "just begun"}; !slices.Equal(left, want) {
		t.Errorf("left: %q, want %q", left, want)
	}
	// A key that may not look sends the file all the same
	fake.parts.stop = func(w http.ResponseWriter, _ *http.Request, what string) bool {
		if what == "list" {
			fake.fail(w, http.StatusForbidden, "AccessDenied")
		}
		return what == "list"
	}
	if err := s.Put(t.Context(), nameB, path); err != nil {
		t.Errorf("without the right to list: %v", err)
	}
}

// The parts of a file are at most as many as a storage takes.
func TestTheSizeOfTheParts(t *testing.T) {
	const gb = 1 << 30
	for _, size := range []int64{s3Single + 1, 5 * gb, 640 * gb, 5 << 40} {
		part := partSize(size, s3Part)
		if n := (size + part - 1) / part; n > s3MaxParts || part < 5<<20 || part > 5*gb {
			t.Errorf("%d GB: %d parts of %d MB", size/gb, n, part>>20)
		}
	}
}
