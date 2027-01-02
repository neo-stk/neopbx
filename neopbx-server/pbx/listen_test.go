package pbx

import (
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
)

// NEOPBX_SIP_BIND puts every SIP listener and the audio on one address
// and leaves the IPv6 transports out (#278); NEOPBX_SIP_TLS_CIPHERS
// reaches the TLS transport (#300).
func TestSIPListensOnTheBindAddress(t *testing.T) {
	load := func(env map[string]string) (*config.Config, error) {
		env["NEOPBX_DATA_DIR"] = "/srv/neopbx"
		return config.Load(func(k string) string { return env[k] }, nil)
	}
	cfg, err := load(map[string]string{"NEOPBX_SIP_BIND": "192.0.2.20", "NEOPBX_SIP_IPV6": "on", "NEOPBX_SIP_TLS_CIPHERS": "ECDHE-RSA-AES128-SHA256"})
	if err != nil {
		t.Fatal(err)
	}
	s := SystemConfig(cfg, "test-only-ari-password-0123456789", Modules()).System
	if s.UDP.Address != "192.0.2.20" || s.TCP.Address != "192.0.2.20" || s.TLS.Address != "192.0.2.20" || s.MediaAddress != "192.0.2.20" ||
		s.IPv6Address != "" || s.TLSCiphers != "ECDHE-RSA-AES128-SHA256" {
		t.Fatalf("system %+v", s)
	}
	cfg, err = load(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if s := SystemConfig(cfg, "test-only-ari-password-0123456789", Modules()).System; s.UDP.Address != "0.0.0.0" || s.MediaAddress != "" {
		t.Fatalf("without the setting: %+v", s)
	}
	for _, bad := range []string{"pbx.example.com", "0.0.0.0", "fe80::1%eth0"} {
		if _, err := load(map[string]string{"NEOPBX_SIP_BIND": bad}); err == nil || !strings.Contains(err.Error(), "NEOPBX_SIP_BIND") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
