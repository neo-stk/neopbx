# The command line

`neopbx` is the server binary under another name. Started as `neopbx` (a link or a copy named
so), or as `neopbx-server cli ...` under any name, it is a client of the server's API: each
command is one call of one route, with an API token. `neopbx local <command>` runs the server
binary's own commands (`migrate`, `config check`, `env template`, ...) on the server machine; it
reads the server's env file and needs no token. Like the server's commands, it stops with status 1
when `NEOPBX_ENV_FILE` names a file it cannot read.

The code is in `neopbx-server/pbxcli`, the dispatch in `neopbx-server/cli.go`. The command line's
own texts are English only. Sentences the server sends (errors, for example) arrive in the
account's language and are printed as they come.

```sh
neopbx login --url https://pbx.example.com     # once; paste the token when asked
neopbx server health
neopbx server languages --value code
neopbx describe --format markdown
neopbx mcp                                     # MCP tools for an AI agent, read only
```

## Sign-in and the config file

`neopbx login --url URL` reads an API token (prefix `npt_`) from standard input or the terminal,
asks the server who it belongs to (`GET /api/tokens/current`), and saves the address and the
token in `neopbx/config.json` in the user's config folder (`$XDG_CONFIG_HOME` or `~/.config` on
Linux). The file is written with mode 600 through a temporary file. Every command refuses a
config file that group or others may read or write, or that another user owns, and says
`chmod 600 FILE`. On Windows the same check reads the file's owner and access list.

```json
{
  "url": "https://pbx.example.com",
  "token": "npt_...",
  "ca_cert": "/etc/ssl/pbx-ca.pem"
}
```

Rules:

- The token goes as `Authorization: Bearer npt_...` and only to the address it was saved for.
  A command with another address (`--url`, `NEOPBX_URL`) needs a token for that address.
- A token from `--token`, `--token-file` or `NEOPBX_TOKEN` goes only to an address from a flag
  or the environment, never to one from the config file.
- Plain `http://` with a token works only for this machine (localhost) unless `--allow-http` is
  given. Redirects are not followed.
- `--ca-cert FILE` is saved; `--insecure` is never saved and warns on every use.
- `neopbx logout` forgets the token; `--revoke` first revokes it on the server
  (`DELETE /api/tokens/{id}`; a token may always revoke itself, a read-only one too).
  `neopbx whoami` shows the account with its roles, the token's name, whether it follows the
  account or holds its own permissions, whether it only reads, when it expires and the
  permissions it may use now. `neopbx config` shows where the address and the token come from,
  never the token.
- Tokens are made in the console (Admin › Settings › Integrations and API, API tokens), or for automation on the server
  machine with `neopbx local api-token create` ([accounts.md](accounts.md)): a token never makes
  another one.
  `neopbx api-tokens list` and `neopbx api-tokens revoke` need no permission, but a token without
  `token.create` lists and revokes only itself.

## Passwords and other secrets

