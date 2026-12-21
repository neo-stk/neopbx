# Where console/branding comes from

Made after neo-stk/neodesk, `neodesk-server/console/branding`, at commit 48f6d3f3d. Kept as
NeoPBX's own code from here on: a fix NeoDesk gets later is copied over by hand.

Copied:

- `svg.go` and `svg_test.go`: the SVG cleaner (allowlists of elements and attributes, links,
  style sheets, the XML reading). `SanitizeSVG` takes a string instead of a JavaScript-shaped
  value, the test of the shipped pictures reads NeoPBX's logo files, and the notes on NeoDesk's
  bug list are gone.

Written new for NeoPBX, after NeoDesk's model:

- `service.go`: the settings live in `server_config` under `branding.*` (no `branding_config`
  table, no profiles), the admin's themes in `branding_themes`, the cache and the revision as in
  NeoDesk (a hash of what is in effect).
- `palette.go`, `colors.go`: the palettes of `config/theme-palettes.json`, the accent laid over
  them with its hover shade and tint (NeoDesk's `accentShades`), the text on the accent, and
  `/css/branding.css`.
- `contrast.go`: the contrast rule of `web-ui/tests/unit/contrast.test.ts` in Go. NeoDesk moves a
  brand accent to the nearest shade that reads (`readableAccent`) and only reports the contrast of
  its custom theme; NeoPBX refuses any palette an admin saves that breaks the rule, and names the
  pair, so what is stored is what is shown.
- `files.go`: uploads of the logo, the logo for dark backgrounds and the favicon, kept in the
  store. The type must match the bytes; SVG with parts the cleaner would remove is refused with
  those parts named, instead of stored cleaned.

Left out against NeoDesk:

- The client-branding half (company name, phone, contact for the apps), the branding mode and the
  "Powered by" badge: there is no "Powered by NeoPBX" art yet (neo-stk/branding `neopbx/` has
  none and `make_logo.py` makes no badge), see neo-stk/neopbx#39.
- Custom CSS. NeoDesk cleans it with patterns (tags, `@import`, `expression()`, `behavior`,
  `-moz-binding`, `javascript:` URLs). That keeps scripts out, but any rule can still hide
  controls, break the contrast rule or the layout of right-to-left pages, and the console's own
  checks cannot see it. An admin who needs more than the palettes asks for a setting.
- Custom fonts, background pictures, sign-in slides, profiles, export and import, the theme
  files of `themes/` as a picker, and the JavaScript value layer (`jsvalue.go`, `jsonparse.go`,
  `jsstring.go`, the Node oracles).
