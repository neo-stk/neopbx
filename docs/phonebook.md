# Phonebooks

NeoPBX keeps two kinds of phonebooks for people and companies outside the phone system: each
account's own book, and the company book of each department. The web caller searches both as
people type, shows the name of a known number on an incoming call, and imports and exports them as
CSV and vCard.

The code: `neopbx-server/phonebook` (the model, the store, CSV and vCard), `neopbx-server/console/routes/phonebook`
(the API), the tables `phonebook_entries` and `phonebook_numbers`.

## The model

- An entry has a first name, a last name, a company, a mail address and up to five numbers, one per
  kind: `work`, `mobile`, `home`, `fax`, `other`. It needs a name or a company, and at least one
  number.
- Numbers are stored in E.164. People may type them as they dial them: the server turns them into
  E.164 with its number plan and area code (`numbering.Plan.Dialled`, see [calling.md](calling.md)).
  A number the plan cannot read is refused (`phonebook_number_invalid`).
- A book holds a number once: a second entry with a number the book has is refused
  (`phonebook_duplicate`), and an import skips it.

## Who sees and changes what

| Book | Sees | Changes |
|---|---|---|
| Personal (`scope` `personal`) | only its account | its account, without a permission; a scoped API token with `phonebook.view` or `phonebook.edit` |
| Company (`scope` `company`) | `phonebook.view` in the entry's department; outside multi-company mode also everyone with `phonebook.view` when the department is published | `phonebook.edit` in the entry's department |

Every built-in role from user upwards holds `phonebook.view` in its departments; manager, group
admin and receptionist hold `phonebook.edit`. A company entry without a department named goes into
the one department the account's `phonebook.edit` reaches, or the default department for a system
role. An entry the account does not see answers 404; one it sees but may not change answers 403.
Every change writes an audit entry: `phonebook.entry_created`, `phonebook.entry_updated`,
`phonebook.entry_deleted`, `phonebook.imported`, `phonebook.exported`.

## The lookup of a caller

`GET /api/phonebook/lookup?number=` names a number from one of the account's live calls or a call that ended in the last 24 hours.
The number must match the other party. An unrelated number answers 404 `call_not_found`. A scoped
API token gets 403 `token_not_for_self`, as it does not act for the account's own extension.

1. An internal number of the number space names its extension, when the account sees the
   extension's department in directories (`Grants.Directory`).
2. Any other number is read as people dial it and turned into E.164; then the account's own book is
   searched, then the company book. The oldest matching entry wins.
3. When no book has the whole number, the lookup providers of the account's extension department are
   asked, for at most 4 seconds; a provider that knows it answers `source: provider` with its `contact`
   ([lookup.md](lookup.md)). `providers=off` skips them.
4. When no source has the whole number and the settings compare by the last digits (below), the own
   book and then the company book name it by those.
5. Nothing found answers `source: ""` with the number in E.164.

The name of an incoming call on phones and in the call log (`phonebook.CompanyLookup`) follows the
same rule in the company book of the call's department.

## The settings

`GET` and `PATCH /api/phonebook/settings` (`server.config`), for the whole server; a change writes
`phonebook.settings_updated`:

| Member | Meaning | Default |
|---|---|---|
| `match_digits` | How many last digits of a caller's number name an entry when no entry and no lookup provider has the whole number: 0 for the whole number only, or 5 to 15 (3CX's "match length") | 0 |
| `sort` | The order of the lists: `last_name`, `first_name` or `company`. An entry without that part sorts by the name it shows | `last_name` |

When different numbers in a book end in the same digits, none of them is named: any name would be a
guess.

## Hiding an extension

An extension with `hide_in_phonebook` (**Hide in the phonebook** on its sheet, in Change several and
as `HideInPhonebook` in the CSV import) is left out of the lists people pick colleagues from: the
colleagues of the web caller and the apps (`GET /api/presence`), the people for a new chat, the
people a voicemail message can be forwarded to, and the targets of phone keys, except for people
with `extension.view` in its department. Its own person still sees it. It can be called as before,
a call still shows its name, and administrators see it on their pages. It is a matter of tidy
lists, not of secrecy: a request for the one extension by its id still answers.

## Import and export

`POST /api/phonebook/import?scope=&department_id=&format=` takes the form field `file` (multipart),
up to 2 MiB and 1000 entries:

