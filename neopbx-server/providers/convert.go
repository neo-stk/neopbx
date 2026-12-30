package providers

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Inputs contains settings for one account. Supply DIDs in international
// format with a leading plus, and put the main number first.
type Inputs struct {
	ID        string
	Variant   string
	Transport string
	Login     string
	AuthLogin string
	Password  string
	Numbers   []string
	Domain    string
	Host      string
	Proxy     string
	// RegistrationUser is the registration user of a line saved before its
	// variant took it from the main number; the line keeps it, and the
	// variant's saved_contact_user, so it registers as it did.
	RegistrationUser string
}

var (
	trunkID  = regexp.MustCompile(`^[a-z0-9]{1,40}$`)
	e164     = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	uriUser  = regexp.MustCompile(`^[A-Za-z0-9._~+-]{1,64}$`)
	authUser = regexp.MustCompile(`^[A-Za-z0-9._~+@-]{1,128}$`)
)

// DefaultCodecs are the codecs of a trunk whose provider publishes none,
// the same as a generic trunk's.
var DefaultCodecs = []string{"alaw", "ulaw"}

// ToTrunk returns the trunk fields NeoPBX can represent and the documented
// settings still to apply. The strings are JSON paths into the chosen variant.
func (t Template) ToTrunk(in Inputs) (astconf.Trunk, []string, error) {
	if err := t.Validate(); err != nil {
		return astconf.Trunk{}, nil, err
	}
	if !trunkID.MatchString(in.ID) {
		return astconf.Trunk{}, nil, fmt.Errorf("trunk ID must be 1 to 40 lowercase letters and digits")
	}
	v := t.Variants[0]
	if in.Variant != "" {
		i := slices.IndexFunc(t.Variants, func(v Variant) bool { return v.ID == in.Variant })
		if i < 0 {
			return astconf.Trunk{}, nil, fmt.Errorf("unknown variant %q", in.Variant)
		}
		v = t.Variants[i]
	}
	protocol := in.Transport
	if protocol == "" {
		protocol = v.RecommendedTransport
		if protocol == "" && len(v.Transports) == 1 {
			protocol = v.Transports[0].Protocol
		}
	}
	i := slices.IndexFunc(v.Transports, func(p Transport) bool { return p.Protocol == protocol })
	if i < 0 {
		return astconf.Trunk{}, nil, fmt.Errorf("choose a transport offered by the variant")
	}
	transport := v.Transports[i]

	values, numbers, err := v.accountValues(in)
	if err != nil {
		return astconf.Trunk{}, nil, err
	}
	if plan, err := numbering.Get(t.Country); err == nil {
		// A login written as a national number ("030...") needs the
		// country's number plan
		values[nationalNumber] = plan.Format(numbers[0], numbering.FormatNational)
		values[localNumber], _ = plan.Subscriber(numbers[0])
	}
	if values[localNumber] == "" && v.Auth.uses(formatSubscriber) {
		return astconf.Trunk{}, nil, fmt.Errorf("the main number needs an area code of %s", t.Country)
	}
	server := v.Registrar
	if v.Mode == "address" {
		server = v.Peer
	}
	host := server.Host
	if server.Input != "" {
		host = values[server.Input]
	}
	if transport.Host != "" {
		host = transport.Host
	}
	values["service_host"] = host
	trunk := astconf.Trunk{
		ID: in.ID, Mode: astconf.TrunkMode(v.Mode), Host: host, Port: transport.Port,
		Transport: astconf.Transport(protocol), Password: values["password"], DIDs: numbers,
		Match: slices.Clone(v.Match),
	}
	if server.DNS == "srv" || server.DNS == "naptr_srv" || server.DNS == "via_proxy" {
		trunk.Port = 0
	}
	if server.DNS == "address" && trunk.Port == 0 {
		// Address records only: name the transport's port, so PJSIP does
		// not look for SRV records.
		trunk.Port = defaultPort(protocol)
	}
	if proxy := v.OutboundProxy; proxy != nil && !isFalse(transport.UseOutboundProxy) {
		trunk.OutboundProxy = proxy.Host
		if proxy.Input != "" {
			trunk.OutboundProxy = values[proxy.Input]
		}
		switch {
		case trunk.OutboundProxy == "":
			// An optional proxy the account does not use.
		case proxy.DNS == "srv" || proxy.DNS == "naptr_srv":
			// PJSIP looks up SRV records for a host without a port.
		default:
			trunk.OutboundProxyPort = transport.ProxyPort
			if trunk.OutboundProxyPort == 0 {
				trunk.OutboundProxyPort = defaultPort(protocol)
			}
		}
	}

	unsupported := v.unsupported(transport, i, server)
	if v.Auth != nil {
		auth := v.Auth
		trunk.Username = auth.Username.resolve(values)
		trunk.AuthUsername = auth.AuthUsername.resolve(values)
		trunk.FromUser = auth.FromUser.resolve(values)
		trunk.FromDomain = auth.FromDomain.resolve(values)
		trunk.ContactUser = auth.ContactUser.resolve(values)
		if user := strings.TrimSpace(in.RegistrationUser); user != "" && auth.SavedContactUser != nil {
			trunk.Username, trunk.ContactUser = user, auth.SavedContactUser.resolve(values)
		}
		clientDomain := auth.ClientDomain.resolve(values)
		if clientDomain != "" && clientDomain != trunk.FromDomain && (trunk.FromDomain != "" || clientDomain != host) {
			trunk.ClientDomain = clientDomain
		}
		trunk.ServerUser = auth.ServerUser.resolve(values)
		trunk.ClientPort = auth.ClientPort
		trunk.Realm = auth.Realm
	}
	if err := checkTrunkUsers(trunk); err != nil {
		return astconf.Trunk{}, nil, err
	}
	trunk.BulkRegistration = v.Registration != nil && v.Registration.Method == "rfc6140"
	if r := v.Registration; r != nil && (r.ExpirySeconds != 0 || r.MinSeconds != 0 || r.MaxSeconds != 0) {
		seconds := r.ExpirySeconds
		if seconds == 0 {
			seconds = 3600
		}
		seconds = max(seconds, r.MinSeconds)
		if r.MaxSeconds != 0 {
			seconds = min(seconds, r.MaxSeconds)
		}
		if seconds >= 60 && seconds <= 86400 {
			trunk.RegistrationSeconds = seconds
		} else {
			unsupported = append(unsupported, "/registration/expiry_seconds")
		}
	}
	if srtp := transport.SRTP; srtp != nil && srtp.Keying == "sdes" && trunk.Transport == astconf.TransportTLS {
		trunk.SRTP = srtp.Mode == "required"
		trunk.SRTPOptional = srtp.Mode == "optional"
	}
	profile := v.profile()
	trunk.SendPAI = profile.NetworkHeader == HeaderPAI
	trunk.SendPPI = profile.NetworkHeader == HeaderPPI
	trunk.T38 = v.Media.T38 != nil && *v.Media.T38
	if v.Media.DTMF != "" && v.Media.DTMF != "rfc4733" {
		trunk.DTMF = v.Media.DTMF
	}
	if ka := v.KeepAlive; ka != nil {
		seconds := 0
		if ka.Seconds != nil {
			seconds = *ka.Seconds
		}
		seconds = max(seconds, ka.MinSeconds)
		switch ka.Method {
		case "options":
			if seconds > 0 {
				trunk.QualifySeconds = seconds
			}
		case "crlf":
			if seconds == 0 {
				seconds = 90
			}
			trunk.KeepAliveSeconds = seconds
			// OPTIONS only as a rare fallback: the registration shows
			// whether the trunk is up.
			trunk.QualifySeconds = -1
		case "none":
			trunk.QualifySeconds = -1
		}
	}
	if st := v.SessionTimers; st != nil {
		trunk.SessionTimers = st.Mode
		if st.MinSeconds != 0 {
			trunk.SessionMinSeconds = max(st.MinSeconds, 90)
		}
		if st.IntervalSeconds != 0 || trunk.SessionMinSeconds > 1800 {
			trunk.SessionExpiresSeconds = max(st.IntervalSeconds, trunk.SessionMinSeconds, 90)
		}
	}
	if n := v.NAT; n != nil && (isFalse(n.ForceRPort) || isFalse(n.RewriteContact) || isFalse(n.SymmetricRTP)) {
		trunk.NATOff = true
	}
	for _, codec := range v.Media.Codecs {
		switch codec {
		case "amr", "amrwb", "evs", "clear_channel", "g726aal2", "g728":
			unsupported = append(unsupported, "/media/codecs")
		default:
			trunk.Codecs = append(trunk.Codecs, codec)
		}
	}
	if len(v.Media.Codecs) == 0 {
		// The provider publishes no codecs: the generic trunk's pair
		trunk.Codecs = slices.Clone(DefaultCodecs)
	}
	if len(trunk.Codecs) == 0 {
		return astconf.Trunk{}, nil, fmt.Errorf("variant has no codec supported by astconf.Trunk")
	}
	slices.Sort(unsupported)
	return trunk, slices.Compact(unsupported), nil
}

