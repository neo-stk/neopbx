package astconf

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// requiredModules returns the modules the generated files depend on, without
// ".so" and sorted. modules.conf loads them with "require", and Validate
// refuses a config whose module list lacks one.
func requiredModules(cfg Config) []string {
	set := map[string]bool{}
	add := func(names ...string) {
		for _, n := range names {
			set[n] = true
		}
	}
	// SIP devices, the entry into Stasis and the failsafe.
	add("res_pjsip", "res_pjsip_session", "chan_pjsip", "res_pjsip_sdp_rtp",
		"res_pjsip_authenticator_digest", "res_pjsip_endpoint_identifier_user",
		"res_pjsip_registrar", "res_rtp_asterisk", "res_http_websocket",
		"res_stasis", "res_ari", "app_stasis", "pbx_config", "app_dial",
		"func_callerid", "res_musiconhold",
		// rewrite_contact, force_rport, local_net and the external
		// addresses do nothing without res_pjsip_nat; caller ID headers
		// (P-Asserted-Identity, trust_id_*) need res_pjsip_caller_id.
		"res_pjsip_nat", "res_pjsip_caller_id",
		// The failsafe's Dial bridges two channels, and its second try
		// reads the dialled number with REPLACE, SHIFT, FILTER, LEN and
		// REGEX. Its emergency route finds the next line in a Gosub and
		// picks the ring time with IF (#2264).
		"bridge_simple", "func_strings", "app_stack", "func_logic")
	if len(cfg.InboundFallback.DeviceIDs) > 0 || cfg.InboundFallback.Number != "" {
		// When the last emergency call was (mayBeCallBack)
		add("func_db")
	}
	if cfg.System.WebSocket {
		add("res_pjsip_transport_websocket")
	}
	if len(cfg.Emergency.Sounds.Refused) > 0 || len(cfg.Emergency.Sounds.NoRoute) > 0 {
		// The failsafe's prompts (#232)
		add("app_playback")
	}
	for _, t := range cfg.Trunks {
		add("res_pjsip_endpoint_identifier_ip")
		if t.Password != "" {
			add("res_pjsip_outbound_authenticator_digest")
		}
		if t.Mode == TrunkRegister {
			add("res_pjsip_outbound_registration")
		}
		if t.SRTP || t.SRTPOptional {
			add("res_srtp")
		}
		if t.T38 {
			add("res_pjsip_t38")
		}
		if t.SendPPI || t.LineInFrom {
			// The failsafe's emergency route sets the identity headers
			// with PJSIP_HEADER (FailsafePPIContext).
			add("res_pjsip_header_funcs")
		}
	}
	if cfg.InboundFallback.Number != "" {
		// The guard against a fallback number that forwards back here
		// (FailsafeLoopContext): the mark, the subroutine and its hangup
		// handler, and the calls it has up in Asterisk's database
		add("res_pjsip_header_funcs", "app_stack", "func_channel", "func_db")
	}
	if cfg.Fax.Enabled {
		// ReceiveFAX and SendFAX, the result's Gosub and hangup handler.
		add("res_fax", "res_fax_spandsp", "app_stack", "func_channel")
		// A sent fax's result in AstDB, for after a restart of the server
		add("func_db")
	}
	for _, d := range cfg.Devices {
		if d.SRTP || d.WebRTC {
			add("res_srtp")
		}
		if d.Video && d.WebRTC {
			// The fmtp parameters of VP8 and H.264 in the SDP (#396)
			add("res_format_attr_vp8", "res_format_attr_h264")
		}
		if d.T38 {
			add("res_pjsip_t38")
		}
		if d.Mailbox != "" {
			add("res_pjsip_mwi", "res_pjsip_mwi_body_generator", "res_mwi_external")
		}
	}
	// A subscription is refused when no module writes the body the phone
	// accepts: dialog-info for BLF keys, PIDF for presence.
	for _, h := range cfg.Hints {
		add("res_pjsip_pubsub", "res_pjsip_exten_state", "res_pjsip_dialog_info_body_generator")
		if h.Presence {
			add("func_presencestate", "res_pjsip_pidf_body_generator")
		}
		if h.CustomState {
			add("res_stasis_device_state")
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ParseModuleList reads a module list in the format of the Asterisk build's
// modules.txt: one module per line, with or without ".so", "#" starts a
// comment, blank lines are skipped. The result keeps the order of the file.
func ParseModuleList(r io.Reader) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		s := sc.Text()
		if i := strings.IndexByte(s, '#'); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		name := strings.TrimSuffix(s, ".so")
		if !reModule.MatchString(name) {
			return nil, fmt.Errorf("module list line %d: %q is not a module name", line, s)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("module list: %w", err)
	}
	return out, nil
}
