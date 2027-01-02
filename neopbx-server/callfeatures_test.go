package main

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The prompts parking, conference rooms and hot desking speak are in the
// catalogue in English and German, so the sound packs have them.
func TestThePromptsOfParkingConferencesAndHotDeskingExist(t *testing.T) {
	cat, err := prompts.Load()
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{
		"park.empty",
		"conference.enter_pin", "conference.wrong_pin", "conference.record_name", "conference.joined", "conference.alone",
		"conference.others", "conference.wait_for_host", "conference.person_joined", "conference.person_left",
		"conference.muted", "conference.unmuted", "conference.locked", "conference.full", "conference.ended", "conference.not_open",
		"phone.hotdesk_in", "phone.hotdesk_out", "phone.hotdesk_refused",
		"voicemail.enter_pin", "voicemail.wrong_pin", "voicemail.enter_mailbox",
		"tone.join", "tone.leave", "tone.confirm",
	}
	for _, k := range keys {
		for _, lang := range []string{"en", "de"} {
			if !cat.Has(k, lang) {
				t.Errorf("%s has no %s text", k, lang)
			}
		}
	}
}

// The live state sees a shared desk phone as the device of whoever is
// logged in at it, as the engine does.
func TestTheLiveStateSeesASharedPhoneAsItsPerson(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	const secret = "test-only-server-secret-of-some-length"
	calls, err := calling.New(db, secret)
	if err != nil {
		t.Fatal(err)
	}
	f := &callFeatures{parking: parking.For(calls), rooms: conferences.For(calls), desks: hotdesk.For(calls)}
	if err := f.desks.UseSecret(secret); err != nil {
		t.Fatal(err)
	}
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var home, alice, desk int64
	yes, pin := true, "8264"
	err = db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if home, err = calls.CreateExtension(ctx, tx, calling.Extension{Number: "290", DepartmentID: dept, Name: "Hot desk", Enabled: true}); err != nil {
			return err
		}
		if alice, err = calls.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true}); err != nil {
			return err
		}
		if desk, _, err = calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: home, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true}); err != nil {
			return err
		}
		if _, err = f.desks.Enable(ctx, tx, desk, "", ""); err != nil {
			return err
		}
		if err = f.desks.SaveUser(ctx, tx, alice, &yes, &pin); err != nil {
			return err
		}
		_, err = f.desks.Login(ctx, tx, desk, alice)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	calls.Changed()
	f.desks.Invalidate()
	d, err := f.liveLookup(calls.Directory()).DeviceByResource(ctx, "dev-"+strconv.FormatInt(desk, 10))
	if err != nil || d.ExtensionID != strconv.FormatInt(alice, 10) {
		t.Fatalf("the live state sees the phone as %+v (%v), want alice's", d, err)
	}
}

// What the engine's parts say is in the language the caller chose in a menu
// or a call flow, before the server's, which may change while it runs.
func TestTheSpeakerTakesTheCallersLanguage(t *testing.T) {
	lib := prompts.NewLibrary(prompts.MustLoad())
	lib.SetAnnouncements(map[string]prompts.Announcement{"1": {Files: map[string]string{"de": "/a/de", "en": "/a/en"}}})
	server := "de"
	speak := speaker(lib, func() string { return server })
	hears := func(what, want string, call *engine.Call) {
		t.Helper()
		media, err := speak(call, engine.Say{Key: "announcement.1"})
		if err != nil || len(media) != 1 || !strings.Contains(media[0], want) {
			t.Errorf("%s hears %v, %v", what, media, err)
		}
	}
	chose := &engine.Call{}
	chose.SetValue(engine.ValueLanguage, "en")
	hears("a caller who chose English", "/a/en", chose)
	hears("a caller who chose none", "/a/de", &engine.Call{})
	server = "en"
	hears("a caller after the server's language changed", "/a/en", &engine.Call{})
}
