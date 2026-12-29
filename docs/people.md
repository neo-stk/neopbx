# People

This page describes Admin > People in the console: the list of people, one person's page and
Add a person. The model behind accounts is in [accounts.md](accounts.md), the one behind
extensions and devices in [extensions.md](extensions.md).

## The list

`/admin/people` (account.view) has one row per person: the initials with a mark, the name and
extension, the department and the devices (or in amber why calls do not reach them), and at the
end what a caller meets now (Available, On a call, Away, Cannot be reached, No device) with the
direct number or the role. Search, the department and the filters Cannot be reached and No device
are in the address (`?q=&department=&reach=&flag=&page=`); the server filters, counts and pages.
For those who may change accounts, **Accounts** picks a flag the Admin home's rows lead to:
**Address not confirmed** (`email_unconfirmed`), with **Mark addresses as confirmed** for the
people on the page, **Address on several accounts** (`email_duplicate`), **Directory entry
gone** (`directory_entry_gone`) and **Directory entry not checked** (`directory_unchecked`)
([accounts.md](accounts.md#e-mail-addresses), [identity.md](identity.md#accounts)). The page
loads the list once and then follows the console events (`device.registration`,
`extension.presence`, `extension.status`; `pbx.link` and `resync` load it again), so it never asks
the server in a loop. The counts above the list cover everyone the search and the department
keep, the page only fifty of them: a registration of someone not on the page, or a reach that
changes under the Cannot be reached or No device filter, loads the view again, at most once a
second (`applyListEvent` in `lib/people/reach.ts`). The person's page takes `engine` from its
answer.

The order is by name, by extension or by the last sign-in (`?sort=extension`, `?sort=-last_sign_in`); the
API takes each with `-` in front, and `GET /api/users` also sorts by username, email and creation.
People without a value come last either way.

### Several people at once

Select people and **Change…** switches their sign-in off or on, or puts them into a department with a
role, with Take them out of their other departments as a move (`POST /api/users/bulk/update`,
`neopbx users update-many`). It is all or nothing, under the rules of the routes that change one:
account.edit and a rank above each person for the sign-in; department.members, role.assign and a rank
above theirs in each department they join or leave. A person the caller cannot see answers 404 as one
that does not exist, and the answer does not say which; one they may not change that way, themselves
included, answers 403. An
account with a system role has no checkbox and is refused (409 `bulk_system_role`): its own page proves
the change and tells the owners. Each change is audited as for one person, with `bulk`.

### Import and export

**Import CSV** under More (account.create, `POST /api/users/import`, `neopbx users import`) makes an account
from each row of a file with the columns username, email, first_name, last_name, department, role,
language and time_zone. A user export from 3CX works too, with its EmailAddress, FirstName, LastName,
Department and Role; the same file then makes the extensions
([extensions.md](extensions.md#add-several-and-import-csv)) and links them by address. A row without a username
gets one from its address or name, one without a role becomes user. Every system role and every role
the importer could not give by hand is refused. Each account gets a one-time password link, mailed when
the server sends mail (**Mail everyone their password link** in the console, `send_mail=false` in the API and
`--send-mail false` on the command line keep it back); the console then shows the links that were
not mailed, once. These mails wait behind every other mail, so a password reset never waits for an import
([mail.md](mail.md#the-queue)). When the console address is missing, the check says so in `warnings`, since the import
would be refused with 409 `public_url_required`. A password column is not read. [CSV imports](extensions.md#csv-imports) has the rules every
import shares.

**Export CSV** (account.view, `GET /api/users/export`, `neopbx users export`) writes the people of the search
and department filter in the same columns, then their other departments and the status. It is audited as
`account.exported`.

## A person's page

`/admin/people/users/<id>` holds what were four pages: the account, the extension, its devices and
the voicemail box.

- At the top, whether a call reaches them now and what happens to it.
- One form with one Save: name, address, language and time zone (account.edit,
  `PATCH /api/users/{id}`); the extension's number, department and outbound caller ID
  (extension.edit, `PATCH /api/extensions/{id}`); where calls go when nobody answers, the line is
  busy or no device is online, for the status Available (forwarding.edit or extension.edit,
  `PATCH /api/extensions/{id}/forwarding`); the voicemail box on or off and its mail
  (voicemail.edit, `PATCH /api/voicemail/boxes/{id}`). Only the fields that changed are sent,
  and only the forwarding profile the page edits. Each part goes with the `updated_at` of the copy the page loaded in `If-Match` (account, extension,
  voicemail box): when another admin saved that part meanwhile, the server refuses with 412
  `changed_meanwhile`, the page loads the person again, names the fields the other admin changed
  and keeps this admin's edits of the other fields for a second Save. The page also loads itself again
  while somebody types, for example when a device is switched off: a field both changed then stays on
  the copy it was typed on, so its Save is refused the same way.
  When the server refuses one, the page names it, the parts that saved stay saved, and the next
  Save sends only what is still unsaved.
- Devices: their state, Add device, Show password, New password, switch off, delete (device.edit).
- App invitations, for an account that never signed in and has no password or passkey: Invite to
  the app (account.edit, a step-up the dialog asks for itself) with how long it works and, for a
  person with an address, Send by mail; the invitations with where each stands (open until, used
  when, from which address and in which install, withdrawn, replaced, expired) and Withdraw for an
  open one ([app-sign-in.md](app-sign-in.md), Invitation). The new invitation's QR code, link,
  steps and Print show once.
- Sign-in and access: departments and roles, the system role, panel access, sessions.
- The More menu: Choose picture or Change picture, and Remove picture (account.edit, the
  person's own counts as theirs; [accounts.md](accounts.md), Profile pictures), Password link (a
  step-up first, [accounts.md](accounts.md), Password links), Invite
  to the app, Remove second factor, Sign in as, all statuses and forwarding
  rules (`/supervisor/live/statuses/<extension>`), the extension's other settings (outside calls,
  emergency caller ID, ring time, DIDs, in the extension sheet), the audit log.
- Apart at the end: switch the extension off or on, delete it, disable or enable the account,
  delete it.

## Add a person

One sheet: first and last name (with nothing a mail program turns into a link, 400
`name_has_link`, since sign-in mails greet the person by name as written), address, username (taken from the address or the name when left
empty), department, extension (the next free number of the department, `GET /api/numbers/free`),
role, how they take calls (the apps, a desk phone or both), voicemail on or off and how they sign
in. The server checks the extension's number first (`POST /api/extensions/bulk/check`): a number
that is taken, outside the department's range or not allowed keeps the sheet open and makes
nothing. Then one request (`POST /api/people`) makes the account, the extension, a desk phone
device when one is wanted and switches the voicemail box off when asked, in one transaction: a part
the server refuses (another admin took the number a moment earlier) or a step-up that is cancelled
makes nothing, so no account stays without its extension or desk phone. Each part needs the
permission of its own route in the department (account.create, extension.edit, device.edit with a
step-up first for a browser session, voicemail.edit to switch the box off), checked before anything
is written; a part the admin may not make is left out and named at the end. It ends with what the
person needs: for a person who gets the apps, Invite to the app, one code that sets up the phone app
and lets them choose their own password ([app-sign-in.md](app-sign-in.md), Invitation), with the
password link for a browser below it; for a person without the apps, the one-time password link as
a QR code and as text with the time it stops working; and the desk phone's steps. The link is shown
only there.

## What is not a person

| Kind | Where |
|---|---|
| Meeting room phone, door station, lobby phone, any extension without a person | Admin > Devices > Rooms and doors (`/admin/devices/rooms`, extension.view), the old extension list and pages; `?link=all` lists every extension |
| Hot desk | Admin > Devices > Hot desking |
| Every desk phone of a person, provisioned or set up by hand, and what to type into one by hand | Admin > Devices > Desk phones (`/admin/devices`); a phone set up by hand opens `/admin/devices/phones/by-hand/<device id>` |
| Shared mailbox | Admin > Incoming calls > Shared voicemail |
| Number plan, Add several, and Import CSV and Export CSV of extensions | Rooms and doors (More menu) |

The old addresses `/users`, `/extensions`, `/admin/people/extensions` and their sub-pages redirect
(`web-ui/src/lib/shell/redirects.ts`).

## The API

| Route | Needs | What it answers |
|---|---|---|
| `GET /api/people?q=&department_id=&status=&reach=&flag=&limit=&offset=` | account.view | The accounts of the departments account.view reaches, each with its extension, devices, direct numbers, status, voicemail box and reach; `counts` per reach before the reach filter; `engine` says whether registrations are known |
| `GET /api/people/{id}` | account.view | One person as the list shows them, with `engine` as on the list; 404 for an account the caller may not see |
| `POST /api/people` | account.create, and per part extension.edit, device.edit (step-up), voicemail.edit in the department | Add a person: the account with its extension, a desk phone and the voicemail box, all or nothing; answers the user, the password link, the extension, the desk phone's id and the box's id |

The answer joins what the separate routes answer, and each part follows the permission of the
route it comes from, so the People page shows nobody more than the old pages did:

| Part | Shown when the caller has | Same as |
|---|---|---|
| `user` | account.view in one of the person's departments | `GET /api/users/{id}` |
| `extension` | extension.view in the extension's department | `GET /api/extensions?account_id=` |
| `devices` with `state` | device.view there | `GET /api/devices`, `GET /api/devices/registrations` |
| `direct_numbers` | number.view there | `GET /api/dids` |
| `presence` | the extension in the caller's presence directory | `GET /api/presence` |
| `voicemail_box_id` | voicemail.view there | `GET /api/voicemail/boxes` |

A hidden part is `null` (`""` for the box). The reach is:

| Reach | When |
|---|---|
| `reachable` | at least one device of the extension that is on is registered |
| `unreachable` | the extension has devices that are on and none is registered |
| `no_device` | the extension has no device that is on |
| `no_extension` | the caller sees no extension of the person |
| `extension_off` | the extension is switched off |
| `disabled` | the account is disabled |
| `unknown` | the caller may not see the devices, or the server has no connection to the phone engine |

Search matches the name, the username, the mail address, the extension's number and the digits
of a direct number. The command line has `neopbx users reach` and `neopbx users reach-show`.

### How the list reads

An answer reads the same few tables whatever the number of people, and only the page in full:

1. The accounts the department and the status keep, with their extensions, in one query, in the
   list's order; their devices in one more, and the direct numbers in one.
2. Each person's reach by `ReachOf`, the rule Admin Home counts with, from the devices that are on
   and the registrations the phone engine reports now. The search and the reach filter run here,
   in Go: the reach needs the engine's registrations, which only the engine knows, and the search
   also matches direct numbers the caller may see. The counts and the total come from the same
   pass, so they stay exact.
3. For the page only: the accounts with their memberships and role labels, the devices, the
   voicemail boxes and the statuses, one query each (`routeutil.UsersOf`, `calling.DevicesOf`).

On a system with 3,000 people, 3,000 extensions and 6,000 devices a page of 50 takes about 50 to
120 ms on SQLite and PostgreSQL (`TestBigSystemRouteSpeed`, built with `go test -tags bigsystem`).
`TestListRoutesReadAPageWithTheSameQueriesForAnyNumberOfAccounts` fails when a page needs more
queries on a bigger system.

## Tests

```sh
cd neopbx-server
go test ./console -run 'TestPeople|BulkAccount|AccountImport|AccountsExport'
cd ../web-ui
npx vitest run tests/unit/people
NEOPBX_FIXTURES=1 npx playwright test e2e/people/people.spec.ts --project chromium --project firefox
npx playwright test e2e/people/people-stack.spec.ts   # against a seeded test stack, test-stack.md
```

`TestPeopleShowsADepartmentAdminOnlyTheirDepartment`, `TestPeopleLeavesOutWhatTheCallersPanelAccessHides`
and `TestPeopleKeepsEachCompanyToItself` fail when one of the checks above is removed;
`TestPeopleSaysWhoCanBeReachedFromTheEndpointEvents` follows the reach through the fake
Asterisk's endpoint events.
