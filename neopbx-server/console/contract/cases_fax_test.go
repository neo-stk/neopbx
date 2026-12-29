//go:build contract

package contract_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// faxPage is a small PNG with stripes: an upload every server turns into
// the same fax page.
func faxPage() []byte {
	img := image.NewGray(image.Rect(0, 0, 80, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 80; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(255 * ((x / 10) % 2))})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// Fax: boxes, sending, the faxes and their PDF, detection on a DID and on
// a line, and the settings. Each turn makes two shared boxes with internal
// numbers, sends a fax from the first to the second (a fax to a box of the
// server arrives at once, without Asterisk, which the stack does not run),
// reads what arrived, and removes it all again. The settings are changed
// with a token, so no step-up of this group reaches the groups after it.
func init() {
	owner := contract.Role("owner")
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:fax_token}"}
	forwardBearer := map[string]string{"Authorization": "Bearer {secret:forward_token}"}
	png := faxPage()
	form := func(number string, withFile bool) []contract.Part {
		parts := []contract.Part{
			{Field: "box_id", Content: []byte("{fax_box}")},
			{Field: "number", Content: []byte(number)},
			{Field: "recipient_name", Content: []byte("Accounting")},
			{Field: "subject", Content: []byte("Invoice 2026-118")},
			{Field: "cover", Content: []byte("false")},
		}
		if withFile {
			parts = append(parts, contract.Part{Field: "file", FileName: "invoice.png", ContentType: "image/png", Content: png})
		}
		return parts
	}
	contract.Group("fax",
		contract.Case{Name: "limits", Path: "/api/fax/limits", Volatile: []string{"data.pdf", "data.types"}},
		contract.Case{Name: "settings", Path: "/api/fax/settings", Roles: admins},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Fax script", "permissions": []string{"server.config"}},
			Roles:         admin,
			Capture:       map[string]string{"fax_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"fax_token": "data.token"},
		},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"retry_minutes": 7}, Roles: admins,
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"retry_minutes": 7, "cover_template": "Fax\n{to_name}", "detect_new_numbers": "direct"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-invalid", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"max_rate_bps": 3000}, Roles: admin, Headers: bearer, NoCookies: true,
			BadBody: "a rate no fax modem has, which the server refuses",
		},
		contract.Case{
			Name: "settings-new-numbers-invalid", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"detect_new_numbers": "sometimes"}, Roles: admin, Headers: bearer, NoCookies: true,
			BadBody: "a value of detect_new_numbers that does not exist, which the server refuses",
		},
		contract.Case{
			Name: "settings-archive-target-invalid", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"archive_target_id": "999999999"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "settings-archive-without-backup-view", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"archive_target_id": "1"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-archive", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"archive_after_days": 14}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-back", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"retry_minutes": 5, "cover_template": "", "detect_new_numbers": "all", "archive_after_days": 0}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-keep-less-token", Method: "PATCH", Path: "/api/fax/settings",
			Body: map[string]any{"retention_days": 1}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		// Mail to fax: the settings with the token (no step-up reaches the
		// groups after this one), a check while no mailbox is stored, a
		// person's address. The mailbox is stored but stays off: once on,
		// the server would try it in the background, and when it last did
		// would vary from run to run.
		contract.Case{Name: "mail-settings", Path: "/api/fax/mail-to-fax", Roles: admins},
		contract.Case{Name: "mail-check-without-mailbox", Method: "POST", Path: "/api/fax/mail-to-fax/check", Roles: admins},
		contract.Case{Name: "mail-me-off", Path: "/api/fax/mail-to-fax/me"},
		contract.Case{Name: "mail-secret-off", Method: "POST", Path: "/api/fax/mail-to-fax/me/secret", Roles: contract.Roles("user")},
		contract.Case{
			Name: "mail-settings-without-step-up", Method: "PATCH", Path: "/api/fax/mail-to-fax",
			Body: map[string]any{"max_per_hour": 9}, Roles: admins,
		},
		contract.Case{
			Name: "mail-settings-without-proof", Method: "PATCH", Path: "/api/fax/mail-to-fax", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"enabled": true, "host": "imap.example.com", "username": "fax@example.com", "password": "contract-imap-password",
				"address": "fax@example.com", "secrets": false},
		},
		contract.Case{
			Name: "mail-settings-save", Method: "PATCH", Path: "/api/fax/mail-to-fax", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"enabled": false, "host": "imap.example.com", "username": "fax@example.com", "password": "contract-imap-password",
				"address": "fax@example.com", "authserv_id": "mx.example.com", "max_per_hour": 9},
		},
		contract.Case{
			Name: "mail-settings-new-host", Method: "PATCH", Path: "/api/fax/mail-to-fax", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"host": "imap2.example.com"},
		},
		contract.Case{Name: "mail-me", Path: "/api/fax/mail-to-fax/me", Volatile: []string{"data.personal_address"}},
		contract.Case{Name: "mail-secret", Method: "POST", Path: "/api/fax/mail-to-fax/me/secret", Roles: contract.Roles("user", "owner"),
			Volatile: []string{"data.personal_address"}},
		contract.Case{
			Name: "mail-settings-back", Method: "PATCH", Path: "/api/fax/mail-to-fax", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"enabled": false, "max_per_hour": 20},
		},
		// Printers: the test server has none and reaches none, so these are the
		// refusals; printing is in console/fax_printers_routes_test.go and
		// fax/prints_test.go. Looking for printers answers what stands in the
		// network of whoever runs this, so only its refusals are recorded.
		contract.Case{Name: "printers", Path: "/api/fax/printers"},
		contract.Case{Name: "printers-find", Path: "/api/fax/printers/found", Roles: contract.Roles("signed-out", "manager")},
		contract.Case{
			Name: "printer-create-without-step-up", Method: "POST", Path: "/api/fax/printers", Roles: admins,
			Body: map[string]any{"address": "printer.example.com"},
		},
		contract.Case{
			Name: "printer-create-no-printers-address", Method: "POST", Path: "/api/fax/printers", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"address": "169.254.169.254"},
		},
		contract.Case{
			Name: "printer-create-copies-invalid", Method: "POST", Path: "/api/fax/printers", Roles: admin, Headers: bearer, NoCookies: true,
			Body:    map[string]any{"address": "printer.example.com", "copies": 99},
			BadBody: "more copies than a printer makes, which the server refuses",
		},
		contract.Case{Name: "printer-missing", Path: "/api/fax/printers/999999", Roles: admins},
		contract.Case{Name: "printer-update-missing", Method: "PATCH", Path: "/api/fax/printers/999999", Roles: admin, Headers: bearer, NoCookies: true, Body: map[string]any{"copies": 2}},
		contract.Case{Name: "printer-test-missing", Method: "POST", Path: "/api/fax/printers/999999/test", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "printer-trust-missing", Method: "POST", Path: "/api/fax/printers/999999/trust", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "printer-delete-missing", Method: "DELETE", Path: "/api/fax/printers/999999", Roles: admin, Headers: bearer, NoCookies: true},
		// Through a computer: its app offers the printers and takes them back
		contract.Case{
			Name: "computer-report", Method: "PUT", Path: "/api/fax/computers/0123456789abcdef0123456789abcdef", Roles: contract.Roles("signed-out", "user", "manager"),
			Body: map[string]any{"name": "Front desk", "printers": []map[string]any{{"name": "HP_Office", "label": "HP Office", "model": "HP LaserJet"}}, "jobs": []any{}, "held": []string{"1-0123456789ab"}},
		},
		contract.Case{Name: "computer-printers", Path: "/api/fax/printers", Roles: contract.Roles("manager", "owner"), Volatile: []string{"data.items[*].seen_at"}},
		contract.Case{
			Name: "computer-without-printers", Method: "PUT", Path: "/api/fax/computers/0123456789abcdef0123456789abcdef", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Front desk", "printers": []any{}, "jobs": []any{}},
		},
		contract.Case{
			Name: "computer-invalid", Method: "PUT", Path: "/api/fax/computers/front-desk", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Front desk", "printers": []any{}, "jobs": []any{}},
		},
		contract.Case{Name: "computer-document-missing", Path: "/api/fax/computers/0123456789abcdef0123456789abcdef/jobs/999999/document", Roles: contract.Roles("user", "manager")},
		contract.Case{Name: "computer-remove", Method: "DELETE", Path: "/api/fax/computers/0123456789abcdef0123456789abcdef", Roles: contract.Roles("signed-out", "manager")},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{fax_token_id}", Roles: admin},

		contract.Case{
			Name: "box-create", Method: "POST", Path: "/api/fax/boxes",
			Body: map[string]any{"name": "Contract fax", "kind": "shared", "number": "889", "fax_number": "+493023125089",
				"mail_to": []string{"fax@fernhill.example"}},
			Capture: map[string]string{"fax_box": "data.id"},
		},
		contract.Case{
			Name: "box2-create", Method: "POST", Path: "/api/fax/boxes",
			Body:    map[string]any{"name": "Contract inbox", "kind": "department", "number": "890"},
			Capture: map[string]string{"fax_box2": "data.id"},
		},
		contract.Case{
			Name: "box-invalid", Method: "POST", Path: "/api/fax/boxes",
			Body: map[string]any{"name": "Wrong", "kind": "personal"}, Roles: contract.Roles("owner"),
			BadBody: "a kind of box that does not exist, which the server refuses",
		},
		contract.Case{
			Name: "box-number-taken", Method: "POST", Path: "/api/fax/boxes",
			Body: map[string]any{"name": "Twin", "number": "200"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "boxes", Path: "/api/fax/boxes", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "boxes-mine", Path: "/api/fax/boxes", Query: url.Values{"mine": {"true"}, "limit": {"5"}}},
		// Every person with an extension and every department has a box of
		// their own; the server made them, nobody can delete them.
		contract.Case{Name: "boxes-sendable", Path: "/api/fax/boxes", Query: url.Values{"sendable": {"true"}, "kind": {"user"}}},
		contract.Case{
			Name: "own-boxes", Path: "/api/fax/boxes", Query: url.Values{"kind": {"department"}, "limit": {"1"}}, As: owner,
			Capture: map[string]string{"auto_box": "data.items[0].id"},
		},
		contract.Case{Name: "own-box-delete", Method: "DELETE", Path: "/api/fax/boxes/{auto_box}"},
		contract.Case{Name: "own-box-give-away", Method: "PATCH", Path: "/api/fax/boxes/{auto_box}", Body: map[string]any{"kind": "shared"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "boxes-bad-kind", Path: "/api/fax/boxes", Query: url.Values{"kind": {"personal"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "box-read", Path: "/api/fax/boxes/{fax_box}"},
		contract.Case{Name: "box-update", Method: "PATCH", Path: "/api/fax/boxes/{fax_box}", Body: map[string]any{"header": "Fernhill IT", "mail_members": false}},

		contract.Case{Name: "send-internal", Method: "POST", Path: "/api/faxes", Multipart: form("890", true)},
		contract.Case{Name: "send-from-own-box", Method: "POST", Path: "/api/faxes", Multipart: []contract.Part{
			{Field: "number", Content: []byte("890")},
			{Field: "file", FileName: "invoice.png", ContentType: "image/png", Content: png},
		}},
		contract.Case{Name: "send-not-a-document", Method: "POST", Path: "/api/faxes", Roles: contract.Roles("owner"),
			Multipart: append(form("890", false), contract.Part{Field: "file", FileName: "notes.txt", ContentType: "text/plain", Content: []byte("no fax")})},
		contract.Case{Name: "send-emergency", Method: "POST", Path: "/api/faxes", Roles: contract.Roles("owner"), Multipart: form("112", true)},
		contract.Case{Name: "send-without-file", Method: "POST", Path: "/api/faxes", Roles: contract.Roles("owner"), Multipart: form("890", false)},
		// The preview refuses what sending refuses and stores nothing; the
		// pictures are left out of the goldens (data URLs of the pages)
		contract.Case{Name: "preview", Method: "POST", Path: "/api/faxes/preview", Multipart: form("03023125950", true), Volatile: []string{"data.images"}},
		contract.Case{Name: "preview-own-box", Method: "POST", Path: "/api/faxes/preview", Roles: contract.Roles("owner"), Multipart: form("889", true)},
		contract.Case{Name: "preview-extension", Method: "POST", Path: "/api/faxes/preview", Roles: contract.Roles("owner"), Multipart: form("200", true)},
		contract.Case{Name: "preview-emergency", Method: "POST", Path: "/api/faxes/preview", Roles: contract.Roles("owner"), Multipart: form("112", true)},
		contract.Case{
			Name: "inbox", Path: "/api/faxes", Query: url.Values{"box_id": {"{fax_box2}"}, "direction": {"in"}},
			Capture: map[string]string{"fax_in": "data.items[0].id"},
		},
		contract.Case{
			Name: "outbox", Path: "/api/faxes", Query: url.Values{"box_id": {"{fax_box}"}, "direction": {"out"}},
			Capture: map[string]string{"fax_out": "data.items[0].id"},
		},
		contract.Case{Name: "unread", Path: "/api/faxes", Query: url.Values{"unread": {"true"}, "box_id": {"{fax_box2}"}}},
		contract.Case{Name: "faxes-mine", Path: "/api/faxes", Query: url.Values{"mine": {"true"}, "limit": {"5"}}},
		contract.Case{Name: "faxes-bad-status", Path: "/api/faxes", Query: url.Values{"status": {"lost"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "fax-read", Path: "/api/faxes/{fax_in}"},
		contract.Case{Name: "fax-document", Path: "/api/faxes/{fax_in}/document"},
		contract.Case{Name: "fax-mark-read", Method: "POST", Path: "/api/faxes/{fax_in}/read"},
		// The web caller's reader: a page picture depends on poppler-utils on
		// the server (limits says pdf), so only the answers before drawing
		// are recorded here; the drawing is in console/fax_reader_routes_test.go
		contract.Case{Name: "fax-page-missing", Path: "/api/faxes/{fax_in}/pages/9"},
		contract.Case{Name: "fax-page-bad-width", Path: "/api/faxes/{fax_in}/pages/1", Query: url.Values{"width": {"50"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "fax-mark-unread", Method: "POST", Path: "/api/faxes/{fax_in}/unread"},
		contract.Case{Name: "fax-print-no-printer", Method: "POST", Path: "/api/faxes/{fax_in}/print"},
		contract.Case{Name: "fax-printers", Path: "/api/faxes/{fax_in}/printers"},
		contract.Case{Name: "fax-print-no-such-printer", Method: "POST", Path: "/api/faxes/{fax_in}/print", Body: map[string]any{"printer_id": "999999"}},
		contract.Case{Name: "fax-forward", Method: "POST", Path: "/api/faxes/{fax_in}/forward", Body: map[string]any{"to": []string{"accounting@fernhill.example"}}},
		contract.Case{Name: "fax-forward-too-many", Method: "POST", Path: "/api/faxes/{fax_in}/forward", Roles: contract.Roles("owner"),
			Body:    map[string]any{"to": []string{"a@fernhill.example", "b@fernhill.example", "c@fernhill.example", "d@fernhill.example", "e@fernhill.example", "f@fernhill.example"}},
			BadBody: "six addresses, one more than a forward takes, which the server refuses"},
		// Where a fax may be forwarded is a setting (decision P109): only
		// listed domains refuses another, off refuses every forward. The
		// settings change with a token, which needs no step-up.
		contract.Case{
			Name: "forward-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:          map[string]any{"name": "Fax forwarding script", "permissions": []string{"server.config"}},
			Capture:       map[string]string{"forward_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"forward_token": "data.token"},
		},
		contract.Case{
			Name: "settings-forward-domains", Method: "PATCH", Path: "/api/fax/settings", Roles: contract.Roles("owner"),
			Headers: forwardBearer, NoCookies: true,
			Body: map[string]any{"forward": "domains", "forward_domains": []string{"Fernhill.Example"}},
		},
		// A domain in either form of an internationalised name is taken,
		// one that is no domain is refused by name (#1541).
		contract.Case{
			Name: "settings-forward-domains-idn", Method: "PATCH", Path: "/api/fax/settings", Roles: contract.Roles("owner"),
			Headers: forwardBearer, NoCookies: true,
			Body: map[string]any{"forward": "domains", "forward_domains": []string{"Fernhill.Example", "Bücher.example.", "xn--mnchen-3ya.example"}},
		},
		contract.Case{
			Name: "settings-forward-domain-invalid", Method: "PATCH", Path: "/api/fax/settings", Roles: contract.Roles("owner"),
			Headers: forwardBearer, NoCookies: true,
			Body: map[string]any{"forward_domains": []string{"fernhill.example", "*.fernhill.example"}},
		},
		contract.Case{Name: "limits-forward-domains", Path: "/api/fax/limits", Roles: contract.Roles("owner"), Volatile: []string{"data.pdf", "data.types"}},
		contract.Case{Name: "fax-forward-other-domain", Method: "POST", Path: "/api/faxes/{fax_in}/forward", Roles: contract.Roles("owner"),
			Body: map[string]any{"to": []string{"orders@supplies.example"}}},
		contract.Case{
			Name: "settings-forward-off", Method: "PATCH", Path: "/api/fax/settings", Roles: contract.Roles("owner"),
			Headers: forwardBearer, NoCookies: true, Body: map[string]any{"forward": "off"},
		},
		contract.Case{Name: "fax-forward-off", Method: "POST", Path: "/api/faxes/{fax_in}/forward", Roles: contract.Roles("owner"),
			Body: map[string]any{"to": []string{"accounting@fernhill.example"}}},
		contract.Case{
			Name: "settings-forward-back", Method: "PATCH", Path: "/api/fax/settings", Roles: contract.Roles("owner"),
			Headers: forwardBearer, NoCookies: true, Body: map[string]any{"forward": "any", "forward_domains": []string{}},
		},
		contract.Case{Name: "forward-token-revoke", Method: "DELETE", Path: "/api/tokens/{forward_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "fax-retry-received", Method: "POST", Path: "/api/faxes/{fax_in}/retry"},
		contract.Case{Name: "fax-cancel-sent", Method: "POST", Path: "/api/faxes/{fax_out}/cancel"},
		// A fax to an outside number waits in the queue (Asterisk is off):
		// it shows its stage, is cancelled, sent again and cancelled again.
		contract.Case{Name: "send-outside", Method: "POST", Path: "/api/faxes", Multipart: form("030 23125950", true),
			Capture: map[string]string{"fax_queued": "data.id"}},
		contract.Case{Name: "fax-queued-read", Path: "/api/faxes/{fax_queued}"},
		contract.Case{Name: "fax-cancel-queued", Method: "POST", Path: "/api/faxes/{fax_queued}/cancel"},
		contract.Case{Name: "fax-retry-cancelled", Method: "POST", Path: "/api/faxes/{fax_queued}/retry"},
		contract.Case{Name: "fax-cancel-again", Method: "POST", Path: "/api/faxes/{fax_queued}/cancel"},
		contract.Case{Name: "fax-queued-delete", Method: "DELETE", Path: "/api/faxes/{fax_queued}"},
		contract.Case{Name: "fax-queued-left", Method: "DELETE", Path: "/api/faxes/{fax_queued}", As: owner},
		contract.Case{Name: "fax-delete", Method: "DELETE", Path: "/api/faxes/{fax_in}"},
		contract.Case{Name: "faxes-delete", Method: "POST", Path: "/api/faxes/delete", Body: map[string]any{"ids": []string{"{fax_out}"}}},
		contract.Case{Name: "faxes-delete-empty", Method: "POST", Path: "/api/faxes/delete", Body: map[string]any{"ids": []string{}}, Roles: contract.Roles("owner")},
		// Several files become one fax, delivered at once to the second box and
		// deleted with it below
		contract.Case{Name: "send-several-files", Method: "POST", Path: "/api/faxes", Roles: contract.Roles("owner"),
			Multipart: append(form("890", true), contract.Part{Field: "file", FileName: "page-2.png", ContentType: "image/png", Content: png})},

		contract.Case{Name: "seed-did", Path: "/api/dids", Query: url.Values{"limit": {"1"}}, As: owner, Capture: map[string]string{"seed_did": "data.items[0].id"}},
		contract.Case{Name: "detection-set", Method: "PUT", Path: "/api/fax/detection/{seed_did}", Body: map[string]any{"box_id": "{fax_box}"}},
		contract.Case{Name: "detection", Path: "/api/fax/detection"},
		contract.Case{Name: "detection-remove", Method: "DELETE", Path: "/api/fax/detection/{seed_did}"},
		contract.Case{Name: "detection-set-picked", Method: "PUT", Path: "/api/fax/detection/{seed_did}"},
		contract.Case{Name: "did-takes-faxes", Path: "/api/dids/{seed_did}", Roles: contract.Roles("owner")},
		contract.Case{Name: "detection-remove-picked", Method: "DELETE", Path: "/api/fax/detection/{seed_did}", As: owner},
		contract.Case{Name: "detection-remove-again", Method: "DELETE", Path: "/api/fax/detection/{seed_did}", Roles: contract.Roles("owner")},

		contract.Case{
			Name: "person", Path: "/api/users", Query: url.Values{"q": {"e2e_user"}}, As: owner,
			Capture: map[string]string{"fax_person": "data.items[0].id"},
		},
		contract.Case{Name: "person-fax", Path: "/api/users/{fax_person}/fax"},
		contract.Case{Name: "person-fax-on", Method: "PUT", Path: "/api/users/{fax_person}/fax"},
		contract.Case{Name: "person-fax-off", Method: "DELETE", Path: "/api/users/{fax_person}/fax"},
		contract.Case{Name: "person-fax-left", Method: "DELETE", Path: "/api/users/{fax_person}/fax", As: owner},

		contract.Case{Name: "seed-trunk", Path: "/api/trunks", Query: url.Values{"limit": {"1"}}, As: owner, Capture: map[string]string{"seed_trunk": "data.items[0].id"}},
		contract.Case{Name: "line-detection-set", Method: "PUT", Path: "/api/fax/detection/lines/{seed_trunk}", Body: map[string]any{"box_id": "{fax_box}"}},
		contract.Case{Name: "line-detection", Path: "/api/fax/detection/lines"},
		contract.Case{Name: "line-detection-remove", Method: "DELETE", Path: "/api/fax/detection/lines/{seed_trunk}"},
		contract.Case{Name: "line-detection-remove-again", Method: "DELETE", Path: "/api/fax/detection/lines/{seed_trunk}", Roles: contract.Roles("owner")},

		contract.Case{Name: "box-delete", Method: "DELETE", Path: "/api/fax/boxes/{fax_box}"},
		contract.Case{Name: "box2-delete", Method: "DELETE", Path: "/api/fax/boxes/{fax_box2}"},
		contract.Case{Name: "box-left", Method: "DELETE", Path: "/api/fax/boxes/{fax_box}", As: owner},
		contract.Case{Name: "box2-left", Method: "DELETE", Path: "/api/fax/boxes/{fax_box2}", As: owner},
	)
}
