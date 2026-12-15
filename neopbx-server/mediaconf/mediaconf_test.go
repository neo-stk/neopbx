package mediaconf

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

func TestProfilesThatNoDeviceCouldFollowAreRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		target string
		p      Profile
		want   error
	}{
		"unknown codec":        {calling.DeviceDeskPhone, Profile{Codecs: []string{"amr"}}, ErrCodecs},
		"codec twice":          {calling.DeviceDeskPhone, Profile{Codecs: []string{"alaw", "alaw"}}, ErrCodecs},
		"SRTP without TLS":     {calling.DeviceDeskPhone, Profile{SRTP: Optional, TLS: Off}, ErrSRTPNeedsTLS},
		"web caller plain RTP": {calling.DeviceWeb, Profile{SRTP: Off}, ErrWebFixed},
		"web caller SIP INFO":  {calling.DeviceWeb, Profile{DTMF: "info"}, ErrWebFixed},
		"app with GSM only":    {calling.DeviceApp, Profile{Codecs: []string{"gsm", "g729"}}, ErrBrowserCodec},
		"unknown DTMF":         {calling.DeviceSIP, Profile{DTMF: "tones"}, ErrDTMF},
		"unknown NAT":          {calling.DeviceSIP, Profile{NAT: "upnp"}, ErrNAT},
		"unknown target":       {"fax", Profile{}, ErrTarget},
	} {
		if err := Check(tc.target, tc.p, true); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
	// A server default sets every field; a trunk default may leave SRTP
	// and DTMF to the templates.
	if err := Check(calling.DeviceDeskPhone, Profile{Codecs: []string{"alaw"}}, false); err == nil {
		t.Error("a device default without modes was taken")
	}
	if err := Check(TargetTrunk, Profile{Codecs: []string{"alaw"}, TLS: Optional}, false); err != nil {
		t.Errorf("trunk default: %v", err)
	}
	for _, target := range Targets {
		if err := Check(target, Defaults()[target], false); err != nil {
			t.Errorf("built-in default of %s: %v", target, err)
		}
	}
}

func TestWarningsNameWhatPhonesOftenCannotDo(t *testing.T) {
	codes := func(target string, p Profile) []string {
		var out []string
		for _, w := range Warnings(target, p) {
			out = append(out, w.Code)
		}
		return out
	}
	if got := codes(calling.DeviceDeskPhone, Profile{Codecs: []string{"opus", "g722"}, SRTP: Required, TLS: Optional, NAT: NATICE}); !slices.Equal(got,
		[]string{"opus_desk_phones", "no_g711", "srtp_required_tls_optional", "ice_desk_phones"}) {
		t.Errorf("desk phone: %v", got)
	}
	if got := codes(calling.DeviceAdapter, Profile{Codecs: []string{"g729", "alaw"}}); !slices.Equal(got, []string{"g729_passthrough", "adapter_fax"}) {
		t.Errorf("adapter: %v", got)
	}
	if got := codes(calling.DeviceDeskPhone, Defaults()[calling.DeviceDeskPhone]); len(got) != 0 {
		t.Errorf("the built-in default warns: %v", got)
	}
}

func TestApplyDeviceFollowsTheProfileOrHoldsTheDevice(t *testing.T) {
	udp := astconf.Device{ID: "1", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}}
	tls := astconf.Device{ID: "2", Transport: astconf.TransportTLS, Codecs: []string{"alaw"}}
	web := astconf.Device{ID: "3", Transport: astconf.TransportWS, WebRTC: true, Codecs: []string{"opus"}}

	d := udp
	if r := ApplyDevice(&d, Profile{TLS: Required}); r != ReasonTLSRequired {
		t.Errorf("TLS required on UDP: %q", r)
	}
	d = tls
	if r := ApplyDevice(&d, Profile{TLS: Off}); r != ReasonTLSOff {
		t.Errorf("TLS off on TLS: %q", r)
	}
	d = udp
	if r := ApplyDevice(&d, Profile{SRTP: Required, TLS: Optional}); r != ReasonSRTPNoTLS {
		t.Errorf("SRTP required on UDP: %q", r)
	}
	// Optional SRTP is offered over TLS only; over UDP the phone gets
	// plain RTP.
	d = udp
	if r := ApplyDevice(&d, Profile{Codecs: []string{"g722", "alaw"}, SRTP: Optional, TLS: Optional, DTMF: "info", NAT: NATOff}); r != "" ||
		d.SRTP || d.SRTPOptional || d.DTMF != "info" || !d.NATOff || !slices.Equal(d.Codecs, []string{"g722", "alaw"}) {
		t.Errorf("UDP device %+v %q", d, r)
	}
	d = tls
	if r := ApplyDevice(&d, Profile{SRTP: Optional, TLS: Optional, NAT: NATICE}); r != "" || !d.SRTPOptional || d.SRTP || !d.ICE || d.NATOff {
		t.Errorf("TLS device %+v %q", d, r)
	}
	// A web caller takes only the codecs browsers have.
	d = web
	if r := ApplyDevice(&d, Profile{Codecs: []string{"gsm", "g722", "g729", "alaw"}, SRTP: Off, TLS: Off, DTMF: "info", NAT: NATOff}); r != "" ||
		!slices.Equal(d.Codecs, []string{"g722", "alaw"}) || d.DTMF != "" || d.NATOff {
		t.Errorf("web caller %+v %q", d, r)
	}
}

