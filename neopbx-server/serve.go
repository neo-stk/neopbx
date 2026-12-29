package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/transcripts"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/envfile"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/pluginhost"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/reload"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// flagVars are the server's flags and the variables they set. A flag
// that is given wins over its variable.
var flagVars = []struct {
	name, env, usage string
	onOff            bool
}{
	{"host", "NEOPBX_HOST", "address to listen on", false},
	{"port", "NEOPBX_PORT", "port of the console, the API and the web caller", false},
	{"data-dir", "NEOPBX_DATA_DIR", "folder the server writes to", false},
	{"log-format", "NEOPBX_LOG_FORMAT", "text or json", false},
	{"log-level", "NEOPBX_LOG_LEVEL", "error, warn, info or debug", false},
	{"web-ui-dir", "NEOPBX_WEB_UI_DIR", "a web app build on disk", false},
	{"metrics", "NEOPBX_METRICS", "serve GET /metrics (on/off)", true},
	{"plugins", "NEOPBX_PLUGINS", "run the isolated plugin helper process (on/off)", true},
}

// serveFlags defines the server's flags. values holds what each flag was
// given, by flag name.
func serveFlags(stderr io.Writer) (*flag.FlagSet, map[string]*string) {
	fs := flag.NewFlagSet("neopbx-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	values := map[string]*string{}
	for _, f := range flagVars {
		v := new(string)
		values[f.name] = v
		if f.onOff {
			on := new(bool)
			fs.Var(onOffFlag{on: on, text: v}, f.name, f.usage+" ("+f.env+")")
			continue
		}
		fs.StringVar(v, f.name, "", f.usage+" ("+f.env+")")
	}
	return fs, values
}

// onOffFlag is switchFlag that also keeps the value as text for its
// variable.
type onOffFlag struct {
	on   *bool
	text *string
}

func (f onOffFlag) String() string   { return switchFlag{f.on}.String() }
func (f onOffFlag) IsBoolFlag() bool { return true }
func (f onOffFlag) Set(s string) error {
	if err := (switchFlag{f.on}).Set(s); err != nil {
		return err
	}
	*f.text = fmt.Sprint(*f.on)
	return nil
}

// applyFlags parses args and sets the variable of every flag given, so
// the configuration reads one source.
func applyFlags(args []string, stderr io.Writer) error {
	fs, values := serveFlags(stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		for _, fv := range flagVars {
			if fv.name == f.Name && err == nil {
				err = os.Setenv(fv.env, *values[f.Name])
			}
		}
	})
	return err
}

// serveHooks let a test watch and drive a running server.
type serveHooks struct {
	// ready gets the listener's address and the restart function once
	// the server answers.
	ready func(addr string, restart func())
	// stop ends the server like SIGTERM.
	stop <-chan struct{}
	// listener, when set, is the plain listener on NEOPBX_PORT, opened by
	// the caller: a test holds its port from the moment it picks it, so
	// no other process can take it while the server migrates.
	listener net.Listener
}

