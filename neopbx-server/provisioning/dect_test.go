package provisioning

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// dectEnv is a DP752 base on device 17 (department 1) with handsets 2 and
// 4 on devices 20 and 21; device 22 is turned off, device 23 is of
// department 2.
func dectEnv(t *testing.T) (*testEnv, Phone) {
	t.Helper()
	e := newTestEnv(t)
	for _, d := range []Device{
		{ID: "20", DepartmentID: 1, Username: "dev-20", Password: "sip-pass-20", Name: "Carla Weber", Extension: "220", Enabled: true},
		{ID: "21", DepartmentID: 1, Username: "dev-21", Password: "sip-pass-21", Name: "Dana Roth", Extension: "221", Enabled: true},
		{ID: "22", DepartmentID: 1, Username: "dev-22", Password: "sip-pass-22", Name: "Off", Extension: "222", Enabled: false},
		{ID: "23", DepartmentID: 2, Username: "dev-23", Password: "sip-pass-23", Name: "Support", Extension: "223", Enabled: true},
	} {
		e.store.AddDevice(d)
	}
	ph := e.phone("00005e005302", "grandstream-dp752", "17")
	ph.Handsets = []Handset{{Slot: 4, DeviceID: "21"}, {Slot: 2, DeviceID: "20"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	return e, e.reload(ph.ID)
}

// TestEveryHandsetGetsItsOwnLine: the base's device is handset 1, every
// further handset a line of its own device in slot order, and a handset
// whose device is off or moved to another department gets none.
func TestEveryHandsetGetsItsOwnLine(t *testing.T) {
	e, ph := dectEnv(t)
	p, err := e.svc.Profile(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range p.Lines {
		got = append(got, l.User+"@"+string(rune('0'+l.Handset)))
	}
	if strings.Join(got, " ") != "dev-17@1 dev-20@2 dev-21@4" {
		t.Fatalf("lines: %v", got)
	}
	ph.Handsets = append(ph.Handsets, Handset{Slot: 3, DeviceID: "22"}, Handset{Slot: 5, DeviceID: "23"})
	p, err = e.svc.Profile(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Lines {
		if l.User == "dev-22" || l.User == "dev-23" {
			t.Errorf("handset %d got the line of %s", l.Handset, l.User)
		}
	}
}

// TestADP752GivesEachHandsetItsAccount: handset h's first line is the
// account of its line, its other lines and a handset without a line get
// none (DP75x 1.0.21.33, Handset Line Settings).
func TestADP752GivesEachHandsetItsAccount(t *testing.T) {
	e, ph := dectEnv(t)
	m := e.svc.Catalog.Model(ph.Model)
	files, err := e.svc.Preview(context.Background(), e.set, ph)
	if err != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	body := files[0].Content
	_, params := grandstreamParameters(t, []byte(body))
	want := map[string]string{
		"P4300": "1", "P4301": "0", "P4309": "0", "P4310": "2", "P4319": "0", "P4320": "0", "P4329": "0", "P4250": "3", "P4251": "0",
		"P21320": "0", "P21327": "0", "P21328": "0", "P21337": "0",
		"P27020": "201", "P27021": "220", "P27023": "221",
		"P4060": "dev-17", "P4061": "dev-20", "P4062": "dev-21",
	}
	for k, v := range want {
		if got := one(t, params, k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if len(params["P27022"]) != 0 || len(params["P27024"]) != 0 {
		t.Error("a handset without a line got a name")
	}
	if m.DECTHandsets != 5 {
		t.Fatalf("the DP752 pairs %d handsets", m.DECTHandsets)
	}
}

// TestADeviceIsOnOnePhoneOrHandset: a device on a base's handset cannot
// be another phone's device, another base's handset, or a second handset
// of the same base; a handset slot outside the model is refused.
func TestADeviceIsOnOnePhoneOrHandset(t *testing.T) {
	e, ph := dectEnv(t)
	ctx := context.Background()
	other := Phone{MAC: "00005e005309", Model: "grandstream-grp2602", DeviceID: "20"}
	if _, err := e.store.CreatePhone(ctx, other); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("a phone on a handset's device: %v", err)
	}
	base2 := Phone{MAC: "00005e00530a", Model: "grandstream-dp750", DeviceID: "18", Handsets: []Handset{{Slot: 2, DeviceID: "21"}}}
	if _, err := e.store.CreatePhone(ctx, base2); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("another base's handset on a handset's device: %v", err)
	}
	twice := ph
	twice.Handsets = []Handset{{Slot: 2, DeviceID: "20"}, {Slot: 3, DeviceID: "20"}}
	if err := e.store.UpdatePhone(ctx, twice); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("one device on two handsets: %v", err)
	}
	own := ph
	own.Handsets = []Handset{{Slot: 2, DeviceID: "17"}}
	if err := e.store.UpdatePhone(ctx, own); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("the base's own device on a handset: %v", err)
	}
	for _, slot := range []int{1, 6} {
		bad := ph
		bad.Handsets = []Handset{{Slot: slot, DeviceID: "20"}}
		if err := e.svc.CheckPhone(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("handset %d on a DP752: %v", slot, err)
		}
	}
	desk := ph
	desk.Model = "grandstream-grp2602"
	if err := e.svc.CheckPhone(desk); !errors.Is(err, ErrInvalid) {
		t.Errorf("handsets on a desk phone: %v", err)
	}
}

// A phone plays the tones of its own country setting, else those of its
// device's site (P156), else the server's.
func TestAPhoneAtASitePlaysTheSitesTones(t *testing.T) {
	e := newTestEnv(t)
	e.set.Country = "DE"
	e.store.AddDevice(Device{ID: "30", DepartmentID: 1, Username: "dev-30", Password: "sip-pass-30", Name: "Lena Huber", Extension: "230",
		Country: "AT", Enabled: true})
	ph := e.phone("00005e005330", "grandstream-dp752", "30")
	p, err := e.svc.Profile(context.Background(), e.set, ph)
	if err != nil || p.Country != "AT" {
		t.Fatalf("the site's phone: %q %v", p.Country, err)
	}
	ph.Settings.Country = "CH"
	if p, err := e.svc.Profile(context.Background(), e.set, ph); err != nil || p.Country != "CH" {
		t.Fatalf("the phone's own country: %q %v", p.Country, err)
	}
	office := e.phone("00005e005317", "grandstream-dp752", "17")
	if p, err := e.svc.Profile(context.Background(), e.set, office); err != nil || p.Country != "DE" {
		t.Fatalf("the head office's phone: %q %v", p.Country, err)
	}
}
