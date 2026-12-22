package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
)

// PhoneEndpoints finds the provisioned phones whose files a change of the
// media settings or of a device changes (their transport, SRTP or codecs), and
// tells them to fetch their files again, so a phone does what its
// endpoint in Asterisk does (#436). Take Before and After in the change's
// transaction and Resync after it.
type PhoneEndpoints struct {
	d       *kit.Deps
	offer   astconf.Offer
	was, is map[string]string
	// odd are the handsets that did something else than their base
	odd map[oddHandset]map[string]string
}

// PhoneEndpointsOf starts a PhoneEndpoints under the transports the
// server offers now (calling.Store.Offer).
func PhoneEndpointsOf(d *kit.Deps) *PhoneEndpoints {
	p := &PhoneEndpoints{d: d, offer: astconf.Offer{UDP: true, TCP: true, TLS: true}}
	if d.Calling != nil {
		p.offer = d.Calling.Offer()
	}
	return p
}

// Before reads the phones' endpoints before the change.
func (p *PhoneEndpoints) Before(ctx context.Context, q store.Querier) (err error) {
	if p.was, err = mediaconf.PhoneEndpoints(ctx, q, p.offer); err != nil {
		return err
	}
	p.odd, err = p.oddHandsets(ctx, q)
	return err
}

// After reads them after the change. It refuses a change that leaves a
// handset with another transport or other encryption than its base has
// for all its handsets (a calling.Problem, #2616).
func (p *PhoneEndpoints) After(ctx context.Context, q store.Querier) (err error) {
	if p.is, err = mediaconf.PhoneEndpoints(ctx, q, p.offer); err != nil {
		return err
	}
	odd, err := p.oddHandsets(ctx, q)
	if err != nil {
		return err
	}
	return newOddHandset(p.odd, odd)
}

// Resync sends the phones whose endpoints changed the check-sync NOTIFY.
func (p *PhoneEndpoints) Resync(r *http.Request, d *kit.Deps) {
	if phones := mediaconf.ChangedPhones(p.was, p.is); len(phones) > 0 && d.ResyncPhones != nil {
		d.ResyncPhones(r, phones, "media_changed")
	}
}

// PhonesOfDevices lists the provisioned phones that use the devices: as
// their own device or as a DECT handset's.
func PhonesOfDevices(ctx context.Context, q store.Querier, devices []int64) ([]string, error) {
	if len(devices) == 0 {
		return nil, nil
	}
	in, args := store.In(devices)
	rows, err := q.Query(ctx, `SELECT id FROM phones WHERE device_id IN `+in+`
		UNION SELECT phone_id FROM phone_handsets WHERE device_id IN `+in+` ORDER BY 1`, append(args, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, IDText(id))
	}
	return out, rows.Err()
}
