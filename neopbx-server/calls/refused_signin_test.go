//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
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

// A line the provider refuses for a while (it answers 401 to the right
// password, as during maintenance) comes back by itself once the provider
// takes the password again, with nothing changed on the server's side
// (#922). The wait after a refusal is shortened to 10 s in Asterisk's copy
// of the files; the test above checks the rendered five minutes.
func TestARefusedLineComesBackByItselfOnceTheProviderTakesItAgain(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: outsideUsers(), Carrier: &carriersim.Options{}})
	p.WaitRegistered()
	// The test's own: it waits through refusals
	const wait = 10
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute+3*wait*time.Second)
	defer cancel()
	reg := astconf.TrunkEndpoint(calls.TrunkRegistration)
	rewrite(ctx, t, p.Asterisk, astconf.FilePJSIPTrunks, "fatal_retry_interval = 300\n", fmt.Sprintf("fatal_retry_interval = %d\n", wait))
	// A changed registration signs in anew
	waitRegistration(t, p, reg, "Registered")

	setProviderPassword := func(from, to string) {
		t.Helper()
		rewrite(ctx, t, p.Carrier.Asterisk(), "pjsip.conf", "password = "+from+"\n", "password = "+to+"\n")
	}
	// The provider refuses the server's password for a while
	setProviderPassword(p.Carrier.RegistrationPassword(), "test-only-refused-for-now")
	if _, err := p.Asterisk.CLI(ctx, "pjsip send register "+reg); err != nil {
		t.Fatal(err)
	}
	r := waitRegistration(t, p, reg, "Rejected")
	if r.Next > wait {
		t.Fatalf("the refused line is tried again in %d s, want the shortened %d s", r.Next, wait)
	}
	// One more refusal: Asterisk keeps trying, it does not give up
	time.Sleep(time.Duration(r.Next+3) * time.Second)
	if r := waitRegistration(t, p, reg, "Rejected"); r.Next <= 0 {
		t.Fatal("Asterisk stopped trying the refused line")
	}
	// The provider takes the password again: nothing changes here
	setProviderPassword("test-only-refused-for-now", p.Carrier.RegistrationPassword())
	waitRegistrationWithin(t, p, reg, "Registered", wait*time.Second+30*time.Second)
}

// rewrite replaces old with new in a PJSIP file of an Asterisk and
// reloads res_pjsip.so.
func rewrite(ctx context.Context, t *testing.T, a *sandbox.Asterisk, file, old, new string) {
	t.Helper()
	text, err := a.ReadFile(ctx, sandbox.ConfigDir+"/"+file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, old) {
		t.Fatalf("%s has no %q", file, old)
	}
	text = strings.ReplaceAll(text, old, new)
	if err := a.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: map[string][]byte{file: []byte(text)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CLI(ctx, "module reload res_pjsip.so"); err != nil {
		t.Fatal(err)
	}
}

// waitRegistration waits up to 30 seconds until Asterisk shows the
// registration in the status.
func waitRegistration(t *testing.T, p *calls.PBX, reg, status string) pbx.RegistrationLine {
	t.Helper()
	return waitRegistrationWithin(t, p, reg, status, 30*time.Second)
}

// waitRegistrationWithin waits up to d until Asterisk shows the
// registration in the status.
func waitRegistrationWithin(t *testing.T, p *calls.PBX, reg, status string, d time.Duration) pbx.RegistrationLine {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		out, err := p.Asterisk.CLI(ctx, "pjsip show registrations")
		if err != nil {
			t.Fatalf("not %s within %s: %v", status, d, err)
		}
		if r := pbx.ParseRegistrationLines(out)[reg]; r.Status == status {
			return r
		}
		select {
		case <-ctx.Done():
			t.Fatalf("not %s within %s:\n%s", status, d, out)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
