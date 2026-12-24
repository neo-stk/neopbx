//go:build calls

package calls_test

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// With the engine down, an emergency call on a line whose provider reads
// the caller ID from P-Preferred-Identity carries the emergency caller ID
// there, as the engine sends it (P42a (4)).
func TestFailsafeEmergencyCallOnAPPILineCarriesTheCallerIDInPPI(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions:        failsafeUsers(),
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: serverEmergencyCallerID,
		NoEngine:          true,
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkAddress {
					cfg.Trunks[i].SendPAI, cfg.Trunks[i].SendPPI = false, true
				}
			}
			return nil
		},
	})
	ctx := pbx.Context()
	out, err := pbx.Phone("b1").Dial(ctx, "110")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() && r.Answered() })
	must(t, err)
	if rec.Trunk != carriersim.Address || !strings.Contains(rec.PPI, serverEmergencyCallerID) || rec.PAI != "" {
		t.Errorf("record %+v, want the emergency caller ID %s in P-Preferred-Identity on the address-based trunk", rec, serverEmergencyCallerID)
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
