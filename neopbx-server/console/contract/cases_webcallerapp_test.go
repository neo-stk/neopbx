//go:build contract

package contract_test

import (
	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// The web caller app: what it may offer, push subscriptions and the push
// settings. The server's VAPID key differs on every server. A browser's
// subscription goes in and out again without a push: a test push after
// it would reach a real push service.
func init() {
	sub := map[string]any{
		"endpoint": "https://fcm.googleapis.com/fcm/send/contract-test", "expirationTime": nil, "label": "Chromium on Linux",
		// The browser's public key of the example in RFC 8291, Appendix A,
		// and an auth secret of 16 zero bytes.
		"keys": map[string]any{"p256dh": "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "auth": "AAAAAAAAAAAAAAAAAAAAAA"},
	}
	contract.Group("webcallerapp",
		contract.Case{Name: "me", Path: "/api/webcaller/me", Volatile: []string{"?data.push.public_key"}},
		contract.Case{Name: "push", Path: "/api/webcaller/push", Volatile: []string{"?data.public_key"}},
		contract.Case{Name: "push-test-without-browsers", Method: "POST", Path: "/api/webcaller/push/test"},
		contract.Case{Name: "subscribe", Method: "POST", Path: "/api/webcaller/push/subscriptions", Body: sub, Capture: map[string]string{"sub": "data.id"}},
		contract.Case{Name: "subscriptions", Path: "/api/webcaller/push/subscriptions"},
		contract.Case{Name: "unsubscribe", Method: "DELETE", Path: "/api/webcaller/push/subscriptions/{sub}"},
		contract.Case{
			Name: "subscribe-elsewhere", Method: "POST", Path: "/api/webcaller/push/subscriptions", Roles: contract.Roles("owner"),
			Body: map[string]any{"endpoint": "https://push.fernhill.example/x", "keys": map[string]any{"p256dh": "x", "auth": "y"}},
		},
		contract.Case{Name: "settings", Path: "/api/webcaller/settings"},
		// A browser session needs a step-up for the change (Go tests show
		// the change itself). The owner leaves it out: its step-up of the
		// group auth may still count, and the answer would hang on timing.
		contract.Case{
			Name: "settings-set", Method: "PATCH", Path: "/api/webcaller/settings", Body: map[string]any{"show_caller": false},
			Roles: contract.Roles("signed-out", "user", "manager", "system_admin"),
		},
	)
}
