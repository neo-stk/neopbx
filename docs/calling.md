# Core calling

This page describes how NeoPBX knows extensions, devices, trunks and numbers, how the call engine
routes calls between them and the outside world, and how a later feature plugs into it. It is the
contract the console pages, the web caller, the apps and every later feature build on.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/numbering` | The country data: number plans as JSON files in `numbering/countries/` |
| `neopbx-server/calling` | The tables in the store, the engine's directory and routing data, the journal, the `pbx.Part` |
| `neopbx-server/engine` | `Decide`, the routing types, the destination registry, inbound, outbound and emergency calls |
| `neopbx-server/providers` | Provider templates, their conversion to `astconf.Trunk` and the engine's `Profile` |
| `neopbx-server/console/routes/calling` | The API |

## The model

```
            numbers (the number space: every internal number, kind and owner)
                 |
   department ---+--- extension (number, account?, outbound caller ID, barring)
       |                  |
       |                  +--- device, device, ...   (each a PJSIP endpoint dev-<id>, own password)
       |
       +--- DID (E.164, on a trunk) ---> destination {kind, id}
       |       |
       |       +--- inbound rules (caller pattern ---> destination; schedule later)
       |
       +--- outbound rules of the department, emergency trunk and caller ID of its own
       |
   trunk (of the server, from a template or generic) <--- trunk_departments (who may use it, limit)
       |
   outbound rules of the server, blocked numbers, refused ranges, the server's emergency route
```

### One number space

Every internal number someone can dial is a row of `numbers` with its kind and the id of what owns
it. Extensions take their numbers through `calling.Reserve`, and ring groups, queues, IVR menus,
parking and conference rooms will too, so two things can never share a number. An internal number
has 2 to 8 digits, does not start with 0 and is no emergency number of the server's country (no
other form of one, see below, has that shape). In multi-company mode (decision P14) it lies in its
department's range.

`GET /api/numbers` lists what is taken, `GET /api/numbers/free` suggests free numbers (in the
department's range, else 100 to 999), `GET /api/numbers/{number}` says who owns one.

### Extensions and devices

- A person (account) has at most one extension. An extension belongs to one department and
  optionally to one account, who must be a member of that department or hold a system role.
- An extension has any number of devices. A device is one PJSIP endpoint `dev-<id>` (decision P8)
  of a kind: `desk_phone`, `web`, `app`, `adapter` or `sip`. Web and app devices may use the
  WebSocket transport.
- The server makes every device's SIP password: 40 hex digits (160 random bits). It is sealed with
  a key made from the server secret (`calling.SealPurpose`), because the configuration writer and
  provisioning need the plain value. The API shows it on creation, after `POST
  /api/devices/{id}/password` or `POST /api/devices/passwords` made a new one, and on `POST
  /api/devices/{id}/password/reveal`.
  A browser session needs a step-up for all three, since each hands out a working SIP login; an
  API token with `device.edit` does not (the pattern of decision P26, #372). Lists, logs and audit
  details never hold it.
- The web caller works with short-lived credentials: the password it is issued stops working at
  `devices.credential_expires_at`, 12 hours (`calling.CredentialTTL`) later. A password an admin
  makes (a new device, `POST /api/devices/{id}/password`) has no end, also on a web or app device,
  until the apps can renew theirs (decision P42); a new password from an admin empties
  `credential_expires_at`. `Store.IssueWebCredential` gives the device of one client of an
  account (a browser, a desktop app, a phone app, found by its `client_id`) its credentials and
  makes the device (named from the client, transport `ws`) when it has none, up to a limit per
  person ([own-devices.md](own-devices.md)); it hands out the current password again while more than 6 hours are left
  (`calling.ReuseAbove`), else makes a new one and returns once Asterisk has it
  (`Store.SetApply`, the link's `Apply`). `Store.WebDevice` is the web caller socket's check: a web
  device of the account's own extension, on, with credentials that have not run out. The job
  "device credentials" gives every web and app device whose issued credentials ran out a new random
  password nobody receives, empties its `credential_expires_at` and writes the audit entry
  `device.credentials_expired`. These are the store's side of the web caller's `sipws.Devices`;
  the errors `ErrNoExtension`, `ErrNotYourWebDevice`, `ErrWebDeviceDisabled` and
  `ErrCredentialExpired` map one to one onto its errors.
- In the engine an extension is `engine.Extension` (its id, `Number`, name, department, caller
  IDs, barring, ring time); a device is `engine.Device` with its `ExtensionID`. The journal's
  parties, legs and segments name the extension with `ExtensionID` (`extension_id` in the store
  and the API).
- `outbound_calls` bars outside calls: `all`, `national` (only numbers of the server's country) or
  `internal`. Emergency calls are never barred.
- `forwarded_caller` says what a call it forwards outside shows ([below](#what-a-forwarded-call-shows)).
- `show_number` says whether its outside calls show its number (#1873): `department` (the
  default) takes the department's `hide_number`, `always` and `never` decide for the extension.
  The directory resolves it into `engine.Extension.HideNumber`. It covers the calls the person
  places themselves: from their phone, the apps, the dial pad, their own click to call (also
  through a paired token, `CallRequest.Personal`), and a call back from their own voicemail menu;
  `engine.DecideOwn` hides the number on such a call that goes out on a trunk unless `*31#` shows
  it for that call. The setting is decided before the line is chosen, so a line that cannot hide
  a number is skipped for it as for `#31#` (P161a (3)). What the phone system places for them
  shows the number as before (`engine.Decide`): a forward, Send elsewhere, a transfer's new leg,
  a queue callback, a call flow's call, a phone participant a meeting adds (P161a (4)), a call
  someone else or an integration places through the console or API for their extension, and a
  fax, which has its own sender number that the setting must not touch (P161 (1)). Calls inside
  the phone system always show it, and an emergency call always carries it, whatever is set and
  dialled. In the console it is Show the number on outside calls on the extension and Hide the
  number on outside calls on the department. While hiding is on, both sheets name the lines a
  hidden call never uses because their provider cannot hide a number, among the lines the
  extension or department may use (`lines_that_cannot_hide` on `GET /api/extensions/{id}`
  and `GET /api/departments/{id}`, the lines the extension's or the department's outbound rules
  use; P161a (5)).

### Destinations

Where a call goes is a typed reference `{kind, id}`: `calling.Destination` in the store and the
API, `engine.Ref` in the engine. Phase 1 has the kind `extension`; an extension rings by its status
and forwarding rules, and forwards add the kinds `external_number` and `my_mobile`
([forwarding.md](forwarding.md)). DIDs, inbound rules and a
trunk's default destination point at destinations; forwarding, ring groups, queues and every
later feature do the same.

The store knows each kind through `calling.RegisterDestinationKind`: its name and a function that
returns the department of a record of that kind, or `ErrDestinationInvalid` when there is none.
Every check of a destination (it exists, and in multi-company mode it lies in the department of
what points at it) goes through it.

