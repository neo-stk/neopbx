# Where the shell comes from

The files NeoPBX shares with NeoDesk (the components, styles, i18n runtime, the console's frame and
the state they need) moved to the shared UI kit, neo-stk/ui (the submodule `web-ui/kit`), on
10 December 2026; the kit's README names the commit it started from. What follows covers the files
that stayed here.

Copied from neo-stk/neodesk, `web-ui/src/lib/shell`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

What changed:

- The navigation is the server's alone: `nav-model.ts` finds the current page by its address
  (`pageKey(nav, path, search)`) instead of NeoDesk's page key table, and the bottom bar shows the
  pages the server marks with `bottom`.
- Removed from the shell: chat, quick support, the device panel, remote sessions, the demo banner,
  the setup guide, the restart prompt, the emergency banner and the registration count.
- `live-events.svelte.ts`: one socket `/ws/console-events` for every signed-in person, handing
  every event to listeners; `notifications.svelte.ts`: generic notifications whose text the server
  writes.
- `SearchDialog`: devices and people became the server's records (`GET /api/search`).
- `AccountMenu`: no signed-in devices sheet and no API token item (Your account has them).
- `BrandLogo`: draws the NeoPBX logo files (`static/img/brand`) instead of NeoDesk's inline SVG.
- `Sidebar`: an uploaded logo or the NeoPBX logo; the footer names the version, no
  "Powered by" badge.
- `session-guard`, `a11y`: snake_case policy, `neopbx_*` keys, no migration of NeoDesk's old keys.
