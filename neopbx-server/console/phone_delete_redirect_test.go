package console

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

// failingPhoneDelete fails the first delete of a phone after the vendor's
// redirect service was told, as a database that goes away does.
type failingPhoneDelete struct {
	*dbstore.Store
	failed atomic.Bool
}

func (s *failingPhoneDelete) ChangePhoneInTx(ctx context.Context, tx *store.Tx, ph provisioning.Phone, remove bool) error {
	if remove && s.failed.CompareAndSwap(false, true) {
		return errors.New("the database went away")
	}
	return s.Store.ChangePhoneInTx(ctx, tx, ph, remove)
}

// A phone whose delete fails after its vendor's redirect service let it go
// stays, is written down as not redirected, and the answer says so; the
// redirect is assigned again from the phone's current state, and a later
// delete goes through with no warning (#1675, #1667).
func TestAFailedPhoneDeleteSaysTheRedirectIsGoneAndOffersItAgain(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := provisioning.NewFakeRedirector()
		server := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := server.setup()
		device, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		const mac = "001565aabb02"
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "yealink-t54w", "device_id": device}).want(t, 201, "phone").data()
		path := "/api/phones/" + phone["id"].(string)
		owner.do("POST", path+"/redirect", nil).want(t, 200, "redirect")
		if fake.URL(mac) == "" {
			t.Fatal("the redirect was not set")
		}
		real := server.srv.Phones().Store.(*dbstore.Store)
		server.srv.Phones().Store = &failingPhoneDelete{Store: real}

		reply := owner.do("DELETE", path, nil)
		if reply.status != 409 || reply.code() != "phone_delete_redirect_removed" || strings.Contains(string(reply.raw), "pbx.example") {
			t.Fatalf("the failed delete answered %d %s", reply.status, reply.raw)
		}
		if fake.URL(mac) != "" {
			t.Fatal("the test did not get past the redirect service")
		}
		if got := owner.do("GET", path, nil).want(t, 200, "the phone stays").data(); got["redirect"] != "" {
			t.Errorf("the phone still says it is redirected: %v", got["redirect"])
		}
		entries := auditActions(t, owner, "phone.delete_failed")
		if len(entries) != 1 || strings.Contains(fmt.Sprint(entries[0]), "pbx.example") {
			t.Errorf("the audit entries of the failed delete: %v", entries)
		}

		// Assigned again from the phone as it is now
		owner.do("POST", path+"/redirect", nil).want(t, 200, "assign again")
		if fake.URL(mac) == "" {
			t.Error("the redirect was not assigned again")
		}
		if reply := owner.do("DELETE", path, nil); reply.status != 200 || fake.URL(mac) != "" {
			t.Errorf("the next delete answered %d %s, redirect %q", reply.status, reply.raw, fake.URL(mac))
		}
	})
}

// failingPhoneUpdate fails the next save of a phone once armed.
type failingPhoneUpdate struct {
	*dbstore.Store
	armed atomic.Bool
}

func (s *failingPhoneUpdate) UpdatePhone(ctx context.Context, ph provisioning.Phone) error {
	if s.armed.CompareAndSwap(true, false) {
		return errors.New("the database went away")
	}
	return s.Store.UpdatePhone(ctx, ph)
}

// answeringRedirector answers with err, after it took the phone when took.
type answeringRedirector struct {
	*provisioning.FakeRedirector
	took   bool
	err    error
	leaves bool
}

func (r *answeringRedirector) Assign(ctx context.Context, mac, url string) error {
	_, r.leaves = ctx.Deadline()
	if r.took || r.err == nil {
		if err := r.FakeRedirector.Assign(ctx, mac, url); err != nil {
			return err
		}
	}
	return r.err
}