Every table that holds a destination registers its two columns with
`calling.RegisterDestinationColumns` and says what happens when the destination goes:
`ReleaseClear` empties the reference (DIDs, a trunk's default destination), `ReleaseDelete` deletes
the row (inbound rules), `ReleaseRefuse` refuses the delete with `destination_in_use`. A setting
that holds a record's id (the inbound fallback extension) registers with
`calling.RegisterDestinationSetting`. The delete of any destination calls
`calling.ReleaseDestination` in its transaction, which does all of that and counts what it changed
for the audit entry. `TestEveryDestinationColumnIsRegistered` fails for a column pair named
`*destination_kind` and `*destination_id` that nobody registered.

The engine resolves a reference through one registry, `engine.Destinations`, with a `Resolver`
per kind:

```go
dests := engine.NewDestinations(30 * time.Second) // knows "extension"
dests.Register("queue", engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	q, err := queues.Get(ref.ID)
	if err != nil {
		return nil, err
	}
	return newQueueApp(q), nil
}))
```

### Companies at call time

In multi-company mode (decision P14) no call crosses from one company to another. The store
refuses a reference to another department's record when it is saved; the engine holds the same
rule when the call is made, for references saved before the mode was switched on and for records
that moved to another department since (#365, #368, #493).

The rule is one function, `engine.Routing.Reaches(from, to)`, and `Call.MayReach(to)` asks it with
the call's department: the calling extension's, or for a call from outside the department of the
DID it came in on. A call without a department (a trunk's default destination, which only a system
role sets) reaches every destination. The directory gives it the department of every record a call
can reach (`Routing.Departments`): every record of each kind registered with
`calling.RegisterDestinationKind` (its `Departments` lister) and the owner of every internal
number. A kind no lister names, such as an outside number, is not checked here; calls to the
outside world meet the trunks' assignments instead.

It is asked on every internal call path:

- `engine.Decide`: an internal number of another company is `unknown_number`, also with the
  intercom code in front of it;
- the dial code that leaves a message (`*4`): a box of another company is `unknown_number`;
- a directed pickup (`*20*301`): at an extension of another company it ends as at an unknown number,
  unless the caller holds `call.control` there;
- `Destinations.Application`, through which DIDs, inbound rules, forwards, menu keys, queue and
  ring group overflows and every later destination resolve: `ErrUnreachable`;
- `Call.Forward`: the forward is refused with the segment result `refused` when the target lies
  in another company than the call or than the record that forwards (`Call.MayReachVia`);
- ring groups, paging groups and queues leave out members and agents of another company, and a
  paging group or intercom scope "everyone" means everyone of the company;
- a queue (maximum wait, full, no agents), a menu (its keys, timeouts, office hours, direct
  dialling and language keys), a route point (its fallback), a ring group (its no-answer
  destination), a voicemail box (its operator key) and a park slot (its return) send a call on
  only to a destination of their own company, also a call without a company of its own, such as
  one a call flow handed over or one from the server's default destination (`Call.SendToFrom`,
  `Call.MayReachFrom`). A destination in another company gives the call up: a queue's caller as
  without a destination, a menu's, route point's or ring group's as one that does not resolve,
  and a caller the menu or route point answered hears why first (`Call.GiveUp`). The voicemail
  greeting goes on without its operator, and a parked call rings the person who parked it
  instead.
- a route point's Route action and taking a call as a fax need no rule of their own here: the
  console checks a route point's target against the route point's department when the request
  comes in, and a call is only ever taken as a fax into the person's own fax box.
- a fax sent to the internal number of another company's fax box is refused
  (`fax_recipient_invalid`).

A record that the company it leaves still uses does not move to another department in
multi-company mode (`used_by_another_company`, 409, #384). `calling.Move`, which every kind with an
internal number calls when its number or department changes, runs `calling.CheckMove`: every
registered pair of destination columns with a `Department` expression (the department of the row
that points), and every `calling.RegisterMoveCheck` (the keys of IVR menus). Office hours check the
DIDs, inbound rules and IVR menus that follow them in `schedules.Store.Update`.

### Trunks

- Trunks belong to the server, not to a department. `trunk_departments` says which departments
  may use a trunk and with how many calls at once. In single-company mode a trunk without any
  assignment is open to every department; in multi-company mode only the listed departments may
  use it. This one rule (`calling.TrunkOpenTo`) decides everywhere: the engine's routing, the
  trunks a department role lists and reads, and the trunks a department's DIDs, outbound rules
  and emergency route may name.
- The provider login (a template's inputs, the user names of generic settings) is answered only to
  accounts with `trunk.edit` from a system role. A department role reads the trunk with those
  fields empty.
- A trunk is made from a provider template (`template_id`, `variant`, `transport`, the inputs the
  template's fields name) or by hand as `generic` (`settings`). Its password is sealed like a
  device's and never answered (`has_password`).
- A generic trunk's `settings` hold what a provider without a template needs: the registrar or
  peer (`mode`, `host`, `port`), an `outbound_proxy` (and `outbound_proxy_port`) for a registrar
  that is a SIP domain reached through a proxy, the login (`username`, `auth_username`,
  `from_user`, `from_domain`), how the caller's number goes out (`caller_id_mode`: `from`, `pai`
  or `ppi`; `number_format`), and where the dialled number arrives (`inbound_source`:
  `request_uri`, `to`, or `header` with `inbound_header`, such as `P-Called-Party-ID`).
  [provider-templates.md](provider-templates.md) has the checklist for finding these values.
- `calling.TrunkConfig` turns a trunk into Asterisk's trunk (`astconf.Trunk`) and the provider
  profile the engine follows (`providers.Profile`): which header carries the caller's number
  (From, P-Asserted-Identity or P-Preferred-Identity) and in which format, how dialled numbers go
  out, where the called number arrives inbound (Request-URI, To, or a header such as
  P-Called-Party-ID) and the provider's own call limit.
- `foreign_numbers` says that the provider lets calls show numbers that are not the line's
  ([below](#what-a-forwarded-call-shows)). Off unless the template says every line has it.
- `call_limit` limits the calls on the trunk, inbound and outbound together; a department's
  `call_limit` limits that department's calls on it. They count channels: every leg on the trunk
  counts, from when the engine takes it in or dials it until it is gone. A call that came in on
  the trunk and was transferred or forwarded to an outside number through it counts twice; one
  that went out on another trunk counts once on each. A dialled leg counts for the department of
  the call it belongs to, an inbound one for its DID's department. A transfer to a ringing outside
  consultation call is refused before the ringing call ends when no trunk would take the first call
  without it (#1237), so the person keeps both calls.
- `GET /api/trunks/{id}/status` answers whether the registration holds (from Asterisk's
  `pjsip show registrations` over the control socket), whether Asterisk reaches the provider, how
  many legs are up on it (`calls_up`, counted as above) and why the trunk last could not take a
  call. Reachability is null (unknown) for a trunk whose contacts Asterisk does not qualify
  (`NonQual` in `pjsip show contacts`), so a registered trunk without OPTIONS never shows as
  unreachable (#428). The live state over the events socket says the same (#510).

### What a forwarded call shows

A call that goes on to a mobile or another outside number shows our number, or the caller's where three
things come together (#3188):

- `forwarded_caller` of `GET` and `PATCH /api/calling/settings` is the server's choice: `own` (the
  default) or `caller`. An extension's `forwarded_caller` (`server`, `own`, `caller`) goes before it for
  the calls that extension forwards; its person sets it on the forwarding page.
- The line's `foreign_numbers` is on, because its provider lets calls show numbers that are not the
  line's (often called CLIP no screening). Without it providers refuse such a call or put the main number
  in, so our number goes out. `GET /api/extensions/{id}` and `.../forwarding` name the
  lines without it as `lines_with_own_number` while the caller's number is chosen, there or on the server,
  and the forwarding page shows them. A line that sends its sign-in name as the user in From cannot have it
  (`foreign_numbers_fixed_from`), unless its template says `display`.
- The provider of the incoming call named the caller, with a subscriber's number
  (`numbering.SubscriberNumber`: no emergency, short, 116 or premium number). A caller who hides their number, a help line, a
  number somebody dialled or a call flow set, a colleague's call and one that came over a bridge show our
  number as before.

After a blind transfer the mobile shows the caller too: they are still on the line, and the provider named
them. After an attended transfer our number goes out. An outbound rule that fixes the number its calls show
(`shown`) gives way to the caller's number on a forwarded call.

`engine.Call.ShowCaller` decides it in one place for every forward to an outside number: a person's call
forwards, status rules and exceptions, the mobile that rings along, the one a queue rings, and a number or
rule that points outside.

From then carries the caller's number, written as the line writes caller IDs, and our own number goes in
the header the provider reads (P-Asserted-Identity or P-Preferred-Identity), with Diversion where the
provider's template names it. Asterisk writes From and P-Asserted-Identity from one number, so a line with
that header gets a second endpoint without `send_pai`, `fwd-<id>` (`fwd-<id>-2` for the second server), and
the engine adds the header.

easybell takes only the line's own SIP user in From. The customer chooses in the customer portal where it
reads the number shown: From's display name (the default there), P-Preferred-Identity or
P-Asserted-Identity. On a line whose template says `foreign_numbers.display`, From therefore keeps the
line's user (its `from_user`, else its user name) and the caller's number goes in all three. These calls
take `fwd-<id>` too, without `from_user`, because Asterisk drops the display name with it.

The call log keeps the number shown as `caller_id_presented`. A line without a
number of its own to name there goes out as before.

When the provider refuses the caller's number before anything rings, the same line is dialled once more
with our number, once for each line and target, within the ring time of the first try, so the person stays
reachable (`engine.Call.DialOwnNumber`). A busy or declined phone, nobody there, an unknown
number, a refused sign-in and a codec mismatch are no such refusal. The call's trace then says that the line
refused the caller's number: its switch is wrong. Where Asterisk does not have the second endpoint yet, the
call goes out with our number too, and the trace says nothing, because that is not the provider's answer.

Emergency calls never show another number than their own caller ID, whatever these settings say.

### Numbers of the outside world

Every number of the outside world is stored and compared in E.164 (`+493023125000`). Everything
country-specific is data in `numbering/countries/<country>.json`:

- the country code, the international prefix (`00`; `011` in the United States) and the national prefix
  (`0`; `1` in the United States, where it may be left out, `national_prefix_optional`; none in Italy,
  Luxembourg and five more, where the national number is dialled whole, a leading 0 included);
- the emergency numbers (Germany's 110 and 112, the lists of the other countries in
  [trunks-and-call-rules.md](trunks-and-call-rules.md)), the article behind each (`basis`) and the
  prefixes people dial before them out of habit (`0`, so `0112` is an emergency call and goes out
  as `112`; this settles #36);
- the prefixes that hide the caller's number for one call (`#31#`; France also `3651`, the United
  Kingdom and Ireland `141`, Spain `067`; an internal number that begins with such digits wins). In every country `#31#` hides the number
  and `*31#` shows it for one call (3GPP TS 22.030), also for an extension that hides its number
  (`show_number`); `*31#` does not override an API call that asks to hide it. Other countries'
  codes (`*67`, `*82`) are no codes here: Paste in the web caller and the phone app turns `*67`
  into `#31#` and drops `*82`. A desk phone that dials as
  soon as `#` is pressed sends `*31` when someone types `*31#030...`, which is the Away code, and
  `#31` for `#31#...`: showing or hiding the number by prefix needs a phone that does not dial on
  `#`. Every desk phone that dials on `#` cuts `#31#` and `*31#` short this way, and Yealink and
  Grandstream phones do out of the box; provisioning leaves a phone's dial key as it is. From
  such a phone, hide or show the number for one call from the web caller or the phone app, which
  send the whole string, as click to call does. A plain emergency number has no `#` and is not
  affected; a hiding or showing prefix before one (`#31#112`) is, on such a phone, as on any
  phone system;
- starts of national numbers nobody can dial from a public line (`not_public_prefixes`:
  Luxembourg's 0), and numbers of one length that are never dialled (`not_dialled`: Ireland's 15XX
  premium numbers, whose digits also start Dublin's shorter ones);
- short ways into a neighbour country (`neighbour_prefixes`: Liechtenstein's 0 for Switzerland);
- the mobile ranges, and the ranges refused by default: premium rate (0900), mass traffic (0137),
  directory enquiry (0118), innovative services (012), and two international networks;
- classes of special ranges (`classes`: shared-cost 0180, personal 0700, freephone 0800, national
  032), which rules can treat as data (#411).

An emergency number is an emergency call in every form a phone, an app, a link or a redial can
carry it, and goes out as the bare number. `numbering.Plan.EmergencyForms` derives the forms from
the plan alone, so a new country's file brings them with it. For Germany's 112:

- `112`, and with the national or an outside-line 0: `0112`;
- in international form, also with the national 0 kept by mistake: `+49112`, `+490112`,
  `0049112`, `00490112`;
- after a plus or `00` alone: `+112`, `00112` (no number of any country is that short);
- the national and the `00` forms after an outside-line 0: `00112`, `00049112`, `000490112`;
- each of these after the codes that hide or show the caller's number for one call, any number
  of them: `#31#112`, `*31#+49112`, `#31#*31#112` (an emergency call always shows it, and a code
  too many must not stop it; an ordinary number takes one code only);
- each written with spaces, also no-break spaces, tabs, hyphens, dots, slashes or brackets, as a
  `tel:` link or a contact carries them (`+49 (0) 112`, `0049-112`);
- each with something after it that ends the number (below): `112,1`, `112;user=phone`,
  `112p4`, `112 ext 5`, `112#`, `112##`.

A dialled number ends at the first comma, colon, x, p, w (in either case), the word `ext` or a
semicolon (`numbering.SplitDialled`, `numbering.NumberEnd`). URI parameters after a semicolon
(`112;phone-context=+49`) are dropped; Asterisk drops them itself before the engine or the
failsafe reads the number (`ignore_uri_user_options`). What follows a comma, colon, x, p, w or
`ext` are tones the engine sends to an outside number once it answers, two seconds for each of
these pauses: `+49 30 23125000,,5` and `+49 30 23125000p5` dial the number, wait after the answer
and send 5. A w, which on a phone waits for a key press, is a pause too: nobody is there to press
it. Tones may hold 0 to 9, A to D, `*` and `#`; anything else makes the number
unknown. An emergency call and a call that stays inside NeoPBX never send tones. A `#` after the
last digit is the send key of a phone and is dropped, also a run of them, since an app, a
softphone or a phone that does not send on `#` passes every `#` on (`112#`, `112##`, `#31#112##`);
a dial code is matched with it first, then without it (`*30#`).

Before an emergency number the server also takes off North America's `*67`, on every server, and
drops the dashes and spaces text carries between the digits (en and em dash, hyphen and
non-breaking hyphen, minus sign, soft hyphen, the narrow and wide spaces): `*67112`,
`#31#*67 110`, `1–1–2` and `−112` are emergency calls, as the phone app reads them (#1916). The
failsafe takes each such character off as the whole character it is. A plan can name such a code of its
own (`emergency.codes`): some landlines in the Netherlands hide the number with `*31*`, so on a Dutch
server `*31*112` is an emergency call, while `*31` stays the Away code and `#31#` the code for ordinary
numbers (#2687). `*82` stays no such code: it
is NeoPBX's barge code. An ordinary number other than a help line takes none of these. Help lines
read the same way, so `116117` with an en space after it is the help line, where it went out as a
local number before.

Some international forms also read as an outside-line 0 followed by a number of the country
(`0049112` as 0 + `049112`, `0033 0 116117` as 0 + `03 30 11 61 17`). The emergency reading wins:
such a form is an emergency call, and that number cannot be dialled after an outside-line 0 in that
form. `numbering/testdata/emergency_outside_line.json` lists every such form with the number it
would also be; `TestEmergencyFormsAfterAnOutsideLineZeroAreReviewed` fails when a plan adds or drops
one, so a new form is checked against its regulator's list of assigned numbers before it goes in.

The clients take every one of these forms and send it to the server as dialled: the web caller,
the phone and desktop apps, the browser extension and `neopbx calls make` keep a plus right after
`#31#`, `*31#` or a plan's anonymous prefix (`3651 +33 17`). Each of their tests reads every form
from `numbering/testdata/emergency_forms.json`, which the server's own code writes
(`NEOPBX_UPDATE_FORMS=1 go test ./numbering`; `TestEmergencyFormsFileIsCurrent` fails while it is
stale), and fails when one is refused. The phone and desktop apps, the browser extension and the web caller also
read every dialled string of `numbering/testdata/emergency_readings.json` (written the same way,
`TestEmergencyReadingsFileIsCurrent`): each country's forms with a run of `#`, tones, URI
parameters, a phone's pause and wait, an extension and separators after them, any number of
codes before them, and strings that only look like one (`11##2`, `##112`, `112a`), each with the
number the server sends or none. They read each string as
the server does, so a phone that hands `112##` to its own dialer and a server that places it agree.
Every signed-in person reads the server's
country, its emergency numbers and these forms at `GET /api/emergency/numbers` (`neopbx emergency
numbers`): the apps decide by them which calls go out with the microphone off and which links say
they may be an emergency number, and keep them for when the server cannot be reached. The routes,
lines and caller IDs behind the numbers stay behind route.view (`GET /api/emergency`). Whether one
dialled string is an emergency call for the signed-in person at one of their devices, with their
department's outside lines and the country of the device's site, says `POST /api/emergency/check`
(`neopbx emergency check --number 9112`), at most 60 times a minute per person; the web caller asks
it before a call without a microphone.

An outbound rule that takes digits off the front of what people dial (an outside-line 9) makes
each of these forms after those digits an emergency number too. The engine reads the rules that
apply to the caller: a rule without a department for everyone, a department's rule for that
department's callers. With a rule that takes a 9 off, `9112`, `90112`, `9+49112` and `#31#9112`
are emergency calls to 112, whatever the rule's extensions or lengths and whatever it would put
before the rest (an area code, a carrier code). A rule that takes off more digits than its prefix
names reads every digit there: with a rule that takes two digits off, `12112` is 112. The
emergency reading comes before every rule, block and barring, so no rule turns such a number into
an ordinary call (`numbering.Plan.EmergencyVia`, `engine.OutsideLines`).

The engine and the failsafe read the outside lines the same way: the lines first, in the rules'
order, the first whose rest is a form wins, and for each line the rest alone before the rest after
what the rule puts in front; after a line codes that hide or show the number may come off, but no
second line. When no line reads the string, a code comes off and the rest is read again, lines
and all, any number of times. So `#31#*31#9112` and `9#31#*31#112` are 112, `99112` with only a
rule for 9 is none, and a rule whose prefix runs into a code (a rule for 365 and France's 3651)
loses nothing: `365112` is 112. With a rule that takes two digits
off before a rule that takes a 9 off, France's `9115` is 15; the other way round it is 115. At
each step a form comes before the lines: with a rule that takes five digits off, France's
`#31#3651115` is 115, since `3651115` is a form, and not the 15 the rule would leave. Since
the failsafe also reads other companies' lines, a string both read can reach another emergency
service through the failsafe than through the engine (France: another company's line that takes
two digits off before Alice's company's 9 makes her `9115` the 15 in the failsafe and the 115 in
the engine); both are emergency calls.

The failsafe holds the plain forms once in `neopbx-failsafe-devices` and the outside lines as one
step each in `neopbx-failsafe-lines`: a step takes the line off and tries the rest as a form; a
rest that is no form comes back and goes on with the next step, after any codes it starts with
come off; after the last step a code comes off the whole string and it is read again. A form goes
out as the number itself, never as dialled: Asterisk skips a hyphen while it matches (`11-2` is
the extension 112). So the dialplan grows with the number of different outside lines, never with
the forms. With the server down nothing knows a
caller's company or site, so the failsafe reads the outside lines of every company and the
emergency numbers of every country in use (the server's and each site's own, see
[A site in another country](trunks-and-call-rules.md#a-site-in-another-country)) for every caller: it
reads everything the engine reads, and may read more. A server takes at most 32 different outside
lines, a line being a prefix, the digits a rule takes off and what it puts in front: the failsafe
writes one per line, so the cap is what it writes. A rule that would add another is refused with
`outside_lines_full`. When a module does not reload, the server applies again, after 2, 4, 8, 16
and 32 seconds and then every minute, until it does: a reload is never left owed. While Asterisk
refuses it, it runs the configuration before, and Admin Home shows the critical item
`phone_config_not_loaded`.

No internal number may read as an emergency number of any country in use, through the outside
lines of every company, as the failsafe reads them. An extension, group, queue or any other internal number is refused
with `number_emergency`; a dial code with `feature_code_invalid`. A rule that would make existing
internal numbers or dial codes read as emergency numbers is refused with `rule_numbers_emergency`,
naming them; in multi-company mode a company's rule names only the company's own numbers, and one
that would only make another company's number read as one is refused with
`rule_server_numbers_emergency`, naming none. A change of country is refused with
`country_numbers_taken`, naming the numbers. These saves and the save of an internal number wait
for each other (a PostgreSQL transaction lock), so two of them cannot pass their checks at the same
moment. The list of free numbers and the number space leave such numbers out. A server that
already holds one (saved before the check) starts as usual and the emergency number wins:
`GET /api/emergency` lists it in `number_clashes`, the Emergency calls page names the clashing
numbers in one line, Admin Home shows the attention item `number_emergency` with up to three of
them, and `neopbx pbx status` (`GET /api/pbx/status`, `emergency_clashes`) lists every one, with
the dial codes. The item that has such a number stays editable; only a new number that clashes is
refused.

Only these whole forms match, and a number with any other character is no emergency number
(`112a`, `11x2`, which ends after `11`). `1120`, `112112`, `+491120`, `+4930112`, `049112` (which reads as a national
number) and other countries' emergency numbers (`+43112`) are ordinary numbers. So is E.164
without its plus, `49112`: with an area code that is a local number, and NeoPBX reads no other
number that way. Emergency numbers come before everything else: the engine checks them first
(`engine.Decide`), before dial codes and the pickup code, and no internal number can be one.
Through the failsafe exactly the same strings reach the emergency route (asterisk-config.md).

`numbering.Plan` turns what a person dials into E.164 (`Dialled`, with the server's area code for
local numbers), what a provider sends into E.164 (`Received`), and E.164 into the form a provider
wants (`Format`: `e164`, `e164_no_plus`, `national`, `international_00`). The server's country and
area code are calling settings (`PATCH /api/calling/settings`). The countries with a plan are listed in
[trunks-and-call-rules.md](trunks-and-call-rules.md#settings--calling); another country is a new file.
`TestNoEmergencyFormIsANumber` checks for every plan that no form of an emergency number is also a
number of the country.

The refused ranges are a table an admin changes (`/api/refused-ranges`); the country's defaults go
in once, at the first start or when the server changes to that country; a range an admin removed does
not come back. The audit log names what was added: `refused_range.created` with `country` and
`prefixes` at a start, `refused_ranges_added` in `calling.settings_updated` for a change of the
country, and the numbers always allowed inside them as `always_allowed` and `always_allowed_added`.

## How a call is routed

`engine.Decide` decides what a number dialled by an extension does. The engine routes every call
from a device with it, and the dry runs of the API answer with it, so both always agree. It reads
the number without its separators (spaces, hyphens, dots, slashes, brackets and the dashes and
spaces text carries), as the apps send it: ` 202` and `(202` are extension 202, and an outbound
rule for `0` takes ` 030 23125100`.

1. An anonymous prefix is taken off and the call is marked anonymous, unless the whole number is
   an internal one (France's 3651 is digits), or what follows reaches nothing while the digits are
   an outside line and a whole number: with an outside-line 0, Spain's 0 and 67x xxx xxx is that
   mobile number, and 067 before any number still hides the caller's.
2. **Emergency first.** A number of the country's emergency list, also with a dialled prefix, is an
   emergency call. It skips every rule, block, limit and barring (below).
3. An internal number goes to its destination.
4. Anything else must be a phone number (else `unknown_number`), as dialled or after a matching rule
   took its digits off: 9 and a whole national or international number is that number in every
   country (#2691). The extension's barring
   (`barred`), the block list (`blocked`) and the refused ranges (`refused`) come before any trunk.
   They look at the number that goes out, after the matching rule took and added digits, so a
   rule that strips an outside-line 0 cannot reach a refused range.
5. The first outbound rule that matches and names a trunk the caller may use wins. A rule matches
   on the number as dialled (prefix, length), the calling extension (`200-299,301`) and its
   department (a rule of a department applies only to its calls; a rule without one to all). It
   strips digits and prepends some, and names up to five trunks or bridges in order (a bridge as `b` and
   its id, [bridges.md](bridges.md#as-a-way-out));  a trunk that owns the
   extension's own caller ID goes first, so the call shows that number (#1076). Trunks the caller's
   department may not use, that are off or do not carry outbound calls are listed with the reason
   and not tried. A matching rule whose trunks are all skipped does not end the search: the next
   matching rule is tried, and when none has a usable trunk the answer is `no_route` with the
   first matching rule and the reasons of its trunks.
   A number given in E.164 (`+49...`, as the API takes it) also matches a rule in the form it is
   dialled in the server's country: nationally for its own numbers (`040...`), with the
   international prefix for the others (`0044...`). It goes out as given; strip and prepend apply
   to dialled numbers only.
6. The caller ID: what the rule says its calls show (`shows`, #346). `extension`, the default: the
   extension's outbound caller ID when it is one of the DIDs of the trunk (or its main number), else
   the trunk's main number. `main`: the trunk's main number. `number`: the number in `caller_id` on the
   trunk that has it, the main number of any other trunk of the rule. A rule never shows a number the
   trunk does not have: saving one is refused with `rule_caller_id_invalid`, and a number that left the
   trunk later gives way to the main number. A department's rule takes no other department's number,
   and in multi-company mode a server's rule shows a company's number only on that company's calls
   (`engine.Routing.CallerIDs`' rule of whose number it is). `main` and `number` win over the number a person picks
   in the web caller and over the number of a fax box, and keep the rule's order of trunks. An
   emergency call and a help line never follow the rule. The number goes out in the format the trunk's profile says. A hidden
   call goes out the way the line's provider hides a number (`engine.Trunk.HideMode`, from the
   template's CLIR, P161 (2)):
   - an anonymous From, the default: the presentation is restricted, and Asterisk sends the
     anonymous From and, with P-Asserted-Identity, `Privacy: id`. On a line that reads
     P-Preferred-Identity the engine keeps that header with the real number and adds
     `Privacy: id` itself only where the template's CLIR says the provider hides on
     `Privacy: id` (comin, sipgate; `engine.Trunk.HidesOnPrivacy`). A line whose template says
     nothing about hiding, and a line set up by hand, send the anonymous From alone: nothing we
     hold says that provider would keep the number out of sight, so it does not get it (P161a);
   - `privacy`, for a provider that does not take an anonymous From (M-net, TNG): the real number
     stays in From, and the engine adds `Privacy: id`, and the provider's identity header carries
     the number where the provider reads one (TNG reads none). This rests on the provider's
     documents, which name `Privacy: id` as its way to hide;
   - `none`, a provider with neither: the line is not used for a hidden call. The next line of the
     rule takes it, or else the next rule that matches, as for any other line that is skipped;
     the dry run lists each rule it passed with the reason for every line (`passed_rules`). When no rule has a
     line left, the call is refused (`cannot_hide`, in the call log and the dry run, and the
     phone hears that the number cannot be reached this way).

   It stays so until the call ends (#2936). All of the above is the first INVITE. The engine marks the
   leg with the channel variable `NPBX_NUMBER_HIDDEN`, and Asterisk (build level 8,
   `docker/asterisk/hidden-caller.patch`) then writes no P-Asserted-Identity into any later request or
   answer of that leg: not once the call is answered, held, resumed, or passed on to somebody else
   here. Over a bridge the other server learns no more either. Where From holds the real number
   (`privacy`), each INVITE and UPDATE and each answer to one carries `Privacy: id` like the first, also
   the ones that refresh the session (build level 9, #2958). No other channel of the call inherits the mark, so the phones here show
   as ever who is on the line.

   An emergency call is never hidden, so none of this touches it, and its leg never has the mark.

A call from a device that the engine refuses says why before it ends (#276): `Call.Refuse` sends
early media (183 with audio), plays the prompt and then ends the call with the cause the phone
shows, so the phone still sees the same failure. The prompts (`engine.Prompt*`, keys of
[prompts.md](prompts.md)):

| Refusal | Prompt | Cause |
|---|---|---|
| `no_route` | `error.call_failed` | 3 |
| `barred`, `blocked`, `refused` | `error.number_blocked` | 21 |
| `unknown_number`, also another company's number | `error.not_in_service` | 1 |
| an emergency call no trunk took | `emergency.no_route` | 34 |

`prompts.Refusals` resolves them in the call's language, then its department's, then the server's,
then English; without a sound pack the call ends at once, as before. A refusal plays at most 20
seconds and closes the journal segment `refusal` with the prompt's key.

At call time the engine tries the trunks in order (`engine.OutboundDial`):

- A trunk at its call limit, or at its department's, is skipped. A trunk whose registration
  Asterisk reports as `Rejected` or `Unregistered` is skipped (`engine.Config.TrunkDown`, which
  the server answers from the registrations it polls every 15 seconds).
- A call that fails in a way that means "try elsewhere" falls over to the next trunk: 5xx, 408, no
  answer from the provider (Q.850 causes 18, 27, 34, 38, 41, 42, 47, 102, 127, and the dial
  statuses CONGESTION and CHANUNAVAIL). A busy (486, 600) or refused (603) call does not, nor a
  number the provider does not know (404). On a trunk a connection test holds (it sends the
  trunk's sign-in again, [lines.md](lines.md#test-connection)) a call the provider rejects
  (401, 403, 407 and 603, which Asterisk gives as cause 21) falls over too
  (`engine.Config.TrunkHeld`): the provider may refuse a line that is not signed in for those
  seconds.
- A provider that sends nothing back within 4 seconds, 8 over TCP and TLS, loses the call to the next server or
  trunk that can take it ([lines.md](lines.md#a-second-server)).
- The trunk's leg is made without a caller channel, with the caller ID in `CONNECTEDLINE(...)`:
  chan_pjsip writes From and P-Asserted-Identity from the outgoing channel's connected line. A
  provider that reads P-Preferred-Identity gets it through `PJSIP_HEADER(add,...)`.

### Help lines

Calls to help lines keep their place in the call log, but the number they went to is stored and
shown nowhere (decision P86): nobody at the company, admins and system roles included, can see who
called which help line. Emergency numbers stay visible.

A country's help lines are data in its number plan (`help_lines` in
`numbering/countries/<country>.json`), each with the regulator's or the service's own document that
names it:

| Country | Help lines (also emergency numbers of the plan in **bold**) | Where the list comes from |
|---|---|---|
| Germany | 116 000, 116 006, 116 016, 116 111, 116 117, 116 123; 0800 111 0 111 and 0800 111 0 222 (TelefonSeelsorge), 0800 111 0 550 (parents' line of Nummer gegen Kummer), 0800 22 55 530 (help line on sexual abuse); the poison centres (030, 0228, 0761, 0551, 06131 and 089 each with 192 40, 0361 730 730); 0800 40 40 020 (Schwangere in Not); 08000 116 016, 0800 33 44 533, 0800 19 210 00, 0800 8888 4711, 030 20 17 91 31, 0800 470 80 90 | the Bundesnetzagentur's 116xyz assignments, the services' own pages, the BVL's list of poison centres, BAFzA, the federal family ministry's crisis lines on familienportal.de |
| Austria | **141** (doctor on call), **142** (Telefonseelsorge), **147** (children and young people), and the 116 numbers of KEM-V 2009 section 31; 01 406 43 43 (Vergiftungsinformationszentrale) | KEM-V 2009 sections 18 and 31, the BVL's list of poison centres |
| Switzerland | **142**, **143**, **145**, **147** (AEFV Art. 28a) and the 116 numbers (AEFV Art. 31b); 044 251 66 66 (Tox Info Suisse advice), 044 296 73 10 (crisis intervention centre Zurich), 0848 35 45 55 (Elternnotruf), 044 455 21 42 (victims of violence), 0800 33 66 55 (AERZTEFON) | FDV Art. 81 para. 2 forbids listing calls to both; the Canton of Zurich's emergency numbers page |
| France | **115**, **119**, **116 000**, **116 117**; 116 111, 116 006, 3114, 3919, 3133 (and 3977, which 3133 replaced on 1 March 2026), 3018, 3039, 3040, 3989, 0 800 00 56 96, 0 800 23 13 13, 09 74 75 13 13, 09 80 98 09 30 and the nine poison centres | Arcep decision 2022-2372 (its annex and art. 3), the Ministry of the Interior's national useful numbers, the poison centres' network for Lyon |
| Italy | **114**; 1522, 116 000, 116 006, 116 111, 116 117, 116 123; the ten poison centres; the addiction and doping lines 800 940789, 800 940717, 800 558822, 800 554088, 800 632000, 800 186070, 800 896970 | AGCOM delibera 8/15/CIR, Allegato A, art. 12, 13 and 14; the Istituto Superiore di Sanità's lists of poison centres and of its addiction lines |
| Luxembourg | 116 000, 116 111, 116 123; 8002 5500 (poison centre), 45 45 45 (SOS Détresse), 26 640 555, 12344, 274 965, 2478 6000, 26 432 432, 2060 1060 | ILR's register of 116 numbers (the assigned ones), the health ministry's list of other emergency numbers |
| Belgium | **102**, **103**, **104** (children), **106**, **107**, **108** (Tele-Onthaal, Télé-Accueil), **110** (missing children), **1712**, **1813** (suicide prevention); 116 000, 116 006, 116 016, 116 111, 116 117, 116 123; 1733 (doctor on duty); 070 245 245 (poison centre), 0800 32 123, 02 649 95 55, 0800 30 030, 0800 98 100 | BIPT, access to emergency services (remote assistance); royal decree of 27 April 2007, art. 59 and 60; Brussels-Capital Region, emergency numbers (1733) |
| Czechia, Denmark, Poland, Spain | the 116 numbers 000, 006, 016, 111, 117 and 123; Denmark also 1813 (medical advice) and 70 201 201 (Livslinien); Spain also 016 (violence against women), 017 (cybersecurity), 024 (suicide prevention) and 028 (violence against LGTBI people) | each country's numbering text, which keeps 116 for the EU's services of social value; the services' own pages |
| Ireland | 116 000, 116 006, 116 016, 116 111, 116 117, 116 123 | ComReg 15/136R4, Appendix 10 |
| Liechtenstein | **143**, **145**, **147**; the six 116 numbers | LGBl. 2025 Nr. 54, art. 25 and 30 |
| Netherlands | 113 and 0800-0113 (suicide prevention); the six 116 numbers | Nummerplan telefoon- en ISDN-diensten, bijlage 1 |
| United Kingdom | 111 (NHS), 116 000, 116 006, 116 111, 116 117, 116 123 (Samaritans), 0800 1111 (Childline) | NHS, where to get urgent help for mental health; GOV.UK, call charges |
| United States | **988** (Suicide and Crisis Lifeline) | 47 CFR 52.200 |

**What stays visible (decision P92):** only an emergency number that calls out help to a place:
police, fire, ambulance and rescue at sea, in the air or in the mountains, the general 112, their
accessible forms (France's 114), alert lines (France's 197) and Austria's 128 (gas leaks). A help or
counselling line is hidden whatever list a country's law puts it on: a crisis, child,
missing-children, social or medical advice line. Where the plan treats such a number as an emergency
number (the numbers in bold) it keeps the emergency route: it is never refused or held back (P84),
only hidden, never recorded and not listened in on. Each plan says per number which it is: a help
line on the emergency list has `"emergency": true` in `help_lines`, and the plan is refused when
that does not agree with its emergency numbers.

116 116 (blocking a card) is no help line. A help line counts in every form, the same forms as an
emergency number (`numbering.Plan.HelpLineForms`, the twin of `EmergencyForms`): `+41 143`,
`0033 3114`, `0800-111-0-111`, after an outside-line 0 or `#31#`. Digits that read as a help line stay
hidden also when an outbound rule that takes a digit off makes another number of them, so a call to a
number such as Antwerp's 03 211 60 00, dialled behind an outside-line 0 (0032 116000), reaches that number
and the call log says "Help line".

A help line of a site's own country, dialled from a phone there, is a help line too, and goes out
over the site department's line as a number of that country instead of through the outbound rules
([A site in another country](trunks-and-call-rules.md#a-site-in-another-country)), unless the
server reads the same digits as one of its own numbers: a long help line number that could be a
number of the server's country is dialled there in international form. Otherwise a
call to a help line is an ordinary call by every rule: barring, block lists, outbound rules and
call limits apply, and a short code goes out as it is (116 123 is no local number after the area
code, 3114 and 1522 are no numbers the plan would refuse: `Plan.Dialled` and the national dial
format keep a help line's short code bare). Short service numbers that are neither emergency
numbers nor help lines are data in the plan too (`short_numbers`: a prefix and a length): they go
out as dialled the same way, never after the area code and never refused for being short, and the
national dial format keeps them bare (`Plan.ShortNumber`). An emergency number is never one of
them. Germany: 115 and the directory enquiries 118xy and 1180xy, which a new server refuses by
default (`refused_by_default`, +49118) until an admin allows them; France: 118 XYZ and the 3BPQ
numbers; Italy: only the assigned 117, 187 and 1515, so an unassigned number such as 150 inside
the default internal number space stays an unknown extension. The engine marks the call
(`engine.Call.HelpLine`, `CallRecord.HelpLine`) when the number is dialled from a phone, the web
caller or an app, placed by click-to-call, reached by a blind transfer, a forward or a call flow,
also when an outbound rule's digits to strip or prepend make the number that goes out a help line,
and then keeps the number out of everything the call keeps: the dialled party, the trunk's leg,
the answering party, `outside_number`, the live call, the log lines. The call keeps who called, its
times, the trunk and its outcome, so counts, trunk use and the call limits stay right; help lines
are free, so no daily minutes count them.

What people see:

- The call log, a call's page, a person's own calls in the web caller and the apps, the live board
  and the switchboard say "Help line" where the number would be, with no call back. The API
  answers `help_line: true` with an empty `to_number` (`to` without a number on live calls); the
  CSV export has a `help_line` column; reports count the calls, never by number; webhooks and the
  events socket carry the same; the audit log of a call started or transferred through the API
  names `help_line: true` instead of the number. Searching the log for the number finds nothing.
- Such a call is never recorded or transcribed, whatever the recording rules say, and nobody can
  listen in, whisper or barge from the live board: the engine refuses with "That is not possible
  for this call." A call that becomes one by a transfer, or that a call to a help line joins (an
  attended transfer or a call of three), ends its recording and the calls that listened to it.
- A help line cannot be an internal number, a fax recipient or a forwarding target, since each of
  those keeps its number where the console shows it.

The store makes sure of it: a record that names a help line is written without the number and
marked, also when the engine did not mark it. A database dump or a backup holds no help line's
number from the version on that does this; calls written before keep what they had
([upgrade-notes.md](upgrade-notes.md)). What a phone or an app keeps on the device of its own dial
is the person's own; NeoPBX provisions no call list or redial list to desk phones. The trunk is
dialled with the number, which the provider needs; Asterisk keeps no call records (CDR and CEL are
off) and logs only notices, warnings and errors.

### Numbers in SIP URIs

A phone names what it calls or transfers to with a SIP URI, such as `sip:203@pbx.example`.
NeoPBX routes by the number, the URI's user part, with the rules above; it does not look at the
URI's host. Asterisk passes on only the user part, for a call (the dialled extension) as for a
transfer (Refer-To). So `sip:203@another-system.example` rings this server's 203, and
`sip:+493023125099@provider.example` goes out by the outbound rules like the number itself, with
the extension's rights.

This is a choice and not a gap: phones put this server's name, one of its addresses, a name it has
on the LAN or the To URI of an earlier call into these URIs, and the host does not tell this
server apart from another one. Another phone system is reached through a bridge and its prefix
([bridges.md](bridges.md)), an outside number through a trunk.

### Emergency calls

A number of the emergency list, dialled from any device in any state:

- skips outbound rules, block lists, refused ranges, call limits, registration checks and barring;
- takes the department's emergency trunk if it has one, else the server's, then every other trunk
  that is on, and moves on to the next one after any failure, busy and refused included. Of the
  trunks nobody chose, those that can carry the emergency caller ID come first and those that
  cannot (a trunk that sets `from_user` without `send_pai`, as the PPI templates do) last: they
  are still tried, because a call with the trunk's own number beats none (decision P42);
- in multi-company mode tries the trunks nobody chose in three groups, each ordered as above: the
  trunks the caller's company may use, the trunks no company is assigned to, and last the trunks
  of other companies (decision P71). Another company's trunk is a last resort, better than no way
  out: the emergency service may then see that trunk's number instead of the caller's company's,
  when no emergency caller ID is set, the trunk cannot carry it, or the provider replaces it. The
  Emergency calls page says so for each route that ends on such trunks. Every trunk that is on
  stays in the order, so a call has as many ways out as in single-company mode;
- tries the trunks with outgoing calls off that nobody chose after all of those, in the same
  groups and order, only when every other trunk failed (#1997). A chosen emergency trunk keeps its
  place first whatever its outgoing setting, and a server whose only trunk takes no outgoing calls
  still places the call over it;
- carries the emergency caller ID of the device, else of the extension, else of the site the
  phone is at (#1859), else of the department, else of the server, always shown. At a site with
  a country of its own the extension's counts only when the extension belongs to the site's
  department, and the server's never; a visitor from a department that calls from elsewhere
  shows the site's number before the site department's. Nothing checks that a site's number, or a
  department's, is one its line may send: both are only checked for E.164 form. A phone counts
  as at the site it is assigned to, wherever it is used, and calls with that site's caller ID,
  line and country (#2284);
- is never queued behind anything, and is journalled with `emergency: true` and the direction
  `emergency`. So is one the engine hands to the failsafe because it cannot read the store: it
  judges the number as the failsafe does (every company's outside lines, the countries of the
  server and of its departments, and every one of those countries' codes that hide or show the
  number, `numbering.EmergencyReadingOf`, which the failsafe's codes come from too). A help line is
  one as dialled or as it goes out ("9147" through an outside-line 9 is 147), and its record leaves
  out the number. Right after a start, before the server read the store once, the engine has no
  routing data to judge by: the journal then keeps the call open, as one still under way, with no
  number and no direction, and judges it within a second of the first routing data, also when
  the call has ended by then. Meanwhile no report or filter counts it under a direction, as an
  ordinary call or as an emergency call. A server that stops before it read the store leaves the
  record open, and the next start closes it as interrupted, still without a number or direction.

The same data generates the failsafe (asterisk-config.md): the server's emergency route and, for a
device whose route differs (its department's trunk first, or a caller ID of its own), a route of
its own on its endpoint. A device at a site takes the route of the site's department, the server's
for a site of no department, whoever's extension is on it. A device at a site with its own country,
or of a department whose sites have one, takes that department's route and never shows the
server's emergency caller ID: without
one of the device, of its extension when it belongs to that department, or of the department, each
trunk shows its own number. With more than one country in use each device also carries its
country (`NPBX_EMERGENCY_COUNTRY`), and the failsafe reads that country's forms first
([A site in another country](trunks-and-call-rules.md#a-site-in-another-country)). Both list the trunks in the engine's order (`engine.Routing.EmergencyOrder`), each with the caller ID in
that trunk's format (on the line of a site's own country, unless it is the server's own emergency
line, as that country writes numbers, on every other line as the server's does,
`engine.Routing.EmergencyPlan`), and the failsafe tries them in turn after any failure, as the
engine does. A
department's own trunk works without a server trunk. The dialled forms with a prefix go out as the
number itself. Trunks the server does not offer (TLS without a certificate) and trunks that are off
are left out before the order is made.

#### Where the call comes from, and who is told

The Emergency calls page keeps a place for the main office and for each site: an address with floor
and room, people and mail addresses (`GET /api/emergency/places`, `PUT /api/emergency/places/{id}`,
`neopbx emergency set-place`). When a phone there dials an emergency number, the people are called
and get a message in the app, and the addresses get a mail. Each says who called, from which
extension and phone, the number they dialled, when, the place, and the number to call back. The call
plays a short announcement; the rest is in the message. Several emergency calls from one place use
one group chat.

- The notice starts as the call begins and runs beside it (package `onsite`). The call never waits
  for it, and a notice that fails changes nothing about the call.
- One emergency call gives one notice, however many lines it tries, also when the caller hangs up
  at once.
- The notice's calls wait for Asterisk beside the engine's loop, in which the emergency call's own
  timers run. They stand in nobody's call list, and an engine that starts again takes none over.
- Somebody who is on an emergency call themselves is not called; they get the message.
- Whose phone rang about a caller is not called again when the same person dials an emergency number
  within two minutes. The message and the mail come each time.
- Help lines such as 988 give no notice, and no place goes out with them.

A single phone can have a place of its own (`PUT /api/emergency/phones/{id}`,
`neopbx emergency set-phone`): a floor or a room refines its site's address, a street address takes
its place. An app or a web caller goes where its person goes, so without an address of its own it
sends none, and the notice says that the place is not known. A site without an address sends none
either; the main office's would be the wrong one.

A line sends the place with an emergency call when **Send the place with emergency calls** is on
(`emergency_location`), which it is not at first, because not every provider takes it. The address
goes into the INVITE as a civic address in PIDF-LO, with the headers Geolocation and
Geolocation-Routing ([RFC 6442](https://www.rfc-editor.org/rfc/rfc6442),
[RFC 5139](https://www.rfc-editor.org/rfc/rfc5139)), through an endpoint of its own
([asterisk-config.md](asterisk-config.md#a-line-that-sends-the-callers-place)). Such a call does not
fit into one UDP packet, and many networks drop the parts, so only a line over TCP or TLS can have
the setting, and one that goes back to UDP loses it.

The place never costs the call its way out:

- a line that refuses the call with the place gets it again at once without it, whatever it answered:
  403, 404 or 603 may mean only the place. So does one that fails on it (4xx, 5xx, 6xx), and one for
  which Asterisk has no such endpoint;
- so does a line from which nothing comes back within four seconds, not even 100 Trying. While Asterisk
  does not say whether anything came or whether the line is up, the server asks again and hangs nothing
  up;
- busy (486, 600), and a line that rang and got no answer, go to the next line, as always;
- both attempts share the line's one ring time, so the next line is reached no later than without a
  place;
- a restart of the server changes none of this: the call's place in the snapshot says that its line
  carries the location.

Two things remain, so try the setting together with the provider before you rely on it:

- A line that says 100 Trying and then nothing more keeps the call for its whole ring time, as it does
  without a place. Only then the call goes to the next line. When the route comes back to the first
  line, the call goes there without the place. An only line gets it so once its ring time is over.
- When a provider was silent for four seconds and takes the first call after all, that one ends at
  once. The emergency service may then see a call that was given up beside the one that is up.

While the server is down, the failsafe places the emergency call without the place, since nobody
could tell whether the line takes it, and nobody is told.

The address stands in no log and no webhook. The audit log says only that there is one
(`with_location`), and Asterisk's log leaves out a location somebody outside sends with a call.
Only who may change the server's lines reads the places: one may be somebody's home.

`POST /api/emergency/dry-run` shows where an emergency call would go without dialling; each trunk
says whether it can carry the caller ID (`carries_caller_id`) and whether it is another company's
trunk tried as a last resort (`last_resort`), and `caller_id_warning` is true when the first trunk
tried cannot. `GET /api/pbx/status` names the failsafe's first emergency trunk as
the last apply wrote it and says the same (`emergency`).

### Inbound calls

A call from a trunk:

1. The trunk is the endpoint it came in on (`trk-<id>`). A trunk that is off or takes no inbound
   calls refuses it.
2. The called number is read where the trunk's profile says (Request-URI, To, or a header); a call
   to the registered contact (`s`, `inbound-calls`) is read from `P-Called-Party-ID` when it holds
   a number (RFC 3455), else from To. A header holds a `sip:` URI (its user part is read) or a
   `tel:` URI (its number without parameters and separators; a local number with a `phone-context`
   that is a global number prefix is that prefix and the number). When To names the account the
   trunk signs in with (login, digest user, From user, contact user), it is no called number and
   the call log shows none; providers put it there. Anything else in To shows as it came. The
   engine keeps what the request, To and `P-Called-Party-ID` carried on each trunk's last 10 calls
   (`GET /api/trunks/{id}/called-places`, `trunk.edit` for every department, since To may hold the
   account's name). The caller's number is read in the trunk's format and kept in E.164; the
   devices show it in the national form, which they can dial back. A caller number with a byte
   that is not ASCII arrives cut at that byte (asterisk-config.md), so it shows as the number in
   front of it.

   Digits that are no full number, such as `4502` from another phone system on the line, are kept as
   they came (`engine/sentnumber.go`, #3580): on the phones, in the call log, in webhooks and in call
   flows. The caller is not anonymous. Blocks, inbound rules, forwarding exceptions and language
   rules match the digits as they came (`4502`, `45*`). Lookup providers are not asked for them, the
   phonebook on the server is.

   When dialling the digits here would reach anybody, nobody gets them as a number: an extension or
   another number of this server, an emergency number or a help line, or a number the server's area
   code or an outside line makes of them. The caller then shows by name, "201 (Reception line)":
   the name of the line behind the digits tells them from the extension 201 here. Nobody can call
   back, and `caller_id_received` has the digits. Blocks and inbound rules still
   match them. A forwarding exception for the extension 201 doesn't take that caller, and
   `caller.number` in a call flow is empty. A queue offers no callback to either kind of caller.

   This is decided as the call comes in. Digits that reach nobody then are kept as a number, and
   may reach somebody after a later change: an extension 4502 made next week is whom a call back to
   `4502` from an older entry of the call log or a voicemail reaches (#3600).

   These stay anonymous: zeros alone, the words ANONYMOUS, RESTRICTED, BLOCKED, UNKNOWN and
   UNAVAILABLE written in digits, as some phone companies send them for a withheld number, and
   anything with other characters in it (`x+49...`, `+49302312_5150`), also in
   `caller_id_received`: a block cannot see a number in there, so nobody is shown it. All of this
   holds over a bridge too.

   A caller who withholds their number is anonymous, also when the provider passes the number on.
   The engine decides that once, before anything else reads the caller (`engine/callerprivacy.go`),
   from the presentation Asterisk keeps (`Privacy` next to P-Asserted-Identity), a `Privacy` header
   with `id`, `user` or `header`, an anonymous From (the user `anonymous`, a host of `.invalid` or
   the display name Anonymous), `Remote-Party-ID` with `privacy=full` or `uri` and the user `anonymous`
   in either identity header. The record, the
   live call, the lookup, webhooks, exports and the phones then have neither number nor name, and
   the inbound rules read the caller as `anonymous`, never as the number. Nobody can see the number
   later either: it is not kept. A fax still shows the station ID the sender's machine transmits,
   which is often its number: the machine sends it as part of the fax, whatever the call hides.

   The blocks alone also read the number the line passed on: a block of a number catches that person
   when they hide it too, as the inbound failsafe does. Such a call gets the answer and the row in
   the call log that a block for `anonymous` gives, so nothing says which block it was. When Asterisk
   does not say whether the caller hides their number, they count as hidden and no block for
   `anonymous` refuses the call. For an hour after an emergency call, neither a block nor a rule for
   `anonymous` takes a hidden call to the numbers that hour covers: it may be the emergency service
   calling back. A call that sends an emergency number as its caller (`112`, `+49112`, `49112`) is
   taken for such a call within that hour and shows as anonymous. All of this holds over a bridge
   too.

   Asterisk hides such a caller before the engine has the call: the trunk entry of the dial plan
   (`hiddenCaller` in `asterisk/astconf/dialplan.go`) reads the same headers for every call and sets
   `CALLERID(pres)` to `prohib` before `Stasis`. From then on Asterisk writes neither the number nor the
   name the call came in with into a message to a phone: the call that rings, an update after the answer or a transfer, and
   what it tells the last two people of a conference room about each other. The number stays with the
   channel, where the blocks read it. The cases both readings are tested with are in
   `engine/hiddencases`.

   The same step marks the call with the channel variable `NPBX_CALLER_HIDDEN`. From then on Asterisk
   (build level 7, `docker/asterisk/hidden-caller.patch`) leaves the channel's caller as they are until the
   call ends, whatever the provider sends about them in a later request or answer of the call, with the
   server up and down. Only the trunk entry sets the mark, and no other channel of the call inherits it:
   who is on the other legs shows as ever. A call over a bridge gets no mark. The server with the line
   keeps its caller hidden, and when the call goes on to somebody else over there, phones here show them.

   The engine then takes the number and the name off the channel too (`Call.hide`) and lets Asterisk
   say `anonymous`, so a phone that showed somebody else shows that.

   When Asterisk does not carry out the command that hides the caller on the channel, the phones ring
   with `anonymous` from the engine: their dial does not name the caller's channel, and every join of
   the caller's bridge keeps Asterisk from telling who is in it (`Call.hide`). Each of these tries to
   hide the caller again first. When a third person leaves the call, the engine tells the phone that
   is left at once that the caller is anonymous. Other calls are not touched: Asterisk goes on telling
   their phones who they talk to.
3. A trunk at its call limit refuses the call as busy.
4. A blocked caller (inbound or both, of the server or the DID's department) is refused. The
   caller's number is checked as read and as the number at the start of what the trunk sent, so a
   blocked number stays blocked with anything after it (`x5`, `;user=phone`, a `#`, stray bytes).
   A block pattern written in national or international form (`03023125100`, `00493023125100`,
   `030231*`) matches the same numbers as its E.164 form, here, for outside calls and for texts.
   Over a bridge only a caller that starts with `+` is read this way; an internal number of the
   other server is matched as it came. While the engine is down, the inbound failsafe refuses the
   callers the server's blocks (inbound or both) name before it rings the fallback; how it reads
   them and where it differs from the engine is in [asterisk-config.md](asterisk-config.md). A
   department's blocks are not applied then: the failsafe does not know the DID's department.
5. The DID's inbound rules are tried in order: the first whose caller pattern matches sends the
   call to its destination. Patterns are `anonymous`, `*`, or digits with a `*` at the start or the
   end, read in any form as a block's are (`040*` and `+4940*` are the same pattern). A rule may follow office hours (`schedule_id`): while they are not open it sends the call
   to the destination of the state, or does not apply when that state has none
   ([office-hours.md](office-hours.md)).
6. Otherwise the DID's destination, or the destination of the state of the DID's office hours
   while they are not open; a DID without one, or a number nobody owns, goes to the trunk's
   default destination, or is refused with cause 1 (Asterisk sends 404).
7. A DID with fax detection, or a number no DID knows on a trunk with fax detection, is answered
   and listened to first; a fax machine goes to the fax box, every other call where step 5 or 6
   sends it ([fax.md](fax.md#fax-detection)).

A trunk brings calls only for its own DIDs. A call on one trunk for a DID of another is a number
this trunk does not know: it goes to the trunk's default destination or is refused, and counts
against no department's limit.

In multi-company mode a call for a number of another company's trunk (a DID, a trunk's main number, or
the account name a provider puts into To when it calls the registered contact) goes where that trunk
sends it, as if it had arrived there: that trunk's destination, call limit, switches and refusal cause
count, and the call log names it (#2708). It happens when two companies have trunks at one provider address
and the provider does not send back the `line` parameter of the registered contact, so Asterisk finds
the trunk by the address only. The log says so for each such call. The default destination of the trunk
it arrived on never takes it, because that would hand the call to the wrong company (#2666).

This holds between trunks at the same provider: they have a host, an outbound proxy or another address of
the provider's calls in common, or the same SIP domain. Trunks that name the provider's server by different
host names count too when the names lead to exactly the same addresses, both right after one of the two
trunks is saved and now (#2728, `calling/samehosts.go`). A save does not wait for that lookup (#2798): it
runs in the background a second after the last save, once for all trunks saved together, and until it is
done a new name agrees with none. For those seconds, and as long as the new name gets no answer, a call on
that trunk that names no number is refused as at a shared provider, since nothing says yet whose it is
(#2810); the other trunks keep taking theirs. A trunk whose save was not looked up before the server stopped is looked
up at the next start. When the resolver gives no answer within 3 seconds, the trunk's page says so
(`names_unanswered`) and the name agrees with none until an answer comes: the server asks again once a
minute. The server looks agreeing names up again at every reading of the
tables and once a minute, one round at a time. Names that no longer agree, or do not resolve, let no call cross, and a call that
names no number is refused meanwhile, as at a shared provider; the log says so. A trunk saved while a name
does not resolve keeps what the save before found. Nothing is read from the names
themselves. When the names lead to different addresses of one provider, an account with a system role can
enter the other trunk's host as an extra address (`match`) of a trunk made by hand. A call that arrives from one provider for a number
another company has at a different one is refused (`unknown_number`), and the log names both trunks.

A call that names no number of any trunk and no account of a trunk at that provider goes to the default
destination of the trunk it arrived on, as with one company, when that trunk is one company's and no
other company has a trunk at the same provider. On a trunk several companies share, or at a provider where
another company has a trunk too, nothing says whose call it is, and it is refused (`unknown_number`). So
enter every number of such trunks, as a DID or as the trunk's main number, also those that only go to the
default destination. That destination still takes the trunk's own numbers without a destination of their
own, its account name, a number of another trunk of the same company and one of a trunk without a company. On a trunk several companies share, a number of one of
them, a main number included, never takes a default destination of another.

The emergency service calling back is never refused: within an hour of an emergency call that can be
called back at the number (the rule of #2581), a call for it goes where the number's own trunk sends it,
also while that trunk takes no calls, and one that names no number goes to the default destination. A
server that starts asks the journal for the last hour's emergency calls until it answers. Until then every
outside call that comes in counts as a possible call back. Then the calls that are up are decided again: one that
cannot be a call back gets its longest duration, counted from then (#2941).

While that window is open, no lookup provider is asked about an incoming call of the department (#2852): the number may
be the emergency service's, and it does not leave the server. The phonebooks still give names
([lookup.md](lookup.md)).

## The call journal and the live calls

A server that took a call over before the database said what the call did so far marks its record
(`CallRecord.Continued`). The journal then puts the rows it has before the new ones as it writes (#2942).

The engine saves the whole record of a call at every change (`engine.Journal`). `calling.Journal`
queues the newest version of each call and writes them in batches of 200 in one transaction, at
the latest every 250 ms, so a slow database never holds up the engine's loop.

- The queue holds at most 20000 calls (`calling.MaxPending`). While it is full, the first record
  of a new call is dropped and counted (`Journal.Dropped`); calls already queued still get their
  newer versions, and an emergency call is always taken.
- A batch the database refuses is split in halves until the record it refuses stands alone. A
  record that fails alone in three flushes, the first while other records went in, is skipped,
  logged and counted (`Journal.Refused`). When no record goes in at all the database is at fault
  (a full disk), and every record waits.

The tables:

- `calls`: direction, department (for scoping), from and to (number, name, extension, device),
  who answered on which device, trunk (the one the call came in on, else the one it went out on;
  `call_legs` name every trunk), DID, outbound rule, the caller ID as received and as
  presented, anonymous, emergency, start, answer and end (RFC 3339 UTC with milliseconds),
  `ring_ms`, `talk_ms`, outcome, who ended it and the Q.850 cause, and `emergency_ms`, the part of
  `talk_ms` with the emergency service, which no daily minutes count
  ([security.md](security.md#limits-of-outside-calls));
- `call_legs`: every channel with its role, extension, device, trunk, number, times, result and
  cause;
- `call_segments`: the stretches of a call (ring, talk; queues and the rest add theirs) with
  `duration_ms`;
- `call_trace`: what the engine decided about the call ([below](#why-a-call-went-where-it-went)).

A call that runs while the server stops keeps running in Asterisk. The new engine adopts a call
that was talking between two parties ([engine.md](engine.md#restarts)) and hangs up the rest
(its orphan check), except emergency calls. When the journal starts, it ends every record that is
still open and started before it: outcome `interrupted`, ended by the system, at the last moment the
record knew of the call (the latest time of the call, its legs and its segments), with `talk_ms`
up to then for an answered call; open legs and segments end there too. The call log shows such a
call as "Server restarted", and the reports count it as failed. An adopted call writes its record
again with its next change, so it shows as running again and ends as any call does.

The housekeeping rule "call journal" deletes calls older than `calling.journal_retention_days`
(365 by default, 0 keeps every call) in batches of 500 (#24); legs, segments and the trace go with
them. Fewer days delete calls for good, so `PATCH /api/calling/settings` takes them only from a
signed-in person after a step-up; an API token gets 403 `retention_token`. More days, or 0, need
neither ([reports.md](reports.md#retention)).

`GET /api/calls` lists the journal with filters (extension, direction, outcome, trunk, number,
department, who ended it, time); `GET /api/calls/export` writes the same as CSV. A person sees the
calls of their own extensions without a permission, and `call.view` adds the calls of the
departments it reaches. `own=true` leaves only one's own, which the web caller and the phone app list.

A call is a person's own when it was made from, to or answered by an extension that was theirs, or when
they talked in it, as in a call handed on to them (#2837); a page is only heard and does not count. The
extension counts from when it joined the call: when it placed the call, when one of its devices answered, or, when none did,
when they began to ring or the call started (#2098, #2777). `extension_holders` keeps who had which extension from when to when, written
in the transaction that changes the person; `calling.Own` makes the condition of it. So when an
extension goes to someone else, the previous person keeps their calls, also with another extension,
without one, or once the extension is deleted, and the new person sees none of them: in the list, one by
one, in click to call's list and in the export. Recordings (list, player, download, transcripts and
their search) follow the same rule, so one that starts after the
extension changed hands in the middle of a call stays the previous person's. The unseen missed calls and the caller lookup of the phone book look
at the extension the person has now, from when they got it (`extensions.account_since`). Voicemail boxes,
fax boxes and chats belong to the account and never moved with the extension. In multi-company mode the
calls of an extension a person had count only while they belong to the company the call was in. The
history starts with the update that brought it: who had an extension before the present person is not
known. `own_extension_id` in an answer names the person's extension in the call.

A call that runs while its extension changes hands stays with the person on it until it ends (#2777), by the
same rule: `calling.Own.Person` hands the call engine the extensions a person has and had, and
`engine.CallSnapshot.PartOf` says with which one a live call is theirs. They keep it on the live list, in the
switchboard, in their own calls and on the events sockets, and hold, transfer, merge, record or end it, also
without any extension. The next person has no part in it, by the API or by a dial code (take a call, pick
up), and an emergency call stays with its parties. Three things go with the extension at once: the person
before cannot move the call to another device, since the devices are the next person's, opens no door with it
in the console or the apps, since a door's list means whoever has the extension, and their app and web caller
devices are removed as at every change of person, so a call they talk in there ends. A call that rings at the change rings for the person before until somebody answers; answered at a phone
of the extension, it is of the person who has it now. What a desk phone in the call can do itself does not change: whoever
holds the handset talks, and its keys hold, transfer and hang up. `call.view`, `call.control` and
`call.listen` reach the call as before. Logging in or out at a shared desk phone gives its calls to nobody
else either: a call belongs to the extension that was logged in when it began.

A person who gets another extension while they are on an emergency call stays busy for every call to the new
one until it ends (#2838), and so does the extension the emergency call is on, whoever has it by then.

`GET /api/calls/live` answers from the engine's state, and the console
follows it over its events socket ([live-events.md](live-events.md)). The console's pages are in
[calls.md](calls.md).

### Why a call went where it went

The engine writes down each decision about a call as it takes it (`Call.Trace`, `engine/trace.go`, #537):
whose number an incoming call is for and whether the line takes it, a blocked caller, the inbound rules
that matched (one that is closed and has nowhere to send the call says so), each check of office hours,
where the call was sent, what a dialled number is, the outbound rules that matched, the lines passed over
and tried with the reason one did not take the call (its Q.850 cause too), a reached call limit and each
forward. `GET /api/calls/{id}/trace` answers it, oldest first, and the technical details of the call's page show it
as "Why it went there".

- A step holds a time, words of fixed lists and the row id of a rule, a line, a schedule or a
  destination. `engine.CleanTrace` drops everything else, once in the engine and once before the store
  writes, so no number, name, dialled digits, PIN, door code, password or web address can get into a
  trace: of an outside number, a person's mobile or a dial code only the kind is kept.
- It needs `call.view` in the call's department; a person's own call alone answers 404. Each name is read
  with the viewer's rights when they look: a rule needs `route.view` in its department, a queue
  `queue.view`, and so on. What they may not see is hidden, with no id and no name, so nobody learns
  another company's rules, numbers or people from a call.
- A call to a help line names no outbound rule, in its trace and in its record: a rule may be there for
  that one number, and its name say so.
- A trace has at most 200 steps for each run of the server, and one more, `cut`, that says steps followed
  which it does not hold. It goes with its call, and starts with the update that brought it. After a
  restart of the server the steps from before stay and new ones follow.

## The directory and Asterisk's configuration

- `calling.Directory` is the engine's `Directory` and `RoutingSource`. It keeps one reading of
  every table in memory. A write calls `Store.Changed` after the commit, which also tells the link
  to Asterisk (`pbx.Service.Changed`); every route that changes what Asterisk or the engine must
  know calls it. The server runs `Directory.Run` as the job "call directory": after each change it
  reads the tables in the background and swaps the new reading in when it is complete. The engine
  only ever reads the current reading, so no call waits for the database; while the database is
  slow or down, calls go on with the last good reading and Run tries again with a growing pause.
- Office hours (`schedules.Store`), IVR menus (`ivr.Store`), ring and paging groups
  (`ringgroups.Store`, #383), statuses and dial codes (`forwarding.Store`), shared phones
  (`hotdesk.Store`), park slots, conference rooms, published call flows and Discord channels (#2927)
  keep their readings the same way, through `internal/refresh.Cache`: each change makes a job read the
  tables again in the background, and the engine answers from the last good reading. Office hours read
  the departments' time zones in one query. A login at a shared phone and a status set by phone count at
  once, until a reading has them. The jobs start after the engine, so the server has each store read
  once before the engine begins (`engineReads`), for ten seconds at most.
- `refresh.Readings` knows which of these readings lacks a change, and since when (`Behind`). Admin Home shows it
  as `call_settings_old`: at once when a read failed, after five seconds when the database says nothing. The live
  event `settings.readings` has Home look again when it begins and ends (#2943). A store the engine starts to ask
  belongs in `startPBX`'s `readings.Add`.
- So a call to an emergency number asks the database nothing, however it is placed. One placed by a
  transfer or a join does not wait for the entry of the recording it ends either
  ([recording.md](recording.md)). Click to call and `POST /api/calls` from the person's own extension know the
  number from the directory too (`Directory.OwnEmergency`, #2937); only the request's sign-in reads the database.
- `Directory.Fresh` waits for a reading that includes every change made before it was called. The
  `pbx.Part` and the dry runs of the API use it, so Asterisk's configuration and the engine come
  from the same reading. Without Run (tests, tools) the directory reads the tables on demand.
- Before the first reading the directory answers `calling.ErrNotLoaded`. The engine then hands a
  device's call to Asterisk's failsafe dialplan instead of refusing it, so an emergency call goes
  out even when the database could not be read since the start.
- `calling.Part` is the `pbx.Part`: it adds the devices (with their emergency caller ID and trunk),
  the trunks that are on, the hints, the emergency route with the dialled prefixes and the inbound
  fallback (the devices of `calling.inbound_fallback_extension_id`). A device or trunk on a
  transport the server does not offer (TLS before a certificate is there) stays out, with a
  warning, so the rest still applies.

## The API

| Area | Routes | Permissions |
|---|---|---|
| Extensions | `/api/extensions`, `/api/extensions/bulk`, `/api/extensions/bulk/check`, `/api/extensions/{id}` | extension.view, extension.edit, extension.delete |
| Devices | `/api/devices`, `/api/devices/registrations`, `/api/devices/{id}`, `/api/devices/{id}/password`, `/api/devices/{id}/password/reveal` | device.view, device.edit |
| Number space | `/api/numbers`, `/api/numbers/free`, `/api/numbers/space`, `/api/numbers/{number}` | extension.view |
| Provider templates | `/api/providers`, `/api/providers/{id}` | trunk.view |
| Trunks | `/api/trunks`, `/api/trunks/{id}`, `/api/trunks/{id}/status`, `/api/trunks/{id}/register`, `/api/trunks/{id}/departments` | trunk.view, trunk.edit (system) |
| DIDs | `/api/dids`, `/api/dids/range`, `/api/dids/import`, `/api/dids/{id}` | number.view, number.edit |
| Inbound rules | `/api/inbound-rules`, `/api/inbound-rules/{id}` | route.view, route.edit |
| Outbound rules | `/api/outbound-rules`, `/api/outbound-rules/{id}`, `/api/outbound-rules/order`, `/api/outbound-rules/dry-run` | route.view, route.edit |
| Blocked numbers, refused ranges | `/api/blocked-numbers`, `/api/refused-ranges` | route.view, route.edit |
| Emergency | `/api/emergency`, `/api/emergency/departments/{id}`, `/api/emergency/dry-run` | route.view, route.edit, trunk.edit |
| Where phones are, who is told | `/api/emergency/places`, `/api/emergency/places/{id}`, `/api/emergency/phones/{id}` | trunk.edit (system) |
| Emergency numbers | `/api/emergency/numbers` | any signed-in person |
| Settings | `/api/calling/settings`, `/api/calling/countries` | server.config |
| Destinations | `/api/destinations` | any of number.view, route.view, trunk.view, extension.view |
| Calls | `/api/calls`, `/api/calls/live`, `/api/calls/{id}`, `/api/calls/{id}/hangup`, `/api/calls/export`, `/api/calls/filters` | own calls, call.view, call.control |
| Overview | `/api/overview` | own devices and calls, device.view, trunk.view, call.view |
| Call control | `/api/calls/{id}/hold`, `/resume`, `/transfer`, `/merge` ([transfers.md](transfers.md)) | own calls, call.control |
| Call handling | `/api/calling/call-handling` | server.config |

Records of the whole server (trunks, the server's outbound rules and blocked numbers, the refused
ranges, the server's emergency route) change only with the permission from a system role. An
account whose permission reaches only some departments may put a DID, an outbound rule or a
department's emergency calls only on a trunk that department may use (`trunk_not_assigned`). A
record of a department the permission does not reach answers 404. Every change writes an audit
entry (`extension.created`, `device.password_revealed`, `trunk.updated`, `outbound_rule.deleted`,
`emergency.updated`, `call.started`, ...). openapi.json describes every route; the command line
has the groups `extensions`, `devices`, `numbers`, `trunks`, `dids`, `call-rules`, `emergency` and
`calls`.

A `PATCH` of a trunk, a DID, a queue or a schedule with `If-Match` set to the `updated_at` of the copy the change was made on is
refused with 412 `changed_meanwhile` when somebody saved the record since. The console sends it, with
only the fields that changed: it reads the record again and puts them on top, and asks first when the
other person changed the same field.

`POST /api/calls` is the seed of call control: it rings the extension's device (or all of them)
and, once one answers, dials the number from there with every rule of a dialled call. A person may
do it for their own extension; another's needs `call.control`. `POST /api/calls/{id}/hangup` ends
a call. Hold, resume, transfer and merge are in [transfers.md](transfers.md); the rest of the call
control API is phase 9.

## How a later feature plugs in

- **A destination kind** (ring group, queue, IVR menu, call flow, voicemail, external number): register it
  with `calling.RegisterDestinationKind` in an `init` of the package that owns its table, with
  `Departments` (`calling.DepartmentsIn(table)` for a table with `id` and `department_id`, which
  `TestEveryDestinationKindListsItsDepartments` asks for), call
  `calling.ReleaseDestination` in the transaction that deletes one, register a `Resolver` in
  `engine.Destinations` where the server builds the engine, and give the console the kind's name.
  DIDs, inbound rules and a trunk's default destination take it at once.
- **A table that points at destinations** (forwarding rules, IVR options): register its columns
  with `calling.RegisterDestinationColumns` and the release that fits.
- **An internal number**: reserve it with `calling.Reserve(ctx, tx, number, kind, ownerID,
  departmentID, now)` in the transaction that makes the owner, `calling.Move` when it changes,
  `calling.Release` when the owner goes. The directory resolves the numbers of every kind to
  `{kind, owner id}`, and `calling.RegisterNumberNames` lets the number space show their names.
  Ring groups and paging groups do this ([ring-groups.md](ring-groups.md)).
- **An application** (engine.md, "Adding an application"): a type that implements
  `engine.Application`, entered through its resolver.
- **A journal segment**: open one with `Call.OpenSegment(kind, target)` while the application runs
  and close it with `Call.CloseSegment(result, detail)` (`ring`, `talk`, `hours`, `ivr` and `call_flow` exist;
  a queue adds `queue`, voicemail `voicemail`). `target_kind`, `target_id` and `detail` say what
  the stretch was about and what happened there. The journal stores any kind; reports read them
  from `call_segments`.
- **Office hours**: a feature with office hours keeps `calling.OfficeHours` and asks
  `Call.Hours(hours.Engine())` ([office-hours.md](office-hours.md)).
- **A journal segment**: open one with the kind's name while the application runs (`ring`, `talk`
  exist; a queue adds `queue`, voicemail `voicemail`). The journal stores any kind; reports read
  them from `call_segments`.
- **A limit on outside calls**: the engine asks `Routing.Guard` (an `engine.CallGuard`) before every
  outside call and when one is answered; `calling.Store.SetGuard` sets it for every reading, so the
  dry runs see it too ([security.md](security.md)).
- **Data Asterisk needs**: a `pbx.Part` added after `calling.Part`, and `Store.Changed` (or the
  link's `Changed`) after each write.

## Left for the parts after this one

Parking, conference rooms and hot desking are in [parking.md](parking.md),
[conferences.md](conferences.md) and [hot-desking.md](hot-desking.md). Console pages for the above except the call log and the live calls (calls.md), the pages for
extensions, devices and the number plan (extensions.md), and the pages for trunks, numbers, call
rules and the calling settings ([trunks-and-call-rules.md](trunks-and-call-rules.md)); BLF and
presence are in [presence.md](presence.md); music on hold, the codec, SRTP, TLS, DTMF and NAT
settings are in [media.md](media.md), bridges between servers in [bridges.md](bridges.md); the
real-network test is in [real-network-test.md](real-network-test.md); provisioning; the web
caller's routes on the short-lived credentials (#257).

A trunk that signs in for its whole block of numbers (RFC 6140, #211; Telekom's `bulk-registration`
variant, `bulk_registration` on a generic trunk) sends one REGISTER whose Contact has no user and
the `bnc` parameter. The provider then puts the number called into the Request-URI, which the engine
reads like any other. It needs NeoPBX's Asterisk from level 2 ([asterisk-build.md](asterisk-build.md));
on an older one the trunk signs in for its one number, with a warning in the log.
A trunk of Telekom's variant saved before that keeps signing in for its one number until an admin
turns on **Register all numbers at once** on its page (`bulk_registration` in its inputs); a new one
signs in for the block.

## Tests

```sh
cd neopbx-server
go test ./numbering ./calling ./engine ./providers ./asterisk/astconf ./console/
go test -tags calls -run 'TestDIDCall|TestOutbound|TestAnonymousCall|TestBlockedNumber|TestEmergencyCallFromABarred|TestTrunkCallLimit' ./calls/
```

The engine's rules are unit tests against the fake Asterisk (`engine/routing_test.go`), which has
trunks: `fake.Phone.CallIn` is a provider's call, `SetNumber` scripts the far end per number
(`FailCause` for a SIP error) and `Dials` lists what the engine sent. The call tests
(`calls/routing_test.go`) place the same calls through the real Asterisk and the carrier
simulator: a DID call with audio both ways, an outbound call with the caller ID in the template's
mode and format, an anonymous call, failover on 503 and none on 486, a blocked number that never
reaches a trunk, an emergency call from a barred device to the emergency sink, and the call limit.
Every trunk in them is the simulator (call-tests.md).
