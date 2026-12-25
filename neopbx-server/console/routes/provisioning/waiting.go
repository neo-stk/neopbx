package provisioning

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

const (
	// waitingEvery is how often the server looks whether a DECT base has the
	// configuration of now, and which phones lack its authority.
	waitingEvery = time.Minute
	// maxLacking is how many phones PhonesLacking names.
	maxLacking = 50
	// authorityAgain is how long the server waits before it asks a phone
	// again to fetch the authority of the server's certificate, and
	// authorityAtOnce how many it asks in one look, so not every phone
	// fetches in the same second.
	authorityAgain  = 24 * time.Hour
	authorityAtOnce = 50
)

// runWaiting keeps what phones miss: since when a DECT base has not fetched
// its configuration (#1619), and phones that do not have the authority of
// the server's certificate yet, which it asks to fetch (#110).
func (h *handlers) runWaiting(ctx context.Context) {
	tick := time.NewTicker(waitingEvery)
	defer tick.Stop()
	asked := map[string]time.Time{}
	if err := h.svc.NoteHosts(ctx); err != nil && ctx.Err() == nil {
		logging.Logf("provisioning", "ERROR: note the hosts phones use: %v", err)
	}
	for {
		if err := h.svc.CheckWaiting(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("provisioning", "ERROR: the DECT bases that wait for their configuration: %v", err)
		}
		if err := h.tellAuthority(ctx, asked); err != nil && ctx.Err() == nil {
			logging.Logf("provisioning", "ERROR: the phones without the server's certificate authority: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// tellAuthority asks phones that lack an authority of the server's
// certificates, or still use a host name from before, to fetch their files,
// over the connection they registered with. One that is not registered is
// asked again in a minute, the others once a day until they have it.
func (h *handlers) tellAuthority(ctx context.Context, asked map[string]time.Time) error {
	if h.svc.Trust == nil {
		return nil
	}
	set, err := h.svc.Settings(ctx)
	if err != nil {
		return err
	}
	phones, err := h.svc.Store.Fetched(ctx)
	if err != nil {
		return err
	}
	now, left := h.now(), authorityAtOnce
	for _, p := range phones {
		if !h.svc.Behind(set, p) {
			delete(asked, p.ID)
			continue
		}
		if at, ok := asked[p.ID]; ok && now.Sub(at) < authorityAgain || left == 0 {
			continue
		}
		ph, err := h.svc.Store.Phone(ctx, p.ID)
		if errors.Is(err, prov.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = h.svc.ResyncPhone(ctx, ph, false)
		if errors.Is(err, link.ErrNoContact) || errors.Is(err, link.ErrNotRunning) || errors.Is(err, prov.ErrNoNotifier) {
			continue
		}
		asked[p.ID] = now
		left--
		if err != nil {
			logging.Logf("provisioning", "WARN: %s: asking it to fetch the server's certificate authority failed: %v", ph, err)
			continue
		}
		if h.d.Store == nil {
			continue
		}
		if err := auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "phone.resynced", TargetType: "phone",
			TargetID: ph.ID, DepartmentID: ph.DepartmentID, Details: named(ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": "certificate_authority"})}); err != nil {
			logging.Logf("provisioning", "ERROR: %v", err)
		}
	}
	return nil
}

// phoneAuthority counts the phones that do not have the authority of the
// server's certificate yet, and those nothing hands it to (kit.Deps).
func (h *handlers) phoneAuthority(ctx context.Context) (waits, never int, err error) {
	if h.svc.Trust == nil {
		return 0, 0, nil
	}
	set, err := h.svc.Settings(ctx)
	if err != nil {
		return 0, 0, err
	}
	phones, err := h.svc.Store.Fetched(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range phones {
		switch h.svc.Authority(set, p) {
		case prov.AuthorityWaits:
			waits++
		case prov.AuthorityNever:
			never++
		}
	}
	return waits, never, nil
}

// endingMakerAuthorities names the makers whose authority for device
// certificates ends within a year, with their phones here (kit.Deps).
func (h *handlers) endingMakerAuthorities(ctx context.Context, now time.Time) ([]kit.EndingMakerAuthority, error) {
	soon := now.AddDate(1, 0, 0)
	makers := map[string]*prov.Vendor{}
	for _, v := range h.svc.Catalog.Vendors() {
		if v.HasClientCA() {
			for _, m := range v.Models {
				makers[m.ID] = v
			}
		}
	}
	rows, err := h.d.Store.Query(ctx, `SELECT p.model, p.mac, CASE WHEN p.certified_mac = p.mac THEN p.certificate_ends ELSE '' END, COALESCE(e.number, ''), COALESCE(e.name, '')
		FROM phones p LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN extensions e ON e.id = d.extension_id
		ORDER BY length(COALESCE(e.number, '')), COALESCE(e.number, ''), p.mac`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]*kit.EndingMakerAuthority{}
	for rows.Next() {
		var model, mac, number, name string
		var own httpx.Time
		if err := rows.Scan(&model, &mac, &own, &number, &name); err != nil {
			return nil, err
		}
		v := makers[model]
		if v == nil {
			continue
		}
		shipped := v.ClientCAEnds()
		newer := !shipped.Before(soon)
		has := !own.Time.IsZero() && own.Time.Before(soon)
		// Once an earlier authority has ended, a phone of it matters when it
		// gets no settings, and is named for that (overview, phoneRefusedAttention)
		if newer && (!has || now.After(own.Time)) {
			continue
		}
		a := found[v.ID]
		if a == nil {
			a = &kit.EndingMakerAuthority{Maker: v.Name, Ends: shipped, Newer: newer}
			for _, m := range v.Models {
				a.Models = append(a.Models, m.ID)
			}
			if newer {
				a.Ends = own.Time
			}
			found[v.ID] = a
		}
		if newer && own.Time.Before(a.Ends) {
			a.Ends = own.Time
		}
		a.Phones++
		if has {
			label := strings.TrimSpace(number + " " + name)
			if label == "" {
				label = prov.FormatMAC(mac)
			}
			a.Names = append(a.Names, label)
		}
	}
	if err := rows.Err(); err != nil || len(found) == 0 {
		return nil, err
	}
	required, err := h.certificatesRequired(ctx)
	if err != nil {
		return nil, err
	}
	var out []kit.EndingMakerAuthority
	for _, v := range h.svc.Catalog.Vendors() {
		if a := found[v.ID]; a != nil {
			a.Required = required
			out = append(out, *a)
		}
	}
	return out, nil
}

// certificatesRequired says whether phones need a device certificate (kit.Deps).
func (h *handlers) certificatesRequired(ctx context.Context) (bool, error) {
	set, err := h.svc.Settings(ctx)
	return set.ClientCertificates == prov.CertificatesRequire, err
}

// phonesAndCertificates answers the certificate manager about the phones.
type phonesAndCertificates struct{ svc *prov.Service }

func (p phonesAndCertificates) Lacking(ctx context.Context, next certs.Trust) (int, error) {
	phones, _, err := p.svc.Lacking(ctx, next)
	return len(phones), err
}

func (p phonesAndCertificates) Hosts(ctx context.Context) ([]string, error) {
	// A phone from before the server remembered its hosts counts too
	if err := p.svc.NoteHosts(ctx); err != nil {
		return nil, err
	}
	return p.svc.Hosts(ctx)
}

// phonesLacking names the phones that would refuse the certificate that
// waits, at most maxLacking, and counts them all (kit.Deps).
func (h *handlers) phonesLacking(ctx context.Context) ([]kit.LackingPhone, int, error) {
	if h.svc.Trust == nil {
		return nil, 0, nil
	}
	next := h.svc.Trust().Next
	if next == nil {
		return nil, 0, nil
	}
	phones, why, err := h.svc.Lacking(ctx, *next)
	if err != nil {
		return nil, 0, err
	}
	var out []kit.LackingPhone
	for i, p := range phones[:min(len(phones), maxLacking)] {
		ph, err := h.svc.Store.Phone(ctx, p.ID)
		if errors.Is(err, prov.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		l := kit.LackingPhone{ID: ph.ID, Why: why[i], Model: ph.Model, Number: ph.ExtensionNumber, Name: ph.ExtensionName, DepartmentID: ph.DepartmentID}
		if m := h.svc.Catalog.Model(ph.Model); m != nil {
			l.Model = m.Name
			if v := h.svc.Catalog.Vendor(m.VendorID); v != nil {
				l.Model = v.Name + " " + m.Name
			}
		}
		if ph.LastFetch != nil {
			l.LastFetchAt = ph.LastFetch.At
		}
		out = append(out, l)
	}
	return out, len(phones), nil
}

// waitingSince is since when a DECT base has not fetched its configuration
// of now, for its own page: looked up fresh, so a change shows at once.
func (h *handlers) waitingSince(r *http.Request, ph prov.Phone) *httpx.Time {
	set, err := h.svc.Settings(r.Context())
	since := ph.WaitingSince
	if err == nil {
		since, err = h.svc.Waiting(r.Context(), set, ph)
	}
	if err != nil {
		logging.Logf("provisioning", "ERROR: whether %s has its configuration: %v", ph, err)
	}
	if since.IsZero() {
		return nil
	}
	at := httpx.TimeOf(since)
	return &at
}
