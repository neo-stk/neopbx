# Plugins and themes

NeoPBX uses a product-neutral package format (`schema_version: 1`) shared with NeoDesk. Both themes and plugins are packaged as `.neopkg` (standard zip) archives with a `manifest.json` file, optional detached Ed25519 signature (`signature.json`), and validated assets.

This document describes the package format, theme packages, signing rules, CSS security policy, department overrides, recovery commands, and HTTP/CLI endpoints shipped in the first phase. Plugin runtime execution lands in a later pull request using the same manifest and policy core.

## Package format

Every package archive contains `manifest.json` at its root:

```json
{
  "schema_version": 1,
  "id": "org.example.theme.brand",
  "kind": "theme",
  "name": "Example Brand",
  "version": "1.0.0",
  "description": "Custom colours and logo for the console and web caller.",
  "author": "Example Org",
  "license": "AGPL-3.0-or-later",
  "products": ["any"],
  "department_configurable": true,
  "theme": {
    "default_mode": "light",
    "tokens": {
      "light": {
        "palette": {
          "bgPrimary": "#ffffff",
          "bgSecondary": "#f4f6f8",
          "bgTertiary": "#e7ecf0",
          "bgElevated": "#ffffff",
          "textPrimary": "#171c20",
          "textSecondary": "#4a555e",
          "borderPrimary": "#6f7b85",
          "borderSecondary": "#d8dfe5",
          "accentBlue": "#006d9c",
          "accentGreen": "#176b3a",
          "accentRed": "#b42318",
          "accentYellow": "#7c4d00",
          "accentPurple": "#435664"
        },
        "radius": "5px",
        "density": "default"
      },
      "dark": {
        "palette": {
          "bgPrimary": "#16191c",
          "bgSecondary": "#1e2226",
          "bgTertiary": "#282d32",
          "bgElevated": "#22272b",
          "textPrimary": "#e8edf1",
          "textSecondary": "#9eabb5",
          "borderPrimary": "#6c7882",
          "borderSecondary": "#31373d",
          "accentBlue": "#38bdf8",
          "accentGreen": "#5cd18b",
          "accentRed": "#ff8b7d",
          "accentYellow": "#f0be59",
          "accentPurple": "#a8bdc9"
        },
        "radius": "5px",
        "density": "default"
      }
    }
  }
}
```

Package rules enforced by `neopbx-server/extkit`:

- Package IDs use reverse-DNS lowercase notation (`org.example.theme.name`).
- `kind` is `theme` or `plugin`; `products` lists `any`, `neopbx`, or `neodesk`.
- Archives are bounded to 10 MB compressed, 20 MB uncompressed, and 128 files. Absolute paths, `..`, backslashes, symlinks, and duplicate entries are rejected.
- Both light and dark palettes must pass WCAG contrast checks (`4.5:1` for text, `3.0:1` for borders and chart colours). Chrome colour pairs (`rail_text` on `rail_bg`, `rail_active_text` on `rail_active_bg`, `topbar_text` on `topbar_bg`) must also reach `4.5:1`.
- Optional assets sit under `assets/` (PNG, JPEG, WebP, or sanitized SVG for logos; SVG or PNG for favicons; PNG or JPEG for mail logos; up to 6 `.woff2` font files under `assets/fonts/` with a `wOF2` header). SVGs containing scripts, event handlers, or external references are refused.
- All validated package metadata and assets live in SQLite or PostgreSQL (`theme_packages` and `theme_package_assets`), so full database backups carry installed themes automatically.

## Example themes

Two reference themes live under `examples/themes/`:

- `examples/themes/slate-cyan/`: **Slate Cyan** (`org.neopbx.theme.slate-cyan`). Embedded in the server binary and seeded inactive by default so admins can preview or activate it directly under Settings > Appearance. It pairs dark slate navigation chrome with crisp cyan highlights, light and dark workspaces, Web Caller tokens, geometric SVG marks, and a short scoped stylesheet.
- `examples/themes/minimal/`: **Minimal Starter** (`org.neopbx.theme.minimal`). A barebones theme defining light and dark palettes and a single SVG logo.

## Scoped custom CSS policy

Custom CSS (`styles/theme.css`, max 64 KB) is parsed by a structured CSS tokenizer and checked against explicit allowlists before storage.

- No `url()`, no `@import`, no `@font-face`, no remote resources, and no backslash escapes. All fonts and images come exclusively from validated manifest entries served by this server.
- No generated content (`content`, `::before`, `::after`), no `!important`, no `expression()`, `attr()`, `image-set()`, or HTML markup delimiters.
- Only `@media` rules with safe features (`prefers-color-scheme`, `prefers-reduced-motion`, `prefers-contrast`, `min-width`, `max-width`, `pointer`, `hover`) are allowed.
- Only safe visual properties (colours, borders, radii, shadows, typography, padding, gaps, transitions) are accepted. Layout takeover rules such as `position`, `z-index`, `display`, `visibility`, `opacity`, `pointer-events`, `clip-path`, and `filter` are rejected.
- Attribute selectors are limited to a strict allowlist (`data-theme`, `aria-current`, `aria-selected`, `aria-expanded`, `dir`). Element selectors for `input`, `textarea`, `select`, and `form`, as well as `:has()`, are rejected so stylesheets cannot inspect what someone types.
- Selectors mentioning protected UI (`emergency`, `viewing-as`, `impersonat`, `left-out`, `recording`, `step-up`, `dialog`, `alertdialog`, `modal`, `scrim`, `backdrop`, `a11y`, `theme-protected`, `theme-reset`, `call-control`, `hangup`, `password`, `consent`, `idle-warning`, `session-over`) are rejected.
- Every active theme stylesheet ends with an immutable safety trailer that keeps visible `[data-theme-protected]`, `[data-theme-reset]`, `[data-testid='emergency-only']`, `[role='dialog']`, and `[role='alertdialog']` elements visible and interactive.

