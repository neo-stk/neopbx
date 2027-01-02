// Package console is the server's HTTP side: one handler for the console,
// the API and the web caller on one listener. New builds the services
// every route group shares (kit.Deps), registers the groups (routes.go)
// and chains the request pipeline in front of them (pipeline.go).
package console

import (
	"context"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/cdr"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/csrf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	discordroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/discord"
	meetingroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/owndevices"
	provroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/security"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/livechat"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
	"github.com/neodeskapp/neopbx/neopbx-server/transcripts"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
	"github.com/neodeskapp/neopbx/neopbx-server/webpush"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// Options are what the start hands the console.
type Options struct {
	Config *config.Config
	Store  *store.DB
	Bus    *events.Bus
	I18n   *i18n.Bundle
	WebUI  *webui.Host
	// Metrics is nil when NEOPBX_METRICS is off.
	Metrics *metrics.Collector
	Jobs    *jobs.Registry
	// PBX is the link to Asterisk, nil when NEOPBX_ASTERISK is off.
	PBX *pbx.Service
	// Live is the live state the push service sends (package live); nil
	// sends nothing.
	Live *live.Hub
	// Calling is the store of core calling; nil makes one on Store.
	Calling *calling.Store
	// Queues is the call queues' service; nil makes one on Store, without
	// an engine.
	Queues *queuestore.Service
	// Forwarding is the store of statuses and forwarding rules; nil makes
	// one on Store.
	Forwarding *forwarding.Store
	// Presence follows BLF and presence; nil makes one on Store.
	Presence *presence.Service
	// Pictures takes people's pictures from sign-ins; nil makes one on
	// Store.
	Pictures *pictures.Service
	// Supervisor holds the call centre's live tools; nil makes one on
	// Store, without an engine.
	Supervisor *supervisor.Service
	// Fax is the fax server; nil makes one on Store without a link to
	// the call engine.
	Fax *fax.Service
	// Voicemail is the voicemail service; nil makes one on Store.
	Voicemail *voicemail.Service
	// Clock is the clock check, nil while it is off.
	Clock *timesync.Service

	// Certs holds the server's certificate. Nil makes a manager without
	// Asterisk and background work, for tests.
	Certs *certs.Manager
	// Secret signs the CSRF tokens (config.LoadSecret).
	Secret string
	// PhoneStore holds the provisioned desk phones and their devices; nil
	// makes the database's (provisioning/dbstore) when there is a store.
	PhoneStore provisioning.Store
	// PhoneRedirector returns the client of a vendor's redirect service;
	// nil reads the accounts in the provisioning settings. Tests set a
	// fake.
	PhoneRedirector func(ctx context.Context, service string) (provisioning.Redirector, error)
	// PhoneNotifier sends the phones' resync and reboot NOTIFYs instead of
	// Asterisk; nil uses the PBX link. For tests.
	PhoneNotifier provisioning.Notifier

	Version, Commit, BuildDate string

	// Restart asks the process to restart (exit status 3).
	Restart func()
	// StartCheck holds the health check back while an update is not
	// through; nil holds nothing.
	StartCheck *kit.StartCheck

	// Now is the clock of sign-in and sessions; nil is time.Now.
	Now func() time.Time

	// Media is the media folder with the prompts (media.Open). nil with a
	// store gives one over cfg.MediaDir without sound packs.
	Media *media.Service

	// Readings say when calls run on older settings; nil never does.
	Readings *refresh.Readings
	// Recording records calls; nil with a store makes one over the media
	// folder.
	Recording *recording.Service
	// Sites is the end of the remote site gateways' tunnels; nil makes
	// one without QUIC or provisioning.
	Sites *sites.Service

	// Widgets runs the live chat widgets (package widget); nil with a
	// store makes one without calls.
	Widgets *widget.Service

	// Speech makes transcripts and summaries; nil with a store makes one
	// with its folder in the data folder (docs/speech.md).
	Speech *transcripts.Service

	// Lookup is the lookup providers (package lookup); nil with a store
	// makes one.
	Lookup *lookup.Service

	// MailTransport sends the mails; nil is SMTP, or the sink when
	// NEOPBX_MAIL_SINK_DIR is set. Tests set their own.
	MailTransport mail.Transport

	// Security is the attack protection (docs/security.md); nil with a
	// store makes one. CallLimits are the limits of outside calls; nil
	// makes them over the store.
	Security   *security.Service
	CallLimits *security.CallLimits

	// WebCaller configures the web caller's credentials and SIP socket;
	// the zero value is the server's own (console/sipws).
	WebCaller sipws.Options

	// Push sends the web caller's Web Push messages; nil makes one on
	// Store (webpush).
	Push       *webpush.Service
	MobilePush *mobilepush.Service
	Notifier   *notifications.Notifier
	// Meetings is the video meetings service; nil makes one over the
	// store with meetings off (docs/meetings.md).
	Meetings *meetings.Service
	// CallFlows is the call flow store the call engine runs flows from,
	// with its Runtime: "Call my phone" places its trial through it. With
	// a phone system (PBX) it must be given; without one the console makes
	// a store of its own.
	CallFlows *callflows.Store
	// Discord is the Discord voice channels' service; nil makes one over
	// the store that runs no bot (docs/discord.md).
	Discord *discordcalls.Service

	// Webhooks sends events to other systems; nil makes one on Store
	// (NewWebhooks). The console runs its jobs either way.
	Webhooks *webhooks.Service
	// RoutePoints runs the route points in the call engine; nil makes one
	// without an engine, which keeps them in the store only.
	RoutePoints *routepoints.Runtime

	// The seams where the sign-in part plugs in. When all are nil and the
	// server has a store, console/authn fills them; a test may set its own.
	Seams Seams
}

// Seams are the steps the sign-in and permissions parts provide. Until
// they exist every request is signed out.
type Seams struct {
	// Identify is the sign-in step: it reads the session cookie or the
	// API token and calls kit.SetIdentity. It may answer the request
	// itself (an expired session, a revoked token) and not call next.
	Identify kit.Middleware
	// Access is the permissions step after the CSRF token: it loads what
	// the identity may do and may refuse the request (a disabled account,
	// a network the console is locked to).
	Access kit.Middleware
	// CookieAuth reports whether a cookie authenticates the request, for
	// the CSRF gate (csrf.Options.CookieAuth).
	CookieAuth func(r *http.Request) bool
	// Permitted answers the permission guards (kit.Deps.Permitted).
	Permitted func(r *http.Request, permission string) (bool, error)
	// SocketSubject names who opens a socket (ws.Options.Subject).
	SocketSubject func(r *http.Request) string
	// CSRFBinding is the value a request's CSRF token is bound to: one
	// only its session has (csrf.Options.Binding).
	CSRFBinding func(r *http.Request) string
}

// empty reports seams nobody set.
func (s Seams) empty() bool {
	return s.Identify == nil && s.Access == nil && s.CookieAuth == nil && s.Permitted == nil &&
		s.SocketSubject == nil && s.CSRFBinding == nil
}

// Server is the console's handler.
type Server struct {
	deps     *kit.Deps
	auth     *authn.Service
	handler  http.Handler
	sockets  *ws.Registry
	pipeline http.Handler
	// webCaller is the web caller's socket, nil without a store.
	webCaller *sipws.Proxy
	// guests is the website visitors' SIP socket, nil without a store.
	guests *sipws.Guests
	chat   *chat.Service
	// security refuses blocked addresses; nil without a store.
	security *security.Service
	trust    httpx.TrustProxy
	// phones is the desk phone provisioning engine, nil without a store.
	phones *provisioning.Service
}

// New builds the console: its services, its routes and the pipeline.
func New(o Options) (*Server, error) {
	cfg := o.Config
	if cfg == nil || o.I18n == nil || o.WebUI == nil || o.Jobs == nil {
		return nil, fmt.Errorf("console: Config, I18n, WebUI and Jobs are required")
	}
	if o.Certs == nil {
		// A console without the start's manager (a test) gets one of its
		// own in the data folder, from the settings it was given.
		db := o.Store
		m, err := certs.NewManager(certs.Options{DataDir: cfg.DataDir,
			Load: func(ctx context.Context) (certs.Settings, error) {
				if db == nil {
					return cfg.CertSettings(), nil
				}
				saved, err := db.AllConfig(ctx)
				if err != nil {
					return certs.Settings{}, err
				}
				c, err := cfg.Reload(saved)
				if err != nil {
					return certs.Settings{}, err
				}
				return c.CertSettings(), nil
			}})
		if err != nil {
			return nil, err
		}
		if err := m.Load(context.Background()); err != nil {
			return nil, err
		}
		o.Certs = m
	}
	var auth *authn.Service
	if o.Store != nil {
		var err error
		if auth, err = authn.New(authn.Options{Store: o.Store, Config: cfg, Secret: o.Secret, Now: o.Now, Metrics: o.Metrics.Auth()}); err != nil {
			return nil, err
		}
		if o.Seams.empty() {
			o.Seams = Seams{
				Identify: auth.Identify, Access: auth.Access, CookieAuth: auth.CookieAuth,
				Permitted: auth.Permitted, SocketSubject: auth.SocketSubject, CSRFBinding: auth.CSRFBinding,
			}
		}
	}
	protector, err := csrf.New(csrf.Options{
		Secret:     o.Secret,
		Secure:     func(r *http.Request) bool { return cfg.TrustProxy.Scheme(r) == "https" },
		CookieAuth: o.Seams.CookieAuth,
		Binding:    o.Seams.CSRFBinding,
	})
	if err != nil {
		return nil, err
	}
	sockets := ws.New(ws.Options{
		Subject: o.Seams.SocketSubject,
		Origins: ws.OriginPolicy{Allowed: cfg.WSAllowedOrigins, Host: cfg.TrustProxy.Host, HTTPS: overHTTPS(cfg, auth)},
	})
	set := limits.NewSet(limits.Options{
		ClientIP: cfg.TrustProxy.ClientIP,
		UserKey:  userKey,
		API:      cfg.RateLimitAPI, Read: cfg.RateLimitRead, Write: cfg.RateLimitWrite, Login: cfg.RateLimitLogin,
		SecondFactor: cfg.RateLimitSecondFactor,
		OnRefused:    func(limit string) { o.Metrics.Auth().RateLimited(limit) },
	})
	defaultLang := func() string {
		if def := o.I18n.Default(); def != "" {
			return def
		}
		return cfg.DefaultLanguage
	}
	var house *housekeeping.Service
	var mailer *mail.Service
	var madeCalling bool
	if o.Store != nil {
		if o.Calling == nil {
			madeCalling = true
			if o.Calling, err = calling.New(o.Store, o.Secret); err != nil {
				return nil, err
			}
		}
		if o.Queues == nil {
			o.Queues = queuestore.NewService(o.Store, o.Bus, nil, nil)
		}
		if o.Presence == nil {
			o.Presence = presence.New(presence.Options{DB: o.Store, Bus: o.Bus})
			o.Calling.OnChange(o.Presence.Invalidate)
		}
		if o.Supervisor == nil {
			o.Supervisor = supervisor.New(o.Store, nil, defaultLang)
		}
		if o.Voicemail == nil {
			if o.Voicemail, err = voicemail.New(voicemail.Options{DB: o.Store, Secret: o.Secret, Bus: o.Bus, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, o.Store), Now: o.Now,
				DefaultLanguage: defaultLang}); err != nil {
				return nil, err
			}
			o.Voicemail.Follow(o.Calling)
		}
		house = housekeeping.New(o.Store)
		if auth != nil {
			auth.Housekeeping(house)
			tr := o.MailTransport
			if tr == nil && cfg.MailSinkDir != "" {
				tr = &mail.Sink{Dir: cfg.MailSinkDir}
			}
			mailer = mail.New(mail.Options{Store: o.Store, Sealer: auth.Sealer(), Transport: tr,
				Inline: []mail.Inline{brandmail.Logo()}, Now: o.Now})
			mailer.Housekeeping(house)
			o.Jobs.Add("mail", mailer.Run)
		}
		if o.Forwarding == nil {
			o.Forwarding = forwarding.New(o.Store, o.Bus)
			o.Calling.OnChange(o.Forwarding.Changed)
		}
		fw := o.Forwarding
		fw.SetSchedule(cfg.StatusSchedule)
		o.Jobs.Add("status schedule", func(ctx context.Context) { fw.Run(ctx, 0) })
		if o.Fax == nil {
			o.Fax = fax.New(fax.Options{DB: o.Store, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, o.Store), SpoolDir: cfg.AsteriskSpoolDir, I18n: o.I18n, Bus: o.Bus,
				Now: o.Now, DefaultLanguage: defaultLang,
				MailAllAuthHeaders: cfg.FaxMailAllAuthHeaders})
			if err := o.Fax.Reload(context.Background()); err != nil {
				return nil, err
			}
		}
		o.Fax.SetMail(mailer)
		// Numbers entered from now on listen for fax machines as the fax
		// settings say, and the engine learns about it with the next
		// change of calling (fax.Changed tells calling, so this only
		// reads the boxes again instead).
		fax.WatchNumbers(o.Calling)
		faxes := o.Fax
		o.Calling.OnChange(func() {
			if err := faxes.Reload(context.Background()); err != nil {
				logging.Logf("fax", "WARN: reload: %v", err)
			}
		})
		o.Jobs.Add("fax", o.Fax.Run)
		o.Jobs.Add("fax print", o.Fax.RunPrints)
		if auth != nil {
			o.Fax.SetSealer(auth.Sealer())
			o.Jobs.Add("fax mail", o.Fax.RunMail)
		}
		house.Add(calling.JournalRule(o.Store))
		house.Add(dbstore.FetchRule())
		if o.PhoneStore == nil {
			if o.PhoneStore, err = dbstore.New(o.Store, o.Calling, o.Secret); err != nil {
				return nil, err
			}
		}
		house.Add(security.HousekeepingRule())
		if o.Security == nil {
			o.Security = security.New(security.Options{DB: o.Store, Bus: o.Bus, Now: o.Now})
			if err := o.Security.Load(context.Background()); err != nil {
				return nil, err
			}
		}
		if o.CallLimits == nil {
			o.CallLimits = security.NewCallLimits(o.Store, o.Now, serverzone.Location)
			if o.Calling.Guard() == nil {
				o.Calling.SetGuard(o.CallLimits)
			}
		}
		o.Jobs.Add("attack protection", o.Security.Run)
		o.Jobs.Add("call limits", o.CallLimits.Run)
		if auth != nil {
			sec := o.Security
			auth.SetObservers(sec.HandleSignIn, secroutes.ObservePassword(o.Store))
		}
		o.Jobs.Add("device credentials", o.Calling.RunCredentialExpiry)
		unseenDays := cfg.OwnDevicesUnseenDays
		o.Calling.SetUnseenAfter(func() time.Duration { return time.Duration(unseenDays) * 24 * time.Hour })
		o.Jobs.Add("unseen devices", o.Calling.RunUnseenDevices)
		if o.Sites != nil {
			// A device or extension switched off on its own page leaves
			// the sites' relay at once, not after its cache runs out (#642).
			o.Calling.OnChange(o.Sites.Invalidate)
		}
		house.Register(o.Jobs)
	}
	if o.Metrics != nil {
		o.Jobs.SetMetrics(o.Metrics.Jobs())
	}
	mediaFolder := o.Media
	if mediaFolder == nil && o.Store != nil {
		// A server built without the start's media folder (tests) gets one
		// without packs over the configured folder
		cat, err := prompts.Load()
		if err != nil {
			return nil, err
		}
		mediaFolder = media.New(cfg.MediaDir, o.Store, prompts.NewLibrary(cat))
	}
	var records *cdr.Service
	if o.Store != nil {
		records = cdr.New(o.Store, filepath.Join(cfg.DataDir, "call-records"))
	}
	rec := o.Recording
	if rec == nil && o.Store != nil {
		if rec, err = recording.New(recording.Options{Store: o.Store, MediaDir: cfg.MediaDir, DataDir: cfg.DataDir, SpoolDir: cfg.AsteriskSpoolDir, Secret: o.Secret,
			Library: mediaFolder.Library(), Bus: o.Bus}); err != nil {
			return nil, err
		}
		o.Jobs.Add("recording", rec.Run)
	}
	speechService := o.Speech
	if speechService == nil && o.Store != nil {
		if speechService, err = transcripts.New(transcripts.Options{Store: o.Store, Secret: o.Secret, Dir: filepath.Join(cfg.DataDir, "speech"),
			Voicemail: o.Voicemail, Recording: rec, DefaultLanguage: defaultLang}); err != nil {
			return nil, err
		}
		speechService.CleanTemp()
		o.Jobs.Add("speech", speechService.Run)
	}
	lookups := o.Lookup
	if lookups == nil && o.Store != nil {
		if lookups, err = lookup.New(lookup.Options{DB: o.Store, Secret: o.Secret}); err != nil {
			return nil, err
		}
		o.Jobs.Add("lookup journal", lookups.Run)
		o.Jobs.Add("lookup sign-ins", lookups.RunSignIns)
	}
	if lookups != nil {
		lookups.Housekeeping(house)
	}
	d := &kit.Deps{
		Router:       kit.NewRouter(),
		Config:       cfg,
		Store:        o.Store,
		Bus:          o.Bus,
		Readings:     o.Readings,
		I18n:         o.I18n,
		Limits:       set,
		Sockets:      sockets,
		Jobs:         o.Jobs,
		Housekeeping: house,
		Metrics:      o.Metrics,
		Mail:         mailer,
		PBX:          o.PBX,
		Moves:        movesOf(o),
		Live:         o.Live,
		Calling:      o.Calling,
		Queues:       o.Queues,
		Forwarding:   o.Forwarding,
		Presence:     o.Presence,
		Pictures:     o.Pictures,
		Supervisor:   o.Supervisor,
		Fax:          o.Fax,
		Voicemail:    o.Voicemail,
		Certs:        o.Certs,
		Clock:        o.Clock,
		HasPage:      o.WebUI.HasPage,
		UIBase:       o.WebUI.Base,
		Media:        mediaFolder,
		Secret:       o.Secret,
		Recording:    rec,
		CallRecords:  records,
		Security:     o.Security,
		Sites:        o.Sites,
		Widgets:      o.Widgets,
		Speech:       speechService,
		Lookup:       lookups,
		Version:      o.Version,
		Commit:       o.Commit,
		BuildDate:    o.BuildDate,
		Permitted:    o.Seams.Permitted,
		Restart:      o.Restart,
		StartCheck:   o.StartCheck,
	}
	d.Router.ReadJSONBodies(cfg.BodyLimitBytes)
	var phones *provisioning.Service
	if auth != nil {
		d.PublicAddress = auth.MailURL
		store := o.PhoneStore
		if store == nil {
			store = provisioning.NewMemoryStore()
		}
		if phones, err = provroutes.NewService(d, store, o.Secret, auth.Sealer()); err != nil {
			return nil, err
		}
		if o.PhoneRedirector != nil {
			phones.Redirector = o.PhoneRedirector
		}
		if o.PhoneNotifier != nil {
			phones.Notifier = o.PhoneNotifier
		}
	}
	if o.Security != nil && mailer != nil {
		o.Security.SetNotifier(&security.MailNotifier{DB: o.Store, Mail: mailer, I18n: o.I18n,
			Language: d.DefaultLanguage,
			BaseURL:  func() string { return d.ConsoleURL(d.PublicURL(context.Background()), "") },
			Zone:     serverzone.Location})
	}
	if o.Widgets == nil && o.Store != nil {
		o.Widgets = widget.NewService(widget.Options{DB: o.Store, Hours: o.Calling.Schedules().HoursState})
		d.Widgets = o.Widgets
	}
	if o.Widgets != nil && mailer != nil {
		o.Widgets.SetMail(livechat.NewMailer(d))
	}
	if o.Push == nil && o.Store != nil && auth != nil {
		if o.Push, err = NewPush(o.Store, o.Secret, cfg); err != nil {
			return nil, err
		}
	}
	if o.Push != nil && auth != nil {
		o.Push.SetSessionPolicy(func(ctx context.Context) (session.Policy, error) {
			settings, err := auth.Settings(ctx)
			return settings.Session, err
		})
	}
	if o.Meetings == nil && o.Store != nil {
		if o.Meetings, err = meetings.New(meetings.Options{DB: o.Store, Secret: o.Secret, DataDir: cfg.DataDir, DiskFull: storage.Full(cfg, o.Store)}); err != nil {
			return nil, err
		}
	}
	if o.Discord == nil && o.Store != nil && o.Secret != "" {
		if o.Discord, err = discordcalls.New(discordcalls.Options{DB: o.Store, Secret: o.Secret}); err != nil {
			return nil, err
		}
	}
	flows := o.CallFlows
	if flows == nil && o.Store != nil {
		if flows, err = callflows.New(o.Store, o.Secret); err != nil {
			return nil, err
		}
	}
	if o.PBX != nil && (flows == nil || flows.Runtime == nil) {
		// A store of the console's own would answer every trial call with
		// "no phone system"
		return nil, errors.New("console: a phone system needs the call engine's call flows (Options.CallFlows with its Runtime)")
	}
	madeMobile := false
	if auth != nil && o.MobilePush == nil {
		madeMobile = true
		relayNets, _ := ssrfguard.ParseNetworks(cfg.PushRelayNetworks)
		o.MobilePush, err = mobilepush.New(mobilepush.Options{DB: o.Store, Secret: o.Secret, Now: o.Now, Registered: o.Live.Registered, RelayNetworks: relayNets})
		if err != nil {
			return nil, err
		}
	}
	if o.Calling != nil && o.MobilePush != nil && (madeCalling || madeMobile) {
		o.Calling.OnChange(o.MobilePush.TriggerRefresh)
	}
	if auth != nil && o.Notifier == nil {
		o.Notifier = notifications.New(o.Push, o.MobilePush)
		if o.Jobs != nil {
			o.Jobs.Add("push notifications", o.Notifier.Run)
		}
		if o.Voicemail != nil {
			o.Voicemail.SetPush(o.Notifier.Voicemail)
		}
		if o.Fax != nil {
			o.Fax.SetPush(o.Notifier.Fax)
			o.Fax.SetReceivedPush(o.Notifier.FaxReceived)
		}
	}
	chatGroup := registerRoutes(d, auth, phones, o.Push, o.MobilePush, o.Notifier, flows, o.Meetings, o.Discord)
	meetingroutes.Register(d, auth, o.Meetings)
	discordroutes.Register(d, auth, o.Discord)
	bindMCP, err := startWebhooks(d, auth, &o)
	if err != nil {
		return nil, err
	}
	if speechService != nil {
		// The mood scores of calls for those who may get them (#2844)
		lookups.SetScores(speechService)
		o.Webhooks.SetScores(speechService)
	}
	if chatGroup != nil && o.Webhooks != nil {
		// New conversations with people outside and their messages
		chatGroup.Service.SetWebhooks(o.Webhooks)
	}
	if auth != nil {
		if lp := startLivePush(d, auth); lp != nil {
			chatGroup.SetOnline(lp.Connected)
		}
	}
	if auth != nil && o.Security != nil {
		secroutes.Register(d, auth, o.Security, o.CallLimits)
	}
	if auth != nil {
		// Visitors' chats arrive in the team chat as the channel "web"
		// (#614).
		var chatService *chat.Service
		if chatGroup != nil {
			chatService = chatGroup.Service
		}
		livechat.Register(d, auth, o.Widgets, chatService)
	}
	s := &Server{deps: d, auth: auth, sockets: sockets, security: o.Security, trust: cfg.TrustProxy, phones: phones}
	if chatGroup != nil {
		s.chat = chatGroup.Service
	}
	if o.WebCaller.Devices == nil && o.Calling != nil {
		// The web caller's devices are core calling's (#214).
		o.WebCaller.Devices = webDevices{s: o.Calling, max: func() int {
			if d.Config == nil {
				return 0
			}
			return d.Config.OwnDevicesMax
		}}
	}
	if auth != nil || o.WebCaller.Sessions != nil {
		s.webCaller = sipws.Register(d, auth, o.WebCaller)
		// An app Asterisk refuses to dial counts as registered while the SIP
		// keeper holds its connection (#3247), and rings only once it is back
		o.MobilePush.SetSilent(func(device string) bool {
			return s.webCaller.Silent(device) || o.PBX.Refused(device)
		})
		if o.Calling != nil {
			o.Calling.OnChange(s.webCaller.CheckNow)
			o.Calling.OnDevicesRemoved(s.webCaller.Drop)
		}
		if o.Security != nil {
			s.webCaller.SetEmergencyOnly(o.Security.EmergencyOnly)
			o.Security.SetWebPhones(s.webCaller.Address)
		}
		if auth != nil {
			var chatSvc *chat.Service
			if chatGroup != nil {
				chatSvc = chatGroup.Service
			}
			owndevices.Register(d, auth, s.webCaller, chatSvc)
		}
		if o.Widgets != nil {
			s.guests = sipws.RegisterGuests(s.webCaller, guestGrants{o.Widgets}, "")
		}
	}
	s.pipeline = s.buildPipeline(o, protector)
	bindMCP(s)
	s.handler = s.measured(o.Metrics)
	return s, nil
}

