package bridges

import (
	"context"
	"errors"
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

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t   *testing.T
	db  *store.DB
	s   *calling.Store
	ctx context.Context
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	s, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, db: db, s: s, ctx: ctx}
}

func (f *fixture) create(b Bridge, password string) (int64, error) {
	var id int64
	err := f.db.InTx(f.ctx, func(tx *store.Tx) error {
		var err error
		id, err = Create(f.ctx, tx, f.s, b, password)
		return err
	})
	return id, err
}

func (f *fixture) mustCreate(b Bridge, password string) Bridge {
	f.t.Helper()
	id, err := f.create(b, password)
	if err != nil {
		f.t.Fatal(err)
	}
	got, err := Get(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *fixture) extension(number string) error {
	dept, err := access.DefaultDepartment(f.ctx, f.db)
	if err != nil {
		return err
	}
	return f.db.InTx(f.ctx, func(tx *store.Tx) error {
		_, err := f.s.CreateExtension(f.ctx, tx, calling.Extension{Number: number, Name: "Ext " + number, DepartmentID: dept, Enabled: true})
		return err
	})
}

func berlin() Bridge {
	return Bridge{Name: "Berlin office", Mode: ModeAccept, Prefix: "8", Exposed: "200-299", Enabled: true, Inbound: true, Outbound: true}
}

func TestPairingTwoServersInTwoSteps(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		a := newFixture(t, db)
		master := a.mustCreate(berlin(), "")
		if master.Mode != ModeAccept || master.Username != "trk-b"+itoa(master.ID) || !master.HasPassword {
			t.Fatalf("master %+v", master)
		}
		idA, err := ServerID(a.ctx, a.db)
		if err != nil {
			t.Fatal(err)
		}
		code, err := MakeCode(a.s, master, Address{Host: "pbx-a.example.net", SIPPort: 5060, TLSPort: 5061}, idA)
		if err != nil {
			t.Fatal(err)
		}
		// The other server reads the code into a bridge that registers
		// here with the master's endpoint name and password.
		c, err := DecodeCode(code)
		if err != nil {
			t.Fatal(err)
		}
		slave, password, err := FromCode(c, "otherserver1")
		if err != nil {
			t.Fatal(err)
		}
		pw, _ := Password(a.s, master)
		if slave.Mode != ModeRegister || slave.Host != "pbx-a.example.net" || slave.Port != 5060 || slave.Username != master.Username ||
			password != pw || slave.PeerServerID != idA || slave.PeerName != "Berlin office" {
			t.Fatalf("slave %+v %q", slave, password)
		}
		// A server does not pair with its own code.
		if _, _, err := FromCode(c, idA); !errors.Is(err, ErrOwnCode) {
			t.Fatalf("own code: %v", err)
		}
		// The two Asterisk trunks fit together: the slave registers with
		// the master's user and sends it in From.
		at := TrunkConfig(master, pw)
		st := TrunkConfig(slave, password)
		if at.Mode != astconf.TrunkPeer || at.Password != pw || st.Mode != astconf.TrunkRegister || st.Username != astconf.TrunkEndpoint(at.ID) ||
			st.FromUser != st.Username || st.Password != pw {
			t.Fatalf("trunks %+v / %+v", at, st)
		}
		// Asterisk knows both as bridges (#2933)
		if !at.Bridge || !st.Bridge {
			t.Errorf("Bridge is %v / %v", at.Bridge, st.Bridge)
		}
	})
}

// The two sides of an address bridge share the password that signs the
// lamps' states (#2716), which no trunk uses. A code from before has none,
// and neither side makes one up.
func TestTheCodeOfAnAddressBridgeCarriesItsPassword(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		b := berlin()
		b.Mode, b.Host = ModeAddress, "198.51.100.7"
		master := f.mustCreate(b, "")
		pw, err := Password(f.s, master)
		if err != nil || len(pw) < 20 {
			t.Fatalf("the password of an address bridge: %d characters, %v", len(pw), err)
		}
		if at := TrunkConfig(master, pw); at.Password != "" || at.Mode != astconf.TrunkAddress {
			t.Errorf("trunk %+v", at)
		}
		text, err := MakeCode(f.s, master, Address{Host: "pbx-a.example.net", SIPPort: 5060}, "firstserver")
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"a new code": pw, "a code from before": ""} {
			c, err := DecodeCode(text)
			if err != nil {
				t.Fatal(err)
			}
			c.Password = want
			if c, err = DecodeCode(c.Encode()); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			slave, password, err := FromCode(c, "otherserver1")
			if err != nil {
				t.Fatal(err)
			}
			slave.Prefix = map[string]string{pw: "6", "": "7"}[want]
			slave.Name = name
			if got, err := Password(f.s, f.mustCreate(slave, password)); err != nil || got != want {
				t.Errorf("%s: the other side's password fits: %v (%v)", name, got == want, err)
			}
		}
	})
}

