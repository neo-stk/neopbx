package dbstore

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A phone's files take the transport and SRTP of its device's endpoint in
// Asterisk, as the media settings make it, so a phone told to require SRTP
// always meets an endpoint that encrypts (#436).
func TestAPhoneFollowsItsDevicesEndpoint(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		n, _ := strconv.ParseInt(dev, 10, 64)
		set := prov.DefaultSettings()
		set.SIPHost = "pbx.example"
		svc, err := prov.NewService(f.s, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
		if err != nil {
			t.Fatal(err)
		}
		ph := f.phone("000413aabb01", dev)
		want := func(step, transport, srtp string, port int) {
			t.Helper()
			p, err := svc.Profile(f.ctx, set, ph)
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			if p.Server.Transport != transport || p.Server.SRTP != srtp || p.Server.Port != port {
				t.Errorf("%s: the phone gets %s, SRTP %s, port %d; want %s, SRTP %s, port %d", step,
					p.Server.Transport, p.Server.SRTP, p.Server.Port, transport, srtp, port)
			}
		}
		transport := func(v string) {
			f.tx(func(tx *store.Tx) error {
				_, err := tx.Exec(f.ctx, `UPDATE devices SET transport = ? WHERE id = ?`, v, n)
				return err
			})
		}
		deskPhones := func(p mediaconf.Profile) {
			f.tx(func(tx *store.Tx) error {
				return mediaconf.Save(f.ctx, tx, f.calls, mediaconf.Settings{Kinds: map[string]mediaconf.Profile{
					calling.DeviceDeskPhone: mediaconf.Defaults()[calling.DeviceDeskPhone].Over(p)}})
			})
		}
		// The device is on UDP and desk phones do not encrypt; the
		// phones' own TLS setting does not move the phone off its endpoint
		want("udp device", "udp", prov.SRTPOff, 5060)
		other, _ := f.device("202", f.main, "")
		f.phone("000413aabb02", other)
		before, err := mediaconf.PhoneEndpoints(f.ctx, db, f.calls.Offer())
		if err != nil {
			t.Fatal(err)
		}
		transport("tls")
		deskPhones(mediaconf.Profile{SRTP: mediaconf.Required, TLS: mediaconf.Required})
		want("desk phones require SRTP", "tls", prov.SRTPRequired, 5061)
		// Only the phone whose endpoint moved is told to fetch its files:
		// the other one, on UDP, is held and stays unencrypted
		after, err := mediaconf.PhoneEndpoints(f.ctx, db, f.calls.Offer())
		if err != nil {
			t.Fatal(err)
		}
		if got := mediaconf.ChangedPhones(before, after); len(got) != 1 || got[0] != ph.ID {
			t.Errorf("phones to resync: %v, want only %s", got, ph.ID)
		}
		f.tx(func(tx *store.Tx) error {
			return mediaconf.SetOverride(f.ctx, tx, mediaconf.OverrideDevice, n, mediaconf.Profile{SRTP: mediaconf.Optional})
		})
		want("the device's own optional SRTP", "tls", prov.SRTPOptional, 5061)
		// Back on UDP the device is held to emergency calls, and its
		// endpoint does not encrypt
		f.tx(func(tx *store.Tx) error { return mediaconf.DeleteOverride(f.ctx, tx, mediaconf.OverrideDevice, n) })
		transport("udp")
		want("held to emergency calls", "udp", prov.SRTPOff, 5060)
	})
}

