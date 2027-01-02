//go:build contract

package contract_test

import (
	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// The server itself: health, the description and the metrics.
func init() {
	contract.Group("system",
		contract.Case{Name: "health", Path: "/api/health"},
		// The description and the metrics are checked elsewhere; a golden
		// would only repeat them
		contract.Case{Name: "openapi", Path: "/api/openapi.json", Volatile: []string{"$"}},
		contract.Case{Name: "metrics", Path: "/metrics", Volatile: []string{"$"}},
	)
}
