package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

const testSecret = "test-only-server-secret-of-some-length"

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
	s, err := calling.New(db, testSecret)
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

// device makes an extension with one device of the kind in the department.
func (f *fixture) device(number, kind string, dept int64) int64 {
	f.t.Helper()
	var id int64
	if err := f.tx(func(tx *store.Tx) error {
		ext, err := f.s.CreateExtension(f.ctx, tx, calling.Extension{Number: number, Name: "Ext " + number, DepartmentID: dept, Enabled: true})
		if err != nil {
			return err
		}
		id, _, err = f.s.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: "Phone " + number, Kind: kind, Transport: "udp", Enabled: true})
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) site(name string, dept *int64) Site {
	f.t.Helper()
	var id int64
	if err := f.tx(func(tx *store.Tx) error {
		var err error
		id, err = Create(f.ctx, tx, Site{Name: name, DepartmentID: dept, Enabled: true})
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	s, err := Get(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixture) setDevices(s Site, ids ...int64) error {
	return f.tx(func(tx *store.Tx) error {
		_, _, err := SetDevices(f.ctx, tx, s, ids)
		return err
	})
}

func TestSitesKeepTheirDevicesApart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var other int64
		if err := f.tx(func(tx *store.Tx) error {
			var err error
			other, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Sales"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		hamburg := f.site("Hamburg office", &f.dept)
		munich := f.site("Munich branch", nil)
		if err := f.tx(func(tx *store.Tx) error {
			_, err := Create(f.ctx, tx, Site{Name: "hamburg OFFICE", Enabled: true})
			return err
		}); !errors.Is(err, ErrNameTaken) {
			t.Fatalf("a second site with the name: %v", err)
		}
		a := f.device("201", calling.DeviceDeskPhone, f.dept)
		b := f.device("202", calling.DeviceDeskPhone, f.dept)
		web := f.device("203", calling.DeviceWeb, f.dept)
		sales := f.device("301", calling.DeviceDeskPhone, other)

		if err := f.setDevices(hamburg, a, b); err != nil {
			t.Fatal(err)
		}
		if err := f.setDevices(munich, a); !errors.Is(err, ErrDeviceTaken) {
			t.Fatalf("a device of another site: %v", err)
		}
		if err := f.setDevices(hamburg, a, web); !errors.Is(err, ErrDeviceKind) {
			t.Fatalf("a web caller: %v", err)
		}
		if err := f.setDevices(hamburg, a, sales); !errors.Is(err, ErrDeviceDepartment) {
			t.Fatalf("a device of another department: %v", err)
		}
		if err := f.setDevices(hamburg, 999999); !errors.Is(err, ErrDevice) {
			t.Fatalf("a device that does not exist: %v", err)
		}
		if err := f.setDevices(munich, sales); err != nil {
			t.Fatalf("a site without department takes any department's device: %v", err)
		}
		// Moving Munich into the default department would strand Sales'
		// device there.
		munich.DepartmentID = &f.dept
		if err := f.tx(func(tx *store.Tx) error { _, err := Update(f.ctx, tx, munich); return err }); !errors.Is(err, ErrDeviceDepartment) {
			t.Fatalf("moving a site away from its devices' department: %v", err)
		}
		as, err := Assignments(f.ctx, f.db)
		if err != nil {
			t.Fatal(err)
		}
		if as.Site[a] != hamburg.ID || as.Site[b] != hamburg.ID || as.Site[sales] != munich.ID || !as.Enabled[a] {
			t.Fatalf("assignments %+v", as)
		}
		got, _ := Get(f.ctx, f.db, hamburg.ID)
		if got.DeviceCount != 2 || got.State != StateNotPaired {
			t.Fatalf("site %+v", got)
		}
		list, err := List(f.ctx, f.db, access.Scope{IDs: []int64{other}})
		if err != nil || len(list) != 1 || list[0].ID != munich.ID {
			t.Fatalf("a Sales admin sees %v (%v), want only the site without department", list, err)
		}

		// In multi-company mode every site belongs to a company.
		if err := f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		if err := f.tx(func(tx *store.Tx) error {
			_, err := Create(f.ctx, tx, Site{Name: "Bremen", Enabled: true})
			return err
		}); !errors.Is(err, ErrDepartmentRequired) {
			t.Fatalf("a site without company in multi-company mode: %v", err)
		}
	})
}

func TestPairingCodesWorkOnceAndANewPairingCutsTheOldGatewayOff(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		s := f.site("Hamburg office", nil)
		now := time.Now()
		var code string
		if err := f.tx(func(tx *store.Tx) error {
			var err error
			code, _, err = NewCode(f.ctx, tx, s.ID, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got, _ := Get(f.ctx, f.db, s.ID)
		if got.CodeExpiresAt == nil {
			t.Fatal("the site does not show its open code")
		}
		redeem := func(code string, at time.Time) (string, error) {
			var secret string
			err := f.tx(func(tx *store.Tx) error {
				var err error
				_, secret, err = Redeem(f.ctx, tx, code, Gateway{Host: "pi-hamburg", Version: "0.0.1", Arch: "arm64", Address: "198.51.100.7:40000"}, at)
				return err
			})
			return secret, err
		}
		if _, err := redeem(code, now.Add(CodeTTL+time.Second)); !errors.Is(err, ErrCode) {
			t.Fatalf("an expired code: %v", err)
		}
		first, err := redeem(strings.ToLower(code), now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := redeem(code, now.Add(time.Minute)); !errors.Is(err, ErrCode) {
			t.Fatalf("a code used twice: %v", err)
		}
		if b, err := BySecret(f.ctx, f.db, first); err != nil || b.ID != s.ID || b.GatewayHost != "pi-hamburg" || !b.Paired {
			t.Fatalf("by secret %+v %v", b, err)
		}
		var row string
		if err := f.db.QueryRow(f.ctx, `SELECT secret_hash FROM sites WHERE id = ?`, s.ID).Scan(&row); err != nil || strings.Contains(row, first) {
			t.Fatal("the secret is stored as it is")
		}
		// A second pairing replaces the gateway.
		if err := f.tx(func(tx *store.Tx) error {
			code, _, err = NewCode(f.ctx, tx, s.ID, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		second, err := redeem(code, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := BySecret(f.ctx, f.db, first); !errors.Is(err, ErrNotFound) {
			t.Fatal("the first gateway still gets in")
		}
		if err := f.tx(func(tx *store.Tx) error { return Unpair(f.ctx, tx, s.ID) }); err != nil {
			t.Fatal(err)
		}
		if _, err := BySecret(f.ctx, f.db, second); !errors.Is(err, ErrNotFound) {
			t.Fatal("a forgotten gateway still gets in")
		}
	})
}

// The attack protection spares the addresses gateways connect from: those of
// paired sites that are on, with or without a port.
func TestGatewayAddressesAreThoseOfPairedSitesThatAreOn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		for i, row := range []struct {
			address, secret string
			on              int
		}{{"198.51.100.7:40000", "a", 1}, {"[2001:db8::7]:40000", "b", 1}, {"198.51.100.8", "c", 1}, {"198.51.100.9:1", "", 1}, {"198.51.100.10:1", "d", 0}, {"", "e", 1}} {
			s := f.site(fmt.Sprintf("Site %d", i), nil)
			if _, err := db.Exec(f.ctx, `UPDATE sites SET last_address = ?, secret_hash = ?, enabled = ? WHERE id = ?`, row.address, row.secret, row.on, s.ID); err != nil {
				t.Fatal(err)
			}
		}
		got, err := GatewayAddresses(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(got, netip.Addr.Compare)
		if fmt.Sprint(got) != "[198.51.100.7 198.51.100.8 2001:db8::7]" {
			t.Errorf("gateways at %v", got)
		}
	})
}

func TestThePartPutsSiteDevicesOnTheRelay(t *testing.T) {
	devs := []astconf.Device{
		{ID: "5", Transport: astconf.TransportTLS, SRTP: true, NATOff: true, ICE: true},
		{ID: "6", Transport: astconf.TransportTLS, SRTP: true},
	}
	ApplyToDevices(devs, Assignment{Site: map[int64]int64{5: 1}})
	if d := devs[0]; d.Transport != astconf.TransportUDP || d.SRTP || d.NATOff || d.ICE {
		t.Fatalf("site device %+v", d)
	}
	if d := devs[1]; d.Transport != astconf.TransportTLS || !d.SRTP {
		t.Fatalf("a device of no site was changed: %+v", d)
	}
}

// relayFixture is the server's end of a tunnel with a fake Asterisk: a UDP
// socket that records what reaches it.
type relayFixture struct {
	*fixture
	svc      *Service
	asterisk *net.UDPConn
	gw       sbc.Link
}

func newRelay(t *testing.T) *relayFixture {
	f := newFixture(t, storetest.Migrated(t))
	ast, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ast.Close() })
	lo := netip.MustParseAddr("127.0.0.1")
	svc := New(Options{DB: f.db, Asterisk: ast.LocalAddr().(*net.UDPAddr).AddrPort(), Bind: func(int64) netip.Addr { return lo },
		Pins: func() []string { return []string{"ab"} }})
	return &relayFixture{fixture: f, svc: svc, asterisk: ast}
}

// connect pairs the site and opens a tunnel with the secret.
func (r *relayFixture) connect(s Site, secret string) (sbc.Link, sbc.Frame) {
	r.t.Helper()
	gw, srv := sbc.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	go r.svc.Serve(ctx, srv)
	b, _ := json.Marshal(sbc.Hello{Secret: secret, Version: "0.0.1", Host: "pi", LANAddress: "192.168.1.5"})
	if err := gw.WriteFrame(sbc.Frame{Type: sbc.FrameHello, Body: b}); err != nil {
		r.t.Fatal(err)
	}
	f, _ := gw.ReadFrame()
	return gw, f
}

func (r *relayFixture) pair(s Site) string {
	r.t.Helper()
	var secret string
	if err := r.tx(func(tx *store.Tx) error {
		code, _, err := NewCode(r.ctx, tx, s.ID, time.Now())
		if err != nil {
			return err
		}
		_, secret, err = Redeem(r.ctx, tx, code, Gateway{Host: "pi"}, time.Now())
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	return secret
}

func register(dev int64, authUser string) []byte {
	auth := ""
	if authUser != "" {
		auth = fmt.Sprintf("Authorization: Digest username=\"%s\", realm=\"x\", nonce=\"n\", uri=\"sip:pbx\", response=\"r\"\r\n", authUser)
	}
	return []byte(fmt.Sprintf("REGISTER sip:pbx SIP/2.0\r\nVia: SIP/2.0/UDP 192.168.1.20:5060;branch=z9hG4bK%d\r\n"+
		"From: <sip:dev-%d@pbx>;tag=1\r\nTo: <sip:dev-%d@pbx>\r\nCall-ID: reg-%d\r\nCSeq: 1 REGISTER\r\n"+
		"Contact: <sip:dev-%d@192.168.1.20:5060>\r\nUser-Agent: Yealink SIP-T54W\r\n%s\r\n", dev, dev, dev, dev, dev, auth))
}

// readSIP waits for a SIP frame on the gateway's end.
func readSIP(t *testing.T, gw sbc.Link) (string, *sbc.Message) {
	t.Helper()
	type read struct {
		f   sbc.Frame
		err error
	}
	for {
		got := make(chan read, 1)
		go func() {
			f, err := gw.ReadFrame()
			got <- read{f, err}
		}()
		var f sbc.Frame
		select {
		case r := <-got:
			if r.err != nil {
				t.Fatalf("the tunnel ended: %v", r.err)
			}
			f = r.f
		case <-time.After(5 * time.Second):
			t.Fatal("no SIP came back through the tunnel")
		}
		if f.Type != sbc.FrameSIP {
			continue
		}
		flow, raw, _ := sbc.ParseSIPFrame(f.Body)
		m, err := sbc.ParseMessage(raw)
		if err != nil {
			t.Fatal(err)
		}
		return flow, m
	}
}

type refusedGateway struct {
	sbc.PendingLink
	test   *testing.T
	reason string
}

func (gateway *refusedGateway) Activate() sbc.Link {
	gateway.test.Fatal("the server started the normal tunnel before accepting the gateway")
	return nil
}

func (gateway *refusedGateway) Close(reason string) error {
	gateway.reason = reason
	return gateway.PendingLink.Close(reason)
}

func TestRefusedGatewaysNeverStartTheTunnel(t *testing.T) {
	relay := newRelay(t)
	site := relay.site("Branch", nil)
	secret := relay.pair(site)
	site.Enabled = false
	if err := relay.tx(func(tx *store.Tx) error { _, err := Update(relay.ctx, tx, site); return err }); err != nil {
		t.Fatal(err)
	}
	for reason, value := range map[string]string{"site_auth_failed": "unknown", "site_off": secret} {
		t.Run(reason, func(t *testing.T) {
			gateway, pending := sbc.Pipe()
			defer gateway.Close("")
			if err := gateway.WriteFrame(jsonFrame(sbc.FrameHello, sbc.Hello{Secret: value})); err != nil {
				t.Fatal(err)
			}
			observed := &refusedGateway{PendingLink: pending, test: t}
			relay.svc.Serve(t.Context(), observed)
			if observed.reason != reason {
				t.Errorf("refused with %q, want %q", observed.reason, reason)
			}
		})
	}
}

func TestTheRelayPassesOnlyItsSitesDevicesToAsterisk(t *testing.T) {
	r := newRelay(t)
	hamburg := r.site("Hamburg office", nil)
	munich := r.site("Munich branch", nil)
	mine := r.device("201", calling.DeviceDeskPhone, r.dept)
	theirs := r.device("301", calling.DeviceDeskPhone, r.dept)
	if err := r.setDevices(hamburg, mine); err != nil {
		t.Fatal(err)
	}
	if err := r.setDevices(munich, theirs); err != nil {
		t.Fatal(err)
	}
	secret := r.pair(hamburg)

	if _, f := r.connect(hamburg, "wrong"); f.Type == sbc.FrameWelcome {
		t.Fatal("a wrong secret got in")
	}
	gw, welcome := r.connect(hamburg, secret)
	var w sbc.Welcome
	if welcome.Type != sbc.FrameWelcome || json.Unmarshal(welcome.Body, &w) != nil || w.SiteName != "Hamburg office" ||
		w.Settings.SIPPort != sbc.DefaultSIPPort || len(w.Pins) != 1 {
		t.Fatalf("welcome %v %+v", welcome, w)
	}

	// A device of Munich, and credentials of Munich under Hamburg's From,
	// are refused before Asterisk and answered 403.
	for _, raw := range [][]byte{register(theirs, ""), register(mine, fmt.Sprintf("dev-%d", theirs))} {
		if err := gw.WriteFrame(sbc.SIPFrame("192.168.1.20:5060", raw)); err != nil {
			t.Fatal(err)
		}
		_, m := readSIP(t, gw)
		if m.Status != 403 {
			t.Fatalf("a foreign device got %d", m.Status)
		}
	}
	if l := r.svc.State(hamburg.ID); l.Refusals != 2 || l.LastRefusal == nil || l.LastRefusal.Reason != sbc.ReasonAuthMismatch {
		t.Fatalf("state %+v", l)
	}

	// Munich's device behind spellings that Asterisk reads differently
	// from a careless relay: a display name that holds Hamburg's URI, a
	// second username, a second From.
	reg := string(register(theirs, fmt.Sprintf("dev-%d", mine)))
	tricks := []string{
		strings.Replace(reg, "From: <sip:dev-", fmt.Sprintf("From: \"x<sip:dev-%d@pbx>\" <sip:dev-", mine), 1),
		strings.Replace(string(register(mine, fmt.Sprintf("dev-%d", mine))), "response=", fmt.Sprintf("username=\"dev-%d\", response=", theirs), 1),
		strings.Replace(string(register(mine, "")), "To: ", fmt.Sprintf("From: <sip:dev-%d@pbx>;tag=3\r\nTo: ", theirs), 1),
	}
	for i, raw := range tricks {
		if err := gw.WriteFrame(sbc.SIPFrame("192.168.1.20:5060", []byte(raw))); err != nil {
			t.Fatal(err)
		}
		if _, m := readSIP(t, gw); m.Status != 403 {
			t.Fatalf("trick %d got %d", i, m.Status)
		}
	}
	r.asterisk.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 4096)
	if n, _, err := r.asterisk.ReadFromUDPAddrPort(buf); err == nil {
		t.Fatalf("Asterisk got a refused request: %s", buf[:n])
	}

	// Hamburg's own device reaches Asterisk, and Asterisk's answer comes
	// back to the flow.
	if err := gw.WriteFrame(sbc.SIPFrame("192.168.1.20:5060", register(mine, fmt.Sprintf("dev-%d", mine)))); err != nil {
		t.Fatal(err)
	}
	r.asterisk.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, from, err := r.asterisk.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatalf("Asterisk got nothing: %v", err)
	}
	req, _ := sbc.ParseMessage(buf[:n])
	if req.Method != "REGISTER" || req.FromUser() != fmt.Sprintf("dev-%d", mine) {
		t.Fatalf("Asterisk got %s", buf[:n])
	}
	ok := fmt.Sprintf("SIP/2.0 200 OK\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=2\r\nCall-ID: %s\r\nCSeq: 1 REGISTER\r\nContact: <sip:dev-%d@127.0.0.1:%d>;expires=300\r\n\r\n",
		req.Header("Via"), req.Header("From"), req.Header("To"), req.CallID(), mine, from.Port())
	r.asterisk.WriteToUDPAddrPort([]byte(ok), from)
	flow, m := readSIP(t, gw)
	if flow != "192.168.1.20:5060" || m.Status != 200 {
		t.Fatalf("the answer went to %q: %d", flow, m.Status)
	}
	// It is written beside the tunnel, which does not wait for the database
	waitFor(t, "the site says where phones connect to", func() bool {
		s, err := Get(r.ctx, r.db, hamburg.ID)
		return err == nil && s.GatewayLANAddress == "192.168.1.5"
	})
	// The phone's answer does not wait for the database
	var phones []Phone
	waitFor(t, "the phone is written", func() bool {
		phones, _, err = Phones(r.ctx, r.db, hamburg.ID)
		return err != nil || len(phones) > 0
	})
	if err != nil || len(phones) != 1 || phones[0].LANAddress != "192.168.1.20:5060" || phones[0].UserAgent != "Yealink SIP-T54W" {
		t.Fatalf("phones %+v %v", phones, err)
	}
	site, _ := Get(r.ctx, r.db, hamburg.ID)
	r.svc.Fill(&site)
	if site.State != StateConnected || site.Transport != "websocket" {
		t.Fatalf("site %+v", site)
	}
	// A response for an address that sent no request opens no socket: it
	// answers nothing Asterisk asked. The refused request after it shows
	// the relay read it.
	stray := "SIP/2.0 200 OK\r\nVia: SIP/2.0/UDP 127.0.0.1:5060;branch=z9hG4bKx\r\nFrom: <sip:pbx>;tag=1\r\nTo: <sip:pbx>;tag=2\r\n" +
		"Call-ID: stray\r\nCSeq: 1 OPTIONS\r\n\r\n"
	if err := gw.WriteFrame(sbc.SIPFrame("192.168.1.99:5060", []byte(stray))); err != nil {
		t.Fatal(err)
	}
	if err := gw.WriteFrame(sbc.SIPFrame("192.168.1.20:5060", register(theirs, ""))); err != nil {
		t.Fatal(err)
	}
	if _, m := readSIP(t, gw); m.Status != 403 {
		t.Fatalf("a foreign device got %d", m.Status)
	}
	if l := r.svc.State(hamburg.ID); l.Flows != 1 {
		t.Fatalf("a stray response opened a flow: %d flows", l.Flows)
	}

	r.svc.Drop(hamburg.ID)
	select {
	case <-gw.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("dropping the site left its tunnel open")
	}
}

func TestSiteAddressesDifferPerSite(t *testing.T) {
	if SiteAddress(1) == SiteAddress(2) || !SiteAddress(1).IsLoopback() {
		t.Fatal(SiteAddress(1), SiteAddress(2))
	}
	a, b := ProvisioningAddress(1), ProvisioningAddress(2)
	if a == b || !a.IsPrivate() {
		t.Fatal(a, b)
	}
	if !strings.HasPrefix(a.String(), "fd4e:5042:5853:1::") {
		t.Fatal(a)
	}
	// Ids past 16 bits get addresses of their own too (#642).
	seen4, seen6 := map[netip.Addr]int64{}, map[netip.Prefix]int64{}
	for _, id := range []int64{1, 2, 65535, 65536, 65537, 131073, MaxSiteID} {
		a4, a6 := SiteAddress(id), ProvisioningAddress(id)
		p6 := netip.PrefixFrom(a6, 64).Masked()
		if other, ok := seen4[a4]; ok || !a4.IsLoopback() {
			t.Fatalf("site %d has %s, like site %d", id, a4, other)
		}
		if other, ok := seen6[p6]; ok || !a6.IsPrivate() {
			t.Fatalf("site %d has %s, like site %d", id, p6, other)
		}
		seen4[a4], seen6[p6] = id, id
	}
	if SiteAddress(258).String() != "127.77.1.2" {
		t.Fatal(SiteAddress(258))
	}
}

func TestOnlyTheEndpointsOwnSpellingNamesADevice(t *testing.T) {
	if id, ok := deviceOf("dev-5"); !ok || id != 5 {
		t.Fatal(id, ok)
	}
	for _, u := range []string{"dev-05", "dev-+5", "dev-0", "dev-", "5", "dev-5x"} {
		if _, ok := deviceOf(u); ok {
			t.Errorf("%q names a device", u)
		}
	}
}

// What a phone says about itself is cut to whole characters.
func TestAPhonesLongNameIsCutToWholeCharacters(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		site, dev := f.site("Branch", nil), f.device("201", "desk_phone", f.dept)
		name := strings.Repeat("a", 119)
		if err := SawPhone(f.ctx, db, site.ID, dev, "192.0.2.10", name+"ü", time.Now()); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := db.QueryRow(f.ctx, `SELECT user_agent FROM site_phones WHERE device_id = ?`, dev).Scan(&got); err != nil || got != name {
			t.Errorf("%q %v, want %q", got, err, name)
		}
	})
}

func TestTheAudioPortsHaveRoomForTwoCalls(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		create := func(ports string) (id int64, err error) {
			err = f.tx(func(tx *store.Tx) error {
				id, err = Create(f.ctx, tx, Site{Name: "Office", DepartmentID: &f.dept, Settings: sbc.Settings{MediaPorts: ports}})
				return err
			})
			return id, err
		}
		if _, err := create("20001-20004"); !errors.Is(err, ErrSettings) {
			t.Errorf("one pair from an even port: %v", err)
		}
		id, err := create("20001-20005")
		if err != nil {
			t.Fatal(err)
		}
		// A site saved with such a range before keeps it until it changes
		if _, err := db.Exec(f.ctx, `UPDATE sites SET settings = ? WHERE id = ?`, settingsJSON(sbc.Settings{MediaPorts: "20001-20004"}), id); err != nil {
			t.Fatal(err)
		}
		update := func(change func(*Site)) error {
			return f.tx(func(tx *store.Tx) error {
				s, err := Get(f.ctx, tx, id)
				if err != nil {
					return err
				}
				change(&s)
				_, err = Update(f.ctx, tx, s)
				return err
			})
		}
		if err := update(func(s *Site) { s.Name = "Branch" }); err != nil {
			t.Errorf("a new name: %v", err)
		}
		if err := update(func(s *Site) { s.Settings.MediaPorts = "20003-20006" }); !errors.Is(err, ErrSettings) {
			t.Errorf("another range with one pair: %v", err)
		}
	})
}
