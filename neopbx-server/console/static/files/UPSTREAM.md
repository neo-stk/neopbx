# Where these files come from

Made from neo-stk/neodesk, `neodesk-server/console/static/files`, at commit 48f6d3f3d:

- `lang/`: the 26 language files hold exactly the keys the web console uses
  (`web-ui/tests/unit/lang-files.test.ts` checks it), each text taken from NeoDesk's file of the
  same language with "NeoDesk" written as "NeoPBX". Three keys are new names for NeoDesk texts:
  `home.title` (NeoDesk's `nav.dashboard`), `home.empty` (`fleet.unavailable_table`) and
  `notifications.empty` (`reports.no_rows`). Two spaces, keys sorted.
- `config/theme-palettes.json`: unchanged.
- `themes/`: NeoPBX's two themes, with the colours of `theme-palettes.json` (NeoDesk's theme files
  carried older colours and NeoDesk logo settings).