func TestPairingCodeRefusesWhatDoesNotRead(t *testing.T) {
	good := Code{Mode: ModeRegister, Name: "A", Host: "pbx-a.example.net", Port: 5060, Transport: "udp", Username: "trk-b1",
		Password: strings.Repeat("a1", 10), ServerID: "abc123"}
	if _, err := DecodeCode(good.Encode()); err != nil {
		t.Fatalf("good code: %v", err)
	}
	for name, edit := range map[string]func(*Code){
		"loopback host":     func(c *Code) { c.Host = "127.0.0.1" },
		"host with a space": func(c *Code) { c.Host = "pbx a" },
		"short password":    func(c *Code) { c.Password = "short" },
		"by address, short": func(c *Code) { c.Mode, c.Password = ModeAddress, "short" },
		"semicolon":         func(c *Code) { c.Password = strings.Repeat("a1", 8) + ";x" },
		"accept mode":       func(c *Code) { c.Mode = ModeAccept },
		"server id":         func(c *Code) { c.ServerID = "ABC" },
		"transport":         func(c *Code) { c.Transport = "ws" },
	} {
		c := good
		edit(&c)
		if _, err := DecodeCode(c.Encode()); !errors.Is(err, ErrCode) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []string{"", "npbx1-", "npbx1-!!!", "npbx2-" + strings.TrimPrefix(good.Encode(), codePrefix), "npbx1-" + "e30"} {
		if _, err := DecodeCode(bad); !errors.Is(err, ErrCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestBridgePrefixAndNumbersStayApart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if err := f.extension("201"); err != nil {
			t.Fatal(err)
		}
		b := berlin()
		b.Prefix = "2"
		if _, err := f.create(b, ""); !errors.Is(err, ErrPrefixNumber) {
			t.Fatalf("prefix of an extension: %v", err)
		}
		f.mustCreate(berlin(), "")
		// No extension may start with the prefix later, and no other
		// bridge may take a prefix that overlaps.
		if err := f.extension("801"); !errors.Is(err, ErrNumberIsPrefix) {
			t.Fatalf("extension under the prefix: %v", err)
		}
		for _, p := range []string{"8", "81"} {
			other := Bridge{Name: "Other " + p, Mode: ModeAddress, Host: "198.51.100.20", Prefix: p}
			if _, err := f.create(other, ""); !errors.Is(err, ErrPrefixTaken) {
				t.Fatalf("prefix %s: %v", p, err)
			}
		}
		for _, p := range []string{"0", "00", "11"} {
			other := Bridge{Name: "Other " + p, Mode: ModeAddress, Host: "198.51.100.20", Prefix: p}
			if _, err := f.create(other, ""); err == nil {
				t.Fatalf("prefix %s was taken", p)
			}
		}
	})
}

// In a country without a national prefix (Italy, Luxembourg) a bridge
// still takes a prefix of its own; prefixes that start with 0 and the
// start of an emergency number stay refused.
func TestBridgePrefixInACountryWithoutANationalPrefix(t *testing.T) {
	for _, country := range []string{"IT", "LU"} {
		t.Run(country, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newFixture(t, db)
				if err := f.db.InTx(f.ctx, func(tx *store.Tx) error {
					return f.s.SetServerEmergency(f.ctx, tx, country, "", "", "")
				}); err != nil {
					t.Fatal(err)
				}
				b := berlin()
				b.Prefix = "7"
				f.mustCreate(b, "")
				// 3 and 38: Italy's mobile numbers; 6: Luxembourg's; 8 and
				// 80: freephone in both
				refused := []string{"0", "00", "06", "1", "11", "8", "80"}
				if country == "IT" {
					refused = append(refused, "3", "38")
				} else {
					refused = append(refused, "6", "69", "691")
				}
				for _, p := range refused {
					other := Bridge{Name: "Other " + p, Mode: ModeAddress, Host: "198.51.100.20", Prefix: p}
					if _, err := f.create(other, ""); err == nil {
						t.Fatalf("prefix %s was taken", p)
					}
				}
			})
		})
	}
}

