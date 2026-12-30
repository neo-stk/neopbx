package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetingsfence"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// meetingSettings are the process settings of meetings from the
// configuration; LiveKit sends its events to the server's own listener on
// the loopback.
func meetingSettings(cfg *config.Config) meetings.Settings {
	m := cfg.Meetings
	return meetings.Settings{
		On: m.On, SFUURL: m.SFUURL, ConfigDir: m.ConfigDir,
		RTCPortStart: m.RTCPortStart, RTCPortEnd: m.RTCPortEnd, RTCTCPPort: m.RTCTCPPort, NodeIP: m.NodeIP,
		DialIn: m.DialIn, SIPPort: m.SIPPort, SIPRTPStart: m.SIPRTPStart, SIPRTPEnd: m.SIPRTPEnd, BusAddress: m.BusAddress,
		Recording: m.Recording, RecordingsDir: m.RecordingsDir,
		WebhookURL: "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(m.EventsPort)) + "/sfu-events",
		FenceMark:  fenceMark(cfg),
	}
}

// fenceMark: the Docker install keeps LiveKit SIP's RTP ports to this
// machine with the meetings fence; the native install with its unit
func fenceMark(cfg *config.Config) string {
	if updater.ResolveKind(cfg.InstallKind, updater.InContainer) == updater.KindDocker {
		return meetingsfence.Mark
	}
	return ""
}

// startMeetings makes the meetings service: the SFU's keys (made and
// sealed on first use), its configuration files and, with dial-in on, the
// trunk and dispatch rule LiveKit SIP needs. With NEOPBX_MEETINGS off the
// service still answers the console's meetings and says that meetings are
// off where the SFU is needed.
func startMeetings(ctx context.Context, cfg *config.Config, db *store.DB, secret string, registry *jobs.Registry) (*meetings.Service, error) {
	set := meetingSettings(cfg)
	keys, err := meetings.LoadKeys(ctx, db, secret)
	if err != nil {
		return nil, err
	}
	if set.On {
		if _, err := meetings.WriteConfigs(set, keys); err != nil {
			return nil, err
		}
		if set.Recording {
			if err := os.MkdirAll(set.RecordingsDir, 0o770); err != nil {
				return nil, err
			}
		}
		log.Printf("Meetings: the SFU at %s, configuration in %s", set.SFUURL, set.ConfigDir)
	} else {
		// A server that had meetings on drops their configuration.
		if _, err := meetings.WriteConfigs(set, keys); err != nil {
			log.Printf("WARN: meetings: %v", err)
		}
	}
	svc, err := meetings.New(meetings.Options{DB: db, Secret: secret, Settings: set, Keys: keys, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, db)})
	if err != nil {
		return nil, err
	}
	if set.On {
		// The SFU's events come to a listener of their own on the loopback.
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Meetings.EventsPort)))
		if err != nil {
			return nil, fmt.Errorf("the port for the SFU's events (NEOPBX_MEETINGS_EVENTS_PORT): %w", err)
		}
		sfuEvents := &http.Server{Handler: svc.EventsHandler(), ReadHeaderTimeout: 10 * time.Second}
		registry.Add("meetings events", func(ctx context.Context) {
			go func() {
				<-ctx.Done()
				_ = sfuEvents.Close()
			}()
			if err := sfuEvents.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Printf("WARN: meetings: the listener for the SFU's events: %v", err)
			}
		})
	}
	if set.On && set.DialIn {
		registry.Add("meetings dial-in", func(ctx context.Context) { ensureSIP(ctx, svc) })
	}
	return svc, nil
}

// knockNotice tells a meeting's organiser who waits to be let in: their open
// tabs through the live events, their other browsers through a push.
func knockNotice(bus *events.Bus, notifier *notifications.Notifier) func(int64, meetings.Knock, bool) {
	return func(accountID int64, k meetings.Knock, push bool) {
		m := live.MeetingKnock{MeetingID: k.MeetingID, Kind: k.Kind, Title: k.Title, Link: k.Link, Count: k.Count, Waiting: []live.MeetingKnocker{}}
		for _, w := range k.Waiting {
			m.Waiting = append(m.Waiting, live.MeetingKnocker(w))
		}
		live.PublishKnock(bus, accountID, m)
		switch {
		case push && k.Count > 0:
			notifier.Knock(accountID, k.MeetingID, k.Link, time.Now())
		case push:
			notifier.KnockOver(accountID, k.MeetingID, time.Now())
		}
	}
}

// ensureSIP sets LiveKit SIP up once it answers, trying again with a
// growing pause while it does not.
func ensureSIP(ctx context.Context, svc *meetings.Service) {
	pause := time.Second
	for {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := svc.SFU().EnsureSIP(cctx, "127.0.0.1")
		cancel()
		if err == nil {
			return
		}
		if pause >= 30*time.Second {
			log.Printf("WARN: meetings: LiveKit SIP is not set up yet: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 5*time.Minute)
	}
}

// attachMeetings puts dial-in into the engine: LiveKit SIP's endpoint
// into Asterisk's configuration, the destination kind, and dial-out with
// the organiser's extension.
func attachMeetings(svc *meetings.Service, source *pbx.SettingsSource, dests *engine.Destinations, voice *prompts.Library, cfg *config.Config) *meetings.DialIn {
	if svc == nil {
		return nil
	}
	source.Add(meetings.Part{Settings: svc.Settings()})
	var speaker ivr.Speaker = ivr.RecordingsOnly
	if voice != nil {
		speaker = ivr.PromptSpeaker{Library: voice}
	}
	db := svc.DB()
	d := &meetings.DialIn{Service: svc, Speaker: speaker,
		Languages: func(ctx context.Context, department int64) []string {
			dep, _, err := access.GetDepartment(ctx, db, department)
			lang := ""
			if err == nil {
				lang = dep.Language
			}
			return prompts.Languages("", "", lang, cfg.DefaultLanguage)
		}}
	dests.Register(meetings.Kind, d)
	svc.SetDialer(d, func(ctx context.Context, accountID int64) (string, error) {
		ext, ok, err := calling.ExtensionOfAccount(ctx, db, accountID)
		if err != nil || !ok {
			return "", err
		}
		return strconv.FormatInt(ext.ID, 10), nil
	})
	return d
}
