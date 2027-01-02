package console

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/openapi"
)

// schemaCheck checks a decoded answer against a schema of openapi.json:
// types, enums, required members, no members the schema lacks. It covers
// what the certificate answers use.
type schemaCheck struct {
	t       *testing.T
	schemas map[string]any
}

func newSchemaCheck(t *testing.T) *schemaCheck {
	t.Helper()
	var doc struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openapi.Raw(), &doc); err != nil {
		t.Fatal(err)
	}
	return &schemaCheck{t: t, schemas: doc.Components.Schemas}
}

func (c *schemaCheck) check(path string, v any, schema map[string]any) []string {
	if ref, ok := schema["$ref"].(string); ok {
		return c.check(path, v, c.schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any))
	}
	if alts, ok := schema["oneOf"].([]any); ok {
		for _, a := range alts {
			if len(c.check(path, v, a.(map[string]any))) == 0 {
				return nil
			}
		}
		return []string{path + ": matches no alternative"}
	}
	if enum, ok := schema["enum"].([]any); ok {
		if !slices.Contains(enum, v) {
			return []string{fmt.Sprintf("%s: %v is not in %v", path, v, enum)}
		}
		return nil
	}
	if types := typesOf(schema["type"]); len(types) > 0 && !slices.Contains(types, jsonType(v)) {
		return []string{fmt.Sprintf("%s: %s, want %v", path, jsonType(v), types)}
	}
	var out []string
	switch x := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		for _, r := range asList(schema["required"]) {
			if _, ok := x[r.(string)]; !ok {
				out = append(out, path+"."+r.(string)+": missing")
			}
		}
		for k, val := range x {
			p, ok := props[k]
			if !ok {
				if schema["additionalProperties"] == false {
					out = append(out, path+"."+k+": not in the schema")
				}
				continue
			}
			out = append(out, c.check(path+"."+k, val, p.(map[string]any))...)
		}
	case []any:
		if items, ok := schema["items"].(map[string]any); ok {
			for i, e := range x {
				out = append(out, c.check(fmt.Sprintf("%s[%d]", path, i), e, items)...)
			}
		}
	}
	return out
}

func (c *schemaCheck) want(v any, name string) {
	c.t.Helper()
	if errs := c.check(name, v, map[string]any{"$ref": "#/components/schemas/" + name}); len(errs) > 0 {
		c.t.Errorf("the answer does not follow %s:\n  %s", name, strings.Join(errs, "\n  "))
	}
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func typesOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, e.(string))
		}
		return out
	}
	return nil
}

func jsonType(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if x == float64(int64(x)) {
			return "integer"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}
	return "object"
}

// The certificate routes: who may read and change, the step-up for a
// browser and not for a token, checked uploads, the settings, and answers
// that follow openapi.json and never hold a key.
func TestCertificateRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		schema := newSchemaCheck(t)
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.90")

		a := owner.do("GET", "/api/certificates", nil).want(t, 200, "status")
		schema.want(a.data(), "CertificateStatus")
		if a.data()["active_source"] != "self_signed" || a.data()["warning"] != "self_signed" {
			t.Errorf("first status: %s", a.raw)
		}
		mia.do("GET", "/api/certificates", nil).want(t, 403, "a manager reads")

		b, err := certs.SelfSigned("pbx.example.com", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		upload := map[string]any{"certificate_pem": string(b.CertPEM), "private_key_pem": string(b.KeyPEM)}
		if got := owner.do("POST", "/api/certificates/upload", upload).want(t, 403, "no step-up").code(); got != "step_up_required" {
			t.Errorf("code %q", got)
		}
		owner.stepUp(ownerPassword)
		other, _ := certs.SelfSigned("pbx.example.com", time.Now())
		bad := map[string]any{"certificate_pem": string(b.CertPEM), "private_key_pem": string(other.KeyPEM)}
		if got := owner.do("POST", "/api/certificates/upload", bad).want(t, 422, "wrong key").code(); got != "certificate_key_mismatch" {
			t.Errorf("code %q", got)
		}
		a = owner.do("POST", "/api/certificates/upload", upload).want(t, 200, "upload")
		schema.want(a.data(), "CertificateStatus")
		active := a.data()["active"].(map[string]any)
		if a.data()["source"] != "uploaded" || a.data()["active_source"] != "uploaded" || active["fingerprint_sha256"] != b.Info.Fingerprint {
			t.Errorf("after the upload: %s", a.raw)
		}
		if strings.Contains(string(a.raw), "PRIVATE KEY") {
			t.Error("the answer holds the key")
		}
		key := filepath.Join(s.srv.Deps().Config.DataDir, certs.Dir, "uploaded", certs.KeyFile)
		if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("key file: %v %v", fi, err)
		}

		// The audit log names the certificate, not the key.
		var details string
		if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'certificate.uploaded'`).Scan(&details); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(details, b.Info.Fingerprint) || strings.Contains(details, "PRIVATE") {
			t.Errorf("audit details %s", details)
		}
		// Times in the API's form: UTC with milliseconds and Z
		if !regexp.MustCompile(`"not_after":\s*"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`).MatchString(details) {
			t.Errorf("audit not_after not in the API's time form: %s", details)
		}

		// Settings: checked, saved, and an empty text removes the value.
		if got := owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "pbx_example"}).want(t, 422, "bad host").code(); got != "invalid_public_host" {
			t.Errorf("code %q", got)
		}
		a = owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "PBX.example.com", "acme_email": "admin@example.com", "warn_days": 30}).want(t, 200, "settings")
		if a.data()["public_host"] != "pbx.example.com" || a.data()["warn_days"] != float64(30) || a.data()["acme"].(map[string]any)["email"] != "admin@example.com" {
			t.Errorf("settings: %s", a.raw)
		}
		if v, ok, _ := db.GetConfig(t.Context(), "server.public_host"); !ok || v != "pbx.example.com" {
			t.Errorf("saved host %q %v", v, ok)
		}
		owner.do("PATCH", "/api/certificates/settings", map[string]any{"acme_email": ""}).want(t, 200, "clear")
		if _, ok, _ := db.GetConfig(t.Context(), "acme.email"); ok {
			t.Error("an empty mail address stays saved")
		}

		// A source without a certificate is refused; ACME cannot order
		// without a listener for a challenge.
		if got := owner.do("POST", "/api/certificates/source", map[string]any{"source": "files"}).want(t, 409, "files").code(); got != "certificate_no_certificate" {
			t.Errorf("code %q", got)
		}
		if got := owner.do("POST", "/api/certificates/acme/order", map[string]any{"force": true}).want(t, 409, "order").code(); got != "acme_no_challenge" {
			t.Errorf("code %q", got)
		}
		a = owner.do("POST", "/api/certificates/source", map[string]any{"source": "self_signed"}).want(t, 200, "self-signed")
		if a.data()["active_source"] != "self_signed" {
			t.Errorf("after the switch: %s", a.raw)
		}

		// An API token with server.config needs no step-up.
		made := owner.do("POST", "/api/tokens", map[string]any{"name": "certbot", "permissions": []string{"server.config"}}).want(t, 201, "token").data()
		script := s.client("192.0.2.95")
		script.bearer = made["token"].(string)
		a = script.do("POST", "/api/certificates/self-signed", nil).want(t, 200, "self-signed by token")
		if a.data()["active"].(map[string]any)["fingerprint_sha256"] == active["fingerprint_sha256"] {
			t.Error("no new certificate")
		}
		// A step-up counts for five minutes.
		s.clock.Add(6 * time.Minute)
		if got := owner.do("POST", "/api/certificates/self-signed", nil).want(t, 403, "old step-up").code(); got != "step_up_required" {
			t.Errorf("code %q", got)
		}
		for _, action := range []string{"certificate.uploaded", "certificate.settings_changed", "certificate.source_changed", "certificate.self_signed_requested"} {
			var n int
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil || n == 0 {
				t.Errorf("no audit entry %s (%v)", action, err)
			}
		}
	})
}

