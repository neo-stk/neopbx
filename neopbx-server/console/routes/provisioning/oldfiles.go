package provisioning

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// oldFiles finds the phones whose last fetched file no longer matches
// their devices' endpoints (*dbstore.Store is one).
type oldFiles interface {
	OldFiles(ctx context.Context, offer astconf.Offer) ([]string, error)
}

// tellOldFiles tells the phones with an old file to fetch their files
// again: at the server's start (after migration 0102 that is every phone
// that fetched before), and when SIP over TLS came on or went off, so a
// phone moves with its device's endpoint by itself (#2573). It is the
// check-sync NOTIFY, so a call that is up stays. A phone that cannot be
// told now (not registered, Asterisk not running) keeps its old file
// until its own next fetch or the next start, and nothing is audited for
// it.
func (h *handlers) tellOldFiles(s oldFiles, offer astconf.Offer) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	phones, err := s.OldFiles(ctx, offer)
	if err != nil {
		logging.Logf("provisioning", "ERROR: the phones with an old file: %v", err)
		return
	}
	for i, id := range phones {
		if ctx.Err() != nil {
			logging.Logf("provisioning", "WARN: %d phones with an old file were not told in time; each takes its new file at its own next fetch or the next start", len(phones)-i)
			return
		}
		ph, err := h.svc.Store.Phone(ctx, id)
		if err != nil {
			continue
		}
		if _, err := h.svc.ResyncPhone(ctx, ph, false); err != nil {
			if !errors.Is(err, link.ErrNoContact) && !errors.Is(err, link.ErrNotRunning) && !errors.Is(err, prov.ErrNoNotifier) {
				logging.Logf("provisioning", "WARN: phone %s: telling it to fetch its new file failed: %v", id, err)
			}
			continue
		}
		if h.d.Store == nil {
			continue
		}
		if err := auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "phone.resynced", TargetType: "phone",
			TargetID: ph.ID, DepartmentID: ph.DepartmentID, Details: named(ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": "endpoint_changed"})}); err != nil {
			logging.Logf("provisioning", "ERROR: %v", err)
		}
	}
}
