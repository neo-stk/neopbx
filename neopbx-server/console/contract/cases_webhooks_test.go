//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Webhooks and the event catalogue. The seed gives Fernhill IT two
// webhooks with a delivery log. A browser session needs a step-up to
// change webhooks; the owner makes the changes with an API token, which
// needs none, so no step-up of this group reaches the groups after it.
// The test delivery goes to a loopback address the webhook does not
// allow, so it fails at once and the same way on every run.
func init() {
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:token}"}
	attempt := []string{"data.request", "data.duration_ms"}
	contract.Group("webhooks",
		contract.Case{Name: "event-types", Path: "/api/event-types"},
		contract.Case{Name: "list", Path: "/api/webhooks", Capture: map[string]string{"seeded": "data.items[0].id"}},
		contract.Case{Name: "deliveries", Path: "/api/webhooks/{seeded}/deliveries", Volatile: []string{"data.items[*].request"},
			Capture: map[string]string{"delivery": "data.items[0].id"}},
		contract.Case{Name: "deliveries-failed", Path: "/api/webhooks/{seeded}/deliveries", Query: url.Values{"status": {"failed"}}, Volatile: []string{"data.items[*].request"}},
		contract.Case{Name: "deliveries-bad-status", Path: "/api/webhooks/{seeded}/deliveries", Query: url.Values{"status": {"lost"}}, Roles: owner},
		contract.Case{Name: "delivery", Path: "/api/webhooks/{seeded}/deliveries/{delivery}", Volatile: []string{"data.request"}},
		contract.Case{
			Name: "create-before-step-up", Method: "POST", Path: "/api/webhooks",
			Body: map[string]any{"name": "Contract hook", "url": "http://127.0.0.1:9/hook", "events": []string{"call.ended"}},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			// call.view: the events of a webhook need the permission over
			// their data too (decision P130)
			Body:  map[string]any{"name": "Webhook script", "permissions": []string{"integration.view", "integration.edit", "call.view"}},
			Roles: owner, Capture: map[string]string{"token_id": "data.item.id"},
			CaptureSecret: map[string]string{"token": "data.token"},
		},
		contract.Case{
			Name: "create-bad-url", Method: "POST", Path: "/api/webhooks",
			Body:  map[string]any{"name": "Contract hook", "url": "ftp://hooks.example.com", "events": []string{"call.ended"}},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create-bad-event", Method: "POST", Path: "/api/webhooks",
			Body:  map[string]any{"name": "Contract hook", "url": "https://hooks.example.com", "events": []string{"webhook.test"}},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create-without-data-permission", Method: "POST", Path: "/api/webhooks",
			Body:  map[string]any{"name": "Contract hook", "url": "http://127.0.0.1:9/hook", "events": []string{"call.record", "fax.received"}},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/webhooks",
			Body:  map[string]any{"name": "Contract hook", "url": "http://127.0.0.1:9/hook", "events": []string{"call.ended", "call.record"}},
			Roles: owner, Headers: bearer, NoCookies: true, Capture: map[string]string{"hook": "data.webhook.id"},
			CaptureSecret: map[string]string{"hook_secret": "data.secret"},
		},
		contract.Case{Name: "read", Path: "/api/webhooks/{hook}"},
		contract.Case{Name: "missing", Path: "/api/webhooks/999999999", Roles: owner},
		contract.Case{
			Name: "change", Method: "PATCH", Path: "/api/webhooks/{hook}",
			Body: map[string]any{"name": "Contract hook 2", "allowed_networks": []string{"10.20.0.0/16"}}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		// before the test: the redelivered attempt may fail and count at
		// any moment after it
		contract.Case{Name: "rotate", Method: "POST", Path: "/api/webhooks/{hook}/secret", Roles: owner, Headers: bearer, NoCookies: true,
			CaptureSecret: map[string]string{"hook_secret2": "data.secret"}},
		contract.Case{Name: "test", Method: "POST", Path: "/api/webhooks/{hook}/test", Roles: owner, Headers: bearer, NoCookies: true,
			Volatile: attempt, Capture: map[string]string{"test_delivery": "data.id"}},
		// the answer is the queued delivery (pending, no attempts, due now);
		// what the earlier attempt left stays until the next one runs
		contract.Case{Name: "redeliver", Method: "POST", Path: "/api/webhooks/{hook}/deliveries/{test_delivery}/redeliver", Roles: owner,
			Headers: bearer, NoCookies: true, Volatile: append(attempt, "data.response", "data.error", "data.updated_at")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/webhooks/{hook}"},
		contract.Case{Name: "delete-by-token", Method: "DELETE", Path: "/api/webhooks/{hook}", Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{Name: "revoke-token", Method: "DELETE", Path: "/api/tokens/{token_id}", Roles: owner},
	)
}
