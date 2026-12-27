package widget

import (
	"slices"
	"strings"
)

// BrowserName is the short form of a browser's User-Agent that the store
// keeps of a visitor: the browser and the system ("Firefox, Windows"),
// or "" when neither is known. The full string is never kept (#1032). A
// value that already is a short form is answered as it is; any other text
// is dropped, so a visitor cannot put words of their own there.
func BrowserName(ua string) string {
	if !strings.Contains(ua, "/") {
		if shortForm(ua) {
			return ua
		}
		return ""
	}
	has := func(s string) bool { return strings.Contains(ua, s) }
	browser := ""
	switch {
	case has("Edg/"), has("EdgA/"), has("EdgiOS/"):
		browser = "Edge"
	case has("OPR/"):
		browser = "Opera"
	case has("Firefox/"), has("FxiOS/"):
		browser = "Firefox"
	case has("Chrome/"), has("CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	system := ""
	switch {
	case has("Android"):
		system = "Android"
	case has("iPhone"), has("iPad"):
		system = "iOS"
	case has("Windows"):
		system = "Windows"
	case has("Mac OS X"):
		system = "macOS"
	case has("Linux"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + ", " + system
	case browser != "":
		return browser
	}
	return system
}

var (
	browserNames = []string{"Edge", "Opera", "Firefox", "Chrome", "Safari"}
	systemNames  = []string{"Android", "iOS", "Windows", "macOS", "Linux"}
)

// shortForm reports a value BrowserName makes: a browser, a system, or
// "browser, system".
func shortForm(v string) bool {
	b, sys, two := strings.Cut(v, ", ")
	if !two {
		return slices.Contains(browserNames, v) || slices.Contains(systemNames, v)
	}
	return slices.Contains(browserNames, b) && slices.Contains(systemNames, sys)
}
