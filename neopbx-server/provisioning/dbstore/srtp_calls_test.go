//go:build calls

package dbstore

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestAPhoneProvisionedWithRequiredSRTPCallsAPlainPhone sets desk phones
// to require SRTP in the media settings (#436). The endpoint in Asterisk
// comes from the media settings' part, the phone from its provisioned
// Snom file: the file says TLS and SRTP mandatory, the farm phone that
// follows it offers and accepts only RTP/SAVP, and its call to a phone on
// plain RTP carries audio both ways through Asterisk.
func TestAPhoneProvisionedWithRequiredSRTPCallsAPlainPhone(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	callStore, err := calling.New(db, testSecret)
	must(t, err)
	phones, err := New(db, callStore, testSecret)
	must(t, err)
	dept, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	var devID int64
	var password string
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		ext, err := callStore.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true})
		if err != nil {
			return err
		}
		devID, password, err = callStore.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone,
			Transport: string(astconf.TransportTLS), Enabled: true})
		if err != nil {
			return err
		}
		phone := mediaconf.Defaults()[calling.DeviceDeskPhone]
		phone.SRTP, phone.TLS = mediaconf.Required, mediaconf.Required
		return mediaconf.Save(ctx, tx, callStore, mediaconf.Settings{Kinds: map[string]mediaconf.Profile{calling.DeviceDeskPhone: phone}})
	}))
	dev := strconv.FormatInt(devID, 10)
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			// SRTP gives Asterisk its TLS listener and the device TLS; the
			// media settings decide the encryption below
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: dev, Offline: true, Password: password, SRTP: true}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			for i := range cfg.Devices {
				if cfg.Devices[i].ID == dev {
					cfg.Devices[i].SRTP, cfg.Devices[i].SRTPOptional = false, false
				}
			}
			m := pbx.Model{Asterisk: *cfg}
			if err := (mediaconf.Part{DB: db, Sealer: callStore}).Fill(ctx, &m); err != nil {
				return err
			}
			*cfg = m.Asterisk
			for _, d := range cfg.Devices {
				if d.ID == dev && (!d.SRTP || d.EmergencyOnly) {
					t.Errorf("the media settings left the endpoint without required SRTP: %+v", d)
				}
			}
			return nil
		},
	})

	set := prov.DefaultSettings()
	set.SIPHost = p.Asterisk.IP
	set.Codecs = []string{prov.CodecPCMU, prov.CodecPCMA}
	svc, err := prov.NewService(phones, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
	must(t, err)
	now := time.Now().UTC()
	ph, err := phones.CreatePhone(ctx, prov.Phone{MAC: "000413aabb03", Model: "snom-d385", DeviceID: dev, CreatedAt: now, UpdatedAt: now})
	must(t, err)
	files, err := svc.Preview(ctx, set, ph)
	must(t, err)
	var body string
	for _, f := range files {
		if strings.Contains(f.Content, "<user_outbound") {
			body = f.Content
		}
	}
	if body == "" {
		t.Fatalf("no file of the phone has its account: %+v", files)
	}
	hostport, transport, _ := strings.Cut(snomSetting(t, body, "user_outbound"), ";transport=")
	if transport != "tls" || snomSetting(t, body, "user_srtp") != "on" || snomSetting(t, body, "user_savp") != "mandatory" {
		t.Fatalf("the phone's file: transport %s, user_srtp %s, user_savp %s", transport,
			snomSetting(t, body, "user_srtp"), snomSetting(t, body, "user_savp"))
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(p.TLSCertificate())
	alice := p.Farm.Phone(astconf.DeviceEndpoint(dev), phonefarm.Password(password), phonefarm.DisplayName("Alice Example"),
		phonefarm.Configure(func(c *phonefarm.Config) {
			c.Registrar, c.Transport, c.Media = hostport, phonefarm.TLS, phonefarm.SDESSRTP
			c.TLSConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		}))
	ctxCall := p.Context()
	must(t, alice.Register(ctxCall))
	bob := p.Phone("b1")
	out, err := alice.Dial(ctxCall, "202")
	if err != nil {
		calls.Explain(t)
		t.Fatal(err)
	}
	in, err := bob.WaitCall(ctxCall)
	must(t, err)
	must(t, in.Answer(ctxCall))
	must(t, out.WaitAnswered(ctxCall))
	must(t, out.HearsOnly(ctxCall, bob.Tone()))
	must(t, in.HearsOnly(ctxCall, alice.Tone()))
	if !strings.Contains(alice.Log(), "RTP/SAVP") {
		t.Error("alice's call was not encrypted")
	}
	must(t, out.Hangup(ctxCall))
	must(t, in.WaitEnded(ctxCall))
	must(t, alice.Unregister(ctxCall))
}

// TestAPhoneOnTLSWithoutTheServersCertificateCallsTheEmergencyServices
// runs a provisioned phone whose device is set to TLS on a server that
// does not offer SIP over TLS, with desk phones set to require SRTP
// (#2573). The device is not left out of Asterisk: it runs on UDP, the
// phone's file says UDP and SRTP off, and because the keys would travel
// in the clear the media settings hold it to emergency calls. A call to
// an extension is refused, an emergency call reaches the carrier
// simulator's emergency sink.
func TestAPhoneOnTLSWithoutTheServersCertificateCallsTheEmergencyServices(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	callStore, err := calling.New(db, testSecret)
	must(t, err)
	phones, err := New(db, callStore, testSecret)
	must(t, err)
	dept, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	var devID int64
	var password string
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		ext, err := callStore.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true})
		if err != nil {
			return err
		}
		devID, password, err = callStore.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone,
			Transport: string(astconf.TransportTLS), Enabled: true})
		if err != nil {
			return err
		}
		phone := mediaconf.Defaults()[calling.DeviceDeskPhone]
		phone.SRTP = mediaconf.Required
		return mediaconf.Save(ctx, tx, callStore, mediaconf.Settings{Kinds: map[string]mediaconf.Profile{calling.DeviceDeskPhone: phone}})
	}))
	dev := strconv.FormatInt(devID, 10)
	const callerID = "+493023125201"
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example",
				Devices: []calls.Device{{ID: dev, Offline: true, Password: password, EmergencyCallerID: callerID}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier: &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			if cfg.System.TLS.Enabled {
				t.Fatal("the test needs a server without SIP over TLS")
			}
			// The store says TLS; core calling's part writes the device
			// on a transport the server offers, and once the
			// configuration is applied the provisioning store reads the
			// same offer
			written := pbx.Model{Asterisk: *cfg}
			written.Asterisk.Devices = nil
			if err := callStore.Part().Fill(ctx, &written); err != nil {
				return err
			}
			callStore.Applied(written)
			for _, d := range written.Asterisk.Devices {
				for i := range cfg.Devices {
					if cfg.Devices[i].ID == d.ID {
						cfg.Devices[i].Transport = d.Transport
					}
				}
			}
			m := pbx.Model{Asterisk: *cfg}
			if err := (mediaconf.Part{DB: db, Sealer: callStore}).Fill(ctx, &m); err != nil {
				return err
			}
			*cfg = m.Asterisk
			for _, d := range cfg.Devices {
				if d.ID == dev && (d.Transport != astconf.TransportUDP || !d.EmergencyOnly || d.SRTP) {
					t.Errorf("the endpoint: transport %s, emergency only %v, SRTP %v", d.Transport, d.EmergencyOnly, d.SRTP)
				}
			}
			return nil
		},
	})

	set := prov.DefaultSettings()
	set.SIPHost = p.Asterisk.IP
	set.Codecs = []string{prov.CodecPCMU, prov.CodecPCMA}
	svc, err := prov.NewService(phones, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
	must(t, err)
	now := time.Now().UTC()
	ph, err := phones.CreatePhone(ctx, prov.Phone{MAC: "000413aabb04", Model: "snom-d385", DeviceID: dev, CreatedAt: now, UpdatedAt: now})
	must(t, err)
	files, err := svc.Preview(ctx, set, ph)
	must(t, err)
	var body string
	for _, f := range files {
		if strings.Contains(f.Content, "<user_outbound") {
			body = f.Content
		}
	}
	if body == "" {
		t.Fatalf("no file of the phone has its account: %+v", files)
	}
	hostport, transport, _ := strings.Cut(snomSetting(t, body, "user_outbound"), ";transport=")
	if transport != "udp" || snomSetting(t, body, "user_srtp") != "off" || snomSetting(t, body, "user_savp") != "off" {
		t.Fatalf("the phone's file: transport %s, user_srtp %s, user_savp %s", transport,
			snomSetting(t, body, "user_srtp"), snomSetting(t, body, "user_savp"))
	}
	alice := p.Farm.Phone(astconf.DeviceEndpoint(dev), phonefarm.Password(password), phonefarm.DisplayName("Alice Example"),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar, c.Transport = hostport, phonefarm.UDP }))
	ctxCall := p.Context()
	must(t, alice.Register(ctxCall))
	refused, err := alice.Dial(ctxCall, "202")
	must(t, err)
	if code, err := refused.WaitFailed(ctxCall); err != nil || code < 400 {
		t.Fatalf("a call to an extension: %d %v", code, err)
	}
	out, err := alice.Dial(ctxCall, "112")
	if err != nil {
		calls.Explain(t)
		t.Fatal(err)
	}
	must(t, out.WaitAnswered(ctxCall))
	sim, err := p.Carrier.WaitRecord(ctxCall, func(r carriersim.Record) bool { return r.Emergency() })
	must(t, err)
	if sim.Number != "112" || sim.CallerNumber != callerID {
		t.Errorf("the emergency sink saw %+v", sim)
	}
	must(t, out.HearsOnly(ctxCall, carriersim.EmergencyTone))
	must(t, out.Hangup(ctxCall))
	must(t, alice.Unregister(ctxCall))
}
