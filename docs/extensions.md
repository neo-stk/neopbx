# Extensions, devices and the number plan

This page describes the console pages for extensions and their devices, and the number plan. The
model behind them (one number space, an extension per person, devices as PJSIP endpoints) is in
[calling.md](calling.md). The website's docs page is written from this one.

## Who sees what

| Page | Address | Needs |
|---|---|---|
| Rooms and doors (extensions) | `/admin/devices/rooms` | extension.view; extension.edit to add and change, extension.delete to delete |
| An extension | `/admin/devices/rooms/<id>` | extension.view; device.view for its devices, device.edit to change them; number.view for its DIDs |
| Number plan | `/admin/devices/rooms/plan` | extension.view |
| A person's extension | `/admin/people/users/<id>` ([people.md](people.md)) | account.view and extension.view; extension.edit to change or add one |

A department role sees the extensions of its departments only, as everywhere (accounts.md). The
page hides what the permissions would refuse; the server checks every request anyway.

## The extension list

- Search matches the number or the name. The filters are the department, whether the extension is
  on and whether it belongs to a person. Search, filters and the page live in the address
  (`/admin/devices/rooms?q=&department=&status=on|off&link=person|all&page=`; without `link` the list shows the extensions of no person), so Back undoes a filter and a
  link shows the same list.
- Each row shows the number, the name (with the person's name when it differs, or "No person"),
  the department, the outbound caller ID, the outside calls it may make, the number of devices
  and whether it is on. A click opens the extension.
- Add extension opens the sheet. More holds Add several, Import CSV, Export CSV and the number plan.

## Adding and changing an extension

The sheet asks for:

| Field | What it does |
|---|---|
| Number | 2 to 8 digits, not starting with 0, not an emergency number. A new extension gets the next free number of its department (`GET /api/numbers/free`); the hint names the next few. In multi-company mode it lies in the department's range. |
| Name | Shown on phones and in the phonebook. Picking a person fills an empty name with theirs. |
| Department | Only when the person sees more than one. |
| Person | The account the extension belongs to: active accounts of the department, or with a system role, that have no extension yet. A person has at most one extension. |
| Outbound caller ID | One of the department's DIDs, or the trunk's main number. A trunk presents it only when it is one of its own numbers (calling.md). |
| DIDs that ring here | With number.edit: the department's DIDs as checkboxes. A ticked DID leads to this extension; unticking one that led here makes it lead nowhere. Each change is a `PATCH /api/dids/{id}` after the extension is saved. |
| Outside calls | All numbers, own country only, or internal only. Emergency calls always go through. |
| Show the number on outside calls | Department default (shown or hidden, as the department's Hide the number on outside calls says), Always or Never. It covers the calls the person places (phone, apps, dial pad, their click to call); forwards, Send elsewhere, transfers, queue callbacks and call flows show the number as before. `*31#` shows it and `#31#` hides it for one call; calls inside the phone system and emergency calls always show it. |
| Emergency caller ID | E.164; empty takes the department's or the server's. |
| Ring time | Seconds the devices ring before the call counts as unanswered; 0 is the server's default. |
| On | An extension that is off keeps its settings; its devices cannot register. |

A refusal of the server lands on its field: a taken number on Number, an account that already has
an extension on Person.

When Person changes to another account or is cleared, or the person's account is deleted (which
first clears Person, the same way), what the previous person had on the extension goes with them:

| Goes with the previous person | Stays with the extension |
|---|---|
| Their web callers, the apps they set up themselves and the devices of their app sign-ins: removed, their registrations end and an open web caller closes at once (audit `device.deleted`, reason `extension_reassigned`) | Desk phones and adapters, as they are |
| | Phone apps and SIP devices an administrator set up, with a new SIP password (audit `device.password_regenerated`, same reason), since the previous person's phone may hold the old one |
| Their mobile number, its ring and the forwards and exceptions to their mobile or to an outside number | Forwards to places in the phone system (another extension, a queue, a voicemail box): they serve the extension's role |
| Their status, status message, custom status names and status schedule; the status goes back to available | Ring time, number, department, caller IDs, queue and ring group membership |
| Their hot-desk PIN; shared phones logged in as the extension are logged out | Whether the extension may hot desk |
| The name, when it was their name: it becomes the new person's (a name that is no person's, such as "Reception", stays) | |

