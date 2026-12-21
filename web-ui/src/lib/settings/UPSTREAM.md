# Where the settings frame comes from

The files NeoPBX shares with NeoDesk (the components, styles, i18n runtime, the console's frame and
the state they need) moved to the shared UI kit, neo-stk/ui (the submodule `web-ui/kit`), on
10 December 2026; the kit's README names the commit it started from. What follows covers the files
that stayed here.

Copied from neo-stk/neodesk, `web-ui/src/lib/settings`, at commit 48f6d3f3d. Kept as NeoPBX's own code from here on: a fix
that NeoDesk gets later is copied over by hand.

Only the frame was kept: `SettingsPageFrame`, `SettingsLayout`, `SettingsToc`, `SettingsGrid`,
`RangeField`, `dirty.ts`, `reveal.ts`, `reveal-event.ts`, the search (`search.ts`, `search-index.ts`,
`search-terms.ts`), `tabs.ts` and `side-rows.css`. What changed:

- Every NeoDesk tab and setting is gone: the settings list starts empty, the places are the
  General tab and Your account, and a page that adds settings adds its rows.
- `placeAllowed` takes `can()` and the owner instead of NeoDesk's admin roles.
- `reveal.ts`: the id aliases start empty and can be passed in.
