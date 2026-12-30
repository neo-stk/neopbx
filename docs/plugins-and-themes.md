# Plugins and themes

NeoPBX uses a product-neutral package format (`schema_version: 1`) shared with NeoDesk. Both themes and plugins are packaged as `.neopkg` (standard zip) archives with a `manifest.json` file, optional detached Ed25519 signature (`signature.json`), and validated assets.

This document describes the package format, theme packages, signing rules, CSS allowlist, protected UI guard stylesheet, department overrides, recovery commands, and HTTP/CLI endpoints shipped in the first phase. Plugin runtime execution lands in a later pull request using the same manifest and policy core.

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
- Archives are bounded to 10 MB compressed, 20 MB uncompressed, 2 MB per asset, and 128 files. Entry count and size limits are checked before reading archive payloads on every import path. Absolute paths, `..`, backslashes, symlinks, and duplicate entries are rejected.
- JSON files (`manifest.json`, `signature.json`, directory envelopes, and directory indexes) reject duplicate keys at any nesting level and trailing tokens.
- Both light and dark palettes must pass WCAG contrast checks (`4.5:1` for text, `3.0:1` for borders and chart colours). Chrome colour pairs (`rail_text` on `rail_bg`, `rail_active_text` on `rail_active_bg`, `topbar_text` on `topbar_bg`, and `search_ink` on `search_bg` when set) must also reach `4.5:1`. Outgoing mail colour pairs (`ink` on `page_bg`, `muted` on `page_bg`, `button_text` on `accent`) and live-chat widget pairs (`text_light` on `surface_light`, `text_dark` on `surface_dark`) must also reach `4.5:1`.
- Optional `chrome` fields (`rail_active_bar`, `topbar_line`, `search_bg`, `search_ink`, `search_line`) and `login` surface tokens (`backdrop`, `box_bg`, `box_border`, `box_radius`) style the navigation chrome and framed sign-in box using typed values.
- Optional assets sit under `assets/` (PNG, JPEG, WebP, or sanitized SVG for logos; SVG or PNG for favicons; PNG or JPEG for mail logos; up to 6 `.woff2` font files under `assets/fonts/` with a `wOF2` header). SVGs containing scripts, event handlers, or external references are refused.
- All validated package metadata, raw custom CSS, and assets live in SQLite or PostgreSQL (`theme_packages` and `theme_package_assets`), so full database backups carry installed themes automatically.

## Example themes

Two reference themes live under `examples/themes/`:

- `examples/themes/slate-cyan/`: **Slate Cyan** (`org.neopbx.theme.slate-cyan`). Embedded in the server binary and seeded inactive by default so admins can preview or activate it directly under Settings > Appearance. It pairs a charcoal navigation rail and cyan active edge with a unified topbar, crisp `4px` corners, compact density, framed sign-in box, and light and dark operator Web Caller tokens.
- `examples/themes/minimal/`: **Minimal Starter** (`org.neopbx.theme.minimal`). A barebones theme defining light and dark palettes and a single SVG logo.

## Scoped custom CSS allowlist

Custom CSS (`styles/theme.css`, max 64 KB) is validated against a fixed positive allowlist on install and stored in raw form in the database. Whenever the theme cache loads, the server re-runs the sanitizer against the stored CSS and omits the stylesheet with a warning if it no longer matches the current allowlist.

