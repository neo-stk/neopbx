package main

import "testing"

// The app's update check goes through the account's proxy for https
// (P155a (8)): Windows' setting is one address for all, or one per protocol.
func TestTheHTTPSProxyOfWindowsSettings(t *testing.T) {
	for server, want := range map[string]string{
		"proxy.example:3128":                            "proxy.example:3128",
		"http=web.example:80;https=secure.example:8443": "secure.example:8443",
		"HTTPS=secure.example:8443":                     "secure.example:8443",
		"http=web.example:80":                           "",
		"[2001:db8::1]:3128":                            "[2001:db8::1]:3128",
		"proxy.example":                                 "",
		"proxy.example:3128; rm -rf":                    "",
		"":                                              "",
	} {
		if got := httpsProxy(server); got != want {
			t.Errorf("%q: %q, want %q", server, got, want)
		}
	}
}
