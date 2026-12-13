package siplogins

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
)

func ask(p *authn.Principal) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/devices/7/password/reveal", nil)
	return r.WithContext(authn.WithPrincipal(r.Context(), p))
}

// TestSignInAsCountsAgainstTheAdmin (P91): during "sign in as" the logins
// count against the admin who acts, not the account being viewed. An
// admin past the limit is refused while viewing mia, and mia's own limit is
// untouched by what the admin asked for as her.
func TestSignInAsCountsAgainstTheAdmin(t *testing.T) {
	l := New()
	olivia, mia := authn.Account{ID: 1, Username: "olivia"}, authn.Account{ID: 2, Username: "mia"}
	viewing := &authn.Principal{Account: mia, Impersonator: &olivia}
	for i := 0; i < LoginsPerHour-1; i++ {
		if !l.Logins(httptest.NewRecorder(), ask(&authn.Principal{Account: olivia}), ShowPassword, 1) {
			t.Fatalf("olivia's login %d was refused", i+1)
		}
	}
	if !l.Logins(httptest.NewRecorder(), ask(viewing), ShowPassword, 1) {
		t.Fatal("olivia's last login while viewing mia was refused")
	}
	w := httptest.NewRecorder()
	if l.Logins(w, ask(viewing), ShowPassword, 1) || w.Code != http.StatusTooManyRequests {
		t.Errorf("olivia past her limit while viewing mia: %d", w.Code)
	}
	for i := 0; i < LoginsPerHour; i++ {
		if !l.Logins(httptest.NewRecorder(), ask(&authn.Principal{Account: mia}), ShowPassword, 1) {
			t.Fatalf("mia's own login %d after olivia viewed her was refused", i+1)
		}
	}
}

// TestAPhoneCountsItsDevicesOnceAnHour (P98): a phone's URL or window
// counts once per device its file can hold, a second look at the same
// devices in the hour is free, a device the phone gained since counts, a
// phone with more devices than are left is refused without using any, and
// the refusal says when the person can go on.
func TestAPhoneCountsItsDevicesOnceAnHour(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	l := New()
	l.Now = func() time.Time { return now }
	anna := &authn.Principal{Account: authn.Account{ID: 5}}
	base := []string{"1", "2", "3", "4", "5", "6"}
	if ok, n := l.Phone(httptest.NewRecorder(), ask(anna), PhoneURL, base); !ok || n != 6 {
		t.Fatalf("a base with six devices: %v %d", ok, n)
	}
	if ok, n := l.Phone(httptest.NewRecorder(), ask(anna), PhoneWindow, base); !ok || n != 0 {
		t.Errorf("the same base again in the hour: %v %d", ok, n)
	}
	// Another device on the phone (someone else changed it) counts
	if ok, n := l.Phone(httptest.NewRecorder(), ask(anna), PhoneURL, []string{"1", "2", "3", "4", "5", "7"}); !ok || n != 1 {
		t.Errorf("the base with another device: %v %d", ok, n)
	}
	for i := 0; i < LoginsPerHour-7-2; i++ {
		l.Logins(httptest.NewRecorder(), ask(anna), ShowPassword, 1)
	}
	now = now.Add(20 * time.Minute)
	w := httptest.NewRecorder()
	if ok, _ := l.Phone(w, ask(anna), PhoneURL, []string{"8", "9", "10"}); ok || w.Code != http.StatusTooManyRequests {
		t.Fatalf("three devices with two left: %d", w.Code)
	}
	if got, _ := strconv.Atoi(w.Header().Get("Retry-After")); got != 40*60 {
		t.Errorf("Retry-After %q, want the 40 minutes left of the hour", w.Header().Get("Retry-After"))
	}
	if ok, n := l.Phone(httptest.NewRecorder(), ask(anna), PhoneURL, []string{"11", "12"}); !ok || n != 2 {
		t.Errorf("a refusal used up logins: %v %d", ok, n)
	}
	now = now.Add(40 * time.Minute)
	if ok, n := l.Phone(httptest.NewRecorder(), ask(anna), PhoneURL, base); !ok || n != 6 {
		t.Errorf("the base in the next hour: %v %d", ok, n)
	}
}

// TestDevicesHaveTheirOwnLimit (P98): adding devices does not use the
// logins, and stops at DevicesPerHour.
func TestDevicesHaveTheirOwnLimit(t *testing.T) {
	l := New()
	ben := &authn.Principal{Account: authn.Account{ID: 9}}
	for i := 0; i < DevicesPerHour; i++ {
		if _, ok := l.Device(httptest.NewRecorder(), ask(ben)); !ok {
			t.Fatalf("device %d was refused", i+1)
		}
	}
	w := httptest.NewRecorder()
	if _, ok := l.Device(w, ask(ben)); ok || w.Code != http.StatusTooManyRequests {
		t.Errorf("one device too many: %d", w.Code)
	}
	if !l.Logins(httptest.NewRecorder(), ask(ben), ShowPassword, LoginsPerHour) {
		t.Error("the devices used up the logins")
	}
}

func TestRolloutCreditEndsWithTheOriginalDeviceWindow(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	limits := New()
	limits.Now = func() time.Time { return now }
	owner := ask(&authn.Principal{Account: authn.Account{ID: 1}})
	other := ask(&authn.Principal{Account: authn.Account{ID: 2}})
	reserve := func() func(string) {
		t.Helper()
		record, ok := limits.Device(httptest.NewRecorder(), owner)
		if !ok {
			t.Fatal("device refused")
		}
		return record
	}
	reserve()("1")
	now = now.Add(59 * time.Minute)
	reserve()("2")
	late := reserve()
	if !limits.Created(owner, "2") || limits.Created(other, "2") || limits.Created(owner, "3") {
		t.Fatal("only a committed device belongs to its creator's rollout")
	}
	if ok, count := limits.Phone(httptest.NewRecorder(), owner, PhoneURL, []string{"1", "2", "4"}); !ok || count != 1 {
		t.Fatalf("mixed base: allowed %t, counted %d, want one", ok, count)
	}
	if ok, count := limits.Phone(httptest.NewRecorder(), other, PhoneWindow, []string{"1", "2"}); !ok || count != 2 {
		t.Fatalf("another account: allowed %t, counted %d, want two", ok, count)
	}
	now = now.Add(time.Minute)
	if limits.Created(owner, "2") {
		t.Fatal("a device still counted as new after the creation hour")
	}
	reserve()("5")
	late("3")
	if ok, count := limits.Phone(httptest.NewRecorder(), owner, PhoneWindow, []string{"1", "2", "3", "4", "5"}); !ok || count != 3 {
		t.Fatalf("next device window: allowed %t, counted %d, want three", ok, count)
	}
}