// serve runs the server. The start order:
//
//  1. flags (they set their variables), the log as text
//  2. the env file gets the settings of this release it lacks
//  3. the configuration from the environment; the log as configured
//  4. the port check, the data folder, its lock and a restore that waits
//     for this start (package backup)
//  5. the store, at the first start of a new version a copy of it
//     (serve_update.go), migrated, the sessions ended after a restore, then the configuration again with the saved
//     settings
//  6. the secret, the languages, the web app, the metrics, the event bus,
//     the jobs and the clock check
//  7. the certificate (package certs) and the link to Asterisk (package
//     pbx), in the background
//  8. the console's handler, the listeners (HTTPS and HTTP with
//     NEOPBX_HTTPS on), the jobs
//  9. SIGHUP reloads; SIGINT and SIGTERM stop; a restart stops with 3
//
// The stop waits up to console.ShutdownTimeout for requests, sockets and
// jobs to end, disconnects from Asterisk without telling it anything, and
// closes the store.
func serve(args []string, stdout, stderr io.Writer, hooks serveHooks) (code int) {
	// systemd refuses the sixth start within ten seconds, and the version
	// before may need one of them: a start that fails takes its time. A
	// panic counts, it leaves code as it is here.
	began, up := time.Now(), false
	code = exitFailed
	defer func() {
		if !up && code == exitFailed {
			slowDown(began)
		}
	}()
	logging.Setup("text", "info")
	if err := applyFlags(args, stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitUsage
	}
	// An update that swapped the binary counts this start, and puts the
	// previous binary back when the new one never became ready
	// (docs/updates.md).
	var startup updater.Startup
	exe, err := os.Executable()
	if err == nil {
		startup = updater.StartupCheck(exe, log.Printf, time.Now(), putDatabaseBack)
		if startup.RolledBack {
			return exitRestart
		}
	}
	if path := os.Getenv("NEOPBX_ENV_FILE"); path != "" {
		if added, err := envfile.AddMissingToFile(path, config.Template()); err != nil {
			log.Printf("WARN: the settings of this release were not added to %s: %v", path, err)
		} else if len(added) > 0 {
			log.Printf("Added the settings of this release to %s, commented out: %s", path, strings.Join(added, ", "))
		}
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		log.Printf("FATAL: the settings do not read:\n%v", err)
		return exitFailed
	}
	logging.Setup(cfg.LogFormat, cfg.LogLevel)
	serverzone.Set(cfg.TimeZone)
	if err := sipws.CheckMoveCalm(os.Getenv, cfg.MailSinkDir); err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	discordAPI, discordGateway, err := discord.TestAddress(os.Getenv, cfg.MailSinkDir)
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	if err := checkPorts(startListeners(cfg)); err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lock, err := startWithRestore(ctx, cfg)
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	defer lock.Release()
	// The first start of a new version runs on a copy of the database until
	// it is through (docs/updates.md)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	first, err := beginFirstStart(ctx, cfg, exe, signals)
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	defer first.end()
	db, err := openStore(ctx, first.config(cfg))
	if err != nil {
		log.Printf("FATAL: open the database: %v", err)
		return exitFailed
	}
	defer db.Close()
	res, err := db.Migrate(ctx)
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	first.migrated()
	// Before the restore's result is taken: a start that stops in between
	// looks again
	if err := lookForOlderDatabase(ctx, cfg, db, backup.PendingResult(cfg.DataDir)); err != nil {
		log.Printf("FATAL: look whether the database is older than its files: %v", err)
		return exitFailed
	}
	restored := afterRestore(ctx, cfg, db)
	// What a restore could not delete of the data it replaced (#2583);
	// nothing waits for it
	go backup.DropOldSchemas(ctx, cfg)
	saved, err := db.AllConfig(ctx)
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	if cfg, err = config.Load(os.Getenv, saved); err != nil {
		log.Printf("FATAL: the saved settings do not read:\n%v", err)
		return exitFailed
	}
	if standbyLeavesAsteriskOff(saved, cfg) {
		log.Printf("This server is a standby server: the link to Asterisk stays off until it takes over")
		if !cfg.AsteriskSimulated {
			go pbx.SignOutLines(ctx, cfg.AsteriskConfigDir, pbx.NewControl(cfg.AsteriskControl))
		}
	}
	logging.Setup(cfg.LogFormat, cfg.LogLevel)
	serverzone.Set(cfg.TimeZone)

	pluginsAllowed, pluginState, pluginsLatched, err := pluginhost.BeginStart(cfg.DataDir, cfg.Plugins, time.Now())
	if err != nil {
		log.Printf("WARN: plugin state could not be read or updated; continuing safely: %v", err)
	}
	if pluginsAllowed {
		// Quick stops or restarts requested by an admin (SIGINT, SIGTERM, or
		// exitRestart) before the server finishes starting must not count as
		// failed starts.
		defer func() {
			if !up && (code == exitOK || code == exitRestart) {
				if cerr := pluginhost.CancelStart(cfg.DataDir); cerr != nil {
					log.Printf("WARN: plugins: clear canceled start: %v", cerr)
				}
			}
		}()
	}
	if pluginsLatched {
		log.Printf("WARN: plugins were switched off automatically after %d failed server starts; run `neopbx-server plugins enable` once the server is healthy", pluginhost.MaxFailedStarts)
	} else if !cfg.Plugins {
		log.Printf("Plugins are off (NEOPBX_PLUGINS=off)")
	} else if pluginState.Disabled {
		log.Printf("Plugins are switched off (%s); run `neopbx-server plugins enable` to turn them back on", pluginState.Reason)
	}
	// A server without active plugins starts no helper process (LazyStart: true).
	pluginHost, err := pluginhost.NewSupervisor(pluginhost.SupervisorOptions{
		DataDir:       cfg.DataDir,
		ConfigEnabled: cfg.Plugins,
		LazyStart:     true,
		Logf:          log.Printf,
	})
	if err != nil {
		log.Printf("WARN: plugin supervisor could not initialize; continuing without plugins: %v", err)
	} else {
		defer pluginHost.Close()
		if err := pluginHost.ListenControl(ctx); err != nil {
			log.Printf("WARN: plugin control socket: %v", err)
		}
	}

	if cfg.SessionLimitsAdjusted {
		log.Printf("WARN: Raised short session limits to their minimums. Effective idle limit: %d seconds, maximum age: %d seconds. Check Sign-in settings.", cfg.SessionIdleSeconds, cfg.SessionMaxAgeSeconds)
	}
	secret, err := cfg.LoadSecret()
	if err != nil {
		log.Printf("FATAL: the secret: %v", err)
		return exitFailed
	}
	files, err := static.Files(cfg.StaticDir)
	if err != nil {
		log.Printf("FATAL: the console's files: %v", err)
		return exitFailed
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	bundle.SetDefault(cfg.DefaultLanguage)
	if err := bundle.Load(); err != nil {
		log.Printf("WARN: language files: %v", err)
	}
	ui, err := webui.New(webui.Options{Dir: cfg.WebUIDir})
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	if !ui.HasBuild() {
		log.Printf("WARN: this binary has no web console (built without cmd/embed-webui and NEOPBX_WEB_UI_DIR is not set); the API works")
	}
	bus := events.NewBus()
	mc := newMetrics(cfg, db, bus)
	registry := jobs.New()
	// The clock check's settings; SIGHUP gives it the saved ones again
	clockConfig := func(c *config.Config) timesync.Config {
		return timesync.Config{
			Servers: c.NTPServers,
			MaxSkew: time.Duration(c.NTPMaxSkewMS) * time.Millisecond,
			OnStatus: func(st timesync.Status) {
				mc.Clock().Checked(st)
				bus.Publish(events.Event{Type: eventlog.ClockChecked, Payload: st})
			},
		}
	}
	var clockCheck *timesync.Service
	if cfg.TimeSync {
		clockCheck = timesync.NewService(clockConfig(cfg))
		registry.Add("clock check", clockCheck.Run)
	}

	// The prompt catalogue is in the binary; the media folder holds the
	// sound packs, the recordings admins upload and music on hold
	catalogue, err := prompts.Load()
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	mediaFolder, err := media.Open(ctx, cfg, db, catalogue)
	if err != nil {
		log.Printf("FATAL: the media folder %s (NEOPBX_MEDIA_DIR): %v", cfg.MediaDir, err)
		return exitFailed
	}

	certManager, err := newCerts(ctx, cfg, db, mc)
	if err != nil {
		log.Printf("FATAL: the certificate: %v", err)
		return exitFailed
	}
	calls, err := calling.New(db, secret)
	if err != nil {
		log.Printf("FATAL: calling: %v", err)
		return exitFailed
	}
	calls.SetLookup(astconf.NetLookup)
	calling.SetEmergencyRingDefault(cfg.EmergencyRingSeconds)
	if err := calls.SeedRefusedRanges(ctx); err != nil {
		log.Printf("WARN: the refused number ranges: %v", err)
	}
	if err := access.RepairPromptSets(ctx, db); err != nil {
		log.Printf("WARN: the chosen prompt sets: %v", err)
	}
	statuses := forwarding.New(db, bus)
	statuses.SetHours(calls.Schedules())
	calls.OnChange(statuses.Changed)
	registry.Add("statuses and dial codes", statuses.KeepCurrent)
	// BLF and presence follow the engine's live state and write their
	// hints into Asterisk's configuration after core calling's.
	// Voicemail gives every extension a box, takes the messages and runs
	// the dial-in menu; presence shows its message lamps.
	vm, err := voicemail.New(voicemail.Options{DB: db, Secret: secret, Bus: bus, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, db), Library: mediaFolder.Library,
		DefaultLanguage: func() string { return cfg.DefaultLanguage }})
	if err != nil {
		log.Printf("FATAL: voicemail: %v", err)
		return exitFailed
	}
	vm.Follow(calls)
	vm.SetStatuses(statuses)
	registry.Add("voicemail", func(ctx context.Context) {
		if err := vm.Run(ctx); err != nil {
			log.Printf("WARN: voicemail: %v", err)
		}
	})
	pres := presence.New(presence.Options{DB: db, Bus: bus, Statuses: forwarding.PresenceStatuses{S: statuses}, Mailboxes: vm})
	calls.OnChange(pres.Invalidate)
	statuses.OnChange(pres.StatusChanged)
	registry.Add("presence", func(ctx context.Context) {
		if err := pres.Run(ctx); err != nil {
			log.Printf("WARN: presence: %v", err)
		}
	})
	// Fax: the boxes, received faxes as PDF, the queue of faxes to send.
	// PDFs to send are drawn by pdftoppm, started through this binary,
	// which limits what it may use (fax/document).
	self, _ := os.Executable()
	renderer := document.Poppler{Self: self}
	if !renderer.Available() {
		log.Printf("WARN: pdftoppm and pdfinfo (poppler-utils) are not installed: PDF files cannot be sent as faxes, images still can")
	}
	faxes := fax.New(fax.Options{DB: db, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, db), SpoolDir: cfg.AsteriskSpoolDir, I18n: bundle, Bus: bus,
		DefaultLanguage: bundle.Default, Rasterizer: renderer, MailAllAuthHeaders: cfg.FaxMailAllAuthHeaders})
	if err := faxes.Reload(ctx); err != nil {
		log.Printf("WARN: fax: %v", err)
	}
	// Parking, conference rooms and hot desking share the calling store
	// with their routes.
	feats, err := newCallFeatures(cfg, db, calls, secret, bus, mediaFolder.Library(), registry)
	if err != nil {
		log.Printf("FATAL: parking, conferences and hot desking: %v", err)
		return exitFailed
	}
	// Their dial codes are rows of the feature code table, which the
	// forwarding store keeps.
	statuses.OnChange(feats.codesChanged)
	// A shared phone counts for the person logged in at it. The second
	// step comes after the desks read who that is.
	pres.SetLoggedIn(feats.desks.LoggedIn)
	calls.OnChange(pres.Invalidate)
	// The attack protection and the limits of outside calls: core calling
	// asks the limits, Asterisk gets the address list as its SIP ACL.
	sec, callLimits := newSecurity(ctx, cfg, db, bus, calls)
	queueService := queuestore.NewService(db, bus, serverzone.Location,
		queues.PromptPlayer{Library: mediaFolder.Library(), Language: cfg.DefaultLanguage})
	registry.Add("queues", queueService.Run)
	// The queues follow core calling's changes too: a deleted agent's
	// extension, a cleared destination (#361).
	queueService.Follow(calls)
	// Listen, whisper and barge, queue supervisors and wallboards
	// (docs/supervisor.md); the queues' live numbers go to the console.
	sup := supervisor.New(db, mediaFolder.Library(), cfg.DefaultLanguage)
	registry.Add("listen-in audit", sup.Run)
	registry.Add("queue live push", func(ctx context.Context) { supervisor.PushQueues(ctx, db, bus) })
	hub := live.NewHub(live.Options{Bus: bus, Lookup: feats.liveLookup(calls.Directory())})
	seedLiveTrunks(ctx, db, hub, time.Now())
	registry.Add("live state", hub.Run)
	// The web caller's push tells a browser without an open tab that a
	// call rings for its person (docs/web-push.md).
	push, err := console.NewPush(db, secret, cfg)
	if err != nil {
		log.Printf("FATAL: web push: %v", err)
		return exitFailed
	}
	relayNets, _ := ssrfguard.ParseNetworks(cfg.PushRelayNetworks)
	mobile, err := mobilepush.New(mobilepush.Options{DB: db, Secret: secret, Registered: hub.Registered, RelayNetworks: relayNets})
	if err != nil {
		log.Printf("FATAL: mobile push: %v", err)
		return exitFailed
	}
	calls.OnChange(mobile.TriggerRefresh)
	notifier := notifications.New(push, mobile)
	registry.Add("push notifications", notifier.Run)
	vm.SetPush(notifier.Voicemail)
	faxes.SetPush(notifier.Fax)
	faxes.SetReceivedPush(notifier.FaxReceived)
	// Call recording gives every answered call a recorder and turns
	// Asterisk's recordings into files of the media folder.
	rec, err := recording.New(recording.Options{Store: db, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, SpoolDir: cfg.AsteriskSpoolDir, Secret: secret,
		Library: mediaFolder.Library(), Language: func() string { return cfg.DefaultLanguage }, Bus: bus})
	if err != nil {
		log.Printf("FATAL: recording: %v", err)
		return exitFailed
	}
	registry.Add("recording", rec.Run)
	// Lookup providers name the outside party of calls and get a record
	// of each call when it ends (docs/lookup.md).
	lookups, err := lookup.New(lookup.Options{DB: db, Secret: secret})
	if err != nil {
		log.Printf("FATAL: lookup providers: %v", err)
		return exitFailed
	}
	registry.Add("lookup journal", lookups.Run)
	registry.Add("lookup sign-ins", lookups.RunSignIns)
	// Video meetings run through the SFU next to the server
	// (docs/meetings.md).
	meetingService, err := startMeetings(ctx, cfg, db, secret, registry)
	if err != nil {
		log.Printf("FATAL: meetings: %v", err)
		return exitFailed
	}
	// Webhooks send events to other systems; route points hand calls to
	// applications of the call control API (docs/webhooks.md,
	// docs/call-control.md).
	webhookService, err := console.NewWebhooks(db, secret, cfg)
	if err != nil {
		log.Printf("FATAL: webhooks: %v", err)
		return exitFailed
	}
	points := routepoints.NewRuntime(db, bus, webhookService)
	// The live chat widgets on websites: visitors' chats and calls
	// (docs/live-chat.md).
	widgets := newWidgets(db, calls)
	// Call flows run in the engine as the destination kind call_flow.
	flowRuntime, flows, err := newFlowRuntime(db, secret, mediaFolder.Library(), pres.LiveState)
	if err != nil {
		log.Printf("FATAL: call flows: %v", err)
		return exitFailed
	}
	calls.OnChange(flows.Invalidate)
	registry.Add("call flows", flows.KeepCurrent)
	// A flow's queue check reads the queues' live numbers.
	flowRuntime.QueueState = callflows.QueueStateOf(queueService.Manager)
	flowRuntime.AgentLogin = queueService.Manager.AgentLogin
	// and its lookup step asks the lookup providers too
	flowRuntime.Lookups[callflows.ProvidersName] = callflows.LookupProviders{Service: lookups}
	// What callers say at record steps is kept as a recording
	flowRuntime.Recorder = rec
	addFlowRecordingsJob(registry, cfg.AsteriskSpoolDir)
	// Discord voice channels: a bot runs only once an admin saved its
	// token; without one nothing talks to Discord (docs/discord.md).
	var discordHTTP *http.Client
	if discordAPI != "" {
		discordHTTP = discord.LocalClient()
		slog.Warn("test stack: the Discord bots talk to a fake Discord on this machine ("+discord.TestURLEnv+")", "address", discordAPI)
	}
	discordService, err := discordcalls.New(discordcalls.Options{DB: db, Secret: secret, Version: version(), I18n: bundle,
		API: discordAPI, HTTP: discordHTTP,
		Manager:  discord.NewManager(discord.Options{API: discordAPI, Gateway: discordGateway, LocalOnly: discordAPI != "", Version: version(), Log: slog.Default()}),
		Sound:    discordSound(mediaFolder.Library(), cfg.DefaultLanguage),
		Language: func() string { return cfg.DefaultLanguage }})
	if err != nil {
		log.Printf("FATAL: discord: %v", err)
		return exitFailed
	}
	if err := discordService.Start(ctx); err != nil {
		log.Printf("WARN: the Discord bots did not start: %v", err)
	}
	defer discordService.Manager().Close()
	calls.OnChange(discordService.Invalidate)
	registry.Add("discord channels", discordService.KeepCurrent)
	readings := &refresh.Readings{Changed: func() {
		bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeSettings, At: httpx.TimeOf(time.Now())}})
	}}
	link, err := startPBX(ctx, cfg, db, bus, mc, certManager, calls, statuses, pres, sec, registry, mediaFolder.Library(), queueService, hub, vm, notifier, rec, feats, mediaFolder, faxes, sup, points, flowRuntime, meetingService, widgets, lookups, discordService, bundle, readings)
	if err != nil {
		log.Printf("FATAL: the link to Asterisk: %v", err)
		return exitFailed
	}
	if link != nil {
		readings.Add(flows.Behind)
	}
	// Remote site gateways: the relay toward Asterisk, their phones'
	// provisioning and the QUIC tunnel (docs/sbc.md).
	siteSecret := secret
	if failover.IsStandby(saved) {
		siteSecret = ""
	}
	siteSrv := newSites(cfg, db, certManager, siteSecret, saved[sites.KeyPorts], link.CheckDevices, calls, feats.onsite.Tell)
	defer siteSrv.close()
	certManager.SetChanged(func() {
		if link != nil {
			link.Changed()
		}
		// A new certificate gives the gateways its pin before they need it.
		siteSrv.svc.PushPins(ctx)
	})
	if restored != nil {
		reloadAfterRestore(ctx, link)
	}

	// Desk phones and their fetch log are kept in the database
	phones, err := dbstore.New(db, calls, secret)
	if err != nil {
		log.Printf("FATAL: provisioning: %v", err)
		return exitFailed
	}

	restart := make(chan struct{})
	var restartOnce sync.Once
	askRestart := func() { restartOnce.Do(func() { close(restart) }) }
	srv, err := console.New(console.Options{
		Config: cfg, Store: db, Bus: bus, I18n: bundle, WebUI: ui, Metrics: mc, Jobs: registry, PBX: link, Live: hub, Calling: calls, Forwarding: statuses, Presence: pres, Queues: queueService, Supervisor: sup, Voicemail: vm, Fax: faxes, Certs: certManager, Clock: clockCheck, Media: mediaFolder, Push: push, MobilePush: mobile, Notifier: notifier, Recording: rec, Lookup: lookups,
		Security: sec, CallLimits: callLimits, Webhooks: webhookService, RoutePoints: points, Sites: siteSrv.svc, Widgets: widgets,
		PhoneStore: phones, Meetings: meetingService, CallFlows: flows, Readings: readings, Discord: discordService, Secret: secret, Version: version(), Commit: Commit, BuildDate: BuildDate, Restart: askRestart, StartCheck: first.startCheck(),
	})
	if err != nil {
		log.Printf("FATAL: %v", err)
		return exitFailed
	}
	notifier.SetConnected(srv.WebCaller().Connected)
	go srv.WebCaller().EndSessionsAfterCalls(ctx)
	// A closed tab or an ended session leaves no call up (#1834)
	if link != nil {
		srv.WebCaller().EndCallsThrough(link)
		tellOnSite(ctx, feats.onsite, db, srv, calls, link, mediaFolder.Library(), cfg)
		link.SetEmergencyDetails(func(ctx context.Context, deviceID string) pbx.EmergencyDetails {
			return pbx.EmergencyDetails{Owner: srv.WebCaller().Owner(deviceID), Push: mobile.KeptFor(ctx, deviceID)}
		})
		mobile.SetKept(link.KeptPush)
	}
	// Idle web callers and apps move off a SIP keeper an update drains (#2319)
	go srv.WebCaller().MoveFromOldKeepers(ctx, sipws.PBXCalls(link))
	siteSrv.setHandler(certManager, srv, srv.Phones())
	flowRuntime.SetOutbox(&callflows.MessageLimits{DB: db, Countries: func(departmentID int64) []string {
		return callLimits.AllowedCountries(strconv.FormatInt(departmentID, 10))
	}})
	deps := srv.Deps()
	if deps.Mail != nil {
		deps.Mail.SetAttachmentSource(callflows.RecordingSource, callflows.RecordingAttachment(db, rec))
	}
	flowRuntime.SetMailer(callflows.MailQueue{Service: deps.Mail, DB: db,
		Text: func(key string) string { return deps.I18n.T(deps.DefaultLanguage(), key, nil) }})
	flowRuntime.SetMessages(callflows.Messages{Chat: srv.Chat(), Webhooks: webhookService})
	if sp := srv.Deps().Speech; sp != nil {
		flowRuntime.SetSpeech(&transcripts.FlowSpeech{Service: sp, MediaDir: cfg.MediaDir, SpoolDir: cfg.AsteriskSpoolDir})
	}
	ln, err := hooks.listener, error(nil)
	if ln == nil {
		ln, err = net.Listen("tcp", cfg.Addr())
	}
	if err != nil {
		log.Printf("FATAL: listen on %s (NEOPBX_HOST or NEOPBX_PLAIN_HOST, NEOPBX_PORT): %v", cfg.Addr(), err)
		return exitFailed
	}
	httpSrv := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          log.New(logWriter{}, "", 0),
	}
	served := make(chan error, 1)
	go func() { served <- httpSrv.Serve(ln) }()
	web, err := startWeb(cfg, certManager, srv)
	if err != nil {
		log.Printf("FATAL: %v", err)
		httpSrv.Close()
		link.Stop()
		return exitFailed
	}
	phoneSrv, err := startPhones(cfg, certManager, srv, srv.Phones())
	if err != nil {
		log.Printf("FATAL: %v", err)
		web.shutdown(context.Background())
		httpSrv.Close()
		link.Stop()
		return exitFailed
	}
	// The manager's background work, and with it the first ACME order,
	// starts once the listeners that answer the challenges are open.
	if err := certManager.Start(ctx); err != nil {
		log.Printf("FATAL: the certificate: %v", err)
		phoneSrv.shutdown(context.Background())
		web.shutdown(context.Background())
		httpSrv.Close()
		link.Stop()
		return exitFailed
	}
	// An update is through once the server answers: its database takes its
	// place before the jobs start, which also delete
	if err := finishFirstStart(ctx, first, ln.Addr(), db, signals, hooks.stop); err != nil {
		log.Printf("FATAL: the update to %s: %v", version(), err)
		certManager.Stop()
		phoneSrv.shutdown(context.Background())
		web.shutdown(context.Background())
		httpSrv.Close()
		link.Stop()
		return exitFailed
	}
	// If an admin stopped the server while it was still starting, exit cleanly
	// without counting a failed start.
	select {
	case sig := <-signals:
		log.Printf("Stopping on %s", sig)
		certManager.Stop()
		phoneSrv.shutdown(context.Background())
		web.shutdown(context.Background())
		httpSrv.Close()
		link.Stop()
		return exitOK
	case <-hooks.stop:
		log.Printf("Stopping")
		certManager.Stop()
		phoneSrv.shutdown(context.Background())
		web.shutdown(context.Background())
		httpSrv.Close()
		link.Stop()
		return exitOK
	default:
	}
	up = true
	if err := pluginhost.MarkReady(cfg.DataDir); err != nil {
		log.Printf("WARN: plugins: reset failed-start counter: %v", err)
	}
	go first.keepSettled(ctx, dbupdate.FilesOf(sqliteFile(cfg), cfg.DataDir))
	registry.Start(ctx)
	siteSrv.listenQUIC(ctx, cfg, certManager)

	log.Printf("NeoPBX %s on http://%s, database %s at migration %04d, data in %s", version(), ln.Addr(), db.Dialect(), res.To, cfg.DataDir)
	if m := startup.Ready(time.Now()); m != nil {
		log.Printf("The update from %s to %s is complete", m.From, m.To)
	}
	if err := updater.WriteRan(cfg.DataDir, version()); err != nil {
		log.Printf("WARN: update: note the version that runs: %v", err)
	}
	reloads := reload.NewHandler()
	reloads.OnReload(func() error {
		saved, err := db.AllConfig(ctx)
		if err != nil {
			return err
		}
		next, err := config.Load(os.Getenv, saved)
		if err != nil {
			return err
		}
		logging.Setup(next.LogFormat, next.LogLevel)
		serverzone.Set(next.TimeZone)
		bundle.SetDefault(next.DefaultLanguage)
		if clockCheck != nil {
			clockCheck.ApplyConfig(clockConfig(next))
		}
		bus.SettingsChanged(events.SettingsConfig)
		return nil
	})
	reloads.OnReload(func() error {
		certManager.Refresh(ctx)
		return nil
	})
	reloads.OnReload(func() error {
		err := bundle.Load()
		bus.SettingsChanged(events.SettingsI18n)
		return err
	})
	stopReload := make(chan struct{})
	reloads.ListenSIGHUP(stopReload)
	defer close(stopReload)

	if hooks.ready != nil {
		hooks.ready(ln.Addr().String(), askRestart)
	}

	code = exitOK
	select {
	case sig := <-signals:
		log.Printf("Stopping on %s", sig)
	case <-hooks.stop:
		log.Printf("Stopping")
	case <-restart:
		log.Printf("Stopping for a restart")
		code = exitRestart
	case err := <-served:
		log.Printf("ERROR: the listener stopped: %v", err)
		code = exitFailed
	case err := <-web.served:
		log.Printf("ERROR: the HTTPS or HTTP listener stopped: %v", err)
		code = exitFailed
	case err := <-phoneSrv.served:
		log.Printf("ERROR: a listener for desk phones stopped: %v", err)
		code = exitFailed
	}
	link.Leaving()
	goodbye := siteSrv.stopping()
	first.stopNow()
	shutdown, done := context.WithTimeout(context.Background(), console.ShutdownTimeout)
	defer done()
	if err := httpSrv.Shutdown(shutdown); err != nil {
		log.Printf("WARN: requests still running at the stop: %v", err)
	}
	web.shutdown(shutdown)
	phoneSrv.shutdown(shutdown)
	srv.Sockets().Close(console.ShutdownTimeout)
	registry.Stop()
	certManager.Stop()
	// A flow's mail or request still out finishes while the engine runs
	if !flowRuntime.WaitAtMost(console.ShutdownTimeout) {
		log.Printf("WARN: call flow work was still out at the stop")
	}
	link.Stop()
	goodbye()
	srv.Sockets().CloseLate(time.Second)
	cancel()
	log.Printf("Stopped")
	return code
}

