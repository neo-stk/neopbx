//go:build contract

package contract_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// What the console's shell asks around every page: the bootstrap, the
// language and accessibility settings, notifications, search, avatars and
// the files the page loads first.
func init() {
	defaults := map[string]any{
		"reduce_motion": "system", "more_contrast": "system", "underline_links": false,
		"readable_font": false, "no_single_key_shortcuts": false, "pause_live_updates": false,
	}
	contract.Group("console",
		contract.Case{Name: "bootstrap", Path: "/api/console/bootstrap", Volatile: []string{"data.lang.strings_url"}},
		// How much happened so far decides whether the answer is compressed
		contract.Case{Name: "home", Path: "/api/console/home", Volatile: []string{"data.attention", "data.figures.version.current", "data.recent_activity"}, VolatileHeaders: []string{"?Content-Encoding", "?Vary"}},
		contract.Case{Name: "home-head", Method: "HEAD", Path: "/api/console/home", Roles: contract.Roles("owner"), VolatileHeaders: []string{"?Content-Encoding", "?Vary"}},
		// The texts are the language files; a golden of them would only
		// repeat those. The schema check still reads every answer.
		contract.Case{Name: "strings", Path: "/api/console/strings/de", Volatile: []string{"$"}},
		contract.Case{Name: "strings-unknown", Path: "/api/console/strings/xx", Volatile: []string{"$"}},
		contract.Case{Name: "language", Method: "PUT", Path: "/api/console/language", Body: map[string]any{"code": "de"}},
		contract.Case{Name: "language-unknown", Method: "PUT", Path: "/api/console/language", Body: map[string]any{"code": "xx"}},
		contract.Case{Name: "language-back", Method: "PUT", Path: "/api/console/language", Body: map[string]any{"code": "en"}},
		contract.Case{
			Name: "accessibility", Method: "PUT", Path: "/api/accessibility",
			Body: map[string]any{
				"reduce_motion": "on", "more_contrast": "off", "underline_links": true,
				"readable_font": true, "no_single_key_shortcuts": false, "pause_live_updates": true,
			},
		},
		contract.Case{
			Name: "accessibility-unknown", Method: "PUT", Path: "/api/accessibility",
			Body: map[string]any{"reduce_motion": "sometimes"}, BadBody: "reduce_motion is system, on or off",
			Roles: contract.Roles("user"),
		},
		contract.Case{Name: "accessibility-back", Method: "PUT", Path: "/api/accessibility", Body: defaults},
		contract.Case{Name: "notifications", Path: "/api/notifications", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "notification-missing", Method: "POST", Path: "/api/notifications/999999999/read"},
		contract.Case{Name: "notifications-read-all", Method: "POST", Path: "/api/notifications/read-all"},
		contract.Case{Name: "search", Path: "/api/search", Query: url.Values{"q": {"fern"}, "limit": {"5"}}},
		contract.Case{Name: "search-empty", Path: "/api/search", Query: url.Values{"q": {""}}},
		contract.Case{
			Name: "me-for-avatar", Path: "/api/me",
			Capture: map[string]string{"me": "data.id"},
		},
		contract.Case{Name: "avatars", Path: "/api/users/avatars"},
		contract.Case{Name: "avatar-none", Path: "/api/users/{me}/avatar"},
		contract.Case{Name: "avatar-set", Method: "PUT", Path: "/api/me/avatar", RawBody: picture, ContentType: "image/png",
			Capture: map[string]string{"avatar": "data.avatar_version"}},
		contract.Case{
			Name: "avatar-svg", Method: "PUT", Path: "/api/me/avatar", ContentType: "image/svg+xml",
			RawBody: `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, Roles: contract.Roles("user"),
		},
		contract.Case{Name: "avatars-with-own", Path: "/api/users/avatars"},
		// The picture's bytes are the server's encoding of the field above
		contract.Case{Name: "avatar-own", Path: "/api/users/{me}/avatar", Query: url.Values{"v": {"{avatar}"}, "size": {"small"}},
			Volatile: []string{"$"}},
		contract.Case{Name: "avatar-set-by-admin", Method: "PUT", Path: "/api/users/{me}/avatar", RawBody: picture, ContentType: "image/png"},
		contract.Case{Name: "avatar-removed-by-admin", Method: "DELETE", Path: "/api/users/{me}/avatar"},
		// Releasing a directory entry: only for a disabled directory
		// account, after a step-up; a session without one, or this local
		// account, is refused
		contract.Case{Name: "directory-entry-release-local", Method: "POST", Path: "/api/users/{me}/directory-entry/release"},
		contract.Case{Name: "avatar-remove", Method: "DELETE", Path: "/api/me/avatar"},
		contract.Case{Name: "boot-script", Path: "/console-boot.js", Roles: contract.Roles("signed-out", "owner"), Volatile: []string{"$"}},
		contract.Case{Name: "branding-css", Path: "/css/branding.css", Roles: contract.Roles("signed-out", "owner")},
		contract.Case{Name: "theme-guard-css", Path: "/css/theme-guard.css", Roles: contract.Roles("signed-out", "owner")},
		contract.Case{Name: "favicon", Path: "/branding/favicon.svg", Roles: contract.Roles("signed-out", "owner")},
		contract.Case{Name: "avatars-page", Path: "/api/users/avatars", Query: url.Values{"limit": {"1"}, "offset": {"1"}}},
		contract.Case{Name: "user-sessions-page", Path: "/api/users/{me}/sessions", Query: url.Values{"limit": {"1"}, "offset": {"1000"}}, Volatile: []string{"data.total"}},
	)
}

// picture is a plain colour field of 24 pixels, as an upload.
var picture = func() string {
	img := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for i := 0; i < 24*24; i++ {
		img.Set(i%24, i/24, color.NRGBA{R: 40, G: 110, B: 180, A: 255})
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.String()
}()
