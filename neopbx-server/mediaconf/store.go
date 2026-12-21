package mediaconf

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The server_config keys of the settings that are not per target.
const (
	KeySTUN       = "media.stun_server"
	KeyTURN       = "media.turn_server"
	KeyTURNUser   = "media.turn_username"
	KeyTURNPass   = "media.turn_password"
	KeyTURNSecret = "media.turn_secret"
	KeyTURNTLS    = "media.turn_tls_server"
	KeyTURNVia    = "media.turn_transports"
	KeyICEHosts   = "media.ice_host_candidates"
	KeyToneZone   = "media.tone_zone"
)

// Sealer seals and opens the TURN secrets (calling.Store is one).
type Sealer interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// ICEHostCandidate maps a local address of the server to the public one
// its ICE candidates name instead.
type ICEHostCandidate struct {
	Local     string `json:"local"`
	Public    string `json:"public"`
	KeepLocal bool   `json:"keep_local"`
}

// Settings are the server's media settings.
type Settings struct {
	// Kinds holds the saved profile of each target; a target without one
	// uses Defaults.
	Kinds map[string]Profile
	// STUNServer and TURNServer are "host" or "host:port".
	STUNServer string
	TURNServer string
	// TURNUsername and TURNPassword are Asterisk's own TURN account.
	TURNUsername string
	TURNPassword string
	// TURNSecret is the TURN server's shared secret (coturn's
	// static-auth-secret), from which web callers get credentials that
	// last a day.
	TURNSecret string
	// TURNTransports are the ways web callers and apps reach the TURN
	// server: "udp", "tcp" and "tls". Empty means udp and tcp.
	TURNTransports []string
	// TURNTLSServer is the "host:port" of the TURN server's TLS listener
	// (turns:); "" is the TURN server's host on port 5349.
	TURNTLSServer     string
	ICEHostCandidates []ICEHostCandidate
	// ToneZone is the zone of the call progress tones; "" follows the
	// server's country.
	ToneZone string
	// Offer is which SIP transports the server offers devices now
	// (calling.Store.Offer); nil when Load's sealer does not say, and then
	// each device runs on its own transport.
	Offer *astconf.Offer
}

// Offerer says which SIP transports the server offers devices now
// (*calling.Store is one).
type Offerer interface{ Offer() astconf.Offer }

// transport is the transport a device set to t runs on under the offer
// (astconf.Offer.DeviceTransport); t itself without one.
func transport(t string, o *astconf.Offer) string {
	if o == nil {
		return t
	}
	return string(o.DeviceTransport(astconf.Transport(t)))
}

// Profile returns the effective default of a target: the built-in one
// with what was saved.
func (s Settings) Profile(target string) Profile {
	p := Defaults()[target]
	if saved, ok := s.Kinds[target]; ok {
		p = p.Over(saved)
	}
	return p
}

func config(ctx context.Context, q store.Querier, key string) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setConfig(ctx context.Context, q store.Querier, key, value string) error {
	err := store.PutConfig(ctx, q, key, value, time.Now())
	return err
}

func joinList(l []string) string { return strings.Join(l, ",") }

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// TURNTransports are the ways to reach the TURN server a web caller or an
// app may be given.
var TURNTransports = []string{"udp", "tcp", "tls"}

// DefaultTURNTransports are used while none are saved.
var DefaultTURNTransports = []string{"udp", "tcp"}

// Transports returns the saved TURN transports, or the default ones.
func (s Settings) Transports() []string {
	if len(s.TURNTransports) == 0 {
		return slices.Clone(DefaultTURNTransports)
	}
	return slices.Clone(s.TURNTransports)
}

// TURNURLs are the TURN addresses a web caller or an app gets, in the
// order of the transports: turn:host?transport=udp, ...=tcp, and
// turns:host:port?transport=tcp for TLS. Nil without a TURN server.
func (s Settings) TURNURLs() []string {
	if s.TURNServer == "" {
		return nil
	}
	var out []string
	for _, t := range s.Transports() {
		switch t {
		case "udp", "tcp":
			out = append(out, "turn:"+s.TURNServer+"?transport="+t)
		case "tls":
			tls := s.TURNTLSServer
			if tls == "" {
				host, _, err := net.SplitHostPort(s.TURNServer)
				if err != nil {
					host = s.TURNServer
				}
				tls = net.JoinHostPort(host, "5349")
			}
			out = append(out, "turns:"+tls+"?transport=tcp")
		}
	}
	return out
}

