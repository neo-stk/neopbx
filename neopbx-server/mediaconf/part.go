package mediaconf

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A device or trunk that cannot meet a required setting is held to
// emergency calls: it can still reach the emergency services (no media
// setting may stop an emergency call), and nothing else. A device then
// sits in the failsafe's dialplan context and the engine does not ring it;
// a trunk carries no other call in or out.

// The reasons a device or trunk is held to emergency calls.
const (
	ReasonTLSRequired = "tls_required"
	ReasonTLSOff      = "tls_off"
	ReasonSRTPNoTLS   = "srtp_needs_tls"
	ReasonNoCodec     = "no_common_codec"
)

// Reasons lists them, for the test that each has its text.
var Reasons = []string{ReasonTLSRequired, ReasonTLSOff, ReasonSRTPNoTLS, ReasonNoCodec}

// ApplyDevice sets a device's endpoint from its effective profile. It
// returns why the device must be held to emergency calls, "" when it can
// follow the profile.
func ApplyDevice(d *astconf.Device, p Profile) string {
	if d.WebRTC {
		// A browser runs over the server's HTTPS with DTLS, RFC 4733 and
		// ICE whatever the profile says; only the codecs it offers count.
		var codecs []string
		for _, name := range p.Codecs {
			if c, ok := codec(name); ok && c.Browsers {
				codecs = append(codecs, name)
			}
		}
		if len(codecs) == 0 {
			return ReasonNoCodec
		}
		d.Codecs = codecs
		return ""
	}
	tls := d.Transport == astconf.TransportTLS
	switch {
	case p.TLS == Required && !tls:
		return ReasonTLSRequired
	case p.TLS == Off && tls:
		return ReasonTLSOff
	case p.SRTP == Required && !tls:
		return ReasonSRTPNoTLS
	}
	if len(p.Codecs) > 0 {
		d.Codecs = slices.Clone(p.Codecs)
	}
	d.SRTP, d.SRTPOptional = false, false
	switch p.SRTP {
	case Required:
		d.SRTP = true
	case Optional:
		// Offered where the keys can travel safely, plain RTP otherwise.
		d.SRTPOptional = tls
	}
	if p.DTMF != "" {
		d.DTMF = p.DTMF
	}
	d.NATOff, d.ICE = p.NAT == NATOff, p.NAT == NATICE
	return ""
}

// ApplyTrunk sets a trunk from its effective profile. codecs is false for
// a trunk whose template chose its codecs and that has no override of
// them. It returns why the trunk must be held to emergency calls, ""
// when it can follow the profile.
func ApplyTrunk(t *astconf.Trunk, p Profile, codecs bool) string {
	tls := t.Transport == astconf.TransportTLS
	switch {
	case p.TLS == Required && !tls:
		return ReasonTLSRequired
	case p.TLS == Off && tls:
		return ReasonTLSOff
	case p.SRTP == Required && !tls:
		return ReasonSRTPNoTLS
	}
	if codecs && len(p.Codecs) > 0 {
		t.Codecs = slices.Clone(p.Codecs)
	}
	switch p.SRTP {
	case Required:
		t.SRTP, t.SRTPOptional = true, false
	case Optional:
		t.SRTP, t.SRTPOptional = false, tls
	case Off:
		t.SRTP, t.SRTPOptional = false, false
	}
	if p.DTMF != "" {
		t.DTMF = p.DTMF
	}
	switch p.NAT {
	case NATAuto:
		t.NATOff = false
	case NATOff:
		t.NATOff = true
	}
	return ""
}

// Endpoint is what a device's endpoint in Asterisk does, as the media
// settings make it: provisioning writes the same into the files of the
// phone that uses the device, so the two never disagree (#436).
type Endpoint struct {
	// Transport is the device's transport: udp, tcp, tls or ws.
	Transport string
	// SRTP is Off, Optional or Required: what the endpoint asks of the
	// phone's audio.
	SRTP string
	// Codecs are the audio codecs the endpoint takes, in order, by
	// Asterisk's names (#2572).
	Codecs []string
	// Held is why the device is held to emergency calls, "" when it is
	// not. A held endpoint does not encrypt.
	Held string
}

// DeviceEndpoint reads what a device's endpoint does from the store, by
// the same rules the Part writes it with, under the transports the server
// offers now (calling.Store.Offer): a device set to TLS runs on UDP while
// SIP over TLS is off (#2573). ErrNotFound when there is no such device.
func DeviceEndpoint(ctx context.Context, q store.Querier, offer astconf.Offer, id int64) (Endpoint, error) {
	devices, err := readDevices(ctx, q, id)
	if err != nil {
		return Endpoint{}, err
	}
	row, ok := devices[strconv.FormatInt(id, 10)]
	if !ok {
		return Endpoint{}, ErrNotFound
	}
	kinds, err := loadKinds(ctx, q)
	if err != nil {
		return Endpoint{}, err
	}
	return endpointOf(row, Settings{Kinds: kinds, Offer: &offer}), nil
}

