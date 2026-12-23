package console

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// TestTheNeoDeskLinkFromEndToEnd runs both directions of the link
// (docs/lookup.md, "NeoDesk") on one server with its call engine: a
// customer NeoDesk knows calls, their name shows on the ringing phone, the
// web caller gets their computers with the link to each, NeoDesk sees the
// call ring at the person's extension, and a click on a number in NeoDesk
// calls it from there. NeoDesk is the stand-in internal/fakeneodesk, whose
// requests are NeoDesk's own.
func TestTheNeoDeskLinkFromEndToEnd(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		const did = "+493023125005"
		ctx := context.Background()
		const secret = "a-test-secret-of-length"
		cs, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		lookups, err := lookup.New(lookup.Options{DB: db, Secret: secret})
		if err != nil {
			t.Fatal(err)
		}
		bus := events.NewBus()
		hub := live.NewHub(live.Options{Bus: bus, Lookup: cs.Directory()})
		hubCtx, stopHub := context.WithCancel(ctx)
		go hub.Run(hubCtx)
		t.Cleanup(stopHub)
		dir := t.TempDir()
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &controlSource{dir: dir}, Control: &pbxControl{}, Link: controlLink{ast}, Sink: hub,
			Directory: cs.Directory(), Routing: cs.Directory(),
			// As serve.go wires it
			Tune: func(c *engine.Config) { c.CallerNames = lookups.EngineNames() }})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.Bus, o.Live, o.Calling, o.PBX, o.Lookup = bus, hub, cs, svc, lookups })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		umaID := s.addUser(owner, "uma", main, "user")
		owner.do("PATCH", "/api/users/"+umaID, map[string]any{"email": "uma@fernhill.example"}).want(t, 200, "address")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Uma Example", "account_id": umaID, "department_id": main}).
			want(t, 201, "extension").data()["id"].(string)
		owner.stepUp(ownerPassword)
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk", "kind": "desk_phone"}).
			want(t, 201, "device").data()["id"].(string)
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"main_number": did, "numbers": []string{did},
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai", "number_format": "e164"}}).
			want(t, 201, "trunk").data()["id"].(string)
		didID := owner.do("GET", "/api/dids?q=23125005", nil).want(t, 200, "number").items()[0].(map[string]any)["id"].(string)
		owner.do("PATCH", "/api/dids/"+didID, map[string]any{"department_id": main, "destination": map[string]any{"kind": "extension", "id": ext}}).
			want(t, 200, "route")
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{trunk}}).want(t, 201, "outbound rule")
		phone := ast.AddPhone("dev-"+desk, asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		line := ast.AddPhone("trk-"+trunk, asterisk.Party{Number: nora}, fake.Behaviour{})

		// The admin sets up both halves: NeoDesk as a provider here, and a
		// token of NeoPBX there, with the permissions NeoDesk's page names.
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "provider")
		token := owner.do("POST", "/api/tokens", map[string]any{"name": "NeoDesk",
			"permissions": []string{"extension.view", "account.view", "call.control", "call.view"}}).want(t, 201, "token").data()["token"].(string)
		ts := httptest.NewServer(s.srv)
		defer ts.Close()
		link := fakeneodesk.Link{Base: ts.URL, Token: token}
		if err := link.Check(ctx); err != nil {
			t.Fatalf("NeoDesk's test of the link: %v", err)
		}
		byNumber, err := link.Extension(ctx, "201", "")
		if err != nil || byNumber != ext {
			t.Fatalf("the extension by its number: %q %v", byNumber, err)
		}
		if byEmail, err := link.Extension(ctx, "", "uma@fernhill.example"); err != nil || byEmail != ext {
			t.Fatalf("the extension by the address: %q %v", byEmail, err)
		}

		waitFor(t, svc.Connected)
		// Nora calls. The carrier sends no name.
		line.CallIn(did, asterisk.Party{Number: nora}, nil)
		waitFor(t, phone.Ringing)
		waitFor(t, func() bool {
			return phone.ShownCaller().Name == "Nora Vogel" || strings.Contains(phone.ConnectedLine(), "Nora Vogel")
		})
		var notice []fakeneodesk.Ringing
		waitFor(t, func() bool {
			if notice, err = nd.Incoming(ctx, link, "201"); err != nil {
				t.Fatal(err)
			}
			return len(notice) == 1 && notice[0].Name == "Nora Vogel"
		})
		if n := notice[0]; n.Number != nora || len(n.People) != 1 || n.People[0].ID != "u12" || len(n.People[0].Devices) != 2 {
			t.Errorf("NeoDesk's notice %+v", n)
		}
		uma := s.login("uma", "uma-password", "192.0.2.80")
		look := uma.do("GET", "/api/phonebook/lookup?number=%2B493023125700", nil).want(t, 200, "the web caller's lookup").data()
		contact, _ := look["contact"].(map[string]any)
		if contact == nil || contact["provider_name"] != "NeoDesk" || contact["open_url"] != nd.URL+"/users/u12" {
			t.Fatalf("lookup %v", look)
		}
		devices := contact["devices"].([]any)
		if len(devices) != 2 || devices[0].(map[string]any)["open_url"] != nd.URL+"/remote/481516234" || devices[0].(map[string]any)["online"] != true {
			t.Errorf("computers %v", devices)
		}
		line.HangUp()
		waitFor(t, func() bool { return !phone.Ringing() })
		if notice, err = nd.Incoming(ctx, link, "201"); err != nil || len(notice) != 0 {
			t.Errorf("after the call: %+v %v", notice, err)
		}

		// A click on Nora's number in NeoDesk: Uma's phone rings first, and
		// once she answers, the number is called.
		if _, err := link.Call(ctx, ext, "+49 30 23125700"); err != nil {
			t.Fatalf("click to call: %v", err)
		}
		waitFor(t, phone.Ringing)
		if dials := line.Dials(); len(dials) != 0 {
			t.Errorf("the number was called before Uma answered: %+v", dials)
		}
		// Her own call is no incoming one
		if notice, err = nd.Incoming(ctx, link, "201"); err != nil || len(notice) != 0 {
			t.Errorf("NeoDesk shows the click as an incoming call: %+v %v", notice, err)
		}
		if !phone.Answer() {
			t.Fatal("Uma's phone could not answer")
		}
		waitFor(t, line.Ringing)
		line.Answer()
		waitFor(t, func() bool { return phone.TalksTo(line) })
		phone.HangUp()

		// Without its permissions the token gets nowhere
		weak := owner.do("POST", "/api/tokens", map[string]any{"name": "weak", "permissions": []string{"extension.view"}}).want(t, 201, "token").data()["token"].(string)
		if _, err := (fakeneodesk.Link{Base: ts.URL, Token: weak}).Call(ctx, ext, "+49 30 23125700"); err == nil {
			t.Error("a token without call.control made a call")
		}
	})
}

const nora = "+493023125700"
