# Lookup providers

A lookup provider is another system NeoPBX asks who a phone number belongs to: a CRM, a ticket
system, an address book with an HTTP API, or NeoDesk. It is 3CX's CRM template engine kept generic:
a provider is data (an address, a sign-in, and a mapping that says how to ask and how to read the
answer), not code for one product. This page is the contract for the lookup and the NeoDesk link,
and the source of the docs pages for people who run NeoPBX.

The code:

| Where | What |
|---|---|
| `neopbx-server/lookup` | Providers in the store, the mapping and its checks, the path language, the requests with the address guard, the cache, the one place a number gets its name (`Resolve`), the call journal |
| `neopbx-server/console/routes/lookup` | The routes |
| `neopbx-server/engine/callernames.go` | How the call engine names the outside party of a call without waiting |
| `neopbx-server/internal/fakeneodesk` | A stand-in for NeoDesk's contacts route, for tests and the test stack |
| `web-ui/src/routes/(console)/admin/settings/integrations/LookupPart.svelte` | The console part |
| `web-ui/src/lib/webcaller/ContactPanel.svelte` | A contact with its computers in the web caller |

## What a lookup does

When a call from or to an outside number starts, the engine asks for its name in the background
and never waits for it. The phones ring at once with the name the trunk sent. When a name arrives
while the call goes on, it replaces the old one in the call record (and so in the call log), on the
live call, and on the phones of the call, which show it as the connected line. A name that arrives
after the call ended, or never, changes nothing. The engine gives up after 10 seconds.

Every lookup goes through one place, `lookup.Service.Resolve`, in this order:

1. the phonebooks: for the web caller the asker's personal phonebook and the company phonebook of
   the departments they can read, for the engine the company phonebook of the call's department
   ([phonebook.md](phonebook.md)), by the whole number;
2. the providers that serve the department, all asked at once; the first in the list's order that
   knows the number names it. A provider that fails, or has not answered when the asker stops
   waiting, counts as not knowing it;
3. the phonebooks again by the last digits, when the settings compare by them
   ([phonebook.md](phonebook.md#the-settings)): a guess never comes before a whole number.

The engine, the web caller's lookup (`GET /api/phonebook/lookup`, which waits at most 4 seconds and
answers `source: provider` with the `contact`), the call log and the phones' caller name all use
it, so they agree. Every account can look up a number from a live call of its extension
or a call that ended in the last 24 hours. An unrelated number answers 404 `call_not_found`.
The web caller asks the providers that serve its extension's department.

A provider without departments serves all of them, except in multi-company mode, where a provider
serves only the departments it names: nothing crosses companies.

## A provider

| Member | What |
|---|---|
| `name` | Shown next to a contact it found |
| `template` | The shipped template it started from: `neodesk`, `rest_json`, or `custom` |
| `enabled` | Off keeps the settings and asks nothing |
| `base_url` | `https://` or `http://` and a host; every request goes to this host |
| `auth_kind` | `none`, `api_key` (in `auth_header`, or the query parameter `auth_query`), `bearer`, or `basic` (with `auth_username`) |
| `secret` | Write-only. The key, token or password, stored sealed |
| `allowed_networks` | Private networks the provider may be in, such as `10.20.0.0/16` |
| `department_ids` | Whose calls it names; empty: every department outside multi-company mode |
| `timeout_ms` | How long one request may take, 200 to 10000 (default 2000) |
| `cache_seconds` | How long an answer is kept, 0 to 3600 (default 300) |
| `log_calls` | Send "log this call" when a call with a contact it knows ends |
| `mapping` | How it is asked and how its answers read (below) |
| `status` | The last lookup and journal request and their failure codes, since the server started |

### The secret

The secret is sealed with the server's secret like every other stored password and bound to the
host of `base_url`: the sealed value holds the host, and a request opens it only for that host. A
change of `base_url` to another host, or from `https` to `http`, is refused unless it comes with
the secret again (`lookup_secret_host`), so the server never sends it anywhere else. Answers show only `secret_set`. The test function, the logs and the
audit never show it.

### The address guard

Requests go through the server's address guard (`console/ssrfguard`), the same as webhooks: the
server connects to public addresses only, unless the provider names the private networks it is in;
loopback, link-local and the metadata addresses stay refused. The guard checks the address the
connection really goes to, after DNS. A redirect to another host, or from `https` to `http`, is
not followed. An answer may be
at most 1 MiB.

### The cache

Answers are kept per provider and number for `cache_seconds`; a number the provider does not know
is kept for a minute at most, so a new customer shows up soon. Lookups of the same number at the
same time share one request. A change of any provider clears the cache. At most 20000 answers are
kept.

## The mapping

```json
{
  "number_formats": ["e164", "national"],
  "lookup": {"method": "GET", "path": "/contacts?phone={number}", "headers": [],
             "content_type": "", "body": "", "answer": "json", "items": "contacts"},
  "contact": {"id": "id", "name": "", "first_name": "first_name", "last_name": "last_name",
              "company": "company", "email": "email", "open_url": "",
              "open_url_template": "{base_url}/contacts/{contact.id}",
              "fields": [{"label": "Customer number", "path": "customer_number"}],
              "devices": null},
  "search": {"method": "GET", "path": "/contacts?search={query}", "answer": "json", "items": "contacts"},
  "create": {"method": "POST", "path": "/contacts", "content_type": "application/json",
             "body": "{\"first_name\":\"{first_name}\",\"phone\":\"{number_e164}\"}", "answer": "json"},
  "journal": {"method": "POST", "path": "/calls", "content_type": "application/json",
              "body": "{\"contact_id\":\"{contact.id}\",\"outcome\":\"{call.outcome}\"}", "answer": "json"}
}
```

- `number_formats`: the forms of the number a lookup tries, in order, until one finds a contact:
  `e164` (+493023125700), `e164_no_plus` (493023125700), `national` (03023125700) and
  `international_00` (00493023125700), with the server's country.
- `lookup` is required; `search`, `create` and `journal` are optional (`null`).
- A request has a `method` (GET, POST, PUT, PATCH), a `path` after the provider's address (it
  starts with `/` and may hold a query; it cannot leave the host), `headers`, a `body` with its
  `content_type`, the `answer` format (`json` or `xml`) and `items`, the path to the list of
  contacts in the answer ("" when the answer is one contact).
