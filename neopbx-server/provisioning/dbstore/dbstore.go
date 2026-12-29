// Package dbstore keeps provisioning's phones and fetch log in the
// server's database: the tables phones and phone_fetches of migration
// 0011, and the device lookup over core calling's devices and the
// presence part's device keys (docs/provisioning.md, "What the store must
// provide").
package dbstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// SealPurpose is the purpose of the key phones' admin passwords are
// sealed with.
const SealPurpose = "neopbx phone admin passwords"

// FetchRetention is how long the fetch log keeps a line.
const FetchRetention = 30 * 24 * time.Hour

// Store implements provisioning.Store on the database.
type Store struct {
	db      *store.DB
	calling *calling.Store
	sealer  *auth.Sealer
}

var _ prov.Store = (*Store)(nil)

// New returns the store. calls unseals the devices' SIP passwords;
// serverSecret seals the phones' admin passwords.
func New(db *store.DB, calls *calling.Store, serverSecret string) (*Store, error) {
	if db == nil || calls == nil {
		return nil, errors.New("dbstore: a database and core calling's store are needed")
	}
	sealer, err := auth.NewSealerFor(serverSecret, SealPurpose)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, calling: calls, sealer: sealer}, nil
}

// FetchRule is the housekeeping rule of the fetch log: 30 days.
func FetchRule() housekeeping.Rule {
	return housekeeping.Rule{Name: "phone fetch log", Table: "phone_fetches", Column: "at", Key: "id",
		Keep: func(context.Context) time.Duration { return FetchRetention }}
}

const phoneColumns = `p.id, p.mac, p.model, p.device_id, COALESCE(e.department_id, 0), COALESCE(d.name, ''),
	COALESCE(e.number, ''), COALESCE(e.name, ''), p.keys, p.settings, p.token_generation,
	p.window_until, p.window_address, p.known_addresses, p.admin_password, p.redirect, p.last_fetch_at,
	p.last_fetch_address, p.last_fetch_user_agent, p.last_fetch_firmware, p.last_fetch_ipuis,
	p.last_fetch_authorities, p.last_fetch_hosts, p.last_fetch_config, p.config_waiting_since, p.certified_mac, p.ipui, p.created_at, p.updated_at`

const phoneFrom = ` FROM phones p LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN extensions e ON e.id = d.extension_id`

func (s *Store) scanPhone(row interface{ Scan(...any) error }) (prov.Phone, error) {
	var p prov.Phone
	var id int64
	var device sql.NullInt64
	var keys, settings, known, sealed string
	var window, lastAt, waiting, created, updated httpx.Time
	var lastAddr, lastUA, lastFW, lastIPUIs, lastAuthorities, lastHosts, lastConfig string
	if err := row.Scan(&id, &p.MAC, &p.Model, &device, &p.DepartmentID, &p.DeviceName, &p.ExtensionNumber, &p.ExtensionName, &keys, &settings, &p.TokenGeneration,
		&window, &p.WindowAddress, &known, &sealed, &p.Redirect, &lastAt, &lastAddr, &lastUA, &lastFW, &lastIPUIs,
		&lastAuthorities, &lastHosts, &lastConfig, &waiting, &p.CertifiedMAC, &p.IPUI, &created, &updated); err != nil {
		return p, err
	}
	p.ID = strconv.FormatInt(id, 10)
	if device.Valid {
		p.DeviceID = strconv.FormatInt(device.Int64, 10)
	}
	if err := json.Unmarshal([]byte(keys), &p.Keys); err != nil {
		return p, fmt.Errorf("phone %d: keys: %w", id, err)
	}
	if err := json.Unmarshal([]byte(settings), &p.Settings); err != nil {
		return p, fmt.Errorf("phone %d: settings: %w", id, err)
	}
	if err := json.Unmarshal([]byte(known), &p.KnownAddresses); err != nil {
		return p, fmt.Errorf("phone %d: known addresses: %w", id, err)
	}
	if sealed != "" {
		pw, err := s.sealer.Open(sealed)
		if err != nil {
			return p, fmt.Errorf("phone %d: admin password: %w", id, err)
		}
		p.AdminPassword = pw
	}
	p.WindowUntil = window.Time
	if !lastAt.IsZero() {
		p.LastFetch = &prov.LastFetch{At: lastAt.Time, Address: lastAddr, UserAgent: lastUA, Firmware: lastFW, IPUIs: strings.Fields(lastIPUIs),
			Authorities: strings.Fields(lastAuthorities), Hosts: strings.Fields(lastHosts), Config: lastConfig}
	}
	// ChangePhoneInTx leaves the user agent of the phone before
	p.Replaced = lastAt.IsZero() && lastUA != ""
	p.WaitingSince = waiting.Time
	p.CreatedAt, p.UpdatedAt = created.Time, updated.Time
	p.Version = p.UpdatedAt
	return p, nil
}

