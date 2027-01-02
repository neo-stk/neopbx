package kit

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/cdr"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
	"github.com/neodeskapp/neopbx/neopbx-server/transcripts"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// Deps is what a route group gets in Register: the route table, the
// server's services, and the guards as methods (guards.go).
//
// A field a test leaves nil is a service the group under test does not
// use; the server fills every field.
type Deps struct {
	// Router is the route table, behind the whole pipeline.
	Router *Router

	Config  *config.Config
	Store   *store.DB
	Bus     *events.Bus
	I18n    *i18n.Bundle
	Limits  *limits.Set
	Sockets *ws.Registry
	Jobs    *jobs.Registry
	// Housekeeping takes the retention rules of the parts' tables.
	Housekeeping *housekeeping.Service
	// Metrics is nil when NEOPBX_METRICS is off.
	Metrics *metrics.Collector

	// Mail is the mail service, nil without a store.
	Mail *mail.Service

	// PBX is the link to Asterisk, nil when NEOPBX_ASTERISK is off. Its
	// methods answer as "off" on nil.
	PBX *pbx.Service
	// Moves moves a person's calls between their devices
	// (docs/own-devices.md): the call engine behind PBX. Nil without a
	// link to Asterisk.
	Moves Moves
	// Live is the live state of calls, registrations and presence
	// (package live). Its methods answer empty on nil.
	Live *live.Hub
	// Calling is the store of core calling: extensions, devices, trunks,
	// DIDs, rules and the call journal. Nil without a store.
	Calling *calling.Store
	// Queues is the store and engine side of the call queues. Nil without
	// a store.
	Queues *queuestore.Service
	// Forwarding is the store of statuses and forwarding rules. Nil
	// without a store.
	Forwarding *forwarding.Store
	// Presence follows BLF and presence (package presence). Nil without
	// a store.
	Presence *presence.Service
	// Supervisor holds the call centre's live tools: listen-in sessions,
	// queue supervisors and wallboards (package supervisor). Nil without
	// a store.
	Supervisor *supervisor.Service
	// Fax is the fax server (package fax). Nil without a store.
	Fax *fax.Service
	// Pictures takes people's pictures from sign-ins (package
	// pictures). Set with the routes; nil without a store.
	Pictures *pictures.Service

	// Voicemail is the voicemail service (package voicemail). Nil without
	// a store.
	Voicemail *voicemail.Service

	// HasPage reports whether the web app's build has a page at a path;
	// known is false when it cannot tell (webui.Host.HasPage). nil in
	// tests without a web app.
	HasPage func(path string) (has, known bool)

	// UIBase is the path the web app's build is served under ("/pbx"),
	// "" at the root (webui.Host.Base). The server's redirects into the
	// console stay under it. nil in tests without a web app.
	UIBase func() string

	// TellPhones tells phones, by id, to fetch their files again (the
	// check-sync NOTIFY) and logs what failed; set by the provisioning
	// routes, nil without them.
	TellPhones func(r *http.Request, phones []calling.MovedPhone)

	// ResyncPhones sends the phones, by id, the check-sync NOTIFY after a
	// change of the keys their files hold (#766), and audits it with the
	// reason; set by the provisioning routes, nil without them.
	ResyncPhones func(r *http.Request, phones []string, reason string)

	// PhoneAuthority counts the phones that do not have the authority of the
	// server's certificate yet (waits), and those of models nothing hands it
	// to (never); both 0 with a certificate from a public authority. Set by
	// the provisioning routes, nil without them.
	PhoneAuthority func(ctx context.Context) (waits, never int, err error)

	// PhonesLacking names phones that would refuse the certificate that waits
	// for them (certs.Status.Waits), some of them when there are many, and
	// counts them all. Set by the provisioning routes, nil without them.
	PhonesLacking func(ctx context.Context) (phones []LackingPhone, total int, err error)

	// EndingMakerAuthorities names the phone makers with phones here whose
	// certificate authority ends within a year of now, or has ended: the one
	// this version ships last, or an earlier one that phones still have a
	// certificate of. Set by the provisioning routes, nil without them.
	EndingMakerAuthorities func(ctx context.Context, now time.Time) ([]EndingMakerAuthority, error)

	// PhoneCertificatesRequired says whether phones of a maker with a known
	// authority need a valid device certificate for their settings. Set by the
	// provisioning routes, nil without them.
	PhoneCertificatesRequired func(ctx context.Context) (bool, error)

	// KeysChanged tells the phone of a device to fetch its files after its
	// keys changed (#293). Unlike ResyncPhones it opens no provisioning
	// window, as a device's own person may change its keys; set by the
	// provisioning routes, nil without them.
	KeysChanged func(r *http.Request, device int64)

	// DoorChanged tells the phone records of a door station's extension to
	// fetch their files after its door changed (#1197); set by the
	// provisioning routes, nil without them.
	DoorChanged func(r *http.Request, extension int64)

	// SharedBases are the models of DECT bases with one SIP setting for
	// all their handsets (provisioning.Model.SharesSIPSettings), whose
	// handsets' devices do what the base's does (#2616); set by the
	// provisioning routes.
	SharedBases []string

	// Certs holds the server's certificate (package certs). nil in tests
	// that do not need it.
	Certs *certs.Manager

	// Clock checks the server's clock against NTP (package timesync). nil
	// while NEOPBX_TIMESYNC is off; its State then is timesync.StateOff.
	Clock *timesync.Service

	// FoundSources look for files a restored database does not know, for the
	// parts no field here names.
	FoundSources []found.Source
	// Media is the media folder: sound packs, prompt sets and recordings,
	// music on hold. nil on a server without a store.
	Media *media.Service

	// Secret is the server secret, for keys made from it (the PINs of
	// conference rooms and hot desking). Empty in tests that do not need
	// it.
	Secret string
	// Readings say when calls run on older settings (package refresh). Its
	// Behind answers never on nil.
	Readings *refresh.Readings
	// Recording records calls (package recording). Nil without a store.
	Recording *recording.Service
	// Found is what the server has on its disk and its backup targets and a
	// restored database does not know (package found). The backup routes
	// make it. Nil without a store.
	Found *found.Service
	// Security is the attack protection, which knows who sends too many SIP
	// requests; nil without a store.
	Security *security.Service
	// CallRecords writes the ended calls to a file or a socket (package
	// cdr); nil without a store.
	CallRecords *cdr.Service
	// Lookup asks the lookup providers who a number belongs to (package
	// lookup). Nil without a store.
	Lookup *lookup.Service
	// Sites is the server's end of the remote site gateways' tunnels
	// (package sites). The sites routes make one when it is nil.
	Sites *sites.Service
	// Widgets runs the live chat widgets (package widget). Nil without a
	// store.
	Widgets *widget.Service
	// Speech makes transcripts and summaries (package transcripts). Nil
	// without a store.
	Speech *transcripts.Service

	// Version, Commit and BuildDate describe the running build.
	Version, Commit, BuildDate string

	// Permitted reports whether the request's identity has a permission
	// ("metrics.view", "extension.edit"). The permissions part sets it;
	// until then nil, and every permission guard refuses. err is a failed
	// lookup, answered 503.
	Permitted func(r *http.Request, permission string) (bool, error)

	// PublicAddress returns the server's public console URL: the one saved in
	// Sign-in settings (or derived from a saved certificate host), else
	// Config.PublicURL. Nil in tests without authn.
	PublicAddress func(ctx context.Context) string

	// Restart asks the process to stop and exit with status 3, which the
	// service manager answers with a start. nil in tests.
	Restart func()
	// StartCheck holds the health check back while an update is not
	// through; nil holds nothing.
	StartCheck *StartCheck
}

