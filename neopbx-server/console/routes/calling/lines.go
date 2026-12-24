package calling

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The routes of the Lines pages (docs/lines.md): the state of every line
// a person sees in one answer, a line's connection test and what
// happened to it lately. The states come from package lines, as a
// trunk's status and the admin home read them.
func (h *handlers) registerLines() {
	d := h.d
	d.Router.Get("/api/trunks/states", h.trunkStates, d.RequirePermission("trunk.view"))
	d.Router.Post("/api/trunks/{id}/test", h.testTrunk, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/trunks/{id}/history", h.trunkHistory, d.RequirePermission("trunk.view"))
	d.Router.Get("/api/trunks/{id}/called-places", h.calledPlaces, d.RequirePermission("trunk.edit"))
}

func (h *handlers) lineReader() lines.Reader { return lines.Reader{PBX: h.d.PBX, Live: h.d.Live} }

// trunkStates answers the state of each trunk the person sees, as GET
// /api/trunks lists them.
func (h *handlers) trunkStates(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 500, 500)
	if !ok {
		return
	}
	items, total, err := calling.ListTrunks(r.Context(), h.d.Store, authn.Grants(r).Scope("trunk.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(h.lineReader().All(items), total, limit, offset))
}

// trunkTest is what a connection test found, with the line's address and
// its state afterwards.
type trunkTest struct {
	lines.Result
	Host      string      `json:"host"`
	Port      int         `json:"port"`
	Transport string      `json:"transport"`
	State     lines.State `json:"state"`
	// NATProblem is what is wrong with the external address or the local
	// networks for this line (astconf.NATProblem), "" for nothing; then
	// NATAddress is the address it is about, NATNetwork the local network
	// that holds the provider's, and ExternalAddress the one set.
	NATProblem      string `json:"nat_problem"`
	NATAddress      string `json:"nat_address"`
	NATNetwork      string `json:"nat_network"`
	ExternalAddress string `json:"external_address"`
}

// lineNAT checks the external address and the local networks for a line whose
// provider answers, and asks the provider where it sees the server when
// nothing here can tell.
func (h *handlers) lineNAT(ctx context.Context, id string, at astconf.Trunk, result string, out *trunkTest) {
	switch result {
	case lines.TestEngineOff, lines.TestEngineLost, lines.TestLineOff, lines.TestAddressUnknown:
		return
	}
	nat := h.d.PBX.CheckLineNAT(ctx, id)
	if nat.Behind && result != lines.TestNoAnswer {
		to := lines.Server{Host: at.Host, Port: at.Port, Transport: string(at.Transport), Bind: nat.Bind}
		if at.OutboundProxy != "" {
			to.Host, to.Port = at.OutboundProxy, at.OutboundProxyPort
		}
		if seen, err := lines.SeenAddress(ctx, to); err == nil {
			nat = nat.SeenAt(seen)
		}
	}
	if nat.Kind == "" {
		return
	}
	out.NATProblem, out.NATNetwork, out.ExternalAddress = nat.Kind, nat.Network, nat.External
	if nat.Address.IsValid() {
		out.NATAddress = nat.Address.String()
	}
}

// testTrunk tries a line's connection (lines.Test): the phone engine, the
// line being on, its provider's address, whether the provider answers an
// OPTIONS request, then for a line that signs in the sign-in, sent again
// now, waiting for the provider's answer up to lines.TestLimit. One test
// of a line runs at a time and tests are rate limited (lines.TestGate).
// While the line's last sign-in still waits for its answer, the test
// starts none (signInUnderWay).
func (h *handlers) testTrunk(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	at, err := lineAddress(t)
	if err != nil {
		fail(w, r, "config", err)
		return
	}
	if at.Mode != astconf.TrunkAddress && signInUnderWay(w, r, h.d.PBX.SignInUnderWay(r.Context(), engine.TrunkEndpointPrefix+idText(t.ID))) {
		return
	}
	rd := h.lineReader()
	done, err := h.tests.Start(idText(t.ID))
	var soon lines.TooSoon
	switch {
	case errors.Is(err, lines.ErrTestRunning):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.trunk_test_running", "trunk_test_running")
		return
	case errors.As(err, &soon):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(soon.RetryAfter.Seconds()))))
		routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.trunk_test_too_soon", "trunk_test_too_soon")
		return
	}
	defer done()
	probe := lines.Probe{
		Engine: rd.Engine(), Enabled: t.Enabled, Registers: at.Mode != astconf.TrunkAddress, Host: at.Host,
		Transport: string(at.Transport),
		Resolve: func(ctx context.Context, host, transport string) error {
			return lines.ResolveAddress(ctx, net.DefaultResolver, host, transport)
		},
	}
	if h.d.PBX != nil {
		probe = lines.ServiceProbe(probe, h.d.PBX, engine.TrunkEndpointPrefix+idText(t.ID))
	}
	ctx, cancel := context.WithTimeout(r.Context(), lines.MaxTestTime)
	defer cancel()
	res, err := lines.Test(ctx, probe)
	if signInUnderWay(w, r, err) {
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "test", err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "trunk.connection_tested", TargetType: "trunk", TargetID: idText(t.ID),
			Details: map[string]any{"name": t.Name, "result": res.Result}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	out := trunkTest{Result: res, Host: at.Host, Port: at.Port, Transport: string(at.Transport), State: rd.Of(t)}
	h.lineNAT(ctx, idText(t.ID), at, res.Result, &out)
	kit.OK(w, r, out)
}