func TestBridgeFieldsAreChecked(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	for name, tc := range map[string]struct {
		edit func(*Bridge)
		want error
	}{
		"no name":            {func(b *Bridge) { b.Name = "" }, ErrName},
		"unknown mode":       {func(b *Bridge) { b.Mode = "listen" }, ErrMode},
		"star prefix":        {func(b *Bridge) { b.Prefix = "*8" }, ErrPrefix},
		"exposed backwards":  {func(b *Bridge) { b.Exposed = "299-200" }, ErrExposed},
		"exposed words":      {func(b *Bridge) { b.Exposed = "sales" }, ErrExposed},
		"srtp over udp":      {func(b *Bridge) { b.SRTP = SRTPRequired }, ErrSRTP},
		"codec without code": {func(b *Bridge) { b.Codecs = []string{"g729"} }, ErrCodecs},
		"limit":              {func(b *Bridge) { b.CallLimit = -1 }, ErrLimit},
		"address without host": {func(b *Bridge) {
			b.Mode = ModeAddress
		}, ErrHost},
		"a short form of an address": {func(b *Bridge) {
			b.Mode, b.Host = ModeAddress, "10.1"
		}, ErrHostShort},
		"register without password": {func(b *Bridge) {
			b.Mode, b.Host, b.Username = ModeRegister, "pbx-a.example.net", "trk-b1"
		}, ErrCode},
	} {
		b := berlin()
		tc.edit(&b)
		if _, err := f.create(b, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestPartWritesTheBridgesThatAreOn(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	on := f.mustCreate(berlin(), "")
	off := berlin()
	off.Name, off.Prefix, off.Enabled = "Hamburg office", "7", false
	f.mustCreate(off, "")
	tlsOnly := Bridge{Name: "Munich", Mode: ModeAddress, Host: "198.51.100.30", Prefix: "6", Transport: "tls", Enabled: true}
	f.mustCreate(tlsOnly, "")
	// One at an IPv6 address while SIP over IPv6 is off stays out too:
	// Asterisk's configuration would be refused as a whole
	f.mustCreate(Bridge{Name: "Bremen", Mode: ModeAddress, Host: "2001:db8::30", Prefix: "5", Transport: "udp", Enabled: true}, "")
	m := pbx.Model{Asterisk: astconf.Defaults()}
	if err := (Part{DB: f.db, Sealer: f.s}).Fill(f.ctx, &m); err != nil {
		t.Fatal(err)
	}
	// The bridge that is off and the one on TLS without a certificate
	// stay out.
	if len(m.Asterisk.Trunks) != 1 || m.Asterisk.Trunks[0].ID != on.TrunkID() || m.Asterisk.Trunks[0].Mode != astconf.TrunkPeer {
		t.Fatalf("trunks %+v", m.Asterisk.Trunks)
	}
}

type staticRouting struct{ r *engine.Routing }

func (s staticRouting) Routing(context.Context) (*engine.Routing, error) { return s.r, nil }

func TestRoutingAddsTheBridgesToTheDirectorysRouting(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	base := &engine.Routing{Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true}}}
	r := NewRouting(f.ctx, staticRouting{base}, f.db)
	got, _ := r.Routing(f.ctx)
	if len(got.Trunks) != 1 {
		t.Fatalf("trunks before any bridge: %v", got.Trunks)
	}
	b := f.mustCreate(berlin(), "")
	r.Reload()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, _ = r.Routing(f.ctx)
		if _, ok := got.Trunks[b.TrunkID()]; ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	bt, ok := got.Trunks[b.TrunkID()]
	id, _ := ServerID(f.ctx, f.db)
	if !ok || bt.Bridge == nil || bt.Bridge.Prefix != "8" || bt.Bridge.Exposed != "200-299" || bt.Bridge.LocalID != id || len(got.Trunks) != 2 {
		t.Fatalf("routing %+v", got.Trunks)
	}
	// The directory's own routing is left as it was.
	if len(base.Trunks) != 1 {
		t.Fatal("the bridge went into the directory's map")
	}
}

func itoa(id int64) string { return TrunkID(id)[1:] }

// A bridge limited to a department never outlives it as a bridge for
// every department: that would open every extension to the other side.
func TestDeletingTheDepartmentRemovesItsBridge(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var dept int64
		if err := db.InTx(f.ctx, func(tx *store.Tx) error {
			var err error
			dept, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Sales", Language: "de", TimeZone: "Europe/Berlin"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		b := berlin()
		b.DepartmentID = &dept
		made := f.mustCreate(b, "")
		if err := db.InTx(f.ctx, func(tx *store.Tx) error { return access.DeleteDepartment(f.ctx, tx, dept) }); err != nil {
			t.Fatal(err)
		}
		if got, err := Get(f.ctx, db, made.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("after the department went: %+v %v", got, err)
		}
	})
}

// A prefix may not take a help line or an emergency number of the
// server's country or of a site's own (#1827): in Germany 116 would take
// 116 117, in Italy 152 would take 1522, and with a site in France 39
// would take 3919.
func TestBridgePrefixLeavesHelpLinesOfEveryCountryAlone(t *testing.T) {
	refused := func(f *fixture, prefixes ...string) {
		t.Helper()
		for _, p := range prefixes {
			b := Bridge{Name: "Other " + p, Mode: ModeAddress, Host: "198.51.100.20", Prefix: p}
			if _, err := f.create(b, ""); !errors.Is(err, ErrPrefixOutsideLine) {
				t.Errorf("prefix %s: %v, want it refused", p, err)
			}
		}
	}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		refused(f, "116", "1161")
		if _, err := f.db.Exec(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Lyon', 'FR', ?, ?)`, "2026-12-18T00:00:00Z", "2026-12-18T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		refused(f, "39", "391", "31", "311", "3133")
		b := berlin()
		b.Prefix = "7"
		f.mustCreate(b, "")
	})
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if err := f.db.InTx(f.ctx, func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "IT", "", "", "")
		}); err != nil {
			t.Fatal(err)
		}
		refused(f, "15", "152", "1522")
	})
}