// DefaultLanguage is the language of a request that names none: the one
// Settings › General saved, else the start's.
func (d *Deps) DefaultLanguage() string {
	if d.I18n != nil {
		if def := d.I18n.Default(); def != "" {
			return def
		}
	}
	if d.Config != nil && d.Config.DefaultLanguage != "" {
		return d.Config.DefaultLanguage
	}
	return "en"
}

// PublicURL is the server's public console URL: the one saved in the
// database, else the start's configuration.
func (d *Deps) PublicURL(ctx context.Context) string {
	if d == nil {
		return ""
	}
	if d.PublicAddress != nil {
		return d.PublicAddress(ctx)
	}
	if d.Config != nil {
		return d.Config.PublicURL
	}
	return ""
}

// DataDir is the server's data folder, "" without a configuration.
func (d *Deps) DataDir() string {
	if d.Config == nil {
		return ""
	}
	return d.Config.DataDir
}

// AccessChanged says, after the commit, that who belongs where changed: a
// membership, a system role, what a role may do, whether an account is active,
// an extension's person or multi-company mode (#766). The presence world goes at once, so the next read is current;
// the event (events.TypeAccessChanged) makes the event sockets drop the
// grants they hold and the voicemail service read its boxes again.
func (d *Deps) AccessChanged() {
	if d.Presence != nil {
		d.Presence.Invalidate()
	}
	d.Bus.AccessChanged()
}

// Job adds background work that runs while the server does. run must
// return when its context ends.
func (d *Deps) Job(name string, run func(ctx context.Context)) {
	d.Jobs.Add(name, run)
}

// Moves is what the own devices routes need of the call engine.
type Moves interface {
	OwnCalls(ctx context.Context, who engine.Person) ([]engine.OwnCall, error)
	MoveCall(ctx context.Context, req engine.MoveRequest) (engine.MoveState, error)
	AnswerPending(ctx context.Context, req engine.AnswerPendingRequest) (engine.AnswerPendingState, error)
	DeclineWakeOn(ctx context.Context, callID, deviceID string) error
	KeptBy(deviceID, owner string) bool
}

// ConsolePath is the console's page p ("/login") as a browser reaches it:
// under the base path the web app was built for (UIBase).
func (d *Deps) ConsolePath(p string) string {
	if d == nil || d.UIBase == nil {
		return p
	}
	return d.UIBase() + p
}

// ConsoleURL is the absolute link to the console's page p on the server at
// origin (routeutil.BaseURL, the public URL), "" for no origin.
func (d *Deps) ConsoleURL(origin, p string) string {
	if origin == "" {
		return ""
	}
	return strings.TrimSuffix(origin, "/") + d.ConsolePath(p)
}

// EndingMakerAuthority is a phone maker whose certificate authority ends
// soon or has ended.
type EndingMakerAuthority struct {
	Maker string
	Ends  time.Time
	// Newer says that this version ships a later authority of the maker: Ends
	// is the end of the one before.
	Newer bool
	// Phones is how many phones of the maker are set up, with Newer those that
	// have a certificate of the authority that ends. Names are the phones the
	// server saw such a certificate of.
	Phones int
	Names  []string
	// Models are the maker's models.
	Models []string
	// Required says that phones without a certificate the server can check get
	// no settings.
	Required bool
}

// LackingPhone is a desk phone that would refuse the server's next
// certificate.
type LackingPhone struct {
	ID string
	// Why is one of provisioning's Authority constants.
	Why string
	// Model names the maker too; Number and Name are its extension's.
	Model, Number, Name string
	DepartmentID        int64
	// LastFetchAt is when it last fetched its settings.
	LastFetchAt time.Time
}