// A redirect that is refused, cannot be saved or gets no clear answer leaves
// nothing at the vendor's redirect service. One the service refuses leaves
// what is there.
func TestARefusedRedirectLeavesNothingAtTheService(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := &answeringRedirector{FakeRedirector: provisioning.NewFakeRedirector()}
		server := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := server.setup()
		dept := defaultDepartment(t, owner)
		server.addUser(owner, "mia", dept, "manager")
		mia := server.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		device, _ := storeDevice(t, owner, dept, "201")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		phone := func(mac, device string) string {
			t.Helper()
			return "/api/phones/" + owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "yealink-t54w", "device_id": device}).
				want(t, 201, "phone").data()["id"].(string)
		}
		const first, second = "001565aabb02", "001565aabb03"
		path := phone(first, device)
		failing := &failingPhoneUpdate{Store: server.srv.Phones().Store.(*dbstore.Store)}
		server.srv.Phones().Store = failing
		failing.armed.Store(true)
		if reply := owner.do("POST", path+"/redirect", nil); reply.status < 500 || fake.URL(first) != "" {
			t.Errorf("a redirect that is not saved: %d %s, the service has %q", reply.status, reply.raw, fake.URL(first))
		}
		fake.took, fake.err = true, errors.New("no answer")
		owner.deadline = time.Hour
		if reply := owner.do("POST", path+"/redirect", nil); reply.status < 500 || fake.URL(first) != "" {
			t.Errorf("a redirect without an answer: %d %s, the service has %q", reply.status, reply.raw, fake.URL(first))
		}
		owner.deadline = 0
		if fake.leaves {
			t.Error("the service is asked only as long as the browser waits")
		}
		const byHand = "https://other.example/"
		_ = fake.FakeRedirector.Assign(t.Context(), first, byHand)
		fake.took, fake.err = false, &provisioning.RedirectError{Status: 200, Code: "900400"}
		if reply := owner.do("POST", path+"/redirect", nil); reply.status < 500 || fake.URL(first) != byHand {
			t.Errorf("a redirect the service refuses: %d %s, the service has %q", reply.status, reply.raw, fake.URL(first))
		}
		fake.err = nil
		owner.do("POST", path+"/redirect", nil).want(t, 200, "the next try")
		failing.armed.Store(true)
		if reply := owner.do("POST", path+"/redirect", nil); reply.status < 500 || fake.URL(first) == "" {
			t.Errorf("a saved redirect set again: %d %s, the service has %q", reply.status, reply.raw, fake.URL(first))
		}

		other, _ := deviceIn(t, owner, dept, "202")
		path = phone(second, other)
		for i := 0; ; i++ {
			if reply := mia.do("POST", "/api/devices/"+device+"/password/reveal", nil); reply.status == 429 {
				break
			} else if reply.status != 200 || i > siplogins.LoginsPerHour {
				t.Fatalf("Show password %d: %d %s", i, reply.status, reply.raw)
			}
		}
		if reply := mia.do("POST", path+"/redirect", nil); reply.status != 429 || fake.URL(second) != "" {
			t.Errorf("past the limit: %d %s, the service has %q", reply.status, reply.raw, fake.URL(second))
		}
	})
}

// A phone at a redirect service takes a step-up for another MAC address, as
// the redirect itself does. One at no service takes the change as any other.
func TestANewMACOfARedirectedPhoneTakesAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := provisioning.NewFakeRedirector()
		server := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := server.setup()
		device, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		path := "/api/phones/" + owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb02", "model": "yealink-t54w", "device_id": device}).
			want(t, 201, "phone").data()["id"].(string)
		fresh := server.login("olivia", ownerPassword, "192.0.2.62")
		fresh.do("PATCH", path, map[string]any{"mac": "001565aabb03"}).want(t, 200, "a phone at no service")
		owner.do("POST", path+"/redirect", nil).want(t, 200, "redirect")
		if a := fresh.do("PATCH", path, map[string]any{"mac": "001565aabb04"}); a.status != 403 || a.code() != "step_up_required" || fake.URL("001565aabb04") != "" {
			t.Errorf("without a step-up: %d %s, the service has %q", a.status, a.raw, fake.URL("001565aabb04"))
		}
		if got := owner.do("GET", path, nil).want(t, 200, "phone").data(); got["mac"] != "00:15:65:aa:bb:03" || fake.URL("001565aabb03") == "" {
			t.Errorf("the phone changed: %v", got["mac"])
		}
		fresh.stepUp(ownerPassword)
		fresh.do("PATCH", path, map[string]any{"mac": "001565aabb04"}).want(t, 200, "after a step-up")
		if fake.URL("001565aabb04") == "" || fake.URL("001565aabb03") != "" {
			t.Error("the service did not follow the phone")
		}
	})
}

// A redirected phone replaced by another one and given to somebody else in one
// change puts one login on it, which counts once; a refused change counts
// nothing.
func TestAReplacedPhoneWithAnotherDeviceCountsOneLogin(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := provisioning.NewFakeRedirector()
		server := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := server.setup()
		dept := defaultDepartment(t, owner)
		server.addUser(owner, "mia", dept, "manager")
		mia := server.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		first, _ := storeDevice(t, owner, dept, "201")
		second, _ := deviceIn(t, owner, dept, "202")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		path := "/api/phones/" + owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb02", "model": "yealink-t54w", "device_id": first}).
			want(t, 201, "phone").data()["id"].(string)
		owner.do("POST", path+"/redirect", nil).want(t, 200, "redirect")
		reveal := func() answer { return mia.do("POST", "/api/devices/"+first+"/password/reveal", nil) }
		for range siplogins.LoginsPerHour - 1 {
			reveal().want(t, 200, "Show password")
		}
		change := map[string]any{"mac": "001565aabb03", "device_id": second}
		mia.do("PATCH", path, map[string]any{"mac": "001565aabb03", "device_id": second, "model": "no-such-model"}).want(t, 400, "a refused change")
		mia.do("PATCH", path, change).want(t, 200, "the last login of the hour")
		if fake.URL("001565aabb03") == "" || fake.URL("001565aabb02") != "" {
			t.Error("the service did not follow the phone")
		}
		if a := reveal(); a.status != 429 {
			t.Errorf("one more login: %d %s", a.status, a.raw)
		}
	})
}
