package providers

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func (t Template) check(document map[string]any) error {
	urls := map[string]bool{}
	for _, source := range t.Sources {
		if urls[source.URL] {
			return fmt.Errorf("duplicate source %s", source.URL)
		}
		urls[source.URL] = true
	}

	for _, variant := range t.Variants {
		if variant.Auth == nil {
			continue
		}
		for _, b := range []*Binding{variant.Auth.Username, variant.Auth.AuthUsername, variant.Auth.FromUser, variant.Auth.ContactUser, variant.Auth.SavedContactUser, variant.Auth.ServerUser} {
			if b != nil && b.Format == "national" {
				if _, err := numbering.Get(t.Country); err != nil {
					return fmt.Errorf("variant %s: a national number needs the number plan of %s", variant.ID, t.Country)
				}
			}
		}
	}
	labels := map[string]string{}
	modes := map[string]int{}
	for _, variant := range t.Variants {
		modes[variant.Mode]++
	}
	ids := map[string]bool{}
	for i, variant := range t.Variants {
		if variant.LabelKey == "" && modes[variant.Mode] > 1 {
			return fmt.Errorf("variant %s: variants of the same mode need a label_key", variant.ID)
		}
		if other, ok := labels[variant.LabelKey]; ok && variant.LabelKey != "" {
			return fmt.Errorf("variant %s: label_key already names variant %s", variant.ID, other)
		}
		labels[variant.LabelKey] = variant.ID
		if ids[variant.ID] {
			return fmt.Errorf("duplicate variant %q", variant.ID)
		}
		ids[variant.ID] = true
		if err := variant.check(); err != nil {
			return fmt.Errorf("variant %s: %w", variant.ID, err)
		}
		settings := document["variants"].([]any)[i].(map[string]any)
		if err := variant.checkCitations(settings, urls); err != nil {
			return fmt.Errorf("variant %s: %w", variant.ID, err)
		}
	}
	return nil
}