// loadKinds reads the saved profile of each target.
func loadKinds(ctx context.Context, q store.Querier) (map[string]Profile, error) {
	kinds := map[string]Profile{}
	rows, err := q.Query(ctx, `SELECT target, codecs, srtp, tls, dtmf, nat FROM media_defaults`)
	if err != nil {
		return kinds, err
	}
	defer rows.Close()
	for rows.Next() {
		var target, codecs string
		var p Profile
		if err := rows.Scan(&target, &codecs, &p.SRTP, &p.TLS, &p.DTMF, &p.NAT); err != nil {
			return kinds, err
		}
		p.Codecs = splitList(codecs)
		kinds[target] = p
	}
	return kinds, rows.Err()
}

// Load reads the settings.
func Load(ctx context.Context, q store.Querier, s Sealer) (Settings, error) {
	out := Settings{}
	var err error
	if out.Kinds, err = loadKinds(ctx, q); err != nil {
		return out, err
	}
	if o, ok := s.(Offerer); ok {
		offer := o.Offer()
		out.Offer = &offer
	}
	for key, dst := range map[string]*string{KeySTUN: &out.STUNServer, KeyTURN: &out.TURNServer, KeyTURNUser: &out.TURNUsername,
		KeyToneZone: &out.ToneZone, KeyTURNTLS: &out.TURNTLSServer} {
		if *dst, err = config(ctx, q, key); err != nil {
			return out, err
		}
	}
	via, err := config(ctx, q, KeyTURNVia)
	if err != nil {
		return out, err
	}
	out.TURNTransports = splitList(via)
	for key, dst := range map[string]*string{KeyTURNPass: &out.TURNPassword, KeyTURNSecret: &out.TURNSecret} {
		sealed, err := config(ctx, q, key)
		if err != nil {
			return out, err
		}
		if sealed != "" {
			if *dst, err = s.Open(sealed); err != nil {
				return out, err
			}
		}
	}
	raw, err := config(ctx, q, KeyICEHosts)
	if err != nil {
		return out, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out.ICEHostCandidates); err != nil {
			return out, err
		}
	}
	return out, nil
}

