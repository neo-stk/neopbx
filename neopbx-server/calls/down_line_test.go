//go:build calls

package calls_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// The provider of a line is away as Asterisk checks it, and Asterisk refuses calls
// over the line until its next check, here ten minutes later. The server has it
// checked again, so the line works about half a minute after its provider is back at the latest.
func TestALineWorksSoonAfterItsProviderIsBack(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "down-line", func(setup *calls.Setup) {
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
					tr.QualifySeconds = 600
				}
			}
			return configure(p, cfg)
		}
	})
	s.start()
	ctx := s.sys.Context()
	waitContact(ctx, t, s.sys, calls.TrunkAddress, "Avail")
	back := providerAway(ctx, t, s.sys)
	_, err := s.sys.Asterisk.CLI(ctx, "pjsip qualify "+astconf.TrunkEndpoint(calls.TrunkAddress))
	must(t, err)
	waitContact(ctx, t, s.sys, calls.TrunkAddress, "Unavail")
	time.Sleep(10 * time.Second)
	began := time.Now()
	back()
	waitContact(ctx, t, s.sys, calls.TrunkAddress, "Avail")
	t.Logf("the line is back %.1f s after its provider", time.Since(began).Seconds())
	s.outside("once the provider is back")
}
