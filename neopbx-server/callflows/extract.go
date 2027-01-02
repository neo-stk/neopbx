package callflows

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/callflows/expr"
)

// extract takes values out of a JSON answer by dotted paths
// ("customer.name", "items.0.id"). A path that does not lead to a value is
// left out. An answer that is no JSON gives nothing.
func extract(body []byte, list []Extract) map[string]expr.Value {
	out := map[string]expr.Value{}
	var doc any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return out
	}
	for _, e := range list {
		cur := doc
		ok := true
		for _, part := range strings.Split(e.Path, ".") {
			switch x := cur.(type) {
			case map[string]any:
				cur, ok = x[part]
			case []any:
				i, err := strconv.Atoi(part)
				if err != nil || i < 0 || i >= len(x) {
					ok = false
				} else {
					cur = x[i]
				}
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		if n, isNum := cur.(json.Number); isNum {
			f, err := n.Float64()
			if err != nil {
				continue
			}
			out[e.Path] = expr.Num(f)
			continue
		}
		out[e.Path] = expr.FromJSON(cur)
	}
	return out
}
