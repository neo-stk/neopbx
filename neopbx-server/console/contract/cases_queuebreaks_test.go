//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// A break holds in every queue of the agent: it is started and ended only
// by whoever may change the agents of each of them (#567). The manager
// (300) supervises the support line 700 and Sales 710 (seed). Agent 202 is
// in 700 alone; then also in Sales, still all theirs; then also in Billing
// 720 (Accounting), which is not. The group admin (Sales) sees none of
// them; the system admin and the owner reach every department. The last
// cases put Sales and Billing back as the seed made them. A group of its
// own, so its captures (small ids) stay out of the other groups' goldens.
func init() {
	owner := contract.Role("owner")
	contract.Group("queuebreaks",
		contract.Case{
			Name: "seed-queue", Path: "/api/queues", Query: url.Values{"q": {"700"}}, As: owner,
			Capture: map[string]string{"q700": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-ext300", Path: "/api/extensions", Query: url.Values{"q": {"300"}}, As: owner,
			Capture: map[string]string{"ext300": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-ext202", Path: "/api/extensions", Query: url.Values{"q": {"202"}}, As: owner,
			Capture: map[string]string{"ext202": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-ext301", Path: "/api/extensions", Query: url.Values{"q": {"301"}}, As: owner,
			Capture: map[string]string{"ext301": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-ext400", Path: "/api/extensions", Query: url.Values{"q": {"400"}}, As: owner,
			Capture: map[string]string{"ext400": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-ext500", Path: "/api/extensions", Query: url.Values{"q": {"500"}}, As: owner,
			Capture: map[string]string{"ext500": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-sales-queue", Path: "/api/queues", Query: url.Values{"q": {"710"}}, As: owner,
			Capture: map[string]string{"q710": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-billing-queue", Path: "/api/queues", Query: url.Values{"q": {"720"}}, As: owner,
			Capture: map[string]string{"q720": "data.items[0].id"},
		},
		contract.Case{
			Name: "break-one-queue", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": true},
		},
		contract.Case{
			Name: "break-one-queue-end", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": false},
		},
		contract.Case{
			Name: "agent-in-sales-too", Method: "PATCH", Path: "/api/queues/{q710}", As: owner,
			Body: map[string]any{"agents": []any{
				map[string]any{"extension_id": "{ext300}", "skill": 1, "logged_in": true},
				map[string]any{"extension_id": "{ext301}", "skill": 2, "logged_in": true},
				map[string]any{"extension_id": "{ext400}", "skill": 3, "logged_in": false},
				map[string]any{"extension_id": "{ext202}", "skill": 1, "logged_in": true},
			}},
		},
		contract.Case{
			Name: "break-all-supervised", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": true},
		},
		contract.Case{
			Name: "break-all-supervised-end", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": false},
		},
		contract.Case{
			Name: "agent-in-billing-too", Method: "PATCH", Path: "/api/queues/{q720}", As: owner,
			Body: map[string]any{"agents": []any{
				map[string]any{"extension_id": "{ext500}", "skill": 1, "logged_in": true},
				map[string]any{"extension_id": "{ext301}", "skill": 1, "logged_in": false},
				map[string]any{"extension_id": "{ext202}", "skill": 1, "logged_in": true},
			}},
		},
		contract.Case{
			Name: "break-some-supervised", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": true},
		},
		contract.Case{
			Name: "break-some-supervised-end", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext202}",
			Body: map[string]any{"on_break": false},
		},
		contract.Case{Name: "monitor-queue", Path: "/api/supervisor/queues/{q700}"},
		contract.Case{
			Name: "agent-out-of-billing", Method: "PATCH", Path: "/api/queues/{q720}", As: owner,
			Body: map[string]any{"agents": []any{
				map[string]any{"extension_id": "{ext500}", "skill": 1, "logged_in": true},
				map[string]any{"extension_id": "{ext301}", "skill": 1, "logged_in": false},
			}},
		},
		contract.Case{Name: "own-break", Method: "PATCH", Path: "/api/me/agent", Roles: contract.Roles("user"), Body: map[string]any{"on_break": true}},
		contract.Case{Name: "own-break-end", Method: "PATCH", Path: "/api/me/agent", Roles: contract.Roles("user"), Body: map[string]any{"on_break": false}},
		contract.Case{
			Name: "agent-out-of-sales", Method: "PATCH", Path: "/api/queues/{q710}", As: owner,
			Body: map[string]any{"agents": []any{
				map[string]any{"extension_id": "{ext300}", "skill": 1, "logged_in": true},
				map[string]any{"extension_id": "{ext301}", "skill": 2, "logged_in": true},
				map[string]any{"extension_id": "{ext400}", "skill": 3, "logged_in": false},
			}},
		},
	)
}
