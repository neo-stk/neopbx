//go:build contract

package contract_test

import (
	"encoding/base64"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Live chat widgets (docs/live-chat.md). The seed gives Fernhill IT two
// widgets and three visitors. Each role tries the console's routes on a
// widget the owner makes for its turn; the owner then plays a visitor on
// the public routes of that widget, which has no challenge so a case can
// open a session, and from an origin the widget lists. The widget has no
// destination, so a visitor's message is refused as offline and the
// offline message waits in the chat for the supervisors. Blocking and
// lifting a department block need a step-up from a browser session, so the
// owner uses a temporary API token (revoked at the end) to create, list,
// verify and lift a department block, and to block the widget's waiting
// visitors, without leaking a step-up or leaving a block behind.
func init() {
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:block_token}"}
	origin := "https://contract.fernhill.example"
	site := map[string]string{"Origin": origin}
	key := []string{"data.public_key"}
	other := map[string]string{"Origin": "https://evil.example"}
	visitor := func(c contract.Case) contract.Case {
		c.Roles, c.NoSession, c.NoCookies, c.NoCSRF = owner, true, true, true
		if c.Headers == nil {
			c.Headers = site
		}
		if c.Method == "POST" && c.RawBody != "" && c.ContentType == "" {
			c.ContentType = "text/plain;charset=UTF-8"
		}
		return c
	}
	contract.Group("live-chat",
		// The owner's list holds the seeded Shop and Website; Website's calls
		// reach the front desk.
		contract.Case{Name: "list", Path: "/api/live-chat/widgets", Query: url.Values{"limit": {"10"}}, Volatile: []string{"data.items[*].public_key"},
			Capture: map[string]string{"front_desk": "data.items[1].call_destination.id"}},
		contract.Case{
			Name: "setup", Method: "POST", Path: "/api/live-chat/widgets", As: "owner",
			Body: map[string]any{"name": "Contract widget", "allowed_origins": []string{origin}, "challenge": "off",
				"prechat": map[string]any{"name": "required", "email": "optional", "phone": "off"}},
			Capture: map[string]string{"widget": "data.id", "key": "data.public_key"}, Volatile: key,
		},
		contract.Case{
			Name: "create-bad-origin", Method: "POST", Path: "/api/live-chat/widgets",
			Body: map[string]any{"name": "Shop", "allowed_origins": []string{"http://shop.fernhill.example"}},
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/live-chat/widgets",
			Body:    map[string]any{"name": "Second site", "allowed_origins": []string{"https://second.fernhill.example"}},
			Capture: map[string]string{"second": "data.id"}, Volatile: key,
		},
		contract.Case{Name: "read", Path: "/api/live-chat/widgets/{widget}", Volatile: key},
		contract.Case{Name: "missing", Path: "/api/live-chat/widgets/999999999", Roles: owner},
		contract.Case{
			Name: "change", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Volatile: key,
			Body: map[string]any{"look": map[string]any{"color": "#2e7d32", "position": "start", "style": "bar", "theme": "dark",
				"show_on_mobile": false, "agent_display": "default", "agent_name": "Fernhill"},
				"texts": map[string]any{"de": map[string]any{"title": "Hallo", "greeting_online": "", "greeting_offline": "", "privacy_notice": ""}}},
		},
		contract.Case{
			Name: "change-bad-limits", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Roles: owner,
			Body: map[string]any{"limits": map[string]any{"sessions_per_hour": 0, "messages_per_minute": 20, "calls_per_hour": 3,
				"calls_at_once": 5, "max_call_seconds": 1800}},
			BadBody: "no new chats an hour",
		},
		contract.Case{Name: "embed", Path: "/api/live-chat/widgets/{widget}/embed", Volatile: []string{"data.snippet", "data.public_key"}},
		contract.Case{Name: "new-key", Method: "POST", Path: "/api/live-chat/widgets/{second}/key", Volatile: []string{"data.public_key"}},
		// The offer of a call (#516) needs the widget's calls on.
		contract.Case{
			Name: "change-offer-without-calls", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Roles: owner,
			Body: map[string]any{"offer_call_after_seconds": 60},
		},
		contract.Case{
			Name: "change-offer-call", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Roles: owner, Volatile: key,
			Body: map[string]any{"call_enabled": true, "call_destination": map[string]any{"kind": "ring_group", "id": "{front_desk}"},
				"offer_call_after_seconds": 90},
		},
		// The look's newer members and the icon (#617); its bytes and its
		// version are the server's own encoding.
		contract.Case{
			Name: "change-look", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Roles: owner, Volatile: key,
			Body: map[string]any{"look": map[string]any{"color": "#2e7d32", "position": "end", "style": "bubble", "theme": "auto",
				"show_on_mobile": true, "agent_display": "first", "agent_name": "", "agent_picture": "all", "font": "ibm_plex_sans",
				"animation": "slide"}},
		},
		contract.Case{
			Name: "change-look-bad-font", Method: "PATCH", Path: "/api/live-chat/widgets/{second}", Roles: owner,
			Body: map[string]any{"look": map[string]any{"color": "#2e7d32", "position": "end", "style": "bubble", "theme": "auto",
				"show_on_mobile": true, "agent_display": "first", "agent_name": "", "agent_picture": "all", "font": "Comic Sans",
				"animation": "slide"}},
			BadBody: "a font of a third party",
		},
		contract.Case{Name: "icon-none", Path: "/api/live-chat/widgets/{second}/icon", Roles: owner},
		contract.Case{Name: "icon-set", Method: "PUT", Path: "/api/live-chat/widgets/{second}/icon", RawBody: string(tinyPNG),
			ContentType: "image/png", Volatile: []string{"data.public_key", "data.icon_version"}},
		contract.Case{Name: "icon", Path: "/api/live-chat/widgets/{second}/icon", Volatile: []string{"$"}},
		contract.Case{Name: "icon-remove", Method: "DELETE", Path: "/api/live-chat/widgets/{second}/icon", Volatile: key},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/live-chat/widgets/{second}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/live-chat/widgets/{second}", As: "owner"},

		// The owner as a visitor on the website.
		visitor(contract.Case{Name: "script", Path: "/widget/v1/widget.js", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "call-script", Path: "/widget/v1/call.js", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "texts", Path: "/widget/v1/lang/de.json", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "texts-unknown", Path: "/widget/v1/lang/xx.json", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "config", Path: "/widget/v1/w/{key}/config", Query: url.Values{"lang": {"de"}}}),
		visitor(contract.Case{Name: "font-styles", Path: "/widget/v1/font.css", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "font-unknown", Path: "/widget/v1/font/runic", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "widget-icon-none", Path: "/widget/v1/w/{key}/icon"}),
		visitor(contract.Case{Name: "widget-icon-other-origin", Path: "/widget/v1/w/{key}/icon", Headers: other}),
		visitor(contract.Case{Name: "config-other-origin", Path: "/widget/v1/w/{key}/config", Headers: other}),
		visitor(contract.Case{Name: "config-no-origin", Path: "/widget/v1/w/{key}/config", Headers: map[string]string{}}),
		visitor(contract.Case{Name: "challenge", Method: "POST", Path: "/widget/v1/w/{key}/challenge", RawBody: `{}`,
			Volatile: []string{"data.token"}}),
		visitor(contract.Case{Name: "start-without-name", Method: "POST", Path: "/widget/v1/w/{key}/sessions",
			RawBody: `{"language":"de"}`}),
		visitor(contract.Case{Name: "start-unknown-member", Method: "POST", Path: "/widget/v1/w/{key}/sessions",
			Body: map[string]any{"name": "Pia", "admin": true}, BadBody: "a member the route does not know"}),
		visitor(contract.Case{Name: "start", Method: "POST", Path: "/widget/v1/w/{key}/sessions",
			Body:          map[string]any{"name": "Pia <b>Brandt</b>", "language": "de", "page_url": origin + "/pricing", "page_title": "Pricing"},
			CaptureSecret: map[string]string{"visitor_token": "data.token"}}),
		visitor(contract.Case{Name: "poll-bad-after-id", Method: "POST", Path: "/widget/v1/w/{key}/poll",
			Body: map[string]any{"token": "{secret:visitor_token}", "after_id": "0"}}),
		visitor(contract.Case{Name: "poll-guessed-token", Method: "POST", Path: "/widget/v1/w/{key}/poll",
			Body: map[string]any{"token": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "after_id": "0"}}),
		visitor(contract.Case{Name: "picture-nobody-answered", Method: "POST", Path: "/widget/v1/w/{key}/picture",
			Body: map[string]any{"token": "{secret:visitor_token}", "picture": "0123456789abcdef"}}),
		visitor(contract.Case{Name: "send-without-chat", Method: "POST", Path: "/widget/v1/w/{key}/messages",
			Body: map[string]any{"token": "{secret:visitor_token}", "text": "<script>alert(1)</script>"}}),
		// A visitor's file (#616): kept for the next message; a guessed
		// token and an SVG are refused, and the message with the file is
		// refused as offline like any other of this widget.
		visitor(contract.Case{Name: "upload", Method: "POST", Path: "/widget/v1/w/{key}/files",
			Multipart: []contract.Part{{Field: "token", Content: []byte("{secret:visitor_token}")},
				{Field: "file", FileName: "router.png", ContentType: "image/png", Content: tinyPNG}},
			Capture: map[string]string{"visitor_file": "data.id"}}),
		visitor(contract.Case{Name: "upload-guessed-token", Method: "POST", Path: "/widget/v1/w/{key}/files",
			Multipart: []contract.Part{{Field: "token", Content: []byte("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")},
				{Field: "file", FileName: "router.png", ContentType: "image/png", Content: tinyPNG}}}),
		visitor(contract.Case{Name: "upload-svg", Method: "POST", Path: "/widget/v1/w/{key}/files",
			Multipart: []contract.Part{{Field: "token", Content: []byte("{secret:visitor_token}")},
				{Field: "file", FileName: "logo.svg", ContentType: "image/svg+xml",
					Content: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)}}}),
		visitor(contract.Case{Name: "send-with-file", Method: "POST", Path: "/widget/v1/w/{key}/messages",
			Body: map[string]any{"token": "{secret:visitor_token}", "text": "The router blinks red.", "files": []string{"{visitor_file}"}}}),
		visitor(contract.Case{Name: "call-off", Method: "POST", Path: "/widget/v1/w/{key}/call",
			Body: map[string]any{"token": "{secret:visitor_token}"}}),
		visitor(contract.Case{Name: "transcript-before-answer", Method: "POST", Path: "/widget/v1/w/{key}/transcript",
			Body: map[string]any{"token": "{secret:visitor_token}", "email": "pia@example.com", "language": "de"}}),
		visitor(contract.Case{Name: "end", Method: "POST", Path: "/widget/v1/w/{key}/end",
			Body: map[string]any{"token": "{secret:visitor_token}"}}),
		visitor(contract.Case{Name: "rating-without-agent", Method: "POST", Path: "/widget/v1/w/{key}/rating",
			Body: map[string]any{"token": "{secret:visitor_token}", "rating": "good", "comment": "Quick"}}),
		visitor(contract.Case{Name: "offline", Method: "POST", Path: "/widget/v1/w/{key}/offline",
			Body: map[string]any{"name": "Jonas", "email": "jonas@example.com", "text": "Please call me back.", "language": "en"}}),
		visitor(contract.Case{Name: "offline-other-origin", Method: "POST", Path: "/widget/v1/w/{key}/offline", Headers: other,
			Body: map[string]any{"name": "Jonas", "email": "jonas@example.com", "text": "Please call me back."}}),

		// What agents see of the visitors.
		contract.Case{Name: "visitors", Path: "/api/live-chat/visitors", Query: url.Values{"widget_id": {"{widget}"}},
			Capture: map[string]string{"visitor": "data.items[0].id"}, Volatile: []string{"data.items[*].active", "data.items[*].last_seen_at"}},
		contract.Case{Name: "visitors-blocked-only", Path: "/api/live-chat/visitors", Query: url.Values{"blocked": {"only"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "visitors-seeded", Path: "/api/live-chat/visitors", Query: url.Values{"limit": {"10"}},
			Volatile: []string{"data.items", "data.total"}},
		contract.Case{Name: "visitor", Path: "/api/live-chat/visitors/{visitor}", Volatile: []string{"data.active", "data.last_seen_at"}},
		contract.Case{Name: "visitor-missing", Path: "/api/live-chat/visitors/999999999", Roles: owner},
		contract.Case{Name: "conversation-visitor-missing", Path: "/api/live-chat/conversations/999999999/visitor"},
		contract.Case{Name: "conversation-contact-missing", Path: "/api/live-chat/conversations/999999999/contact"},
		contract.Case{Name: "busy", Path: "/api/live-chat/busy"},
		contract.Case{Name: "end-visitor-ended", Method: "POST", Path: "/api/live-chat/visitors/{visitor}/end", Volatile: []string{"data.active"}},
		contract.Case{Name: "blocks-empty", Path: "/api/live-chat/blocks"},
		contract.Case{Name: "block-before-step-up", Method: "POST", Path: "/api/live-chat/visitors/{visitor}/block",
			Body: map[string]any{"hours": 2, "reason": "spam"}},
		contract.Case{
			Name: "block-token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:  map[string]any{"name": "Live chat blocks", "permissions": []string{"chat.view", "chat.edit"}},
			Roles: owner, Capture: map[string]string{"block_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"block_token": "data.token"}, PlainIDs: true,
		},
		contract.Case{Name: "block-bad-hours", Method: "POST", Path: "/api/live-chat/visitors/{visitor}/block",
			Body: map[string]any{"hours": 0, "reason": "spam"}, BadBody: "a block of no hours",
			Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{Name: "block", Method: "POST", Path: "/api/live-chat/visitors/{visitor}/block",
			Body:  map[string]any{"hours": 2, "reason": "spam"},
			Roles: owner, Headers: bearer, NoCookies: true, Capture: map[string]string{"block": "data.id"}},
		contract.Case{Name: "blocks-list", Path: "/api/live-chat/blocks", Roles: owner},
		visitor(contract.Case{Name: "config-blocked", Path: "/widget/v1/w/{key}/config", Query: url.Values{"lang": {"de"}}}),
		contract.Case{Name: "block-delete-before-step-up", Method: "DELETE", Path: "/api/live-chat/blocks/{block}"},
		contract.Case{Name: "block-delete", Method: "DELETE", Path: "/api/live-chat/blocks/{block}",
			Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{Name: "block-delete-missing", Method: "DELETE", Path: "/api/live-chat/blocks/999999999",
			Roles: owner, Headers: bearer, NoCookies: true},
		// Block waiting visitors (#1069): the widget has no destination, so
		// nothing waits on it and nothing is blocked.
		contract.Case{Name: "block-waiting-before-step-up", Method: "POST", Path: "/api/live-chat/widgets/{widget}/block-waiting",
			Body: map[string]any{"hours": 2, "reason": "flood"}},
		contract.Case{Name: "block-waiting-bad-hours", Method: "POST", Path: "/api/live-chat/widgets/{widget}/block-waiting",
			Body: map[string]any{"hours": 721}, BadBody: "a block of more than 30 days", Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{Name: "block-waiting", Method: "POST", Path: "/api/live-chat/widgets/{widget}/block-waiting",
			Body: map[string]any{"hours": 2, "reason": "flood"}, Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{Name: "block-token-revoke", Method: "DELETE", Path: "/api/tokens/{block_token_id}", Roles: owner},
		contract.Case{Name: "teardown", Method: "DELETE", Path: "/api/live-chat/widgets/{widget}", As: "owner"},
	)
}

// tinyPNG is a picture of one pixel.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