func (v Variant) check() error {
	if err := checkHints(v.Hints); err != nil {
		return err
	}
	fields := map[string]Field{}
	for _, field := range v.Fields {
		if _, ok := fields[field.ID]; ok {
			return fmt.Errorf("duplicate field %s", field.ID)
		}
		fields[field.ID] = field
	}
	if !fields["numbers"].Required {
		return fmt.Errorf("numbers must be a required field")
	}
	for _, field := range v.Fields {
		if field.PerNumber && ((!v.LoginPerNumber && !v.LoginPerBlock) || field.ID == "numbers") {
			return fmt.Errorf("field %s: per_number needs login_per_number or login_per_block and is not for the numbers", field.ID)
		}
	}
	if v.LoginPerNumber && v.Mode != "register" {
		return fmt.Errorf("login_per_number needs the register mode")
	}
	if v.LoginPerBlock && (v.Mode != "register" || v.LoginPerNumber || !fields["login"].PerNumber) {
		return fmt.Errorf("login_per_block needs the register mode, a login field with per_number and no login_per_number")
	}
	if err := v.checkPublishedHosts(); err != nil {
		return err
	}

	if v.Mode == "register" {
		if v.Registrar == nil || v.Peer != nil || v.Auth == nil || v.Auth.Username == nil || !fields["password"].Required {
			return fmt.Errorf("registration needs a registrar, SIP username and password field")
		}
	} else if v.Peer == nil || v.Registrar != nil || v.Registration != nil || (v.Auth != nil && (v.Auth.ClientDomain != nil || v.Auth.ServerUser != nil || v.Auth.ClientPort != 0 || v.Auth.ContactUser != nil || v.Auth.SavedContactUser != nil)) {
		return fmt.Errorf("address mode needs a peer and cannot set registration settings")
	}
	for name, server := range map[string]*Server{"registrar": v.Registrar, "peer": v.Peer, "outbound_proxy": v.OutboundProxy} {
		if server == nil {
			continue
		}
		if (server.Host == "") == (server.Input == "") {
			return fmt.Errorf("%s needs one of host or input", name)
		}
		if server.DNS == "via_proxy" && (name == "outbound_proxy" || v.OutboundProxy == nil) {
			return fmt.Errorf("%s DNS setting needs a separate outbound proxy", name)
		}
		if f, ok := fields[server.Input]; server.Input != "" && !f.Required && (!ok || name != "outbound_proxy") {
			// Only a proxy may stay empty: then requests go to the
			// registrar itself
			return fmt.Errorf("%s input %s must be a required field", name, server.Input)
		}
	}
	for _, addr := range v.Match {
		if ip, err := netip.ParseAddr(addr); err == nil && ip.Zone() == "" {
			continue
		}
		if _, err := netip.ParsePrefix(addr); err == nil {
			continue
		}
		if !isHost(addr) {
			return fmt.Errorf("invalid match host or network")
		}
	}

	protocols := map[string]bool{}
	for _, transport := range v.Transports {
		if protocols[transport.Protocol] {
			return fmt.Errorf("duplicate transport %s", transport.Protocol)
		}
		protocols[transport.Protocol] = true
		if isFalse(transport.UseOutboundProxy) && v.Registrar != nil && v.Registrar.DNS == "via_proxy" {
			return fmt.Errorf("registrar needs its outbound proxy on each transport")
		}
		if (transport.UseOutboundProxy != nil && v.OutboundProxy == nil) ||
			(transport.ProxyPort != 0 && (v.OutboundProxy == nil || isFalse(transport.UseOutboundProxy))) {
			return fmt.Errorf("proxy_port requires an outbound proxy")
		}
		if slices.Contains(transport.AlternatePorts, transport.Port) {
			return fmt.Errorf("primary transport port is also an alternate port")
		}
		if transport.SRTP != nil && transport.SRTP.Mode == "none" && transport.SRTP.Keying != "" {
			return fmt.Errorf("SRTP keying needs an encrypted media mode")
		}
	}
	if v.RecommendedTransport != "" && !protocols[v.RecommendedTransport] {
		return fmt.Errorf("recommended transport is not offered")
	}

	if v.Auth != nil {
		for _, binding := range []struct {
			name   string
			value  *Binding
			domain bool
		}{
			{"username", v.Auth.Username, false},
			{"auth_username", v.Auth.AuthUsername, false},
			{"from_user", v.Auth.FromUser, false},
			{"from_domain", v.Auth.FromDomain, true},
			{"contact_user", v.Auth.ContactUser, false},
			{"saved_contact_user", v.Auth.SavedContactUser, false},
			{"server_user", v.Auth.ServerUser, false},
			{"client_domain", v.Auth.ClientDomain, true},
		} {
			b := binding.value
			if b == nil {
				continue
			}
			if (b.Input == "") == (b.Literal == "") {
				return fmt.Errorf("%s needs one of input or literal", binding.name)
			}
			if b.Format != "" && b.Input != "primary_number" {
				return fmt.Errorf("number format on %s needs the primary_number input", binding.name)
			}
			if b.Input != "" {
				if binding.domain != slices.Contains([]string{"domain", "service_host"}, b.Input) {
					return fmt.Errorf("invalid input for %s", binding.name)
				}
				if b.Input != "service_host" && b.Input != "primary_number" && !fields[b.Input].Required {
					return fmt.Errorf("%s input %s must be a required field", binding.name, b.Input)
				}
			}
			if binding.domain && b.Literal != "" && !isHost(b.Literal) {
				return fmt.Errorf("invalid host for %s", binding.name)
			}
		}
	}
	for _, inbound := range v.Inbound {
		if (inbound.Source == "header") != (inbound.Header != "") {
			return fmt.Errorf("inbound header is required only for the header source")
		}
	}
	if v.Registration != nil {
		r := v.Registration
		if (r.MaxSeconds != 0 && r.MinSeconds > r.MaxSeconds) ||
			(r.ExpirySeconds != 0 && (r.ExpirySeconds < r.MinSeconds || (r.MaxSeconds != 0 && r.ExpirySeconds > r.MaxSeconds))) {
			return fmt.Errorf("registration expiry is outside the documented range")
		}
	}
	if v.KeepAlive != nil && v.KeepAlive.Seconds != nil && *v.KeepAlive.Seconds < v.KeepAlive.MinSeconds {
		return fmt.Errorf("keep-alive interval is below the minimum")
	}
	if v.SessionTimers != nil && v.SessionTimers.IntervalSeconds != 0 && v.SessionTimers.IntervalSeconds < v.SessionTimers.MinSeconds {
		return fmt.Errorf("session interval is below the minimum")
	}
	if v.Limits != nil {
		for _, limit := range []struct {
			multiple *bool
			maximum  int
		}{{v.Limits.MultipleRegistrations, v.Limits.MaxRegistrations}, {v.Limits.MultipleChannels, v.Limits.MaxChannels}} {
			if limit.multiple != nil && limit.maximum != 0 && *limit.multiple != (limit.maximum > 1) {
				return fmt.Errorf("account limit conflicts with the multiple registrations or channels setting")
			}
		}
	}
	if (len(v.Media.Codecs) == 0) != (v.Media.CodecOrder == "") ||
		(len(v.Media.Codecs) == 0) != slices.Contains(v.Unknown, "/media/codecs") {
		return fmt.Errorf("media needs codecs with their codec_order, or /media/codecs in unknown")
	}
	if (isFalse(v.Media.G722) && slices.Contains(v.Media.Codecs, "g722")) ||
		(isFalse(v.Media.Opus) && slices.Contains(v.Media.Codecs, "opus")) {
		return fmt.Errorf("codec list conflicts with a media capability")
	}
	return nil
}