- `contact` names the paths of a contact's values in each element of the items. It needs `id` and
  one of `name`, `first_name`, `last_name` or `company`. `open_url` is the path of a link that
  opens the contact at the provider; `open_url_template` builds one instead. `devices` reads a
  contact's computers: `items` is the path of the list in the contact, `id`, `name`, `online` and
  `open_url` paths in each device.

### Placeholders

Paths, header values and bodies are templates. A placeholder `{name}` is replaced by its value,
escaped for where it stands: in a path or query as a URL part, in a JSON body as the inside of a
JSON string, in an XML body as XML text, in a form body as a form value. A template may name only
the values its request has; the API refuses others.

| Request | Values |
|---|---|
| lookup | `number` (in the format tried), `number_e164`, `number_digits` |
| search | `query` |
| create | `number`, `number_e164`, `number_digits`, `first_name`, `last_name`, `company`, `email` |
| journal | `number`, `number_e164`, `number_digits`, `contact.id`, `contact.name`, `call.id`, `call.direction` (inbound, outbound), `call.outcome`, `call.answered` (true, false), `call.started_at`, `call.answered_at`, `call.ended_at` (RFC 3339), `call.duration_seconds`, `call.talk_seconds`, `call.ring_seconds`, `call.extension`, `call.agent`, `call.did` |
| `open_url_template` | `base_url`, `contact.id` |

### The path language

A path picks a value out of an answer. It is names joined by dots, each name optionally followed
by indexes: `data.items`, `contacts[0].name`, `Envelope.Body.Contact.@id`, `phones[1]`. A name on
a list applies to its first element, so a path works whether a provider sends one contact or a
list. An XML document reads as nested objects: an element is an object of its child elements by
local name (a repeated element is a list), its attributes are members `@name`, its text is
`#text`, and an element with only text is that text. Paths never run code and reach nothing but
the answer. A path is at most 200 characters and 32 steps.

