//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// The call log's filters and export, and the start page's overview. The
// test stack runs without Asterisk, so the overview says "off" and no
// device is registered; the journal holds the seed's sample calls.
func init() {
	contract.Group("calllog",
		contract.Case{Name: "calls-by-end", Path: "/api/calls",
			Query: url.Values{"direction": {"inbound"}, "ended_by": {"caller"}, "limit": {"2"}}},
		contract.Case{Name: "calls-recorded", Path: "/api/calls",
			Query: url.Values{"recorded": {"true"}, "limit": {"2"}}},
		contract.Case{Name: "calls-missed", Path: "/api/calls",
			Query: url.Values{"missed": {"true"}, "limit": {"2"}}},
		contract.Case{Name: "calls-bad-department", Path: "/api/calls", Query: url.Values{"department_id": {"sales"}}},
		contract.Case{Name: "filters", Path: "/api/calls/filters"},
		// The CSV holds the seed's times, which move with the day the
		// server was seeded
		contract.Case{Name: "export", Path: "/api/calls/export", Query: url.Values{"direction": {"outbound"}},
			Volatile: []string{"$"}, VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "export-bad-time", Path: "/api/calls/export", Query: url.Values{"from": {"yesterday"}}},
		contract.Case{Name: "overview", Path: "/api/overview"},
	)
}
