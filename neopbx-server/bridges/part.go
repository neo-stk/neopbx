package bridges

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// TrunkConfig is a bridge as Asterisk's trunk "trk-b<id>".
func TrunkConfig(b Bridge, password string) astconf.Trunk {
	t := astconf.Trunk{
		ID: b.TrunkID(), Transport: astconf.Transport(b.Transport), Codecs: slices.Clone(b.Codecs), SendPAI: true, Bridge: true,
		SRTP: b.SRTP == SRTPRequired, SRTPOptional: b.SRTP == SRTPOptional,
	}
	switch b.Mode {
	case ModeAccept:
		t.Mode, t.Password = astconf.TrunkPeer, password
	case ModeRegister:
		// The From user is the endpoint name the other server knows this
		// one by; the caller's number goes in P-Asserted-Identity.
		t.Mode, t.Host, t.Port, t.Username, t.Password, t.FromUser = astconf.TrunkRegister, b.Host, b.Port, b.Username, password, b.Username
	case ModeAddress:
		t.Mode, t.Host, t.Port = astconf.TrunkAddress, b.Host, b.Port
	}
	return t
}

// EngineTrunk is a bridge as the engine routes calls over it.
func EngineTrunk(b Bridge, serverID string) engine.Trunk {
	t := engine.Trunk{
		ID: b.TrunkID(), Name: b.Name, Enabled: b.Enabled, Inbound: b.Inbound, Outbound: b.Outbound, CallLimit: b.CallLimit,
		Connects:      b.Transport != string(astconf.TransportUDP),
		InboundSource: "request_uri",
		Bridge: &engine.BridgeLink{Prefix: b.Prefix, SendPrepend: b.SendPrepend, Exposed: b.Exposed, LocalID: serverID,
			MaxHops: b.MaxHops, Outside: b.OutsideCalls,
			OutsideLimits: engine.CallerLimits{Calls: b.OutsideCallLimit, DailyMinutes: b.OutsideDailyMinutes}},
	}
	if b.DepartmentID != nil {
		t.Departments = map[string]int{strconv.FormatInt(*b.DepartmentID, 10): 0}
	}
	return t
}

// Hint is what the keys of phones here follow for the numbers of the
// bridge's other side: those of the people who may call across. In
// multi-company mode a bridge without a department is nobody's.
func Hint(b Bridge, multi bool) (astconf.BridgeHint, bool) {
	h := astconf.BridgeHint{TrunkID: b.TrunkID(), Prefix: b.Prefix, Prepend: b.SendPrepend}
	if b.DepartmentID != nil {
		h.Department = strconv.FormatInt(*b.DepartmentID, 10)
	}
	return h, b.Outbound && b.Prefix != "" && strings.Trim(b.SendPrepend, "0123456789") == "" && (!multi || b.DepartmentID != nil)
}

// Part is the pbx.Part of bridges: every bridge that is on becomes a trunk
// in Asterisk's configuration. A bridge on a transport the server does
// not offer (TLS before a certificate is there) stays out with a warning.
// Add it after the Part of core calling.
type Part struct {
	DB     *store.DB
	Sealer Sealer
}

var _ pbx.Part = Part{}

// Fill adds the bridges' trunks.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	list, _, err := List(ctx, p.DB, 1000000, 0)
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, p.DB)
	if err != nil {
		return err
	}
	sys := m.Asterisk.System
	offered := map[string]bool{"udp": sys.UDP.Enabled, "tcp": sys.TCP.Enabled, "tls": sys.TLS.Enabled}
	for _, b := range list {
		if !b.Enabled {
			continue
		}
		if !offered[b.Transport] {
			logging.Logf("bridges", "WARN: %s is left out of Asterisk: the server does not offer %s", b, b.Transport)
			continue
		}
		password, err := Password(p.Sealer, b)
		if err != nil {
			logging.Logf("bridges", "WARN: %s is left out: its password does not open with this server's secret", b)
			continue
		}
		t := TrunkConfig(b, password)
		if t.IPv6() && !sys.ReachesIPv6(t.Transport) {
			logging.Logf("bridges", "WARN: %s is left out of Asterisk: it reaches the other server over IPv6, and SIP over IPv6 is off", b)
			continue
		}
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, t)
		if h, ok := Hint(b, multi); ok {
			m.Asterisk.BridgeHints = append(m.Asterisk.BridgeHints, h)
		}
	}
	return nil
}

// Routing adds the bridges to the routing data of another source, the
// call directory. It reads the bridges in the background after each
// change (Reload), so the engine never waits for the database; until the
// first reading it adds none.
type Routing struct {
	src engine.RoutingSource
	db  *store.DB

	mu      sync.Mutex
	trunks  []engine.Trunk
	base    *engine.Routing
	cached  *engine.Routing
	loading bool
	again   bool
}

var _ engine.RoutingSource = (*Routing)(nil)

// NewRouting returns the source and reads the bridges once.
func NewRouting(ctx context.Context, src engine.RoutingSource, db *store.DB) *Routing {
	r := &Routing{src: src, db: db}
	r.load(ctx)
	return r
}

// Reload reads the bridges again in the background; the server calls it
// after every change.
func (r *Routing) Reload() {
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

func (r *Routing) load(ctx context.Context) {
	trunks, err := engineTrunks(ctx, r.db)
	if err != nil {
		logging.Logf("bridges", "WARN: the bridges could not be read; calls keep the last reading: %v", err)
		return
	}
	r.mu.Lock()
	r.trunks, r.cached = trunks, nil
	r.mu.Unlock()
}

// engineTrunks reads every bridge as the engine routes over it.
func engineTrunks(ctx context.Context, db *store.DB) ([]engine.Trunk, error) {
	list, _, err := List(ctx, db, 1000000, 0)
	if err != nil {
		return nil, err
	}
	id, err := ServerID(ctx, db)
	if err != nil {
		return nil, err
	}
	trunks := make([]engine.Trunk, 0, len(list))
	for _, b := range list {
		trunks = append(trunks, EngineTrunk(b, id))
	}
	return trunks, nil
}

// AddTo returns base with the bridges as they are stored now, for the
// dry run of call routing, which must route as the engine does (#444).
func AddTo(ctx context.Context, db *store.DB, base *engine.Routing) (*engine.Routing, error) {
	if base == nil {
		return nil, nil
	}
	trunks, err := engineTrunks(ctx, db)
	if err != nil {
		return nil, err
	}
	return withTrunks(base, trunks), nil
}

func withTrunks(base *engine.Routing, trunks []engine.Trunk) *engine.Routing {
	out := *base
	out.Trunks = make(map[string]engine.Trunk, len(base.Trunks)+len(trunks))
	for id, t := range base.Trunks {
		out.Trunks[id] = t
	}
	for _, t := range trunks {
		out.Trunks[t.ID] = t
	}
	return &out
}

// Routing returns the source's routing with the bridges added.
func (r *Routing) Routing(ctx context.Context) (*engine.Routing, error) {
	base, err := r.src.Routing(ctx)
	if err != nil || base == nil {
		return base, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cached != nil && r.base == base {
		return r.cached, nil
	}
	r.base, r.cached = base, withTrunks(base, r.trunks)
	return r.cached, nil
}
