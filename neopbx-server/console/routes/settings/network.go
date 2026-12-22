package settings

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The saved keys of the network settings (docs/pbx-link.md).
const (
	keySIPPort         = "sip.port"
	keySIPTLSPort      = "sip.tls_port"
	keyRTPStart        = "rtp.port_start"
	keyRTPEnd          = "rtp.port_end"
	keyExternalAddress = "nat.external_address"
	keyLocalNetworks   = "nat.local_networks"
	keySIPIPv6         = "sip.ipv6"
)

// Network is Settings › Network as the API answers it. The SIP ports and
// the NAT settings are in Asterisk's transports, which it reads only at
// its start: a change needs a restart of Asterisk. The audio ports apply
// to new calls after the reload the save brings.
type Network struct {
	SIPPort                int      `json:"sip_port"`
	SIPTLSPort             int      `json:"sip_tls_port"`
	RTPPortStart           int      `json:"rtp_port_start"`
	RTPPortEnd             int      `json:"rtp_port_end"`
	SIPIPv6                string   `json:"sip_ipv6"`
	ExternalAddress        string   `json:"external_address"`
	LocalNetworks          []string `json:"local_networks"`
	AutomaticLocalNetworks []string `json:"automatic_local_networks"`
}

func networkOf(cfg *config.Config) Network {
	n := Network{
		SIPPort: cfg.SIPPort, SIPTLSPort: cfg.SIPTLSPort, RTPPortStart: cfg.RTPPortStart, RTPPortEnd: cfg.RTPPortEnd,
		SIPIPv6: cfg.SIPIPv6, ExternalAddress: cfg.ExternalAddress, LocalNetworks: append([]string{}, cfg.LocalNetworks...),
	}
	return n
}

// NetworkSaved is the answer of a save: the settings, and what the apply
// of Asterisk's configuration that followed did; null when the server runs
// without Asterisk.
type NetworkSaved struct {
	Settings Network       `json:"settings"`
	Apply    *NetworkApply `json:"apply"`
}

// NetworkApply is what the apply after a save did.
type NetworkApply struct {
	RestartNeeded bool        `json:"restart_needed"`
	RestartFiles  []string    `json:"restart_files"`
	Error         *applyError `json:"error"`
}

type applyError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *handlers) network(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.current(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "network settings", err)
		return
	}
	out := networkOf(cfg)
	out.AutomaticLocalNetworks = link.SystemConfig(cfg, "", nil).System.AutomaticLocalNetworks()
	kit.OK(w, r, out)
}

// checkNetwork names the first value that does not read: the key of its
// text, the code and the text's values.
func (h *handlers) checkNetwork(cfg *config.Config, n Network) (key, code string, vars kit.Vars) {
	// Asterisk runs without any capability, so it cannot listen on a port
	// below 1024 (#218)
	port := func(p int) bool { return p >= 1024 && p <= 65535 }
	switch {
	case !port(n.SIPPort):
		return "api_errors.network_sip_port_invalid", "sip_port_invalid", nil
	case !port(n.SIPTLSPort):
		return "api_errors.network_tls_port_invalid", "sip_tls_port_invalid", nil
	case n.SIPPort == n.SIPTLSPort:
		return "api_errors.network_ports_same", "ports_same", nil
	case n.RTPPortStart < 1024 || n.RTPPortEnd > 65535 || n.RTPPortStart >= n.RTPPortEnd:
		return "api_errors.network_rtp_invalid", "rtp_range_invalid", nil
	}
	// The ports the console and Asterisk's HTTP server take (the start's
	// port check refuses them too)
	for _, p := range []int{n.SIPPort, n.SIPTLSPort} {
		if p == cfg.Port || p == cfg.ARIPort {
			return "api_errors.network_port_taken", "port_taken", kit.Vars{"port": strconv.Itoa(p)}
		}
	}
	// SIP over UDP and the audio ports share the protocol: a SIP port in
	// the audio range would make Asterisk give it to a call
	for _, p := range []int{n.SIPPort, n.SIPTLSPort} {
		if p >= n.RTPPortStart && p <= n.RTPPortEnd {
			return "api_errors.network_port_in_rtp", "port_in_rtp_range", kit.Vars{"port": strconv.Itoa(p)}
		}
	}
	if !slices.Contains([]string{"off", "auto", "on"}, n.SIPIPv6) {
		return "api_errors.network_ipv6_invalid", "sip_ipv6_invalid", nil
	}
	if n.ExternalAddress != "" && !hostOrIP(n.ExternalAddress) {
		return "api_errors.network_external_invalid", "external_address_invalid", nil
	}
	if n.ExternalAddress != "" {
		external, _ := netip.ParseAddr(n.ExternalAddress)
		bind, _ := netip.ParseAddr(cfg.SIPBind)
		if external.Is6() || bind.Is6() {
			return "api_errors.network_external_ipv4", "external_address_requires_ipv4", nil
		}
	}
	for _, net := range n.LocalNetworks {
		if _, err := netip.ParsePrefix(net); err != nil {
			return "api_errors.network_local_invalid", "local_network_invalid", kit.Vars{"value": net}
		}
	}
	return "", "", nil
}

