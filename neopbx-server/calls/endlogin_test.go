//go:build calls

package calls_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

func requireLoginStep(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("phone call step failed (%T)", err)
	}
}

func TestAPhoneWhoseLoginEndedStopsRinging(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), OmitFailureLogs: true})
	ctx := p.Context()
	a1, b1 := p.Phone("a1"), p.Phone("b1")
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		for i := range c.Devices {
			if c.Devices[i].ID == "b1" {
				c.Devices[i].Password = "test-only-new-password-0123456789"
				c.Devices[i].PauseRegistration = true
			}
		}
	}); err != nil {
		t.Fatal("could not pause registration")
	}

	// The old registration still rings: what #1382 is about
	out, err := a1.Dial(ctx, "202")
	requireLoginStep(t, err)
	ring, err := b1.WaitCall(ctx)
	requireLoginStep(t, err)
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, nil)
	n, err := svc.DropContacts(ctx, []string{astconf.DeviceEndpoint("b1")})
	requireLoginStep(t, err)
	if n == 0 {
		t.Fatal("no contact removed")
	}
	requireLoginStep(t, ring.Answer(ctx))
	requireLoginStep(t, out.HearsOnly(ctx, b1.Tone()))
	requireLoginStep(t, ring.HearsOnly(ctx, a1.Tone()))
	requireLoginStep(t, out.Hangup(ctx))
	requireLoginStep(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	requireLoginStep(t, err)
	out, err = a1.Dial(ctx, "202")
	requireLoginStep(t, err)
	code, err := out.WaitFailed(ctx)
	requireLoginStep(t, err)
	if code != 480 {
		t.Errorf("alice got %d, want 480", code)
	}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := b1.WaitCall(short); err == nil {
		t.Error("the phone with the old password rings")
	}
	p.AssertIdle(ctx)
}

// TestCallsOnAnEndedLoginGoOnAndThePhoneComesBack (#1382): deleting the
// contacts of a device whose login ended touches no call. A call that
// rings on the old registration at that moment can still be answered,
// with audio both ways, and a call that is up goes on until hung up. A
// phone that took its new file, with the new password, registers again
// and rings.
func TestCallsOnAnEndedLoginGoOnAndThePhoneComesBack(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), OmitFailureLogs: true})
	ctx := p.Context()
	a1, b1 := p.Phone("a1"), p.Phone("b1")
	const newPassword = "test-only-new-password-0123456789"
	setPaused := func(paused bool) {
		t.Helper()
		_, err := p.Reconfigure(ctx, func(config *astconf.Config) {
			for index := range config.Devices {
				if config.Devices[index].ID == "b1" {
					config.Devices[index].Password = newPassword
					config.Devices[index].PauseRegistration = paused
				}
			}
		})
		if err != nil {
			t.Fatal("could not change registration setting")
		}
	}
	setPaused(true)
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, nil)
	endpoints := []string{astconf.DeviceEndpoint("b1")}
	b1new := p.Farm.Phone(endpoints[0], phonefarm.Password(newPassword))
	if b1new.Register(ctx) == nil || b1.Register(ctx) == nil {
		t.Fatal("registration accepted during retirement")
	}

	// Up on the old registration when the contacts go
	out, err := a1.Dial(ctx, "202")
	requireLoginStep(t, err)
	in, err := b1.WaitCall(ctx)
	requireLoginStep(t, err)
	requireLoginStep(t, in.Answer(ctx))
	requireLoginStep(t, out.HearsOnly(ctx, b1.Tone()))
	if removed, err := svc.DropContacts(ctx, endpoints); err != nil || removed != 1 {
		t.Fatal("expected one contact removed during the call")
	}
	setPaused(false)
	requireLoginStep(t, out.HearsOnly(ctx, b1.Tone()))
	requireLoginStep(t, in.HearsOnly(ctx, a1.Tone()))
	requireLoginStep(t, in.Hangup(ctx))
	requireLoginStep(t, out.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	requireLoginStep(t, err)

	// The phone registers again with the old password, as one that did not
	// fetch yet would: refused, so it has no contact again
	if err := b1.Register(ctx); err == nil {
		t.Fatal("the old password registers again")
	}

	if b1new.Register(ctx) != nil {
		t.Fatal("replacement registration refused")
	}
	out, err = a1.Dial(ctx, "202")
	requireLoginStep(t, err)
	ring, err := b1new.WaitCall(ctx)
	requireLoginStep(t, err)
	if removed, err := svc.DropContacts(ctx, endpoints); err == nil || removed != 0 {
		t.Fatal("late cleanup was not refused")
	}
	requireLoginStep(t, ring.Answer(ctx))
	requireLoginStep(t, out.HearsOnly(ctx, b1new.Tone()))
	requireLoginStep(t, ring.HearsOnly(ctx, a1.Tone()))
	requireLoginStep(t, out.Hangup(ctx))
	requireLoginStep(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c2")
	requireLoginStep(t, err)

	out, err = a1.Dial(ctx, "202")
	requireLoginStep(t, err)
	ring, err = b1new.WaitCall(ctx)
	requireLoginStep(t, err)
	requireLoginStep(t, out.Hangup(ctx))
	requireLoginStep(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c3")
	requireLoginStep(t, err)
	p.AssertIdle(ctx)
}

func TestADeletedDeviceDoesNotRing(t *testing.T) {
	t.Parallel()
	system := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), OmitFailureLogs: true})
	ctx := system.Context()
	_, err := system.Reconfigure(ctx, func(config *astconf.Config) {
		config.Devices = slices.DeleteFunc(config.Devices, func(device astconf.Device) bool { return device.ID == "b1" })
		config.Hints = slices.DeleteFunc(config.Hints, func(hint astconf.Hint) bool { return hint.Extension == "202" })
	})
	if err != nil {
		t.Fatal("device removal failed")
	}
	call, err := system.Phone("a1").Dial(ctx, "202")
	requireLoginStep(t, err)
	short, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if code, err := call.WaitFailed(short); err != nil || code != 480 {
		t.Fatalf("call to removed device: got %d, want 480", code)
	}
	if _, err := system.Phone("b1").WaitCall(short); err == nil {
		t.Error("deleted device rang")
	}
	system.AssertIdle(ctx)
}