// signInUnderWay answers 409 trunk_sign_in_under_way, with Retry-After,
// when err says the line's last sign-in still waits for its answer
// (pbx.SignInUnderWay, #1867), and says whether it did.
func signInUnderWay(w http.ResponseWriter, r *http.Request, err error) bool {
	var under pbx.SignInUnderWay
	if !errors.As(err, &under) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(under.RetryAfter.Seconds()))))
	routeutil.Fail(w, r, http.StatusConflict, "api_errors.trunk_sign_in_under_way", "trunk_sign_in_under_way")
	return true
}

// addressPassword stands in for a line's password where only its address
// is wanted: a provider's template refuses to build a line without one, and
// the address does not depend on it.
const addressPassword = "address-only"

// lineAddress is the line as Asterisk gets it, for its address, mode and
// transport; the password in it is not the line's.
func lineAddress(t calling.Trunk) (astconf.Trunk, error) {
	at, _, err := calling.TrunkConfig(t, addressPassword, nil)
	return at, err
}

// calledPlace is what the places of the called number carried on one of a
// line's last inbound calls (engine.CalledPlaces).
type calledPlace struct {
	At          httpx.Time `json:"at"`
	Request     string     `json:"request"`
	To          string     `json:"to"`
	CalledParty string     `json:"called_party"`
	Header      string     `json:"header"`
	HeaderValue string     `json:"header_value"`
	Used        string     `json:"used"`
}

// calledPlaces answers what the request, To and P-Called-Party-ID (and the
// header the line reads, when it reads one) carried on the line's last
// inbound calls since the server started, newest first, so an admin sees
// where the provider puts the full number. To may hold the provider
// account's name, half of its sign-in, so only trunk.edit for every
// department sees it, as for the account itself (hideLogin).
func (h *handlers) calledPlaces(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 10, 10)
	if !ok {
		return
	}
	var all []engine.CalledPlaces
	if rd := h.d.PBX; rd != nil {
		if eng := rd.Engine(); eng != nil {
			all = eng.CalledPlaces(idText(t.ID))
		}
	}
	items := []calledPlace{}
	for i, p := range all {
		if i < offset || len(items) >= limit {
			continue
		}
		items = append(items, calledPlace{At: httpx.TimeOf(p.At), Request: p.Request, To: p.To, CalledParty: p.CalledParty,
			Header: p.Header, HeaderValue: p.HeaderValue, Used: p.Used})
	}
	kit.OK(w, r, kit.Page[calledPlace]{Items: items, Total: len(all), Limit: limit, Offset: offset})
}

// trunkEvent is one change of a line's state the event log holds.
type trunkEvent struct {
	At httpx.Time `json:"at"`
	// State is up or down.
	State string `json:"state"`
	// Registration is Asterisk's word for the sign-in then.
	Registration string `json:"registration"`
	// Reason is why the line went down, by the rule of its state
	// (lines.DownReason): rejected, unreachable or not_registered; "" for
	// up.
	Reason string `json:"reason"`
}

// trunkHistory answers the line's changes of state, newest first.
func (h *handlers) trunkHistory(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.view")
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 10, 100)
	if !ok {
		return
	}
	f := eventlog.Filter{Codes: []string{eventlog.CodeTrunkUp, eventlog.CodeTrunkDown}, DetailKey: "trunk_id", DetailValue: idText(t.ID)}
	list, total, err := eventlog.List(r.Context(), h.d.Store, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "history", err)
		return
	}
	items := make([]trunkEvent, 0, len(list))
	for _, e := range list {
		ev := trunkEvent{At: e.At, State: lines.StateUp, Registration: e.Details["registration"]}
		if e.Code == eventlog.CodeTrunkDown {
			var reachable *bool
			if v, err := strconv.ParseBool(e.Details["reachable"]); err == nil {
				reachable = &v
			}
			ev.State, ev.Reason = lines.StateDown, lines.DownReason(ev.Registration, reachable)
		}
		items = append(items, ev)
	}
	kit.OK(w, r, page(items, total, limit, offset))
}
