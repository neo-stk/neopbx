package sipws

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// QualityPath is where a device sends the quality summary of a call
// (docs/call-quality.md).
const QualityPath = "/api/webcaller/quality"

// qualityReport is the body of POST /api/webcaller/quality: the device and
// the summary it made. Direction is the call's as the device saw it; the
// server does not need it to find the leg and keeps it out of the record.
type qualityReport struct {
	DeviceID  string `json:"device_id"`
	Direction string `json:"direction"`
	calling.QualitySummary
}

// ownsDevice reports whether the device is the person's: the device of the
// app session that reports (a desktop install's is of kind web, #1156), their
// web device (the same checks as the socket's, an expired password included,
// since a call may outlast it), or an app device without an app session.
func (p *Proxy) ownsDevice(ctx context.Context, pr *authn.Principal, deviceID string) bool {
	if !pr.Grants.ActsForSelf() {
		return false
	}
	usable := func(err error) bool {
		return err == nil || errors.Is(err, ErrExpired) || errors.Is(err, ErrDisabled)
	}
	if pr.App != nil {
		if apps, ok := p.devices.(appDevices); ok {
			_, err := apps.AppDevice(ctx, *pr.App, deviceID)
			return usable(err)
		}
		return false
	}
	accountID := pr.Account.ID
	if _, err := p.devices.Device(ctx, accountID, deviceID); usable(err) {
		return true
	}
	if p.d.Store == nil {
		return false
	}
	id, perr := strconv.ParseInt(deviceID, 10, 64)
	if perr != nil || id <= 0 {
		return false
	}
	x, found, err := calling.ExtensionOfAccount(ctx, p.d.Store, accountID)
	if err != nil || !found {
		return false
	}
	d, err := calling.GetDevice(ctx, p.d.Store, id)
	return err == nil && d.ExtensionID == x.ID && d.Kind == calling.DeviceApp && d.AppSessionID() == ""
}

// quality stores a call's quality summary on the device's leg. A person
// sends it only for their own web or app devices; a device of someone
// else answers 404 like a call the journal does not have, so ids cannot
// be probed. The summary is call data like the journal's and writes no
// audit entry.
func (p *Proxy) quality(w http.ResponseWriter, r *http.Request) {
	var in qualityReport
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Direction != "incoming" && in.Direction != "outgoing" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.call_quality_invalid", "call_quality_invalid")
		return
	}
	pr := authn.From(r)
	if pr == nil || !p.ownsDevice(r.Context(), pr, in.DeviceID) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_quality_no_call", "call_quality_no_call")
		return
	}
	out, _, err := calling.SaveQuality(r.Context(), p.d.Store, in.DeviceID, in.QualitySummary, p.now())
	if pb, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, pb.Status, "api_errors."+pb.Code, pb.Code)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "call quality", err)
		return
	}
	kit.Created(w, r, out)
}
