package callflows

import (
	"encoding/json"
	"slices"
)

// extensionStates are the extensions whose state a document asks for, by id.
func extensionStates(d Document) []string {
	var out []string
	for _, n := range d.Nodes {
		var cfg ExtensionStatusConfig
		if n.Type == TypeExtensionGet && json.Unmarshal(n.Config, &cfg) == nil && cfg.ExtensionID != "" {
			out = append(out, cfg.ExtensionID)
		}
	}
	return out
}

// NewExtensionStates are the extensions whose state after asks for and none
// of the documents before does.
func NewExtensionStates(after Document, before ...Document) []string {
	var had, out []string
	for _, d := range before {
		had = append(had, extensionStates(d)...)
	}
	for _, id := range extensionStates(after) {
		if !slices.Contains(had, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