// A bridge saved before its prefix check got stricter can still be
// switched off and renamed; only a new prefix is checked (#1827).
func TestABridgeWithAnOldPrefixCanStillBeEdited(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		old := f.mustCreate(Bridge{Name: "Old", Mode: ModeAddress, Host: "198.51.100.21", Prefix: "7", Enabled: true, Outbound: true}, "")
		if _, err := f.db.Exec(f.ctx, `UPDATE bridges SET prefix = '116' WHERE id = ?`, old.ID); err != nil {
			t.Fatal(err)
		}
		old, err := Get(f.ctx, f.db, old.ID)
		if err != nil {
			t.Fatal(err)
		}
		old.Enabled, old.Name = false, "Old, off"
		if err := f.db.InTx(f.ctx, func(tx *store.Tx) error { return Update(f.ctx, tx, old) }); err != nil {
			t.Fatalf("switching off and renaming a bridge with prefix 116: %v", err)
		}
		old.Prefix = "1160"
		if err := f.db.InTx(f.ctx, func(tx *store.Tx) error { return Update(f.ctx, tx, old) }); !errors.Is(err, ErrPrefixOutsideLine) {
			t.Fatalf("a new prefix 1160: %v, want it refused", err)
		}
	})
}

// A change of the server's country is refused while a bridge's prefix
// would no longer fit the new country, and the refusal names the bridges
// (#1827): from Germany to Italy a bridge at 3 would take every mobile
// number, to France it would start 3114 and 3919. A bridge whose prefix
// did not fit before does not block the change.
func TestAChangeOfCountryNamesTheBridgesThatNoLongerFit(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.mustCreate(Bridge{Name: "Lyon office", Mode: ModeAddress, Host: "198.51.100.20", Prefix: "3"}, "")
		f.mustCreate(Bridge{Name: "Hamburg office", Mode: ModeAddress, Host: "198.51.100.21", Prefix: "7"}, "")
		old := f.mustCreate(Bridge{Name: "Old", Mode: ModeAddress, Host: "198.51.100.22", Prefix: "8"}, "")
		if _, err := f.db.Exec(f.ctx, `UPDATE bridges SET prefix = '116' WHERE id = ?`, old.ID); err != nil {
			t.Fatal(err)
		}
		country := func(c string) error {
			return f.db.InTx(f.ctx, func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, c, "", "", "") })
		}
		for _, c := range []string{"IT", "FR"} {
			err := country(c)
			p, ok := calling.AsProblem(err)
			if !errors.Is(err, ErrCountryPrefixes) || !ok || p.Vars["bridges"] != "Lyon office (3)" {
				t.Fatalf("%s: %v %+v, want the change refused naming Lyon office (3)", c, err, p)
			}
		}
		if _, err := f.db.Exec(f.ctx, `UPDATE bridges SET prefix = '5' WHERE name = 'Lyon office'`); err != nil {
			t.Fatal(err)
		}
		if err := country("FR"); err != nil {
			t.Fatalf("to France with the bridges at 5, 7 and 116: %v", err)
		}
	})
}
