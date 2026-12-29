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
| `neopbx-server/lookup/oauth.go` | The OAuth 2 sign-in: the grants, the answer of a provider, the tokens and their renewal |
| `neopbx-server/lookup/revoke.go` | The end of a sign-in: telling the provider, and reading its metadata |
| `neopbx-server/lookup/searchlimit.go` | How often one person may search a provider |
| `neopbx-server/console/routes/lookup` | The routes; `signin.go` has the sign-in in the browser |
| `neopbx-server/engine/callernames.go` | How the call engine names the outside party of a call without waiting |
| `neopbx-server/internal/fakeneodesk` | A stand-in for NeoDesk, for tests and the test stack: its contacts route, and in `link.go` the requests NeoDesk sends to NeoPBX |
| `neopbx-server/internal/fakecrm` | A stand-in for a CRM with OAuth 2, for tests |
| `web-ui/src/routes/(console)/admin/settings/integrations/LookupPart.svelte` | The console part |
| `web-ui/src/lib/webcaller/ContactPanel.svelte` | A contact with its computers in the web caller |
| `web-ui/src/lib/webcaller/lookupsearch.svelte.ts` | The providers a person can search and add contacts at in the web caller, and the search |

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

No provider is asked about a help line's number, and none takes one as a contact (decision P86).

