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
| Personal (`scope` `personal`) | only its account | its account, without a permission |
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
3. When no book has it, the lookup providers of the account's extension department are asked, for at most 4
   seconds; a provider that knows it answers `source: provider` with its `contact`
   ([lookup.md](lookup.md)). `providers=off` skips them.
4. Nothing found answers `source: ""` with the number in E.164.

The match is exact on E.164. A match on the last digits of a number (3CX's "match length") is not
built yet.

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
| `GET /api/phonebook` (`scope`, `search`, `limit`, `offset`) | `neopbx phonebook list` |
| `POST /api/phonebook` | `neopbx phonebook add` |
| `GET`, `PATCH`, `DELETE /api/phonebook/{id}` | `neopbx phonebook show`, `update`, `delete` |
| `GET /api/phonebook/lookup` | `neopbx phonebook lookup` |
| `POST /api/phonebook/import` | `neopbx phonebook import --file contacts.csv` |
| `GET /api/phonebook/export` | `neopbx phonebook export -o phonebook.vcf` |

The search matches names, the company and the mail address, and the digits of a number as people
type them: `030 2312` finds `+49302312...`.

## In the web caller

Contacts (`/phone/contacts`) has the tabs Colleagues, Personal and Company: search, Add contact
in a sheet, Edit and Delete in each row's menu, Import from a file and Export as CSV or vCard. The
company tab offers changes only with `phonebook.edit`. The dial pad's search and the transfer
dialog search the books too, and every incoming and outgoing call is looked up once.

## Not built yet

Bulk delete, contact types beyond the number kinds, the match length and sort order options of
3CX (SYS-26), hiding an extension from directories (EXT-30), a phonebook page in the console and
the phonebook for desk phones (provisioning).

## Tests

```sh
cd neopbx-server
go test ./phonebook/
go test ./console/ -run 'TestPhonebook'
```
