package callflows

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
)

// openapi.json carries the document format's schemas as they are made
// here, so a new component or setting cannot be left out of the API's
// description.
func TestOpenAPIHoldsTheDocumentSchemas(t *testing.T) {
	var spec struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openapi.Raw(), &spec); err != nil {
		t.Fatal(err)
	}
	made := Schemas(func(name string) string { return "#/components/schemas/" + name })
	raw, _ := json.Marshal(made)
	var want map[string]any
	_ = json.Unmarshal(raw, &want)
	for name, s := range want {
		if !reflect.DeepEqual(spec.Components.Schemas[name], s) {
			got, _ := json.Marshal(spec.Components.Schemas[name])
			exp, _ := json.Marshal(s)
			t.Errorf("openapi.json's %s differs from callflows.Schemas:\n got  %s\n want %s", name, got, exp)
		}
	}
}
