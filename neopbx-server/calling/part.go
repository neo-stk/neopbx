package calling

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Part is the pbx.Part of core calling: it adds the devices, trunks,
// hints, emergency route and inbound fallback to Asterisk's
// configuration, and the extensions and devices to the engine's model.
// It writes the directory's reading that includes every change made
// before the apply (Directory.Fresh), so Asterisk and the engine know the
// same devices.
type Part struct{ s *Store }

var _ pbx.Part = Part{}

// Part returns the store's pbx.Part.
func (s *Store) Part() Part { return Part{s: s} }

// Fill adds core calling's data to the model.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	view, err := p.s.Directory().Fresh(ctx)
	if err != nil {
		return err
	}
	pm := view.snap.model
	sys := m.Asterisk.System
	offered := func(t astconf.Transport) bool {
		switch t {
		case astconf.TransportUDP:
			return sys.UDP.Enabled
		case astconf.TransportTCP:
			return sys.TCP.Enabled
		case astconf.TransportTLS:
			return sys.TLS.Enabled
		case astconf.TransportWS:
			return sys.WebSocket
		}
		return false
	}
	// A trunk on a transport the server does not offer (TLS before a
	// certificate is there) stays out, so the rest still applies. A
	// device runs on one the server offers instead (#2573): TLS only
	// once the running Asterisk has the listener, which it builds when
	// it starts. The offer becomes the store's when Asterisk took this
	// configuration (Store.Applied).
	offer := sys.Offers()
	offer.TLS = offer.TLS && pbx.ServesTLS(ctx)
	offer.NoOpus = !pbx.HasOpus(ctx)
	m.DeviceOffer = &offer
	trunks := map[string]astconf.Trunk{}
	for _, t := range pm.trunks {
		if !offered(t.Transport) {
			logging.Logf("calling", "WARN: trunk %s is left out of Asterisk: the server does not offer %s", t.ID, t.Transport)
			continue
		}
		if t.IPv6() && !sys.ReachesIPv6(t.Transport) {
			logging.Logf("calling", "WARN: trunk %s is left out of Asterisk: it reaches its provider over IPv6, and SIP over IPv6 is off", t.ID)
			continue
		}
		if t.BulkRegistration && !pbx.BulkRegistration(ctx) {
			// It signs in for its one number until Asterisk is updated, as
			// every line did before: Asterisk would drop the whole
			// registration over an option it does not know.
			logging.Logf("calling", "WARN: trunk %s signs in for one number only, not for its whole block: this Asterisk is older than the server expects", t.ID)
			t.BulkRegistration = false
		}
		trunks[t.ID] = t
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, t)
	}
	devices := map[string]bool{}
	var moved []string
	for _, d := range pm.devices {
		// A device is never left out for its transport: one set to TLS
		// runs on UDP (else TCP) while SIP over TLS is not offered, and
		// its phone's file says the same (mediaconf.DeviceEndpoint). The
		// media part then holds it to emergency calls when it requires
		// TLS or SRTP, as for any device on a transport without TLS.
		if t := offer.DeviceTransport(d.Transport); t != d.Transport {
			moved = append(moved, d.ID)
			d.Transport = t
		}
		if !offered(d.Transport) {
			logging.Logf("calling", "WARN: device %s is left out of Asterisk: the server does not offer %s", d.ID, d.Transport)
			continue
		}
		d.EmergencyRoute = offeredHops(d.EmergencyRoute, trunks)
		devices[d.ID] = true
		if change, ok := pm.logins[d.ID]; ok {
			m.LoginChanges = append(m.LoginChanges, change)
			m.AdvanceLogins = p.advanceLogins
			if change.Phase == "publish" {
				m.PublicationsCurrent = p.publicationsCurrent
			}
		}
		m.Asterisk.Devices = append(m.Asterisk.Devices, d)
	}
	if len(moved) > 0 {
		logging.Logf("calling", "WARN: %d devices set to TLS run on another transport until Asterisk has SIP over TLS: %s", len(moved), strings.Join(moved[:min(len(moved), 10)], ", "))
	}
	for _, h := range pm.hints {
		var ids []string
		for _, id := range h.DeviceIDs {
			if devices[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			h.DeviceIDs = ids
			m.Asterisk.Hints = append(m.Asterisk.Hints, h)
		}
	}
	// The failsafe's sounds come from the prompts' part (#232), before
	// or after this one
	sounds := m.Asterisk.Emergency.Sounds
	m.Asterisk.Emergency = pm.emergency
	m.Asterisk.Emergency.Sounds = sounds
	m.Asterisk.Emergency.Route = offeredHops(pm.emergency.Route, trunks)
	m.Asterisk.InboundFallback = pm.fallback
	var fb []string
	for _, id := range pm.fallback.DeviceIDs {
		if devices[id] {
			fb = append(fb, id)
		}
	}
	m.Asterisk.InboundFallback.DeviceIDs = fb
	if pm.fallback.Number != "" {
		if m.Asterisk.InboundFallback.Mark, err = p.s.failsafeMark(ctx); err != nil {
			return err
		}
	}
	if len(pm.blocks.Patterns) > 0 {
		bl := pm.blocks
		bl.Patterns = slices.Clone(bl.Patterns)
		bl.TrunksWithoutPlus = nil
		for _, id := range pm.blocks.TrunksWithoutPlus {
			if _, ok := trunks[id]; ok {
				bl.TrunksWithoutPlus = append(bl.TrunksWithoutPlus, id)
			}
		}
		m.Asterisk.InboundFallback.Blocks = bl
	}
	m.Extensions = append(m.Extensions, pm.extensions...)
	m.Devices = append(m.Devices, pm.engDevs...)
	return nil
}

