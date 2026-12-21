package dbstore

import (
	"context"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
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
		before, err := mediaconf.PhoneEndpoints(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		transport("tls")
		deskPhones(mediaconf.Profile{SRTP: mediaconf.Required, TLS: mediaconf.Required})
		want("desk phones require SRTP", "tls", prov.SRTPRequired, 5061)
		// Only the phone whose endpoint moved is told to fetch its files:
		// the other one, on UDP, is held and stays unencrypted
		after, err := mediaconf.PhoneEndpoints(f.ctx, db)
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