// overHTTPS answers whether browsers reach this server at a host over
// https, for the origin policy of the sockets: the request came over https,
// or the console's saved address says so for that host, behind a proxy that
// NEOPBX_TRUST_PROXY does not name. Another name or address of the server
// over plain http, such as one in the local network, goes on as before.
func overHTTPS(cfg *config.Config, auth *authn.Service) func(*http.Request, string) bool {
	return func(r *http.Request, host string) bool {
		return cfg.TrustProxy.Scheme(r) == "https" ||
			auth != nil && strings.EqualFold(strings.TrimSuffix(auth.MailURL(r.Context()), ":443"), "https://"+host)
	}
}

// userKey is the signed-in identity as the rate limiters' key.
func userKey(r *http.Request) string {
	if who := kit.Who(r); who != nil {
		return fmt.Sprint(who.UserID)
	}
	return ""
}

// NewPush makes the web caller's push service over the store: its VAPID
// key is sealed with a key made from the server secret, and the contact in
// its tokens is the console's address.
func NewPush(db *store.DB, secret string, cfg *config.Config) (*webpush.Service, error) {
	sealer, err := auth.NewSealerFor(secret, "neopbx web push key")
	if err != nil {
		return nil, err
	}
	return webpush.New(webpush.Options{DB: db, Sealer: sealer, Subject: func() string { return authn.PublicURL(context.Background(), db, cfg) }}), nil
}

