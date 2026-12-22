//go:build calls

package calls_test

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Announcements, prompt sets, uploaded MP3 greetings and dial by name
// through the real Asterisk, with the server's own prompt library: each
// recording is a tone, in the formats the server writes an upload in, so a
// caller hears which one plays.

const mediaDir = "/var/lib/neopbx/media/custom"

// recordings are tones as uploaded recordings: name to frequency.
func recordings(tones map[string]float64) map[string][]byte {
	files := map[string][]byte{}
	for name, hz := range tones {
		s := make([]float64, 3*16000)
		for i := range s {
			s[i] = 0.3 * math.Sin(2*math.Pi*hz*float64(i)/16000)
		}
		for f, b := range audio.Encode(audio.Signal{Rate: 16000, Samples: s}).Files {
			files["neopbx/media/custom/"+name+"/sound."+f] = b
		}
	}
	return files
}

func recorded(name string) string { return mediaDir + "/" + name + "/sound" }

// librarySetup is ivrSetup with the menus speaking from lib.
func librarySetup(menus menuStore, lib *prompts.Library, resolver func(*ivr.Resolver), change func(r *engine.Routing)) calls.Setup {
	s := ivrSetup(menus, change)
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		r := &ivr.Resolver{Menus: menus, Speaker: ivr.PromptSpeaker{Library: lib}, Recordings: &ivr.Recordings{Dir: mediaDir},
			Extensions: func(context.Context) ([]engine.Extension, error) {
				var out []engine.Extension
				for _, u := range outsideUsers() {
					out = append(out, engine.Extension{ID: u.ID, Number: u.Number, Name: u.Name, DepartmentID: u.DepartmentID})
				}
				return out, nil
			}}
		resolver(r)
		dests.Register(ivr.Kind, r)
		cfg.Destinations = dests
		cfg.Directory = menuDirectory{Directory: cfg.Directory, menus: menus}
	}
	return s
}

func putMedia(t *testing.T, pbx *calls.PBX, files map[string][]byte) {
	t.Helper()
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
}

// On a holiday an outside caller hears the holiday's announcement, then the
// menu in its own prompt set's voice, and key 1 leads to a menu whose
// greeting was uploaded as an MP3 file.
func TestAHolidaysAnnouncementTheMenusPromptSetAndAnMP3Greeting(t *testing.T) {
	t.Parallel()
	holiday, voice := phonefarm.Tones[6], phonefarm.Tones[5]
	lib := prompts.NewLibrary(prompts.MustLoad())
	lib.SetAnnouncements(map[string]prompts.Announcement{"7": {DepartmentID: "1", Files: map[string]string{"": recorded("holiday")}}})
	lib.SetCustom(map[prompts.CustomKey]string{{Set: 3, Language: "en", Sound: "ivr.welcome"}: recorded("voice")})

	main := salesMenu()
	main.PromptSetID, main.ScheduleID = "3", "office"
	main.Options = []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Destination: &calling.Destination{Kind: ivr.Kind, ID: "2"}}}
	sub := salesMenu()
	sub.ID, sub.Number = 2, "501"
	sub.Greetings = []ivr.Greeting{{HasRecording: true}}

	pbx := calls.Start(t, librarySetup(menuStore{1: main, 2: sub}, lib, func(r *ivr.Resolver) {
		r.HolidayPrompt = func(context.Context, string, time.Time) string { return prompts.AnnouncementKey("7") }
	}, func(r *engine.Routing) { r.Hours = fixedHours{"office": engine.HoursHoliday} }))
	files := recordings(map[string]float64{"holiday": holiday, "voice": voice})
	upload, err := os.ReadFile("testdata/tone-440.mp3")
	must(t, err)
	greeting, err := ivr.Convert(context.Background(), upload)
	must(t, err)
	files["neopbx/media/custom/ivr-2-default.wav"] = greeting
	putMedia(t, pbx, files)

	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, holiday))
	must(t, out.Hears(ctx, voice))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.Hears(ctx, 440))
	// Bob's key on the second menu still works behind the greeting
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

// An outside caller spells a last name both people have, hears who fits,
// Alice by the name she recorded, goes on to Bob and talks to him.
func TestAnOutsideCallerDialsByName(t *testing.T) {
	t.Parallel()
	ask, alice, choose := phonefarm.Tones[6], phonefarm.Tones[5], phonefarm.Tones[4]
	lib := prompts.NewLibrary(prompts.MustLoad())
	custom := map[prompts.CustomKey]string{}
	for _, s := range lib.Catalogue.PromptSounds("directory.instructions", "en") {
		custom[prompts.CustomKey{Set: 3, Language: "en", Sound: s.ID}] = recorded("ask")
	}
	for _, key := range []string{"directory.choose", "directory.extension_is"} {
		for _, s := range lib.Catalogue.PromptSounds(key, "en") {
			custom[prompts.CustomKey{Set: 3, Language: "en", Sound: s.ID}] = recorded("choose")
		}
	}
	for _, s := range lib.Catalogue.Sounds("en") {
		if strings.HasPrefix(s.ID, "say.") {
			custom[prompts.CustomKey{Set: 3, Language: "en", Sound: s.ID}] = recorded("choose")
		}
	}
	lib.SetCustom(custom)
	m := salesMenu()
	m.PromptSetID, m.Greetings = "3", nil
	m.Options = []ivr.Option{{Key: "1", Action: ivr.ActionDialByName}}
	pbx := calls.Start(t, librarySetup(menuStore{1: m}, lib, func(r *ivr.Resolver) {
		r.Hidden = func(context.Context) (map[string]bool, error) { return nil, nil }
		r.RecordedName = func(id string) string {
			if id == "alice" {
				return "sound:" + recorded("alice")
			}
			return ""
		}
	}, nil))
	putMedia(t, pbx, recordings(map[string]float64{"ask": ask, "alice": alice, "choose": choose}))

	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.Hears(ctx, ask))
	must(t, out.SendDTMF(ctx, "392")) // EXAmple
	must(t, out.Hears(ctx, alice))
	must(t, out.SendDTMF(ctx, "2"))
	must(t, out.Hears(ctx, choose))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := ivrSegment(t, rec); seg.Result != ivr.ResultByName || seg.Detail != "1,202" {
		t.Errorf("segment %+v", seg)
	}
	if rang(rec, "a1") {
		t.Error("Alice's phone rang")
	}
	pbx.AssertIdle(ctx)
}
