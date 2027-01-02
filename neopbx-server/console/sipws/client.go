package sipws

import (
	"net/http"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
)

// clientIn is the optional body of the credentials route: who asks.
type clientIn struct {
	// ClientID is the client's own random id, which it keeps (a browser in
	// its local storage, an app in its settings).
	ClientID string `json:"client_id"`
	// ClientKind is web, desktop or mobile.
	ClientKind string `json:"client_kind"`
	// ClientName helps name a new device: the computer's name of the
	// desktop app, the phone's model of a phone app. A browser sends none;
	// the server names it from the browser's User-Agent.
	ClientName string `json:"client_name"`
}

// maxHint is the longest name hint taken from a client.
const maxHint = 40

// clientOf reads the client of a credentials request and proposes the
// name its device gets when it is made, in the request's language: "Chrome
// on Windows", "Desktop app on clara-laptop", "Phone app on Pixel 8". It
// reports false for an id or kind that is not valid.
func clientOf(r *http.Request, in clientIn) (Client, bool) {
	if in.ClientID == "" {
		return Client{}, in.ClientKind == "" && in.ClientName == ""
	}
	if !calling.ValidClientID(in.ClientID) {
		return Client{}, false
	}
	kind := in.ClientKind
	if kind == "" {
		kind = calling.ClientWeb
	}
	if !calling.ValidClientKind(kind) {
		return Client{}, false
	}
	hint := calling.CleanName(in.ClientName, maxHint)
	ua := r.Header.Get("User-Agent")
	var name string
	switch kind {
	case calling.ClientDesktop:
		if hint == "" {
			hint = osOf(ua)
		}
		if hint == "" {
			name = kit.T(r, "server.device_name.desktop_plain", nil)
		} else {
			name = kit.T(r, "server.device_name.desktop", kit.Vars{"host": hint})
		}
	case calling.ClientMobile:
		if hint == "" {
			hint = osOf(ua)
		}
		if hint == "" {
			name = kit.T(r, "server.device_name.mobile_plain", nil)
		} else {
			name = kit.T(r, "server.device_name.mobile", kit.Vars{"model": hint})
		}
	default:
		browser, os := browserOf(ua), osOf(ua)
		switch {
		case browser != "" && os != "":
			name = kit.T(r, "server.device_name.browser", kit.Vars{"browser": browser, "os": os})
		case browser != "":
			name = browser
		default:
			name = kit.T(r, "server.device_name.web_plain", nil)
		}
	}
	return Client{ID: in.ClientID, Kind: kind, Name: calling.CleanName(name, 80)}, true
}

// browserOf names the browser of a User-Agent, "" when it is none of the
// common ones. The order matters: Edge and Opera name Chrome too, Chrome
// names Safari.
func browserOf(ua string) string {
	switch {
	case strings.Contains(ua, "Edg/"):
		return "Edge"
	case strings.Contains(ua, "OPR/"):
		return "Opera"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		return "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		return "Chrome"
	case strings.Contains(ua, "Safari/"):
		return "Safari"
	}
	return ""
}

// osOf names the system of a User-Agent, "" when it is none of the common
// ones.
func osOf(ua string) string {
	switch {
	case strings.Contains(ua, "Windows"):
		return "Windows"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		return "iOS"
	case strings.Contains(ua, "Android"):
		return "Android"
	case strings.Contains(ua, "CrOS"):
		return "ChromeOS"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		return "macOS"
	case strings.Contains(ua, "Linux"):
		return "Linux"
	}
	return ""
}