- **Allowed targets:** a fixed list of UI part selectors (`.rail`, `.rail-item`, `.rail .rail-item`, `.topbar`, `.search-trigger`, `.topbar .search-trigger`, `.nav-rail`, `.nav-item`, `.sidebar`, `.subnav`, `.page-head`, `.section-head`, `.brand-mark`, `.brand-name`, `.public-root`, `.public-box`, `.np-app`, `.np-dialpad`, `.np-key`, `.np-call-card`), each with at most one trailing attribute selector from `data-theme`, `aria-current`, `aria-selected`, `aria-expanded`, or `dir`.
- **Allowed root variables:** `:root[data-theme='light']` and `:root[data-theme='dark']` may declare only the fixed chrome, chart series, radius, and font stack variables with typed values. They cannot be mixed with UI part selectors in the same rule.
- **Allowed properties and values:** colour properties (`#rgb`/`#rrggbb`/`#rrggbbaa`, `rgb()`/`rgba()`, `transparent`, `currentcolor`), border/outline widths (`0` to `4px`), border/outline styles and shorthands, `outline-offset` (`-4px` to `4px`), border radii (`0` to `24px`, `0` to `1.5rem`, `999px`), `box-shadow` (at most 2 layers, offsets `-4px` to `4px`, blur `0` to `12px`, spread `-2px` to `2px`), and typography adjustments (`font-weight`, `font-style`, `letter-spacing`, `text-transform`, `text-decoration`, `text-underline-offset`, `font-variant-numeric`).
- **Disallowed syntax:** backslash escapes, line breaks inside string literals, `!` characters in values, HTML markup delimiters, nested rules deeper than one `@media` block, unapproved `@media` features, and functions such as `url()`, `image()`, `src()`, `var()`, or `calc()`. All fonts and images come exclusively from validated manifest entries served by this server.

## Protected UI guard stylesheet

Every page loads `/css/theme-guard.css` as its own standalone stylesheet after `/css/branding.css`. It binds protected variables and element states directly on `.viewing-banner`, `[data-theme-protected]`, `[data-testid='emergency-only']`, `[role='dialog']`, `[role='alertdialog']`, and `[data-theme-reset]` to fixed light and dark literal colours with full visibility, opacity, and pointer interaction.

## Signing, pinning, and directory feeds

Packages and directory catalogs use detached Ed25519 signatures (`signature.json`) over canonical SHA-256 digests of `manifest.json` and all non-signature files.

- **Local uploads and URL installs:** unsigned packages require explicit confirmation (`allow_unsigned: true`). When `extensions.require_signed` is enabled, unsigned packages are refused everywhere.
- **Signer pinning and version order:** replacing a signed installed package with one signed by a different key (or unsigned) returns `409 theme_signer_changed` unless confirmed with `allow_signer_change`. Installing a lower SemVer version than the installed package returns `409 theme_downgrade_confirm_required` unless confirmed with `allow_downgrade`.
- **Directory feeds:** HTTPS only, fetched through `ssrfguard` (private networks blocked). Both the directory envelope and every package installed from a directory must carry a valid Ed25519 signature matching the configured key and SHA-256 digest. Directory indexes require an RFC 3339 `updated_at` timestamp; an index older than the last seen `last_index_updated_at` is refused with `422 directory_index_stale`.
- **Bad signatures:** any tampered or invalid signature is always rejected, even when unsigned local uploads are allowed.

## Permissions and scope

