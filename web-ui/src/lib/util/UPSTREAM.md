# Where the helpers comes from

The files NeoPBX shares with NeoDesk (the components, styles, i18n runtime, the console's frame and
the state they need) moved to the shared UI kit, neo-stk/ui (the submodule `web-ui/kit`), on
10 December 2026; the kit's README names the commit it started from. What follows covers the files
that stayed here.

Copied from neo-stk/neodesk, `web-ui/src/lib/util`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

What changed:

- Removed: `app-links.ts` (remote desktop app links) and `wake-route.ts` (wake-on-LAN).
- `display.ts`: the platform helpers and the device icons are gone; avatar addresses take store
  ids (lowercase letters and digits).
- `storage.ts`: the keys are `neopbx_*`; the keys of NeoDesk's old pages are gone.
- `links.ts`: NeoPBX's documentation and repository; no Discord, no brand guide.