func (v Variant) accountValues(in Inputs) (map[string]string, []string, error) {
	provided := map[string]string{
		"login": in.Login, "auth_login": in.AuthLogin, "password": in.Password,
		"domain": in.Domain, "host": in.Host, "proxy": in.Proxy,
	}
	values := map[string]string{}
	for _, field := range v.Fields {
		if field.ID == "numbers" {
			continue
		}
		value := provided[field.ID]
		if field.ID != "password" {
			value = strings.TrimSpace(value)
		}
		if field.Required && value == "" {
			return nil, nil, fmt.Errorf("account field %s is required", field.ID)
		}
		switch field.ID {
		case "domain", "host", "proxy":
			if value != "" && !isHost(value) && (field.ID == "domain" || !isIP(value)) {
				return nil, nil, fmt.Errorf("account field %s must be a valid host", field.ID)
			}
		case "password":
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 || value != strings.TrimSpace(value) ||
				strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == '\ufeff' }) {
				return nil, nil, fmt.Errorf("invalid SIP password length or characters")
			}
		}
		values[field.ID] = value
	}
	numbers := make([]string, 0, len(in.Numbers))
	seen := map[string]bool{}
	for _, number := range in.Numbers {
		number = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || strings.ContainsRune("()-", r) {
				return -1
			}
			return r
		}, number)
		if !e164.MatchString(number) {
			return nil, nil, fmt.Errorf("numbers must be E.164 with a leading +")
		}
		if seen[number] {
			return nil, nil, fmt.Errorf("numbers must be unique")
		}
		seen[number] = true
		numbers = append(numbers, number)
	}
	if len(numbers) == 0 {
		return nil, nil, fmt.Errorf("at least one number is required")
	}
	values["primary_number"] = numbers[0]
	return values, numbers, nil
}

