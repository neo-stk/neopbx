//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The seed's two calls to help lines (decision P86), 116 123 from Fernhill
// IT and 0800 111 0 111 from Sales: every role that may read them sees
// "help_line": true and no number, the rest are refused.
// TestNoGoldenHoldsTheNumberOfAHelpLine looks for their numbers in every
// golden of the suite.
func init() {
	contract.Group("helplines",
		contract.Case{Name: "call-fernhill", Path: "/api/calls/seed0201"},
		contract.Case{Name: "call-sales", Path: "/api/calls/seed0202"},
		// The calls do not turn up when someone searches for the number.
		contract.Case{Name: "search-number", Path: "/api/calls", Query: url.Values{"q": {"116123"}, "limit": {"5"}}},
	)
}
