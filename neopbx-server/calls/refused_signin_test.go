//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A line whose password the provider refuses (401 after the password)
// shows as rejected and is signed in again after five minutes, not every
// minute (#922): some providers block an address after a few refusals.
// Asterisk keeps the next try scheduled, so the line comes back by itself
// once the provider takes the password.
func TestARefusedSignInIsTriedAgainAfterFiveMinutes(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: outsideUsers(), Carrier: &carriersim.Options{}})
	ctx := p.WaitRegistered()
	if _, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if cfg.Trunks[i].ID == calls.TrunkRegistration {
				cfg.Trunks[i].Password = "test-only-wrong-password"
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	reg := astconf.TrunkEndpoint(calls.TrunkRegistration)
	// The reload keeps the old sign-in until it runs out: sign in now.
	if _, err := p.Asterisk.CLI(ctx, "pjsip send register "+reg); err != nil {
		t.Fatal(err)
	}
	r := waitRegistration(t, p, reg, "Rejected")
	// Asterisk counts down from the interval; a few seconds may have
	// passed since the refusal.
	if r.Next < 240 || r.Next > 300 {
		t.Fatalf("the refused line is tried again in %d s, want five minutes", r.Next)
	}
	t.Logf("refused, next try in %d s", r.Next)

	if _, err := p.Reconfigure(context.Background(), func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if cfg.Trunks[i].ID == calls.TrunkRegistration {
				cfg.Trunks[i].Password = p.Carrier.RegistrationPassword()
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Asterisk.CLI(context.Background(), "pjsip send register "+reg); err != nil {
		t.Fatal(err)
	}
	waitRegistration(t, p, reg, "Registered")
}

// waitRegistration waits up to 30 seconds until Asterisk shows the
// registration in the status.
func waitRegistration(t *testing.T, p *calls.PBX, reg, status string) pbx.RegistrationLine {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		out, err := p.Asterisk.CLI(ctx, "pjsip show registrations")
		if err != nil {
			t.Fatalf("not %s within 30 s: %v", status, err)
		}
		if r := pbx.ParseRegistrationLines(out)[reg]; r.Status == status {
			return r
		}
		select {
		case <-ctx.Done():
			t.Fatalf("not %s within 30 s:\n%s", status, out)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
