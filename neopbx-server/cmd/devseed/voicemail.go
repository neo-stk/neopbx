package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// mediaDir is the server's media folder, where the seeded voicemail
// messages, greetings and faxes go; run sets it from the server's
// settings. Empty (the tests), voicemail puts its files next to the
// secrets folder and the seeded faxes keep no files.
var mediaDir string

// VoicemailPINFile holds the PIN of the owner's box for the dial-in menu.
const VoicemailPINFile = "voicemail_pin"

// voicemailPIN is the seeded PIN of e2e_owner's box.
const voicemailPIN = "4826"

// spoken is a few seconds of a speech-like sound: a buzz with harmonics
// whose loudness rises and falls like syllables, so the player in the
// console has something to show.
func spoken(seconds float64, pitch float64) []byte {
	const rate = 8000
	n := int(seconds * rate)
	pcm := make([]int16, n)
	for i := range pcm {
		t := float64(i) / rate
		v := 0.0
		for h := 1; h <= 5; h++ {
			v += math.Sin(2*math.Pi*pitch*float64(h)*t) / float64(h)
		}
		v *= 0.25 * (0.5 + 0.5*math.Sin(2*math.Pi*3.3*t-math.Pi/2))
		pcm[i] = int16(math.Round(v * 32767))
	}
	return audio.WAVFromPCM(rate, pcm)
}

// seedVoicemail gives every extension its box, makes the shared box of
// Support with two members, leaves messages in three boxes, records a
// greeting for the owner and sets the owner's PIN.
func seedVoicemail(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	dir := mediaDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(filepath.Clean(s.secrets)), "media")
	}
	set := voicemail.DefaultSettings()
	set.Callback = true
	set.RetentionDays = 365
	if err := voicemail.SaveSettings(ctx, tx, set, s.now); err != nil {
		return "", err
	}
	if _, err := voicemail.EnsureBoxes(ctx, tx, set.DefaultDelivery, s.now); err != nil {
		return "", err
	}
	files, err := voicemail.NewFiles(dir)
	if err != nil {
		return "", err
	}
	shared, err := voicemail.CreateShared(ctx, tx, voicemail.SharedInput{Number: "690", Name: "Support mailbox", DepartmentID: s.departments["Support"],
		Delivery: voicemail.DeliveryNotify}, s.now)
	if err != nil {
		return "", err
	}
	sharedBox, err := voicemail.GetBox(ctx, tx, shared)
	if err != nil {
		return "", err
	}
	members := []int64{s.extensions["300"], s.extensions["301"]}
	if err := voicemail.UpdateBox(ctx, tx, sharedBox, voicemail.Patch{Members: &members}, nil, s.now); err != nil {
		return "", err
	}
	box := func(number string) (voicemail.Box, error) {
		return voicemail.BoxOfExtension(ctx, tx, s.extensions[number])
	}
	owner, err := box("200")
	if err != nil {
		return "", err
	}
	user, err := box("301")
	if err != nil {
		return "", err
	}
	ext := func(number string) *int64 { id := s.extensions[number]; return &id }
	type msg struct {
		box     voicemail.Box
		number  string
		name    string
		ext     *int64
		ago     time.Duration
		seconds float64
		heard   bool
	}
	plan := []msg{
		{owner, "+493023125017", "Lena Brandt", nil, 40 * time.Minute, 14, false},
		{owner, "202", "Reception", ext("202"), 3 * time.Hour, 6, false},
		{owner, "", "", nil, 26 * time.Hour, 9, true},
		{owner, "+493023125044", "Malte Ostermann", nil, 5 * 24 * time.Hour, 21, true},
		{user, "+493023125061", "Ines Kowalski", nil, 2 * time.Hour, 11, false},
		{user, "300", "Support", ext("300"), 50 * time.Hour, 7, true},
		{sharedBox, "+493023125078", "Tobias Reuter", nil, 25 * time.Minute, 17, false},
		{sharedBox, "+493023125083", "Greta Albers", nil, 4 * time.Hour, 12, false},
	}
	for i, m := range plan {
		data := spoken(m.seconds, 140+float64(i%4)*30)
		at := s.now.Add(-m.ago)
		if _, err := files.PutMessage(ctx, tx, m.box, voicemail.SeedMessage{CallerNumber: m.number, CallerName: m.name, CallerExtensionID: m.ext,
			ReceivedAt: at, WAV: data, Heard: m.heard}); err != nil {
			return "", err
		}
	}
	conv, err := media.Convert(ctx, spoken(4, 180))
	if err != nil {
		return "", err
	}
	folder, err := files.WriteGreeting(conv, spoken(4, 180))
	if err != nil {
		return "", err
	}
	if _, err := voicemail.PutGreeting(ctx, tx, owner.ID, voicemail.GreetingUnavailable, folder, conv.Ext, voicemail.SourceUpload,
		conv.Encoded.DurationMS, 0, s.now); err != nil {
		return "", err
	}
	pins, err := voicemail.NewPINs(s.serverSecret)
	if err != nil {
		return "", err
	}
	hash, err := pins.Hash(voicemailPIN)
	if err != nil {
		return "", err
	}
	if err := voicemail.SetPINHash(ctx, tx, owner.ID, hash, s.now); err != nil {
		return "", err
	}
	if err := writeSecret(filepath.Join(s.secrets, VoicemailPINFile), voicemailPIN); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.voicemail_seeded", TargetType: "voicemail_box",
		Details: map[string]any{"messages": len(plan), "shared_boxes": 1}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d messages in three boxes, the shared box 690 of Support, a greeting of 200", len(plan)), nil
}
