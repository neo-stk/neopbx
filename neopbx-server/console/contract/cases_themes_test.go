//go:build contract

package contract_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"net/url"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Theme packages, department theme overrides, signed directory feeds, trusted
// publisher keys, and package trust policy. Browser writes need step-up, and
// trust settings (policy, directories, trusted keys) require the owner role.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:themes_token}"}
	ownerBearer := map[string]string{"Authorization": "Bearer {secret:owner_themes_token}"}

	seed := bytes.Repeat([]byte{0x42}, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pubB64 := base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	pkgBytes := buildContractThemeZip()

	contract.Group("themes",
		// Public active theme endpoint (default and safe=1 recovery).
		contract.Case{Name: "active", Path: "/api/theme/active", Roles: admins},
		contract.Case{Name: "active-safe", Path: "/api/theme/active", Query: url.Values{"safe": {"1"}}, Roles: contract.Roles("signed-out")},

		// Seeded Slate Cyan theme package read, asset access (404 signed out when inactive, 200 for system_admin), and export.
		contract.Case{
			Name: "list", Path: "/api/themes", Roles: admins,
			Capture: map[string]string{"slate_id": "data.items[0].id"},
		},
		contract.Case{Name: "read", Path: "/api/themes/{slate_id}", Roles: admins},
		contract.Case{
			Name: "asset", Path: "/themes/{slate_id}/asset",
			Query: url.Values{"path": {"assets/logo-light.svg"}}, Roles: contract.Roles("signed-out", "system_admin"),
			Volatile: []string{"$"},
		},
		contract.Case{
			Name: "asset-missing", Path: "/themes/{slate_id}/asset",
			Query: url.Values{"path": {"assets/missing.svg"}}, Roles: contract.Roles("signed-out"),
		},
		contract.Case{
			Name: "export", Path: "/api/themes/{slate_id}/export",
			Roles: admins, Volatile: []string{"$"},
		},

		// Browser write without step-up is refused.
		contract.Case{
			Name: "activate-without-step-up", Method: "POST", Path: "/api/themes/{slate_id}/activate",
			Roles: admins,
		},

		// Mint temporary system_admin API token for theme install/activate/department routes.
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Themes contract script", "permissions": []string{"theme.manage", "theme.department"}},
			Roles:         admin,
			Capture:       map[string]string{"themes_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"themes_token": "data.token"},
		},

		// Upload unsigned theme: refused without confirmation, then accepted.
		contract.Case{
			Name: "upload-unsigned-refused", Method: "POST", Path: "/api/themes/upload",
			Multipart: []contract.Part{{Field: "file", FileName: "contract.neopkg", ContentType: "application/zip", Content: pkgBytes}},
			Roles:     admin, Headers: bearer, NoCookies: true,
			Volatile: []string{"conflict.next_sha256"},
		},
		contract.Case{
			Name: "upload", Method: "POST", Path: "/api/themes/upload",
			Multipart: []contract.Part{
				{Field: "file", FileName: "contract.neopkg", ContentType: "application/zip", Content: pkgBytes},
				{Field: "allow_unsigned", Content: []byte("true")},
			},
			Roles: admin, Headers: bearer, NoCookies: true,
			Capture: map[string]string{"uploaded_id": "data.id"},
		},
		contract.Case{
			Name: "activate", Method: "POST", Path: "/api/themes/{uploaded_id}/activate",
			Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: []string{"data.revision", "data.css_url"},
		},
		contract.Case{
			Name: "reset", Method: "POST", Path: "/api/themes/reset",
			Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: []string{"data.revision", "data.css_url"},
		},
		contract.Case{
			Name: "delete", Method: "DELETE", Path: "/api/themes/{uploaded_id}",
			Roles: admin, Headers: bearer, NoCookies: true,
		},

		// URL and directory install refusals (no outbound network calls).
		contract.Case{
			Name: "install-url-blocked", Method: "POST", Path: "/api/themes/install-url",
			Body:  map[string]any{"url": "http://127.0.0.1/theme.neopkg", "allow_unsigned": true},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "install-directory-missing", Method: "POST", Path: "/api/themes/install-directory",
			Body:  map[string]any{"directory_id": contract.MissingID, "package_id": "org.neopbx.theme.missing"},
			Roles: admin, Headers: bearer, NoCookies: true,
		},

		// Department post-sign-in theme override lifecycle.
		contract.Case{
			Name: "department-pick", Path: "/api/departments",
			Roles: admin, Headers: bearer, NoCookies: true,
			Capture: map[string]string{"dept_id": "data.items[0].id"},
		},
		contract.Case{
			Name: "department-read", Path: "/api/departments/{dept_id}/theme",
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "department-set", Method: "PUT", Path: "/api/departments/{dept_id}/theme",
			Body:  map[string]any{"theme_package_id": "{slate_id}", "theme_mode": "dark"},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "department-clear", Method: "DELETE", Path: "/api/departments/{dept_id}/theme",
			Roles: admin, Headers: bearer, NoCookies: true,
		},

		// System admin cannot modify owner-only package trust settings.
		contract.Case{Name: "policy-read", Path: "/api/packages/policy", Roles: admins},
		contract.Case{
			Name: "policy-enable-non-owner", Method: "PATCH", Path: "/api/packages/policy",
			Body:  map[string]any{"require_signed_packages": true},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "directories-list", Path: "/api/packages/directories", Roles: admins},
		contract.Case{
			Name: "directory-add-non-owner", Method: "POST", Path: "/api/packages/directories",
			Body: map[string]any{
				"name":       "Contract feed",
				"url":        "https://example.invalid/index.json",
				"key_id":     "contract-key-1",
				"public_key": pubB64,
			},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "keys-list", Path: "/api/packages/keys", Roles: admins},
		contract.Case{Name: "signers-list", Path: "/api/packages/signers", Roles: admins},
		contract.Case{
			Name: "signer-lift-non-owner", Method: "DELETE", Path: "/api/packages/signers/org.neopbx.theme.missing",
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "key-add-non-owner", Method: "POST", Path: "/api/packages/keys",
			Body: map[string]any{
				"key_id":     "contract-pub-1",
				"name":       "Contract Publisher",
				"public_key": pubB64,
			},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{themes_token_id}", Roles: admin},

		// Mint temporary owner token for owner-only trust policy, directory, and key lifecycle.
		contract.Case{
			Name: "owner-token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Owner themes contract script", "permissions": []string{"theme.manage"}},
			Roles:         owner,
			Capture:       map[string]string{"owner_themes_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"owner_themes_token": "data.token"},
		},
		contract.Case{
			Name: "policy-enable", Method: "PATCH", Path: "/api/packages/policy",
			Body:  map[string]any{"require_signed_packages": true},
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{
			Name: "policy-restore", Method: "PATCH", Path: "/api/packages/policy",
			Body:  map[string]any{"require_signed_packages": false},
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{
			Name: "directory-add", Method: "POST", Path: "/api/packages/directories",
			Body: map[string]any{
				"name":       "Contract feed",
				"url":        "https://example.invalid/index.json",
				"key_id":     "contract-key-1",
				"public_key": pubB64,
			},
			Roles: owner, Headers: ownerBearer, NoCookies: true,
			Capture: map[string]string{"dir_id": "data.id"},
		},
		contract.Case{
			Name: "directory-catalog-missing", Path: "/api/packages/directories/" + contract.MissingID + "/catalog",
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{
			Name: "directory-delete", Method: "DELETE", Path: "/api/packages/directories/{dir_id}",
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{
			Name: "key-add", Method: "POST", Path: "/api/packages/keys",
			Body: map[string]any{
				"key_id":     "contract-pub-1",
				"name":       "Contract Publisher",
				"public_key": pubB64,
			},
			Roles: owner, Headers: ownerBearer, NoCookies: true,
			Capture: map[string]string{"key_id": "data.id"},
		},
		contract.Case{
			Name: "key-delete", Method: "DELETE", Path: "/api/packages/keys/{key_id}",
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{
			Name: "signer-lift-missing", Method: "DELETE", Path: "/api/packages/signers/org.neopbx.theme.missing",
			Roles: owner, Headers: ownerBearer, NoCookies: true,
		},
		contract.Case{Name: "owner-token-revoke", Method: "DELETE", Path: "/api/tokens/{owner_themes_token_id}", Roles: owner},
	)
}

func buildContractThemeZip() []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mod := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(name, content string) {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.Modified = mod
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			panic(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			panic(err)
		}
	}
	add("manifest.json", `{
  "schema_version": 1,
  "id": "org.neopbx.theme.contract-test",
  "kind": "theme",
  "name": "Contract Test",
  "version": "1.0.0",
  "description": "Deterministic theme archive for contract tests.",
  "author": "NeoPBX",
  "license": "AGPL-3.0-or-later",
  "products": ["any"],
  "department_configurable": true,
  "theme": {
    "default_mode": "system",
    "tokens": {
      "light": {
        "palette": {
          "bgPrimary": "#ffffff",
          "bgSecondary": "#f5f6f7",
          "bgTertiary": "#e9ecee",
          "bgElevated": "#ffffff",
          "textPrimary": "#1a1d20",
          "textSecondary": "#525b63",
          "borderPrimary": "#737d85",
          "borderSecondary": "#dadfe3",
          "accentBlue": "#1b5ec9",
          "accentGreen": "#1a6e39",
          "accentRed": "#b0261e",
          "accentYellow": "#7f5200",
          "accentPurple": "#495763"
        }
      },
      "dark": {
        "palette": {
          "bgPrimary": "#151719",
          "bgSecondary": "#1c2023",
          "bgTertiary": "#252a2e",
          "bgElevated": "#202428",
          "textPrimary": "#e5e9ec",
          "textSecondary": "#9ea7ae",
          "borderPrimary": "#6e7880",
          "borderSecondary": "#2e3439",
          "accentBlue": "#5ca6ff",
          "accentGreen": "#6bc98e",
          "accentRed": "#ff8d80",
          "accentYellow": "#e6b85c",
          "accentPurple": "#a5b7c4"
        }
      }
    },
    "assets": {
      "logo": "assets/logo.svg"
    }
  }
}`)
	add("assets/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" rx="3" fill="#1b5ec9"/></svg>`)
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
