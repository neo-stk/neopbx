package onsite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Bounds of a place's lists: who is told about one call.
const (
	MaxExtensions = 20
	MaxAddresses  = 10
)

// Place is the main office or a site: where its phones are, and who is told
// about an emergency call from there.
type Place struct {
	Location Location `json:"location"`
	// Extensions are the people who are called and get a message in the app,
	// by extension id.
	Extensions []string `json:"extensions"`
	// Addresses get a mail.
	Addresses []string `json:"addresses"`
	// Chat is the group chat the messages go to, 0 before the first.
	Chat int64 `json:"-"`
}

// Tells reports whether anybody is told about an emergency call.
func (p Place) Tells() bool { return len(p.Extensions)+len(p.Addresses) > 0 }

// Clean checks a place and takes doubles out of its lists.
func (p *Place) Clean() error {
	if err := p.Location.Clean(false); err != nil {
		return err
	}
	p.Extensions = unique(p.Extensions)
	for _, id := range p.Extensions {
		if n, err := strconv.ParseInt(id, 10, 64); err != nil || n <= 0 {
			return &Problem{"extensions"}
		}
	}
	p.Addresses = unique(p.Addresses)
	for _, a := range p.Addresses {
		if m, err := mail.ParseAddress(a); err != nil || m.Address != a {
			return &Problem{"addresses"}
		}
	}
	switch {
	case len(p.Extensions) > MaxExtensions:
		return &Problem{"extensions"}
	case len(p.Addresses) > MaxAddresses:
		return &Problem{"addresses"}
	}
	return nil
}

func unique(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Places are all places and the phones with a location of their own.
type Places struct {
	Main    Place
	Sites   map[int64]Place
	Devices map[int64]Location
}

// Of is the place of a phone at a site, 0 for one at no site. A site nobody
// set up says nothing: the main office's address would be a wrong one there,
// and its people are not on that site.
func (p Places) Of(site int64) Place {
	if site == 0 {
		return p.Main
	}
	return p.Sites[site]
}

// Where is the location an emergency call from a device goes out with. roams
// says that the device is an app or a browser: it is where its person is, so
// only an address set for it counts.
func (p Places) Where(device, site int64, roams bool) Location {
	own := p.Devices[device]
	if roams {
		return own.At(Location{})
	}
	return own.At(p.Of(site).Location)
}

// Read reads every place.
func Read(ctx context.Context, q store.Querier) (Places, error) {
	out := Places{Main: Place{Extensions: []string{}, Addresses: []string{}}, Sites: map[int64]Place{}, Devices: map[int64]Location{}}
	rows, err := q.Query(ctx, `SELECT site_id, location, extensions, addresses, chat_id FROM emergency_places`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var site sql.NullInt64
		var location, extensions, addresses string
		var p Place
		if err := rows.Scan(&site, &location, &extensions, &addresses, &p.Chat); err != nil {
			return out, err
		}
		if err := errors.Join(json.Unmarshal([]byte(location), &p.Location), json.Unmarshal([]byte(extensions), &p.Extensions),
			json.Unmarshal([]byte(addresses), &p.Addresses)); err != nil {
			return out, err
		}
		if site.Valid {
			out.Sites[site.Int64] = p
		} else {
			out.Main = p
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	devices, err := q.Query(ctx, `SELECT device_id, location FROM emergency_device_places`)
	if err != nil {
		return out, err
	}
	defer devices.Close()
	for devices.Next() {
		var id int64
		var location string
		var l Location
		if err := devices.Scan(&id, &location); err != nil {
			return out, err
		}
		if err := json.Unmarshal([]byte(location), &l); err != nil {
			return out, err
		}
		out.Devices[id] = l
	}
	return out, devices.Err()
}

// SavePlace saves the place of a site, 0 for the main office.
func SavePlace(ctx context.Context, tx *store.Tx, site int64, p Place, now time.Time) error {
	if err := p.Clean(); err != nil {
		return err
	}
	location, err := json.Marshal(p.Location)
	if err != nil {
		return err
	}
	extensions, err := json.Marshal(p.Extensions)
	if err != nil {
		return err
	}
	addresses, err := json.Marshal(p.Addresses)
	if err != nil {
		return err
	}
	where, id := siteIs(site)
	res, err := tx.Exec(ctx, `UPDATE emergency_places SET location = ?, extensions = ?, addresses = ?, updated_at = ? WHERE `+where,
		append([]any{string(location), string(extensions), string(addresses), store.TimeValue(now)}, id...)...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO emergency_places (site_id, location, extensions, addresses, updated_at) VALUES (?, ?, ?, ?, ?)`,
		nullable(site), string(location), string(extensions), string(addresses), store.TimeValue(now))
	return err
}

// SaveChat notes the group chat of a place.
func SaveChat(ctx context.Context, q store.Querier, site, chat int64) error {
	where, id := siteIs(site)
	_, err := q.Exec(ctx, `UPDATE emergency_places SET chat_id = ? WHERE `+where, append([]any{chat}, id...)...)
	return err
}

// siteIs is the condition for the row of a site, 0 for the main office.
func siteIs(site int64) (string, []any) {
	if site == 0 {
		return `site_id IS NULL`, nil
	}
	return `site_id = ?`, []any{site}
}

func nullable(site int64) any {
	if site == 0 {
		return nil
	}
	return site
}

// Describe fills in who called and from where, by the ids of the notice.
func Describe(ctx context.Context, q store.Querier, n *Notice) error {
	if n.DeviceID == 0 && n.Site != 0 {
		return nil // a phone at a site that nobody knows (#2868)
	}
	var site sql.NullInt64
	var kind string
	err := q.QueryRow(ctx, `SELECT e.number, COALESCE(NULLIF(e.name, ''), TRIM(COALESCE(a.first_name, '') || ' ' || COALESCE(a.last_name, ''))), d.name, d.kind,
			s.id, COALESCE(s.name, '')
		FROM devices d JOIN extensions e ON e.id = ? LEFT JOIN accounts a ON a.id = e.account_id
		LEFT JOIN site_devices sd ON sd.device_id = d.id LEFT JOIN sites s ON s.id = sd.site_id WHERE d.id = ?`, extensionID(n.ExtensionID), n.DeviceID).
		Scan(&n.Extension, &n.Name, &n.Device, &kind, &site, &n.SiteName)
	if err != nil {
		return err
	}
	n.Site, n.Roams = site.Int64, roams(kind)
	return nil
}

// accountsOf are the accounts of extensions, each once.
func accountsOf(ctx context.Context, q store.Querier, extensions []string) ([]int64, error) {
	var out []int64
	for _, id := range extensions {
		var account sql.NullInt64
		err := q.QueryRow(ctx, `SELECT account_id FROM extensions WHERE id = ?`, extensionID(id)).Scan(&account)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !account.Valid {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, account.Int64) {
			out = append(out, account.Int64)
		}
	}
	return out, nil
}

// SaveDevice saves the location of one phone; an empty one removes it.
func SaveDevice(ctx context.Context, tx *store.Tx, device int64, l Location, now time.Time) error {
	if err := l.Clean(true); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM emergency_device_places WHERE device_id = ?`, device); err != nil || l.Empty() {
		return err
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO emergency_device_places (device_id, location, updated_at) VALUES (?, ?, ?)`, device, string(raw), store.TimeValue(now))
	return err
}

// extensionID is an extension's id as the store has it, 0 for none.
func extensionID(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }
