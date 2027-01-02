//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// The languages of the console and their texts.
func init() {
	contract.Group("i18n",
		contract.Case{Name: "languages", Path: "/api/i18n/languages"},
		// The texts are the language files themselves
		contract.Case{Name: "strings", Path: "/api/i18n/strings/en", Query: url.Values{"v": {"1"}}, Volatile: []string{"$"}},
		contract.Case{Name: "strings-unknown", Path: "/api/i18n/strings/xx"},
	)
}