type rotatingLogin struct {
	config astconf.Config
	phase  atomic.Int32
}

func (source *rotatingLogin) Model(context.Context) (pbx.Model, error) {
	model := pbx.Model{Asterisk: source.config}
	phase := source.phase.Load()
	if phase == 0 {
		return model, nil
	}
	model.Asterisk.Devices = slices.Clone(source.config.Devices)
	for index := range model.Asterisk.Devices {
		device := &model.Asterisk.Devices[index]
		if device.ID == "b1" {
			device.Password += "-replacement"
			device.PauseRegistration = phase == 1
		}
	}
	if phase < 3 {
		model.LoginChanges = []pbx.LoginChange{{DeviceID: "b1", Generation: 1, Phase: []string{"", "retire", "publish"}[phase]}}
		model.AdvanceLogins = func(context.Context, []pbx.LoginChange) error {
			source.phase.Add(1)
			return nil
		}
	}
	return model, nil
}

type interruptedDelete struct {
	cliControl
	interrupted atomic.Bool
}

func (control *interruptedDelete) Command(ctx context.Context, command string) (string, error) {
	answer, err := control.cliControl.Command(ctx, command)
	if err == nil && strings.HasPrefix(command, "database del registrar/contact ") && !control.interrupted.Swap(true) {
		return "", errors.New("reply interrupted")
	}
	return answer, err
}

func TestLoginRetryRecoversWithoutAnotherApply(t *testing.T) {
	t.Parallel()
	system := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), OmitFailureLogs: true, NoEngine: true, PhoneTimeout: 45 * time.Second})
	ctx := system.Context()
	dir := t.TempDir()
	files, err := astconf.Render(system.Config)
	requireLoginStep(t, err)
	_, err = astconf.Apply(ctx, dir, files, nil, astconf.Options{})
	requireLoginStep(t, err)
	client, err := ari.New(ari.Config{URL: "http://" + net.JoinHostPort(system.Asterisk.IP, "8088") + "/ari", Username: astconf.ARIUser, Password: system.Config.System.ARIPassword})
	requireLoginStep(t, err)
	control := &interruptedDelete{cliControl: cliControl{dir: dir, ast: system.Asterisk}}
	source := &rotatingLogin{config: system.Config}
	service, err := pbx.New(pbx.Options{Source: source, ConfigDir: dir, Link: syncLink{Client: client, dir: dir, ast: system.Asterisk}, Control: control, Directory: system.Directory})
	requireLoginStep(t, err)
	service.Start(ctx)
	defer service.Stop()
	for !service.Connected() {
		select {
		case <-ctx.Done():
			t.Fatal("engine did not connect")
		case <-time.After(20 * time.Millisecond):
		}
	}
	_, err = service.Apply(ctx)
	requireLoginStep(t, err)
	source.phase.Store(1)
	if _, err := service.Apply(ctx); err == nil || !control.interrupted.Load() || service.Status(ctx).Config.LoginPending != 1 {
		t.Fatal("an interrupted delete must remain pending")
	}
	caller := system.Phone("a1")
	call, err := caller.Dial(ctx, "202")
	requireLoginStep(t, err)
	if code, err := call.WaitFailed(ctx); err != nil || code != 480 {
		t.Fatalf("call during the change: got %d, want 480", code)
	}
	replacement := system.Farm.Phone(astconf.DeviceEndpoint("b1"), phonefarm.Password(system.DevicePassword("b1")+"-replacement"))
	for replacement.Register(ctx) != nil {
		select {
		case <-ctx.Done():
			t.Fatal("replacement could not register on retry")
		case <-time.After(250 * time.Millisecond):
		}
	}
	call, err = caller.Dial(ctx, "202")
	requireLoginStep(t, err)
	ring, err := replacement.WaitCall(ctx)
	requireLoginStep(t, err)
	requireLoginStep(t, call.Hangup(ctx))
	requireLoginStep(t, ring.WaitEnded(ctx))
	for source.phase.Load() != 3 || service.Status(ctx).Config.LoginPending != 0 {
		select {
		case <-ctx.Done():
			t.Fatal("replacement did not finish automatically")
		case <-time.After(20 * time.Millisecond):
		}
	}
	system.AssertIdle(ctx)
}