var reHostPort = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}(:[0-9]{1,5})?$`)

// checkServer checks a "host" or "host:port" of a STUN or TURN server.
func checkServer(v string) error {
	if v == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		host, port = v, ""
	}
	if !reHostPort.MatchString(v) || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") ||
		strings.EqualFold(host, "localhost") {
		return ErrServer
	}
	if ip, err := netip.ParseAddr(host); err == nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return ErrServer
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return ErrServer
		}
	}
	return nil
}

// Check refuses settings that do not read.
func (s Settings) Check() error {
	for target, p := range s.Kinds {
		if err := Check(target, p, false); err != nil {
			return err
		}
		if target == TargetTrunk && p.NAT == NATICE {
			return ErrNAT
		}
	}
	if err := checkServer(s.STUNServer); err != nil {
		return err
	}
	if err := checkServer(s.TURNServer); err != nil {
		return err
	}
	if err := checkServer(s.TURNTLSServer); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range s.TURNTransports {
		if !slices.Contains(TURNTransports, t) || seen[t] {
			return ErrTURNTransport
		}
		seen[t] = true
	}
	if s.TURNTransports != nil && len(s.TURNTransports) == 0 {
		return ErrTURNTransport
	}
	if s.TURNServer == "" && s.TURNTLSServer != "" {
		return ErrTURN
	}
	if (s.TURNUsername == "") != (s.TURNPassword == "") || (s.TURNServer == "" && (s.TURNUsername != "" || s.TURNSecret != "")) {
		return ErrTURN
	}
	if strings.ContainsAny(s.TURNUsername+s.TURNPassword+s.TURNSecret, "\r\n\t;") || len(s.TURNUsername) > 128 ||
		len(s.TURNPassword) > 128 || len(s.TURNSecret) > 256 {
		return ErrTURN
	}
	locals := map[string]bool{}
	for _, h := range s.ICEHostCandidates {
		l, err1 := netip.ParseAddr(h.Local)
		p, err2 := netip.ParseAddr(h.Public)
		if err1 != nil || err2 != nil || !l.Is4() || !p.Is4() || locals[l.String()] {
			return ErrCandidate
		}
		locals[l.String()] = true
	}
	if len(s.ICEHostCandidates) > 16 {
		return ErrCandidate
	}
	if s.ToneZone != "" {
		if _, ok := astconf.ToneZoneInfo(s.ToneZone); !ok {
			return ErrToneZone
		}
	}
	return nil
}

// Save stores the settings in the route's transaction.
func Save(ctx context.Context, tx *store.Tx, sealer Sealer, s Settings) error {
	for t, p := range s.Kinds {
		s.Kinds[t] = normalize(p)
	}
	if err := s.Check(); err != nil {
		return err
	}
	now := store.TimeValue(time.Now())
	for _, target := range Targets {
		p, ok := s.Kinds[target]
		if !ok {
			if _, err := tx.Exec(ctx, `DELETE FROM media_defaults WHERE target = ?`, target); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO media_defaults (target, codecs, srtp, tls, dtmf, nat, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (target) DO UPDATE SET codecs = excluded.codecs, srtp = excluded.srtp, tls = excluded.tls, dtmf = excluded.dtmf,
			nat = excluded.nat, updated_at = excluded.updated_at`,
			target, joinList(p.Codecs), p.SRTP, p.TLS, p.DTMF, p.NAT, now); err != nil {
			return err
		}
	}
	for key, v := range map[string]string{KeySTUN: s.STUNServer, KeyTURN: s.TURNServer, KeyTURNUser: s.TURNUsername, KeyToneZone: s.ToneZone,
		KeyTURNTLS: s.TURNTLSServer, KeyTURNVia: joinList(s.TURNTransports)} {
		if err := setConfig(ctx, tx, key, v); err != nil {
			return err
		}
	}
	for key, v := range map[string]string{KeyTURNPass: s.TURNPassword, KeyTURNSecret: s.TURNSecret} {
		sealed := ""
		if v != "" {
			var err error
			if sealed, err = sealer.Seal(v); err != nil {
				return err
			}
		}
		if err := setConfig(ctx, tx, key, sealed); err != nil {
			return err
		}
	}
	raw := "[]"
	if len(s.ICEHostCandidates) > 0 {
		b, err := json.Marshal(s.ICEHostCandidates)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	return setConfig(ctx, tx, KeyICEHosts, raw)
}

// Override is a device's or a trunk's own media settings.
type Override struct {
	// Target is "device" or "trunk".
	Target string `json:"target"`
	ID     int64  `json:"id,string"`
	// Name is the device's or trunk's name, and Kind the device's kind
	// ("trunk" for a trunk).
	Name string `json:"name"`
	Kind string `json:"kind"`
	Profile
	UpdatedAt httpx.Time `json:"updated_at"`
}

// The targets of overrides.
const (
	OverrideDevice = "device"
	OverrideTrunk  = "trunk"
)

func overrideTable(target string) (table, column string, err error) {
	switch target {
	case OverrideDevice:
		return "device_media", "device_id", nil
	case OverrideTrunk:
		return "trunk_media", "trunk_id", nil
	}
	return "", "", ErrTarget
}

