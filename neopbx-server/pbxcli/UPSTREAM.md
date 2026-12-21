# Upstream

Package pbxcli is copied from neo-stk/neodesk `neodesk-server/ndcli` at commit 48f6d3f3d.

## What was kept

The design: one data table, commands.json, in which each command maps to one API route with its
path arguments, flags, permission, the rows to show and whether it destroys something. The same
table drives --help, shell completion, `neopbx describe` (JSON and Markdown), the reference that
cmd/clidocs writes and the MCP server. The excluded list names each route the command line leaves
out with its reason, and coverage tests fail for a route with neither. Also kept: the option
parser, login and the config file with its owner check (mode 600 on Unix, the access list on
Windows), the rule that a saved token goes only to the address it was saved for, plain HTTP only
to this machine, no redirects, the output for people (tables, records, times in the machine's
zone, units by name suffix, control characters replaced), the exit statuses, `neopbx local`, and
the MCP server's read-only default with --allow-writes, --allow-exec, --allow-secrets,
--allow-agent-confirm, --groups and --compact.

## What changed

- Names: neopbx, NEOPBX_URL, NEOPBX_TOKEN, NEOPBX_CONFIG, NEOPBX_CA_CERT, NEOPBX_ALLOW_HTTP,
  tokens start with npt_, neopbx/config.json in the user's config folder.
- The command table starts with the routes NeoPBX has; NeoDesk's 770 commands are not copied.
  New fields: `public` (the route needs no sign-in: the command runs without a token), `list`
  (the route answers a page: the command gets --limit, --offset and --all) and `changes_access`
  (replaces NeoDesk's path pattern for routes that change who may do what). Route patterns are
  Go patterns only; the Express forms and "ALL" are gone. Parse refuses unknown fields, argument
  names that differ from the route's parameters, body flags on reads and flags with a reserved
  name.
- New output form `--value FIELD` for scripts, and a line that says which rows of a list a page
  shows. A write without fields sends no body (NeoDesk sent `{}`).
- The coverage tests read NeoPBX's route table and openapi.json, not a contract route list; a
  test checks each command's permission, `public` and `list` against openapi.json, and that a
  DELETE command is destructive.
- The MCP server speaks the current revision 2026-07-28 (no handshake, `_meta` on each request,
  `server/discover`, `resultType`, elicitation as an `input_required` result with a signed
  `requestState`) as well as the handshake revisions 2025-11-25, 2025-06-18 and 2025-03-26. An
  unknown tool is a JSON-RPC error -32602, as the specification says.
- The reference (reference.go) is a function cmd/clidocs and a test share; the repository keeps no
  copy of it.
- Left out: cli_setup.go and cli_client.go (NeoDesk's installer and desktop app), container.go
  (the warning about a sign-in saved inside the NeoDesk image), version_notice.go (the server
  sends no version header yet), the PowerShell completion and NeoDesk's API token rules text.
