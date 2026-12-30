# Trunks, numbers and call rules in the console

The console pages for the lines to providers and for how calls find their way. The model behind
them (trunks, DIDs, rules, the emergency route, the engine's dry run) is in
[calling.md](calling.md); the provider templates are in
[provider-templates.md](provider-templates.md).

| Page | Address | Shown with | Changes need |
|---|---|---|---|
| Providers (lines to providers) | `/admin/lines`, `/admin/lines/providers/<id>` | trunk.view | trunk.edit from a system role |
| Numbers | `/admin/incoming-calls` | number.view | number.edit |
| Outgoing rules | `/admin/lines/outgoing-rules` (inbound and blocked below) | route.view | route.edit; server records from a system role |
| Emergency calls | `/admin/lines/emergency` | route.view | route.edit; server records from a system role |
| Sites and links | `/admin/lines/sites` | trunk.view | trunk.edit from a system role |
| Settings › Server, calling | `/admin/settings/server#calling-numbers-group` | server.config | server.config |

A department role sees the trunks its departments may use, and the numbers, rules and blocks of
its departments. It changes those of its departments, and only on trunks they may use; the server
answers `trunk_not_assigned` otherwise and the sheet shows that sentence.

## Providers

The list shows each line with its provider product (or the address of one set up by hand) and its
main number, and at the end its state in words and its calls now, or for a line that is down the
reason and since when. The states come in one answer (`GET /api/trunks/states`) and follow the
live events; [lines.md](lines.md) says what each state means.

**Add provider** opens a sheet in two steps:

1. The provider. The search finds a template by every word typed in the provider's or product's
   name or in the other names people know them by ("Telekom", "QSC", "MagentaZuhause"; the
   template's `aliases`), across punctuation ("dusnet" finds dus.net). The country starts at the
   server's (`GET /api/providers` answers it as `country` and lists its templates first, and the
   sheet reads every page of the list); once something is typed, the matches of the other countries
   follow under "In other countries". A screen reader hears how many fit. **My provider is not
   listed** is always there and opens the generic form.
2. What the provider needs. For a template: how it connects when the product has more than one
   way, asked as one question in plain words (encrypted or not, signing in or a fixed address; the
   variant's `label_key`), the encryption when it offers TLS and more (encrypted with the calls too,
   encrypted sign-in only, or not encrypted, the recommended one marked), and only the fields that
   variant names, labelled in the provider's own words (`providers.fields.*`). An account with one
   login per number takes its numbers one per row and adds a line per number
   ([provider-templates.md](provider-templates.md#accounts-with-one-login-per-number)); one with one
   login per block takes each block's first and last number and adds a line per block. The
   template's notes show as hints in the language of the provider's documentation. For a generic
   trunk: every field, by registration (also for a whole block of numbers at once) or by address, with caller ID mode, number format, DTMF
   mode and codecs.

Phone numbers go in one per line in any written form; the sheet turns them into E.164, names what
is no number, and makes the first one the main number. The server checks the trunk against
Asterisk before it saves it (`trunk_invalid`).

A line's page shows its state at the top with **Test connection**, which says what failed in
plain words ([lines.md](lines.md#test-connection)). One form below changes the connection (the
template's fields or the server, port, transport, user name, From domain and second server of a
line set up by hand, with SIP over IPv6 on the internet protocol, and a new password; empty keeps the old one), the outgoing number, the calls at once, which calls it carries
and where calls to numbers nobody has go, with one Save that sends only what changed. Then come the
numbers on the line, the departments that may use it with their limits (a sheet), and what
happened to it lately. The switch in the head turns it on and off after asking; Delete is at the
end. The template stays; its numbers are DIDs.

## Numbers

The numbers from outside (DIDs) with their trunk, department and destination. The search, the
trunk and department filters and the page are in the address (`?q=&trunk=&department=&page=`), so
one department's numbers are a link of their own. **Add numbers** takes one number or a range
(`POST /api/dids/range`, at most 1000 numbers, all or none). **Import CSV** under More reads a list
with the columns number, name, trunk, department and destination (`POST /api/dids/import`); trunk and
department are names, the destination is an internal number, and rows without a trunk or department
take the ones chosen in the sheet. An emergency number or a help line is refused in every form. [CSV imports](extensions.md#csv-imports) has the rules. Where calls go is picked from the
destinations the person may see (`GET /api/destinations`). That list reads the number space and
the voicemail boxes, which mostly have no number of their own, so a
destination kind a later feature adds (ring group, queue, voicemail) shows up in every picker
once it reserves numbers. `for_department` keeps what a record of that department may point at: in
multi-company mode the department's own, else all of them. `GET /api/announcements` takes it too.
`kind` may be repeated, and a kind asked for by name also shows what its own page shows: ring groups with
`ringgroup.view`, queues with `queue.view`, menus with `ivr.view`, call flows with `callflow.view`, mailboxes
with `voicemail.view`. All pickers are one component (`web-ui/src/lib/callrules/DestinationPicker.svelte`), also
those of menus, office hours, ring groups, queues, call flows and forwarding: it searches on the server and loads
50 at a time.

## The number's name on ringing phones

`show_name` of a DID and of a queue (**On ringing phones**: `off`, `before` or `after`, off by
default) puts its name with the caller's on the devices that ring (`engine/linename.go`): "Sales: Max
Weber", "Max Weber (Sales)", or "Sales" alone for a caller without a name. So a person who takes
calls for several numbers or queues sees which one the caller rang.

- The name goes out in the display name of the call's From header, and in the connected line when
  the caller's name arrives while the phone rings, so every maker's phone can show it. The number
  stays the caller's, so calling back works, and the call log keeps the caller's own name.
- A queue with the setting shows its own name instead of the number's while the call waits in it.
- Only devices of the number's or queue's own department show it, so no name reaches another
  department or company.
- A help line, an emergency call and a call that may be the emergency service calling back show
  nothing added. A call back that rings a person at another extension than the one it came in for
  says that extension ([web-caller.md](web-caller.md#an-emergency-call-when-the-device-or-the-session-ends)).
- Once a phone answers, it shows the caller alone.

## Call rules

- **Outbound**: the rules in the order the engine tries them, each as a line ("Numbers starting
  with 01 go out over Main line, then Fernhill backup line") with its name, department, the
  other conditions and what it does to the number below. The order changes by dragging a rule or with its
  arrow buttons; the buttons keep the keyboard focus on the moved rule and a status line says
  where it went. `PUT /api/outbound-rules/order` takes the ids of every rule the person sees; an
  order made from an old list is refused (`rule_order_stale`) and the list loads again. The sheet
  picks the trunks and bridges the rule tries, up to five, and **Number shown**: the extension's
  number, the trunk's main number, or one of the trunks' numbers ([calling.md](calling.md)). **Try a
  number** runs the engine's dry run for an extension and a number and shows the decision, the
  rule, and each trunk with the number and caller ID it would send or why it is skipped. A number
  with a bridge's prefix shows that it goes across the bridge ([bridges.md](bridges.md)).
  In both dry runs, lines outside your `trunk.view` departments keep their place in the list.
  You see why a line is skipped or used as a last resort, but not its name, ID or numbers.
  The number goes without spaces and dashes, as a keypad sends it.
- **Inbound** (a section of the same page; `?tab=inbound` opens it there): rules per DID by caller pattern (`anonymous`, `*`, or digits with a `*` at the
  start or the end, in national, international or E.164 form alike), each sending those callers to a destination.
- **Blocked numbers** (below; `?tab=blocked`): numbers and patterns that never ring or that nobody may call, for the server
  or one department. Refused ranges below are the starts of numbers no call or text reaches, in
  E.164; an `x` stands for any digit, so `+1xxx976` is the exchange 976 in every area code of North America.
  A range with an `x` leaves out the country's toll-free numbers unless it starts with their code (`+1800`).
  **Allow a number** lets one whole number through although a refused range holds it, never the start of
  numbers; blocked numbers and barring still hold for it. Both belong to the server: only a system role
  changes them, and every change is in the audit log. While the server is down, no phone reaches any outside
  number but an emergency number, an allowed one neither.
- **Emergency calls**: at the top what an emergency call does on this server, from the engine's
  own order (the lines it tries, the number it shows; [lines.md](lines.md#emergency-calls)), with
  a warning when no line is chosen or the chosen one is off and a red notice when no line is on.
  Then the country's emergency numbers (read-only, from the number plan), the server's emergency
  line and caller ID, where the phones are and who is told about an emergency call, each
  department's own line and caller ID, and a dry run.

## Settings › Calling

The server's country (its number plan reads every number and names the emergency numbers), the
area code local numbers get, how many days the call journal keeps calls, and the extension the
failsafe rings while the server is down. `GET /api/calling/countries` lists the countries with a
number plan: Austria, Belgium, Czechia, Denmark, France, Germany, Ireland, Italy, Liechtenstein, Luxembourg, the Netherlands, Poland, Spain, Switzerland, the United Kingdom and the United States.
Another country is refused (`country_unknown`), and the page says that a country missing from the
list has no emergency numbers here. A new country's refused ranges (its premium numbers) are added
once, when the server changes to it. The country also sets the tones the server and the phones play, the public holidays new office hours start with and the provider templates the picker
shows first.

| Country | Emergency numbers | Source |
|---|---|---|
| Germany | 110, 112 | Bundesnetzagentur |
| Austria | 112, 122, 128, 133, 140, 141, 142, 144, 147 | KEM-V 2009, § 18 |
| Switzerland | 112, 117, 118, 142, 143, 144, 145, 147, 1414, 1415 | AEFV Art. 28, 28a and 29 (BAKOM) |
| France | 15, 17, 18, 112, 114, 115, 119, 191, 196, 197, 116000, 116117 | Arcep decision 02-1179, annex as replaced by decision 2022-2372 |
| Italy | 112, 113, 114, 115, 118, 1530 | AGCOM delibera 8/15/CIR, Allegato A, art. 12 (1530 since delibera 312/20/CIR) |
| Luxembourg | 112, 113 | ILR regulation 14/174/ILR, art. 64 |
| Belgium | 112, 100, 101, 102, 103, 104, 106, 107, 108, 110, 1813, 1712 | Royal decree of 27 April 2007, art. 59; BIPT, access to emergency services |
| Czechia | 112, 150, 155, 156, 158 | Decree 117/2007 Sb., annex 1, 4.1 and 4.5 |
| Denmark | 112 | BEK nr 1883 of 7 December 2020, § 13 |
| Ireland | 112, 999 | ComReg 15/136R4, Appendix 10 |
| Liechtenstein | 112, 117, 118, 143, 144, 145, 147, 1414 | LGBl. 2025 Nr. 54, art. 25; Landespolizei, rescue organisations (1414, air rescue) |
| Netherlands | 112 | Nummerplan telefoon- en ISDN-diensten, bijlage 1 |
| Poland | 112, 984, 985, 986, 987, 991, 992, 993, 994, 995, 996, 997, 998, 999 | Dz.U. 2024 poz. 1862, annex § 9 |
| Spain | 112, 061, 062, 080, 085, 088, 091, 092, 1006 | Resolution BOE-A-2008-19663; Real Decreto 2296/2004 (112) |
| United Kingdom | 999, 112, 18000 | GOV.UK, 999 and 112; BT price list, Relay UK (18000, the text relay) |
| United States | 911, 988 | 47 CFR 9.16 (911) and 52.200 (988) |

In the United States, a multi-line phone system also has to tell somebody on site about a 911 call
and to send a dispatchable location with it: the street address, and what it takes to find the caller,
such as floor and room ([47 CFR 9.16](https://www.ecfr.gov/current/title-47/section-9.16), terms in
[9.3](https://www.ecfr.gov/current/title-47/section-9.3)). The notice has to say that a 911 call was
made, a number to call back and the place, and it may not delay the call. For both:

1. On the Emergency calls page, enter the address of the main office and of each site, and the people
   and mail addresses to tell. The page names each place in the United States that lacks one of them.
2. Give phones on another floor or in a room of their own that floor and room there.
3. Ask the provider whether it takes a location in the call. If so, set the line your emergency calls
   use to TCP or TLS, turn on **Send the place with emergency calls** and try it together with the
   provider. Telnyx
   ([dynamic E911](https://developers.telnyx.com/docs/voice/sip-trunking/emergency-calling-dynamic-e911))
   and Twilio ([emergency calling](https://www.twilio.com/docs/sip-trunking/emergency-calling))
   describe what they need for it. With other providers, register the address of your number with them.

What happens to the call, and what the notice holds, is in
[calling.md](calling.md#where-the-call-comes-from-and-who-is-told). The test number 933, with which
some providers read back the address they have for your number, is an ordinary call here: it tells
nobody and carries no place, so it checks only what the provider has on file.

Each plan names the article behind each of its numbers (`emergency.basis`); the loader refuses a
number without one.

Each country's number plan is a file in `neopbx-server/numbering/countries/` with its sources; the
emergency numbers are in it, and the engine and Asterisk's failsafe both take them from there, in
every form the plan gives (see [calling.md](calling.md)): "0133", "+43 133" and "0043 (0) 133"
reach 133 like the bare number, while a longer number that starts with one ("1330") is an ordinary
call. The list holds every number a line must
reach directly, not only the emergency services in the narrow sense: Austria's help lines of § 18
(141, 142, 147) and Switzerland's help lines (142 victim support, 143, 145 poison, 147) and air
rescue (1414 Rega, 1415 Air-Glaciers); France's list as Arcep keeps it, with the help lines 115,
119, 116000 and 116117. A call limit, a lock or barring never stops them.

France's 114 is the emergency number for people with hearing impairments. NeoPBX routes a call to
it like every other emergency number, voice or fax, to the emergency route; text messages are not
a phone system's matter. France's 3651 before a number hides the caller's number for that call
(Orange's code; `#31#` works too), also before an emergency number, which still shows it. An
internal number that starts with 3651 stays internal. Czechia, Denmark, Italy, Liechtenstein,
Luxembourg, Poland and Spain have no national prefix: the whole national number is dialled (Italy's `06 12345678`, Luxembourg's `4796 1234`), so the
forms of their emergency numbers have no `+39 0` or `+352 0`, and in Luxembourg numbers beginning
with 0 are an operator's own and no number (`not_public_prefixes`), so `0112` there is only 112
after an outside-line 0.

North America's `*67` before an emergency number is read on every server and the number dialled,
so behind an outside line `*` or `*6` a number that starts with 67 and goes on with an emergency
number is that emergency call: `*67112` with an outside line `*` is 112, not the local number
67112. Dial codes are refused that would start one: `*6` or `*67` for a code that takes an
extension, and any code that starts with `*67` and goes on.

The country is the server's: every company, department and site of one server takes its number
plan. A site in another country can have that country's emergency numbers, help lines and tones,
as the next section says; everything else about numbers (the area code, how numbers are written and
sent, the outbound rules) stays the server's.

What is special in the other countries:

- **United Kingdom and Ireland**: `141` before a number hides the caller's number for that call, as
  `#31#` does, also before 999. The British six-digit directory numbers (118xxx) are no numbers here:
  their digits also start Reading's numbers (0118), so the plan could not refuse them.
- **Ireland**: 15XX premium numbers cannot be dialled in any form, and no refused range turns that off,
  because the same digits start Dublin's numbers (01 5xx xxxx). 1800 numbers are dialled whole, without a 0.
- **Spain**: `067` before a number hides the caller's number. The emergency numbers begin with a 0 of
  their own, so 061 behind an outside-line 0 (`0061`) is an emergency call too.
- **Belgium**: numbers in the hundreds from 100 to 110 are emergency numbers, so no extension can have
  them; the four-digit directory numbers (12xx, 13xx, 14xx) are no numbers here.
- **Poland**: 984 to 987 and 991 to 999 are emergency numbers, gas, power, heating and water included.
- **Netherlands**: the hiding code `*31*` of some landlines is not read, because `*31` is a dial code of
  NeoPBX; use `#31#`. The refused range 0900 also holds the police's number for no
  emergency, 0900-8844, which a new Dutch server always allows: 2 cents a minute on top of the
  usual price of a call.
- **Liechtenstein**: 0 and a Swiss number without its own 0 reaches Switzerland (`044 251 66 66`), as on
  a line there. Swiss 0900, 0901 and 0906 numbers are refused on a new server like the country's own.
- **United States**: `011` is the international prefix, and a number of ten digits goes out with or
  without the 1. 911 and 988 are also read after a 9 (`9911`). 988 takes the emergency route, because
  every call to it must be transmitted, and its number is hidden like a help line's. A new server
  refuses 900 numbers, 976 numbers in every area code but the toll-free ones (`+1xxx976`), 411 and the
  area codes of the other countries of the North American plan except Canada, whose calls cost an
  international price.

### A site in another country

A remote site ([Remote sites](sbc.md)) can have its own country, such as Austria on a German
server. The country belongs to the site's department: every site of that department has it, and
setting it on one site sets it on all of them. Read this before you set one:

- Where the phone is decides. A phone at the site, whoever is signed in at it (a hot desk, an
  extension moved to another department), and the phones of the department's people that belong
  to no site (desk phones elsewhere, the phone app, the web caller) take the country's emergency
  numbers in all their forms (`133`, `+43 133`, `0043 133`, behind an outside line) and play its
  tones. The server's own emergency numbers stay emergency numbers for them too.
- That holds for every site, also one without a country of its own: a phone at a site dials as
  that site does, whoever is signed in at it. A Vienna extension or a Vienna person at a hot desk
  in the Berlin head office gets Berlin's emergency numbers, the line of Berlin's department (the
  server's when the site has no department) and a caller ID of Berlin. Only a phone at no site
  follows its extension's department.
- The phone app and the web caller are at no site: a Vienna person using them from the Berlin
  head office still dials as Vienna does, so 112 goes out over the Austrian line first with the
  Vienna caller ID and reaches the Austrian emergency service. Tell people who work away from
  their site to use a desk phone there for emergency calls.
- The department needs an emergency line of its own, one that reaches the emergency services of
  that country: these phones' emergency calls go out over it first. Without such a line the
  country is refused (`site_country_department`).
- If that line is down, off or not signed in, the calls go on over the server's line and every
  other line, as every emergency call does. Over a line of the server's country only the numbers
  both countries share reach an emergency service, there: from an Austrian site on a German
  server, 112 still reaches a German emergency service, which can pass the call on; 133, 144 and
  122 reach nobody. Admin Home then shows the critical item `site_emergency_line` and the
  Emergency calls page says it on the site's line, naming the numbers that reach nobody.
- The server's own numbers dialled there go out over the department's line as they are: 110 from
  an Austrian site leaves over the Austrian line as 110 and reaches nobody there. Dial the
  country's own numbers there.
- In multi-company mode a help line dialled at a hot desk of another company's site stays on the lines of
  the caller's own company in the site's country: the line of its emergency calls there, then its
  other lines whose main number is of that country. Without one there is no route. Emergency calls
  take the site's line as everywhere.
- The country's help lines count as help lines for these phones, as the server's do: the number is
  kept nowhere, the call is never recorded and nobody can listen in. Such a call goes out as a
  number of that country over the department's line, the one its emergency calls take, because
  only a line in that country reaches its short codes: 3919 from a French site on a German server
  leaves the French line as 3919, never as a Berlin number. No outbound rule rewrites it and no
  bridge takes it; barring and the block lists still apply. A number that is a help line in both
  countries (116 006) goes to the site's country. If that line is off or has outgoing calls off,
  the call has no route and is refused, still without its number.
- The server's area code and outbound rules still apply there, so digits the server reads as one
  of its own numbers reach that number: a national or local number of the server's country, or
  one of its short service numbers. A long help line number of the site's country can be such a
  number: 05 61 77 74 47, a French poison centre, is a Kassel number on a German server, and
  Luxembourg's 2060 1060 a Berlin number. Dial such a help line in international form there
  (+33 5 61 77 74 47, 0033 561 777447): in that form it always leaves over the site's line. The
  number is kept nowhere either way.
- The caller ID of these phones' emergency calls is the device's own emergency number, else its
  extension's when that extension belongs to the department, else the department's, else each
  line's own number; never the server's. Give the department an emergency number at the site's
  address. The department's line gets it as its country writes numbers, for a provider that wants
  the national form: 01 03125900 for a Vienna number on the Austrian line, 0043 1 03125900 on the
  server's German one. At a site in the server's country it is the device's own, else the extension's when
  the extension belongs to the site's department (at a site of no department: to a department
  with no line or country of its own), else the site department's, else the server's.
- With the server down the failsafe reads the emergency numbers of every country in use for every
  phone, the phone's own country first: when digits read as emergency numbers of two countries
  (9117 with an outside line 9 and a line that takes two digits off: 117 in Switzerland, 17 in
  France), the reading in the phone's country wins, and another country's counts only when none
  fits. A phone at the head office that dials 133 then still reaches the emergency route. With
  France among the countries in use (the server's or a site's), the failsafe takes France's 3651
  off before any country's emergency number, so
  `3651110` from a German phone reaches the police while the server is down, where the engine
  would dial it as a local number.
- No internal number or dial code may be an emergency number of any country in use: the country is
  refused while one would be (`site_country_numbers_taken`, naming them), and later saves refuse
  them as they refuse the server's own emergency numbers.
- A site whose department lost its line can still be renamed, switched off and set up; its country
  is checked again only when it or the department changes.
- A site moved into another department takes the country of that department's sites; the sheet
  says so before the save and names the emergency numbers its phones gain or lose. A move that
  names another country is refused (`site_country_move`): change the department's country in a
  save of its own first. A site moved into a department without sites keeps its country. Changing
  the country of a site changes it for every site of its department; the sheet names the sites
  and the emergency numbers their phones will no longer have before the save, and the audit log
  has an entry for each site with those numbers.
- The country comes from the department's sites: when its last site is deleted, the department's
  phone apps and phones at no site go back to the server's emergency numbers. The department keeps
  its line, so their emergency calls still try it first.
- Phones pick up the tones the next time they fetch their configuration.

A new country is refused with `country_numbers_taken` (409) while an internal number (an
extension, a ring group, a queue, anything in the number space) is one of its emergency numbers:
the engine sends an emergency number to the emergency services before it looks for an extension,
so a colleague at 144 would become a call for an ambulance. Give those numbers others first. It is
refused with `country_feature_codes` (409) when a saved dial code would clash with the new
country's emergency numbers ([forwarding.md](forwarding.md#dial-codes)), and with
`country_bridge_prefixes` (409), naming the bridges, when a bridge's prefix would no longer fit the
new country ([bridges.md](bridges.md)): from Germany to Italy a bridge at 3 would take every mobile
number. A clash the server already holds does not block the change.
Asterisk takes the new country at once; phones take its tones at their next fetch of their file.

## Command line and audit

| Route | Command | Audit entry |
|---|---|---|
| `GET /api/destinations` | `neopbx call-rules destinations` | none |
| `POST /api/dids/range` | `neopbx dids create-range` | `did.range_created` |
| `POST /api/dids/import` | `neopbx dids import` | `did.created` with `import`, one per number |
| `PUT /api/outbound-rules/order` | `neopbx call-rules order-outbound` | `outbound_rule.reordered` |
| `POST /api/trunks/{id}/register` | `neopbx trunks register` | `trunk.registration_sent` |
| `POST /api/trunks/{id}/test` | `neopbx trunks test` | `trunk.connection_tested` |
| `GET /api/trunks/states` | `neopbx trunks states` | none |
| `GET /api/trunks/{id}/history` | `neopbx trunks history` | none |
| `GET /api/calling/countries` | `neopbx emergency countries` | none |

## Tests

```sh
cd neopbx-server
go test ./lines/
go test -run 'TestDIDRange|TestDestinations|TestOutboundRulesTakeANewOrder|TestRuleOrder|TestTrunkRegister|TestCountries|TestLineRoutes' ./console/
cd ../web-ui
npx vitest run tests/unit/calling tests/unit/lines
npx playwright test e2e/calling e2e/lines   # against a seeded stack, docs/test-stack.md
```

`TestRealAsteriskSendsARegisterAgain` (`pbx/register_asterisk_test.go`, build tag `asterisk`) runs
with the Asterisk tests and checks that Asterisk sends a REGISTER again. The browser tests
use the seed step `calling-pages` (a backup trunk that is on, the rule Mobile numbers, a block of
hidden callers for Sales) and put back what they change.
