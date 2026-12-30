package console

import (
	"bytes"
	"image"
	"image/color"
	_ "image/png"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A visitor sees the picture of the agent who answered only when the agent
// agreed or the widget shows every agent's (#617), and only in their own
// chat.
func TestLiveChatShowsAnAgentsPictureOnlyWithTheirConsent(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		upload(ben, "/api/me/avatar", colourField(t, color.NRGBA{R: 200, A: 255}, 200)).want(t, 200, "ben's picture")
		wid, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		v := lc.visitor("198.51.100.40")
		token := lc.session(t, v, key, map[string]any{"text": "Is my backup running?"})
		conv := ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()[0].(map[string]any)["id"].(string)
		ben.do("POST", "/api/chat/conversations/"+conv+"/messages", map[string]any{"body": "Yes."}).want(t, 201, "answer")
		poll := func() []any {
			return v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "poll").data()["messages"].([]any)
		}
		waitFor(t, func() bool { return len(poll()) == 2 })
		shown := func() string {
			m := poll()
			if p := m[0].(map[string]any)["picture"]; p != "" {
				t.Errorf("the visitor's own message names a picture: %v", p)
			}
			return m[1].(map[string]any)["picture"].(string)
		}
		fetch := func(who *client, token, id string) answer {
			return who.plain("POST", "/widget/v1/w/"+key+"/picture", map[string]any{"token": token, "picture": id})
		}
		look := func(display, picture string) {
			t.Helper()
			lc.owner.do("PATCH", "/api/live-chat/widgets/"+wid, map[string]any{"look": map[string]any{"color": "#1f5fbf", "position": "end",
				"style": "bubble", "theme": "auto", "show_on_mobile": true, "agent_display": display, "agent_name": "Support",
				"agent_picture": picture}}).want(t, 200, "look")
		}
		agree := func(on bool) {
			t.Helper()
			ben.do("PATCH", "/api/me", map[string]any{"picture_on_websites": on}).want(t, 200, "consent")
		}

		version := ben.do("GET", "/api/me", nil).want(t, 200, "me").data()["avatar_version"].(string)
		if p := shown(); p != "" {
			t.Errorf("before ben agreed the visitor is told of the picture %q", p)
		}
		if a := fetch(v, token, version); a.status != 404 {
			t.Errorf("before ben agreed the picture is served: %d", a.status)
		}

		// An admin signed in as Ben cannot agree for him
		lc.owner.stepUp(ownerPassword)
		lc.owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": benID, "reason": "Support check"}).want(t, 200, "impersonate")
		if a := lc.owner.do("PATCH", "/api/me", map[string]any{"picture_on_websites": true}); a.code() != "not_while_impersonating" {
			t.Errorf("an admin agreed for ben: %d %s", a.status, a.raw)
		}
		lc.owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")

		agree(true)
		if p := shown(); p != version {
			t.Fatalf("after ben agreed the visitor is told %q, want %q", p, version)
		}
		pic := fetch(v, token, version).want(t, 200, "ben's picture")
		if pic.header.Get("Content-Type") != "image/jpeg" || pic.header.Get("X-Content-Type-Options") != "nosniff" || pic.header.Get("Access-Control-Allow-Origin") != sitePage || len(pic.raw) == 0 {
			t.Errorf("the picture's answer: %v, %d bytes", pic.header, len(pic.raw))
		}
		// Another visitor of the same widget, whom Ben did not answer
		other := lc.visitor("198.51.100.41")
		otherToken := lc.session(t, other, key, map[string]any{"text": "Hello"})
		if a := fetch(other, otherToken, version); a.status != 404 {
			t.Errorf("a visitor ben did not answer gets his picture: %d", a.status)
		}

		look("first", "off")
		if p, a := shown(), fetch(v, token, version); p != "" || a.status != 404 {
			t.Errorf("a widget without pictures: %q, %d", p, a.status)
		}
		look("default", "all")
		if p, a := shown(), fetch(v, token, version); p != "" || a.status != 404 {
			t.Errorf("a widget with one name for everyone: %q, %d", p, a.status)
		}
		agree(false)
		look("first", "agreed")
		if p, a := shown(), fetch(v, token, version); p != "" || a.status != 404 {
			t.Errorf("after ben took his word back: %q, %d", p, a.status)
		}
		look("first", "all")
		if p := shown(); p != version {
			t.Errorf("a widget that shows every agent: %q", p)
		}
	})
}