func endpointOf(row deviceRow, s Settings) Endpoint {
	t := transport(row.transport, s.Offer)
	web := row.transport == string(astconf.TransportWS)
	d := astconf.Device{Transport: astconf.Transport(t), WebRTC: web, Codecs: calling.DeviceCodecs(web)}
	out := Endpoint{Transport: t, SRTP: Off}
	out.Held = ApplyDevice(&d, s.Profile(row.kind).Over(row.override))
	out.Codecs = d.Codecs
	if s.Offer != nil && s.Offer.NoOpus {
		out.Codecs = astconf.CodecsWithoutOpus(d.Codecs)
	}
	if out.Held != "" {
		return out
	}
	switch {
	case d.SRTP:
		out.SRTP = Required
	case d.SRTPOptional:
		out.SRTP = Optional
	}
	return out
}

// Held is a device or trunk held to emergency calls.
type Held struct {
	Target string `json:"target"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type deviceRow struct {
	name, kind string
	transport  string
	override   Profile
}

type trunkRow struct {
	name, template string
	transport      string
	ownCodecs      bool
	override       Profile
}

// readDevices reads every device, or only the devices of ids.
func readDevices(ctx context.Context, q store.Querier, ids ...int64) (map[string]deviceRow, error) {
	query := `SELECT d.id, d.name, d.kind, d.transport,
		COALESCE(m.codecs, ''), COALESCE(m.srtp, ''), COALESCE(m.tls, ''), COALESCE(m.dtmf, ''), COALESCE(m.nat, '')
		FROM devices d LEFT JOIN device_media m ON m.device_id = d.id`
	var args []any
	if len(ids) > 0 {
		in, inArgs := store.In(ids)
		query += ` WHERE d.id IN ` + in
		args = inArgs
	}
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]deviceRow{}
	for rows.Next() {
		var id int64
		var r deviceRow
		var codecs string
		if err := rows.Scan(&id, &r.name, &r.kind, &r.transport, &codecs, &r.override.SRTP, &r.override.TLS,
			&r.override.DTMF, &r.override.NAT); err != nil {
			return nil, err
		}
		r.override.Codecs = splitList(codecs)
		out[strconv.FormatInt(id, 10)] = r
	}
	return out, rows.Err()
}

func readTrunks(ctx context.Context, q store.Querier) (map[string]trunkRow, error) {
	rows, err := q.Query(ctx, `SELECT t.id, t.name, t.template_id, t.transport, t.settings,
		COALESCE(m.codecs, ''), COALESCE(m.srtp, ''), COALESCE(m.tls, ''), COALESCE(m.dtmf, ''), COALESCE(m.nat, '')
		FROM trunks t LEFT JOIN trunk_media m ON m.trunk_id = t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]trunkRow{}
	for rows.Next() {
		var id int64
		var r trunkRow
		var settings, codecs string
		if err := rows.Scan(&id, &r.name, &r.template, &r.transport, &settings, &codecs, &r.override.SRTP, &r.override.TLS,
			&r.override.DTMF, &r.override.NAT); err != nil {
			return nil, err
		}
		r.override.Codecs = splitList(codecs)
		r.ownCodecs = r.template != "generic" || strings.Contains(strings.ReplaceAll(settings, " ", ""), `"codecs":["`)
		out[strconv.FormatInt(id, 10)] = r
	}
	return out, rows.Err()
}

// Part is the pbx.Part of the media settings. Add it after core calling,
// presence and bridges, and before the music on hold parts.
type Part struct {
	DB     *store.DB
	Sealer Sealer
}

var _ pbx.Part = Part{}

// Fill applies the settings to the devices and trunks already in the
// model and sets the server's STUN, TURN, ICE candidates and tone zone.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	s, err := Load(ctx, p.DB, p.Sealer)
	if err != nil {
		return err
	}
	sys := &m.Asterisk.System
	sys.STUNServer = s.STUNServer
	sys.TURNServer, sys.TURNUsername, sys.TURNPassword = "", "", ""
	if s.TURNUsername != "" {
		sys.TURNServer, sys.TURNUsername, sys.TURNPassword = s.TURNServer, s.TURNUsername, s.TURNPassword
	}
	sys.ICEHostCandidates = nil
	for _, h := range s.ICEHostCandidates {
		sys.ICEHostCandidates = append(sys.ICEHostCandidates, astconf.ICEHostCandidate{Local: h.Local, Public: h.Public, KeepLocal: h.KeepLocal})
	}
	sys.ToneZone = ToneZone(ctx, p.DB, s)
	devices, err := readDevices(ctx, p.DB)
	if err != nil {
		return err
	}
	trunks, err := readTrunks(ctx, p.DB)
	if err != nil {
		return err
	}
	for _, h := range apply(&m.Asterisk, s, devices, trunks) {
		logging.Logf("media", "WARN: %s %s (%s) takes emergency calls only: %s", h.Target, h.ID, h.Name, h.Reason)
	}
	return nil
}