type fixture struct {
	t    *testing.T
	db   *store.DB
	s    *calling.Store
	ctx  context.Context
	dept int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, db: db, s: s, ctx: ctx, dept: dept}
}

func (f *fixture) tx(fn func(tx *store.Tx) error) error { return f.db.InTx(f.ctx, fn) }

func (f *fixture) device(number, kind, transport string) int64 {
	f.t.Helper()
	var id int64
	if err := f.tx(func(tx *store.Tx) error {
		x, err := f.s.CreateExtension(f.ctx, tx, calling.Extension{Number: number, Name: "Ext " + number, DepartmentID: f.dept, Enabled: true})
		if err != nil {
			return err
		}
		id, _, err = f.s.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: x, Name: "Phone " + number, Kind: kind, Transport: transport, Enabled: true})
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) model() pbx.Model {
	f.t.Helper()
	var m pbx.Model
	m.Asterisk = astconf.Defaults()
	m.Asterisk.System.ARIPassword = "test-only-ari-password-1"
	m.Asterisk.System.TLS.Enabled = true
	m.Asterisk.System.TLSCertFile, m.Asterisk.System.TLSKeyFile = "/etc/neopbx/tls.pem", "/etc/neopbx/tls.pem"
	if err := f.s.Part().Fill(f.ctx, &m); err != nil {
		f.t.Fatal(err)
	}
	if err := (Part{DB: f.db, Sealer: f.s}).Fill(f.ctx, &m); err != nil {
		f.t.Fatal(err)
	}
	m.Asterisk.Modules = pbx.Modules()
	if err := astconf.Validate(m.Asterisk); err != nil {
		f.t.Fatalf("Asterisk would not take the configuration: %v", err)
	}
	return m
}

func device(m pbx.Model, id int64) astconf.Device {
	for _, d := range m.Asterisk.Devices {
		if d.ID == itoa(id) {
			return d
		}
	}
	return astconf.Device{}
}

func TestPartHoldsADeviceThatCannotMeetARequiredSettingToEmergencyCalls(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		phone := f.device("201", calling.DeviceDeskPhone, "udp")
		secure := f.device("202", calling.DeviceDeskPhone, "tls")
		web := f.device("203", calling.DeviceWeb, "ws")

		s := Settings{Kinds: map[string]Profile{calling.DeviceDeskPhone: {Codecs: []string{"g722", "alaw"}, SRTP: Required, TLS: Required,
			DTMF: "rfc4733", NAT: NATAuto}}, STUNServer: "stun.example.net:3478", TURNServer: "turn.example.net",
			TURNUsername: "neopbx", TURNPassword: "test-only-turn-password", TURNSecret: "test-only-turn-secret"}
		if err := f.tx(func(tx *store.Tx) error { return Save(f.ctx, tx, f.s, s) }); err != nil {
			t.Fatal(err)
		}
		m := f.model()
		if d := device(m, phone); !d.EmergencyOnly {
			t.Errorf("the UDP phone is not held to emergency calls: %+v", d)
		}
		if d := device(m, secure); d.EmergencyOnly || !d.SRTP || !slices.Equal(d.Codecs, []string{"g722", "alaw"}) {
			t.Errorf("the TLS phone %+v", d)
		}
		if d := device(m, web); d.EmergencyOnly || !d.WebRTC {
			t.Errorf("the web caller %+v", d)
		}
		sys := m.Asterisk.System
		if sys.STUNServer != "stun.example.net:3478" || sys.TURNServer != "turn.example.net" || sys.TURNPassword != "test-only-turn-password" ||
			sys.ToneZone != "de" {
			t.Errorf("system %+v", sys)
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatal(err)
		}
		// The held phone sits in the failsafe, through its dispatch.
		if !strings.Contains(string(files[astconf.FilePJSIPDevices]), "[dev-"+itoa(phone)+"]\ntype = endpoint\ncontext = neopbx-failsafe-dispatch") {
			t.Errorf("the held phone's endpoint:\n%s", files[astconf.FilePJSIPDevices])
		}
		held, err := HeldNow(f.ctx, f.db, s)
		if err != nil || len(held) != 1 || held[0].ID != itoa(phone) || held[0].Reason != ReasonTLSRequired {
			t.Fatalf("held %+v %v", held, err)
		}
		// The TURN password and secret are sealed in the store.
		var raw string
		if err := db.QueryRow(f.ctx, `SELECT value FROM server_config WHERE key = ?`, KeyTURNPass).Scan(&raw); err != nil || strings.Contains(raw, "test-only") {
			t.Errorf("stored TURN password %q %v", raw, err)
		}
		back, err := Load(f.ctx, f.db, f.s)
		if err != nil || back.TURNPassword != s.TURNPassword || back.TURNSecret != s.TURNSecret {
			t.Fatalf("load %+v %v", back, err)
		}

		// Its own override lets the old phone work again, without SRTP.
		if err := f.tx(func(tx *store.Tx) error {
			return SetOverride(f.ctx, tx, OverrideDevice, phone, Profile{SRTP: Off, TLS: Optional, DTMF: "info"})
		}); err != nil {
			t.Fatal(err)
		}
		m = f.model()
		if d := device(m, phone); d.EmergencyOnly || d.SRTP || d.DTMF != "info" {
			t.Errorf("the overridden phone %+v", d)
		}
		// An override cannot ask SRTP of a phone without TLS.
		if err := f.tx(func(tx *store.Tx) error {
			return SetOverride(f.ctx, tx, OverrideDevice, phone, Profile{SRTP: Optional})
		}); !errors.Is(err, ErrSRTPNeedsTLS) {
			t.Fatalf("SRTP override on UDP: %v", err)
		}
		list, err := Overrides(f.ctx, f.db)
		if err != nil || len(list) != 1 || list[0].ID != phone || list[0].Kind != calling.DeviceDeskPhone || list[0].DTMF != "info" {
			t.Fatalf("overrides %+v %v", list, err)
		}
	})
}