The voicemail box and favourites are the person's, not the extension's: the previous person keeps
theirs and the new one gets their own. The audit entry `extension.updated` names
`previous_account_id` and `account_id`. The sheet says what goes and what stays when Person
changes.

A person's page ([people.md](people.md)) shows the person's extension and changes its number,
department and outbound caller ID; More extension settings opens this sheet, and Add extension
opens it with the account filled in.

## Add several and Import CSV

Both check before they make anything. Add several sends the rows to `POST /api/extensions/bulk/check`,
which tries every row in order in a transaction it rolls back, and answers for each row whether
`POST /api/extensions/bulk` would make it and why not. The preview shows every row with what will
happen; Add makes only the rows the server would make, in one request.

**Add several** makes extensions with numbers in a row: the first number (the next free one is
filled in), how many (1 to 100), a name with `{number}` in it, the department and the outside
calls.

**Import CSV** sends the file to `POST /api/extensions/import`, which reads it in the column layout
of 3CX's user export and bulk import (V20), so a list from 3CX imports as it is
([CSV imports](#csv-imports) has the rules every import shares):

| Column | Read as |
|---|---|
| `Number` | The extension's number. A row without one is left out. |
| `FirstName`, `LastName` | The name, joined with a space; without both, the name of the matched account. |
| `EmailAddress` | Links the extension to the account with that address, if there is one. |
| `OutboundCallerID` | The outbound caller ID; spaces, dashes and brackets go, 00 becomes +. |
| `DID` | One or more DIDs, joined with `:`, as 3CX writes them. Each is matched to a DID here by its number, or for 3CX's masks (`*4930...`) and numbers without the country code by the one DID whose number ends in its digits. A DID that does not match, or that leads somewhere already, is named in the preview and left out; the row is still made. |
| `Department` | The department by name; a name that does not exist leaves the row out. Rows without the column take the department chosen in the sheet. |
| `Disabled` | `1` makes the extension off. |
| `OutboundCalls`, `EmergencyCallerID`, `RingSeconds`, `ShowNumber` | NeoPBX's own columns, as Export CSV writes them. `ShowNumber` is `department`, `always` or `never`. |
| `HideInPhonebook` | `1` hides the extension in the phonebook ([phonebook.md](phonebook.md#hiding-an-extension)). |

The matched DIDs point at their new extensions in the same transaction. A DID needs number.edit in
its department, an address account.view of its account; one that does not match is named and left out,
and the row is still made. `neopbx extensions import --file users.csv` does the same on the command
line.

**Export CSV** writes the list as it is filtered, in the same columns: the 3CX columns `Number`,
`FirstName`, `LastName`, `EmailAddress`, `OutboundCallerID`, `DID`, `Department`, `Disabled`,
then `OutboundCalls`, `EmergencyCallerID`, `RingSeconds`, `ShowNumber` and 3CX's `HideInPhonebook`. The name is split at its first space;
the address is the linked account's. A name, address or department that starts with `=`, `+`, `-`
or `@` gets a single quote in front, so a spreadsheet opens it as text and not as a formula;
Import CSV takes the quote off again.

## Change several at once

Select extensions in the list (extension.edit) and **Change…** opens a sheet with the department, on
or off, outside calls, Show the number on outside calls, the ring time, where one status forwards calls
and the voicemail greeting. A field left at No change stays as each extension has it. `POST /api/extensions/bulk/update` takes the `ids` (up to 500) and the
fields to change; `check` answers what would happen to each and changes nothing. It is all or nothing
in one transaction: when one extension cannot take the change, such as a move away from its person's
department, the error names it and none is changed. Each extension is saved and audited as a change of
one is (`extension.updated` with `bulk`), with everything a move to another department or company takes
with it. An extension the caller cannot see answers 404 as one that does not exist, and the answer
does not say which one it was; one they see but may not change answers 403. The command line has
`neopbx extensions update-many`.

- **Forwarding** (`forwarding`) names a `status` and the parts of its profile that change
  ([forwarding.md](forwarding.md)); everything else, also a rule for the
  other callers, stays. `my_mobile` is each extension's own mobile, and `voicemail` with an empty `id`
  each extension's own mailbox. A target one of them may not have (itself, another company) refuses
  the change for all.
- **Greeting** (`greeting`) gives each mailbox a copy of another extension's greeting
  (`from_extension_id`, `kind` `unavailable` or `busy`), or with an empty `from_extension_id` the
  default prompt. It needs voicemail.edit in each extension's department and voicemail.view for the
  greeting copied. The copy is the mailbox's own: a later change of the original leaves it alone.

Both are part of the extension's one audit entry (`forwarding`, `greeting`).

Changing several people at once works the same way ([people.md](people.md#several-people-at-once)).

## CSV imports

Extensions, numbers ([trunks-and-call-rules.md](trunks-and-call-rules.md)) and accounts
([people.md](people.md#import-and-export)) import through one reader (`neopbx-server/csvfile`) and answer in
one shape:

- The form field `file` holds a CSV with a header row, up to 2 MiB and 1000 rows: UTF-8 with or without
  a byte order mark, UTF-16 with one, or Windows-1252 as Excel saves it; commas, semicolons (German
  Excel) or tabs. Column names ignore case, spaces, dashes and underscores. The phonebook import reads
  CSV files with the same reader.
- `check=true` tries every row and rolls it back. The console and the command line do this first; on the
  command line `--yes` skips it and `--check` stops after it.
- `refused` lists every refused cell with its row (the line of the file), its column as the file writes
  it, a code and a sentence. One refused row keeps the whole file out (422 `import_refused`), unless
  `good_rows=true` asks for the others.
- `left_out` lists cells whose row goes in without them, `ignored_columns` the columns nothing reads.
- `refused_file` holds the refused rows as a CSV, with the file's own header and cells and the reason in a last
  column `error`, which an import does not read. The console saves it with **Save the rows left out**.
- `warnings` says in a check what would refuse the import as a whole.
- A cell is text whatever it starts with; nothing runs a formula. The exports put a single quote in
  front of a text that starts with `=`, `+`, `-` or `@`, and the import takes it off again.
- A phone number may be written in E.164, with 00, with the national prefix, or as digits that start with
  the country code, which is what a spreadsheet leaves of `+4930...`. One the spreadsheet rounded
  (`4.9E+11`) is refused, since its last digits are gone.
- A name in a cell (a department, a trunk, a destination, a role) is looked up only among what the caller
  may use. Any other reads as one that does not exist.

## An extension's page

The facts, the devices and the DIDs that lead to the extension, then switching it off and deleting
it apart at the end. Deleting an extension deletes its devices and frees its number; DIDs and
inbound rules that pointed at it lose that destination (calling.md).

### Devices

Each device is its own PJSIP endpoint with its own SIP login, and all of an extension's devices
ring together.

- **Add device** asks for the kind (desk phone, web caller, phone app, analogue adapter, other SIP
  device), a name and the transport (UDP, TCP, TLS; WebSocket only for the web caller and the
  apps). The server makes the password and the page shows the SIP login once.
- **The SIP login** shows the server and port (`sip_server`, `sip_port` of the answer: the host of
  the console's public address, else the NAT settings' external address, else the host the console
  was reached at, and the SIP port of the device's transport), the transport, the user name, which
  is also the auth name (`dev-<id>`), and the password, each with Copy. For a phone app or another
  SIP device it adds a QR code that holds all of it as a SIP URI,
  `sip:dev-12:<password>@pbx.example.com:5060;transport=udp`, for softphones that read account QR
  codes. Closing the dialog forgets the password.
- **Show password** shows it again. A browser session proves the person's password first (the
  step-up of accounts.md); the reveal is written to the audit log. It is the only way a SIP
  password leaves the server after the device is made: no other answer carries one (decision P91).
- **New password** makes a new one after a question; the old one stops working at the next apply
  of Asterisk's configuration, within seconds. Adding a device and New password ask for the same
  step-up as Show password, because each hands out a working SIP login (#372). Show password and
  New password count against one limit of the account that acts, 30 an hour through its sessions
  and API tokens together, the admin's during "sign in as", shared with a phone's URL and window
  (provisioning.md, "SIP logins from the console"); past it the console says what the person can do
  and in how many minutes, and the refusal goes into the audit log (`device.password_reveal_refused`).
  Adding a device has its own limit of 100 an hour (`device_add_limited`).
- **New SIP passwords** on Devices › Rooms and doors (`device.edit`): select extensions in the list
  and every device of them gets a new password at once, as New password does for one (EXT-37,
  `POST /api/devices/passwords` with `extension_ids`, `neopbx devices new-passwords --extensions
  5,6 --yes`). Web callers and apps signed in through the server are left out: they get
  short-lived credentials from the server and fetch new ones by themselves. It is all or nothing:
  an extension the caller may not change refuses the whole request, one they cannot see answers
  as one that does not exist, without saying which, and nothing changes. Each device asks for the
  same step-up, counts against the same hourly limit and gets its own audit entry
  (`device.password_regenerated` with `bulk`, without the password). The answer and the dialog
  after it show each new login once. A provisioned phone, and the DECT base of a handset, is told
  to fetch its file with the new password (the check-sync NOTIFY, audited as `phone.resynced` with
  the reason `password_changed`), as after New password on one device; a device set up by hand
  needs the new password typed in.
- **Edit** changes the name, the transport, the device's emergency caller ID and whether it is on.
  A new transport on a provisioned phone's device goes into its files, and the phone is told to
  fetch them.
  The kind stays; a device of another kind is a new device.
- **Registration** comes from Asterisk's endpoint events, which the link to Asterisk follows
  (pbx-link.md). The page asks `GET /api/devices/registrations?extension_id=` once and then follows the `device.registration` events (a change of the link to Asterisk or a resync asks again):
  Registered, Not registered, or Not known while the server has no connection to Asterisk or runs
  without it, with a sentence that says which.

Provisioning of desk phones (templates, MAC addresses, provisioning URLs) is the phones part
(PHN rows of the parity ledger).

## The number plan

`/admin/devices/rooms/plan` shows, for a department:

- its space: the department's number range, or 100 to 999 when it has none, with how many numbers
  are free, taken and kept for emergency calls (`GET /api/numbers/space`). A number another
  department took counts as taken: the space is one for the whole server.
- the free numbers in runs, both ends included, a hundred runs a page (`runs_limit` up to 1000 and
  `runs_offset`; `ranges_total` says how many there are). The counts come from the taken numbers
  and the few numbers that can read as an emergency number or a help line, so a range of any length
  answers at once. A department the account's `extension.view` does not reach answers 404.
- every taken number with its kind and owner, searched by the start of the number or the owner's
  name (`GET /api/numbers?q=&kind=&department_id=`), each extension linked to its page.

In multi-company mode each company keeps to its range; a department's range is set on its page
(only by a system role, decision P22).

## The API added for these pages

| Route | What it does |
|---|---|
| `GET /api/extensions?account_id=&enabled=&linked=` | More filters of the list; every extension now names its account (`account_name`). |
| `POST /api/extensions/bulk/check` | What a bulk request would do with each item; changes nothing and writes no audit entry. |
| `POST /api/extensions/bulk/update` | Changes several extensions at once, all or nothing. |
| `POST /api/extensions/import` | Extensions from a CSV in 3CX's layout. |
| `POST /api/devices/passwords` | New SIP passwords for every device of several extensions, all or nothing, each answered once. |
| `GET /api/devices/registrations?extension_id=` | Whether each device in scope is registered; `asterisk` says `off`, `connected` or `disconnected`. |
| `GET /api/numbers/space?department_id=&runs_limit=&runs_offset=` | A department's number space with a page of its free runs. |
| `GET /api/numbers?q=&kind=&department_id=` | Filters of the number space. |
| `GET /api/dids?destination_kind=&destination_id=` | The DIDs that lead to one destination. |

The answers that carry a device's password (create, new password, new passwords, reveal) also carry `sip_server`
and `sip_port`. The command line has `neopbx extensions check-many`, `neopbx devices registrations`,
`neopbx numbers space` and the new flags of `extensions list`, `numbers list` and `dids list`
([command reference](https://docs.neopbx.org/command-line/reference)).

## Tests

```sh
cd neopbx-server
go test ./csvfile ./calling ./pbx ./console -run 'Spreadsheet|BulkExtension|ImportReads|BulkCheck|ExtensionListFilters|NumberSpace|DIDsListByDestination|NewDeviceSays|DeviceRegistrations'
cd ../web-ui
npx vitest run tests/unit/extensions tests/unit/api-schemas.test.ts
npx playwright test e2e/extensions --project chromium   # against a seeded test stack, test-stack.md
```

The seed step `extension-pages` of `cmd/devseed` adds extensions of rooms and things (one off, with
call barring), outbound caller IDs from the seeded DIDs and devices of every kind, so the pages
and the screenshots have data.
