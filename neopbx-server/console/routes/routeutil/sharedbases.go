package routeutil

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
)

// A DECT base with one SIP setting for all its handsets
// (kit.Deps.SharedBases) registers and encrypts for each of them the way
// its own device does. So the devices of its handsets follow the base's
// transport (HandsetsFollow), and a change that would leave one with
// another transport or other encryption is refused (#2616).

// sharedHandset is a handset of such a base with the devices of both. A
// handset whose device is in another department has no line on the base and
// is none.
type sharedHandset struct {
	phone, baseDevice, device int64
	mac                       string
	slot                      int
}

func sharedHandsets(ctx context.Context, q store.Querier, d *kit.Deps) ([]sharedHandset, error) {
	if len(d.SharedBases) == 0 {
		return nil, nil
	}
	in, args := store.In(d.SharedBases)
	rows, err := q.Query(ctx, `SELECT p.id, p.mac, p.device_id, h.slot, h.device_id
		FROM phones p JOIN phone_handsets h ON h.phone_id = p.id
		JOIN devices b ON b.id = p.device_id JOIN extensions be ON be.id = b.extension_id
		JOIN devices o ON o.id = h.device_id JOIN extensions oe ON oe.id = o.extension_id
		WHERE be.department_id = oe.department_id AND p.model IN `+in+` ORDER BY p.id, h.slot`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sharedHandset
	for rows.Next() {
		var h sharedHandset
		if err := rows.Scan(&h.phone, &h.mac, &h.baseDevice, &h.slot, &h.device); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HandsetsFollow moves the devices of the handsets of the bases match
// names to their base's transport, each with an audit entry that says why.
func HandsetsFollow(r *http.Request, tx *store.Tx, d *kit.Deps, reason string, match func(phone, baseDevice int64) bool) error {
	ctx := r.Context()
	handsets, err := sharedHandsets(ctx, tx, d)
	if err != nil {
		return err
	}
	for _, h := range handsets {
		if !match(h.phone, h.baseDevice) {
			continue
		}
		base, err := calling.GetDevice(ctx, tx, h.baseDevice)
		if err != nil {
			return err
		}
		dev, err := calling.GetDevice(ctx, tx, h.device)
		if err != nil {
			return err
		}
		if dev.Transport == base.Transport {
			continue
		}
		before := dev.Transport
		dev.Transport = base.Transport
		if err := d.Calling.UpdateDevice(ctx, tx, dev); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "device.updated", TargetType: "device",
			TargetID: IDText(dev.ID), DepartmentID: dev.DepartmentID,
			Details: map[string]any{"reason": reason, "phone_id": IDText(h.phone), "transport_before": before, "transport": dev.Transport}}); err != nil {
			return err
		}
	}
	return nil
}

// oddHandset is a handset whose device does something else than its base.
type oddHandset struct {
	phone, device int64
	code          string
}

// oddHandsets lists them, with the base's address and the handset's slot.
func (p *PhoneEndpoints) oddHandsets(ctx context.Context, q store.Querier) (map[oddHandset]map[string]string, error) {
	handsets, err := sharedHandsets(ctx, q, p.d)
	if err != nil {
		return nil, err
	}
	out := map[oddHandset]map[string]string{}
	for _, h := range handsets {
		base, err := mediaconf.DeviceEndpoint(ctx, q, p.offer, h.baseDevice)
		if err != nil {
			return nil, err
		}
		own, err := mediaconf.DeviceEndpoint(ctx, q, p.offer, h.device)
		if err != nil {
			return nil, err
		}
		vars := map[string]string{"slot": strconv.Itoa(h.slot), "mac": formatMAC(h.mac)}
		if own.Transport != base.Transport {
			out[oddHandset{h.phone, h.device, "handset_transport"}] = vars
		}
		if own.SRTP != base.SRTP {
			out[oddHandset{h.phone, h.device, "handset_encryption"}] = vars
		}
	}
	return out, nil
}

// UnlikeBase is a handset whose device does something else than its base,
// by the ids of the base's phone and the handset's device.
type UnlikeBase struct{ Phone, Device int64 }

// HandsetsUnlikeTheirBase lists the handsets of bases with one SIP setting
// whose devices have another transport or other encryption than the base's
// own, in the order of the bases.
func HandsetsUnlikeTheirBase(ctx context.Context, q store.Querier, d *kit.Deps) ([]UnlikeBase, error) {
	odd, err := PhoneEndpointsOf(d).oddHandsets(ctx, q)
	if err != nil {
		return nil, err
	}
	seen := map[UnlikeBase]bool{}
	for h := range odd {
		seen[UnlikeBase{h.phone, h.device}] = true
	}
	return slices.SortedFunc(maps.Keys(seen), func(a, b UnlikeBase) int {
		return cmp.Or(cmp.Compare(a.Phone, b.Phone), cmp.Compare(a.Device, b.Device))
	}), nil
}

// newOddHandset is the refusal of a change that leaves a handset with
// another transport or other encryption than its base. One that was so
// before does not stop other changes.
func newOddHandset(before, after map[oddHandset]map[string]string) error {
	for _, code := range []string{"handset_encryption", "handset_transport"} {
		var first oddHandset
		for h := range after {
			if _, was := before[h]; !was && h.code == code && (first.code == "" || h.phone < first.phone ||
				h.phone == first.phone && h.device < first.device) {
				first = h
			}
		}
		if first.code != "" {
			return &calling.Problem{Code: code, Status: http.StatusConflict, Vars: after[first]}
		}
	}
	return nil
}

func formatMAC(mac string) string {
	out := ""
	for i := 0; i+2 <= len(mac); i += 2 {
		if i > 0 {
			out += ":"
		}
		out += mac[i : i+2]
	}
	return out
}
