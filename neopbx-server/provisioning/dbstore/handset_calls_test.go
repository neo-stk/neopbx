//go:build calls

package dbstore

import (
	"context"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestADECTHandsetWithItsOwnCodecAndTransportCalls: a Yealink W70B whose
// own device takes G.711 over TLS, with a second handset whose device
// takes only G.722 over UDP. The endpoint comes from the media settings'
// part; a farm phone that does what the base's file says for account 2
// registers and calls with audio both ways (#2574, #2602). With the
// base's codecs its endpoint would answer 488.
func TestADECTHandsetWithItsOwnCodecAndTransportCalls(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	callStore, err := calling.New(db, testSecret)
	must(t, err)
	phones, err := New(db, callStore, testSecret)
	must(t, err)
	dept, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	device := func(tx *store.Tx, number, transport, codec string) (string, string) {
		ext, err := callStore.CreateExtension(ctx, tx, calling.Extension{Number: number, DepartmentID: dept, Name: "Handset " + number, Enabled: true})
		must(t, err)
		id, password, err := callStore.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Handset", Kind: calling.DeviceDeskPhone,
			Transport: transport, Enabled: true})
		must(t, err)
		must(t, mediaconf.SetOverride(ctx, tx, "device", id, mediaconf.Profile{Codecs: []string{codec}}))
		return strconv.FormatInt(id, 10), password
	}
	var base, hand, password string
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		base, _ = device(tx, "201", "tls", "alaw")
		hand, password = device(tx, "203", "udp", "g722")
		return nil
	}))
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "hand", Number: "203", Name: "Handset 203", Devices: []calls.Device{{ID: hand, Offline: true, Password: password}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			m := pbx.Model{Asterisk: *cfg}
			if err := (mediaconf.Part{DB: db, Sealer: callStore}).Fill(ctx, &m); err != nil {
				return err
			}
			*cfg = m.Asterisk
			return nil
		},
	})
	set := prov.DefaultSettings()
	set.SIPHost = p.Asterisk.IP
	svc, err := prov.NewService(phones, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
	must(t, err)
	now := time.Now().UTC()
	ph, err := phones.CreatePhone(ctx, prov.Phone{MAC: "001565aabb70", Model: "yealink-w70b", DeviceID: base,
		Handsets: []prov.Handset{{Slot: 2, DeviceID: hand}}, CreatedAt: now, UpdatedAt: now})
	must(t, err)
	files, err := svc.Preview(ctx, set, ph)
	must(t, err)
	var body string
	for _, f := range files {
		body += f.Content
	}
	setting := func(name string) string {
		m := regexp.MustCompile(`(?m)^account\.2\.` + regexp.QuoteMeta(name) + ` = (.*)$`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("the base's file lacks account.2.%s", name)
		}
		return m[1]
	}
	// What the farm phone does is what the file says
	transport := map[string]phonefarm.Transport{"0": phonefarm.UDP, "1": phonefarm.TCP, "2": phonefarm.TLS}[setting("sip_server.1.transport_type")]
	var codecs []phonefarm.Codec
	for _, c := range []struct {
		name  string
		codec phonefarm.Codec
	}{{"g722", phonefarm.G722}, {"pcma", phonefarm.PCMA}, {"pcmu", phonefarm.PCMU}} {
		if setting("codec."+c.name+".enable") == "1" {
			codecs = append(codecs, c.codec)
		}
	}
	phone := p.Farm.Phone(setting("user_name"), phonefarm.Password(password), phonefarm.Codecs(codecs...),
		phonefarm.Configure(func(c *phonefarm.Config) {
			c.Registrar, c.Transport = setting("sip_server.1.address")+":"+setting("sip_server.1.port"), transport
		}))
	callCtx := p.Context()
	must(t, phone.Register(callCtx))
	bob := p.Phone("b1")
	out, err := phone.Dial(callCtx, "202")
	if err != nil {
		calls.Explain(t)
		t.Fatal(err)
	}
	in, err := bob.WaitCall(callCtx)
	must(t, err)
	must(t, in.Answer(callCtx))
	must(t, out.WaitAnswered(callCtx))
	must(t, out.HearsOnly(callCtx, bob.Tone()))
	must(t, in.HearsOnly(callCtx, phone.Tone()))
	must(t, out.Hangup(callCtx))
	must(t, in.WaitEnded(callCtx))
	must(t, phone.Unregister(callCtx))
}