Links a provider sends (`open_url`, a device's `open_url`) are kept only when they are `http` or
`https`; anything else is dropped, so an answer cannot put a `javascript:` link into the web caller.
Texts are cut to a sane length and stripped of control characters and of the marks that turn the
direction of text.

The call flow designer's HTTP request node and its expressions are built in parallel by another
part. When both are on main, the two should share one request and path implementation; until then
this package keeps its own small one.

## "Log this call"

When a call with an outside number ends, each provider of the call's department that has a
`journal` request and `log_calls` on gets it, filled with the call's values, for the contact the
number belongs to. A number the provider does not know is not logged. The requests run in the
background, each provider's one after the other in a queue of its own (up to 1000 calls), with two
more tries (after 2 and 10 seconds) after a timeout, a failed connection or a 5xx answer. So a
provider that is down or slow holds up only its own calls, and the others log theirs at once; the
engine never waits for them. When a provider's queue is full, a call is not logged there and the
server log says so. The provider's `status` shows the last journal request and its failure.

## Search and new contacts

`GET /api/lookup/search?q=` searches providers with a `search` request. Each provider can return up to
`limit` results (default 10, maximum 25). `POST /api/lookup/providers/{id}/contacts` adds a contact at
a provider with a `create` request. Both need `lookup.search` in a department that the provider serves
(system roles hold it in every department). System roles, managers, group admins and receptionists
have the permission by default; custom roles do not get it by themselves, and an admin can grant it in
Roles.

## The test function

`POST /api/lookup/providers/{id}/test` with `{"number": "+49 30 23125700"}` asks the provider
without the cache, also when it is off, and answers the contact, every request it took (method,
address without the secret, status, time, failure) and the failure code of the whole lookup.

Failure codes: `timeout`, `unreachable`, `address_refused`, `redirect_refused`, `bad_status`,
`answer_too_large`, `answer_invalid`, `secret_host`. The console shows each as a sentence.

## Shipped templates

`GET /api/lookup/templates` lists them. An admin adds a provider from one and may change its
mapping.

- `neodesk`: NeoDesk, below.
- `rest_json`: a documented example for a contact API with JSON and an API key in `X-API-Key`. It is
  the mapping shown above, with all four requests. Copy it and change the paths for your system.

## NeoDesk

NeoDesk and NeoPBX are separate products and neither needs the other. The link is built from the
generic parts:

1. **Lookup.** NeoDesk's console answers `GET /api/integrations/neopbx/contacts?number=` (and `?q=`
   for search) for an API token with the permission to read people and devices. The answer lists
   the people whose phone number matches, with their computers:

   ```json
   {"success": true, "data": {"items": [{"id": "u12", "kind": "person", "name": "Nora Vogel",
     "company": "Vogel Bau GmbH", "email": "nora.vogel@vogel-bau.example",
     "open_url": "https://desk.example.com/users/u12",
     "devices": [{"id": "481516234", "name": "VOGEL-LAPTOP", "online": true,
                  "connect_url": "https://desk.example.com/remote/481516234"}]}], "total": 1}}
   ```

   The template `neodesk` asks it with the token as a bearer token and maps `connect_url` to a
   device's link.
2. **Calls and events.** NeoDesk makes calls through NeoPBX's call control API
   (`POST /api/calls`, [call-control.md](call-control.md)) and gets call events through webhooks
   ([webhooks.md](webhooks.md)).
3. **The web caller.** During a call with a contact NeoDesk knows, the call screen shows where the
   name came from, a link that opens the person in NeoDesk, and their computers with their state
   and a "Remote session" link each. The link opens NeoDesk's console at `/remote/<device id>`: no
   credentials cross, the person signs in to NeoDesk as usual. The test dialog of the console page
   shows the same.
4. **NeoDesk's side** is in neo-stk/neodesk: a "NeoPBX" entry under integrations with the server
   address and an API token, phone numbers as click to call, and a notice for an incoming call.
5. **Sign-in.** Both products are OpenID Connect clients ([identity.md](identity.md)), so one
   identity provider signs people into both. Register two applications at the provider, one per
   product, each with its own redirect address (NeoPBX:
   `https://<pbx address>/api/auth/oidc/callback`), and map the same groups to roles on both sides.
   NeoDesk is not an identity provider, and nothing here makes it one.

### Setting up NeoDesk as a provider

1. In NeoDesk, make an API token for an account that may read people and devices.
2. In NeoPBX, open **Lookup providers**, **Add provider**, pick the template NeoDesk, enter the
   console's address (such as `https://desk.example.com`) and the token.
3. If NeoDesk is in your own network, add its network under **Advanced**.
4. Use **Test with a number** with the phone number of a person in NeoDesk.

## The console