For an hour after an emergency call no provider is asked about an incoming call of the department, since it may be the
emergency service calling back ([calling.md](calling.md), #2852). Its name comes from the phonebooks alone, in the
engine, in the web caller and in a call flow's lookup step, which takes `not_found`. After the call has ended the web
caller's lookup goes by the call log, where an emergency call of any department counts. A call the person makes is looked
up as always, and the call journal of a provider still gets the call once it is over.

A provider without departments serves all of them, except in multi-company mode, where a provider
serves only the departments it names: nothing crosses companies. When the last department a provider
names is deleted, the provider goes off, so it does not start to serve all of them.

## A provider

| Member | What |
|---|---|
| `name` | Shown next to a contact it found |
| `template` | The shipped template it started from: `neodesk`, `rest_json`, or `custom` |
| `enabled` | Off keeps the settings and asks nothing |
| `base_url` | `https://` or `http://` and a host; every request goes to this host |
| `auth_kind` | `none`, `api_key` (in `auth_header`, or the query parameter `auth_query`), `bearer`, `basic` (with `auth_username`), or `oauth2` |
| `secret` | Write-only. The key, token, password or OAuth 2 client secret, stored sealed |
| `oauth` | The OAuth 2 settings and where the sign-in stands ([below](#oauth-2)); null for every other `auth_kind` |
| `allowed_networks` | Private networks the provider may be in, such as `10.20.0.0/16` |
| `department_ids` | Whose calls it names; empty: every department outside multi-company mode |
| `timeout_ms` | How long one request may take, 200 to 10000 (default 2000) |
| `cache_seconds` | How long an answer is kept, 0 to 3600 (default 300) |
| `search_limit` | How many searches one person may make there in an hour, 10 to 5000 (default 200, [below](#how-often-a-person-may-search)) |
| `log_calls` | Send "log this call" when a call with a contact it knows ends |
| `send_sentiment` | Give that request the [mood score](#the-mood-score) of a recorded call; off by default |
| `mapping` | How it is asked and how its answers read (below) |
| `status` | The last lookup and journal request and their failure codes, since the server started |

### The secret

The secret is sealed with the server's secret like every other stored password and bound to the
host of `base_url`: the sealed value holds the host, and a request opens it only for that host. A
change of `base_url` to another host, or from `https` to `http`, is refused unless it comes with
the secret again (`lookup_secret_host`), so the server never sends it anywhere else. An OAuth 2
client secret goes to the token address and is bound to that host in the same way. A change of
`base_url` to another host needs it again there too, because that host gets the access token. Answers
show only `secret_set`. The test function, the logs and the audit never show it.

### OAuth 2

| Member of `oauth` | What |
|---|---|
| `grant` | `authorization_code`: an admin signs in at the provider once, in the browser, and the server keeps that sign-in. `client_credentials`: the server signs in by itself with its client ID and secret |
| `client_id` | The client an admin registered at the provider |
| `authorize_url` | Where the browser goes to sign in. Its own query stays, for a provider that needs more, such as `access_type=offline` |
| `token_url` | Where the server gets its tokens |
| `scopes` | Separated by spaces |
| `client_auth` | How the client ID and secret go to `token_url`: `basic` (default) or in the `body` |
| `issuer` | Optional: how the provider names itself, letter by letter as in its metadata |
| `revoke_url` | Optional: where a sign-in is ended, on the host of `token_url` |
| `redirect_url` | The provider's own redirect address, to register there |
| `redirect_key` | Write-only, for a new provider: the last part of an address `GET /api/lookup/redirect-url` made |
| `state` | `signed_in`, `signed_out`, or `refused` with the reason in `error` |

**The sign-in.** `POST /api/lookup/providers/{id}/sign-in` answers the provider's address with a
state and a PKCE challenge (S256). It needs `integration.edit` and a step-up in a browser session.
The provider sends the browser to its own redirect address, `/api/lookup/callback/<key>`: on the
console address when one is set, else on the host the browser used. When the console is
open at another address than that, the sign-in does not start (`lookup_sign_in_address`). The answer
counts once, within ten minutes, and only in the session that started, whose account still has
`integration.edit`. The page then shows how it went. A sign-in that fails leaves the one before as it
is.

**Whose answer it is.** The server takes the answer to a sign-in only from the provider it started
that sign-in with. Before a code goes anywhere, it checks:

- the redirect address the browser came to. Every provider has its own, and it has to be the one this
  sign-in named;
- `iss` (RFC 9207), when the answer has it: it has to be the provider's `issuer`. A provider without
  an `issuer` in its settings may not bring the one of another provider. When the settings have an
  `issuer` whose metadata promises `iss`
  (`authorization_response_iss_parameter_supported`), an answer without it does not count.

An answer that fails ends the sign-in, and the page says so (`lookup_sign_in=other_provider`).

**The redirect address.** The sheet for a new provider shows its address before the provider is saved,
because most providers give out a client only for an address. A script gets one from
`GET /api/lookup/redirect-url` and sends `redirect_key` with the new provider. The address never
changes after that, and no two providers share one.

The key is random but no secret: it only tells the addresses apart. What a sign-in needs is its state.

**Its end.** **Sign out**, deleting the provider, another kind of sign-in, and every change that ends
the sign-in forget the tokens first and then tell the provider (RFC 7009), the refresh token before the
access token. The address is `revoke_url`, or else `revocation_endpoint` in the metadata of `issuer`
(RFC 8414, or OpenID Connect's address). It has to be on the host of `token_url`, goes through the same
address guard and with the same client secret, and no redirect of it is followed. Telling the provider
takes at most eight seconds, and it is tried once. The answer says what became of it in `revocation`:
`done`, `failed`, `no_address`, or `none` when no sign-in ended, and so does the audit log
(`lookup_provider.sign_in_ended`). After `failed` and `no_address` the console says that the access has
to be removed at the provider. Tokens of a renewal the provider answers only after the end are ended as
well. A new sign-in that replaces one does not end the old one there, because some providers end all of a
client's tokens with one.

**The tokens** are sealed with a key of their own and bound to the scheme and host they are for: the
access token to `base_url`, the refresh token to `token_url`. No answer, log line or audit entry
holds one. A change of the grant, the client ID, the scopes, the authorization address or one of the
hosts ends the sign-in; a new client secret, issuer or revocation address does not.

**Renewal.** The job "lookup sign-ins" renews the tokens of the providers that are on five minutes
before they run out. There is one renewal at a time for each provider, and it goes on when the lookup
that needed it stops waiting, because the answer may hold the only refresh token that works from then
on. A lookup that needs a new token waits for it at most `timeout_ms`. A token the provider's API
answers with 401 is renewed once and the request sent again, unless it is younger than five minutes.

**When it is refused.** An answer 400, 401 or 403 of the token address, or a token that ran out
without a refresh token, sets `state` to `refused`. Lookups then find no name (`sign_in_refused`),
the provider's row and Admin home say so, and with `authorization_code` the server asks again only
after a new sign-in, with `client_credentials` every five minutes. An address that does not answer or
answers another error is tried again after 30 seconds and changes nothing about the sign-in.

`token_url` goes through the address guard like every other request, with the provider's
`allowed_networks`, and no redirect of it is followed.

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
  "lookup_email": {"method": "GET", "path": "/contacts?email={email}", "answer": "json", "items": "contacts"},
  "contact": {"id": "id", "name": "", "first_name": "first_name", "last_name": "last_name",
              "company": "company", "email": "email", "open_url": "", "numbers": ["phone"],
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
- `lookup` is required; `lookup_email`, `search`, `create` and `journal` are optional (`null`).
- `lookup_email` finds a contact by e-mail address ([below](#a-chat-visitors-address)). It needs `email` in
  `contact` (400 `lookup_email_unmapped`).
- A request has a `method` (GET, POST, PUT, PATCH), a `path` after the provider's address (it
  starts with `/` and may hold a query; it cannot leave the host), `headers`, a `body` with its
  `content_type`, the `answer` format (`json` or `xml`) and `items`, the path to the list of
  contacts in the answer ("" when the answer is one contact).
- `contact` names the paths of a contact's values in each element of the items. It needs `id` and
  one of `name`, `first_name`, `last_name` or `company`. `numbers` are the paths of up to five phone
  numbers, which the search in the web caller calls; a value that is no outside number is left out. A mapping
  stored before contacts had `numbers` works as before, but its search results have no Call until you add
  them (NeoDesk's are filled in); the provider's row in the console says so. `open_url` is the path of a link that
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
| lookup_email | `email` |
| search | `query` |
| create | `number`, `number_e164`, `number_digits`, `first_name`, `last_name`, `company`, `email` |
| journal | `number`, `number_e164`, `number_digits`, `contact.id`, `contact.name`, `call.id`, `call.direction` (inbound, outbound), `call.outcome`, `call.answered` (true, false), `call.started_at`, `call.answered_at`, `call.ended_at` (RFC 3339), `call.duration_seconds`, `call.talk_seconds`, `call.ring_seconds`, `call.extension`, `call.agent`, `call.did`, `call.sentiment` (1 to 5, empty without a score) |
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

### The mood score

With `send_sentiment` on, `call.sentiment` in the `journal` request is the mood score of a recorded
call, 1 to 5 ([speech.md](speech.md#sentiment-score)). It is personal data that leaves the server, so
it is off by default and the console says so next to the switch.

- The mapping must name `{call.sentiment}` in its `journal` request (400
  `lookup_sentiment_unmapped`). Put it in quotes in a JSON body: a call without a score has an empty
  value there.
- The score is made after the call. A call that may still get one is logged once it is there, or
  without it after 15 minutes. Such calls wait in the database (`lookup_waiting_calls`), so a restart
  loses none. Every other call, and every call at a provider without the switch, is logged at once.
- An emergency call, a call that may be the emergency service calling back, a call to a help line, a
  call on which someone objected to being recorded and a message left in a call flow never have one.
  Only recordings of departments the provider serves count.
- The scores go by `recording.view`. Turning the switch on needs it in every department the provider
  serves, from the system role when it serves all. While it is on, so does every change of what is
  sent, where or as whom: the address, the networks, the departments, the mapping, the sign-in with its
  secret, signing in at the provider, and switching the provider or `log_calls` on (403
  `sentiment_send_denied`). The name, the order, the timeout, the cache and the search limit need
  only `integration.edit`, and so does turning the scores off.
- The score is read right before the call is sent, so a call that waited behind others goes without
  one when its recording is gone or the switch is off by then.

## A chat visitor's address

A visitor of a website's live chat may give an e-mail address. When an agent opens the visitor's
details, `GET /api/live-chat/conversations/{id}/contact` asks the providers of the widget's department
that have a `lookup_email` request, and the first in their order that knows the address gives the
contact, shown below what the visitor said. It works as for a number: the same cache, the same order,
4 seconds at most, and a provider that fails counts as not knowing it. Whoever may read the visitor
gets the answer, without `lookup.search`, and the search limit does not count it. The address is the
one the visitor's session holds, so nobody can ask about another this way. No provider is asked when a
chat starts, so visitors cannot make the server ask.

The visitor typed the address. It says which contact has it, not that the visitor is that person.

Mail to fax asks no provider: it takes mails only from addresses of the server's own accounts.

## Search and new contacts

`GET /api/lookup/search?q=` searches providers with a `search` request. Each provider can return up to
`limit` results (default 10, maximum 25). `POST /api/lookup/providers/{id}/contacts` adds a contact at
a provider with a `create` request. Both need `lookup.search` and `phonebook.view` in a department that
the provider serves (system roles hold them in every department). System roles, managers, group admins and receptionists
have both by default; custom roles do not get it by themselves, and an admin can grant it in
Roles. The answer of a search names the providers that did not answer in `failed_provider_ids`.

### How often a person may search

Every search goes to another system, which may count its requests, and brings contacts home. So one
person may search each provider 30 times in a minute and `search_limit` times in an hour, whichever
sessions, apps and API tokens they use. The default is 200 an hour: somebody who takes a call a minute
and searches three times for each stays below it. An admin sets it per provider, because each system has
its own quota.

A search leaves out a provider that is over the limit and names it in `limited_providers` with
`retry_after_seconds`. When that is every provider, the answer is 429 `lookup_search_limited` with
`Retry-After`, and the web caller shows when to try again. A refused search does not count. The fifth in
an hour writes one audit entry for the person and the provider, `lookup_provider.search_limited`. A
search needs two letters or digits; other characters do not count, because some systems take them for
"anything". The counts are in memory and start anew with the server.

The limit is for searches alone. The names of callers, the test function and new contacts do not count.

`GET /api/lookup/search/providers` lists the providers a person is offered in the web caller, by the
same rule, with their name and whether they can be searched and take contacts, and none of their
settings. In the web caller:

- the field on top shows the providers' contacts after everybody else it finds, each with the
  provider's name and Call; the page of such a contact has the link that opens it at the provider. A
  search starts after a pause in the typing, from two letters or digits on;
- **Save contact**, on the page of a number nobody knows, offers the providers that take contacts next
  to the phonebooks. The call screen's Add to contacts leads there.

**What this shows to whom.** The provider sees one account, the server's, whoever searches. So
everybody who may search a provider finds all contacts that account can read, also those the provider
would hide from the person's own account there. Limit the account at the provider, name the
departments a provider serves, and give `lookup.search` only to those who need it. In multi-company
mode a provider serves only the departments it names.

## The test function

`POST /api/lookup/providers/{id}/test` with `{"number": "+49 30 23125700"}`, or `{"email": "..."}` for
a mapping with `lookup_email` (409 `lookup_no_email` without), asks the provider
without the cache, also when it is off, and answers the contact, every request it took (method,
address without the secret, status, time, failure) and the failure code of the whole lookup.

Failure codes: `timeout`, `unreachable`, `address_refused`, `redirect_refused`, `bad_status`,
`answer_too_large`, `answer_invalid`, `secret_host`, `sign_in_needed`, `sign_in_refused`. The console shows each as a sentence.

## Shipped templates

`GET /api/lookup/templates` lists them. An admin adds a provider from one and may change its
mapping.

- `neodesk`: NeoDesk, below.
- `rest_json`: a documented example for a contact API with JSON and an API key in `X-API-Key`. It is
  the mapping shown above, with all five requests. Copy it and change the paths for your system.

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
searches per person, call logging, and the issuer, the revocation address, the mapping as JSON and private networks under **Advanced**); the row menu tests
a number, changes, moves up or down, switches off or on, signs out and deletes. A provider that waits
for a sign-in has **Sign in** in its row. Changes ask for the password again (step-up).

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
| `POST /api/lookup/providers/{id}/sign-in` | in the browser only | integration.edit, step-up |
| `DELETE /api/lookup/providers/{id}/sign-in` | `neopbx lookup sign-out` | integration.edit, step-up for sessions |
| `GET /api/lookup/redirect-url` | `neopbx lookup redirect-url` | integration.view |
| `GET /api/lookup/callback/{key}` | the provider sends the browser there | the session that started the sign-in |
| `GET /api/lookup/search` | `neopbx lookup search` | lookup.search, phonebook.view |
| `GET /api/lookup/search/providers` | `neopbx lookup search-providers` | lookup.search, phonebook.view |
| `POST /api/lookup/providers/{id}/contacts` | `neopbx lookup create-contact` | lookup.search, phonebook.view |
| `GET /api/phonebook/lookup` | `neopbx phonebook lookup` | a signed-in account with a matching live or recent call |

Settings writes follow decisions P26 and P43: a browser session needs a step-up, an API token with
the permission does not. Every change writes an audit entry (`lookup_provider.created`,
`lookup_provider.updated`, `lookup_provider.deleted`, `lookup_provider.reordered`,
`lookup_provider.contact_created`, `lookup_provider.signed_in`, `lookup_provider.signed_out`), and so do
the end of a sign-in at the provider (`lookup_provider.sign_in_ended`) and somebody who goes on searching
over the limit (`lookup_provider.search_limited`).

## Tests

| Test | What it proves |
|---|---|
| `lookup` `TestASlowProviderNeverHoldsUpTheAnswer` | A provider slower than the wait counts as not knowing the number |
| `engine` `TestALateCallerNameReachesTheRingingPhones`, `TestACallerNameThatNeverComesLeavesTheCallAlone`, `TestANameAfterTheCallEndedChangesNothing` | Calls ring at once; the name follows or never comes |
| `lookup` `TestAnswersAreCachedForTheProvidersTime`, `TestTheFirstProviderInOrderWins`, `TestProvidersServeTheirDepartments` | Cache, order, departments |
| `lookup` `TestTheSecretIsBoundToItsHost`, `TestTheAddressGuardRefusesPrivateAddresses`, `TestTheTestShowsRequestsWithoutTheSecret`, `TestAnswersCannotSmuggleLinks` | The secret, the guard and the links |
| `lookup` `TestASignInBelongsToItsSessionAndWorksOnce`, `TestTokensGoOnlyWhereTheyBelong`, `TestARefusedRenewalWaitsForAnAdminAndHoldsNothingUp` and the others of `oauth_test.go` | The OAuth 2 sign-in, its renewal and where the tokens go |
| `lookup` `TestAnAnswerCountsOnlyFromTheProviderOfItsSignIn`, `TestAProviderNamesItselfInItsAnswer`, `TestARedirectAddressBelongsToOneProvider`, `console` `TestLookupProvidersHaveTheirOwnRedirectAddress` | Whose answer counts, and the redirect addresses |
| `lookup` `TestEverythingThatEndsASignInTellsTheProvider` and the others of `revoke_test.go`, `console` `TestEndingALookupSignInTellsTheProvider` | The end of a sign-in at the provider |
| `lookup` `TestSearchesAreLimitedByPersonAndProvider`, `console` `TestLookupSearchesAreLimitedByPerson` | The limit of searches |
| `console` `TestAnAdminSignsInAtALookupProviderWithOAuth2`, `TestTheLookupSignInNeedsTheRightAStepUpAndTheConsoleAddress` | The sign-in through the routes, who may, and that nothing shows a token |
| `console` `TestTheSearchOffersOnlyTheProvidersOfOnesDepartments` | The search by department and company |
| `calls` `TestALookupProviderNeverHoldsACallUp` | A real call rings at once while the provider is slow or refuses, and the name shows on the ringing phone |
| `console` `TestTheNeoDeskLinkFromEndToEnd` | Both directions of the NeoDesk link on one server |
| `lookup` `TestEndedCallsAreLoggedAtTheProvider` | The call journal with retries |
| `lookup` `TestALoggedCallCarriesItsScore`, `TestAWaitForAScoreEnds`, `transcripts` `TestTheScoreOfACallForOthers`, `console` `TestOnlyWhoSeesTheRecordingsSendsTheirScores` | The mood score in the journal: the wait, a restart, whose score, and who may turn it on |
| `lookup` `TestAContactIsFoundByEmailAddress`, `console` `TestLiveChatAVisitorsAddressFindsTheirContact` | The lookup by e-mail address, by department and company |
| `lookup` `TestPathsPickValuesFromJSON`, `TestPathsPickValuesFromXML`, `TestTemplatesEscapeValuesForWhereTheyStand` | The path language and the placeholders |
| `lookup` `TestTheNeoDeskTemplateFindsAPersonWithDevices` | The NeoDesk template against the fake NeoDesk |
| `console` `TestLookupProvidersNeedTheIntegrationPermissionAndAStepUp`, `TestLookupProvidersRefuseWhatDoesNotCheckOut` | Permissions, step-up, checks |
| `web-ui` `tests/unit/lookup` | The page's logic, the sheet, the test dialog and the contact panel |
| `web-ui` `e2e/lookup/lookup-oauth.spec.ts` | The OAuth 2 sign-in in the browser, the search in the web caller, a refused renewal on Admin home; then a provider moved, switched off and deleted |
| `web-ui` `e2e/lookup/lookup-providers.spec.ts` | The page and the web caller's lookup against the seeded server and the fake NeoDesk |

The end-to-end test of the NeoDesk link runs against the stand-in in this repository, whose requests
and answers follow NeoDesk's own code. NeoDesk's tests use a fake NeoPBX in the same way. No test runs
both real servers together.

## Not built yet

- Chat journaling, and a transcript or summary in the journal.
- Caching matched contacts into the company phonebook (3CX's option): answers are cached in memory
  only.
