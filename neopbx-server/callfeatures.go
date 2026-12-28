package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// callFeatures are parking, conference rooms, hot desking and doors: their stores
// (the same ones the routes use), the engine's side and Asterisk's parts.
type callFeatures struct {
	parking *parking.Store
	rooms   *conferences.Store
	desks   *hotdesk.Store
	doors   *doors.Store
	speak   engine.Speaker
	bus     *events.Bus
	// calls is the call engine once it runs, for the scheduled conferences.
	calls func() conferences.Caller
	// recorder makes the recorder of a conference room.
	recorder func() engine.ConferenceCompanion
	// onsite tells the people on site about emergency calls (tellOnSite).
	onsite *onsite.Notifier
	// locations are where the phones are, for the emergency calls that say so.
	locations *onsite.Locations
}

// newCallFeatures makes the features of a calling store. The PINs of rooms
// and desks are hashed with a key made from the server secret; the
// prompts come from the library in the server's default language, then
// English.
func newCallFeatures(cfg *config.Config, db *store.DB, calls *calling.Store, secret string, bus *events.Bus, lib *prompts.Library, registry *jobs.Registry) (*callFeatures, error) {
	f := &callFeatures{parking: parking.For(calls), rooms: conferences.For(calls), desks: hotdesk.For(calls), doors: doors.For(calls), bus: bus, onsite: &onsite.Notifier{}}
	if err := f.rooms.UseSecret(secret); err != nil {
		return nil, err
	}
	if err := f.desks.UseSecret(secret); err != nil {
		return nil, err
	}
	if err := f.doors.UseSecret(secret); err != nil {
		return nil, err
	}
	f.desks.UseBus(bus)
	f.speak = speaker(lib, cfg.DefaultLanguage)
	// What the engine asks these stores is read again in the background after
	// each change, so no call waits for the database, an emergency call least
	// of all (#2927).
	f.locations = onsite.NewLocations(db)
	calls.OnChange(f.locations.Changed)
	registry.Add("emergency locations", f.locations.KeepCurrent)
	registry.Add("park slots", f.parking.KeepCurrent)
	registry.Add("conference rooms", f.rooms.KeepCurrent)
	registry.Add("hot desks", f.desks.KeepCurrent)
	// Shared phones log out at their logout time.
	registry.Add("hot desk logout", f.desks.RunAutoLogout)
	// Scheduled rooms call their people when they open.
	registry.Add("conference calls", func(ctx context.Context) {
		f.rooms.RunCallOuts(ctx, func() conferences.Caller {
			if f.calls == nil {
				return nil
			}
			return f.calls()
		})
	})
	return f, nil
}

// codesChanged reads the dial codes again after a change in the feature
// code table, which keeps the parking and hot desking codes.
func (f *callFeatures) codesChanged() {
	f.parking.Invalidate()
	f.desks.Invalidate()
}

// speaker turns the engine's prompts into media from the library.
func speaker(lib *prompts.Library, lang string) engine.Speaker {
	if lib == nil {
		return nil
	}
	return func(c *engine.Call, items ...engine.Say) ([]string, error) {
		list := make([]prompts.Item, 0, len(items))
		for _, it := range items {
			vars := map[string]prompts.Value{}
			for k, n := range it.Numbers {
				vars[k] = prompts.Number(n)
			}
			for k, d := range it.Digits {
				vars[k] = prompts.Digits(d)
			}
			for k, n := range it.Phones {
				vars[k] = prompts.Phone(n)
			}
			for k, m := range it.Media {
				vars[k] = prompts.Media(m)
			}
			list = append(list, prompts.Say(it.Key, vars))
		}
		// What the caller chose in a menu or a call flow comes first
		p := prompts.Player{Library: lib, Languages: prompts.Languages(c.StringValue(engine.ValueLanguage), "", "", lang), Now: time.Now,
			Department: c.DepartmentID(), Extension: c.Record().From.ExtensionID, Company: c.CompanyOf(c.DepartmentID())}
		return p.Media(list...)
	}
}

// discordSound reads an announcement as a sound for a Discord voice channel.
func discordSound(lib *prompts.Library, lang string) func(string) ([]int16, error) {
	return func(key string) ([]int16, error) {
		path, ok := lib.Recording(key, lang)
		if !ok {
			return nil, fmt.Errorf("the announcement %s has no recording", key)
		}
		data, err := os.ReadFile(path + "." + audio.FormatSLN16)
		if err != nil {
			return nil, err
		}
		return audio.ReadSLN(data), nil
	}
}

// directory wraps the engine's directory: shared phones follow who is
// logged in, and the numbers and codes of slots and rooms resolve.
func (f *callFeatures) directory(inner engine.Directory) engine.Directory {
	return f.rooms.Directory(f.parking.Directory(f.desks.Directory(inner)))
}

// liveLookup is the directory the live state reads devices through: a
// shared phone counts for the person logged in at it, as in the engine.
// The trunks come from inner.
func (f *callFeatures) liveLookup(inner routingDirectory) live.Lookup {
	return liveDirectory{Directory: f.desks.Directory(inner), inner: inner}
}

// routingDirectory is the calling store's directory, which also knows the
// trunks.
type routingDirectory interface {
	engine.Directory
	Routing(ctx context.Context) (*engine.Routing, error)
	Holder(ctx context.Context, extensionID string, at time.Time) (int64, error)
}

type liveDirectory struct {
	engine.Directory
	inner routingDirectory
}

func (d liveDirectory) Routing(ctx context.Context) (*engine.Routing, error) {
	return d.inner.Routing(ctx)
}

func (d liveDirectory) Holder(ctx context.Context, extensionID string, at time.Time) (int64, error) {
	return d.inner.Holder(ctx, extensionID, at)
}

// addParts adds the parts of the features to Asterisk's configuration,
// after core calling's and presence's.
func (f *callFeatures) addParts(source *pbx.SettingsSource) {
	source.Add(f.parking.Part())
	source.Add(f.desks.Part())
	source.Add(f.doors.Part())
}

// tune gives the engine parking, the rooms and the hot desking code.
func (f *callFeatures) tune(c *engine.Config) {
	c.Directory = f.directory(c.Directory)
	f.doors.Tune(c)
	if c.Destinations == nil {
		ring := c.RingTimeout
		if ring <= 0 {
			ring = 30 * time.Second // the engine's default
		}
		c.Destinations = engine.NewDestinations(ring)
	}
	f.desks.Register(c.Destinations, f.speak)
	c.Parking = f.parking.Engine(f.bus, f.speak)
	c.Conferences = f.rooms.Engine(f.bus, f.speak)
	c.Conferences.Companion = f.recorder
}