**Lookup providers** (`/admin/settings/integrations#caller-lookup`, on **Admin › Settings › Integrations and API**, needs `integration.view`) lists the
providers in the order the server asks them, with their template, address, departments, whether
they answer or why not, and the last lookup. With `integration.edit`, **Add provider** opens a sheet
(template, name, address, sign-in with the secret write-only, departments, timeout, cache time,
call logging, and the mapping as JSON and private networks under **Advanced**); the row menu tests
a number, changes, moves up or down, switches off or on and deletes. Changes ask for the password
again (step-up).

## Routes and commands

| Route | Command | Permission |
|---|---|---|
| `GET /api/lookup/templates` | `neopbx lookup templates` | integration.view |
| `GET /api/lookup/providers` | `neopbx lookup list` | integration.view |
| `POST /api/lookup/providers` | `neopbx lookup add` | integration.edit, step-up for sessions |
| `PUT /api/lookup/providers/order` | `neopbx lookup order` | integration.edit, step-up for sessions |
| `GET /api/lookup/providers/{id}` | `neopbx lookup get` | integration.view |
| `PATCH /api/lookup/providers/{id}` | `neopbx lookup change` | integration.edit, step-up for sessions |
| `DELETE /api/lookup/providers/{id}` | `neopbx lookup remove` | integration.edit, step-up for sessions |
| `POST /api/lookup/providers/{id}/test` | `neopbx lookup test` | integration.edit |
| `GET /api/lookup/search` | `neopbx lookup search` | lookup.search |
| `POST /api/lookup/providers/{id}/contacts` | `neopbx lookup create-contact` | lookup.search |
| `GET /api/phonebook/lookup` | `neopbx phonebook lookup` | a signed-in account with a matching live or recent call |

Settings writes follow decisions P26 and P43: a browser session needs a step-up, an API token with
the permission does not. Every change writes an audit entry (`lookup_provider.created`,
`lookup_provider.updated`, `lookup_provider.deleted`, `lookup_provider.reordered`,
`lookup_provider.contact_created`).

## Tests

| Test | What it proves |
|---|---|
| `lookup` `TestASlowProviderNeverHoldsUpTheAnswer` | A provider slower than the wait counts as not knowing the number |
| `engine` `TestALateCallerNameReachesTheRingingPhones`, `TestACallerNameThatNeverComesLeavesTheCallAlone`, `TestANameAfterTheCallEndedChangesNothing` | Calls ring at once; the name follows or never comes |
| `lookup` `TestAnswersAreCachedForTheProvidersTime`, `TestTheFirstProviderInOrderWins`, `TestProvidersServeTheirDepartments` | Cache, order, departments |
| `lookup` `TestTheSecretIsBoundToItsHost`, `TestTheAddressGuardRefusesPrivateAddresses`, `TestTheTestShowsRequestsWithoutTheSecret`, `TestAnswersCannotSmuggleLinks` | The secret, the guard and the links |
| `lookup` `TestEndedCallsAreLoggedAtTheProvider` | The call journal with retries |
| `lookup` `TestPathsPickValuesFromJSON`, `TestPathsPickValuesFromXML`, `TestTemplatesEscapeValuesForWhereTheyStand` | The path language and the placeholders |
| `lookup` `TestTheNeoDeskTemplateFindsAPersonWithDevices` | The NeoDesk template against the fake NeoDesk |
| `console` `TestLookupProvidersNeedTheIntegrationPermissionAndAStepUp`, `TestLookupProvidersRefuseWhatDoesNotCheckOut` | Permissions, step-up, checks |
| `web-ui` `tests/unit/lookup` | The page's logic, the sheet, the test dialog and the contact panel |
| `web-ui` `e2e/lookup-providers.spec.ts` | The page and the web caller's lookup against the seeded server and the fake NeoDesk |

The end-to-end test with both real servers runs against fakes on each side: NeoPBX's tests use the
fake NeoDesk, and NeoDesk's tests use a fake NeoPBX. A run of both real test stacks on one machine
is left for later (see the issue named in the parity ledger).

## Not built yet

- OAuth 2 sign-in at a provider (3CX templates have it); providers sign in with a key, a bearer
  token or a password.
- Chat journaling and a transcript or summary in the journal: they come with the chat and
  transcription parts.
- Caching matched contacts into the company phonebook (3CX's option): answers are cached in memory
  only.
- Search and contact creation in the web caller's contacts page: the routes and commands exist.