func isFalse(value *bool) bool { return value != nil && !*value }

func isHost(host string) bool {
	schema, err := readSchema()
	return err == nil && schema.Definitions["host"].check(schema.Definitions, host, "host") == nil
}

func metadata(path string) bool {
	root, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	return slices.Contains([]string{"id", "label_key", "fields", "hints", "citations", "unknown"}, root)
}

func (v Variant) checkCitations(settings map[string]any, urls map[string]bool) error {
	for target, citations := range v.Citations {
		if metadata(target) || !hasPath(settings, target) {
			return fmt.Errorf("citation does not name a setting: %s", target)
		}
		for _, url := range citations {
			if !urls[url] {
				return fmt.Errorf("citation at %s is missing from sources", target)
			}
		}
	}
	for _, target := range v.Unknown {
		if metadata(target) || !knownVariantPath(target) || hasPath(settings, target) {
			return fmt.Errorf("unknown entry must name an omitted setting: %s", target)
		}
	}
	for name, value := range settings {
		target := "/" + name
		if !metadata(target) {
			if err := requireCitation(target, value, v.Citations); err != nil {
				return err
			}
		}
	}
	return nil
}

func knownVariantPath(path string) bool {
	schema, err := readSchema()
	if err != nil {
		return false
	}
	rule := schema.Definitions["variant"]
	for _, token := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if rule.Ref != "" {
			rule = schema.Definitions[strings.TrimPrefix(rule.Ref, "#/$defs/")]
		}
		switch rule.Type {
		case "object":
			rule = rule.Properties[token]
		case "array":
			n, err := strconv.Atoi(token)
			if err != nil || n < 0 || strconv.Itoa(n) != token {
				return false
			}
			rule = rule.Items
		default:
			return false
		}
		if rule == nil {
			return false
		}
	}
	return true
}

func hasPath(value any, path string) bool {
	for _, token := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		switch node := value.(type) {
		case map[string]any:
			value = node[token]
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(node) || strconv.Itoa(i) != token {
				return false
			}
			value = node[i]
		default:
			return false
		}
	}
	return value != nil
}

func requireCitation(path string, value any, citations map[string][]string) error {
	if _, ok := citations[path]; ok {
		return nil
	}
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if err := requireCitation(path+"/"+key, child, citations); err != nil {
				return err
			}
		}
	case []any:
		for i, child := range node {
			if err := requireCitation(path+"/"+strconv.Itoa(i), child, citations); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("missing source for %s", path)
	}
	return nil
}

// checkPublishedHosts holds every host the template publishes to the shape
// of a host a provider can publish: a public IP address, or a DNS name of
// at least two labels with a top-level label of letters, and no
// placeholder such as "xxxx" where the provider hands out a host of its own
// per account (that is a field).
func (v Variant) checkPublishedHosts() error {
	check := func(where, host string) error {
		if host == "" {
			return nil
		}
		if err := publishedHost(host); err != nil {
			return fmt.Errorf("%s %q: %w", where, host, err)
		}
		return nil
	}
	for name, server := range map[string]*Server{"registrar": v.Registrar, "peer": v.Peer, "outbound_proxy": v.OutboundProxy} {
		if server != nil {
			if err := check(name, server.Host); err != nil {
				return err
			}
		}
	}
	for _, transport := range v.Transports {
		if err := check("transport host", transport.Host); err != nil {
			return err
		}
	}
	for _, addr := range v.Match {
		if prefix, err := netip.ParsePrefix(addr); err == nil {
			addr = prefix.Addr().String()
		}
		if err := check("match", addr); err != nil {
			return err
		}
	}
	if v.Auth != nil {
		for name, b := range map[string]*Binding{"from_domain": v.Auth.FromDomain, "client_domain": v.Auth.ClientDomain} {
			if b != nil {
				if err := check(name, b.Literal); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

var (
	topLabel    = regexp.MustCompile(`^[a-z]{2,63}$`)
	placeholder = regexp.MustCompile(`(?i)xxx|\.invalid$|\.local$|\.localhost$`)
)

func publishedHost(host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return fmt.Errorf("is no public address")
		}
		return nil
	}
	if !isHost(host) {
		return fmt.Errorf("is no host name")
	}
	labels := strings.Split(strings.ToLower(host), ".")
	if len(labels) < 2 || !topLabel.MatchString(labels[len(labels)-1]) {
		return fmt.Errorf("is no fully qualified host name")
	}
	if placeholder.MatchString(host) {
		return fmt.Errorf("is a placeholder, not a published host")
	}
	return nil
}