func TestToneZoneFollowsTheCountryUntilOneIsChosen(t *testing.T) {
	f := newFixture(t, storetest.SQLite(t))
	if z := ToneZone(f.ctx, f.db, Settings{}); z != "de" {
		t.Fatalf("zone of Germany: %q", z)
	}
	if err := f.db.SetConfig(f.ctx, calling.KeyCountry, "AT"); err != nil {
		t.Fatal(err)
	}
	if z := ToneZone(f.ctx, f.db, Settings{}); z != "at" && z != "de" {
		t.Fatalf("zone of Austria: %q", z)
	}
	if z := ToneZone(f.ctx, f.db, Settings{ToneZone: "uk"}); z != "uk" {
		t.Fatalf("chosen zone: %q", z)
	}
	if err := (Settings{ToneZone: "xx"}).Check(); !errors.Is(err, ErrToneZone) {
		t.Fatalf("unknown zone: %v", err)
	}
}

func TestRestrictionsKeepHeldTrunksAndDevicesForEmergencyCallsOnly(t *testing.T) {
	f := newFixture(t, storetest.SQLite(t))
	phone := f.device("201", calling.DeviceDeskPhone, "udp")
	ok := f.device("202", calling.DeviceDeskPhone, "udp")
	var trunk int64
	if err := f.tx(func(tx *store.Tx) error {
		var err error
		trunk, err = f.s.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true,
			Inbound: true, Outbound: true, Settings: calling.GenericSettings{Mode: "address", Host: "192.0.2.10"}}, "")
		if err != nil {
			return err
		}
		if err := SetOverride(f.ctx, tx, OverrideDevice, phone, Profile{TLS: Required}); err != nil {
			return err
		}
		return SetOverride(f.ctx, tx, OverrideTrunk, trunk, Profile{TLS: Required})
	}); err != nil {
		t.Fatal(err)
	}
	r := NewRestrictions(f.ctx, f.db, f.s)
	dir := engine.NewMemoryDirectory()
	dir.AddDevice(engine.Device{ID: itoa(phone), ExtensionID: "x"})
	dir.AddDevice(engine.Device{ID: itoa(ok), ExtensionID: "x"})
	got, err := r.Directory(dir).Devices(f.ctx, "x")
	if err != nil || len(got) != 1 || got[0].ID != itoa(ok) {
		t.Fatalf("devices that ring: %+v %v", got, err)
	}
	base := &engine.Routing{Trunks: map[string]engine.Trunk{itoa(trunk): {ID: itoa(trunk), Enabled: true, Inbound: true, Outbound: true}}}
	routing, err := r.Routing(engine.StaticRouting{R: base}).Routing(f.ctx)
	tr := routing.Trunks[itoa(trunk)]
	if err != nil || !tr.Enabled || tr.Inbound || tr.Outbound {
		t.Fatalf("held trunk %+v %v", tr, err)
	}
	if !base.Trunks[itoa(trunk)].Outbound {
		t.Fatal("the directory's own routing changed")
	}
	// Once the override goes, the next reading lets the trunk work.
	if err := f.tx(func(tx *store.Tx) error { return DeleteOverride(f.ctx, tx, OverrideTrunk, trunk) }); err != nil {
		t.Fatal(err)
	}
	r.Reload()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		routing, _ = r.Routing(engine.StaticRouting{R: base}).Routing(f.ctx)
		if routing.Trunks[itoa(trunk)].Outbound {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the trunk stayed held after its override went")
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }
