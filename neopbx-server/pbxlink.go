package main

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/simulated"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/ivrmenus"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// startPBX starts the link to Asterisk (package pbx) in the background:
// the first apply of Asterisk's configuration, the ARI connection and the
// call engine. It returns nil with NEOPBX_ASTERISK off. Only a password
// file that cannot be read or made stops the start; everything else is
// reported in GET /api/pbx/status while the console serves.
func startPBX(ctx context.Context, cfg *config.Config, db *store.DB, bus *events.Bus, mc *metrics.Collector,
	tlsSource pbx.TLSSource, calls *calling.Store, statuses *forwarding.Store, pres *presence.Service, sec *security.Service, registry *jobs.Registry,
	voice *prompts.Library, qs *queuestore.Service, hub *live.Hub, vm *voicemail.Service, push *notifications.Notifier, rec *recording.Service,
	feats *callFeatures, folder *media.Service, faxes *fax.Service, sup *supervisor.Service, points *routepoints.Runtime,
	flows *callflows.Runtime, mt *meetings.Service, widgets *widget.Service, lookups *lookup.Service, dsc *discordcalls.Service, texts *i18n.Bundle, readings *refresh.Readings) (*pbx.Service, error) {
	if !cfg.Asterisk {
		log.Printf("NEOPBX_ASTERISK is off: no link to Asterisk")
		return nil, nil
	}
	password, err := pbx.LoadARIPassword(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	var link pbx.Link
	var control pbx.Controller = pbx.NewControl(cfg.AsteriskControl)
	configDir := cfg.AsteriskConfigDir
	if cfg.AsteriskSimulated {
		link, control = simulated.New(simulatedPhones(db)), nil
		configDir = filepath.Join(cfg.DataDir, "asterisk-simulated")
		if err := os.MkdirAll(configDir, 0o750); err != nil {
			return nil, err
		}
		log.Printf("WARN: NEOPBX_ASTERISK_SIMULATED is on: calls run against an Asterisk simulated in memory, nothing reaches a phone")
	} else {
		client, err := ari.New(ari.Config{URL: cfg.AsteriskARIURL + "/ari", Username: astconf.ARIUser, Password: password})
		if err != nil {
			return nil, err
		}
		link = client
	}
	source := pbx.NewSettingsSource(func(ctx context.Context) (*config.Config, error) {
		saved, err := db.AllConfig(ctx)
		if err != nil {
			return nil, err
		}
		return config.Load(os.Getenv, saved)
	}, password)
	if tlsSource != nil {
		source.Add(pbx.TLSPart{Source: tlsSource})
		// A device set to TLS runs on UDP while Asterisk has no TLS
		// transport, in Asterisk and in its phone's file (#2573). The
		// store keeps the offer of the configuration Asterisk took
		// (OnApplied below); this is what it says before the first.
		calls.SetOffer(func() astconf.Offer {
			o := astconf.Defaults().System.Offers()
			_, _, o.TLS = tlsSource.AsteriskTLS()
			return o
		})
	} else {
		calls.SetOffer(func() astconf.Offer { return astconf.Defaults().System.Offers() })
	}
	// Core calling writes its devices, trunks and failsafe into the
	// configuration and gives the engine its directory and journal.
	source.Add(calls.Part())
	// Bridges to other phone systems are trunks of their own.
	source.Add(bridges.Part{DB: db, Sealer: calls})
	// Presence puts the hints into departments, adds the server's own
	// extension state and gives each device its subscribe scope.
	source.Add(pres.Part())
	// The media settings: codecs, SRTP, TLS, DTMF and NAT of each device
	// and trunk, STUN, TURN and the tone zone.
	source.Add(mediaconf.Part{DB: db, Sealer: calls})
	// The music on hold classes, and the class of each department's
	// devices.
	if folder != nil {
		source.Add(music.Part{S: music.New(db, folder)})
	}
	// The other devices suggest the music on hold class of the call
	// handling settings.
	source.Add(calls.MusicPart())
	// Fax writes its dialplan helpers and T.38 on analogue adapters.
	source.Add(faxes.Part())
	// The devices of remote sites reach Asterisk through the gateways'
	// relay: UDP, NAT helpers on, plain RTP (docs/sbc.md).
	source.Add(sites.Part{DB: db})
	// Parking slots get their BLF hints, shared phones follow who is
	// logged in at them.
	feats.addParts(source)
	// Queue login keys get a hint that follows the agent's login (#308).
	source.Add(qs.Part())
	// The address list becomes Asterisk's SIP ACL, after the trunks,
	// whose addresses it always permits; the manager interface reports
	// failed SIP requests (docs/security.md).
	secPart, faxSessions := securityPart(cfg, sec, password, registry)
	source.Add(secPart)
	// The guest slots of the live chat widgets' calls.
	if widgets != nil {
		source.Add(widget.Part{S: widgets})
	}
	// The failsafe's prompts, in the server's language (#232).
	source.Add(prompts.FailsafePart{Library: voice, Language: cfg.DefaultLanguage})
	journal := calling.NewJournal(db)
	// A journal that loses calls shows in the metrics (#286)
	mc.SetJournalSource(journal)
	registry.Add("call journal", journal.Run)
	// The directory reads the store again after each change in the
	// background, so the engine never waits for the database.
	registry.Add("call directory", calls.Directory().Run)
	// An extension rings by its status and forwarding rules, forwards may
	// reach outside numbers and "my mobile", and devices change their
	// status with dial codes. The pickup code is a dial code too. Ring
	// groups, paging groups and intercom are destination kinds of their
	// own; the intercom code reaches the engine through the directory. An
	// extension without a ring time of its own rings 30 seconds.
	dests := engine.NewDestinations(30 * time.Second)
	forwarding.Register(dests, forwarding.Options{Source: statuses})
	// Office hours, ring groups and IVR menus are read again in the
	// background after each change, like the directory, so the engine
	// never waits for the database (#383).
	registry.Add("office hours", calls.Schedules().Run)
	registry.Add("ring groups", ringgroups.For(calls).Run)
	// A member in do not disturb, or whose status ignores ring group
	// calls, is left out (#314)
	groups := &ringgroups.Runtime{Source: ringgroups.For(calls), Bus: bus, Availability: forwarding.GroupAvailability{Source: statuses}}
	// A desk phone is asked to answer a page or an intercom call the way its
	// maker names (#315)
	phoneModels, err := provisioning.LoadCatalog()
	if err != nil {
		return nil, err
	}
	phoneOf := phoneModelOf(ringgroups.For(calls), phoneModels)
	groups.VendorOf = func(deviceID string) string {
		if m := phoneOf(deviceID); m != nil {
			return m.VendorID
		}
		return ""
	}
	groups.Register(dests)
	dialCodes := engine.NewDialCodes(statuses)
	forwarding.RegisterFeatures(dialCodes, statuses, statuses.SetStatusByCode)
	forwarding.RegisterForwardCodes(dialCodes, feats.speak, statuses.SetForwardByCode)
	// Listen, whisper and barge by dial code (docs/supervisor.md).
	sup.Monitor.RegisterFeatures(dialCodes)
	// IVR menus are a destination kind of their own. Their prompts play
	// from the sound packs and prompt sets; without a library a menu plays
	// its uploaded greeting and takes keys.
	menus := ivr.New(db)
	calls.OnChange(menus.Invalidate)
	registry.Add("ivr menus", menus.Run)
	var speaker ivr.Speaker = ivr.RecordingsOnly
	if voice != nil {
		speaker = ivr.PromptSpeaker{Library: voice}
	}
	dests.Register(ivr.Kind, &ivr.Resolver{
		Menus: menus, Speaker: speaker,
		Recordings:      &ivr.Recordings{Dir: ivrmenus.GreetingsDir(cfg)},
		Extensions:      calls.Directory().Extensions,
		Hidden:          menus.Hidden,
		RecordedName:    vm.RecordedName,
		HolidayPrompt:   calls.Schedules().HolidayPrompt,
		DefaultLanguage: menus.DepartmentLanguage,

		NameSearchesPerDay: calls.Features().DialByNamePerDay,
	})
	// Call flows are a destination kind of their own (docs/call-flows.md).
	if flows != nil {
		flows.DefaultLanguage = menus.DepartmentLanguage
		dests.Register(callflows.Kind, flows)
	}
	dests.Register(schedules.KindOverride, &schedules.OverrideResolver{DB: db, Store: calls.Schedules(), Changed: calls.Changed})
	// Queues add their destination kinds and numbers, and run inside the
	// engine.
	qs.Manager.Register(dests)
	// A queue that rings agents' mobiles asks their status (#313)
	qs.Manager.SetMobile(forwarding.QueueMobile(statuses))
	// A status with push off reaches neither phone apps nor browsers (EXT-14)
	pushOff := forwarding.PushOff(statuses, time.Now)
	push.SetPushOff(pushOff)
	// Voicemail adds its destinations (a box, the dial-in menu) and dial
	// codes (the menu, leaving a message directly), and takes the calls
	// nobody answered and no forwarding rule took.
	vm.Register(dests)
	vm.RegisterDialCodes(dialCodes)
	// A refused call plays the prompt that says why before it ends.
	var refusals engine.Announcements
	if voice != nil {
		refusals = prompts.Refusals{Library: voice, DepartmentLanguage: menus.DepartmentLanguage, ServerLanguage: cfg.DefaultLanguage}
	}
	// Route points wait for an application of the call control API.
	points.Register(dests)
	// A fax box answers and receives a fax.
	dests.Register(engine.DestinationFax, faxes.Resolver())
	// Devices and trunks that cannot meet a required media setting take
	// emergency calls only. The engine routes with the directory's data,
	// those restrictions and the bridges.
	held := mediaconf.NewRestrictions(ctx, db, calls)
	calls.OnChange(held.Reload)
	// A device that needs TLS is held to emergency calls while it runs
	// on another transport (#2573)
	calls.OnOffer(func(astconf.Offer) { held.Reload() })
	routing := bridges.NewRouting(ctx, held.Routing(calls.Directory()), db)
	calls.OnChange(routing.Reload)
	// The states of extensions the bridges share (#445)
	var svc *pbx.Service
	shared := bridges.NewPresence(bridges.PresenceFromStore(db, calls), func() asterisk.Port {
		if svc == nil {
			return nil
		}
		return svc.Port()
	}, bridges.MemoryInStore(db))
	calls.OnChange(shared.Reload)
	pres.OnEntries(shared.SetEntries)
	// Callers reach video meetings through a destination kind of their
	// own, and Asterisk bridges them to LiveKit SIP (docs/meetings.md).
	dialIn := attachMeetings(mt, source, dests, voice, cfg)
	svc, err = pbx.New(pbx.Options{
		Announcements: refusals,
		Destinations:  dests,
		DialCodes:     dialCodes,
		Next:          vm.Next,
		Directory:     qs.Manager.Directory(groups.Directory(held.Directory(calls.Directory()))),
		// Fax detection marks the DIDs that listen for fax machines.
		Routing:  faxes.Routing(routing),
		Features: calls.Features(),
		// Lookup providers get a record of each call when it ends.
		Journal: lookups.Journal(journal),
		// The devices of an emergency call stay for the call back over a
		// restart
		KeptDevices: calls,
		ConfigDir:   configDir,
		Lookup:      astconf.NetLookup,
		HasRoute:    astconf.HasRoute,
		SendsFrom:   astconf.Source,
		Source:      source,
		Link:        link,
		Control:     control,
		Kept: func(ctx context.Context) map[string]time.Duration {
			return sipkeep.Parked(ctx, sipkeep.DefaultSocket)
		},
		Bus:     bus,
		Metrics: mc.Asterisk(),
		// The console's live events, presence and the web caller's push
		// all follow the engine's live state.
		Sink: sinks{hub, pres, push},
		Live: hub,
		Observe: func(ev asterisk.Event) {
			pres.Observe(ev)
			shared.Observe(ev)
			vm.Observe(ev)
			rec.Observe(ev)
		},
		// An Asterisk older than this server expects goes into the event
		// log once per start (P159); Admin Home shows it while it lasts.
		Outdated: func(b pbx.AsteriskBuild) {
			if err := eventlog.Write(ctx, db, eventlog.CodeAsteriskOutdated, map[string]string{"build": b.User}, time.Now()); err != nil {
				logging.Logf("pbx", "WARN: could not write the outdated Asterisk to the event log: %v", err)
			}
		},
		Pickup: engine.Pickup{Code: presence.PickupCode, Allowed: pres.MayPickUp, AllowedAll: pres.MayPickUpAll},
		Companions: func(c *engine.Call) []engine.Companion {
			comps := rec.Companions(c)
			if dialIn != nil {
				// A caller in a meeting hears when it is recorded
				comps = append(comps, dialIn.Companions(c)...)
			}
			return comps
		},
		// The recording's dial codes during a call need the digits.
		BridgeDTMF: true,
		// Parking, conference rooms and hot desking, the guests of the
		// live chat widgets, and the names of outside callers from the
		// phonebooks and the lookup providers.
		Tune: func(c *engine.Config) {
			feats.recorder = rec.Room
			feats.tune(c)
			c.Wakeable = push.Wakeable
			c.Silent = push.Silent
			c.PushOff = pushOff
			c.HasNow = calls.Directory().HasNow
			c.EmergencyDialled = func(d engine.EmergencyDial) { feats.onsite.Tell(onsite.NoticeOf(d)) }
			c.EmergencyLocation = feats.locations.Of
			c.AnswersItself = answersItself(ringgroups.For(calls), phoneOf)
			c.CalledForText = func(number string) string {
				return texts.T(texts.Default(), "server.pbx.called_for", i18n.Vars{"extension": number})
			}
			if widgets != nil {
				widgets.Tune(c)
			}
			if sec != nil {
				c.FromBlocked = func(dev engine.Device, source string) (string, bool) { return sec.FromBlocked(dev.ID, dev.Web, source) }
				c.BlockedCall = func(b engine.BlockedCall) {
					sec.EmergencyCall(ctx, security.EmergencyCall{Address: b.Address, Extension: b.Extension, Number: b.Number})
				}
			}
			c.CallerNames = lookups.EngineNames()
			// The pages of a running fax, from the manager interface (or
			// the simulation), and the result of a fax that ran on while
			// the server restarted.
			c.FaxSessions = faxSessions
			if sim, ok := link.(*simulated.Link); ok {
				c.FaxSessions = simulatedFaxSessions{sim}
			}
			c.FaxReturned = faxes.Returned
			// Discord voice channels: their numbers and the rooms
			// (docs/discord.md).
			if dsc != nil {
				c.Discord = dsc.Engine(feats.speak)
				c.Directory = dsc.Directory(c.Directory)
			}
		},
	})
	if err != nil {
		return nil, err
	}
	if dsc != nil {
		dsc.Connect(svc.Engine())
	}
	calls.OnChange(svc.Changed)
	// A changed recording rule reaches the conferences that go on, and
	// scheduled conferences call their people while Asterisk is connected.
	rec.SetRooms(svc.Engine().ConferencesChanged)
	feats.calls = func() conferences.Caller {
		if !svc.Connected() {
			return nil
		}
		return svc.Engine()
	}
	// The transports devices run on become the store's, and the phones
	// hear of a change, only once Asterisk took the configuration
	svc.OnApplied(calls.Applied)
	// New packs or recordings change the failsafe's prompts (#232)
	if voice != nil {
		voice.OnChange(svc.Changed)
	}
	// A queue's number or department moves its login keys' hints
	qs.Store.OnChange(svc.Changed)
	if sec != nil {
		sec.OnChange(svc.Changed)
	}
	// The recorders mute recordings and the service fetches their files
	// over the same ARI connection; the simulated Asterisk keeps none.
	if r, ok := link.(asterisk.Recordings); ok {
		rec.SetPort(r)
		rec.SetFileTime(svc.RecordersKeepTime)
		if flows != nil {
			// A call flow's recording is checked for silence in its file
			flows.SetRecordings(r)
		}
	}
	pres.Attach(svc)
	registry.Add("bridge presence", shared.Run)
	if widgets != nil {
		widgets.SetChanged(svc.Changed)
		widgets.SetCallsReady(svc.Connected)
	}
	faxes.Attach(svc)
	if running, ok := faxSessions.(fax.SessionChecker); ok {
		faxes.SetSessions(running)
	}
	if control != nil {
		faxes.SetResults(astdbFaxResults{c: control})
	}
	faxes.OnChange(calls.Changed)
	// Voicemail reads its recordings over ARI and lights the lamps
	// through presence. The simulated Asterisk keeps no recordings, so
	// there a message is not saved.
	recordings, _ := link.(voicemail.Recordings)
	vm.Attach(recordings, pres, svc.Changed)
	vm.SetCalls(svc)
	// New web caller credentials work once Asterisk has them.
	calls.SetApply(func(ctx context.Context) error {
		_, err := svc.Apply(ctx)
		return err
	})
	// Music on hold Asterisk could not read until this start put the media
	// folder right: it loads the files again once connected (#1885)
	if folder != nil && folder.Repaired() > 0 {
		svc.OweReload("res_musiconhold.so")
	}
	// What the engine asks from its first step on is read before it begins, not
	// in its loop: which recordings run (#2922), the flows' kept variables
	// (#2016), and the stores whose jobs start only later (registry.Start). What
	// cannot be read in time is asked for then.
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	var reads sync.WaitGroup
	reads.Go(func() {
		if err := rec.Preload(pctx); err != nil {
			log.Printf("WARN: recording: the recordings that run could not be read before the start: %v", err)
		}
	})
	if flows != nil {
		reads.Go(func() {
			if err := flows.PreloadVars(pctx); err != nil {
				log.Printf("WARN: call flows: the kept variables could not be read before the start: %v", err)
			}
		})
	}
	readings.Add(calls.Directory().Behind, calls.Schedules().Behind, ringgroups.For(calls).Behind, menus.Behind, statuses.Behind,
		feats.parking.Behind, feats.rooms.Behind, feats.desks.Behind, rec.Behind)
	if dsc != nil {
		readings.Add(dsc.Behind)
	}
	registry.Add("settings of the calls", readings.Run)
	for _, read := range engineReads(calls, statuses, feats, menus, flows, dsc) {
		reads.Go(func() { read(pctx) })
	}
	reads.Wait()
	cancel()
	svc.Start(ctx)
	if sec != nil {
		blocker := startSIPBlocker(ctx, cfg, sec, svc.ContactAddresses, svc.LineAddresses, svc.ACLHeld, svc.ACLHeldReason, svc.ModuleHoldsBlocks, registry)
		svc.SetFirewallCovers(blocker.Covers)
		svc.SetBlocksMoved(sec.BlocksMoved)
	}
	points.Attach(svc.Engine())
	sup.Monitor.Attach(svc.Engine())
	if dialIn != nil {
		dialIn.Engine = svc.Engine
	}
	if err := qs.Manager.Attach(ctx, svc.Engine()); err != nil {
		log.Printf("WARN: the queues could not start in the call engine: %v", err)
	}
	if flows != nil {
		if err := flows.SweepVarsAfterStart(ctx, svc.Engine(), callflows.VarsSweepDelay); err != nil {
			log.Printf("WARN: call flows: the sweep of ended calls' variables could not be set up: %v", err)
		}
	}
	if !cfg.AsteriskSimulated {
		log.Printf("Asterisk: configuration in %s, ARI at %s, control socket %s", cfg.AsteriskConfigDir, cfg.AsteriskARIURL, cfg.AsteriskControl)
	}
	return svc, nil
}

// simulatedPhones lists the phones of the simulated Asterisk: every
// device that is on (registered, except web callers, which register only
// while a browser has them open) and every trunk that is on.
func simulatedPhones(db *store.DB) simulated.Lister {
	return func(ctx context.Context) ([]simulated.Endpoint, error) {
		var out []simulated.Endpoint
		devices, _, err := calling.ListDevices(ctx, db, access.Scope{All: true}, 0, 10000, 0)
		if err != nil {
			return nil, err
		}
		for _, d := range devices {
			if d.Enabled {
				out = append(out, simulated.Endpoint{Resource: engine.EndpointPrefix + idString(d.ID), Name: d.Name,
					Online: d.Kind != calling.DeviceWeb})
			}
		}
		trunks, _, err := calling.ListTrunks(ctx, db, access.Scope{All: true}, 1000, 0)
		if err != nil {
			return nil, err
		}
		for _, t := range trunks {
			if t.Enabled {
				out = append(out, simulated.Endpoint{Resource: engine.TrunkEndpointPrefix + idString(t.ID), Name: t.Name, Online: true})
			}
		}
		return out, nil
	}
}

func idString(id int64) string { return strconv.FormatInt(id, 10) }

// sinks hands every live event of the engine to each sink in turn.
type sinks []engine.Sink

func (s sinks) Publish(ev engine.LiveEvent) {
	for _, x := range s {
		x.Publish(ev)
	}
}

// simulatedFaxSessions reads the simulated Asterisk's running faxes.
type simulatedFaxSessions struct{ l *simulated.Link }

func (s simulatedFaxSessions) FaxSession(ctx context.Context, channel string) (engine.FaxSessionState, error) {
	info, ok := s.l.FaxSession(ctx, channel)
	if !ok {
		return engine.FaxSessionState{}, errors.New("no simulated fax on the channel")
	}
	return engine.FaxSessionState{Page: info.Page, PagesDone: info.PagesDone, RateBPS: info.RateBPS, Negotiated: info.Negotiated}, nil
}

// phoneModelOf finds the model of the provisioned phone that uses a device,
// nil for any other device. It reads memory (ringgroups.Store).
func phoneModelOf(phones *ringgroups.Store, catalog *provisioning.Catalog) func(deviceID string) *provisioning.Model {
	return func(deviceID string) *provisioning.Model {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return catalog.Model(phones.PhoneModel(ctx, deviceID))
	}
}

// answersItself asks a person's own desk phone to answer the call they
// placed from the console or their browser, when its file lets it answer and
// the server has intercom on: with intercom off no phone is asked to answer
// for a single person (#315).
func answersItself(groups *ringgroups.Store, phoneOf func(deviceID string) *provisioning.Model) func(dev engine.Device) map[string]string {
	return func(dev engine.Device) map[string]string {
		m := phoneOf(dev.ID)
		if m == nil || !provisioning.AnswersByHeader(m) {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if set, err := groups.Intercom(ctx); err != nil || set.Off || set.Scope == ringgroups.IntercomOff {
			return nil
		}
		return ringgroups.AutoAnswerVariables(m.VendorID)
	}
}

// engineReads ask each store the engine answers calls from once, so it has a
// reading (internal/refresh). What they answer does not matter.
func engineReads(calls *calling.Store, statuses *forwarding.Store, feats *callFeatures, menus *ivr.Store, flows *callflows.Runtime, dsc *discordcalls.Service) []func(context.Context) {
	reads := []func(context.Context){
		func(ctx context.Context) { _, _ = calls.Directory().Fresh(ctx) },
		func(ctx context.Context) { _, _ = calls.Schedules().HoursState(ctx, "0", time.Now()) },
		func(ctx context.Context) { _, _ = ringgroups.For(calls).Intercom(ctx) },
		func(ctx context.Context) { _, _ = menus.Hidden(ctx) },
		func(ctx context.Context) { _, _ = statuses.FeatureCodes(ctx) },
		func(ctx context.Context) { _, _ = feats.parking.ParkSlots(ctx) },
		func(ctx context.Context) { _, _, _ = feats.rooms.ConferenceRoom(ctx, "0") },
		func(ctx context.Context) { _ = feats.desks.LoggedIn(ctx, "0") },
	}
	if flows != nil && flows.Flows != nil {
		reads = append(reads, func(ctx context.Context) { _, _ = flows.Flows.Running(ctx, 0) })
	}
	if dsc != nil {
		reads = append(reads, func(ctx context.Context) { _, _ = dsc.Callable(ctx, 0) })
	}
	return reads
}
