package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
)

// PhoneEndpoints finds the provisioned phones whose files a change of the
// media settings or of a device changes (their transport or SRTP), and
// tells them to fetch their files again, so a phone does what its
// endpoint in Asterisk does (#436). Take Before and After in the change's
// transaction and Resync after it.
type PhoneEndpoints struct{ was, is map[string]string }

// Before reads the phones' endpoints before the change.
func (p *PhoneEndpoints) Before(ctx context.Context, q store.Querier) (err error) {
	p.was, err = mediaconf.PhoneEndpoints(ctx, q)
	return err
}

// After reads them after the change.
func (p *PhoneEndpoints) After(ctx context.Context, q store.Querier) (err error) {
	p.is, err = mediaconf.PhoneEndpoints(ctx, q)
	return err
}

// Resync sends the phones whose endpoints changed the check-sync NOTIFY.
func (p *PhoneEndpoints) Resync(r *http.Request, d *kit.Deps) {
	if phones := mediaconf.ChangedPhones(p.was, p.is); len(phones) > 0 && d.ResyncPhones != nil {
		d.ResyncPhones(r, phones, "media_changed")
	}
}