// One console address: while the server serves HTTPS itself, the
// certificate's host name and the console address of mails and passkeys
// may not name two hosts, and without an address of its own the console
// address follows the host name.
func TestCertificateHostAndConsoleAddressStayOneAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_HTTPS": "on"})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		address := func() any {
			return owner.do("GET", "/api/settings/accounts", nil).want(t, 200, "settings").data()["public_url"]
		}
		if a := address(); a != "" {
			t.Fatalf("before: %v", a)
		}
		owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "pbx.fernhill-it.example"}).want(t, 200, "host")
		if a := address(); a != "https://pbx.fernhill-it.example" {
			t.Errorf("the address does not follow the host name: %v", a)
		}
		// Saving another account setting with the derived address echoed back
		// must not pin server.public_url and block later host name changes
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example", "sessions_per_account": 7}).want(t, 200, "unchanged derived address")
		owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "pbx2.fernhill-it.example"}).want(t, 200, "rename host while address follows it")
		if a := address(); a != "https://pbx2.fernhill-it.example" {
			t.Errorf("the address stopped following the host name: %v", a)
		}
		owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "pbx.fernhill-it.example"}).want(t, 200, "host back")
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://console.fernhill-it.example"}); a.status != 409 || a.code() != "console_address_mismatch" {
			t.Errorf("an address on another host: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example:8443"}).want(t, 200, "same host")
		if a := owner.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "sip.fernhill-it.example"}); a.status != 409 || a.code() != "console_address_mismatch" {
			t.Errorf("a host name the address does not name: %d %s", a.status, a.raw)
		}
		if h := owner.do("GET", "/api/certificates", nil).data()["public_host"]; h != "pbx.fernhill-it.example" {
			t.Errorf("host after the refusal: %v", h)
		}
	})
}

// A new self-signed key goes into use only with its audit entry: when the
// entry cannot be written, the request fails and the key in use stays.
func TestANewSelfSignedKeyNeedsItsAuditEntry(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		fingerprint := func() any {
			return owner.do("GET", "/api/certificates", nil).want(t, 200, "status").data()["active"].(map[string]any)["fingerprint_sha256"]
		}
		before := fingerprint()
		refuse := `CREATE TRIGGER reject_cert_audit BEFORE INSERT ON audit_log WHEN NEW.action = 'certificate.self_signed_requested'
			BEGIN SELECT RAISE(FAIL, 'reject_cert_audit'); END`
		if db.Dialect() == store.Postgres {
			refuse = `ALTER TABLE audit_log ADD CONSTRAINT reject_cert_audit CHECK (action <> 'certificate.self_signed_requested')`
		}
		if _, err := db.Exec(t.Context(), refuse); err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/certificates/self-signed", nil).want(t, 500, "audit refused")
		if after := fingerprint(); after != before {
			t.Errorf("a new key went into use without its audit entry: %v, was %v", after, before)
		}
	})
}
