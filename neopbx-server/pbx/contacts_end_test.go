package pbx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

func TestContactKeysPicksTheEndpointsOwn(t *testing.T) {
	endpoint := astconf.DeviceEndpoint("17")
	key := endpoint + ";@abc"
	listing := "/registrar/contact/" + key + ": {}\n/registrar/contact/" + endpoint + "0;@def: {}\n2 results found.\n"
	got, err := contactKeys(listing, []string{endpoint})
	if err != nil || !slices.Equal(got, []string{key}) {
		t.Fatal("expected exactly the requested contact")
	}
	for _, partial := range []string{"", "unavailable", strings.Split(listing, "2 results")[0], "1 result found.", "not a contact\n1 result found.", listing + "error"} {
		if _, err := contactKeys(partial, []string{endpoint}); !errors.Is(err, errListing) {
			t.Fatal("accepted an incomplete listing")
		}
	}
	if _, err := contactKeys("0 results found.\n", nil); err != nil {
		t.Error("refused a complete empty listing")
	}
}

type loginController struct {
	*harness
	deletes       atomic.Int32
	failedDelete  atomic.Bool
	failedPublish atomic.Bool
	partial       atomic.Bool
	registered    bool
}

func newLoginController(t *testing.T) *loginController {
	controller := &loginController{harness: newHarness(t), registered: true}
	controller.src.edit(func(model *Model) { _ = (part{}).Fill(t.Context(), model) })
	controller.control.reply = controller.command
	controller.start()
	controller.connect(time.Now())
	return controller
}

func (controller *loginController) command(command string) string {
	endpoint := astconf.DeviceEndpoint("bob1")
	key := endpoint + ";@abc"
	switch command {
	case "pjsip show aor " + endpoint:
		config, err := os.ReadFile(filepath.Join(controller.dir, astconf.FilePJSIPDevices))
		if err != nil {
			return ""
		}
		if strings.Contains(string(config), "max_contacts = 0") {
			return "max_contacts : 0\n"
		}
		controller.registered = true
		return "max_contacts : 1\n"
	case "database show registrar/contact":
		if controller.partial.Load() {
			return "/registrar/contact/" + key + ": {}\n"
		}
		if controller.registered {
			return "/registrar/contact/" + key + ": {}\n1 result found.\n"
		}
		return "0 results found.\n"
	case "database del registrar/contact " + key:
		controller.deletes.Add(1)
		if controller.failedDelete.Swap(false) {
			return "unconfirmed " + key
		}
		controller.registered = false
		return "Database entry removed.\n"
	}
	return ""
}

func (controller *loginController) rotate(model *Model) {
	model.Asterisk.Devices[1].Password += "-changed"
	model.Asterisk.Devices[1].PauseRegistration = true
	model.LoginChanges = []LoginChange{{DeviceID: "bob1", Generation: 1, Phase: "retire"}}
	model.AdvanceLogins = func(ctx context.Context, changes []LoginChange) error {
		if changes[0].Phase == "publish" && controller.failedPublish.Swap(false) {
			return errors.New("commit failed")
		}
		controller.src.edit(func(current *Model) {
			current.Asterisk.Devices[1].PauseRegistration = false
			current.LoginChanges = nil
			if changes[0].Phase == "retire" {
				current.LoginChanges = []LoginChange{{DeviceID: "bob1", Generation: 1, Phase: "publish"}}
			}
		})
		return nil
	}
}

func (controller *loginController) check(pending int, deletes int32) {
	controller.t.Helper()
	if count := controller.status().Config.LoginPending; count != pending || controller.deletes.Load() != deletes {
		controller.t.Fatalf("pending %d, deletes %d; want %d and %d", count, controller.deletes.Load(), pending, deletes)
	}
}

func (controller *loginController) retry(delay time.Duration) {
	controller.t.Helper()
	before := controller.svc.applies.Load()
	controller.clk.Advance(delay)
	controller.waitApplies(before + 1)
}

