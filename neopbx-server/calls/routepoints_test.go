//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/console"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
)

const apiPassword = "test-only-api-password"

// api is a client of the console's API: a browser session while bearer is
// "", else an application with a token.
type api struct {
	t      *testing.T
	base   string
	c      *http.Client
	bearer string
}

// do sends a request, wants the status and returns the answer's data.
func (a *api) do(method, path string, body any, want int) map[string]any {
	a.t.Helper()
	send := func(method, path string, body any, csrf string) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		req, err := http.NewRequest(method, a.base+path, bytes.NewReader(raw))
		must(a.t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		if a.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+a.bearer)
		}
		resp, err := a.c.Do(req)
		must(a.t, err)
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	csrf := ""
	if a.bearer == "" && method != http.MethodGet {
		_, state := send(http.MethodGet, "/api/auth/state", nil, "")
		csrf, _ = state["data"].(map[string]any)["csrf_token"].(string)
	}
	status, out := send(method, path, body, csrf)
	if status != want {
		a.t.Fatalf("%s %s: %d %v, want %d", method, path, status, out, want)
	}
	data, _ := out["data"].(map[string]any)
	return data
}

// startAPI runs the console's API on a store of its own, set up with an
// owner, and with the route points of rt.
func startAPI(t *testing.T) (*api, *routepoints.Runtime) {
	t.Helper()
	db := storetest.Migrated(t)
	env := map[string]string{"NEOPBX_DATA_DIR": t.TempDir(), "NEOPBX_ASTERISK": "off", "NEOPBX_METRICS": "off", "NEOPBX_TIME_SYNC": "off"}
	cfg, err := config.Load(func(k string) string { return env[k] }, nil)
	must(t, err)
	files, err := static.Files("")
	must(t, err)
	bundle := i18n.New(static.Sub(files, "lang"))
	must(t, bundle.Load())
	bus := events.NewBus()
	rt := routepoints.NewRuntime(db, bus, nil)
	srv, err := console.New(console.Options{Config: cfg, Store: db, Bus: bus, I18n: bundle, Jobs: jobs.New(), RoutePoints: rt,
		WebUI:  webui.NewFS(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}, false),
		Secret: "a-test-secret-of-some-length", Version: "0.0.0"})
	must(t, err)
	web := httptest.NewServer(srv)
	t.Cleanup(web.Close)
	jar, _ := cookiejar.New(nil)
	owner := &api{t: t, base: web.URL, c: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	owner.do("POST", "/api/setup", map[string]any{"username": "ada", "password": apiPassword, "first_name": "Ada",
		"department_name": "Fernhill IT"}, http.StatusCreated)
	return owner, rt
}

// routePointDirectory is the farm's directory with one route point.
type routePointDirectory struct {
	engine.Directory
	number, id string
}

func (d routePointDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if number == d.number {
		return engine.Destination{Kind: routepoints.Kind, ID: d.id, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// A route point on the real Asterisk (#502). Alice calls it and hears
// ringing while she waits; an application with an API token of its own sees
// her call and sends it to Bob, and both hear each other. A second call
// nobody decides goes to the fallback, Carol, once the route point's time
// is up.
func TestAnApplicationRoutesACallAtARoutePoint(t *testing.T) {
	t.Parallel()
	owner, rt := startAPI(t)
	people := []struct{ name, number, device string }{{"Alice Example", "201", "a1"}, {"Bob Example", "202", "b1"}, {"Carol Example", "203", "c1"}}
	var extensions []calls.Extension
	department := ""
	for _, p := range people {
		x := owner.do("POST", "/api/extensions", map[string]any{"number": p.number, "name": p.name}, http.StatusCreated)
		department = x["department_id"].(string)
		extensions = append(extensions, calls.Extension{ID: x["id"].(string), Number: p.number, Name: p.name, DepartmentID: department,
			Devices: []calls.Device{{ID: p.device}}})
	}
	point := owner.do("POST", "/api/route-points", map[string]any{"number": "250", "name": "Hotline", "timeout_seconds": 6,
		"fallback": map[string]any{"kind": "extension", "id": extensions[2].ID}}, http.StatusCreated)["id"].(string)
	owner.do("POST", "/api/auth/step-up", map[string]any{"password": apiPassword}, http.StatusOK)
	app := &api{t: t, base: owner.base, c: &http.Client{Timeout: 10 * time.Second}}
	app.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Hotline", "permissions": []string{"call.view", "call.control"}},
		http.StatusCreated)["token"].(string)

	pbx := calls.Start(t, calls.Setup{Extensions: extensions, PhoneTimeout: 30 * time.Second,
		Extend: func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
			rt.Register(dests)
			return routePointDirectory{Directory: dir, number: "250", id: point}
		}})
	rt.Attach(pbx.Engine())
	ctx := pbx.Context()
	calls250 := "/api/route-points/" + point + "/calls"
	waits := func(id string) {
		t.Helper()
		for {
			items, _ := app.do("GET", calls250, nil, http.StatusOK)["items"].([]any)
			if len(items) == 1 && items[0].(map[string]any)["call_id"] == id {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("the application does not see %s waiting: %v", id, items)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	talk := func(out, in *phonefarm.Call, device string) {
		t.Helper()
		must(t, in.Ring(ctx))
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, pbx.Phone(device).Tone()))
		must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	result := func(id, want, device string) {
		t.Helper()
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != device {
			t.Errorf("%s was answered by %+v", id, rec.AnsweredBy)
		}
		for _, s := range rec.Segments {
			if s.Kind == routepoints.SegmentKind {
				if s.Result != want {
					t.Errorf("%s left the route point %q, want %q", id, s.Result, want)
				}
				return
			}
		}
		t.Errorf("%s has no segment of the route point: %+v", id, rec.Segments)
	}

	// The application decides
	out, err := pbx.Phone("a1").Dial(ctx, "250")
	must(t, err)
	must(t, out.WaitRinging(ctx))
	waits("c1")
	app.do("POST", calls250+"/c1/route", map[string]any{"number": "202"}, http.StatusOK)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	talk(out, in, "b1")
	result("c1", routepoints.ResultRouted, "b1")

	// Nobody decides
	out, err = pbx.Phone("a1").Dial(ctx, "250")
	must(t, err)
	waits("c2")
	began := time.Now()
	in, err = pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	if d := time.Since(began); d < 4*time.Second {
		t.Errorf("the fallback rang after %s, before the route point's six seconds", d)
	}
	app.do("POST", calls250+"/c2/route", map[string]any{"number": "202"}, http.StatusConflict)
	talk(out, in, "c1")
	result("c2", routepoints.ResultTimeout, "c1")
	pbx.AssertIdle(ctx)
}