- CSV with a header row, comma or semicolon. Columns: the export's (`first_name`, `last_name`,
  `company`, `email`, `work`, `mobile`, `home`, `fax`, `other`), 3CX's phonebook export
  (`FirstName`, `LastName`, `Company`, `Mobile`, `Mobile2`, `Home`, `Home2`, `Business`,
  `Business2`, `BusinessFax`, `HomeFax`, `Email`, `Other`, `Pager`) and a few common spellings
  in English and German. A second number of one kind goes in as `other` while that is free.
- vCard 2.1, 3.0 and 4.0: `N` (or `FN`), `ORG`, the first `EMAIL`, and `TEL` with its types
  (`CELL` is mobile, `FAX` is fax, `HOME` is home, the rest is work). Folded lines and grouped
  properties (`item1.TEL`) are read; `tel:` URIs too.

Entries that do not check out are skipped with their line and the reason in the request language;
the rest go in, in one transaction. `GET /api/phonebook/export?scope=&format=csv|vcard` answers the
book as CSV (numbers in E.164, a cell a spreadsheet would read as a formula gets a single quote in
front, which the import takes off again) or as vCard 3.0.

## The API and the command line

| Route | Command |
|---|---|
| `GET /api/phonebook` (`scope`, `department_id`, `search`, `limit`, `offset`) | `neopbx phonebook list` |
| `POST /api/phonebook` | `neopbx phonebook add` |
| `GET`, `PATCH`, `DELETE /api/phonebook/{id}` | `neopbx phonebook show`, `update`, `delete` |
| `POST /api/phonebook/delete` (`ids`, 1 to 500, all or none) | `neopbx phonebook delete-many` |
| `GET`, `PATCH /api/phonebook/settings` | `neopbx phonebook settings`, `settings-set` |
| `GET /api/phonebook/lookup` | `neopbx phonebook lookup` |
| `POST /api/phonebook/import` | `neopbx phonebook import --file contacts.csv` |
| `GET /api/phonebook/export` | `neopbx phonebook export -o phonebook.vcf` |

The search matches names, the company and the mail address, and the digits of a number as people
type them: `030 2312` finds `+49302312...`.

## In the web caller

People, Contacts (`/phone/contacts`) lists both books together; All, Personal and Company in the menu
above it choose what it shows (`?tab=personal`, `?tab=company`). The field on top searches the books with everybody else.
A contact opens on the page of its person, where Edit fills it in in place, for every contact one may
change (`can_edit`), with Delete at the end of the form. New contact stands above the list, the import
from a file and the export as CSV or vCard in the menu beside it, for the book the list shows. An
unknown number offers Save contact on its page. The transfer dialog searches the books too, and every
incoming and outgoing call is looked up once.

## In the console

Admin › People › **Phonebook** (`/admin/people/phonebook`, `phonebook.edit`) lists the company
phonebooks of the departments the account sees, with search and a department filter. A click on a
row changes the contact; the selected rows are deleted together. More holds the import into a
department, the export and, with `server.config`, the settings. Personal books are not shown here.

## On desk phones

Yealink, Grandstream, Snom, Mitel and AudioCodes phones that NeoPBX provisions load the phonebook by
themselves (which models: [provisioning.md](provisioning.md#the-phonebook); **Phones
load the phonebook** in the provisioning settings: on for a new server, off on one that was updated from
a version without it until an admin turns it on). What a phone reads:

| Phone | Extensions | Contacts |
|---|---|---|
| Of one person | those the person sees in the web caller; the ones hidden in the phonebook are in nobody's list, also not in that of who may see every extension | the company phonebooks they see, and their personal phonebook |
| Shared (hot desking), somebody logged in | the same for whoever is logged in | the company phonebooks they see; no personal contacts, because a phone keeps what it loaded |
| Shared, nobody logged in, or a shared AudioCodes phone | none | none |
| Of an extension without an account, or a DECT base with several handsets | those of the extension's department, without the hidden ones | the company phonebook of that department |

An account or an extension that is turned off reads nothing. Fax numbers and mail addresses stay out,
numbers are written as people dial them, and a phone gets 2000 contacts at most (Snom 1000, AudioCodes
700), extensions first.
How the phone proves itself: [provisioning.md](provisioning.md#the-phonebook).

## Not built yet

Contact types beyond the number kinds. Phones of other makers load a phonebook only from an address
of your own, or not at all ([provisioning.md](provisioning.md)).

## Tests

```sh
cd neopbx-server
go test ./phonebook/
go test ./console/ -run 'TestPhonebook'
```