func parseID(id string) (int64, bool) {
	n, err := strconv.ParseInt(id, 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// Phone implements provisioning.Store.
func (s *Store) Phone(ctx context.Context, id string) (prov.Phone, error) {
	n, ok := parseID(id)
	if !ok {
		return prov.Phone{}, prov.ErrNotFound
	}
	p, err := s.scanPhone(s.db.QueryRow(ctx, `SELECT `+phoneColumns+phoneFrom+` WHERE p.id = ?`, n))
	if isNoRows(err) {
		return prov.Phone{}, prov.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	return p, s.fillHandsets(ctx, []*prov.Phone{&p})
}

// PhoneByMAC implements provisioning.Store.
func (s *Store) PhoneByMAC(ctx context.Context, mac string) (prov.Phone, error) {
	p, err := s.scanPhone(s.db.QueryRow(ctx, `SELECT `+phoneColumns+phoneFrom+` WHERE p.mac = ?`, mac))
	if isNoRows(err) {
		return prov.Phone{}, prov.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	return p, s.fillHandsets(ctx, []*prov.Phone{&p})
}

// fillHandsets reads the handsets of the phones, with their devices'
// names like the phone's own.
func (s *Store) fillHandsets(ctx context.Context, phones []*prov.Phone) error {
	if len(phones) == 0 {
		return nil
	}
	byID := map[int64]*prov.Phone{}
	args := make([]any, 0, len(phones))
	for _, p := range phones {
		n, _ := parseID(p.ID)
		byID[n] = p
		args = append(args, n)
	}
	rows, err := s.db.Query(ctx, `SELECT h.phone_id, h.slot, h.device_id, h.ipui, COALESCE(e.department_id, 0), COALESCE(d.name, ''),
		COALESCE(e.number, ''), COALESCE(e.name, '') FROM phone_handsets h LEFT JOIN devices d ON d.id = h.device_id
		LEFT JOIN extensions e ON e.id = d.extension_id
		WHERE h.phone_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`) ORDER BY h.phone_id, h.slot`, args...)
	if err != nil {
		return fmt.Errorf("list handsets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var phone, device int64
		var h prov.Handset
		if err := rows.Scan(&phone, &h.Slot, &device, &h.IPUI, &h.DepartmentID, &h.DeviceName, &h.ExtensionNumber, &h.ExtensionName); err != nil {
			return err
		}
		h.DeviceID = strconv.FormatInt(device, 10)
		if p := byID[phone]; p != nil {
			p.Handsets = append(p.Handsets, h)
		}
	}
	return rows.Err()
}

// Phones implements provisioning.Store, ordered by MAC address.
func (s *Store) Phones(ctx context.Context, f prov.PhoneFilter, limit, offset int) ([]prov.Phone, int, error) {
	var cond []string
	var args []any
	if !f.AllDepartments {
		cond = append(cond, `e.department_id IS NOT NULL`)
	}
	if f.Departments != nil {
		if len(f.Departments) == 0 {
			cond = append(cond, `e.department_id IS NULL`)
		} else {
			cond = append(cond, `(e.department_id IS NULL OR e.department_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(f.Departments)), ",")+`))`)
			for _, d := range f.Departments {
				args = append(args, d)
			}
		}
	}
	if f.Vendor != "" {
		cond = append(cond, `p.model LIKE ? ESCAPE '\'`)
		args = append(args, store.EscapeLike(f.Vendor)+"-%")
	}
	if f.Model != "" {
		cond = append(cond, `p.model = ?`)
		args = append(args, f.Model)
	}
	if f.Search != "" {
		cond = append(cond, `p.mac LIKE ? ESCAPE '\'`)
		args = append(args, "%"+store.EscapeLike(f.Search)+"%")
	}
	where := ""
	if len(cond) > 0 {
		where = ` WHERE ` + strings.Join(cond, ` AND `)
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*)`+phoneFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count phones: %w", err)
	}
	rows, err := s.db.Query(ctx, `SELECT `+phoneColumns+phoneFrom+where+` ORDER BY p.mac LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list phones: %w", err)
	}
	defer rows.Close()
	var out []prov.Phone
	for rows.Next() {
		p, err := s.scanPhone(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	ptrs := make([]*prov.Phone, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	return out, total, s.fillHandsets(ctx, ptrs)
}

// values are the columns of a phone an admin changes.
type values struct {
	device                  any
	keys, settings, known   string
	sealed                  string
	window                  any
	windowAddress, redirect string
	created, updated        any
	tokenGeneration         int
	mac, model, ipui        string
	handsets                []handsetValue
}

type handsetValue struct {
	slot   int
	device int64
	ipui   string
}

func (s *Store) valuesOf(p prov.Phone) (values, error) {
	v := values{mac: p.MAC, model: p.Model, ipui: p.IPUI, tokenGeneration: p.TokenGeneration, windowAddress: p.WindowAddress, redirect: p.Redirect}
	if p.DeviceID != "" {
		n, ok := parseID(p.DeviceID)
		if !ok {
			return v, prov.ErrNotFound
		}
		v.device = n
	}
	for _, h := range p.Handsets {
		n, ok := parseID(h.DeviceID)
		if !ok {
			return v, prov.ErrNotFound
		}
		v.handsets = append(v.handsets, handsetValue{slot: h.Slot, device: n, ipui: h.IPUI})
	}
	keys := p.Keys
	if keys == nil {
		keys = []prov.Key{}
	}
	known := p.KnownAddresses
	if known == nil {
		known = []string{}
	}
	for dst, src := range map[*string]any{&v.keys: keys, &v.settings: p.Settings, &v.known: known} {
		raw, err := json.Marshal(src)
		if err != nil {
			return v, err
		}
		*dst = string(raw)
	}
	if p.AdminPassword != "" {
		sealed, err := s.sealer.Seal(p.AdminPassword)
		if err != nil {
			return v, err
		}
		v.sealed = sealed
	}
	if !p.WindowUntil.IsZero() {
		v.window = store.TimeValue(p.WindowUntil)
	}
	v.created, v.updated = store.TimeValue(p.CreatedAt), store.TimeValue(p.UpdatedAt)
	return v, nil
}

// taken checks the unique MAC address and device inside the transaction,
// so the errors name what is taken; the unique indexes hold the rule
// against a race.
func taken(ctx context.Context, tx *store.Tx, id int64, v values) error {
	var other int64
	err := tx.QueryRow(ctx, `SELECT id FROM phones WHERE mac = ? AND id <> ?`, v.mac, id).Scan(&other)
	if err == nil {
		return prov.ErrMACTaken
	}
	if !isNoRows(err) {
		return err
	}
	// Every device of the phone, its own and its handsets', is on no
	// other phone and no other handset, and only once on this one
	var devices []int64
	if v.device != nil {
		devices = append(devices, v.device.(int64))
	}
	for _, h := range v.handsets {
		devices = append(devices, h.device)
	}
	for i, d := range devices {
		if slices.Contains(devices[:i], d) {
			return prov.ErrDeviceTaken
		}
		// FOR UPDATE holds the device on PostgreSQL, so two requests that
		// put it on a phone and on a handset at once cannot both pass;
		// SQLite has one writer
		var exists int64
		err := tx.QueryRow(ctx, `SELECT id FROM devices WHERE id = ?`+tx.Pick("", " FOR UPDATE"), d).Scan(&exists)
		if isNoRows(err) {
			return prov.ErrNotFound
		}
		if err != nil {
			return err
		}
		var others int
		if err := tx.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM phones WHERE device_id = ? AND id <> ?)
			+ (SELECT COUNT(*) FROM phone_handsets WHERE device_id = ? AND phone_id <> ?)`, d, id, d, id).Scan(&others); err != nil {
			return err
		}
		if others > 0 {
			return prov.ErrDeviceTaken
		}
	}
	return nil
}

// writeHandsets replaces the phone's handsets.
func writeHandsets(ctx context.Context, tx *store.Tx, id int64, v values) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phone_handsets WHERE phone_id = ?`, id); err != nil {
		return err
	}
	for _, h := range v.handsets {
		if _, err := tx.Exec(ctx, `INSERT INTO phone_handsets (phone_id, slot, device_id, ipui) VALUES (?, ?, ?, ?)`, id, h.slot, h.device, h.ipui); err != nil {
			return err
		}
	}
	return nil
}

// CreatePhone implements provisioning.Store.
func (s *Store) CreatePhone(ctx context.Context, p prov.Phone) (prov.Phone, error) {
	v, err := s.valuesOf(p)
	if err != nil {
		return prov.Phone{}, err
	}
	var id int64
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := taken(ctx, tx, 0, v); err != nil {
			return err
		}
		id, err = tx.Insert(ctx, `INSERT INTO phones (mac, model, device_id, keys, settings, token_generation, window_until,
			window_address, known_addresses, admin_password, redirect, ipui, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.mac, v.model, v.device, v.keys, v.settings, v.tokenGeneration, v.window, v.windowAddress, v.known, v.sealed,
			v.redirect, v.ipui, v.created, v.updated)
		if err != nil {
			return err
		}
		return writeHandsets(ctx, tx, id, v)
	})
	if err != nil {
		return prov.Phone{}, err
	}
	return s.Phone(ctx, strconv.FormatInt(id, 10))
}

// UpdatePhone implements provisioning.Store. It writes every column an
// admin changes and leaves the last fetch alone, which only
// RecordPhoneFetch writes. Another MAC address is another phone, which has
// fetched nothing yet.
func (s *Store) UpdatePhone(ctx context.Context, p prov.Phone) error {
	return s.db.InTx(ctx, func(tx *store.Tx) error { return s.ChangePhoneInTx(ctx, tx, p, false) })
}

func (s *Store) ChangePhoneInTx(ctx context.Context, tx *store.Tx, p prov.Phone, remove bool) error {
	id, ok := parseID(p.ID)
	if !ok {
		return prov.ErrNotFound
	}
	var v values
	if !remove {
		var err error
		v, err = s.valuesOf(p)
		if err != nil {
			return err
		}
	}
	// FOR UPDATE holds the row on PostgreSQL until the write, so two
	// writes on the same copy cannot both pass; SQLite has one writer
	var current httpx.Time
	var mac string
	err := tx.QueryRow(ctx, `SELECT updated_at, mac FROM phones WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&current, &mac)
	if isNoRows(err) {
		if !p.Version.IsZero() {
			return prov.ErrPhoneChanged
		}
		return prov.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !p.Version.IsZero() && !current.Time.Equal(p.Version) {
		return prov.ErrPhoneChanged
	}
	if remove {
		_, err := tx.Exec(ctx, `DELETE FROM phones WHERE id = ?`, id)
		return err
	}
	v.updated = store.TimeValue(prov.NextPhoneVersion(current.Time, p.UpdatedAt))
	if err := taken(ctx, tx, id, v); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE phones SET mac = ?, model = ?, device_id = ?, keys = ?, settings = ?, token_generation = ?,
			window_until = ?, window_address = ?, known_addresses = ?, admin_password = ?, redirect = ?, ipui = ?, updated_at = ? WHERE id = ?`,
		v.mac, v.model, v.device, v.keys, v.settings, v.tokenGeneration, v.window, v.windowAddress, v.known, v.sealed,
		v.redirect, v.ipui, v.updated, id)
	if err != nil {
		return err
	}
	if v.mac != mac {
		// last_fetch_user_agent stays: without a time it says that another
		// phone fetched here before (Phone.Replaced)
		if _, err := tx.Exec(ctx, `UPDATE phones SET last_fetch_at = NULL, last_fetch_address = '', last_fetch_firmware = '',
			last_fetch_ipuis = '', last_fetch_authorities = '', last_fetch_hosts = '', last_fetch_config = '', config_waiting_since = NULL,
			served_endpoint = '' WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return writeHandsets(ctx, tx, id, v)
}

// DeletePhone implements provisioning.Store. The fetch log keeps the
// phone's lines without the phone.
func (s *Store) DeletePhone(ctx context.Context, id string) error {
	return s.db.InTx(ctx, func(tx *store.Tx) error { return s.ChangePhoneInTx(ctx, tx, prov.Phone{ID: id}, true) })
}

// maxKnownAddresses is how many addresses a phone keeps.
const maxKnownAddresses = 8

// RecordPhoneFetch implements provisioning.Store: one transaction that
// reads the known addresses and writes them with the last fetch, and
// nothing else, so an admin's change in between keeps its values.
func (s *Store) RecordPhoneFetch(ctx context.Context, id string, last prov.LastFetch, remember string) error {
	n, ok := parseID(id)
	if !ok {
		return prov.ErrNotFound
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		var raw string
		// FOR UPDATE holds the row on PostgreSQL; SQLite has one writer
		err := tx.QueryRow(ctx, `SELECT known_addresses FROM phones WHERE id = ?`+tx.Pick("", " FOR UPDATE"), n).Scan(&raw)
		if isNoRows(err) {
			return prov.ErrNotFound
		}
		if err != nil {
			return err
		}
		var known []string
		if err := json.Unmarshal([]byte(raw), &known); err != nil {
			known = nil
		}
		if remember != "" && !slices.Contains(known, remember) {
			known = append(known, remember)
			if len(known) > maxKnownAddresses {
				known = known[len(known)-maxKnownAddresses:]
			}
		}
		if known == nil {
			known = []string{}
		}
		out, _ := json.Marshal(known)
		certified := 0
		if last.Certified {
			certified = 1
		}
		var ends any = ""
		if !last.CertificateEnds.IsZero() {
			ends = store.TimeValue(last.CertificateEnds)
		}
		settles := 0
		if last.Settles {
			settles = 1
		}
		// What the endpoints of the phone's devices do as the file is
		// written: a phone whose endpoints move later without being told
		// is told at the next start or change of SIP over TLS (#2573)
		served, err := mediaconf.PhoneEndpoints(ctx, tx, s.calling.Offer(), n)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE phones SET known_addresses = ?, last_fetch_at = ?, last_fetch_address = ?,
			last_fetch_user_agent = ?, last_fetch_firmware = ?, last_fetch_ipuis = ?, last_fetch_authorities = ?, last_fetch_hosts = ?,
			last_fetch_config = CASE WHEN ? = 1 THEN ? ELSE last_fetch_config END,
			config_waiting_since = CASE WHEN ? = 1 THEN NULL ELSE config_waiting_since END, certified_mac = CASE WHEN ? = 1 THEN mac ELSE certified_mac END,
			certificate_ends = CASE WHEN ? = 1 THEN ? ELSE certificate_ends END,
			served_endpoint = ? WHERE id = ?`,
			string(out), store.TimeValue(last.At), last.Address, last.UserAgent, last.Firmware, strings.Join(last.IPUIs, " "),
			strings.Join(last.Authorities, " "), strings.Join(last.Hosts, " "), settles, last.Config, settles, certified, certified, ends, served[strconv.FormatInt(n, 10)], n)
		return err
	})
}

// OldFiles names the phones whose last fetched file was written for
// other endpoints than their devices have under the offer: the devices'
// transport, SRTP or codecs moved without the phone being told, at an update
// (migration 0102) or while SIP over TLS came on or went off (#2573). A
// phone that has not fetched a file yet is not one. A phone that has
// fetched, but before the server noted what for, is one.
func (s *Store) OldFiles(ctx context.Context, offer astconf.Offer) ([]string, error) {
	now, err := mediaconf.PhoneEndpoints(ctx, s.db, offer)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, served_endpoint FROM phones WHERE last_fetch_at IS NOT NULL AND device_id IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id int64
		var served string
		if err := rows.Scan(&id, &served); err != nil {
			return nil, err
		}
		if key := strconv.FormatInt(id, 10); now[key] != served {
			out = append(out, key)
		}
	}
	return out, rows.Err()
}

func ResetCertificate(ctx context.Context, tx *store.Tx, phone *prov.Phone, now time.Time) error {
	id, ok := parseID(phone.ID)
	if !ok {
		return prov.ErrNotFound
	}
	updated := now.UTC().Truncate(time.Millisecond)
	if !updated.After(phone.Version) {
		updated = phone.Version.Add(time.Millisecond)
	}
	result, err := tx.Exec(ctx, `UPDATE phones SET certified_mac = '', updated_at = ?
		WHERE id = ? AND mac = ? AND certified_mac = mac AND updated_at = ?`, store.TimeValue(updated), id, phone.MAC, store.TimeValue(phone.Version))
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count == 0 {
		return prov.ErrPhoneChanged
	}
	phone.CertifiedMAC = ""
	phone.UpdatedAt, phone.Version = updated, updated
	return nil
}

// SetWindow implements provisioning.Store.
func (s *Store) SetWindow(ctx context.Context, id string, until time.Time, address string) error {
	n, ok := parseID(id)
	if !ok {
		return prov.ErrNotFound
	}
	var window any
	if !until.IsZero() {
		window = store.TimeValue(until)
	}
	res, err := s.db.Exec(ctx, `UPDATE phones SET window_until = ?, window_address = ? WHERE id = ?`, window, address, n)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return prov.ErrNotFound
	}
	return nil
}

// SetWaiting implements provisioning.Store.
func (s *Store) SetWaiting(ctx context.Context, id, config string, since time.Time) error {
	n, ok := parseID(id)
	if !ok {
		return prov.ErrNotFound
	}
	var at any
	if !since.IsZero() {
		at = store.TimeValue(since)
	}
	_, err := s.db.Exec(ctx, `UPDATE phones SET config_waiting_since = ? WHERE id = ? AND last_fetch_config = ?`, at, n, config)
	return err
}

// NoteHosts implements provisioning.Store.
func (s *Store) NoteHosts(ctx context.Context, id string, hosts []string) error {
	n, ok := parseID(id)
	if !ok {
		return prov.ErrNotFound
	}
	_, err := s.db.Exec(ctx, `UPDATE phones SET last_fetch_hosts = ? WHERE id = ? AND last_fetch_hosts = ''`, strings.Join(hosts, " "), n)
	return err
}

// Fetched implements provisioning.Store.
func (s *Store) Fetched(ctx context.Context) ([]prov.FetchedPhone, error) {
	rows, err := s.db.Query(ctx, `SELECT p.id, p.model, p.last_fetch_at, p.last_fetch_authorities, p.last_fetch_hosts,
		(SELECT COUNT(*) FROM devices d WHERE d.transport = 'tls' AND (d.id = p.device_id OR d.id IN (SELECT h.device_id FROM phone_handsets h WHERE h.phone_id = p.id)))
		FROM phones p WHERE p.last_fetch_at IS NOT NULL ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []prov.FetchedPhone
	for rows.Next() {
		var id, tls int64
		var at httpx.Time
		var authorities, hosts string
		p := prov.FetchedPhone{}
		if err := rows.Scan(&id, &p.Model, &at, &authorities, &hosts, &tls); err != nil {
			return nil, err
		}
		p.OverTLS = tls > 0
		p.ID, p.LastFetch = strconv.FormatInt(id, 10), &prov.LastFetch{At: at.Time, Authorities: strings.Fields(authorities), Hosts: strings.Fields(hosts)}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Device implements provisioning.Store: core calling's device with its
// SIP password unsealed, its extension's name and number, the language of
// the extension's person, and the presence part's keys of the device.
func (s *Store) Device(ctx context.Context, id string) (prov.Device, error) {
	n, ok := parseID(id)
	if !ok {
		return prov.Device{}, prov.ErrNotFound
	}
	d, err := calling.GetDevice(ctx, s.db, n)
	if errors.Is(err, calling.ErrDeviceNotFound) {
		return prov.Device{}, prov.ErrNotFound
	}
	if err != nil {
		return prov.Device{}, err
	}
	password, err := s.calling.RevealPassword(d)
	if err != nil {
		return prov.Device{}, fmt.Errorf("device %d: %w", n, err)
	}
	shared, person, err := s.sharedPhone(ctx, n)
	if err != nil {
		return prov.Device{}, fmt.Errorf("device %d: hot desking: %w", n, err)
	}
	extension := d.ExtensionID
	if person != 0 {
		extension = person
	}
	var name, number, language string
	var extEnabled int
	if err := s.db.QueryRow(ctx, `SELECT e.name, e.number, COALESCE(a.language, ''), e.enabled
		FROM extensions e LEFT JOIN accounts a ON a.id = e.account_id WHERE e.id = ?`, extension).
		Scan(&name, &number, &language, &extEnabled); err != nil {
		return prov.Device{}, fmt.Errorf("device %d: extension: %w", n, err)
	}
	var keys []presence.Key
	if person != 0 {
		keys, err = s.personKeys(ctx, person)
	} else {
		keys, err = presence.Keys(ctx, s.db, n)
	}
	if err != nil {
		return prov.Device{}, err
	}
	var statusCodes map[string]string
	if slices.ContainsFunc(keys, func(k presence.Key) bool { return k.Kind == presence.KeyStatus }) {
		if statusCodes, err = forwarding.StatusCodes(ctx, s.db); err != nil {
			return prov.Device{}, fmt.Errorf("device %d: status codes: %w", n, err)
		}
	}
	dndOn, dndOff, err := forwarding.DNDCodes(ctx, s.db)
	if err != nil {
		return prov.Device{}, fmt.Errorf("device %d: do not disturb codes: %w", n, err)
	}
	var country string
	// The tones of the device's site, or at no site of its department's
	// sites (P156a)
	if err := s.db.QueryRow(ctx, `SELECT COALESCE((SELECT s.country FROM site_devices sd JOIN sites s ON s.id = sd.site_id WHERE sd.device_id = ?),
		(SELECT MAX(country) FROM sites WHERE department_id = ?), '')`, n, d.DepartmentID).Scan(&country); err != nil {
		return prov.Device{}, fmt.Errorf("device %d: site: %w", n, err)
	}
	// The phone's files do what the device's endpoint does (#436)
	ep, err := mediaconf.DeviceEndpoint(ctx, s.db, s.calling.Offer(), n)
	if err != nil {
		return prov.Device{}, fmt.Errorf("device %d: media: %w", n, err)
	}
	return prov.Device{ID: id, Shared: shared, DoorCode: doors.For(s.calling).Code(strconv.FormatInt(d.ExtensionID, 10)), DepartmentID: d.DepartmentID, Username: d.Username, Password: password, Name: name,
		Extension: number, Language: language, Country: country, Enabled: d.Enabled && extEnabled == 1, Kind: d.Kind,
		Transport: ep.Transport, SRTP: ep.SRTP, Codecs: codecsOf(ep.Codecs), Keys: keysOf(keys, number, statusCodes),
		DNDOn: dndOn, DNDOff: dndOff}, nil
}

// codecsOf writes Asterisk's codec names as provisioning's generic ones.
func codecsOf(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		switch n {
		case "alaw":
			n = prov.CodecPCMA
		case "ulaw":
			n = prov.CodecPCMU
		}
		out[i] = n
	}
	return out
}

// OtherCompany implements provisioning.Companies: the numbers of
// extensions outside the company of the department (access.ExtensionInCompanySQL),
// none with multi-company mode off.
func (s *Store) OtherCompany(ctx context.Context, department int64, numbers []string) (map[string]bool, error) {
	in, args := store.In(numbers)
	rows, err := s.db.Query(ctx, `SELECT x.number FROM extensions x WHERE x.number IN `+in+`
		AND NOT `+access.ExtensionInCompanySQL("x.id", "?"), append(args, department)...)
	if err != nil {
		return nil, fmt.Errorf("keys of another company: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

// keyKinds maps the presence part's key kinds to the profile's. A queue
// login key is a BLF key on the toggle code with the extension's number,
// whose hint shows the login (#308). A status key dials the code of its
// status (forwarding.StatusCodes, #294), which every model's speed dial key
// can.
var keyKinds = map[presence.KeyKind]prov.KeyKind{
	presence.KeyBridge: prov.KeyBLF, presence.KeyQueueLogin: prov.KeyBLF, presence.KeyStatus: prov.KeySpeedDial,
	presence.KeyLine: prov.KeyLine, presence.KeyBLF: prov.KeyBLF, presence.KeySpeedDial: prov.KeySpeedDial,
	presence.KeyIntercom: prov.KeyIntercom, presence.KeyPark: prov.KeyPark, presence.KeyVoicemail: prov.KeyVoicemail,
	presence.KeyDTMF: prov.KeyDTMF, presence.KeyNone: prov.KeyNone,
}

// keysOf turns a device's keys into the profile's. A blf or intercom key
// whose extension is gone becomes an empty key, so the phone shows no
// stale target, and so does a status key without a dial code.
func keysOf(keys []presence.Key, number string, statusCodes map[string]string) []prov.Key {
	out := make([]prov.Key, 0, len(keys))
	for _, k := range keys {
		kind, ok := keyKinds[k.Kind]
		if !ok {
			kind = prov.KeyNone
		}
		pk := prov.Key{Index: k.Position, Kind: kind, Label: k.Label}
		switch kind {
		case prov.KeyBLF, prov.KeyIntercom:
			if k.Kind == presence.KeyQueueLogin {
				// The key dials and watches *64<queue>*<own number>
				pk.Value = queues.CodeToggle + k.Value + "*" + number
				if number == "" {
					pk = prov.Key{Index: k.Position, Kind: prov.KeyNone}
				}
			} else if k.Kind == presence.KeyBridge {
				pk.Value = k.Value
			} else if k.ExtensionID == nil || k.Number == "" {
				pk = prov.Key{Index: k.Position, Kind: prov.KeyNone}
			} else {
				pk.Value = k.Number
			}
		case prov.KeySpeedDial, prov.KeyDTMF, prov.KeyPark:
			pk.Value = k.Value
			if k.Kind == presence.KeyStatus {
				if pk.Value = statusCodes[k.Value]; pk.Value == "" {
					pk = prov.Key{Index: k.Position, Kind: prov.KeyNone}
				}
			}
		case prov.KeyLine:
			pk.Line = k.Line
		case prov.KeyNone:
			pk.Label = ""
		}
		out = append(out, pk)
	}
	return out
}

// RecordFetch implements provisioning.Store.
func (s *Store) RecordFetch(ctx context.Context, f prov.Fetch) error {
	var phone, dept any
	if f.PhoneID != "" {
		if n, ok := parseID(f.PhoneID); ok {
			phone = n
		}
	}
	if f.DepartmentID != 0 {
		dept = f.DepartmentID
	}
	secure := 0
	if f.Secure {
		secure = 1
	}
	cert := f.Certificate
	if cert == "" {
		cert = prov.CertNone
	}
	at := f.At
	if at.IsZero() {
		at = time.Now()
	}
	changed := 0
	if f.IdentityChanged {
		changed = 1
	}
	_, err := s.db.Exec(ctx, `INSERT INTO phone_fetches (at, phone_id, department_id, mac, address, user_agent, file, status,
		result, reason, secure, certificate, identity_changed) SELECT ?, (SELECT id FROM phones WHERE id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`,
		store.TimeValue(at), phone, dept, f.MAC, f.Address, f.UserAgent, f.File, f.Status, f.Result, f.Reason, secure, cert, changed)
	return err
}

// Fetches implements provisioning.Store, newest first.
func (s *Store) Fetches(ctx context.Context, f prov.FetchFilter, limit, offset int) ([]prov.Fetch, int, error) {
	var cond []string
	var args []any
	if f.PhoneID != "" {
		n, ok := parseID(f.PhoneID)
		if !ok {
			return []prov.Fetch{}, 0, nil
		}
		cond = append(cond, `phone_id = ?`)
		args = append(args, n)
	}
	if !f.Since.IsZero() {
		cond = append(cond, `at >= ?`)
		args = append(args, store.TimeValue(f.Since))
	}
	if !f.AllDepartments {
		if len(f.Departments) == 0 {
			cond = append(cond, `1=0`)
		} else {
			cond = append(cond, `department_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(f.Departments)), ",")+`)`)
			for _, d := range f.Departments {
				args = append(args, d)
			}
		}
	}
	where := ""
	if len(cond) > 0 {
		where = ` WHERE ` + strings.Join(cond, ` AND `)
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM phone_fetches`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count fetches: %w", err)
	}
	rows, err := s.db.Query(ctx, `SELECT id, at, phone_id, COALESCE(department_id, 0), mac, address, user_agent, file, status,
		result, reason, secure, certificate, identity_changed FROM phone_fetches`+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list fetches: %w", err)
	}
	defer rows.Close()
	out := []prov.Fetch{}
	for rows.Next() {
		var x prov.Fetch
		var id int64
		var phone sql.NullInt64
		var at httpx.Time
		var secure, changed int
		if err := rows.Scan(&id, &at, &phone, &x.DepartmentID, &x.MAC, &x.Address, &x.UserAgent, &x.File, &x.Status,
			&x.Result, &x.Reason, &secure, &x.Certificate, &changed); err != nil {
			return nil, 0, err
		}
		x.ID, x.At, x.Secure, x.IdentityChanged = strconv.FormatInt(id, 10), at.Time, secure == 1, changed == 1
		if phone.Valid {
			x.PhoneID = strconv.FormatInt(phone.Int64, 10)
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}