// Overrides lists every override with its device's or trunk's name.
func Overrides(ctx context.Context, q store.Querier) ([]Override, error) {
	out := []Override{}
	read := func(query, target string) error {
		rows, err := q.Query(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			o := Override{Target: target}
			var codecs string
			if err := rows.Scan(&o.ID, &o.Name, &o.Kind, &codecs, &o.SRTP, &o.TLS, &o.DTMF, &o.NAT, &o.UpdatedAt); err != nil {
				return err
			}
			o.Codecs = splitList(codecs)
			if o.Codecs == nil {
				o.Codecs = []string{}
			}
			out = append(out, o)
		}
		return rows.Err()
	}
	if err := read(`SELECT d.id, d.name, d.kind, m.codecs, m.srtp, m.tls, m.dtmf, m.nat, m.updated_at
		FROM device_media m JOIN devices d ON d.id = m.device_id ORDER BY lower(d.name), d.id`, OverrideDevice); err != nil {
		return nil, err
	}
	if err := read(`SELECT t.id, t.name, 'trunk', m.codecs, m.srtp, m.tls, m.dtmf, m.nat, m.updated_at
		FROM trunk_media m JOIN trunks t ON t.id = m.trunk_id ORDER BY lower(t.name), t.id`, OverrideTrunk); err != nil {
		return nil, err
	}
	return out, nil
}

// GetOverride reads one override.
func GetOverride(ctx context.Context, q store.Querier, target string, id int64) (Override, error) {
	list, err := Overrides(ctx, q)
	if err != nil {
		return Override{}, err
	}
	for _, o := range list {
		if o.Target == target && o.ID == id {
			return o, nil
		}
	}
	return Override{}, ErrNotFound
}

// TargetInfo is what an override is checked against: the device's kind
// and transport, or the trunk's transport.
type TargetInfo struct {
	Kind      string
	Transport string
	Name      string
}

// Info reads a device's or trunk's kind and transport; ErrNotFound when
// there is none.
func Info(ctx context.Context, q store.Querier, target string, id int64) (TargetInfo, error) {
	var i TargetInfo
	var err error
	switch target {
	case OverrideDevice:
		err = q.QueryRow(ctx, `SELECT kind, transport, name FROM devices WHERE id = ?`, id).Scan(&i.Kind, &i.Transport, &i.Name)
	case OverrideTrunk:
		i.Kind = TargetTrunk
		err = q.QueryRow(ctx, `SELECT transport, name FROM trunks WHERE id = ?`, id).Scan(&i.Transport, &i.Name)
	default:
		return i, ErrTarget
	}
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrNotFound
	}
	return i, err
}

// SetOverride saves a device's or trunk's own settings; a profile that
// sets nothing removes them.
func SetOverride(ctx context.Context, tx *store.Tx, target string, id int64, p Profile) error {
	p = normalize(p)
	info, err := Info(ctx, tx, target, id)
	if err != nil {
		return err
	}
	if err := Check(info.Kind, p, true); err != nil {
		return err
	}
	if target == OverrideTrunk && p.NAT == NATICE {
		return ErrNAT
	}
	// An override that asks for SRTP on a device or trunk without TLS
	// could never be met.
	if (p.SRTP == Optional || p.SRTP == Required) && info.Transport != "tls" && info.Transport != "ws" {
		return ErrSRTPNeedsTLS
	}
	table, column, _ := overrideTable(target)
	if p.IsZero() {
		_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+column+` = ?`, id)
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO `+table+` (`+column+`, codecs, srtp, tls, dtmf, nat, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (`+column+`) DO UPDATE SET codecs = excluded.codecs, srtp = excluded.srtp, tls = excluded.tls, dtmf = excluded.dtmf,
		nat = excluded.nat, updated_at = excluded.updated_at`,
		id, joinList(p.Codecs), p.SRTP, p.TLS, p.DTMF, p.NAT, store.TimeValue(time.Now()))
	return err
}

// DeleteOverride removes a device's or trunk's own settings.
func DeleteOverride(ctx context.Context, tx *store.Tx, target string, id int64) error {
	table, column, err := overrideTable(target)
	if err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+column+` = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ToneZone is the effective tone zone: the saved one, else the zone of
// the server's country, else Germany's.
func ToneZone(ctx context.Context, q store.Querier, s Settings) string {
	if s.ToneZone != "" {
		return s.ToneZone
	}
	if plan, err := calling.Plan(ctx, q); err == nil {
		if z := astconf.ToneZoneForCountry(plan.Country); z != "" {
			return z
		}
	}
	return "de"
}