// apply applies the settings to the devices and trunks of cfg and names
// what it held to emergency calls. Bridges keep their own codecs and SRTP
// (package bridges), and devices and trunks the store does not know stay
// as they are.
func apply(cfg *astconf.Config, s Settings, devices map[string]deviceRow, trunks map[string]trunkRow) []Held {
	var held []Held
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		row, ok := devices[d.ID]
		if !ok {
			continue
		}
		try := *d
		if reason := ApplyDevice(&try, s.Profile(row.kind).Over(row.override)); reason != "" {
			d.EmergencyOnly = true
			held = append(held, Held{Target: OverrideDevice, ID: d.ID, Name: row.name, Reason: reason})
			continue
		}
		*d = try
	}
	trunkDefault := s.Profile(TargetTrunk)
	for i := range cfg.Trunks {
		t := &cfg.Trunks[i]
		row, ok := trunks[t.ID]
		if !ok {
			continue
		}
		try := *t
		codecs := !row.ownCodecs || len(row.override.Codecs) > 0
		if reason := ApplyTrunk(&try, trunkDefault.Over(row.override), codecs); reason != "" {
			// Every trunk that is on is part of the emergency route, so it
			// stays in Asterisk as it is; the engine gives it no other
			// call (Restrictions).
			held = append(held, Held{Target: OverrideTrunk, ID: t.ID, Name: row.name, Reason: reason})
			continue
		}
		*t = try
	}
	return held
}

