# Where the shared state comes from

The files NeoPBX shares with NeoDesk (the components, styles, i18n runtime, the console's frame and
the state they need) moved to the shared UI kit, neo-stk/ui (the submodule `web-ui/kit`), on
10 December 2026; the kit's README names the commit it started from. What follows covers the files
that stayed here.

Copied from neo-stk/neodesk, `web-ui/src/lib/state`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

What changed:

- Removed: `devicePanel.svelte.ts` and `custom-roles.svelte.ts` (the bootstrap sends the role's
  name as `role_label`).
- `session.svelte.ts`: reads the NeoPBX bootstrap (snake_case members in the `{ success, data }`
  envelope, API-NEEDS.md), `isOwner` instead of `isSuperAdmin`, no emergency mode, the boot object
  is `window.__NEOPBX_BOOT__`.
- `avatars.svelte.ts`: asks `GET /api/users/avatars` itself (it lived in NeoDesk's audit API file).