A flag that takes a secret (a trunk's password, a backup passphrase, a client secret) has two
more forms that keep the value out of the command line, where every user of the machine can read
it in the process list and the shell keeps it in its history:

- `--<name>-stdin` reads the first line of standard input.
- `--<name>-fd N` reads the first line of the open file descriptor N (3 or higher), so standard
  input stays free for another secret: `neopbx trunks create ... --password-fd 3 3<password.txt`.

Several `-stdin` flags read one line each, in the order they are given on the command line:
`--settings-stdin --password-stdin` takes the settings from the first line and the password from
the second. Both forms read the value once and never print it. The plain `--<name> VALUE` still works and prints a
warning. Secrets in the environment are no better: the environment of a running process can be
read by root and the process's own user for as long as it runs.

## Environment variables of the command line

| Variable | What it is |
|---|---|
| `NEOPBX_URL` | the server's address |
| `NEOPBX_TOKEN` | the API token |
| `NEOPBX_CONFIG` | the config file |
| `NEOPBX_CA_CERT` | a CA certificate to trust for the server |
| `NEOPBX_ALLOW_HTTP` | 1 allows plain HTTP to another machine |

These are the command line's own variables. They are not settings of the server, so they are not
in the server's settings list, `neopbx-server env template` leaves them out and the console never
saves them. They keep these names, although they share the `NEOPBX_` prefix with the server's
settings. console/config's check of `NEOPBX_` names lets them through in package pbxcli only, and
refuses one that is also a server setting.

## Output and exit statuses

- For people: a list as a table with the columns the command names, a record as `name: value`
  lines, times in the machine's zone, sizes and durations by the unit in the field's name. Long
  values are cut. Control characters the server sends are replaced, so no answer can steer the
  terminal.
- `--json`: the server's whole answer, indented.
- `--value FIELD`: only that field, as the server sent it, one line per row; repeat it for more
  fields, separated by a tab. For scripts: `for id in $(neopbx extensions list --all --value id)`.
- `-o, --output FILE`: the answer as it is, into a file.
- Lists (`"list": true`): `--limit N`, `--offset N`, and `--all`, which reads page after page
  until `total` and shows all rows as one page.

| Status | Meaning |
|---|---|
| 0 | done |
| 1 | the server said no for another reason, or something unexpected went wrong |
| 2 | wrong command, argument or flag; or a destructive command without `--yes` off a terminal |
| 3 | no token, or the token was refused (HTTP 401) |
| 4 | the account or the token may not do this (HTTP 403) |
| 5 | nothing has that id or address (HTTP 404) |
| 6 | the server refused the input or it clashes (HTTP 400, 409, 413, 422) |
| 7 | too many requests (HTTP 429) |
| 8 | the server failed (HTTP 5xx) |
| 9 | the server could not be reached, or its certificate was refused |
| 10 | the config file cannot be used |

A refusal prints the server's sentence with the status and its code:
`neopbx: Diese Nebenstelle gibt es nicht. (HTTP 404, extension_not_found)`.

## The command table

`neopbx-server/pbxcli/commands.json` is data. It has three lists:

- `groups`: each group's `name` (the first word of its commands) and `summary`.
- `commands`: each command, below.
- `excluded`: each route the command line leaves out, with its `reason`.

A command:

| Field | What it holds |
|---|---|
| `name` | `"<group> <action>"`, lower case words with hyphens |
| `summary` | one sentence with a full stop; `--help`, the reference and the MCP tool show it |
| `description` | optional, a few more sentences |
| `route` | `"METHOD /path/{param}"`, exactly as in `console/routes` and `openapi.json` |
| `args` | the path parameters in order: `name` (the parameter's name) and `help` |
| `flags` | the command's options: `name`, `in` (`query` or `body`), `type` (`string`, `int`, `bool`, `list` for comma-separated texts, `json`), `help`, optional `required`, `enum`, `field` (the server's name when it differs from the flag's, like `ring_seconds` for `--ring-seconds`) and `secret` (adds `--<name>-stdin` and `--<name>-fd`) |
| `permission` | the route's permission, as `x-permission` in `openapi.json`; empty when a signed-in account is enough |
| `public` | true when the route needs no sign-in (`"security": []` in `openapi.json`): the command runs without a token |
| `list` | true when the route answers a page and takes `limit` and `offset`: the command gets `--limit`, `--offset` and `--all` |
| `rows`, `columns` | where the rows of a table are in the answer (default: the first list of objects) and which fields to show (default: up to six) |
| `destructive` | deletes or ends something for good: asks first, or needs `--yes`; every DELETE route is destructive |
| `exec` | runs something on the server or a phone (a call, a reboot): `neopbx mcp` offers it only with `--allow-exec` |
| `secrets` | the answer holds passwords, keys or tokens: `neopbx mcp` offers it only with `--allow-secrets` |
| `changes_access` | changes who may do what (users, roles, departments, tokens, sign-in settings): an AI agent needs the person's yes |
| `upload` | the multipart field a file goes in (`--file PATH`), or `*` to send the file as the whole body with `application/octet-stream` |
| `merge` | for a route that sets a whole group of settings: the command reads the current values first (GET on the same path, at this place in the answer, like `data`) and sends the ones not given unchanged |
| `examples` | command lines for `--help` and the reference |

## How to add a command for a new route

Every route needs a command or an exclusion in the same pull request as the route. Five tests
guard it:

- `TestEveryRouteHasACommandOrAReason` (pbxcli, against `openapi.json`) and
  `TestEveryRouteHasACommandOrAReasonInTheLiveTable` (console, against the route table) fail for a
  route with neither, and for a command or exclusion whose route does not exist.
- `TestCommandsFollowTheOpenAPIFile` fails when `permission`, `public` or `list` differ from the
  route's operation, or a DELETE command is not destructive.
- `TestTheReferenceDocumentsEveryCommand` fails when a command is missing from its group's page
  of the reference, and `TestClidocsWritesTheReference` when clidocs cannot write it.
- `TestTheTableIsValidAndCoversItsGroups` fails for a group without a command and for a summary
  that is no sentence. Loading the table also refuses an unknown field, a flag name the command
  line itself takes, and args that differ from the route's path parameters.

First decide whether the route belongs on the command line at all. The command line signs in only
with an API token, so a route a token cannot use gets an exclusion, not a command: routes behind
`a.SessionOnly` or `a.RequireStepUp` (the own password, profile and sessions, second-factor
enrolment, step-up, sign in as), the sign-in routes themselves, and what only the web console
loads.

The steps, for a new route `GET /api/extensions/{id}` with the permission `extension.view` and a
route `GET /api/extensions` that takes `limit`, `offset` and `search`:

1. Add the group once, if it is new:

   ```json
   {"name": "extensions", "summary": "Extensions: the numbers people have, with their devices and forwarding."}
   ```

2. Add the commands:

   ```json
   {
     "name": "extensions list",
     "summary": "List the extensions.",
     "route": "GET /api/extensions",
     "permission": "extension.view",
     "list": true,
     "columns": ["id", "number", "name", "status"],
     "flags": [
       {"name": "search", "in": "query", "type": "string", "help": "only extensions whose number or name holds this"}
     ],
     "examples": ["neopbx extensions list --search 20", "neopbx extensions list --all --value number"]
   },
   {
     "name": "extensions get",
     "summary": "Show one extension.",
     "route": "GET /api/extensions/{id}",
     "permission": "extension.view",
     "args": [{"name": "id", "help": "the extension's id, from neopbx extensions list"}]
   }
   ```

   A write takes its fields as `"in": "body"` flags; a delete gets `"destructive": true`, and so
   does a write that ends something for good (disabling an account, ending sessions). Also mark:

   - `"changes_access": true` for every write that changes who may sign in or what someone may
     do: making, disabling, enabling and deleting accounts, system roles, password links,
     departments and memberships, roles, panel access, sessions and tokens (a change of an
     account's name, mail address or language does not);
   - `"secrets": true` when the answer holds a password, a key, a token or a one-time link;
   - `"secret": true` on a flag that takes a password, so people can use `--<name>-stdin` or
     `--<name>-fd N`.

   Flag names are words with hyphens. Names the command line takes itself (`--limit`,
   `--offset`, `--all`, `--value`, `--json`, `--yes`, `--url`, `--token` and the rest of
   `reserved` in `table.go`) are refused: give the flag another name and the server's name in
   `field` (`api-tokens list --everyone` sends `all`). A query flag of type `bool` sends `true`
   or `false` as text, so the route must accept those words.

3. Or, for a route people never call from a shell (a websocket, a file the web app loads, a
   callback of an identity provider), add it to `excluded` with a reason of a sentence:

   ```json
   {"route": "GET /api/auth/oidc/callback", "reason": "The identity provider calls it during a browser sign-in; nobody calls it by hand."}
   ```

4. Run the tests (in `neopbx-server`). The reference is not in the repository, so there is
   nothing to generate:

   ```sh
   go test ./pbxcli/ ./cmd/clidocs/ ./console/
   ```

   Shell completion is built from the table when it runs (`neopbx completion bash`), so there
   is no file to generate for it.

5. If the group is new, the website needs its German summary and icon (`GERMAN` and `ICONS` in
   neopbx-website's `cli-reference.ts`), or its reference build stops.

## The reference

`go run ./cmd/clidocs -out DIR -version VERSION` writes the reference from the table: `index.md`
(usage, sign-in, groups, the flags every command takes, the environment, the exit statuses),
one `<group>.md` per group, `excluded.md` and `commands.json` (what `neopbx describe` prints).
The website's `cli-reference.ts` runs it in a checkout and turns the files into the pages under
[docs/command-line/reference](https://docs.neopbx.org/command-line/reference). The repository
keeps no copy, so two pull requests that add commands never conflict in it; to read the pages
before a release, run clidocs into a folder of your own.

## The MCP server

`neopbx mcp` serves the table's commands as MCP tools over standard input and output, one
JSON-RPC message per line, with the address and token the other commands use. Each command is
one tool (`server health` is `server_health`), its arguments and flags the input schema, and its
annotations say whether it only reads and whether it destroys something.

- Read only by default. `--allow-writes` adds the commands that change something,
  `--allow-exec` (with `--allow-writes`) those that run something, `--allow-secrets` those whose
  answer holds secrets. Uploads are never offered. `--groups a,b` narrows the tools, `--compact`
  offers two tools instead (`neopbx_commands` and `neopbx_run`).
- An argument or flag a command does not have is refused with the names it takes, and nothing runs.
- A tool that is destructive, runs something or changes who may do what runs only after the
  person's yes. A client that declares the elicitation capability asks the person. A client that
  cannot ask gets no such tool, unless `--allow-agent-confirm` is given: then the tool takes
  `confirm: true`, which the agent sets itself.
- It speaks the protocol revision 2026-07-28: no handshake, each request carries
  `io.modelcontextprotocol/protocolVersion` and `io.modelcontextprotocol/clientCapabilities` in
  `_meta`, `server/discover` names the versions, results carry `resultType`. The person's yes is
  asked with an `input_required` result whose `requestState` is signed with a key of the process
  and bound to the tool, its arguments and ten minutes. A request with another version gets error
  -32022 with the versions the server speaks.
- Clients of the handshake revisions 2025-11-25, 2025-06-18 and 2025-03-26 open with `initialize`;
  the server then asks the person with an `elicitation/create` request in the middle of the call.
- The server checks each call against the token's permissions and its read-only setting as for
  any other client. Give an agent a token of its own with only the permissions it needs.

### Over HTTP

`POST /api/mcp` serves the same tools from the server itself, for agents that reach it over the
network (`console/routes/mcp`, `pbxcli/mcphttp.go`):

- Signed in with an API token as `Authorization: Bearer npt_...`; a browser session gets 403
  `mcp_token_required`, and a page of another origin is refused.
- One JSON-RPC message per POST, answered as JSON (`Content-Type: application/json`); a
  notification gets 202 without a body. No session: a client of the revision 2026-07-28 sends its
  version and capabilities in `_meta` with each request, and the person's yes comes back with the
  signed `requestState`, which holds while the server process runs. An `MCP-Protocol-Version`
  header the server does not speak, or a body that is no JSON-RPC message, answers 400.
- A client of a handshake revision may send `initialize` and then its requests; it gets no tool that
  needs the person's yes, because the server cannot ask in the middle of a POST, unless the address
  asks for `agent_confirm`.
- The address chooses the tools as the flags do: `?writes=1`, `&exec=1`, `&secrets=1`,
  `&agent_confirm=1`, `&groups=calls,webhooks`, `&compact=1`. Without them only the commands that
  read are offered.
- Each tool runs as a request of the same token through the whole request pipeline, so the token's
  permissions, its read-only setting, the allow list and the rate limits hold. A read-only token
  may post to the endpoint and gets an error from every tool that writes.

```json
{"mcpServers": {"neopbx": {"type": "http", "url": "https://pbx.example.com/api/mcp?writes=1&groups=calls",
  "headers": {"Authorization": "Bearer npt_..."}}}}
```

