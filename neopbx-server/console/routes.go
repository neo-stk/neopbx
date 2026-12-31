package console

import (
	"context"
	speechroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/speech"
	"io/fs"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	identityservice "github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/appsignin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/backups"
	bridgeroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/callfeatures"
	callflowroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/callrecords"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/certificates"
	chatroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/chat"
	clicktocallroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/clicktocall"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/departments"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/doors"
	faxroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/incoming"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/ivrmenus"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/languages"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/logs"
	lookuproutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/mailsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/me"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/mediasettings"
	mobilepushroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/mobilepush"
	musicroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/music"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/officehours"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/people"
	phonebookroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/phonebook"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/prompts"
	provroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/recordings"
	reportroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/reports"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/roles"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/settings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/shell"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	siteroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/supervision"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/sysadmin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/system"
	themeroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/themes"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/tokens"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/users"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/voicemail"
	webcallerroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/webcaller"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/notifications"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/themes"
	"github.com/neodeskapp/neopbx/neopbx-server/webpush"
)

// registerRoutes switches the route groups on. A new group is one line
// here; its routes go into openapi/openapi.json in the same change. The
// account groups need the sign-in service, which exists when the server
// has a store. It answers the chat, which learns later who is online.
func registerRoutes(d *kit.Deps, a *authn.Service, phones *provisioning.Service, push *webpush.Service, mobile *mobilepush.Service, notifier *notifications.Notifier, flows *callflows.Store, meet *meetings.Service, discord *discordcalls.Service, themeFetchOpts extkit.FetchOptions) *chatroutes.Chat {
	system.Register(d)
	languages.Register(d)
	pbx.Register(d, a)
	if a == nil {
		return nil
	}
	brand := newBranding(d)
	themeSvc := themes.New(d.Store, brand)
	if err := themeSvc.SeedBuiltins(context.Background(), a.Now()); err != nil {
		logging.Logf("themes", "WARN: seed built-in themes: %v", err)
	}
	if err := themeSvc.Load(context.Background()); err != nil {
		logging.Logf("themes", "ERROR: read theme packages: %v", err)
	}
	brandmail.SetProvider(themeSvc.MailTheme)
	if d.Widgets != nil {
		d.Widgets.SetTheme(themeSvc.WidgetTheme)
	}
	if d.Pictures == nil && d.Store != nil {
		d.Pictures = pictures.New(d.Store, a.Now)
	}
	if d.Pictures != nil {
		d.Pictures.OnChange(func(accountID int64) { publishPicturesChanged(d, accountID) })
	}
	signin.Register(d, a)
	certificates.Register(d, a)
	shell.RegisterWithThemes(d, a, brand, themeSvc)
	settings.Register(d, a, brand)
	themeroutes.Register(d, a, brand, themeSvc, themeFetchOpts)
	users.Register(d, a)
	people.Register(d)
	departments.Register(d, a)
	calling.Register(d, a)
	bridgeroutes.Register(d, a)
	siteroutes.Register(d, a)
	mediasettings.Register(d, a)
	musicroutes.Register(d, a)
	forwarding.Register(d, a)
	officehours.Register(d, a)
	ivrmenus.Register(d, a)
	incoming.Register(d, a, mobile)
	callflowroutes.Register(d, a, flows, discord)
	callfeatures.Register(d, a)
	doors.Register(d, a)
	presence.Register(d, a)
	faxroutes.Register(d, a)
	ringgroups.Register(d, a)
	queues.Register(d, a)
	supervision.Register(d, a)
	overview.Register(d)
	phonebookroutes.Register(d)
	webcallerroutes.Register(d, a, push)
	mobilepushroutes.Register(d, a, mobile)
	clicktocallroutes.Register(d, a, nil)
	roles.Register(d, a)
	tokens.Register(d, a)
	me.Register(d, a)
	id := identityservice.New(a)
	id.SetPictures(d.Pictures)
	identity.Register(d, a, id, appsignin.Register(d, a, id))
	lookuproutes.Register(d, a)
	mailsettings.Register(d, a)
	if meet != nil {
		d.FoundSources = append(d.FoundSources, meet.Found())
	}
	backupSvc := backups.Register(d, a)
	prompts.Register(d, d.Media)
	recordings.Register(d, a)
	provroutes.Register(d, a, phones)
	voicemail.Register(d, a)
	speechroutes.Register(d, a)
	reportroutes.Register(d, a)
	logs.Register(d, a)
	callrecords.Register(d, a)
	updatesSvc := sysadmin.Register(d, a)
	overview.RegisterHome(d, overview.HomeDeps{Backups: backupSvc, Meetings: meet, Updates: updatesSvc, Security: d.Security, Now: a.Now})
	return chatroutes.Register(d, a, notifier)
}

// newBranding is the console's appearance over the store, with the
// built-in palettes of the static files. Without them (a broken file on
// disk) the console keeps the defaults of tokens.css.
func newBranding(d *kit.Deps) *branding.Service {
	dir := ""
	if d.Config != nil {
		dir = d.Config.StaticDir
	}
	var base branding.Palettes
	tree, err := static.Files(dir)
	if err == nil {
		var raw []byte
		if raw, err = fs.ReadFile(static.Sub(tree, "config"), "theme-palettes.json"); err == nil {
			base, err = branding.ParsePalettes(raw)
		}
	}
	if err != nil {
		logging.Logf("branding", "WARN: the built-in palettes: %v", err)
	}
	s := branding.New(d.Store, base)
	if err := s.Load(context.Background()); err != nil {
		logging.Logf("branding", "ERROR: read the appearance: %v", err)
	}
	return s
}
