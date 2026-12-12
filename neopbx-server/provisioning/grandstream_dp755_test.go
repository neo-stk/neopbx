package provisioning

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestADP755BindsEachAccountToItsHandset: on a DP755 the base's device is
// account 1 on handset 1, and handsets 4 and 10 get accounts 2 and 3, each
// ringing on its own handset only (DP755 1.0.3.27, Account N / Account
// Assignment). The accounts past the lines are off, without a password,
// and ring on no handset.
func TestADP755BindsEachAccountToItsHandset(t *testing.T) {
	e := newTestEnv(t)
	e.store.AddDevice(Device{ID: "20", DepartmentID: 1, Username: "dev-20", Password: "sip-pass-20", Name: "Carla Weber", Extension: "220", Enabled: true})
	e.store.AddDevice(Device{ID: "21", DepartmentID: 1, Username: "dev-21", Password: "sip-pass-21", Name: "Dana Roth", Extension: "221", Enabled: true})
	ph := e.phone("00005e005355", "grandstream-dp755", "17")
	ph.Handsets = []Handset{{Slot: 10, DeviceID: "21"}, {Slot: 4, DeviceID: "20"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	ph = e.reload(ph.ID)
	files, err := e.svc.Preview(context.Background(), e.set, ph)
	if err != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	_, params := grandstreamParameters(t, []byte(files[0].Content))
	want := map[string]string{
		// Accounts 1 to 3: their own SIP settings blocks (the preview masks
		// the passwords)
		"P271": "1", "P35": "dev-17", "P34": "********",
		"P401": "1", "P404": "dev-20", "P406": "********",
		"P501": "1", "P504": "dev-21", "P506": "********",
		// Account 20 is off without a password
		"P31201": "0", "P31206": "",
		// Ringing mode: the handset itself
		"P27080": "1", "P27081": "4", "P27082": "10", "P27083": "103", "P27099": "103",
		// Handset names
		"P27020": "201", "P27023": "220", "P27029": "221",
	}
	for k, v := range want {
		if got := one(t, params, k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	// HS h of account a is P31700 + 20(h-1) + (a-1): exactly one per
	// account in use, none for the others
	ringsOn := map[int]int{1: 1, 2: 4, 3: 10}
	for a := 1; a <= 20; a++ {
		for h := 1; h <= 10; h++ {
			key := "P" + strconv.Itoa(31700+20*(h-1)+a-1)
			wantOn := "0"
			if ringsOn[a] == h {
				wantOn = "1"
			}
			if got := one(t, params, key); got != wantOn {
				t.Errorf("account %d on handset %d (%s) = %s, want %s", a, h, key, got, wantOn)
			}
		}
	}
	// A handset without a line shows the template's own name, not the
	// name of whoever had it before
	for k, v := range map[string]string{"P27021": "HS2", "P27022": "HS3", "P27028": "HS9"} {
		if got := one(t, params, k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if len(params["P4300"]) != 0 || len(params["P4060"]) != 0 {
		t.Error("the DP755 got the DP750's handset or shared account settings")
	}
}

// TestADP755FileHoldsOnlyTheHandsetsOnTheBase: the file the base fetches
// carries the login of every handset on the base and of nobody else; after
// a handset leaves, its login is gone from the next file, the accounts
// move up and the account left over is off without a password.
func TestADP755FileHoldsOnlyTheHandsetsOnTheBase(t *testing.T) {
	e := newTestEnv(t)
	e.store.AddDevice(Device{ID: "20", DepartmentID: 1, Username: "dev-20", Password: "sip-pass-20", Name: "Carla Weber", Extension: "220", Enabled: true})
	e.store.AddDevice(Device{ID: "21", DepartmentID: 1, Username: "dev-21", Password: "sip-pass-21", Name: "Dana Roth", Extension: "221", Enabled: true})
	e.store.AddDevice(Device{ID: "22", DepartmentID: 1, Username: "dev-22", Password: "sip-pass-22", Name: "Ella Berg", Extension: "222", Enabled: true})
	ph := e.phone("00005e005355", "grandstream-dp755", "17")
	ph.Handsets = []Handset{{Slot: 4, DeviceID: "20"}, {Slot: 10, DeviceID: "21"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	ph = e.reload(ph.ID)
	file := "cfg00005e005355.xml"
	ua := "Grandstream DP755 1.0.3.27 00:00:5E:00:53:55"
	fetch := func() map[string][]string {
		t.Helper()
		got := e.get(e.own(ph, file, ua))
		if got.status != 200 {
			t.Fatalf("own file: %d (%s)", got.status, e.lastFetch().Reason)
		}
		if strings.Contains(got.body, "sip-pass-22") {
			t.Error("the file holds the login of a device on no handset")
		}
		_, params := grandstreamParameters(t, []byte(got.body))
		return params
	}
	params := fetch()
	for k, v := range map[string]string{"P406": "sip-pass-20", "P506": "sip-pass-21", "P27081": "4", "P27082": "10"} {
		if got := one(t, params, k); got != v {
			t.Errorf("before: %s = %q, want %q", k, got, v)
		}
	}
	ph.Handsets = []Handset{{Slot: 10, DeviceID: "21"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	ph = e.reload(ph.ID)
	params = fetch()
	for k, v := range map[string]string{"P404": "dev-21", "P406": "sip-pass-21", "P27081": "10", "P31760": "0", "P31881": "1",
		"P501": "0", "P506": "", "P27082": "103", "P27023": "HS4"} {
		if got := one(t, params, k); got != v {
			t.Errorf("after handset 4 left: %s = %q, want %q", k, got, v)
		}
	}
	for k, vs := range params {
		for _, v := range vs {
			if v == "sip-pass-20" {
				t.Errorf("handset 4's login is still in the file at %s", k)
			}
		}
	}
}

// TestADP755FetchesThroughTheGuard: the DP755's own file goes to its own
// header and MAC address only, and not to a new address after the window.
func TestADP755FetchesThroughTheGuard(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("00005e005355", "grandstream-dp755", "17")
	file := "cfg00005e005355.xml"
	ua := "Grandstream DP755 1.0.3.27 00:00:5E:00:53:55"
	if got := e.get(e.own(ph, file, ua)); got.status != 200 || !strings.Contains(got.body, "<P34>sip-pass-17</P34>") {
		t.Fatalf("own file: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(ua, "DP755", "DP752", 1))); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("a DP752's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(ua, "53:55", "53:56", 1))); got.status != 404 || e.lastFetch().Reason != ReasonMAC {
		t.Errorf("another MAC address: %d (%s)", got.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, file, ua)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

// TestADP755ResetsWhatAnAccountMustNotCarryOver: every account, the used
// and the unused, gets no secondary server or proxy, the template's dial
// plan without a prefix and the incoming checks at Grandstream's
// defaults, so what someone set by hand on account N does not move with
// it to another person's handset (#1252). The checks stay off: on, the
// base could refuse calls Asterisk sends to its own address (#1384).
func TestADP755ResetsWhatAnAccountMustNotCarryOver(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("grandstream-dp755")
	mac := macFor("grandstream")
	p := sampleProfile(m.ID, mac, 2)
	p.Keys = nil
	d := drivers["grandstream"]
	r, err := d.Render(d.Files(m, mac)[0], RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	_, params := grandstreamParameters(t, r.Body)
	for _, acct := range [][8]string{
		// account 1, in use
		{"P2312", "P48", "P2333", "P66", "P290", "P2347", "P258", "P2346"},
		// account 20, unused
		{"P31612", "P31203", "P31633", "P31219", "P31259", "P31647", "P31249", "P31646"},
	} {
		for i, name := range acct {
			if got := one(t, params, name); got != dp755ResetValues[i] {
				t.Errorf("%s = %q, want %q", name, got, dp755ResetValues[i])
			}
		}
	}
	for name, want := range map[string]string{"P2347": "0", "P31647": "0", "P2346": "0", "P258": "0", "P31249": "0"} {
		if got := one(t, params, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