// hostOrIP reports an IP address or a DNS host name.
func hostOrIP(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	if len(s) > 253 || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return net.ParseIP(s) == nil
}

// linesLost names the lines and bridges in use that reach their provider or
// the other server over IPv6 with the settings now and no longer with next.
func (h *handlers) linesLost(ctx context.Context, now, next astconf.System) ([]string, error) {
	var out []string
	check := func(name string, t astconf.Trunk) {
		if t.IPv6() && now.ReachesIPv6(t.Transport) && !next.ReachesIPv6(t.Transport) {
			out = append(out, name)
		}
	}
	trunks, _, err := calling.ListTrunks(ctx, h.d.Store, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, t := range trunks {
		// A trunk whose settings do not read is not in Asterisk anyway
		if at, _, err := calling.TrunkConfig(t, "", nil); err == nil && t.Enabled {
			check(t.Name, at)
		}
	}
	list, _, err := bridges.List(ctx, h.d.Store, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		if b.Enabled {
			check(b.Name, bridges.TrunkConfig(b, ""))
		}
	}
	return out, nil
}

func (h *handlers) saveNetwork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SIPPort         *int      `json:"sip_port"`
		SIPTLSPort      *int      `json:"sip_tls_port"`
		RTPPortStart    *int      `json:"rtp_port_start"`
		RTPPortEnd      *int      `json:"rtp_port_end"`
		SIPIPv6         *string   `json:"sip_ipv6"`
		ExternalAddress *string   `json:"external_address"`
		LocalNetworks   *[]string `json:"local_networks"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	cfg, err := h.current(ctx)
	if err != nil {
		routeutil.Internal(w, r, "network settings", err)
		return
	}
	old := networkOf(cfg)
	next := old
	next.LocalNetworks = append([]string{}, old.LocalNetworks...)
	for _, f := range []struct {
		dst *int
		v   *int
	}{{&next.SIPPort, in.SIPPort}, {&next.SIPTLSPort, in.SIPTLSPort}, {&next.RTPPortStart, in.RTPPortStart}, {&next.RTPPortEnd, in.RTPPortEnd}} {
		if f.v != nil {
			*f.dst = *f.v
		}
	}
	if in.SIPIPv6 != nil {
		next.SIPIPv6 = *in.SIPIPv6
	}
	if in.ExternalAddress != nil {
		next.ExternalAddress = strings.TrimSpace(*in.ExternalAddress)
	}
	if in.LocalNetworks != nil {
		next.LocalNetworks = []string{}
		for _, n := range *in.LocalNetworks {
			if n = strings.TrimSpace(n); n != "" && !slices.Contains(next.LocalNetworks, n) {
				next.LocalNetworks = append(next.LocalNetworks, n)
			}
		}
	}
	if key, code, vars := h.checkNetwork(cfg, next); key != "" {
		fail(w, r, http.StatusBadRequest, key, code, vars)
		return
	}
	// A server bound to one address has no second transport on IPv6 (#278):
	// a change that could do nothing is refused with the reason
	if next.SIPIPv6 != old.SIPIPv6 && next.SIPIPv6 != "off" && cfg.SIPBind != "" {
		fail(w, r, http.StatusBadRequest, "api_errors.network_ipv6_one_address", "sip_ipv6_one_address", kit.Vars{"address": cfg.SIPBind})
		return
	}
	// A new range must leave out the port browsers never send to. A range
	// that holds it already stays as it is until it is changed, and Admin
	// Home asks for that change.
	rangeChanged := next.RTPPortStart != old.RTPPortStart || next.RTPPortEnd != old.RTPPortEnd
	if rangeChanged && config.RTPRangeHoldsBlockedPort(next.RTPPortStart, next.RTPPortEnd) {
		fail(w, r, http.StatusBadRequest, "api_errors.network_rtp_blocked_port", "rtp_range_holds_blocked_port", nil)
		return
	}
	// A new range stays apart from the meetings' ports (#2257): their media
	// range and, with dial-in, LiveKit SIP's RTP ports beside it. The
	// server refuses such settings at its next start otherwise.
	if m := cfg.Meetings; rangeChanged && m.On {
		ranges := [][2]int{{m.RTCPortStart, m.RTCPortEnd}}
		if m.DialIn {
			ranges = append(ranges, [2]int{m.SIPRTPStart, m.SIPRTPEnd})
		}
		for _, rg := range ranges {
			if next.RTPPortStart <= rg[1] && rg[0] <= next.RTPPortEnd {
				fail(w, r, http.StatusBadRequest, "api_errors.network_rtp_meetings_overlap", "rtp_range_meetings_overlap", kit.Vars{"start": rg[0], "end": rg[1]})
				return
			}
		}
	}
	// A new range must carry the calls the trunks' and bridges' limits
	// allow at once (decision P96); one already too small stays until it
	// changes, and Admin Home names it.
	if rangeChanged {
		limits, err := calling.CallLimitsTotal(r.Context(), h.d.Store, 0, 0)
		if err != nil {
			routeutil.Internal(w, r, "call limits", err)
			return
		}
		if carried := config.RTPCallsCarried(next.RTPPortStart, next.RTPPortEnd); carried < limits {
			fail(w, r, http.StatusBadRequest, "api_errors.network_rtp_too_small", "rtp_range_too_small", kit.Vars{"calls": carried, "limits": limits})
			return
		}
	}
	// The last word is the configuration writer's: the system part of
	// Asterisk's configuration must pass its check.
	try := *cfg
	try.SIPPort, try.SIPTLSPort, try.RTPPortStart, try.RTPPortEnd = next.SIPPort, next.SIPTLSPort, next.RTPPortStart, next.RTPPortEnd
	try.SIPIPv6 = next.SIPIPv6
	try.ExternalAddress, try.LocalNetworks = next.ExternalAddress, next.LocalNetworks
	model := link.SystemConfig(&try, strings.Repeat("0", 64), link.Modules())
	if err := astconf.Validate(model); err != nil {
		var ve astconf.ValidationError
		if !errors.As(err, &ve) {
			routeutil.Internal(w, r, "network settings", err)
			return
		}
		fail(w, r, http.StatusBadRequest, "api_errors.network_invalid", "network_invalid", nil)
		return
	}
	// A line or bridge at an IPv6 address would drop out of Asterisk with
	// only a line in the log (#2667)
	if next.SIPIPv6 != old.SIPIPv6 {
		lost, err := h.linesLost(ctx, link.SystemConfig(cfg, "", nil).System, model.System)
		if err != nil {
			routeutil.Internal(w, r, "lines over IPv6", err)
			return
		}
		if len(lost) > 0 {
			fail(w, r, http.StatusConflict, "api_errors.network_ipv6_lines", "sip_ipv6_lines", kit.Vars{"lines": strings.Join(lost, ", ")})
			return
		}
	}
	changed := map[string]any{}
	var rows [][2]string
	add := func(name, key string, was, now any, text string) {
		if was != now {
			changed[name] = now
			rows = append(rows, [2]string{key, text})
		}
	}
	add("sip_port", keySIPPort, old.SIPPort, next.SIPPort, strconv.Itoa(next.SIPPort))
	add("sip_tls_port", keySIPTLSPort, old.SIPTLSPort, next.SIPTLSPort, strconv.Itoa(next.SIPTLSPort))
	add("rtp_port_start", keyRTPStart, old.RTPPortStart, next.RTPPortStart, strconv.Itoa(next.RTPPortStart))
	add("rtp_port_end", keyRTPEnd, old.RTPPortEnd, next.RTPPortEnd, strconv.Itoa(next.RTPPortEnd))
	// The range is saved whole: a saved port that loads as another value (the
	// old default's start 10000 loads as 10082) must not come back next to
	// a new other end, as a range that holds 10080.
	if rangeChanged && old.RTPPortStart == next.RTPPortStart {
		rows = append(rows, [2]string{keyRTPStart, strconv.Itoa(next.RTPPortStart)})
	}
	if rangeChanged && old.RTPPortEnd == next.RTPPortEnd {
		rows = append(rows, [2]string{keyRTPEnd, strconv.Itoa(next.RTPPortEnd)})
	}
	add("sip_ipv6", keySIPIPv6, old.SIPIPv6, next.SIPIPv6, next.SIPIPv6)
	add("external_address", keyExternalAddress, old.ExternalAddress, next.ExternalAddress, next.ExternalAddress)
	add("local_networks", keyLocalNetworks, strings.Join(old.LocalNetworks, ","), strings.Join(next.LocalNetworks, ","), strings.Join(next.LocalNetworks, ","))
	next.AutomaticLocalNetworks = model.System.AutomaticLocalNetworks()
	out := NetworkSaved{Settings: next}
	if len(changed) > 0 {
		now := h.now()
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			for _, row := range rows {
				if err := setConfig(ctx, tx, row[0], row[1], now); err != nil {
					return err
				}
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.network_changed", TargetType: "settings",
				TargetID: "network", Details: changed})
		})
		if err != nil {
			routeutil.Internal(w, r, "network settings", err)
			return
		}
		h.changed()
	}
	// Apply now, so the answer can say whether Asterisk needs a restart.
	if h.d.PBX != nil {
		res, err := h.d.PBX.Apply(ctx)
		out.Apply = &NetworkApply{RestartFiles: []string{}}
		var ae *link.ApplyError
		switch {
		case errors.As(err, &ae):
			out.Apply.Error = &applyError{Code: ae.Code, Message: pbxroutes.ApplyErrorText(r, ae.Code)}
		case err != nil:
			out.Apply.Error = &applyError{Code: "busy", Message: kit.T(r, "api_errors.pbx_busy", nil)}
		default:
			out.Apply.RestartNeeded = res.RestartNeeded
			out.Apply.RestartFiles = append(out.Apply.RestartFiles, res.RestartFiles...)
		}
		// A restart still owed from an earlier save counts too
		if st := h.d.PBX.Status(ctx); st.Restart.Needed && !out.Apply.RestartNeeded {
			out.Apply.RestartNeeded = true
			out.Apply.RestartFiles = append([]string{}, st.Restart.Files...)
		}
	}
	kit.OK(w, r, out)
}