// newMetrics is the collector the settings ask for, nil with
// NEOPBX_METRICS off.
func newMetrics(cfg *config.Config, db *store.DB, bus *events.Bus) *metrics.Collector {
	if !cfg.Metrics {
		return nil
	}
	mc := metrics.New(metrics.Settings{
		Runtime: cfg.MetricsRuntime, HTTP: cfg.MetricsHTTP, DB: cfg.MetricsDB, Auth: cfg.MetricsAuth,
		Events: cfg.MetricsEvents, Jobs: cfg.MetricsJobs, Asterisk: cfg.MetricsAsterisk, TLS: cfg.MetricsTLS, Version: version(),
	})
	mc.DB().AddPool(func() metrics.PoolStats {
		s := db.Stats()
		return metrics.PoolStats{Driver: db.Dialect().String(), InUse: s.InUse, Idle: s.Idle, MaxOpen: s.MaxOpen}
	})
	mc.SetEventSource(bus)
	return mc
}

// logWriter sends the HTTP server's own errors to the log as warnings.
type logWriter struct{}

func (logWriter) Write(p []byte) (int, error) {
	log.Printf("WARN: http: %s", strings.TrimSpace(string(p)))
	return len(p), nil
}

// newWidgets makes the live chat widgets' service over the store, with
// the office hours of core calling.
func newWidgets(db *store.DB, calls *calling.Store) *widget.Service {
	return widget.NewService(widget.Options{DB: db, Hours: calls.Schedules().HoursState})
}

// standbyLeavesAsteriskOff turns the link to Asterisk off on a standby
// server and reports whether it did. A standby holds no trunk
// registrations, writes nothing into Asterisk and runs no call engine, so
// it ends no channel, until it takes over (docs/failover.md).
func standbyLeavesAsteriskOff(saved map[string]string, cfg *config.Config) bool {
	if !failover.IsStandby(saved) || !cfg.Asterisk {
		return false
	}
	cfg.Asterisk, cfg.AsteriskWaits = false, true
	return true
}
