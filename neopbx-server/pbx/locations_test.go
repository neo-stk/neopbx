package pbx

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// A line that sends locations gets its endpoint for them only on an Asterisk
// that can send one, and the modules for it load before res_pjsip.so reads the
// lines again (#2696).
func TestLocationsFollowTheRunningAsterisk(t *testing.T) {
	for _, c := range []struct {
		level string
		want  bool
	}{{"13", false}, {"14", true}} {
		h := newHarness(t)
		h.control.reply = func(command string) string {
			switch {
			case command == "core show version":
				return "Asterisk 24.0.0 built by neopbx level " + c.level + " 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n"
			case command == listTransports:
				return transportsUDPTCP
			case strings.HasPrefix(command, "module load "):
				if slices.Contains(h.link.Reloads(), "res_pjsip.so") {
					t.Errorf("%q after the reload of res_pjsip.so", command)
				}
				return "Loaded " + strings.TrimPrefix(command, "module load ") + "\n"
			}
			return ""
		}
		h.src.fill = func(_ context.Context, m *Model) {
			m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "192.0.2.7",
				Transport: astconf.TransportTCP, Codecs: []string{"ulaw"}, SendsLocation: true})
		}
		h.start()
		h.connect(time.Now())
		h.svc.mu.Lock()
		applied := h.svc.st.applied
		h.svc.mu.Unlock()
		if got := slices.Contains(astconf.RenderedEndpoints(applied), "trk-7-loc"); got != c.want {
			t.Errorf("level %s: an endpoint for locations %v, want %v", c.level, got, c.want)
		}
		if got := slices.Contains(h.control.got(), "module load res_pjsip_geolocation.so"); got != c.want {
			t.Errorf("level %s: the modules loaded %v, want %v: %q", c.level, got, c.want, h.control.got())
		}
	}
}