func (p Part) publicationsCurrent(ctx context.Context, changes []pbx.LoginChange) bool {
	rows, err := p.s.db.Query(ctx, `SELECT id, login_generation FROM devices WHERE login_change = 'publish'`)
	if err != nil {
		return false
	}
	current := make(map[string]int64)
	for rows.Next() {
		var id, generation int64
		if err := rows.Scan(&id, &generation); err != nil {
			rows.Close()
			return false
		}
		current[idText(id)] = generation
	}
	if rows.Close() != nil || rows.Err() != nil {
		return false
	}
	for _, change := range changes {
		if change.Phase == "publish" {
			if generation, ok := current[change.DeviceID]; !ok || generation != change.Generation {
				p.s.Directory().Invalidate()
				return false
			}
		}
	}
	return true
}

func (p Part) advanceLogins(ctx context.Context, changes []pbx.LoginChange) error {
	defer p.s.Directory().Invalidate()
	return p.s.db.InTx(ctx, func(tx *store.Tx) error {
		for _, change := range changes {
			next := ""
			if change.Phase == "retire" {
				next = "publish"
			}
			result, err := tx.Exec(ctx, `UPDATE devices SET login_change = ? WHERE id = ? AND login_generation = ? AND login_change = ?`,
				next, change.DeviceID, change.Generation, change.Phase)
			if err != nil {
				return err
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.New("device changed during login retirement")
			}
		}
		return nil
	})
}

// offeredHops keeps the hops of an emergency route whose trunk went into
// the configuration, in the order the route has them, which is the
// engine's (engine.Routing.EmergencyOrder): the trunks an admin chose
// first, then the trunks that can carry the caller ID before those that
// cannot (decision P42), and in multi-company mode the company's own
// trunks before other companies' (decision P71). At most
// astconf.MaxEmergencyHops lines stay. A line with a second server gets
// that server's hop right after its own, as the engine tries it (#213),
// while room is left under the cap: every line comes before any second
// server, the earliest lines' second servers first.
func offeredHops(route []astconf.EmergencyHop, trunks map[string]astconf.Trunk) []astconf.EmergencyHop {
	var lines []astconf.EmergencyHop
	for _, hop := range route {
		if _, ok := trunks[hop.TrunkID]; ok && !hop.Second && len(lines) < astconf.MaxEmergencyHops {
			lines = append(lines, hop)
		}
	}
	room := astconf.MaxEmergencyHops - len(lines)
	var out []astconf.EmergencyHop
	for _, hop := range lines {
		out = append(out, hop)
		if t := trunks[hop.TrunkID]; room > 0 && t.Second != nil && t.Mode != astconf.TrunkPeer {
			second := hop
			second.Second = true
			out = append(out, second)
			room--
		}
	}
	return out
}

// failsafeMarkKey keeps the server's failsafe mark in server_config.
const failsafeMarkKey = "calling.failsafe_mark"

// failsafeMark is the mark on the failsafe's calls to an outside fallback
// number (astconf.InboundFallback.Mark): random digits made once per server.
// The configuration writes it into Asterisk's dialplan, which has it while
// the server is down.
func (s *Store) failsafeMark(ctx context.Context) (string, error) {
	mark, ok, err := s.db.GetConfig(ctx, failsafeMarkKey)
	if err != nil || ok {
		return mark, err
	}
	var digits strings.Builder
	for range 20 {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		digits.WriteString(n.String())
	}
	if err := store.AddConfig(ctx, s.db, failsafeMarkKey, digits.String(), s.now()); err != nil {
		return "", err
	}
	mark, _, err = s.db.GetConfig(ctx, failsafeMarkKey)
	return mark, err
}
