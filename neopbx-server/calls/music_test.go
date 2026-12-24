//go:build calls

package calls_test

import (
	"context"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
)

// lobbyHz is the tone of the uploaded class: no tone of the phone farm and
// not in the default class's chord, so the other side hears which class
// plays.
const lobbyHz = 1000

// An upload converted the way the music routes do it plays as the class
// of the phone that holds, not the default class.
func TestHoldPlaysTheUploadedClassOfTheHoldingPhone(t *testing.T) {
	t.Parallel()
	const rate = 16000
	tone := make([]float64, 4*rate)
	for i := range tone {
		tone[i] = 0.4 * math.Sin(2*math.Pi*lobbyHz*float64(i)/rate)
	}
	enc, err := music.Convert(context.Background(), audio.WAV(audio.Signal{Rate: rate, Samples: tone}))
	must(t, err)
	files := map[string][]byte{}
	for format, data := range enc.Files {
		files["neopbx/moh/class-1/001-lobby."+format] = data
	}
	pbx := calls.Start(t, calls.Setup{
		Extensions: aliceAndBob(),
		Uploads:    []sandbox.Upload{{Dir: "/var/lib", Files: files}},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.MusicOnHold = append(cfg.MusicOnHold, astconf.MusicOnHoldClass{Name: "lobby", Directory: "/var/lib/neopbx/moh/class-1", Sort: "alpha"})
			for i := range cfg.Devices {
				if cfg.Devices[i].ID == "a1" {
					cfg.Devices[i].MusicOnHold = "lobby"
				}
			}
			return nil
		},
	})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	must(t, out.Hold(ctx))
	must(t, in.Hears(ctx, lobbyHz))
	must(t, out.Resume(ctx))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// A device that cannot meet a required media setting is held to emergency
// calls (package mediaconf): its endpoint sits in the failsafe's context,
// so an emergency call still reaches the emergency services and every
// other number is refused, with the engine running.
func TestDeviceHeldToEmergencyCallsStillReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Extensions[0].Devices[0].EmergencyCallerID = aliceEmergencyCallerID
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "a1" {
				cfg.Devices[i].EmergencyOnly = true
			}
		}
		return nil
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.Context()
	a1 := pbx.Phone("a1")
	refused, err := a1.Dial(ctx, "202")
	must(t, err)
	if code, err := refused.WaitFailed(ctx); err != nil || code < 400 {
		t.Fatalf("a call to an extension: %d %v", code, err)
	}
	out, err := a1.Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() })
	must(t, err)
	if sim.Number != "112" || sim.CallerNumber != aliceEmergencyCallerID {
		t.Errorf("the emergency sink saw %+v", sim)
	}
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	// Neither call entered the engine: no journal record.
	if recs := pbx.Journal.All(); len(recs) != 0 {
		t.Errorf("the engine saw %d calls", len(recs))
	}
	pbx.AssertIdle(ctx)
}

// A parked caller hears the music of the slot's department when the slot
// has no class of its own (#455): the class comes from the parking store
// as the server reads it.
func TestAParkedCallHearsItsDepartmentsMusic(t *testing.T) {
	t.Parallel()
	const rate = 16000
	tone := make([]float64, 4*rate)
	for i := range tone {
		tone[i] = 0.4 * math.Sin(2*math.Pi*lobbyHz*float64(i)/rate)
	}
	enc, err := music.Convert(context.Background(), audio.WAV(audio.Signal{Rate: rate, Samples: tone}))
	must(t, err)
	files := map[string][]byte{}
	for format, data := range enc.Files {
		files["neopbx/moh/class-1/001-lobby."+format] = data
	}
	ctx0 := context.Background()
	db := storetest.Migrated(t)
	cs, err := calling.New(db, "test-only-server-secret-of-some-length")
	must(t, err)
	ps := parking.For(cs)
	dept, err := access.DefaultDepartment(ctx0, db)
	must(t, err)
	must(t, db.InTx(ctx0, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx0, `INSERT INTO department_music (department_id, class, updated_at) VALUES (?, ?, ?)`,
			dept, "fernhill-sales", store.TimeValue(time.Now())); err != nil {
			return err
		}
		_, err := ps.Create(ctx0, tx, parking.Slot{DepartmentID: strconv.FormatInt(dept, 10), Number: "700", Name: "Front desk",
			TimeoutSeconds: 60, Capacity: 1})
		return err
	}))
	ps.Changed()
	list, err := ps.ParkSlots(ctx0)
	must(t, err)
	if len(list) != 1 || list[0].MusicClass != "fernhill-sales" {
		t.Fatalf("slots %+v", list)
	}
	// The farm's extensions have no department: the slot is everyone's.
	list[0].DepartmentID = ""
	slots := engine.StaticParkSlots(list)
	pbx := calls.Start(t, calls.Setup{
		Extensions: aliceBobCarol(),
		Uploads:    []sandbox.Upload{{Dir: "/var/lib", Files: files}},
		Resolve: func(n string) (engine.Destination, bool) {
			ref, ok := engine.ResolveParkNumber(n, engine.DefaultParkCodes, slots)
			return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: n}, ok
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.MusicOnHold = append(cfg.MusicOnHold, astconf.MusicOnHoldClass{Name: "fernhill-sales", Directory: "/var/lib/neopbx/moh/class-1", Sort: "alpha"})
			return nil
		},
		Engine: func(_ *calls.PBX, c *engine.Config) { c.Parking = &engine.Parking{Source: slots} },
	})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	must(t, in.Transfer(ctx, "700"))
	if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("bob's park: %d %v", code, err)
	}
	must(t, in.WaitEnded(ctx))
	must(t, out.Hears(ctx, lobbyHz))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}
