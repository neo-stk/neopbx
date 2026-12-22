package discord

import "testing"

// A server people use never sends its bots' tokens anywhere but Discord,
// and a test stack only to this machine.
func TestTheFakeDiscordIsForTestStacksOnThisMachineOnly(t *testing.T) {
	for _, tc := range []struct {
		value, sink, api, gateway string
		refused                   bool
	}{
		{"", "", "", "", false},
		{"http://127.0.0.1:20001", "/tmp/mail", "http://127.0.0.1:20001/api/v10", "ws://127.0.0.1:20001/gateway", false},
		{"http://127.0.0.1:20001", "", "", "", true},
		{"http://192.0.2.7:20001", "/tmp/mail", "", "", true},
		{"https://discord.example", "/tmp/mail", "", "", true},
		{"http://127.0.0.1:1@discord.example", "/tmp/mail", "", "", true},
	} {
		api, gateway, err := TestAddress(func(string) string { return tc.value }, tc.sink)
		if api != tc.api || gateway != tc.gateway || (err != nil) != tc.refused {
			t.Errorf("%q with sink %q: %q %q %v", tc.value, tc.sink, api, gateway, err)
		}
	}
}