func isIP(value string) bool {
	ip, err := netip.ParseAddr(value)
	return err == nil && ip.Zone() == ""
}

// nationalNumber is the key of the primary number in national form among
// the account values.
const nationalNumber = "primary_number national"

// localNumber is the key of the primary number without its area code, empty
// for a number that has none.
const localNumber = "primary_number subscriber"

// formatSubscriber is the binding format of a number without its area code.
const formatSubscriber = "subscriber"

// numberBindings are the bindings that can write the primary number.
func (a *Auth) numberBindings() []*Binding {
	if a == nil {
		return nil
	}
	return []*Binding{a.Username, a.AuthUsername, a.FromUser, a.ContactUser, a.SavedContactUser, a.ServerUser}
}

// uses reports whether a binding writes the primary number in format.
func (a *Auth) uses(format string) bool {
	return slices.ContainsFunc(a.numberBindings(), func(b *Binding) bool { return b != nil && b.Format == format })
}

func (b *Binding) resolve(values map[string]string) string {
	if b == nil {
		return ""
	}
	if b.Literal != "" {
		return b.Literal
	}
	value := values[b.Input]
	switch b.Format {
	case "e164_no_plus":
		return strings.TrimPrefix(value, "+")
	case "international_00":
		return "00" + strings.TrimPrefix(value, "+")
	case "national":
		return values[nationalNumber]
	case formatSubscriber:
		return values[localNumber]
	default:
		return value
	}
}

func checkTrunkUsers(trunk astconf.Trunk) error {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"username", trunk.Username},
		{"from_user", trunk.FromUser},
		{"contact_user", trunk.ContactUser},
	} {
		if field.value != "" && !uriUser.MatchString(field.value) {
			return fmt.Errorf("%s contains characters or a length unsupported by astconf.Trunk", field.name)
		}
	}
	if trunk.AuthUsername != "" && (!authUser.MatchString(trunk.AuthUsername) || trunk.Password == "") {
		return fmt.Errorf("auth_username needs a SIP password and valid SIP user characters")
	}
	if trunk.Mode == astconf.TrunkAddress && trunk.Password != "" && trunk.Username == "" && trunk.AuthUsername == "" {
		return fmt.Errorf("password needs a SIP username")
	}
	return nil
}

func (v Variant) unsupported(transport Transport, index int, server *Server) []string {
	var paths []string
	profile := v.profile()
	for _, setting := range []struct {
		path string
		set  bool
	}{
		{"/dial_formats", len(v.DialFormats) > 0 && profile.DialFormat == ""},
		{"/caller_id", len(v.CallerID) > 0 && profile.CallerIDFormat == ""},
		{"/inbound", len(v.Inbound) > 0 && profile.InboundSource == ""},
		{"/keep_alive", v.KeepAlive != nil && v.KeepAlive.Method == "stun"},
	} {
		if setting.set {
			paths = append(paths, setting.path)
		}
	}
	transportPath := fmt.Sprintf("/transports/%d", index)
	if transport.Scheme == "sips" {
		paths = append(paths, transportPath+"/scheme")
	}
	if transport.SRTP != nil && transport.SRTP.Mode != "none" && (transport.Protocol != "tls" || transport.SRTP.Keying != "sdes") {
		paths = append(paths, transportPath+"/srtp")
	}
	return paths
}

func defaultPort(protocol string) int {
	if protocol == "tls" {
		return 5061
	}
	return 5060
}