func TestEndedLoginsLoseTheirContactsAfterTheReload(t *testing.T) {
	controller := newLoginController(t)
	controller.link.mu.Lock()
	controller.link.reloadErr["res_pjsip.so"] = errors.New("reload refused")
	controller.link.mu.Unlock()
	controller.change(controller.rotate)
	controller.check(1, 0)
	controller.link.mu.Lock()
	delete(controller.link.reloadErr, "res_pjsip.so")
	controller.link.mu.Unlock()
	controller.retry(time.Second)
	controller.check(0, 1)
}

func TestLoginIsCheckedAgainAtReload(t *testing.T) {
	controller := newLoginController(t)
	before := len(controller.link.Reloads())
	original := controller.file(astconf.FilePJSIPDevices)
	controller.src.edit(func(model *Model) {
		controller.rotate(model)
		model.Asterisk.Devices[1].PauseRegistration = false
		model.LoginChanges[0].Phase = "publish"
		model.PublicationsCurrent = func(context.Context, []LoginChange) bool {
			contents, err := os.ReadFile(filepath.Join(controller.dir, astconf.FilePJSIPDevices))
			return err == nil && string(contents) == original
		}
	})
	if _, err := controller.svc.Apply(t.Context()); err == nil {
		t.Fatal("an obsolete publication succeeded")
	}
	if original == controller.file(astconf.FilePJSIPDevices) || slices.Contains(controller.link.Reloads()[before:], "res_pjsip.so") {
		t.Fatal("expected the new file to be written but not reloaded")
	}
	controller.check(1, 0)
}

func TestLoginChangeWaitsForControlAndReconnect(t *testing.T) {
	controller := newLoginController(t)
	controller.control.mu.Lock()
	controller.control.down = true
	controller.control.mu.Unlock()
	controller.src.edit(controller.rotate)
	if _, err := controller.svc.Apply(t.Context()); err == nil {
		t.Fatal("apply reported success without control")
	}
	controller.check(1, 0)
	controller.src.edit(func(model *Model) { model.Asterisk.System.RTPPortEnd = 11002 })
	if _, err := controller.svc.Apply(t.Context()); err == nil {
		t.Fatal("an unrelated change cleared the pending login")
	}
	if !strings.Contains(controller.file(astconf.FileRTP), "rtpend = 11002") {
		t.Error("the pending login held back the port change")
	}
	controller.check(1, 0)
	controller.control.mu.Lock()
	controller.control.down = false
	controller.control.mu.Unlock()
	controller.partial.Store(true)
	controller.retry(2 * time.Second)
	controller.check(1, 0)
	if !strings.Contains(controller.file(astconf.FilePJSIPDevices), "max_contacts = 0") {
		t.Error("registration reopened without a complete listing")
	}
	controller.partial.Store(false)
	controller.connect(time.Now())
	controller.check(0, 1)
}

func TestLoginCleanupRetriesOnlyBeforePublication(t *testing.T) {
	controller := newLoginController(t)
	controller.failedDelete.Store(true)
	controller.failedPublish.Store(true)
	controller.change(controller.rotate)
	controller.check(1, 1)
	if controller.status().Config.LastError != nil {
		t.Error("a failed delete was reported as a configuration failure")
	}
	controller.retry(time.Second)
	controller.check(1, 2)
	controller.retry(2 * time.Second)
	controller.check(0, 2)
	controller.change(func(model *Model) {})
	controller.check(0, 2)
}

func TestLoginRecoveryBeforeTheFirstConnect(t *testing.T) {
	for _, missing := range []string{"source", "control"} {
		t.Run(missing, func(t *testing.T) {
			controller := &loginController{harness: newHarness(t), registered: true}
			controller.src.edit(func(model *Model) {
				_ = (part{}).Fill(t.Context(), model)
				controller.rotate(model)
			})
			controller.control.reply = controller.command
			if missing == "source" {
				controller.src.err = errors.New("source unavailable")
			} else {
				controller.control.down = true
			}
			controller.start()
			controller.src.mu.Lock()
			controller.src.err = nil
			controller.src.mu.Unlock()
			controller.control.mu.Lock()
			controller.control.down = false
			controller.control.mu.Unlock()
			controller.retry(time.Second)
			controller.check(0, 1)
			if !slices.Contains(controller.control.got(), "module reload res_pjsip.so") {
				t.Error("no reload before registration resumed")
			}
		})
	}
}