// Chat is the chat service, nil without a store.
func (s *Server) Chat() *chat.Service { return s.chat }

// Auth is the sign-in service, nil without a store.
func (s *Server) Auth() *authn.Service { return s.auth }

// Deps is the bundle the route groups got, for tests and the start.
func (s *Server) Deps() *kit.Deps { return s.deps }

// Phones is the desk phone provisioning engine, nil without a store. The
// phones' own listeners log failed TLS handshakes through it.
func (s *Server) Phones() *provisioning.Service { return s.phones }

// WebCaller is the web caller's SIP socket, nil without a store.
func (s *Server) WebCaller() *sipws.Proxy { return s.webCaller }

// Guests is the SIP socket of website visitors, nil without a store.
func (s *Server) Guests() *sipws.Guests { return s.guests }

// Sockets is the websocket registry, which the start closes on stop.
func (s *Server) Sockets() *ws.Registry { return s.sockets }

// ServeHTTP answers a request: an upgrade to a registered socket goes to
// the registry, everything else through the pipeline.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.sockets.Serves(r) {
		r = kit.Begin(r, s.trust, s.deps.I18n)
		if ip := kit.ClientIP(r); s.security != nil && socketBlocked(s.security.CheckConsole(ip), r.URL.Path) &&
			!(r.URL.Path == sipws.Path && s.security.EmergencyOnly(ip)) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("Forbidden\n"))
			return
		}
		if _, app := appsession.AccessToken(r); app {
			s.deps.Limits.API.Middleware(s.sockets).ServeHTTP(w, r)
			return
		}
		s.sockets.ServeHTTP(w, r)
		return
	}
	s.handler.ServeHTTP(w, r)
}