// A widget's own icon is the server's own copy, served to the widget's
// websites only.
func TestLiveChatWidgetsHaveAnIconOfTheirOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		wid, key := lc.widget(t, nil)
		sales := lc.department(lc.owner, "Sales")
		lc.addUser(lc.owner, "gina", sales, "group_admin")
		gina := lc.login("gina", "gina-password", "192.0.2.183")
		v := lc.visitor("198.51.100.40")
		icon := "/api/live-chat/widgets/" + wid + "/icon"
		cfg := func() string {
			return v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data()["icon"].(string)
		}
		if i := cfg(); i != "" {
			t.Errorf("a new widget has the icon %q", i)
		}
		v.do("GET", "/widget/v1/w/"+key+"/icon", nil).want(t, 404, "no icon")
		picture := colourField(t, color.NRGBA{B: 200, A: 100}, 300)
		if a := upload(gina, icon, picture); a.status != 404 {
			t.Errorf("another department's admin sets the icon: %d", a.status)
		}
		if a := upload(lc.owner, icon, []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)); a.code() != "avatar_type" {
			t.Errorf("an SVG: %d %s", a.status, a.raw)
		}
		version, _ := upload(lc.owner, icon, picture).want(t, 200, "icon").data()["icon_version"].(string)
		if version == "" || cfg() != version {
			t.Fatalf("the icon's version %q, in the config %q", version, cfg())
		}
		got := v.do("GET", "/widget/v1/w/"+key+"/icon?v="+version, nil).want(t, 200, "the icon")
		if small, _, err := image.DecodeConfig(bytes.NewReader(got.raw)); err != nil || small.Width != pictures.SmallSide || small.Height != pictures.SmallSide {
			t.Errorf("the icon is not the small copy: %dx%d, %v", small.Width, small.Height, err)
		}
		if got.header.Get("X-Content-Type-Options") != "nosniff" || got.header.Get("Content-Type") != "image/png" || bytes.Equal(got.raw, picture) || got.header.Get("Access-Control-Allow-Origin") != sitePage {
			t.Errorf("the icon's answer %v", got.header)
		}
		v.headers["Origin"] = "https://elsewhere.example"
		if a := v.do("GET", "/widget/v1/w/"+key+"/icon?v="+version, nil); a.status != 403 {
			t.Errorf("a website the widget does not list gets the icon: %d", a.status)
		}
		v.headers["Origin"] = sitePage
		// A change of the look leaves the icon alone; taking it away brings the bubble back
		lc.owner.do("PATCH", "/api/live-chat/widgets/"+wid, map[string]any{"name": "Shop"}).want(t, 200, "rename")
		if cfg() != version {
			t.Error("a change of the widget took its icon away")
		}
		lc.owner.do("DELETE", icon, nil).want(t, 200, "remove")
		if i := cfg(); i != "" {
			t.Errorf("after the icon was removed the config names %q", i)
		}
	})
}

// The script is sent compressed to a browser that takes it, and is the
// same script.
func TestLiveChatSendsTheScriptCompressed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		v := lc.visitor("198.51.100.40")
		plain := v.do("GET", "/widget/v1/widget.js", nil).want(t, 200, "script")
		v.headers["Accept-Encoding"] = "gzip, br"
		packed := v.do("GET", "/widget/v1/widget.js", nil).want(t, 200, "compressed script")
		// The test's client unpacks what it gets
		if packed.header.Get("Content-Encoding") != "gzip" || plain.header.Get("Content-Encoding") != "" || !bytes.Equal(packed.raw, plain.raw) {
			t.Errorf("compressed: %v; the same script: %v", packed.header, bytes.Equal(packed.raw, plain.raw))
		}
		if packed.header.Get("ETag") == plain.header.Get("ETag") {
			t.Error("both forms carry the same ETag")
		}
		v.headers["If-None-Match"] = packed.header.Get("ETag")
		if a := v.do("GET", "/widget/v1/widget.js", nil); a.status != 304 || a.header.Get("Content-Encoding") != "" {
			t.Errorf("the script again: %d %v", a.status, a.header)
		}
	})
}
