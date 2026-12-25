package astconf

import (
	"strings"
	"testing"
)

// A phone on TCP or TLS gets a short registration, since Asterisk forgets it at a
// restart; one on UDP the time it asks for (#3077).
func TestPhonesOnAConnectionGetAShortRegistration(t *testing.T) {
	for transport, want := range map[Transport]bool{TransportUDP: false, TransportTCP: true, TransportTLS: true} {
		files := renderSample(t, func(c *Config) {
			for i := range c.Devices {
				if c.Devices[i].ID == "d1a2" {
					c.Devices[i].Transport = transport
				}
			}
		})
		_, aor, _ := strings.Cut(string(files[FilePJSIPDevices]), "[dev-d1a2]\ntype = aor\n")
		aor, _, _ = strings.Cut(aor, "\n[")
		if got := strings.Contains(aor, "maximum_expiration = 90\n"); aor == "" || got != want {
			t.Errorf("%s: a limit of 90 seconds: %v, want %v\n%s", transport, got, want, aor)
		}
	}
}
