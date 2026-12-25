package callflows

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestsGoThroughTheGuard(t *testing.T) {
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		switch r.URL.Path {
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	settings := Settings{}
	h := HTTPRequester{Settings: func(context.Context) (Settings, error) { return settings, nil }}
	req := Request{Method: "POST", URL: srv.URL + "/x", Header: http.Header{"X-Key": {"k"}}, Body: []byte("hi"),
		Timeout: 2 * time.Second, MaxBytes: 1000}
	ctx := context.Background()
	// Plain http and a loopback address: both closed by default.
	if res := h.Do(ctx, req); !errors.Is(res.Err, ErrBlocked) {
		t.Fatalf("plain http passed: %+v", res)
	}
	settings.AllowHTTP = true
	if res := h.Do(ctx, req); !errors.Is(res.Err, ErrBlocked) {
		t.Fatalf("a loopback address passed: %+v", res)
	}
	settings.AllowedNetworks = []string{"127.0.0.1"}
	res := h.Do(ctx, req)
	if res.Err != nil || res.Status != 200 || string(res.Body) != `{"ok":true}` {
		t.Fatalf("%+v", res)
	}
	if got.Header.Get("X-Key") != "k" || got.Header.Get("User-Agent") != UserAgent || body != "hi" || got.Method != "POST" {
		t.Fatalf("the server got %v %q", got.Header, body)
	}
	req.URL = srv.URL + "/big"
	res = h.Do(ctx, req)
	if len(res.Body) != 1000 || !res.Truncated {
		t.Fatalf("size limit: %d %v", len(res.Body), res.Truncated)
	}
	req.URL, req.Timeout = srv.URL+"/slow", 100*time.Millisecond
	if res := h.Do(ctx, req); res.Err == nil {
		t.Fatal("no timeout")
	}
	// Cloud metadata stays closed even when listed.
	settings.AllowedNetworks = append(settings.AllowedNetworks, "169.254.169.254")
	req.URL = "http://169.254.169.254/latest/meta-data"
	if res := h.Do(ctx, req); !errors.Is(res.Err, ErrBlocked) {
		t.Fatalf("metadata: %+v", res)
	}
	for _, bad := range []string{"ftp://example.com/", "https://user:pw@example.com/", "file:///etc/passwd"} {
		req.URL = bad
		if res := h.Do(ctx, req); !errors.Is(res.Err, ErrBlocked) {
			t.Errorf("%s: %+v", bad, res)
		}
	}
}

// The trace of a failed request shows no part of a secret, also when one
// secret holds another.
func TestSecretsAreMaskedWhole(t *testing.T) {
	secrets := map[string]string{"a": "abc", "b": "abc123", "c": "x abc123/y", "d": `q"abc`, "none": ""}
	for range 50 {
		got := scrubSecrets(`Location "https://h/%zz?k=abc123&l=abc&m=x+abc123%2Fy&n=q\"abc"`, secrets)
		if want := `Location "https://h/%zz?k=••••&l=••••&m=••••&n=••••"`; got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

func TestSettingsAreChecked(t *testing.T) {
	in := DefaultSettings()
	in.AllowedNetworks = []string{" 10.0.0.0/8 ", "192.168.1.5"}
	s, err := CheckSettings(in)
	if err != nil || strings.Join(s.AllowedNetworks, ",") != "10.0.0.0/8,192.168.1.5" {
		t.Fatalf("%v %v", s, err)
	}
	in.AllowedNetworks = []string{"not a network"}
	if _, err := CheckSettings(in); !errors.Is(err, ErrSettingsInvalid) {
		t.Fatal(err)
	}
	// Each cap of the messages across calls is 1 to 10000
	for _, bad := range []func(*Settings){func(s *Settings) { s.SMSPerFlowHour = 0 }, func(s *Settings) { s.SMSPerRecipientDay = MaxCap + 1 },
		func(s *Settings) { s.MailsPerFlowHour = -1 }, func(s *Settings) { s.MailsPerRecipientDay = 0 }, func(s *Settings) { s.PostsPerFlowHour = 0 }} {
		x := DefaultSettings()
		bad(&x)
		if _, err := CheckSettings(x); !errors.Is(err, ErrSettingsInvalid) {
			t.Errorf("%+v: %v", x, err)
		}
	}
}

func TestExtractFollowsPaths(t *testing.T) {
	got := extract([]byte(`{"a":{"b":[{"c":1.5},{"c":"x"}]},"t":true,"o":{"k":1}}`), []Extract{
		{Path: "a.b.0.c"}, {Path: "a.b.1.c"}, {Path: "t"}, {Path: "o"}, {Path: "a.b.9.c"}, {Path: "nope"}})
	if got["a.b.0.c"].Text() != "1.5" || got["a.b.1.c"].Text() != "x" || got["t"].Text() != "true" || got["o"].Text() != `{"k":1}` {
		t.Fatalf("%v", got)
	}
	if _, ok := got["a.b.9.c"]; ok {
		t.Error("an index past the end gave a value")
	}
	if len(extract([]byte("not json"), []Extract{{Path: "a"}})) != 0 {
		t.Error("no JSON gave values")
	}
}
