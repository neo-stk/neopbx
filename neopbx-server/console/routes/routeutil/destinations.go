package routeutil

import (
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
)

// DestinationQuery reads what the lists of destinations take alike: kind and
// ref (as kind:id), both as often as one likes, and q. It answers a reference
// that does not read itself.
func DestinationQuery(w http.ResponseWriter, r *http.Request) (calling.DestinationQuery, bool) {
	q := r.URL.Query()
	f := calling.DestinationQuery{Search: q.Get("q")}
	for _, k := range q["kind"] {
		if k != "" {
			f.Kinds = append(f.Kinds, k)
		}
	}
	for _, ref := range q["ref"] {
		kind, id, found := strings.Cut(ref, ":")
		if !found {
			BadFilter(w, r, "ref")
			return f, false
		}
		f.Refs = append(f.Refs, calling.Destination{Kind: kind, ID: id})
	}
	return f, true
}
