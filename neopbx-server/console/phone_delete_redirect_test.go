package console

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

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

// A redirect that is refused or cannot be saved leaves nothing at the
// vendor's redirect service.
func TestARefusedRedirectLeavesNothingAtTheService(t *testing.T) {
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
