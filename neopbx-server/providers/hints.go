package providers

import (
	"fmt"
	"maps"
	"slices"
)

// Hint is a sentence for the person who adds the line, by its key: the
// text is in the language files. Values fill its placeholders and read the
// same in every language: addresses, ports, examples, and words the
// provider uses itself.
type Hint struct {
	Text   string            `json:"text"`
	Values map[string]string `json:"values,omitempty"`
}

// TextKey is the hint's key in the language files.
func (h Hint) TextKey() string { return "server.provider_hints." + h.Text }

// hintValues names every hint and the values its text takes.
var hintValues = map[string][]string{
	"address_enable":             nil,
	"after_porting":              nil,
	"alg_off":                    nil,
	"audio_maybe_unencrypted":    nil,
	"auth_user_looks":            {"example"},
	"blocks_after_failures":      {"count", "minutes"},
	"clip_order":                 nil,
	"clip_portal":                {"option"},
	"ds_lite":                    nil,
	"emergency_as_dialled":       nil,
	"emergency_site_number":      nil,
	"emergency_line_place":       nil,
	"emergency_connection_first": nil,
	"emergency_account_number":   nil,
	"emergency_address":          nil,
	"emergency_codec":            nil,
	"emergency_test":             {"number"},
	"encryption_enable":          nil,
	"fax_ecm":                    nil,
	"firewall":                   {"addresses", "ports"},
	"firewall_all":               {"addresses"},
	"fixed_ip":                   nil,
	"incoming_international":     nil,
	"ipv6_only":                  nil,
	"keep_port":                  nil,
	"login_letter":               nil,
	"login_portal":               nil,
	"login_portal_at":            {"place"},
	"login_split":                nil,
	"login_support":              nil,
	"main_number_first":          nil,
	"no_nat":                     nil,
	"numbers_enable":             nil,
	"own_access_only":            nil,
	"password_contract":          nil,
	"password_dash":              nil,
	"portal_switch":              {"option"},
	"proxy_from_access":          {"example"},
	"proxy_per_line":             {"proxies"},
	"reach_networks":             {"networks"},
	"redundant_servers":          nil,
	"registration_number_form":   nil,
	"server_from_access":         {"example"},
	"server_in_your_network":     nil,
	"several_lines_ask":          nil,
	"shown_number_portal":        nil,
	"template_for_server":        {"server"},
	"udp_timeout":                {"seconds"},
	"user_block_prefix":          nil,
	"user_called":                {"name"},
	"user_is_number":             {"example"},
	"user_looks":                 {"example"},
	"user_with_domain":           nil,
	"voice_vlan":                 {"vlan"},
	"voice_vlan_access_data":     nil,
}

// checkHints refuses a hint the language files have no text for, and one
// with a value too many or too few.
func checkHints(hints []Hint) error {
	seen := map[string]bool{}
	for _, h := range hints {
		want, ok := hintValues[h.Text]
		if !ok {
			return fmt.Errorf("unknown hint %q", h.Text)
		}
		if seen[h.Text] {
			return fmt.Errorf("hint %s is there twice", h.Text)
		}
		seen[h.Text] = true
		if got := slices.Sorted(maps.Keys(h.Values)); !slices.Equal(got, want) {
			return fmt.Errorf("hint %s takes the values %v, not %v", h.Text, want, got)
		}
	}
	return nil
}