// HeldNow names the devices and trunks the settings hold to emergency
// calls, read from the store.
func HeldNow(ctx context.Context, q store.Querier, s Settings) ([]Held, error) {
	devices, err := readDevices(ctx, q)
	if err != nil {
		return nil, err
	}
	trunks, err := readTrunks(ctx, q)
	if err != nil {
		return nil, err
	}
	var cfg astconf.Config
	for id, d := range devices {
		// The transport the device runs on, as core calling writes it
		cfg.Devices = append(cfg.Devices, astconf.Device{ID: id, Transport: astconf.Transport(transport(d.transport, s.Offer)),
			WebRTC: d.transport == string(astconf.TransportWS)})
	}
	for id, t := range trunks {
		cfg.Trunks = append(cfg.Trunks, astconf.Trunk{ID: id, Transport: astconf.Transport(t.transport)})
	}
	held := apply(&cfg, s, devices, trunks)
	if held == nil {
		held = []Held{}
	}
	slices.SortFunc(held, func(a, b Held) int {
		if a.Target != b.Target {
			return strings.Compare(a.Target, b.Target)
		}
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return held, nil
}

// Restrictions keeps the devices and trunks held to emergency calls for
// the call engine: Directory does not ring such a device, and Routing
// takes every call but emergency calls off such a trunk. It reads the
// store in the background after each change (Reload), so the engine never
// waits for the database.
type Restrictions struct {
	db     *store.DB
	sealer Sealer

	mu      sync.Mutex
	devices map[string]bool
	trunks  map[string]bool
	gen     int
	loading bool
	again   bool
}

// NewRestrictions reads the restrictions once.
func NewRestrictions(ctx context.Context, db *store.DB, sealer Sealer) *Restrictions {
	r := &Restrictions{db: db, sealer: sealer}
	r.load(ctx)
	return r
}

// Reload reads them again in the background.
func (r *Restrictions) Reload() {
	r.mu.Lock()
	if r.loading {
		r.again = true
		r.mu.Unlock()
		return
	}
	r.loading = true
	r.mu.Unlock()
	go func() {
		for {
			r.load(context.Background())
			r.mu.Lock()
			if !r.again {
				r.loading = false
				r.mu.Unlock()
				return
			}
			r.again = false
			r.mu.Unlock()
		}
	}()
}

func (r *Restrictions) load(ctx context.Context) {
	s, err := Load(ctx, r.db, r.sealer)
	if err == nil {
		var held []Held
		if held, err = HeldNow(ctx, r.db, s); err == nil {
			devices, trunks := map[string]bool{}, map[string]bool{}
			for _, h := range held {
				if h.Target == OverrideDevice {
					devices[h.ID] = true
				} else {
					trunks[h.ID] = true
				}
			}
			r.mu.Lock()
			r.devices, r.trunks = devices, trunks
			r.gen++
			r.mu.Unlock()
			return
		}
	}
	logging.Logf("media", "WARN: the media settings could not be read; calls keep the last reading: %v", err)
}

// Device reports whether a device is held to emergency calls.
func (r *Restrictions) Device(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.devices[id]
}

// Directory hides the devices held to emergency calls from the engine's
// ringing.
func (r *Restrictions) Directory(dir engine.Directory) engine.Directory {
	return restrictedDirectory{dir, r}
}

type restrictedDirectory struct {
	engine.Directory
	r *Restrictions
}

func (d restrictedDirectory) Devices(ctx context.Context, extensionID string) ([]engine.Device, error) {
	list, err := d.Directory.Devices(ctx, extensionID)
	if err != nil {
		return list, err
	}
	return slices.DeleteFunc(list, func(dev engine.Device) bool { return d.r.Device(dev.ID) }), nil
}

// Routing takes every call but emergency calls off the trunks held to
// emergency calls.
func (r *Restrictions) Routing(src engine.RoutingSource) engine.RoutingSource {
	return &restrictedRouting{src: src, r: r}
}

type restrictedRouting struct {
	src engine.RoutingSource
	r   *Restrictions

	mu     sync.Mutex
	base   *engine.Routing
	gen    int
	cached *engine.Routing
}

func (rr *restrictedRouting) Routing(ctx context.Context) (*engine.Routing, error) {
	base, err := rr.src.Routing(ctx)
	if err != nil || base == nil {
		return base, err
	}
	rr.r.mu.Lock()
	trunks, gen := rr.r.trunks, rr.r.gen
	rr.r.mu.Unlock()
	rr.mu.Lock()
	defer rr.mu.Unlock()
	if rr.cached != nil && rr.base == base && rr.gen == gen {
		return rr.cached, nil
	}
	out := base
	if len(trunks) > 0 {
		cp := *base
		cp.Trunks = make(map[string]engine.Trunk, len(base.Trunks))
		for id, t := range base.Trunks {
			if trunks[id] {
				// Emergency calls skip these flags (engine.emergencyDecision).
				t.Inbound, t.Outbound = false, false
			}
			cp.Trunks[id] = t
		}
		out = &cp
	}
	rr.base, rr.gen, rr.cached = base, gen, out
	return out, nil
}

// PhoneEndpoints names, for each provisioned phone, or for the phones
// given, what the endpoints of its devices (its own and its DECT
// handsets') do under the offer: the transport, SRTP and codecs its files
// carry (#436, #2572). Taken before and after a change, the phones whose entry differs
// must fetch their files again (ChangedPhones). A phone stores the entry
// its last fetched file was written for (served_endpoint), so one whose
// entry differs from that has an old file (#2573).
func PhoneEndpoints(ctx context.Context, q store.Querier, offer astconf.Offer, phones ...int64) (map[string]string, error) {
	devices, err := readDevices(ctx, q)
	if err != nil {
		return nil, err
	}
	kinds, err := loadKinds(ctx, q)
	if err != nil {
		return nil, err
	}
	s := Settings{Kinds: kinds, Offer: &offer}
	query := `SELECT id, device_id FROM phones WHERE device_id IS NOT NULL
		UNION ALL SELECT phone_id, device_id FROM phone_handsets`
	var args []any
	if len(phones) > 0 {
		in, inArgs := store.In(phones)
		query = `SELECT id, device_id FROM phones WHERE device_id IS NOT NULL AND id IN ` + in + `
		UNION ALL SELECT phone_id, device_id FROM phone_handsets WHERE phone_id IN ` + in
		args = append(inArgs, inArgs...)
	}
	rows, err := q.Query(ctx, query+` ORDER BY 1, 2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var phone, device int64
		if err := rows.Scan(&phone, &device); err != nil {
			return nil, err
		}
		row, ok := devices[strconv.FormatInt(device, 10)]
		if !ok {
			continue
		}
		ep := endpointOf(row, s)
		out[strconv.FormatInt(phone, 10)] += strconv.FormatInt(device, 10) + ":" + ep.Transport + ":" + ep.SRTP + ":" + joinList(ep.Codecs) + ";"
	}
	return out, rows.Err()
}

// ChangedPhones lists the phones whose entry of PhoneEndpoints differs.
func ChangedPhones(before, after map[string]string) []string {
	var out []string
	for id, v := range after {
		if before[id] != v {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