// A device set to TLS on a server that does not offer SIP over TLS runs on
// UDP, else TCP, and its phone's file says the same; the stored setting
// stays TLS (#2573). A device that requires SRTP is held to emergency calls
// there, so its file says SRTP off.
func TestAPhoneOnTLSFollowsTheTransportsTheServerOffers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		n, _ := strconv.ParseInt(dev, 10, 64)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE devices SET transport = 'tls' WHERE id = ?`, n)
			return err
		})
		set := prov.DefaultSettings()
		set.SIPHost = "pbx.example"
		svc, err := prov.NewService(f.s, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
		if err != nil {
			t.Fatal(err)
		}
		ph := f.phone("000413aabb01", dev)
		offer := func(o astconf.Offer) { f.calls.SetOffer(func() astconf.Offer { return o }) }
		want := func(step, transport, srtp string, port int) {
			t.Helper()
			p, err := svc.Profile(f.ctx, set, ph)
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			if p.Server.Transport != transport || p.Server.SRTP != srtp || p.Server.Port != port {
				t.Errorf("%s: the phone gets %s, SRTP %s, port %d; want %s, SRTP %s, port %d", step,
					p.Server.Transport, p.Server.SRTP, p.Server.Port, transport, srtp, port)
			}
		}
		offer(astconf.Offer{UDP: true, TCP: true})
		want("TLS off", "udp", prov.SRTPOff, 5060)
		offer(astconf.Offer{TCP: true})
		want("only TCP", "tcp", prov.SRTPOff, 5060)
		offer(astconf.Offer{UDP: true, TCP: true, TLS: true})
		want("TLS on", "tls", prov.SRTPOff, 5061)

		f.tx(func(tx *store.Tx) error {
			return mediaconf.Save(f.ctx, tx, f.calls, mediaconf.Settings{Kinds: map[string]mediaconf.Profile{
				calling.DeviceDeskPhone: mediaconf.Defaults()[calling.DeviceDeskPhone].Over(mediaconf.Profile{SRTP: mediaconf.Required})}})
		})
		want("required SRTP, TLS on", "tls", prov.SRTPRequired, 5061)
		offer(astconf.Offer{UDP: true, TCP: true})
		want("required SRTP, TLS off", "udp", prov.SRTPOff, 5060)
		s, err := mediaconf.Load(f.ctx, db, f.calls)
		if err != nil {
			t.Fatal(err)
		}
		held, err := mediaconf.HeldNow(f.ctx, db, s)
		if err != nil {
			t.Fatal(err)
		}
		if len(held) != 1 || held[0].ID != dev || held[0].Reason != mediaconf.ReasonSRTPNoTLS {
			t.Errorf("held while TLS is off: %+v, want device %s for %s", held, dev, mediaconf.ReasonSRTPNoTLS)
		}
		var stored string
		if err := db.QueryRow(f.ctx, `SELECT transport FROM devices WHERE id = ?`, n).Scan(&stored); err != nil || stored != "tls" {
			t.Errorf("the stored transport is %q (%v), want tls", stored, err)
		}
	})
}

// A phone stores what its last fetched file was written for. At a start
// (after migration 0102: every phone that fetched before) and when SIP
// over TLS comes on or goes off, exactly the phones whose devices'
// endpoints differ from that are told to fetch again (#2573).
func TestThePhonesWithAnOldFileAreTheOnesWhoseEndpointMoved(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		onTLS, _ := f.device("201", f.main, "")
		onUDP, _ := f.device("202", f.main, "")
		never, _ := f.device("203", f.main, "")
		n, _ := strconv.ParseInt(onTLS, 10, 64)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE devices SET transport = 'tls' WHERE id = ?`, n)
			return err
		})
		tlsPhone, udpPhone := f.phone("000413aabb01", onTLS), f.phone("000413aabb02", onUDP)
		f.phone("000413aabb03", never)
		on, off := astconf.Offer{UDP: true, TCP: true, TLS: true}, astconf.Offer{UDP: true, TCP: true}
		old := func(step string, o astconf.Offer, want ...string) {
			t.Helper()
			got, err := f.s.OldFiles(f.ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: phones with an old file %v, want %v", step, got, want)
			}
		}
		fetch := func(o astconf.Offer, phones ...prov.Phone) {
			t.Helper()
			f.calls.SetOffer(func() astconf.Offer { return o })
			for _, ph := range phones {
				if err := f.s.RecordPhoneFetch(f.ctx, ph.ID, prov.LastFetch{At: time.Now().UTC(), Address: "192.0.2.10"}, ""); err != nil {
					t.Fatal(err)
				}
			}
		}
		old("nothing fetched", on)
		// A phone that fetched before the server noted what for: the first
		// start after 0102 tells it once
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE phones SET last_fetch_at = ? WHERE id IN (?, ?)`, store.TimeValue(time.Now()), tlsPhone.ID, udpPhone.ID)
			return err
		})
		old("fetched before 0102", on, tlsPhone.ID, udpPhone.ID)
		fetch(on, tlsPhone, udpPhone)
		old("fetched with TLS on", on)
		// SIP over TLS goes off: only the phone on TLS moved
		old("TLS went off", off, tlsPhone.ID)
		fetch(off, tlsPhone)
		old("fetched with TLS off", off)
		// and back on
		old("TLS came on", on, tlsPhone.ID)
	})
}

// A phone's file carries the codecs of its device's endpoint in Asterisk,
// in the endpoint's order (#2572): the ones the media settings' part
// writes, also for a device held to emergency calls. A change of the
// codecs tells only the phones whose list moved.
func TestAPhoneTakesTheCodecsOfItsDevicesEndpoint(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		own, _ := f.device("202", f.main, "")
		n, _ := strconv.ParseInt(own, 10, 64)
		set := prov.DefaultSettings()
		set.SIPHost = "pbx.example"
		svc, err := prov.NewService(f.s, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
		if err != nil {
			t.Fatal(err)
		}
		follows, keeps := f.phone("000413aabb01", dev), f.phone("000413aabb02", own)
		f.tx(func(tx *store.Tx) error {
			return mediaconf.SetOverride(f.ctx, tx, mediaconf.OverrideDevice, n, mediaconf.Profile{Codecs: []string{"ulaw"}})
		})
		noOpus := false
		want := func(step string, ph prov.Phone, codecs ...string) {
			t.Helper()
			p, err := svc.Profile(f.ctx, set, ph)
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			if !slices.Equal(p.Codecs, codecs) {
				t.Errorf("%s: the phone gets %v, want %v", step, p.Codecs, codecs)
			}
			// What Asterisk gets for the same device
			m := pbx.Model{Asterisk: astconf.Config{Devices: []astconf.Device{{ID: ph.DeviceID, Transport: astconf.TransportUDP,
				Codecs: calling.DeviceCodecs(false)}}}}
			if err := (mediaconf.Part{DB: db, Sealer: f.calls}).Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			if noOpus {
				m.Asterisk = astconf.WithoutOpus(m.Asterisk) // as the link does
			}
			if got := codecsOf(m.Asterisk.Devices[0].Codecs); !slices.Equal(got, p.Codecs) {
				t.Errorf("%s: the endpoint takes %v, the phone offers %v", step, got, p.Codecs)
			}
		}
		deskPhones := func(p mediaconf.Profile) {
			f.tx(func(tx *store.Tx) error {
				return mediaconf.Save(f.ctx, tx, f.calls, mediaconf.Settings{Kinds: map[string]mediaconf.Profile{
					calling.DeviceDeskPhone: mediaconf.Defaults()[calling.DeviceDeskPhone].Over(p)}})
			})
		}
		want("defaults", follows, prov.CodecG722, prov.CodecPCMA, prov.CodecPCMU)
		want("a device's own codecs", keeps, prov.CodecPCMU)
		before, err := mediaconf.PhoneEndpoints(f.ctx, db, f.calls.Offer())
		if err != nil {
			t.Fatal(err)
		}
		deskPhones(mediaconf.Profile{Codecs: []string{"opus", "g722"}})
		want("desk phones on wideband", follows, prov.CodecOpus, prov.CodecG722)
		want("a device's own codecs", keeps, prov.CodecPCMU)
		after, err := mediaconf.PhoneEndpoints(f.ctx, db, f.calls.Offer())
		if err != nil {
			t.Fatal(err)
		}
		if got := mediaconf.ChangedPhones(before, after); !slices.Equal(got, []string{follows.ID}) {
			t.Errorf("phones to resync: %v, want only %s", got, follows.ID)
		}
		// While Asterisk has no Opus module, neither the phone's file nor
		// its endpoint names Opus (#2650)
		f.calls.SetOffer(func() astconf.Offer { return astconf.Offer{UDP: true, TCP: true, TLS: true, NoOpus: true} })
		noOpus = true
		want("no Opus module", follows, prov.CodecG722)
		without, err := mediaconf.PhoneEndpoints(f.ctx, db, f.calls.Offer())
		if err != nil {
			t.Fatal(err)
		}
		if got := mediaconf.ChangedPhones(after, without); !slices.Equal(got, []string{follows.ID}) {
			t.Errorf("phones to resync without Opus: %v, want only %s", got, follows.ID)
		}
		deskPhones(mediaconf.Profile{Codecs: []string{"opus"}, SRTP: mediaconf.Required, TLS: mediaconf.Required})
		want("held to emergency calls", follows, prov.CodecG722, prov.CodecPCMA, prov.CodecPCMU)
	})
}
