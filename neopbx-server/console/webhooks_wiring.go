package console

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/apievents"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/callcontrol"
	mcproutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/mcp"
	webhookroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/webhooks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/serversettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// NewWebhooks makes the webhooks' service over the store: the signing
// secrets are sealed with a key made from the server secret, the payload
// names the server by its name in the general settings and links to the
// console's address.
func NewWebhooks(db *store.DB, secret string, cfg *config.Config) (*webhooks.Service, error) {
	sealer, err := auth.NewSealerFor(secret, "neopbx webhook secrets")
	if err != nil {
		return nil, err
	}
	return webhooks.New(webhooks.Options{
		DB: db, Sealer: sealer,
		BaseURL: func() string { return authn.PublicURL(context.Background(), db, cfg) },
		ServerName: func() string {
			if g, err := serversettings.Read(context.Background(), db); err == nil && g.ServerName != "" {
				return g.ServerName
			}
			return "NeoPBX"
		},
	}), nil
}

// apiEventsCheckEvery overrides how often the API's events socket checks
// its token, for tests; 0 is the default.
var apiEventsCheckEvery time.Duration

// startWebhooks makes the webhooks' service when the start did not hand
// one over, registers its routes and runs its jobs.
func startWebhooks(d *kit.Deps, a *authn.Service, o *Options) (bind func(http.Handler), err error) {
	bind = func(http.Handler) {}
	if o.Store == nil || a == nil {
		return bind, nil
	}
	if o.Webhooks == nil {
		if o.Webhooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
			return bind, err
		}
	}
	webhookroutes.Register(d, a, o.Webhooks)
	webhookJobs(o.Jobs, o.Webhooks, o.Bus)
	// The call control API: route points, DTMF, the state, and the events
	// socket for API tokens.
	if o.RoutePoints == nil {
		o.RoutePoints = routepoints.NewRuntime(o.Store, o.Bus, o.Webhooks)
	}
	callcontrol.Register(d, o.RoutePoints)
	if d.Sockets != nil {
		sock := apievents.New(apievents.Options{Bus: o.Bus, Auth: a, CheckEvery: apiEventsCheckEvery,
			Extension: func(ctx context.Context, accountID int64) (string, error) {
				x, found, err := calling.ExtensionOfAccount(ctx, o.Store, accountID)
				if err != nil || !found {
					return "", err
				}
				return strconv.FormatInt(x.ID, 10), nil
			}})
		sock.Register(d.Sockets)
		if o.Jobs != nil {
			o.Jobs.Add("api events", sock.Run)
		}
	}
	// The MCP endpoint over HTTP runs its tools through the whole handler.
	return mcproutes.Register(d).Bind, nil
}

// webhookJobs runs the deliveries and the bridge that turns what the
// server publishes into events.
func webhookJobs(reg *jobs.Registry, s *webhooks.Service, bus *events.Bus) {
	if reg == nil || s == nil {
		return
	}
	reg.Add("webhooks", s.Run)
	reg.Add("webhook events", func(ctx context.Context) { s.Bridge(ctx, bus, webhooks.BridgeOptions{}) })
}