- **Owner only:** updating `require_signed_packages` (`PATCH /api/packages/policy`), adding or removing directory feeds (`POST`/`DELETE /api/packages/directories`), and adding or removing trusted Ed25519 keys (`POST`/`DELETE /api/packages/keys`) are restricted to the server owner (`403 owner_only_setting`). Browser writes also require step-up verification.
- `theme.manage` (system role: `owner`, `system_admin`): install, upload, export, activate, reset, and delete server-wide theme packages, and inspect policies, directories, and trusted keys. Browser writes require step-up verification.
- `theme.department` (department role: `manager`, `group_admin`, plus system roles): assign a department-configurable installed theme package, mode, or accent override to that department.
- **Asset visibility:** assets of the active server-wide theme are public (`GET /themes/{id}/asset`). Assets of inactive theme packages are served only to accounts with `theme.manage` or members of a department assigned that theme, returning `404` otherwise and sending `Cache-Control: private, no-cache` with `Vary: Cookie`.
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
| `GET /css/theme-guard.css` | Public | Standalone protected UI guard stylesheet |
| `GET /api/theme/active` | Public / optional auth | Resolved theme JSON (`?safe=1` forces built-in) |
| `GET /themes/{id}/asset` | Active: public; inactive: `theme.manage` or assigned dept | Validated theme asset file (`?path=...&v=...`) with strict CSP |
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
| `PATCH /api/packages/policy` | Owner + `theme.manage` + step-up | Update `require_signed_packages` policy |
| `GET /api/packages/directories` | `theme.manage` | List directory feeds |
| `POST /api/packages/directories` | Owner + `theme.manage` + step-up | Add signed HTTPS directory feed |
| `DELETE /api/packages/directories/{id}` | Owner + `theme.manage` + step-up | Remove directory feed |
| `GET /api/packages/directories/{id}/catalog` | `theme.manage` | Fetch and verify signed directory catalog |
| `GET /api/packages/keys` | `theme.manage` | List trusted publisher Ed25519 keys |
| `POST /api/packages/keys` | Owner + `theme.manage` + step-up | Add trusted publisher key |
| `DELETE /api/packages/keys/{id}` | Owner + `theme.manage` + step-up | Remove trusted publisher key |

## Outgoing emails and live-chat widgets

When a theme package is active server-wide, outgoing emails rendered by `brandmail` automatically adopt the theme's light and dark palette, explicit `mail` overrides (`page_bg`, `ink`, `muted`, `rule`, `accent`, `button_text`, `font`, `radius`), app name, and optional inline PNG/JPEG `assets.mail_logo`. Invalid values fall back to NeoPBX's built-in defaults, and the inline logo width scales proportionally to a `32px` height.

The live-chat widget's public configuration (`GET /widget/v1/w/{key}/config`) includes an optional `theme` object (`accent`, `surface_light`, `surface_dark`, `text_light`, `text_dark`, `radius`) resolved for the widget's department. When no theme package applies, `theme` is omitted and the widget keeps its built-in defaults. Explicit per-widget colours configured by an admin take precedence over the theme's default `accent`.

## Desktop app and browser extension

The desktop app's native pages (setup, incoming call alert, link confirmation, HID picker, screen picker, and offline screen) and the browser extension's pages (popup, options, and confirmation window) read validated theme tokens from `GET /api/theme/active`.

- Only validated `#rrggbb` colours, pixel radii, and light/dark modes are accepted. Contrast checks run on text, call action buttons, and accent text; pairs that fall below `4.5:1` fall back to built-in defaults.
- Raw custom CSS is never injected into Electron or browser extension origins.
- The browser extension caches the validated theme in extension storage so popup and confirmation windows draw with the active palette before contacting the server. Clearing the pairing resets the cached theme.
- The desktop app fetches the active theme per configured phone system and returns it through `neopbx:texts`.

## Web Caller layout mode

Theme packages may set `caller.layout` to `quiet` (default) or `operator`. In `operator` mode, `/console-boot.js` sets `data-caller-layout="operator"` on `<html>` (skipped when `?safe_theme=1` is present):

- The Web Caller switches its sidebar to a compact dark navigation rail matching the console chrome tokens (`--rail-bg`, `--rail-ink`, `--rail-current-bg`, `--rail-current-ink`, `--np-rail-bar`), uses the active theme logo on the rail, tightens the topbar and search field corners, and narrows the list column.
- Phone-width navigation (`PhoneBar`), keyboard focus order, emergency screens, the call bar with **Hang up**, recording notices, and the **Reset to standard theme** button remain in the same place and keep their protected styling across every layout.

## Planned follow-up PRs

- Part 3 (4 PRs, branched from `main`): plugin sandbox helper process (limits and tests first), rights/storage with migration `0150`, network and host-bound secrets, and routes/events.
- Part 4: plugin pages (separate-origin or sandboxed frame design reviewed first) and NeoPBX phone hooks.
- Part 5: mobile app theme sync and declarative plugin cards.