## Signing and directory feeds

Packages and directory catalogs use detached Ed25519 signatures (`signature.json`) over canonical SHA-256 digests of `manifest.json` and all non-signature files.

- **Local uploads and URL installs:** unsigned packages require explicit confirmation (`allow_unsigned: true`) and show a warning. When `extensions.require_signed` is enabled, unsigned packages are refused everywhere.
- **Directory feeds:** HTTPS only, fetched through `ssrfguard` (private networks blocked). Both the directory envelope and every package installed from a directory must carry a valid Ed25519 signature matching the configured key and SHA-256 digest.
- **Bad signatures:** any tampered or invalid signature is always rejected, even when unsigned local uploads are allowed.

## Permissions and scope

- `theme.manage` (system role: `owner`, `system_admin`): install, upload, export, activate, reset, and delete server-wide theme packages, manage trusted Ed25519 keys, directory feeds, and `require_signed_packages`. Browser writes require step-up verification.
- `theme.department` (department role: `manager`, `group_admin`, plus system roles): assign a department-configurable installed theme package, mode, or accent override to that department.
- **Sign-in isolation:** unauthenticated requests (sign-in, setup, public pages) always receive the server-wide theme only. Department overrides apply only after sign-in, and responses carry `Cache-Control: private, no-cache` and `Vary: Cookie` whenever overrides exist.

## Recovery

If an active theme ever breaks readability or layout, three independent recovery paths restore the built-in NeoPBX theme:

1. Open any page with `?safe_theme=1` (for example `/settings?safe_theme=1`). The boot script loads `/css/branding.css?safe=1`, which serves the built-in palette with zero custom theme CSS.
2. Click **Reset to standard theme** under Settings > Appearance (marked `data-theme-reset` and `data-theme-protected`).
3. Run on the server host:

```bash
neopbx-server theme status
neopbx-server theme reset
neopbx-server theme reset --all --reason "Recover console appearance"
```

A running server detects the revision bump within seconds and clears the theme without needing a restart.

## API and CLI

All routes are documented in `neopbx-server/openapi/openapi.json` and exposed through `neopbx themes ...` (and MCP tools) in `neopbx-server/pbxcli/commands.json`.

| Method and path | Permission | Purpose |
|---|---|---|
| `GET /api/theme/active` | Public / optional auth | Resolved theme JSON (`?safe=1` forces built-in) |
| `GET /themes/{id}/asset` | Public | Validated theme asset file (`?path=...&v=...`) with strict CSP |
| `GET /api/themes` | `theme.manage` or `theme.department` | List installed theme packages |
| `GET /api/themes/{id}` | `theme.manage` or `theme.department` | Read package details and manifest |
| `POST /api/themes/upload` | `theme.manage` + step-up | Upload `.neopkg`/`.zip` archive |
| `POST /api/themes/install-url` | `theme.manage` + step-up | Install from SSRF-guarded HTTPS URL |
| `POST /api/themes/install-directory` | `theme.manage` + step-up | Install signed package from directory feed |
| `POST /api/themes/{id}/activate` | `theme.manage` + step-up | Activate server-wide (`default` resets) |
| `POST /api/themes/reset` | `theme.manage` + step-up | Reset server-wide theme to built-in |
| `GET /api/themes/{id}/export` | `theme.manage` | Download `.neopkg` archive |
| `DELETE /api/themes/{id}` | `theme.manage` + step-up | Uninstall package (resets active if used) |
| `GET /api/departments/{id}/theme` | `theme.department` | Read department override |
| `PUT /api/departments/{id}/theme` | `theme.department` + step-up | Set department override |
| `DELETE /api/departments/{id}/theme` | `theme.department` + step-up | Clear department override |
| `GET /api/packages/policy` | `theme.manage` | Read `require_signed_packages` policy |
| `PATCH /api/packages/policy` | `theme.manage` + step-up | Update `require_signed_packages` policy |
| `GET /api/packages/directories` | `theme.manage` | List directory feeds |
| `POST /api/packages/directories` | `theme.manage` + step-up | Add signed HTTPS directory feed |
| `DELETE /api/packages/directories/{id}` | `theme.manage` + step-up | Remove directory feed |
| `GET /api/packages/directories/{id}/catalog` | `theme.manage` | Fetch and verify signed directory catalog |
| `GET /api/packages/keys` | `theme.manage` | List trusted publisher Ed25519 keys |
| `POST /api/packages/keys` | `theme.manage` + step-up | Add trusted publisher key |
| `DELETE /api/packages/keys/{id}` | `theme.manage` + step-up | Remove trusted publisher key |

## Planned follow-up PRs

- PR 2: apply theme packages to outgoing emails (`brandmail`), live-chat widget (`widget`), desktop app, and browser extension.
- PR 3: plugin runtime (migration `0150`, sandboxed in-process WebAssembly via Apache-2.0 `wazero` and external signed HTTPS plugins), KV storage, encrypted per-plugin secrets, event bus hooks, and custom plugin routes.
- PR 4: NeoPBX phone hooks (call flow steps, caller lookup/journal providers, call control and dial guardrails) plus UI plugin surfaces.
- PR 5: mobile app theme sync and declarative plugin cards.
