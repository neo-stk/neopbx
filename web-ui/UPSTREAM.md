# Where web-ui comes from

The files NeoPBX shares with NeoDesk (the components, styles, i18n runtime, the console's frame and
the state they need) moved to the shared UI kit, neo-stk/ui (the submodule `web-ui/kit`), on
10 December 2026; the kit's README names the commit it started from. What follows covers the files
that stayed here.

Copied from neo-stk/neodesk, `web-ui`, at commit 48f6d3f3d (NeoDesk 4.0.24), as NeoPBX's own
console kit. Kept as NeoPBX's own code from here on: a fix NeoDesk gets later is copied over by
hand. The folders under `src/lib` have their own UPSTREAM.md with what changed there.

Kept with the same versions: `package.json` (minus the remote viewer's packages `@xterm/*`,
`jmuxer`, `protobufjs` and `tweetnacl`), the SvelteKit, Vite, TypeScript, ESLint and Prettier
configuration, the ESLint rules in `eslint-rules`, `vite-plugins/routes.ts` and `licenses.ts`, the
icon font tools in `scripts`, the fonts and the language flags in `static`, and the Playwright
harness (`e2e/fixtures.ts`, `roles.ts`, `global-setup.ts`, `local-origin.ts`, `sinks.ts`).

Removed: every NeoDesk area and page (devices, the remote viewer, CDAP, chat, the studio, the demo
mode, tickets, the setup guide and the rest), their API files, unit tests and Playwright specs,
`vite-plugins/protos.ts`, `src/lib/redirects.ts` (NeoDesk's old addresses), `src/lib/limits.ts`,
`scripts/demo`, the OS icons, the emoji and the "Powered by NeoDesk" art.

Changed:

- Names: `NEOPBX_*` environment variables, `neopbx_*` storage keys, `window.__NEOPBX_BOOT__`,
  `X-NeoPBX-*` headers, the product name NeoPBX.
- The NeoPBX logo files in `static/img/brand` (from neo-stk/branding, see the UPSTREAM.md
  there) replace NeoDesk's inline logo.
- `boot/console-boot.js` is new: NeoDesk wrote the boot script in Go
  (`neodesk-server/console/routes/console/boot.go`); here it is a file the server sends.
- The answers the console reads follow NeoPBX's API rules: one envelope, snake_case, RFC 3339
  times, `limit`, `offset` and `total` (API-NEEDS.md).
- `/kit` is also in a build made with `NEOPBX_KIT=1`, for screenshots and the browser tests.
- The public pages `/login`, `/setup` and `/set-password` start from NeoDesk's sign-in and
  password link pages; `src/lib/public/UPSTREAM.md` lists what was cut.
- New: `e2e/fixture-server.ts`, `e2e/kit.spec.ts`, `tests/fixtures`, `tests/unit/lang-files.test.ts`
  (replaces NeoDesk's i18n checks in Go and its `i18n-keys` test),
  `tests/unit/lint-no-literal-ui-text.test.ts`.
- The unit tests of everything kept were adapted to the NeoPBX shapes and sample data.

## The people pages

Users, one account, Departments, Roles, API tokens, Audit log, Your account and Settings ›
Sign-in were written for NeoPBX after NeoDesk's pages at the same commit: `routes/(console)/users`
(list, account page, `UserSheet`, `SignInAsDialog`), `routes/(console)/permissions` (roles and
panel access), `lib/account` (`PasswordAndTwoFactor`, `Sessions`, `ApiTokens`) and the audit log.
They keep NeoDesk's look and behaviour: the same table, row menus, sheets for editing, centred
dialogs for questions, a save bar per form and the danger zone at the end. No file was copied
as it is; the NeoPBX model (departments with a role per membership, system roles, ranks, panel
access per section, `npt_` tokens, step-up) differs too much.

Left out against NeoDesk: organizations and device groups, pending invites, CSV import and
export, bulk actions, temporary passwords and "change at next sign-in", personal data export and
erase, email confirmation, the role filter of the users list, user groups, client features in
panel access, and the security events list on Your account.

## The settings pages and the Asterisk page

Settings › General, › Appearance and › Network and the page Asterisk (`/phone-system`) were written
for NeoPBX in the frame copied from NeoDesk (`SettingsPageFrame`, `SettingRow`, the draft and the
changes bar). Appearance keeps the look of NeoDesk's Appearance and Branding tabs at the same
commit for the product name, the footer, the default theme, the accent, the logos and the
favicon, and NeoDesk's per-browser theme became a per-account one (`PATCH /api/me`). Left out:
the client branding for apps, custom CSS, fonts, background pictures, sign-in slides, branding
profiles with export and import, and the "Powered by" badge (no NeoPBX art yet, neo-stk/neopbx#39).
New against NeoDesk: themes of the admin's own with the contrast rule checked while picking
(`lib/settings/contrast.ts`, the same pairs as the server's check), and the restart prompt is the
restart of Asterisk (`lib/pbx/RestartActions.svelte`), not of the server.

## Single sign-on and the directory

Settings › Single sign-on and Settings › Directory, the provider buttons of the sign-in page and
the provider step-up were written for NeoPBX after NeoDesk's `lib/settings/tabs/SsoTab.svelte`,
`LdapTab.svelte`, `RoleMapEditor.svelte` and the single sign-on part of `LoginView.svelte` at the
same commit. They keep NeoDesk's settings rows, test actions next to the group they test and
write-only secrets. Changed: NeoPBX has several providers, so Single sign-on is a list with a
sheet per provider instead of one form; the group map gives a role per department
(`lib/identity/GroupMapEditor.svelte`); the directory test takes a username and shows the groups
it found. Left out: SAML, the switch that turns password sign-in off, "Prefer single sign-on"
(the automatic jump to the provider), the RustDesk desktop sign-in and the separate console
address of NeoDesk's split ports.

## Passkeys and mail

Passkeys on Your account, the passkey buttons of the sign-in page and the step-up dialog, the
request for a password link on `/set-password`, and Settings › Mail were written after NeoDesk's
`lib/account/Passkeys.svelte`, `lib/api/passkeys.ts`, `LoginView` and the SMTP part of its mail
settings at the same commit. `lib/api/passkeys.ts` keeps NeoDesk's browser half of the ceremony
(base64url, the options as bytes, the answer as JSON, a closed dialog as `PasskeyCancelled`) as
it is; the calls follow NeoPBX's routes, which hand out a ceremony token instead of keeping the
challenge in the session. Left out: the passkey a role requires at sign-in, passkeys of other
accounts on the account page, the proof that NeoDesk hands to code fields (NeoPBX's step-up takes
the passkey itself), the mail settings' alert address, test mail templates and the mail log
filters. A password link now goes to the account's address by mail when the server can send it,
and the link view says so.