// socketBlocked reports whether a socket is refused for its address. After
// failed sign-ins the web caller's and the console's event sockets go on:
// both take nobody but who is signed in. At any other blocked address the web
// caller's opens for an emergency call (security.Service.EmergencyOnly).
func socketBlocked(v security.Verdict, path string) bool {
	return v.Blocked() && !(v.Reach == security.ReachSignIn && (path == sipws.Path || path == livepush.Path))
}

// measured puts the HTTP metrics in front of the pipeline. The route label
// is the pattern of the route that answers, or would have answered a
// request a step refused.
func (s *Server) measured(c *metrics.Collector) http.Handler {
	if c == nil {
		return s.pipeline
	}
	return c.HTTP().MiddlewareWithLookup(s.pipeline, func(r *http.Request) string {
		if route, ok := s.deps.Router.Find(r); ok {
			return route.Path
		}
		return ""
	})
}

// ShutdownTimeout is how long the stop waits for requests, jobs and
// sockets to end.
const ShutdownTimeout = 15 * time.Second

// guestGrants hands the guest socket the live chat widgets' call grants.
type guestGrants struct{ s *widget.Service }

func (g guestGrants) OpenGuest(ctx context.Context, token, origin, address string) (sipws.GuestCall, error) {
	c, err := g.s.OpenGrant(ctx, token, origin, address)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// movesOf is the call engine that moves a person's calls: the link's, or
// none without one (a nil *pbx.Service must not become a non-nil
// interface).
func movesOf(o Options) kit.Moves {
	if o.PBX != nil {
		return o.PBX
	}
	return nil
}
