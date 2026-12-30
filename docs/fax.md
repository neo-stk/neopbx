# Fax

NeoPBX receives and sends faxes itself, over T.38 and as audio (G.711). A fax arrives in a fax box,
is kept as PDF, shows in the console and goes out by mail. People send faxes from the console or the
CLI by uploading a PDF or an image; the server turns it into a fax, queues it, retries it and reports
how it went.

Fax works without setup: every person with an extension and every department has a box of their
own, sending needs nothing but a file and a number, and a number takes faxes with one switch.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/fax` | The model, the store, the settings, the queue, mails, retention and the engine resolver |
| `neopbx-server/fax/document` | TIFF, PDF and upload conversion, cover pages, the PDF rasterizer under limits |
| `neopbx-server/fax/ccitt` | The CCITT T.4 (MH, MR) and T.6 (MMR) codings in pure Go |
| `neopbx-server/engine/fax.go`, `engine/faxlisten.go` | Receiving and sending in the call engine; fax detection next to the call and taking a call as a fax |
| `neopbx-server/asterisk/astconf/fax.go` | The dialplan helpers and T.38 on device endpoints |
| `neopbx-server/console/routes/fax` | The API |
| `web-ui/src/routes/(console)/supervisor/calls/faxes`, `web-ui/src/lib/fax`, `web-ui/src/lib/settings/tabs/FaxTab.svelte` | The console pages ([In the console](#in-the-console)) |
| `web-ui/src/lib/caller/Fax*.svelte`, `web-ui/src/lib/caller/fax.svelte.ts`, `web-ui/src/lib/fax` | The web caller's Fax tab at `/phone/fax`; the list, reader, sender and store it shares with the console |
| `neopbx-server/carriersim` | The carrier simulator's fax peer for the call tests |

## Fax boxes

A fax box has faxes received and sent. It belongs to one of:

| `kind` | Who reads it |
|---|---|
| `user` | The person it belongs to (`user_id`): the person of the extension it was made for. `extension_id` is the extension they have now |
| `department` | Every member of the department |
| `shared` | The accounts in `members` (at most 200; in multi-company mode only accounts of the box's department) |

| Member | What it holds |
|---|---|
| `name`, `department_id` | The name (at most 80 characters) |
| `automatic` | The box the server made for a person or a department (below) |
| `number` | The internal number, reserved in the number space (`calling.Reserve`, kind `fax`); empty for none. Devices and other boxes reach the box on it |
| `fax_number` | The outside number in E.164. Faxes sent from the box carry it as caller ID |
| `station_id` | What the box sends as its own number in the fax protocol (at most 20 digits, `+` and spaces); empty sends `fax_number` |
| `header` | Printed at the top of every sent page (at most 50 plain characters) |
| `printer_id` | The printer received faxes are printed on ([Printing](#printing)); null prints none |
| `mail_to`, `mail_members` | Addresses received faxes go to (at most 10), and whether the people who read the box get them too |

DIDs, inbound rules and IVR keys send calls to a box as the destination kind `fax`.

Who reaches a box (decision P107):

| Box | Read by | Sent from by |
|---|---|---|
| A person's own (`user`) | The person, and `fax.edit` in its department | The person |
| `department`, `shared` | Who reads it, and `fax.view` or `fax.edit` in its department | Who reads it, and `fax.send` together with `fax.view` or `fax.edit` in its department |

`fax.edit` changes boxes and, for a person's box, manages it and helps when a fax fails: it sends a
failed fax again and stops one in the queue. Nobody but the person reads or sends from a person's
box through `fax.view` or `fax.send`; an assistant who reads someone's faxes uses a shared box or the
box's mail addresses. A box the request may not reach answers 404 on every route, and the lists
leave it out. Sending also needs an extension of one's own, whose outbound rules decide whether the
number may be dialled. A limited API token needs `fax.send` even for the person's own box.
Someone without `fax.send` can send from their own box when signed in or with a full token,
but cannot give a limited token that permission. A limited token reads the person's boxes only when
it names `fax.view`, `fax.send` or `fax.edit`.

Every box answer (`GET /api/fax/boxes`, `GET/POST/PATCH /api/fax/boxes/{id}`) carries `allowed`: what
the request may do with that box and its faxes (`read`, `send`, `retry`, `cancel`, `delete`,
`unread`, `forward`, `print`, `pick_printer`, `edit`). Each value comes from the one function the route itself runs before it
acts (`console/routes/fax/allowed.go`), so a page that offers what `allowed` says is not refused;
`console/fax_allowed_routes_test.go` tries every action against its route for each role and box in
two departments and compares. It is only on boxes the request sees. `send` follows the sendable list:
a person's own box needs its person's extension; from a department or shared box a person without one
reaches the server's other boxes and is refused an outside number when sending. `forward` is false
on every box while the setting `forward` is `off`. A read-only token is refused every change before
a route runs, so on its boxes only `read` is true. The shared fax store
of the console and the web caller offers an action when the box's `allowed` and the fax's state both
permit it.

Every fax answer of the fax routes (`GET /api/faxes`, `GET /api/faxes/{id}`, and the answers of
sending, reading, marking unread, Send again and Stop) carries `retryable`: whether
`POST /api/faxes/{id}/retry` would go through for the request. It comes from the checks the route
runs (`fax.Service.RetryCheck` after the box's `mayResend`): a sent fax that failed or was
cancelled, whose sender may still send from the box and has an extension, and whose pages are
still there. It is true only for a request that may send the fax again itself, so it tells nobody
about a sender more than Send again would. Events and webhooks do not carry it. The shared store
offers Send again when `retryable` and the fax's reason (a new try can work) both permit it;
`console/fax_retryable_routes_test.go` compares it with the route for the sender and `fax.edit`
while the sender has an extension, loses it, and leaves.

Deleting a fax, received or sent, follows the same rule as sending: `fax.edit` in the box's
department, or reading the box. The boxes one reads are a session's to change; an API token deletes
from them only when it holds `fax.send`, so a token made to read faxes deletes none.

A box made by hand (`POST /api/fax/boxes`) needs only a name and who reads it: the kind (default
`department`), the extension of the person it is for, for a box of the kind `user`, or the members
of a shared box.
A person's box goes into their extension's department, any other into the default department unless
one is given; mails go to the people who read it.

### Every person and department has a box

The server makes a box of the kind `user` for every person with an extension and a box of the kind
`department` for every department that has none of that kind yet (`fax.EnsureBoxes`), with
`automatic` set. It does so at its start and once an hour, and before every request that lists or
picks boxes, so a person new to the server finds their own box at their first sign-in. A person or
department that has a box of that kind, made by hand before, gets no second one. An automatic box
takes no internal number; an admin may give it one.

- Its name is the person's (first and last name, else the username) or the department's, and follows
  a rename, until an admin gives it a name of its own; an empty name follows again.
- It is reached like any other box of its kind (the table above).
- It goes with its person or department and cannot be deleted on its own or given to someone else
  (`fax_box_automatic`, 409, for a delete or a change of the kind, the extension or the department).
  A person who moves to another department takes their box with its faxes along. A department that
  is deleted takes its automatic box with it (`access.RegisterDepartmentCleanup`); while that box
  holds faxes the department is not deleted (`department_has_faxes`, 409), since deleting a
  department needs no fax permission and deletes no fax.

A person's box belongs to the person, not to the extension (decision P108):

- When an extension changes hands, the next person starts with an empty box of their own and never
  sees the previous person's faxes.
- The previous person keeps their box and its faxes while their account exists, also without an
  extension: they read it, they cannot send from it (`sendable=true` leaves it out, `extension_id` is
  null, and sending answers `fax_no_extension`), and with another extension it is theirs to send
  from again. A fax of theirs in the queue fails with `no_extension` while they have none; one of a
  person who only changed extension goes out with the new one.
- Deleting an extension deletes no fax. The box and its faxes go when the account is deleted
  (`lifecycle.RegisterDeleteCleanup`, `fax_box.deleted` with the reason `account_deleted`), boxes
  made by hand too.

Migration 0063 adds the boxes to an install from before and gives each person's box made before the
person its extension has (`account_id`), so who reads it does not change. It turns listening on for
no number and moves no number to another box.

## Receiving

The engine resolves a call to a box and runs `FaxReceive` (`engine/fax.go`). ReceiveFAX and SendFAX
are dialplan applications of res_fax that ARI cannot run, so the engine answers the call, sets the
settings as channel variables and continues the channel into the helper context
`neopbx-fax-receive`:

```
NPBX_FAX_FILE       <spool>/fax/<token>.tif
NPBX_FAX_OPTIONS    f (fallback to audio), z when T.38 is on, F when it is off
NPBX_FAX_ECM        yes or no
NPBX_FAX_MODEMS     v17, v27, v29: the ones the top speed allows
NPBX_FAX_MINRATE    2400 to 14400
NPBX_FAX_MAXRATE    2400 to 14400
NPBX_FAX_STATIONID  the box's station ID
NPBX_FAX_HEADER     the box's header
```

The helper sets `FAXOPT(ecm)`, `modem`, `minrate`, `maxrate`, `localstationid` and `headerinfo`, runs
`ReceiveFAX` and copies the result into `NPBX_FAX_STATUS`, `NPBX_FAX_ERROR`, `NPBX_FAX_PAGES`,
`NPBX_FAX_RATE`, `NPBX_FAX_REMOTE`, `NPBX_FAX_ECM_USED` and `NPBX_FAX_MODE`, then returns into
Stasis with the argument `fax-done`. A hangup handler sets the same variables when the caller hangs
up during the fax; the engine keeps the call open for up to three seconds after the hangup to read
them (`faxGoneWait`), so a fax that ended early still reports its pages.

The engine reads the variables through the port and hands `engine.FaxResult` to the fax service,
which reads the TIFF from Asterisk's spool, converts it to PDF, stores it in the media folder, writes
the row and removes the spool file. A fax with pages but an error is kept as `received` with the
error `incomplete`; one without pages is `failed` with `no_pages`. The audit log gets
`fax.received` or `fax.receive_failed` from the system.

The call is a segment of kind `fax` in the call journal, with the box as target.

### Converting received faxes

Received TIFFs are converted in pure Go (`document.ReadTIFF`, `fax/ccitt`), not with an outside
tool. The file comes from whoever called, so the reader treats it as hostile: it reads only the
codings fax machines use (uncompressed, CCITT RLE, MH, MR and MMR, one sample per pixel), checks every offset and count against
the file, and stops at 64 MiB, 200 pages and 4864 × 6000 pixels a page (`ReceiveLimits`). The CCITT
decoder caps width and rows and gives up after 64 broken rows. Pages are written into the PDF as
bilevel images with Flate, the fine and normal resolutions scaled to the right height.

## Printing to fax from the desktop

The desktop app brings a printer named NeoPBX Fax: a print from any program opens the web
caller's fax sender with the pages as one TIFF of fax pages, and the sender sends them through
`POST /api/faxes` like any document. What each system needs, how the pages reach the sender and the
tests are in [desktop-fax.md](desktop-fax.md).

## Fax detection

A voice number can listen for fax machines, so one number takes calls and faxes. Detection is set
on an entered number (a DID) or on a line.

- **A number** (`GET /api/fax/detection`, `PUT/DELETE /api/fax/detection/{did}`): its calls are
  listened to, and calls without a fax go to the number's own destination. `PUT` without `box_id`
  picks the box: the person's own box when the number leads straight to a person (its destination
  is an extension with a person), else the box of the number's department. The answer names the
  box. A picked box follows the number: when its extension changes hands, or it comes to lead to
  someone else or nobody, the server picks again in the same transaction (`fax.FollowNumbers`), so
  the faxes go to whom the number leads to now. A fax being received keeps the box it started in.
  A box an admin chose stays. Choosing a box needs one the request reaches (above); the switch
  without a box may pick the person's own box without the request reading it, since it only sends
  the person's faxes to the person.
- **A line** (`GET /api/fax/detection/lines`, `PUT/DELETE /api/fax/detection/lines/{trunk}`): the
  line's calls for a number that matches no entered number are listened to, and calls without a
  fax go to the line's default destination. This is for a line with no numbers entered, a number
  block whose numbers are not all entered, or a provider whose called number never matches one. A
  number of the line keeps its own detection or none: the line's detection applies only where no
  entered number does.

### Listening next to the call

The listening never holds a call up. A call for a number or line that listens is answered when it
arrives and goes to its destination at once, through the same routing as a call without detection
(office hours, inbound rules and every destination kind: a person, a ring group, a queue, a voice
menu, voicemail, a call flow). The listening runs next to whatever the call does
(`Call.ListenForFax`, `engine/faxlisten.go`):

1. The engine answers the caller's channel and sets `FAXOPT(faxdetect)=cng,<seconds>`. This is the
   engine's first step after it found the destination, before any phone rings.
2. The destination starts as it would without detection: phones ring, the queue takes the caller, a
   menu plays its greeting.
3. When Asterisk hears the calling tone (CNG, 1100 Hz), it sets `FAXEXTEN` on the channel and jumps
   it out of Stasis to the extension `fax` of the trunk context, which hands it back to the engine
   with the argument `fax-detected`. The engine takes the call from its application at the first of
   these events, whatever the call is doing: every other leg stops (phones that ring get a CANCEL
   with `Reason: SIP;cause=200`, so they show no missed call, and their legs end as
   `answered_elsewhere`; a phone that answered in that moment is hung up), the application leaves
   (a queue gives up the caller's place, a menu or an announcement stops), and once the channel is
   back the fax is received into the box.
4. The listening ends when a person answers, when the listening time is over, or when the call
   ends. A person's answer ends it at once, so speech, keys and tones in a conversation never take
   the call. A tone Asterisk heard in the moment before (the command that turns detection off was
   on its way) still takes it.

**The call is answered when it arrives.** Fax detection listens to what the caller sends, and a
caller sends audio only once the call is answered: with detection on, a call that was only in
progress (183 with early media) for ten seconds was never detected, and the same call answered was
detected 0.44 seconds later (against Asterisk 24 and the carrier simulator's fax peer). So the
caller pays from the first second, also for a voice call that nobody answers, and the call log of
the caller's provider shows it as answered. For the same reason a forward on no answer or a mailbox
that the company set at its provider for the number never starts, and a freephone number costs the
company every call (decision P104). The help under **New numbers take faxes** names all three.

**What the caller hears** is the destination's own sound, played into the answered call: the
ringing tone while phones ring (the same as after a voice menu), the queue's music and
announcements, the menu's greeting, the voicemail greeting. Since the call is answered, the
caller's network plays nothing of its own when the call fails, so NeoPBX says why before it ends
the call, with the same cause and outcome as without detection:

| The routing ends with | The caller hears |
|---|---|
| Busy, a call to oneself | the busy tone for four seconds |
| Nobody answered and nothing took the call (no voicemail, no forwarding, the ring time is over), or nobody could be reached (no device online) | "The person you are calling is not available. Please try again later." for a person, "Nobody is available to take your call at the moment. Please try again later." for a ring group, queue or any other destination, in the caller's language; the congestion tone when the prompts are missing |
| No route, an unknown number, a failure | the congestion tone for four seconds |

A caller who rings for the voice destination on a number that does not listen gets the network's
own announcement for cause 19 (no answer); the prompt is what NeoPBX has closest to it. The call
log keeps the outcome (`no_answer`, `unavailable`, `busy`, ...), never `answered`. Phones or legs
the destination left in the call (a phone that answered just as the bridge failed) hang up before
the caller hears anything. A destination that already told the caller why the call ends (the
goodbye of a meeting's dial-in) ends it without anything after it. The listening goes on during the tone or the announcement, and the call
ends no earlier than the listening, so a fax machine that calls while the voice destination is busy
or offline still reaches the box. On a line without a default destination the caller hears ringing
while the call listens, then the congestion tone, and the call is refused with the line's cause.

**How long it listens:** from the answer for the setting `detect_seconds` (2 to 15, default 5), and
no longer once a person answers. A calling fax machine sends the tone at once and repeats it every
3.5 seconds (0.5 seconds on, 3 off), and the tests heard it 0.44 to 0.46 seconds after the answer,
so five seconds hear it twice. The time limits how long a call that nobody answers (a queue, a menu)
is listened to, so a tone in hold music or a menu's later minutes cannot take it.

What listening costs a voice call, measured on the same Asterisk with phones of the farm
(`TestAListeningNumberRingsAsFastAsAPlainOne`): the phone got the call 23.6 ms after the caller
dialled a number that listens and 18.0 ms after the caller dialled one that does not (medians of
three calls each). Before, the listening came first and every voice call rang five seconds late.

The listening is a step of the call in the call log (segment `fax_detect`, its target the box),
which runs next to the call's other steps: it starts at the answer, and its result says what ended
it: `fax` for a calling tone, `answered` when a person answered first, `none` when the time ran out
and `hung_up` when the caller hung up first. The console says "Listened for a fax machine" with
"5 s, no fax machine heard" or "2 s, a person answered first". A call that became a fax goes on
with the segment `fax`.

### A detected fax that brings no page is a missed call

When the calling tone takes a call from phones that ring for it, the phones stop as answered
elsewhere and show no missed call, because a fax is no call for a person. When that call then ends
without a received page (the detection was wrong, the fax failed, the caller hung up), the people
whose phones rang would never learn that someone called. So such a call is a missed call for them
after all:

- the listening segment's `detail` is `missed`, and the call log answers `missed_as_fax: true`
  (`GET /api/calls`, `GET /api/calls/{id}`, the webhook `call.record`); the web caller's Recent
  list and the call's detail say "Missed call, sounded like a fax machine";
- it counts in `GET /api/me/missed-calls` and `GET /api/calls?missed=true` where an unanswered call
  would count: for the extension the call was for (`to_extension_id`);
- the browsers and phone apps that got the ringing call's push get the push of a missed call (in
  the browser with `as_fax`, so the notification says it sounded like a fax machine); the
  fax's own answer does not end that push, its end decides (`FaxDiverted`, `MissedAsFax` on the
  live call).

The phones' own call lists do not show it: a desk phone, and the SIP stack of the phone app, got
the cancel with "answered elsewhere" (`Reason: SIP;cause=200`) while the outcome was not known yet,
and keep no missed call. NeoPBX's lists, the badge and the pushes above are where such a call shows.
A plain cancel would instead leave a missed call on every phone for every fax that arrives on a
listening number, the common case, so the cancel stays as it is (decision P111).

The same holds for a call the detection takes from a voicemail box while the caller hears its
greeting or leaves a message (`engine.ForAPerson`): the message is discarded
([below](#fax-calls-are-not-recorded)), and when no page began the call is a missed call. It counts
for the extension the call was for, so the box's person sees it when the call came to the box from
their extension (busy, not answered, forwarded). A call that had no person as its target (a number
whose destination is the person's box, also through a call flow, a voice menu or a ring group)
becomes the missed call of the box's extension: `ForAPerson` names it, and the engine makes the
person the call's whole target (`to_extension_id`, `to_extension` and `to_name`) when the call ends
missed, so the call log does not show a ring group's name with the person's extension. A shared box names nobody: its members get no missed
call, as the members of a ring group or a queue get none for a call nobody answered; such a call
shows in the call log with `missed_as_fax`.

A fax whose first page began is no missed call, also when that page broke off or later pages
failed: it is a failed or incomplete fax in the box instead ([A call that is no fax](#a-call-that-is-no-fax)).
A call the detection took before any phone rang or a box took it (a menu's greeting, a queue with no agent offered, a
line without a default destination) is nobody's missed call. A queue counts such a caller in none of
its figures, and the agents' offers it stopped as no missed offer, whatever the fax brings: a fax
machine took the place, and the queue hands the caller on before the fax's result is known. Ring
group figures leave it out the same way. The call log's `missed_as_fax` is where a wrongly
detected caller shows; such a call has `kind` `voice`, and the call reports count it as a missed
call ([reports.md](reports.md)).

### A call that is no fax

A call answered as a fax shows as a fax only once its first page began: the fax machines agreed
how to send (the manager's `FAXSession`, [What Asterisk reports](#what-asterisk-reports-while-a-fax-runs))
or a page arrived. Until then nobody sees it, and one call ends as one of two things:

| How it ended | The box | The call |
|---|---|---|
| No page began (the call only sounded like a fax, the machines never agreed, the caller hung up) | nothing | a missed call for the phones that rang (`missed_as_fax`), else a call of `kind` `fax` with no fax |
| A page began | the fax: `received`, `incomplete` when pages are missing, `failed` with its reason when none arrived whole | a fax call, no missed call |

The server writes the fax's row when the call is answered, so a restart keeps its box, with the
status `connecting`, which no list, route, live event or webhook shows. The row becomes `receiving`
at the first page and goes when the call ends with none. Without the manager interface
(`NEOPBX_ASTERISK_AMI_PORT=0`) the server learns of a page only from the result, so a fax that broke
off before its first page arrived whole leaves no fax there.

The detection lists answer, for each number and line, what the line's last 20 inbound calls were
for (`last_calls`, `last_calls_matched`, `last_calls_unmatched`). The switch on a number's page
says in one line when none of them reached the number while some were for no entered number, and
the switch on a line's page when they all matched an entered number, so the line never listened. Both mean the called number arrives
somewhere the line does not read, or a number of a block is not entered
([lines.md](lines.md#where-the-called-number-arrives)).

### New numbers

The setting `detect_new_numbers` says which numbers listen from the moment they are entered (through
the API, the console, a range or a new line's numbers, `fax.NewNumbers` in the transaction of the
numbers): `all` (every one), `direct` (one that leads straight to a person) or `off`. The box is the
one the switch without `box_id` picks, and the audit log names the server (`fax_detection.set` with
`new_number`), once per box: a range of numbers into one box is one entry with its `first`, `last`
and `dids`. A range is done in a few statements, so 1,000 numbers take as long with the setting
`all` as with `off`. The
switch of the number turns it off, and it stays off. Numbers entered before are never changed by
the setting. A new server has `all` (decision P104, `fax.DefaultDetectNewNumbers`); a server updated
from before has `off` after migration 0063, so its numbers entered after the update behave as before
until an admin changes the setting.

The answers of a number (`GET/POST /api/dids`, `GET/PATCH /api/dids/{id}`, `POST /api/dids/range`)
carry `fax_detection`: the box it listens into (`box_id`, `box_name`), or null, so a page can say
where the number is that it takes faxes too.

### A person's numbers

`GET/PUT/DELETE /api/users/{id}/fax` (#1300) work on every entered number that leads straight to a
person's extension at once: `PUT` lets all of them listen into the person's own box, `DELETE` stops
them and keeps the box and its faxes, `GET` says for each whether it listens. The numbers need
`number.edit` in their departments, all of them or the request is refused
(`fax_numbers_not_covered`, 403), and the box is one the request may see. A person whose extension is
in no department `number.view` reaches answers 404; one without an extension
`fax_person_no_extension`, one without such a number `fax_no_direct_number` (409). The CLI has them as
`neopbx users fax`, `fax-on` and `fax-off`.

Who may change it:

| Detection on | Seen with | Changed with |
|---|---|---|
| A number | `number.view` in the number's department | `number.edit` in the number's department |
| A line | `number.view` in every department that may use the line | `number.edit` in every department that may use the line |

A line carries the calls of every department it is assigned to, so a department admin of a shared
line cannot send the other departments' faxes into a box of their own: the server refuses with
`fax_line_not_covered` (403). A line assigned to no department (open to every department in
single-company mode, to none in multi-company mode) needs the permission for all departments. The
box is one the person reaches (the table under [Fax boxes](#fax-boxes)); in multi-company mode it must
be of the number's department, or of a department the line is assigned to. The engine checks the
line's departments again on every call, so a box whose department was taken off the line stops
taking its faxes.

## Take as fax

A person who answers a call and hears a fax machine takes it as a fax: `POST /api/calls/{id}/fax`
(`neopbx calls fax <id> --yes`). The other party's fax is received into the person's own fax box,
their box of the kind `user` (the automatic one first), which the server makes when it is missing,
and the person's side of the call ends (`Engine.TakeAsFax`). The fax shows in the box like any
received fax.

- Only a party of the call does it, for their own call: the route takes no extension, and someone
  who is not on the call gets 404 (`call_not_found`), or `call_party_not_found` when they see the
  call but take no part in it.
- The call must be answered and of two (`call_not_answered`, `call_has_three_parties`), and the
  other party must come from outside: another extension's device is no fax machine
  (`call_not_faxable`).
- An emergency call stays with the person who made it (409 `call_is_emergency`).
- Every person with an extension has a box of their own. `fax_own_box_missing` (409) is left for an
  extension without a person, which cannot take part in this route.
- The call log keeps the person as the one who answered; their talk segment ends with
  `taken_as_fax` and the `fax` segment follows. The audit log names `call.taken_as_fax` with the
  extension and the box.

A calling fax machine waits only so long for the answering one. The carrier simulator's fax peer
(spandsp) waits 60 seconds from the answer: taken 10, 25, 30, 32, 36, 40 and 50 seconds after the
answer the fax arrived whole, taken 60 seconds after it the fax machine had already given up ("the
call dropped prematurely"; measured twice, on 11 and 12 December 2026). Fax machines that follow
T.30's timer T1 give up after 35 ± 5 seconds, so take a fax within about 30 seconds of the answer.
The test `TestAFaxTakenHalfAMinuteAfterTheAnswerStillArrives` repeats the measurement by hand
([call-tests.md](call-tests.md#the-take-as-fax-timing)).

## Fax calls are not recorded

A call becomes a fax when its fax machine is detected, when a person takes it as a fax, and when it
reaches a fax box another way (a number, an inbound rule or a menu key that sends it there). From
that moment (decision P106):

- A recording that runs stops, before the engine hands the call to the fax helper, and what was
  recorded before stays: it is kept and shown like any recording of the same rule, with its
  retention, and transcribed only when that rule transcribes the call. Its segment in the call log
  ends with `fax`. Nothing of the fax itself is in it: the recording stopped before the fax
  started, and its file ends at that moment (with a second to spare for the clocks) also when
  Asterisk stopped the tracks late. A conversation that a person takes as a fax keeps the conversation up to the take.
- A call the detection takes before anyone answered has no call recording: call recording starts
  only once two parties talk in the call's bridge, whatever the rule.
- What records the caller while the call listens keeps nothing when the tone takes the call: a
  voicemail message being recorded or reviewed (no message in the box, no mail, no push, no
  transcript, no unread count), a call flow's record step (the flow takes no "recorded" and mails
  nothing), a voice mailbox greeting recorded in the dial-in menu, and the name a caller records for
  a conference room. Each recording is cancelled and its file removed from Asterisk's recording
  folder (`Call.DiscardRecording`): Asterisk ends and stores a recording itself when the channel
  jumps to the fax extension, so the stored file is removed, and once more two seconds later in
  case Asterisk stored it after the first removal (a race not seen in the tests). Voice menus, queues and
  the meeting dial-in record no caller. "Take as fax" needs an answered call of two, so no message
  of the call is being recorded when a person presses it.
- The message is discarded also when no page arrives. A fax machine that fails before its first
  page and a person whose voice or music the detection took for a calling tone look the same to
  the engine, so a message kept aside until the fax's end would sometimes keep a fax's tones. The
  call is a missed call instead ([above](#a-detected-fax-that-brings-no-page-is-a-missed-call)).
- No recording starts again, by rule or on demand, and nobody listens in, whispers or barges: the
  sessions that listened in end.
- Hold, resume, transfer, join, merge, recording control and listening in are refused with
  `call_is_fax` (409, "This call is a fax. You can only end it."). Ending it stays possible.

## Sending

`POST /api/faxes` takes a multipart form: `box_id`, `number`, `recipient_name`, `subject`, `cover`,
`note` and `file`. Without `box_id` the fax goes out from the sender's own box. Several `file` parts
(at most 20) become one fax, their pages in the order of the form; the size and page limits count
them together. The server:

1. Checks the box, the sender's extension and the number, and refuses before any dialling, each
   with a reason the sender can act on:

   | Code (422) | The number is |
   |---|---|
   | `fax_recipient_invalid` | no number |
   | `fax_recipient_emergency` | an emergency number |
   | `fax_recipient_help_line` | a help line (decision P86: its number is kept nowhere) |
   | `fax_recipient_own_box` | the box's own internal number |
   | `fax_recipient_internal` | an internal number that is no fax box (an extension, a group, a queue) |
   | `fax_number_not_allowed` | one the sender's outbound rules, call barring, blocked or refused ranges keep them from dialling |
   | `fax_number_unreachable` | one no outbound rule covers, or one that does not exist |

   The last two come from the routing of the sender's extension, run without dialling
   (`Engine.CheckFax`, as for mail to fax); without the phone system running the fax waits in the
   queue as before. The internal number of another box delivers the fax straight into that box
   without a call (`fax.sent_internal`).
2. Converts the upload (`document.FromUpload`): PNG, JPEG, GIF, WebP, BMP and TIFF are decoded in Go,
   scaled to the fax width at fine or normal resolution and dithered to black and white. PDFs are
   drawn by poppler's `pdftoppm` in a child process under limits (below). The file is refused when
   it is larger than the setting (`fax_upload_too_large`, 413), has more pages than the setting or a
   page too large (`fax_upload_too_many_pages`, 413), is no format the server reads
   (`fax_upload_unsupported`, 415) or cannot be read (`fax_upload_corrupt`, 422).
3. Draws the cover page from the template when asked, with the sender's name, company, fax number,
   the recipient, the date, the page count, the subject and the note.
4. Writes `fax.tif` (MH, the coding every fax machine reads) and `fax.pdf` into the media folder and
   queues the row with status `queued` (`fax.queued`).

Two uploads are turned into pages at a time, and one per account with all its sessions and API
tokens (an admin signed in as someone uses the admin's turn), so one person's large files cannot
hold every turn; another upload waits up to 30 seconds for its turn and is then refused with
`fax_busy` (503, `Retry-After`); the preview and mail to fax wait for the same turn. A conversion
takes at most two minutes and 15 seconds for each page `max_pages` allows (14.5 minutes for 50
pages, 52 for 200), and one picture or one PDF page at most a minute, or the file is refused as
`fax_upload_too_many_pages`. When the request is gone, its conversion ends. A TIFF whose strips add
up to more than the file is refused as `fax_upload_corrupt`. A person sends at
most `max_faxes_per_10_minutes` faxes (30 by default) in 10 minutes from the console or the API
(`fax_rate_limited`, 429, `Retry-After`); mail to fax has its own limit. Only a fax the server takes
counts, in the same transaction that stores it, so a refused number or file uses up nothing. The
count is per account with all its sessions and tokens (an admin signed in as someone uses their
own), kept in the database (`fax_send_counts`, migration 0066) like the forwards per hour, so a
restart or a second server process does not start it afresh. Ten minutes start with a person's
first counted fax.

The queue runs two faxes at a time. Before each try it checks that the sender may still send from
the box: their account is active, and they read the box or, for a department or shared box, hold
`fax.send` with `fax.view` or `fax.edit` in its department. A fax whose sender was disabled or lost the box since fails with
`sender_left` and no call is made. Otherwise the engine places the call over the sender's outbound
rules (`Engine.SendFax`), exactly as a call from the sender's extension would go: the rules, the
trunks' failover, the barring and blocked numbers apply.

What the fax goes out as is the box's where it has a value, else worked out at each try, so a
changed number or company name is followed:

| | From |
|---|---|
| Caller ID | The box's `fax_number`; else the entered number whose faxes arrive in the box (one that points at it, else one whose detection sends to it); else the sender's number: the entered number that leads straight to their extension, else their extension's outbound caller ID; else what the extension's calls send. The box's own number goes before one an outbound rule sets, on a line that has it, since an answer goes to the number it sees (#2642); on any other line, and for the sender's number, the rule decides. In multi-company mode the number must be the box's company's |
| Station ID | The box's `station_id`, else the caller ID |
| Page header | The box's `header`, else the company's name: in multi-company mode the box's department, else the default department, in plain ASCII (marks dropped, ß as ss) and at most 50 characters |

The cover page takes the same caller ID and company name. The
channel is originated straight into the helper context `neopbx-fax-send` (ARI's one-step originate
with a dialplan target), which runs `SendFAX` and returns the result like the receive helper.

A fax whose try failed for a reason that may pass (busy, no answer, an unreachable number, a dropped
line, machines that could not agree, [Reasons](#reasons)) is tried again after the retry minutes,
up to the attempts of the settings (`fax.retry_scheduled`). A fax that went out is `sent` and its
TIFF is removed; the PDF stays. One that ran out of attempts or failed for a reason that does not
pass (no fax machine, a refused number) is `failed` (`fax.send_failed`) and keeps its TIFF, so
`POST /api/faxes/{id}/retry` can send it again. `POST /api/faxes/{id}/cancel` stops a fax at every
step before its last page is out ([Cancel](#cancel)); cancelling, sending again and deleting a fax
in the queue or being sent need the right to send from its box. The sender gets a delivery report by mail with
the pages that went out and, for a fax that failed, the reason in words; the console shows the
stage, the page, the tries and the next try ([Progress](#progress)).

### The preview

`POST /api/faxes/preview` takes the form of sending plus `width` and answers the pages as the
recipient gets them, cover page included, as PNG pictures in data URLs (`pages`, `width`,
`images`). It asks what sending asks of the box (a token needs `fax.send`), runs the same checks and
refusals (`prepare` in `fax/send.go` is shared) and stores and queues nothing. Only two previews are
made at once on the server and one per account, with all its sessions and API tokens together (an
admin signed in as someone counts as the admin); one that waits longer than 20 seconds
answers 503 `fax_pages_busy`, or 429 `fax_pages_yours` when the same account's other preview kept it
waiting, both with `Retry-After`. The web caller asks for one after every change in its sender, so a refusal shows
before the person presses Send.

### Drawing PDFs

PDF is too large a format to parse safely in the server, so uploads are drawn by poppler-utils
(`pdfinfo`, `pdftoppm`), which the Docker image and the native installer install. The server runs
them through itself (`neopbx-server fax-limited-exec`, `document.Poppler`), which sets resource
limits before it starts the tool: address space, CPU time, file size and no core files, with an
empty environment, a private temporary folder and a timeout. A PDF that breaks a limit is refused as
corrupt. Without poppler-utils, `GET /api/fax/limits` says `pdf: false`, the console offers only
images and a PDF upload is refused with `fax_pdf_unsupported`.

## Progress

Every fax, sent or received, has a stage that the API, the live events, the webhooks, the CLI and
MCP share, so the console, the web caller and the apps draw the same thing from the same data. The
code is `fax/progress.go` (the model and where it goes) and `engine/faxprogress.go` (what the call
knows).

### The model

A fax as `GET /api/faxes/{id}` answers it (`Fax` in openapi.json) carries:

| Member | What it holds |
|---|---|
| `status` | What the store keeps: `queued`, `sending`, `sent`, `receiving`, `received`, `failed`, `cancelled` |
| `stage` | How far it got, below |
| `pages` | The fax's page count: a sent fax's document; for a received fax the pages that arrived (while it runs, those that arrived whole) |
| `pages_done` | The pages that went over the line whole. A fax that failed or was cancelled keeps here the pages that went out before |
| `page` | The page going over now, 1 for the first; 0 when none does. A sent fax's page never goes past `pages` |
| `page_elapsed_ms`, `page_estimate_ms` | How long that page is under way as the answer or message is made, and how long it takes in all ([Movement within a page](#movement-within-a-page)); 0 while no page goes over |
| `left_ms` | About how long a sent fax still takes, 0 when that is not known |
| `rate_bps`, `t38`, `ecm` | The speed the machines agreed on (0 before they did), whether it runs over T.38, whether error correction is on |
| `attempts`, `max_attempts`, `next_attempt_at` | The tries made so far, the tries allowed, when the next try starts |
| `error` | The reason it failed or waits for a retry, from the list below; empty otherwise |
| `detail` | Asterisk's own word for it (`The call dropped prematurely`, `BUSY`), for support; never shown as the reason |

The stages, in the order a fax goes through them:

| `stage` | `status` | When |
|---|---|---|
| `queued` | `queued` | A fax to send waits for its first try, or was sent again by hand |
| `retry_wait` | `queued` | A try failed for `error`; the next starts at `next_attempt_at` and is try `attempts + 1` of `max_attempts` |
| `dialling` | `sending` | Its call is placed and rings |
| `connected` | `sending` | The call is answered and the fax machines negotiate. A received fax is not shown yet ([A call that is no fax](#a-call-that-is-no-fax)) |
| `sending`, `receiving` | `sending`, `receiving` | Pages go over: `page` is the page now, `pages_done` the pages before |
| `done` | `sent`, `received` | Sent or received whole. A received fax that lost pages is `done` with `error` `incomplete` |
| `failed` | `failed` | It ended without the fax: `error` says why |
| `cancelled` | `cancelled` | A person stopped it; `pages_done` went out before |

"Busy, trying again at 14:05 (2 of 3)" is drawn from the data alone: `error` `busy`,
`next_attempt_at` 14:05 in the reader's time zone, `attempts + 1` = 2 and `max_attempts` = 3. A
sent fax always knows its page count, so "Sending page 3 of 7" is `page` and `pages`; a received fax
knows only the pages that arrived, so "Receiving page 3" is `page` alone. The language files have
the words: `fax.stage.<stage>`, `fax.progress.page_of`, `fax.progress.page`,
`fax.progress.retry_at` and `fax.error.<reason>` (`line_dropped` takes `{page}`, which is
`pages_done + 1`).

### Movement within a page

Asterisk says when a page is over and nothing about how far it got. So the engine works out how long
the page should take when it begins (`engine/faxpace.go`), and the clients draw the movement. The
numbers change only with a page or the speed, so they cost no message of their own.

- **A sent page:** its size on the line at the agreed speed. The fax service counts the bits of each
  page in the background as the fax starts (`ccitt.PageBits`): T.6 with error correction, T.4
  without. A page takes 1.06 times its bits over the speed, 3.7 seconds for the training and the
  confirmation around it (again for every 64 KiB with error correction), and the first page 7 seconds
  more. From the second page on, the time the pages before took corrects the estimate.
- **A received page:** the time the pages before it took, at today's speed; the first counts as a full
  page of text. Nobody knows how many pages come, so `left_ms` stays 0.
- **A change of speed within a page:** the page goes on from the share it had, with the rest at the new
  speed.

A client counts from the moment the answer or message came, on its own steady clock, so a wrong clock on
either side changes nothing. The page moves evenly up to 85 % of its estimate, then slower and slower,
and never ends before the server says that it is over. The web app (`web-ui/src/lib/fax/pace.ts`) and the
apps (`apps/mobile/lib/features/fax/fax_pace.dart`) draw the same from the same table of tests. The time
left shows in rough words, from "about 3 minutes left" to "a few seconds left".

Measured with a real Asterisk and the carrier simulator's fax peer, time left named at the start of the
first page against the time the fax took:

| Fax | Speed | Named | Took |
|---|---|---|---|
| 4 full pages, audio | 14400 | 110 s | 108 s |
| 4 short pages, T.38 | 14400 | 40 s | 39 s |
| 1 full page, T.38 | 9600 | 54 s | 53 s |
| 4 short pages, audio | 9600 | 49 s | 47 s |
| 4 short pages, T.38 | 4800 | 75 s | 80 s |
| 1 short page, audio | 4800 | 29 s | 28 s |

### Reasons

`error` is one of these codes, each with the text `fax.error.<code>`. The refusals of a number are
the same words as the API's refusals before a fax is queued ([Sending](#sending)), without `fax_`,
and use their texts `api_errors.fax_<code>`: a number is refused with one name, whether at sending
or when the queue dials it (the rules may change in between). The delivery report mail says the
text, and the fax routes' answers carry it as `error_text` in the reader's language, which `neopbx
fax show` and `neopbx fax list` print next to the code.

| Code | Means | Tried again |
|---|---|---|
| `busy` | The far end was busy | yes |
| `no_answer` | Nobody answered | yes |
| `unavailable` | The number could not be reached | yes |
| `trunks_failed` | No line could take the call | yes |
| `call_limit` | A limit on the sender's outside calls refused it: too many at once, or the day's minutes are used up | yes |
| `number_not_allowed` | The sender's outbound rules, barring, blocked or refused ranges refuse the number (`detail` names which: `BARRED`, `BLOCKED`, `REFUSED`) | no |
| `number_unreachable` | No outbound rule covers the number, or it does not exist (`NO_ROUTE`, `UNKNOWN_NUMBER`) | no |
| `recipient_emergency`, `recipient_internal` | An emergency number; an internal number that is no fax box | no |
| `recipient_invalid` | No number, or another company's box in multi-company mode | no |
| `no_extension` | The sender has no extension any more | no |
| `not_a_fax` | The number answered, but no fax machine | no |
| `negotiation_failed` | The machines could not agree how to send | yes |
| `line_dropped` | The line dropped during the fax, at page `pages_done + 1` | yes |
| `transmission_failed` | Pages did not get through cleanly, even after the machines repeated them | yes |
| `document_error` | Asterisk could not read the fax's file | no |
| `timeout` | The fax ran longer than an hour | yes |
| `interrupted` | The server restarted before the fax's call was placed ([A restart while a fax runs](#a-restart-while-a-fax-runs)) | yes |
| `maybe_sent` | The server restarted after the fax's call was placed, and the call ended meanwhile: it may have reached the recipient, so it goes again only when a person sends it again | no |
| `fax_failed` | Anything else Asterisk reported; `detail` has its word | yes |
| `incomplete`, `no_pages`, `too_large` | Only for a received fax: not every page arrived, none arrived, too large to keep | |

Asterisk reports a failed fax as one of spandsp's T.30 texts (`Timed out waiting for initial
communication`, `The call dropped prematurely`, ...) or a word of res_fax (`HANGUP`, `FILE_ERROR`).
`fax.t30Reasons` maps every text the image's spandsp has to a code; a text it does not know is
`fax_failed` with the text in `detail`. Faxes from before the fixed list keep the codes they had
(`no_route`, `barred`, `blocked`, `unknown_number`, `hung_up`, `cancelled`, `failed`), which have
their texts too.

### Where it goes

- **The API:** every answer of a fax has its stage and page (`GET /api/faxes`, `GET /api/faxes/{id}`,
  and the answers of send, retry and cancel).
- **The console's socket** ([live-events.md](live-events.md#fax)): `fax.changed`, whose member
  `fax` names what happened (`event`) and carries the members of the model above, at each change: a
  new stage, a page, a retry, its end, and when it is read or deleted. A running fax goes out at
  most once a second; the newest state wins. It reaches who may see the fax over HTTP: the readers of
  its box (`liveReaders`: the person of a person's box, the members of a shared box, the members of
  a department's box's department) and `fax.view` or `fax.edit` in the box's department. The fax
  call itself goes out as `call.fax`, below.
- **The phone app's notifications** ([push-relay.md](push-relay.md)): a fax received wakes the
  phones of the people who read its box (`Readers`, the boxes the app's Fax view lists), a fax sent
  that went out or failed wakes the phone of the person who sent it (`Service.SetPush`,
  `fax/push.go`). The wake carries no sender; the app reads the fax under its session and says
  "New fax", or that the fax to a recipient went out or why it was not sent. A fax someone stopped
  and a fax received without a page wake nobody.
- **Webhooks** ([webhooks.md](webhooks.md)): `fax.received`, `fax.sent`, `fax.failed` and
  `fax.cancelled` at its end, `fax.progress` at each change of stage (dialling, connected, sending
  or receiving, waiting for a retry, queued again), and `fax.page` at the start of each page for
  whoever subscribes to it. Each carries the fax as the API answers it, for the box's department.
- **The CLI and MCP:** `neopbx fax list` shows the stage, the page and the reason;
  `neopbx fax show <id>` the whole fax; `neopbx fax show <id> --follow` prints a line at each
  change until the fax is done (exit 0), failed or cancelled (exit 1). MCP's fax tools answer the
  same data.

### Example: a fax sent that finds the line busy once

The settings allow 3 tries with 5 minutes between them. The `fax.changed` messages, shortened to
the members that change (each carries every member of the model; `box_id`, `department_id` and
`direction` stay the same):

```json
{"type": "fax.changed", "at": "2026-12-14T13:59:58.020Z", "fax": {"id": "41", "event": "queued", "status": "queued", "stage": "queued", "pages": 7, "pages_done": 0, "page": 0, "attempts": 0, "max_attempts": 3, "error": "", "next_attempt_at": "2026-12-14T13:59:58.000Z"}}
{"type": "fax.changed", "at": "2026-12-14T13:59:58.410Z", "fax": {"id": "41", "event": "sending", "status": "sending", "stage": "dialling", "attempts": 1}}
{"type": "fax.changed", "at": "2026-12-14T14:00:01.902Z", "fax": {"id": "41", "event": "retry_scheduled", "status": "queued", "stage": "retry_wait", "attempts": 1, "error": "busy", "next_attempt_at": "2026-12-14T14:05:01.900Z"}}
{"type": "fax.changed", "at": "2026-12-14T14:05:02.115Z", "fax": {"id": "41", "event": "sending", "status": "sending", "stage": "dialling", "attempts": 2, "error": "busy"}}
{"type": "fax.changed", "at": "2026-12-14T14:05:06.330Z", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "connected"}}
{"type": "fax.changed", "at": "2026-12-14T14:05:12.341Z", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 1, "pages_done": 0, "rate_bps": 14400, "t38": true}}
{"type": "fax.changed", "at": "2026-12-14T14:05:31.358Z", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 2, "pages_done": 1}}
...
{"type": "fax.changed", "at": "2026-12-14T14:07:20.104Z", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 7, "pages_done": 6}}
{"type": "fax.changed", "at": "2026-12-14T14:07:41.876Z", "fax": {"id": "41", "event": "sent", "status": "sent", "stage": "done", "page": 0, "pages_done": 7, "attempts": 2, "error": ""}}
```

The webhooks of the same fax, each with the fax as the API answers it: `fax.progress` (queued),
`fax.progress` (dialling), `fax.progress` (retry_wait), `fax.progress` (dialling), `fax.progress`
(connected), `fax.progress` (sending, page 1), `fax.page` for pages 2 to 7 when subscribed,
`fax.sent`. While the call runs, the socket also has `call.fax` messages of the call (below), one
per change of its fax.

### Example: a fax received

```json
{"type": "fax.changed", "at": "2026-12-14T09:12:09.518Z", "fax": {"id": "42", "direction": "in", "event": "receiving", "status": "receiving", "stage": "receiving", "page": 1, "pages": 0, "pages_done": 0, "rate_bps": 9600}}
{"type": "fax.changed", "at": "2026-12-14T09:12:44.522Z", "fax": {"id": "42", "event": "progress", "status": "receiving", "stage": "receiving", "page": 2, "pages": 1, "pages_done": 1}}
{"type": "fax.changed", "at": "2026-12-14T09:13:14.770Z", "fax": {"id": "42", "event": "received", "status": "received", "stage": "done", "page": 0, "pages": 2, "pages_done": 2}}
```

The fax shows from its first page, so an inbox shows it arriving; before, the machines negotiate
and nobody sees it ([A call that is no fax](#a-call-that-is-no-fax)). A received fax names its next
page three seconds after a page ended: after its last page Asterisk names a page that never comes
for about two seconds. Webhooks: `fax.progress` (receiving, page 1), `fax.page` (page 2) when
subscribed, `fax.received`. A received fax that broke
off is `fax.received` with `error` `incomplete` when pages arrived, `fax.failed` with `no_pages`
when none did.

### Cancel

`POST /api/faxes/{id}/cancel` (`neopbx fax cancel <id> --yes`) stops a fax at every step before its
last page is out: in the queue it is cancelled at once; while it dials the call is cancelled; once
answered, while the machines negotiate or mid-page, the call is hung up (`Engine.CancelFax`) and
the far end keeps the pages that went over whole. The fax ends `cancelled` with those pages in
`pages_done`, no retry follows and no delivery report goes out; the audit log has `fax.cancelled`
with the person, once per fax, written with the fax's end: a request repeated while the call ends
waits for the same end and writes no second entry, and a fax that ends `sent` or `failed` although
someone asked to stop it (its last page went out just then) has no `fax.cancelled` entry. The answer waits up to eight seconds for the call to end. A cancel that read
the fax in the queue just as the queue started it stops the running fax the same way. A fax whose
last page is out ends `sent`, and the cancel then answers that. "Send again"
(`POST /api/faxes/{id}/retry`) sends a failed or cancelled fax whole, with a new set of tries; it is
refused before anything is queued when the fax's sender could not send it at the next try
(`fax_no_extension` to the sender without an extension, `fax_sender_left` to anyone else). Cancelling
stays possible for them: it sends nothing. Deleting a fax that is being sent
stops it first as a cancel does, then deletes it; a call that has not ended after the eight seconds
keeps the fax, and the delete answers `fax_box_in_use`.

### A restart while a fax runs

The engine hands a fax's channel to res_fax in the dialplan, so a server that stops or restarts does
not stop the fax: Asterisk goes on sending or receiving. When it ends, the channel comes back into
the Stasis application with `fax-done`; a new engine that does not know the channel reads the
result from it, hangs it up and hands the result to the fax service (`Config.FaxReturned`,
`Service.Returned`), which finishes the fax as if nothing had happened. It makes no call of the
channel. That holds only while the server is back before the fax ends: the result lives in the
channel's variables, and a channel that ends while no Stasis application is registered hangs up and
takes it along. Asterisk keeps nothing else the server could read later (the spool has no result of
a fax sent).

When the server starts, it looks at the faxes a previous run left `sending` or `receiving`:

- one that Asterisk still runs (the manager's `FAXSessions` names its file) is followed there once a
  second (`fax/follow.go`), and shows its real stage, page and speed until its result comes back; a
  received one whose first page had not begun stays unseen. Its webhooks do not go out again;
- one Asterisk no longer runs had its call end while the server was down. A fax sent ends as it
  went when Asterisk kept its result: the fax helper writes it into Asterisk's database (family
  `neopbx-fax`, the fax's folder as the key, with the time), and the server reads it over the
  control socket, then removes it; one no fax took is removed after a day. While Asterisk does not
  answer there, the fax stays `sending`, up to an hour after its start. The database lives in
  `/var/lib/asterisk`, which the Docker and native installs keep across an update; the Helm chart
  does not, so there a recreated Asterisk loses it and the fax ends as below (#1554). Without a
  kept result, a fax sent whose call was
  placed may have reached the recipient, so it is not sent again on its own: it ends `failed` with
  `maybe_sent` ("The server restarted during this fax, so it may have reached the recipient"), the
  delivery report says so, and the person decides with "Send again". A fax sent whose call was never
  placed counts the try as `interrupted` and is tried again as its tries allow. The line between the
  two is the `call_id`: the queue stores the id of a try's call before it hands the call to the
  engine, and clears the id of an earlier try when the next one starts, so a fax with a `call_id`
  may have been dialled and one without was not. A fax received keeps the pages that arrived (`incomplete`) or fails with `no_pages`;
- without the manager interface the server cannot ask, and waits up to an hour, the longest a fax may
  run, before it finishes such a fax as above.

## A fax call in the call data

A call that became a fax says so wherever the API answers calls:

| Where | What |
|---|---|
| The live calls (`GET /api/calls/live`, the live events `call.*`, the supervisor's live calls, call control) | `kind` `fax` and `fax`: `box_id`, `direction` (`in`, `out`), `stage` (`dialling`, `connected`, `transferring`, `ended`), `page`, `pages_done`, `page_count` (a sent fax's, 0 for a received one), `rate_bps`, `t38` |
| A person's own calls (`GET /api/me/calls`) | the same `kind` and `fax` |
| The call log (`GET /api/calls`, `GET /api/calls/{id}`, the webhook `call.record`) | `kind` `fax` and `fax_box_id` |

No phone of a person is in a fax call, so it is nobody's call on the people's side: presence, the
people list of Supervisor > Live and the switchboard leave it out, a person whose fax goes out
stays idle and counts as free for their queues (the queue engine never counted the fax's trunk
legs), and a fax call never waits on the switchboard. The active calls show it as a fax.

Every other call has `kind` `voice` and `fax` null. A call is a fax call when it is received into a
box, when its fax machine is detected, when a person takes it as a fax, and from its first moment
when the server sends a fax (#1452). While the fax runs, each change of its fax (a page, the speed,
the stage) goes out as the live event `call.fax`, the call's whole snapshot like every call event;
webhooks do not get it.

In the journal a fax call has a segment of the kind `fax` with the box as its target. A received
fax's segment starts at the answer; a sent fax's covers the whole call from its dialling, with no
`ring` segment, and ends with the fax's result (`fax_done`, `fax_failed`, `fax_cancelled`) or the
call's outcome when it never connected (`busy`, `no_answer`, ...).

**Statistics:** a fax call counts as a fax, never as an answered, missed, abandoned or failed voice
call ([reports.md](reports.md)). The call reports have a column `faxes`; `calls`, the classes, the
directions, ring and talk times and a person's calls leave fax calls out. A queue counts no fax
machine that took a place as a caller, and its visit ends `fax`. The line reports (calls by line,
outbound rules, costs) count fax calls like any call, since they used the line. A call taken as a
fax whose fax then failed counts as a fax call, and its fax shows as failed in the box. A call the
detection took from ringing phones that brought no page is no fax call: it is a missed call
([A call that is no fax](#a-call-that-is-no-fax)).

**Recording:** nothing of a fax is recorded or transcribed, received or sent. A sent fax's call is a
fax call before it dials, so no recording rule starts for it. A conversation recorded before a
person took the call as a fax keeps its recording up to the take (decision P106), listed with the
call like any recording although the call says `kind` `fax`.

## What Asterisk reports while a fax runs

Measured against Asterisk 24.0.0 with res_fax_spandsp (the image of this repository) and the carrier
simulator's fax peer, with faxes of three and four pages over T.38 and as audio, sending and
receiving, by a probe that watched every source at once (`calls/faxcalls`, December 2026):

| Source | What it gives | When |
|---|---|---|
| Manager action `FAXSession` | `PageNumber` (the page going over now), `PagesTransmitted` or `PagesReceived` (pages done), `DataRate`, `ImageResolution` | While the fax runs, both ways, T.38 and audio. `ImageResolution` is `0x0` until the machines agreed (5 to 8 s after the start in the tests), the page count moves at each page's end. After the last page `PageNumber` names the page after the last for about two seconds, until the fax ends. Needs the manager class `call`. One action a second per fax, a few hundred bytes |
| Manager action `FAXSessions` | Each running fax's channel, session number, `G.711` or `T.38`, `send` or `receive`, file | While it runs; used to find a channel's session number once |
| CLI `fax show session <n>` | The same as `FAXSession` | While it runs; a CLI command per poll |
| `FAXOPT(pages)`, `FAXOPT(rate)` read through ARI | 0 and empty | The whole time the fax runs; right only once it ended |
| `FAXOPT(status)`, `FAXOPT(error)` through ARI | `FAILED`, `INIT_ERROR` for a moment at the start of every fax; for three seconds `FAILED`, `Channel Problems` while a received fax switches to T.38, although it goes on | Not usable while the fax runs |
| ARI `ChannelVarset` of `FAXMODE` | `audio`, then `T38` when the re-INVITE to T.38 is through (3.0 to 3.7 s after the start) | When it switches; free with the channel's events |
| Manager events `SendFAX`, `ReceiveFAX` | Pages transferred, rate, station ids | Once, at the end |
| Manager event `FAXStatus` | Nothing: res_fax sent none in any of the runs | |

The server reads `FAXSession` once a second for each running fax over its manager connection
(`asterisk/ami`, `FaxSessions`), and `FAXMODE` from the channel's events; the end comes from the
helper's result as before. The pages of the test faxes took 15 to 65 seconds each at 14400 bit/s,
so a poll a second sees every page. Without the manager interface (`NEOPBX_ASTERISK_AMI_PORT=0`) a fax
still has its stages, its speed and T.38 once it ended, but no page while it runs. What surprised us
is in the lead's list of Asterisk's faults (B12 to B14).

## Reading faxes in the web caller

The web caller's Fax tab reads faxes through the routes of the console and three of its own:

- `GET /api/faxes/{id}/pages/{page}?width=` answers one page as a PNG. Who may read the fax may see
  its pages. The stored PDF is drawn by the same limited child process as an upload
  (`document.Poppler.RasterizePage`: `pdfinfo` for the page count and that page's size, then
  `pdftoppm` for the one page), bounded to the fax's page count and page 200, pages of at most 40
  inches on a side, and widths of 120 to 1728 pixels drawn at the next of the steps 160, 320, 640,
  1200 and 1728. At most two pages are drawn at once on the server and one per account, with all
  its sessions and API tokens together (#1478), so one person who opens many pages at once leaves the other turn to everyone else.
  A page waits up to 20 seconds for its turns (then 503 `fax_pages_busy`, or 429 `fax_pages_yours`
  when it waited behind the same account's other page, both with `Retry-After`), and drawn pages
  stay in a cache of 48 MiB in memory, which forgets a fax's pages when the fax is deleted. So a
  reader that opens a fax of 50 pages draws one page at a time and none it saw before.
- A fax that is still coming in has pictures of the pages that arrived. Asterisk writes a page into its
  file in one piece when the page is over and counts it then, so a page is given out once it is counted
  and all its rows are there; one asked for in that very moment answers 503 `fax_pages_busy` with
  `Retry-After`. These pages need no poppler.
- Looking at a page does not mark a fax read, since the list shows first pages; opening the PDF
  (`/document`) does, and the web caller marks a fax read with `POST /api/faxes/{id}/read` when the
  person opens it. `POST /api/faxes/{id}/unread` makes a received fax unread again for everyone who
  reads its box.
- `POST /api/faxes/{id}/forward` with `{"to": [...]}` mails the fax as PDF. Where it may go is
  the setting `forward` (decision P109): any address (the default, since an office forwards faxes
  to customers and colleagues outside), only addresses whose domain is one of `forward_domains`
  exactly (else 422 `fax_forward_domain`, whose sentence names the domains), or nowhere (403
  `fax_forward_off`). `GET /api/fax/limits` answers `forward`, `forward_domains` and
  `forward_addresses`, so a page offers forwarding only where it works. Few at a time and few in
  an hour, so the fax server cannot spread mail: 1 to `forward_addresses` (5) plain addresses (each
  once, `fax_forward_invalid`), at most `forwards_per_hour` (20) forwards per person in their hour
  (`fax_forward_limited`, 429 with `Retry-After`), and only a fax up to the 10 MiB a fax mail
  attaches (`fax_forward_too_large`, 413). The count is one row per person in the database
  (`fax_forward_counts`, migration 0065), changed in one statement, so a restart or a second server
  process does not start it afresh and forwards at the same moment all count; the hour starts with
  a person's first forward, and the fax job deletes the rows of hours that are over. The mail names the person who forwarded it, in their language, and the audit log has
  `fax.forwarded` with the addresses. A session forwards what it may read; an API token needs
  `fax.send` as well, since the document leaves the system. An admin signed in as the person
  forwards nothing in their name (403 `not_while_impersonating`). Without mail settings the answer is
  409 `mail_not_configured`.

## In the console

Fax has one entry, Supervisor > Calls > Faxes (`/supervisor/calls/faxes`), for whoever holds
`fax.view` or `fax.edit`: the faxes of the boxes in reach and, with `fax.edit`, the boxes. A person's
own faxes are in the web caller's Fax tab (`/phone/fax`). The old addresses `/fax` and
`/admin/incoming-calls/fax` lead to the entry.

Its Faxes tab is the web caller's Fax tab in the console's frame: the same store, list row, reader,
progress and sender (`web-ui/src/lib/fax`), with the boxes in reach (`mine=false`) instead of the
boxes one reads oneself. Received and sent faxes are one list with a search and the box filter; on a
wide screen the opened fax is beside the list. `fax.changed` moves a running fax's meter and brings
new faxes in; after a lost connection the list loads again. While a fax runs, the opened fax marks the pages that
are over and moves with the one going. The opened fax's actions (Stop, Send again, Answer by fax, the PDF, forward by mail,
mark unread, delete) are the console's own (`supervisor/calls/faxes/FaxDetail.svelte`); the shared
parts take their sizes inside an element with the class `np-shared`. The sender also shows the
person's address for mail to fax when that is on.

A fax call looks like a fax wherever the console shows calls (`web-ui/src/lib/fax/calls.ts`): on the
live board it has the fax mark and the word Fax, the box and the direction ("From Office fax") and,
while it runs, the page ("Page 3 of 10"), the bar and the time left (`FaxCallPace.svelte`, also on the
web caller's call screen); it offers only End, since the server refuses holding,
moving, parking and listening in on a fax. The call logs show the fax mark and the box in place of
the direction, and a call that only sounded like a fax machine (`missed_as_fax`) as "Missed call,
sounded like a fax machine". The call reports' column Faxes comes from the server.

Receiving is switched where the number is, at once and without a dialog, with one switch that has
the same label everywhere and says under it that it applies at once:

| Where | Switch | Route |
|---|---|---|
| A number's page | This number also takes faxes, under the heading Fax apart from the path and its Save; the line under it names the box the server picked, and Change picks another | `PUT/DELETE /api/fax/detection/{did}` |
| The number list | The fax mark on a number that takes faxes; Takes faxes in its row menu, ticked or not, turns it on or off | the same |
| A line's page | Calls for numbers not entered here also take faxes, into the own box of the line's first department (else the default department's) | `PUT/DELETE /api/fax/detection/lines/{trunk}` |
| A person's page | Takes faxes on their number (numbers), shown when the person has a number that leads straight to them, with the numbers it covers | `PUT/DELETE /api/users/{id}/fax` |

The Boxes tab lists each box with who reads it (a person's or a department's own box says so) and
the numbers and lines whose faxes arrive in it: department and team boxes first, the people's own
boxes (one per person) behind one row that shows them, and a search that finds a person's box by
their name. The box filter of the Faxes tab and Change on a switch use the same order; Change
offers the box in use first and a person's box only through its search. The box form asks for a name and who reads it;
the fax number, the mail addresses, the internal number, the station ID and the page header are
under More, each showing as placeholder what it uses when left empty. An automatic box cannot be
deleted or given away, and its form says so in place of Delete. Sending offers the boxes of
`sendable=true`, so a person's own box is never offered to a colleague.

Settings > Mail and fax shows on top what admins change: which new numbers take faxes
(`detect_new_numbers`, with what that costs a caller), how long faxes are kept and the cover page
text. Mail to fax and Advanced are closed; the head of Advanced names the settings in it that are
not at their default (`notDefault` in `fax-values.ts`), so a changed one shows without opening it.

## Files

```
<media>/fax/<token>/fax.pdf    every fax with pages, as the console shows and mails it
<media>/fax/<token>/fax.tif    a fax to send, until it is sent
<spool>/fax/<token>.tif        a fax Asterisk is receiving, until the server read it
```

Asterisk writes into `<spool>/fax`, which has Asterisk's group and the mode 2770 (the Docker
entrypoint and the native installer make it), so the server reads and removes the files through the
group. The media folder is the server's; Asterisk reads `fax.tif` through its group. The backup
registry has the item `faxes` (group `fax`, optional), so a backup holds the files next to the rows,
and an admin can leave them out to keep backups small.

Faxes older than the retention days (default 365, 0 keeps them) are deleted with their files by the
job `fax` once an hour.

### Archive

`archive_target_id` names a backup target (a folder, an SFTP server or S3 storage, with the login
the backup part keeps); empty for none. Changing it needs `backup.view` from a system role besides
`server.config`. Once an hour the job `fax archive` copies the PDF of each fax received or sent that
ended `archive_after_days` ago (0 at the next run) into `fax/<server id>/` on the target, as
`fax-<time>-<in or out>-box<id>-<random>.pdf`. The name holds no number and nothing a sender or a
file says. The fax stays on the server. A fax that failed, was cancelled or waits in the queue gets
no copy. The copies are plain PDF files: the target's own access rules are their only protection.
In multi-company mode there is one archive for the server, as with backups: the faxes of every
company go to the same target, and only system roles choose it or read its state.

- A fax that cannot be copied stays, the others are copied, and the next run tries it again.
- While the target does not hold the copies the server expects, no copy counts as removed and none is made
  there, and Admin home says so. Switching the archive off or moving it takes a signed-in person, and the
  audit log has the number of faxes that get no copy ([voicemail.md](voicemail.md#archive)).
  `archive` in the settings' answer says when the last run was, whether it failed, why (the error
  itself only for `backup.view` from a system role) and how many faxes wait and have no copy at all. The settings page
  shows the error, and Admin home lists **Faxes are not being archived**.
- A fax somebody deletes takes its copy with it, also when the target does not answer at that
  moment: the table `fax_archive_removals` keeps what is still to remove. So do the faxes of a
  deleted box or account. A copy the last run could not remove shows on the settings page with the
  reason (`copies_not_removed` and `removal_error` in `archive`), also after the archive is switched
  off, and every run tries it again.
- A fax `retention_days` deletes takes its copy too, unless `archive_keep` is on. Fewer days, or
  switching it off, take a signed-in person ([reports.md](reports.md#retention)). Then the copies
  stay on the target, and a fax waits past its time until it has its copy.
  One whose document is missing on the server never gets one: it goes at its time.
- Nothing goes for its age while the drive with the files is away. The server writes the file
  `.neopbx-files` into the folder `fax` once and looks for it before the retention runs. In a
  folder without it, the oldest of the documents the database names and most of the 100 oldest have to be
  there, and all 100 once the server has written the file before: then it is written, which is also how
  an install from before gets it. Else the drive counts as away, also when something new has made the
  folder again on the empty mount point, and Admin home says so. When the files are lost for good, or a
  backup without them was restored, create an empty file `.neopbx-files` in that folder: then what is
  past its age goes again. Before you mount a drive over a folder that has the file, empty the folder,
  or the server cannot tell when the drive is away.
- Faxes that come or are sent while that drive is away wait in `fax-waiting` in the data folder
  (`fax/waiting.go`, #2888), as voicemail does ([voicemail.md](voicemail.md#archive)): they open, are mailed,
  archived and deleted there, and the server moves them once the drive is back. While the server's own disk is
  full a fax being received stays with Asterisk and is taken in later.
- A fax whose document is gone from the server opens from its copy (`fax/fromcopy.go`, #2903), when the
  copy's name has the box's id and the fax's token and the copy has the size and the SHA-256 of the document.
- The archive's target cannot be deleted (409 `backup_target_used_by_fax_archive`). A target the
  archive no longer writes to can, and then the copies on it stay there: NeoPBX cannot remove them
  any more.

A run writes `fax.archived` with the count for each box. The job is separate from the queue, so a
slow target holds up no fax. Voicemail uses the same mechanism (`backup/copies`,
[voicemail.md](voicemail.md#archive)).

## Printing

A fax box can print each fax it receives. The fax stays in the box and goes out by mail as before. The
code is `fax/printers.go` (the printers), `fax/prints.go` (the queue), `fax/paper` (the pages on paper) and
`ipp` (the protocol, shared with the desktop app's own printer in `faxprinter`).

### Printers

An administrator sets printers up under Settings, Mail and fax, Printers (`server.config`, step-up for
sessions). A box only picks one of them, so somebody who may edit boxes never says where the server
sends a fax: with `fax.edit` alone, `GET /api/fax/printers` answers no address. In multi-company mode a
printer is for one department or for all.

The server speaks IPP and IPPS (IPP Everywhere, AirPrint). **Name or IP address** is enough: it tries
IPPS on port 631, IPP on 631, HTTPS on 443 and HTTP on 80, with the usual paths (`/ipp/print` first).
A whole address (`ipps://printer.example.com/ipp/print`) is tried as it is. A printer without encryption is
shown without `ipp://` unless somebody entered it so. When a printer refuses the name
it was reached by with HTTP 400, as CUPS does for an alias, the request names its IP address instead.

`GET /api/fax/printers/found` asks the server's networks for printers (DNS-SD, `_ipp._tcp` and
`_ipps._tcp`). It finds none where the network carries no such announcements: in a data centre, across
routers, or from a Docker container on a bridge network. Then enter the address.

What the server allows itself:

- It connects only to addresses entered here. Link-local, multicast and unspecified addresses are refused,
  also when a name leads there. On the server itself it connects only to port 631, for a CUPS on it
  (`fax_printer_local_port`). Redirects are not followed.
- The first certificate a printer shows is trusted, since nearly every printer signs its own. With another
  one (another public key that no known authority vouches for) nothing is sent, the printer says so, and
  **Trust new certificate** pins the new one.
- A password is kept sealed with the server secret, answered nowhere, and sent only to the printer it was
  entered for: another address or user name needs it again. Digest is preferred to Basic.
  Without encryption the server gives neither (`fax_printer_plain_login`), unless the address was entered
  with `ipp://` or `http://`.
- A printer's answer is untrusted: at most 2 MiB, bounded in attributes and depth, with time limits. Its
  texts are cut to one line without control characters.

### Through a computer

A server in a data centre does not reach the printer in the office. There the desktop app of a computer that
does prints for it: **Print received faxes on this computer's printers** in the app's settings under Fax, off by
default. Only an account that may change the fax settings (`server.config`) or edits fax boxes (`fax.edit`)
sees the switch. The computer's printers then stand among the others with the computer's name, and a box
picks one of them. While the app is closed or the computer is off, the fax waits.

Whoever uses that computer gets the pages of the boxes that print on it. In multi-company mode the
printers of an account without `server.config` are for its own department.

The protocol is one request, `PUT /api/fax/computers/{computer}`, once a minute and whenever the live message
`fax.print_waiting` says that a fax waits (`fax/computers.go`):

1. The app names the computer, its printers and how far the jobs are that it holds.
2. The answer lists the jobs it has not reported yet, one for each printer. They stay in every answer until the
   app reports them, so a lost answer loses nothing.
3. The app gets the document (`GET .../jobs/{job}/document`, only for the account and the computer that got the
   job) and hands it to the program `neopbx-fax-printer paper-print`.

The answer also names jobs to drop: the fax was deleted, or is printed elsewhere. The app sends the jobs of its
journal without an end with each report, so this reaches a job too that the computer's print system has while the
app was started anew. `neopbx-fax-printer paper-drop` takes the job back from the print system. The program notes
such a job as `unsure`, unless the print system says that it never began with it. Looking at another phone system
in the app drops nothing.

A job whose document the server refuses three times, or that fails ten times on the way, ends as failed, so the
faxes behind it get their turn.

The program writes a job's number, its printer and how it ended into a journal in the app's folder, before the
computer's print system gets the pages (`faxprinter/local.go`). The journal has no pages; the print system keeps
its own copy of them in its spool until the job is printed or deleted, and longer where the computer is set to
keep printed jobs. A job that comes again is followed and not given to the print system a second time, also after
the app or the computer stopped in the middle, or when two programs run at once. The job's id has a random part,
since another phone system, or this one after a restore, gives the number again. Three tries that end the program
end the job. The computer's id lives beside the journal: a computer without its journal is a new one, and what the
old one had waits as on a computer that is off. On Linux and macOS the program prints through CUPS with the client
the server uses (`faxprinter/local_cups.go`), on Windows it draws the pages with GDI into the print spooler
(`faxprinter/local_windows.go`). It offers neither NeoPBX Fax itself nor printers that write files, and prints
only on printers it offers. On Windows the spooler is told to keep the job, so a printed one is told from one
somebody deleted from the queue; where it cannot, and where the program ended in the middle of a job, the fax is
`unsure`.

A computer that has not reported for three minutes counts as off (`computer_off`), a printer it no longer has as
`missing`. After a day (`computer_gone`) Admin home links the fax, and whoever reads it chooses **Print on
another printer** ([Print by hand](#print-by-hand)): the old print ends as `unsure`, and the
computer drops it when it comes back. While another printer has the fax and its computer is not gone, that is
refused (409 `fax_still_printing`). Without that the fax waits for the two weeks every print has.

A printer an administrator deletes stays away: the app says so, and offers it again once the person there
switches the printers off and on. When the account of a computer is deleted, its printers stay with their boxes
as ones whose computer is off, the audit log has `fax_printer.computer_left`, and Admin home names them
(`fax_printer_left`) with a link to the box, until somebody picks another printer for it. Nobody takes them over:
each account has printers of its own at a computer, also under the same name, so a new person there gets a fax
only once somebody chose their printer. The switch in the app, the journal and the computer's id belong to one
phone system and one account there.

Which department a fax belongs to is checked when it is handed out and again when its document is fetched,
whatever the box or the request said before. A person who may no longer serve a box, since they changed company
or administer the server no more, loses it with the next report.

The server cannot reach these printers itself, so they have no address, no login and no test page here (409
`fax_printer_on_computer`). The Electron app has no such switch.

### On the paper

PDF when the printer takes it, else PWG raster, else Apple raster; a printer that says it takes PDF and
refuses it gets the next format. The pages come from the stored document dot for dot. Of A4 and Letter
the server takes the one that is loaded (`media-ready`), with both the one the fax's page fits on, else the
printer's own default. The page is made smaller where the paper or its edges need it and is never cut. One
more than a tenth longer than the paper goes over several sheets in its own size, each repeating the last
quarter of an inch of the one before. Where that takes more than 40 sheets, or the paper is hardly higher than what
repeats, the page goes on one sheet.
Every dot stays black or white, at 600 dpi where the printer has it. Copies (1 to 10) and both sides are
settings of the printer.

The document is made while it is sent, page by page and again for each copy, so a long fax takes no more
memory than a short one. A printer that wants its size first (HTTP 411) gets it.
It may take nothing for ten minutes, and 20 minutes plus one for each side in all.

### Every fax comes out once

The row in `fax_prints` is written in the transaction that stores the fax, and an index allows one print of
the box's own per fax. Each printer gets one fax at a time, in the order they arrived.

1. The server asks the printer how it is. While it stands still, nothing is sent.
2. It makes the job (Create-Job) and stores its number, then sends the document. A job without a document
   prints nothing, so a lost answer up to here costs nothing.
3. After a lost answer or a restart it asks the printer about the job before anything is sent again. A
   printer without Create-Job gets the job in one request, and the job is looked for by its name.
4. It follows the job until the printer reports it completed.

| `print.state` | Means |
|---|---|
| `waiting` | It waits for the printer; `reason` says why, empty when nothing is wrong |
| `sending`, `printing` | On its way to the printer; the printer has it |
| `printed` | The printer finished it, or forgot it without having been off since |
| `failed` | It did not come out: cancelled at the printer, broken off or not taken whole three times before a sheet, no format in common, a page that does not read, a printer its box may not use or does not print on any more, or nothing taken for two weeks |
| `unsure` | It may have come out: the printer was switched off with the job, broke it off after a sheet, lost the connection while it printed, or the server was restored from a backup made before. The server does not print it again by itself; a person looks and decides with **Print again** |
| `cancelled` | Its printer was deleted |

`reason` is `unreachable`, `no_paper`, `jam`, `no_toner`, `open`, `stopped`, `busy`, `login`, `login_plain`,
`certificate`, `not_a_printer`, `computer_off`, `computer_gone`, `missing`, `format`, `gave_up`, `cancelled_there`,
`no_document`, `too_late`, `box_changed` or `other_department`, each with the text
`fax.print.reason.<code>`.

A printer in trouble is tried again after 20 seconds at first and every 15 minutes later on, and at once when
the next fax arrives, somebody presses **Print**, or an administrator tests or changes the printer. Admin home
names it once faxes have waited for two minutes (`fax_printer_stopped`), also when the printer took a fax and
has not finished it half an hour after it went out. **Print** on a waiting fax moves it to the printer its box has now.

Each try is counted before the document is opened, so a fax that ends the server is given up after three, and
so is one the printer refuses each time; the next fax is printed then. A printer that is off, busy or refuses
the login costs no try, nor does a stop of the server. When nothing of a document left the server, the fax
waits again without a question to the printer.

When a box gets another printer, its waiting faxes go to the new one; without one they are not printed. In
multi-company mode the automatic box of a person who goes to another company loses a printer that belongs to
the old one (`fax_box.printer_cleared` in the audit log). A fax that arrives while its box may not use its
printer says so.

A deleted fax, also one the retention deletes, is not printed any more, and a job the printer already has is
cancelled there, as soon as the printer can be reached again.

### Print by hand

`POST /api/faxes/{id}/print` prints a fax, received or sent, on its box's printer, for whoever may read the
fax. One that waits or is being printed is not printed twice. The console, the web caller and the apps offer
it on an open fax whose box has a printer (`allowed.print`). A limited API token prints only with `fax.send`,
as it sends. Each person prints 20 faxes in five minutes (429 `fax_print_rate_limited`), so nobody empties a
printer's paper; what boxes print by themselves does not count.

`printer_id` prints it on another printer the box may use, also for whoever reads the fax without `fax.edit`,
since nobody else reads a person's own box. `GET /api/faxes/{id}/printers` lists those that can take it now, by
name only. A printer of another company is not in the list and answers as one that does not exist (404
`fax_printer_not_found`). **Print on another printer** is offered where the box may use more than one
(`allowed.pick_printer`), and says to look at the old printer first when the fax may have come out there.

The audit log has `fax_printer.created`, `fax_printer.updated`, `fax_printer.trusted`,
`fax_printer.tested`, `fax_printer.deleted`, `fax_printer.computer_offered`, `fax_printer.computer_removed` and
`fax.print_requested` for people (also for a waiting print that somebody moves, with `printer_before`), and `fax.printed`, `fax.print_failed`, `fax_box.printer_cleared` and
`fax_printer.computer_left` for the server. A fax printed through a computer names the computer and the account.

## Mail

A received fax goes to the box's `mail_to` addresses and, with `mail_members`, to the people who read
it, each in their own language (the server's default language for plain addresses). The PDF is
attached up to 10 MiB; a larger fax says to open it in the console. The mail queue keeps a
reference to the fax, not the PDF: each mail reads the PDF from the media folder when it goes out, so
a fax mailed to many readers is stored once. A fax deleted before its mail goes out is not mailed:
the mail's text says the PDF is attached, so it shows in the outbox as failed instead. The same holds for delivery reports and forwards. Mails need the mail settings
([mail.md](mail.md)); without them faxes are only in the console.

## Mail to fax

A person sends a fax by writing a mail with the document attached. The server reads a mailbox over
IMAP (`fax/mailfax.go`, the client in `console/mail/imap`, the reader of the mail in
`console/mail/inbound`) and sends each mail of a person it knows as a fax from their box, through the
same `Submit` and queue as a fax from the console. It is off until an admin turns it on under Settings,
Mail and fax (`/admin/settings/mail#fax-mail-more`).

### The address

The mailbox has one address, such as `fax@example.com`. The setting `number_in` says where the fax
number is:

| `number_in` | People write to | Example |
|---|---|---|
| `address` (default) | `fax+<number>@example.com`, or `<number>@example.com` when every address of the domain reaches the mailbox | `fax+03023125417@example.com` |
| `subject` | `fax@example.com` with the number as the whole subject, written as in the console | subject `030 23125-417` |

The number in the address takes digits only: national numbers start with 0, international ones with
00 (`fax+004930...`), as the dialling plan reads them. The server looks for the mailbox's domain in
`Delivered-To` and `X-Original-To` (which the receiving server writes) first, then in `To` and `Cc`.
A person's secret, when secrets are on, comes after the number (`fax+03023125417+k7m2q9xwab3d@...`)
or after the name (`fax+k7m2q9xwab3d@...` with the number in the subject).

### Who may send

A mail becomes a fax only when all of this holds, in this order:

1. It has one sender in `From`, and the mail is proven to come from that address's domain:
   - the receiving mail server's checks: the top `Authentication-Results` header written by the
     trusted server (`authserv_id`) says `dkim=pass` with `header.d` equal to the From domain, or
     `spf=pass` with `smtp.mailfrom` in it. With `dmarc=pass` for the From domain in the same header,
     `header.d` may also be a domain inside it or one it is inside (`mail.example.com` for
     `example.com`). A header that names the signer only in `header.i`, as Google's does, is read by
     that. A `dmarc=pass` without such a DKIM or SPF pass proves nothing
     ([below](#a-mail-server-that-reports-only-dmarc)). Headers of other servers
     and every header below the trusted server's top one are ignored, since the receiving server
     writes its header above the ones a mail arrives with. The mail server must write that header
     on every mail and remove ones with its own name that a mail arrives with (RFC 8601).

     Some mail servers write one header per filter. Best have the last filter write one header with
     every result. Where that is not possible, `NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS=on` (off by
     default) reads the trusted server's headers from its top one down to the first header of
     another server; a check that two of them report counts only when each of them passed it. Turn
     it on only when the mail server removes every header with its own name from incoming mail,
     whatever checks the header reports. Some filters by default remove only headers with the checks
     they do themselves (OpenDKIM needs `RemoveARAll yes`);
   - or the person's secret in the address (`secrets`), compared in constant time.

   A From line alone proves nothing. Turning the mailbox on needs at least one of the two.

   A signature proves only the header lines it covers, since a signed mail stays valid when it is
   sent again to another address. So when DKIM is the only proof, the mail must also show that the person wrote it to the fax address:
   - every DKIM signature of the From domain (the same domain, or one inside the other) covers the
     Date and Message-ID lines and the To or Cc line with the fax address, and the Subject when
     the number is there; each of these lines is in the mail once, and no signature covers only
     part of the body (`l=`);
   - the Date is at most 29 days old and at most a day ahead, so with the 30 days the server
     remembers a mail, the same signed mail is taken once;
   - the fax address the receiving server delivered to (`Delivered-To`, `X-Original-To`) is one
     the person wrote in To or Cc. A mail with the fax address only in Bcc is not taken this way.

   Mails that fail this count as unproven. SPF and the secret prove the mail as a whole, so they
   need none of it.

   What each proof is worth:
   - The server's checks prove the domain, not the person. Whoever may send mail for the domain can
     send a fax in the name of any person of it: every mailbox of the domain, and for SPF every
     server the domain's SPF record allows, shared mail services included. Trust the checks only
     for domains whose mail you run or trust.
   - Below a shared host that is not on the public suffix list, everybody counts as related to everybody
     else there, since DMARC says so. A person with an address at such a host needs the personal secret.
   - A signed mail sent again goes to the number the person signed, once, within the 29 days of
     its Date, and to no other number.
   - The secret proves the mail on its own, whatever the server's checks say. It is in the To line
     of every mail to the fax address, so the person's sent mail, every mail server on the way and
     anyone in copy see it, and whoever knows it can send faxes in the person's name. A new secret
     (`POST /api/fax/mail-to-fax/me/secret`) ends the old one.
   - The mailbox's server is trusted with both: whoever controls it can put any mail with any
     header into the mailbox.
2. It is no automatic mail: `Auto-Submitted` other than `no`, `Precedence` bulk, list or junk,
   `List-Id`, `List-Unsubscribe`, an auto-reply header or an empty `Return-Path` (a bounce).
3. The address belongs to exactly one active account (compared without case). If the sign-in
   provider requires a recent sign-in, the person must be within that time limit.
4. The account reads a fax box and has an extension, as for sending from the console; a person with
   an extension has their own box (the reading makes boxes that are missing first). The fax goes out
   from their own box, else from the first box by id they read. `fax.send` alone, without a box
   one reads, does not send by mail.
5. The person sent fewer mails to the fax mailbox in the last hour than `max_per_hour`. Every
   proven mail counts, refused ones too, since each may have cost a conversion. Mails that failed
   1 do not, so nobody uses up a person's limit with their address in From, and nor do automatic
   mails, such as an out-of-office reply that anyone can have sent to the fax address.

Mails that fail 1 or 2 are only logged by the server: anyone can send them, and an answer would mail
strangers or start a loop. The one exception is a mail with only a DMARC pass that shows, as described
above, that the person wrote it to the fax address, from the address of an account: its sender is told
once what helps. A mail refused because the fax address is only in Bcc, or in no signed line, is not
answered, since whoever has a signed mail of a person could cause such answers. Every later refusal is answered by mail, in the person's language (the
server's default for an unknown address), at most once an hour per sender, with the reason in a
sentence and how to send a fax. Except for that one, an answer goes only to an address that passed the proof.

#### A mail server that reports only DMARC

A DMARC pass says that DKIM or SPF passed for the domain, but not which one, and a signature needs the
checks above while SPF does not. So the server wants to see the pass itself, next to DMARC's. The
log says so for each refused mail: "reports a DMARC pass, but neither an SPF nor a DKIM pass". Any one
of these helps:

- Have the last mail filter write every result into one header, DKIM and SPF next to DMARC.
- When DKIM, SPF and DMARC are separate filters that write one header each, such as OpenDKIM and
  OpenDMARC, set `NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS=on`, under the conditions above.
- Turn on **Personal secrets prove senders** (`secrets`). Each person then writes to their own
  address, and the checks of the mail server no longer matter for them.

### What is sent

Every attachment, in order, the way the console reads an upload: PDF (drawn by poppler under the
limits of [Drawing PDFs](#drawing-pdfs)) and PNG, JPEG, GIF, WebP, BMP and TIFF. The upload limits
of the settings (`max_upload_bytes`, `max_pages`) apply to all attachments together. A mail with an
attachment of any other kind is refused whole, so nobody gets half a fax. Parts marked inline inside
`multipart/related` (the pictures of an HTML body, such as a logo in a signature) are not
attachments.

With `cover` on, the first `text/plain` part becomes the note of the cover page (up to 2000 bytes)
and the subject its subject; an HTML-only mail has no note. With it off the text is left out. A mail
without attachments and without text has nothing to send and is refused.

Before the fax is queued, the number goes through the call engine's routing for the sender's
extension without dialling (`Engine.CheckFax`): emergency numbers, the outbound rules, barring and
blocked numbers refuse it with an answer at once. The queue checks again when it dials, as for every
fax. The caller ID is the box's fax number.

### What the person hears

The fax shows in their list of sent faxes with them as sender, like one from the console, and the
delivery report goes to their address when it was sent (pages, time, number) or failed (the reason).
The audit log names `fax.queued` with `mail: true` and the person as actor.

### Reading the mailbox

The job `fax mail` reads the mailbox every `poll_seconds` while mail to fax is on. It signs in and
first reads the header of each unread mail, for up to 30 seconds: a mail whose sender is not proven
is refused on its header alone, so a flood of junk costs a header each and does not hold up a
person's mail. Then it fetches up to 50 proven mails whole and takes them (the rest wait for the
next reading). Each mail taken is marked read, and with `delete` deleted. A mail larger than the
upload limit in base64 plus 2 MiB is not fetched whole: its header is enough to refuse it.

A mail that finds no converter free within 30 seconds stays unread and waits for a later reading,
for an hour at most. Then it is tried once more, and when still none is free it is refused with an
answer (`fax_busy`). A mail that waited always gets its answer, also when the sender had one within
the hour. While mails wait, the last reading's error is `fax_busy`. Waiting mails hold up no others:
one reading waits for a converter once, new mails come before those that wait, and a mail is fetched
only when a converter may be free for it. Waiting mails count towards `max_per_hour`, one that
arrived twice once: its copies wait with it and end as it does. Since when a mail waits is kept in
`fax_mail_waits`, so its hour goes on over a restart. When no answer can go out, because the server
can't send mail or the sender is no longer proven, a mail that waited and is refused, for whatever
reason, is set aside as below. Mark it unread once that is put right: it is then taken like a new
mail, and one that is refused again without having waited is deleted, with or without an answer.

A mail that fails without a refusal (the database or the PDF drawing fails) stays unread and is
tried again after 1, 2, 4 and so on minutes, and the reading goes on with the next mail. Once it has
failed for an hour it is set aside: marked read, not deleted, also with `delete` on, and the last
reading's error is `fax_mail_skipped`. The audit log has an entry for each such mail
(`fax.mail_set_aside`) with its sender and the reason, and the person hears that the
server could not make a fax of it. Mark it unread to have it tried again. A mail whose header alone
is larger than that limit is set aside the same way at once, without a mail to anyone. A refused mail's log
line says which part of the proof was missing: no header of the trusted server, no check that
passed, only a DMARC pass, the trusted server's headers disagreeing, or the line a signature did not cover.

Deleting removes only the mails the reading took when the mail server offers UIDPLUS (RFC 4315) or
is IMAP4rev2 (`UID EXPUNGE`). Without it IMAP has only `EXPUNGE`, which removes every mail of the
folder flagged as deleted, also ones another program flagged: give mail to fax a folder of its own,
or turn `delete` off. Folder names outside ASCII are sent in modified UTF-7, as IMAP4rev1 names
folders; enter them as the mail program shows them. When the
mail server has no folder of that name, a name already in that form (`Eing&AOQ-nge`) is tried as
it is. Every mail taken is remembered for 30 days in `fax_mail_messages`: by a hash of
the mail itself while its sender is unproven, and once proven by its Message-ID with the sender and
the number (the mail itself without a Message-ID). A mail fetched twice, because another program
marked it unread or it arrived twice, is sent once; a mail to two fax addresses that arrives once
for each is two faxes; and a stranger's mail with the same Message-ID does not stop a person's fax.
The row is written in the same transaction as the fax.

The password is sealed with the server secret like the SMTP password ([mail.md](mail.md)), never
answered, never logged. A save that changes the host, the port, the security or the user name needs
the password again. TLS from the first byte (993) or STARTTLS (143); the certificate is always
checked, and link-local addresses are refused.

Taking mail over SMTP directly, without a mailbox, is #775.

| Field | Default | What it does |
|---|---|---|
| `enabled` | off | Read the mailbox |
| `host`, `port`, `security`, `username`, `password`, `folder` | `993`, `tls`, `INBOX` | The mailbox |
| `address` | | The mailbox's address, without a `+` part |
| `number_in` | `address` | Where the number is: `address` or `subject` |
| `authserv_id` | empty | The trusted server's name in `Authentication-Results`; empty trusts no header |
| `secrets` | on | A person's secret in the address proves their mails |
| `cover` | on | The text of the mail becomes the cover page |
| `max_per_hour` | 20 | Mails per person and hour, refused ones included (1 to 500) |
| `poll_seconds` | 60 | Seconds between readings (15 to 3600) |
| `delete` | on | Delete handled mails; off only marks them read |

`GET/PATCH /api/fax/mail-to-fax` (`server.config`, step-up for sessions) also answers the last
reading (`last_poll_at`, `last_error`). A saved password that does not open any more, after the server
secret changed, shows there as `fax_mail_password_required` until it is entered again. `POST /api/fax/mail-to-fax/check` signs in and opens the
folder. `GET /api/fax/mail-to-fax/me` gives the signed-in person their address with their secret
(made on first use, and again when the saved one does not open any more after the server secret
changed; the old address then stops working), which the console shows in the form to send a fax;
`POST /api/fax/mail-to-fax/me/secret` makes a new one and ends the old. Both give the secret only to
a request that may send from the person's own box: a read-only API token and a limited one without
`fax.send` get the address without it. An admin signed in as the person gets no address. The CLI has them as
`neopbx fax mail`, `mail-set`, `mail-check`, `mail-address` and `mail-new-secret`.

## Settings

`GET/PATCH /api/fax/settings` (`server.config`, step-up for sessions), stored as `fax.settings`:

| Field | Default | What it does |
|---|---|---|
| `ecm` | on | Error correction mode |
| `t38` | on | Offer T.38 where the trunk offers it; off sends every fax as audio |
| `adapter_t38` | on | T.38 on the endpoints of analogue adapters (devices of the kind `adapter`), so fax machines behind them relay over T.38 |
| `max_rate_bps` | 14400 | The top speed: 4800, 9600 or 14400. Asterisk holds a fax down only by its modems, so there are these three, and no lowest speed |
| `resolution` | `fine` | `fine` (204 × 196 dpi) or `normal` (204 × 98 dpi) for sent faxes |
| `attempts`, `retry_minutes` | 3, 5 | Tries of a fax that found the line busy or unanswered, and the minutes between them |
| `max_upload_bytes`, `max_pages` | 20 MB, 50 | The largest file and the most pages a file may have (1 to 50 MB, 1 to 200 pages) |
| `cover_template` | empty | The cover page text with `{to_name}`, `{to_number}`, `{from_name}`, `{company}`, `{from_fax}`, `{date}`, `{pages}`, `{subject}`, `{note}`; empty uses the built-in text in the sender's language. A line whose placeholders are all empty is left out |
| `detect_seconds` | 5 | How long a number or line with fax detection listens from the answer, at most; a person's answer ends it earlier. It never delays the call |
| `max_faxes_per_10_minutes` | 30 | How many faxes a person sends from the console or the API in 10 minutes |
| `detect_new_numbers` | `all`; `off` after the update of an install from before | Which newly entered numbers listen: `all`, `direct` (those that lead straight to a person) or `off` |
| `retention_days` | 365 | How long faxes are kept |
| `archive_target_id`, `archive_after_days`, `archive_keep` | none, 0, off | The backup target faxes are copied to, from which age, and whether the copies outlive `retention_days` ([Archive](#archive)) |
| `forward` | `any` | Where a fax may be forwarded by mail: `any` address, only `domains` of `forward_domains`, or `off` |
| `forward_domains` | empty | The domains of `forward: domains`, at most 50; needed for `domains`. Each is a domain name of at least two labels, taken without a leading @ or a trailing dot and in either form of an internationalised name (`bücher.example` or `xn--bcher-kva.example`), kept in lower case in the readable form. A domain and an address's domain are compared in the ASCII form of IDNA, so either form matches the other, and a forwarded fax is mailed to its address with the domain in that ASCII form, the form that was checked. `*`, an address or the same domain twice is refused with `fax_forward_domain_invalid` (422), whose sentence names the entry |
| `forward_addresses`, `forwards_per_hour` | 5, 20 | Addresses per forward (1 to 20) and forwards per person and hour (1 to 1000) |

## The API

| Route | What it does |
|---|---|
| `GET/POST /api/fax/boxes`, `GET/PATCH/DELETE /api/fax/boxes/{id}` | Boxes, department boxes first, then shared boxes, then people's own, each by name without case and accents (Ä with A, é with e, ß as ss; compared by the server, so the order is the same whatever the database's collation; names in other scripts such as Cyrillic or Chinese come after the Latin ones, by code point) (`sendable=true` lists the ones one may send from: those one reads, unless the request is an API token without `fax.send`, one's own only while one has an extension, and the department and shared boxes where `fax.send` reaches together with `fax.view` or `fax.edit`); deleting one deletes its faxes and clears the destinations that pointed at it, and waits while one of its faxes is being sent or received (`fax_box_in_use`); an automatic box is not deleted (`fax_box_automatic`) |
| `GET /api/faxes` | Faxes of the boxes one sees, by `direction`, `box_id`, `status` and `unread`, a page at a time, each with its stage and page ([Progress](#progress)); `mine=true` (also on `GET /api/fax/boxes`) leaves out what `fax.view` and `fax.edit` reach, as the web caller's Fax tab lists only the boxes one reads oneself |
| `POST /api/faxes` | Send a fax (multipart, one or more files) |
| `POST /api/faxes/preview` | The pages of a fax before it is sent, with the refusals of sending; without `box_id` from one's own box, like sending |
| `GET /api/faxes/{id}/pages/{page}` | One page as a PNG |
| `POST /api/faxes/{id}/unread`, `/forward` | Mark a received fax unread; mail it as PDF |
| `GET/DELETE /api/faxes/{id}`, `POST /api/faxes/delete` | One fax; deleting several (1 to 500) |
| `GET /api/faxes/{id}/document` | The PDF; `?download=1` as attachment. Opening a received fax marks it read |
| `POST /api/faxes/{id}/read`, `/retry`, `/cancel` | Mark read, send again, stop sending at any step ([Cancel](#cancel)) |
| `GET/POST /api/fax/printers`, `GET/PATCH/DELETE /api/fax/printers/{id}` | The printers ([Printing](#printing)) |
| `GET /api/fax/printers/found`, `POST /api/fax/printers/{id}/test`, `/trust` | Look for printers in the network; print a test page; trust a new certificate |
| `PUT/DELETE /api/fax/computers/{computer}`, `GET /api/fax/computers/{computer}/jobs/{job}/document` | For the desktop app: offer a computer's printers, get the faxes to print, take the printers back ([Through a computer](#through-a-computer)) |
| `POST /api/faxes/{id}/print` | Print a fax on its box's printer, or on another one |
| `GET /api/faxes/{id}/printers` | The other printers it can be printed on |
| `GET /api/fax/limits` | What uploads may be: size, pages, types, whether PDFs are read, the cover placeholders |
| `GET /api/fax/detection`, `PUT/DELETE /api/fax/detection/{did}` | Fax detection of DIDs; `PUT` without a box picks it |
| `GET/PUT/DELETE /api/users/{id}/fax` | Fax detection on all of a person's own numbers at once |
| `GET /api/fax/detection/lines`, `PUT/DELETE /api/fax/detection/lines/{trunk}` | Fax detection of lines, for their calls that match no DID |
| `POST /api/calls/{id}/fax` | Take one's own answered call as a fax into one's own box ([Take as fax](#take-as-fax)) |
| `GET/PATCH /api/fax/settings` | The settings |
| `GET/PATCH /api/fax/mail-to-fax`, `POST /api/fax/mail-to-fax/check` | Mail to fax: the mailbox and a check of it |
| `GET /api/fax/mail-to-fax/me`, `POST /api/fax/mail-to-fax/me/secret` | The signed-in person's address for faxes by mail, and a new secret |

The CLI has the same as `neopbx fax ...` (detection on lines as `detection-lines`, `detection-line-set` and `detection-line-remove`; `fax send` and `fax detection-set` without `--box`, the settings as `fax settings-set --detect-new-numbers` and `--forward`, `--forward-domains`, `--forward-addresses`, `--forwards-per-hour`, `--archive-target-id`, `--archive-after-days`, `--archive-keep`) and a person's numbers as `neopbx users fax`, `fax-on` and `fax-off`; the MCP server (`neopbx mcp`) offers these commands as tools, except `fax send`, since no tool reads local files ([neopbx fax](https://docs.neopbx.org/command-line/reference/fax)). The audit
log names `fax_box.created`, `fax_box.updated`, `fax_box.deleted`, `fax.queued`, `fax.sent_internal`,
`fax.retried`, `fax.cancelled`, `fax.deleted`, `fax.forwarded`, `fax_detection.set`, `fax_detection.removed` (with
the target type `did` or `trunk`) and
`fax_settings.updated`, `fax_settings.mail_updated`, `fax.mail_secret_renewed` and `call.taken_as_fax` for people,
`fax.queued` and `fax.mail_refused` for faxes by mail with the person as actor, and `fax.received`,
`fax.receive_failed`, `fax.sent`, `fax.retry_scheduled`, `fax.send_failed` and `fax.archived` for the server, which
also writes `fax_detection.set` for a number that listens from its start (`new_number: true`) or
whose picked box follows whom it leads to (`follows: true`), and `fax_box.deleted` for the box of a
deleted account. `fax_detection.set` and `fax_detection.removed` from a person's page
carry `person: true`, from the switch without a box `picked: true`; `fax.queued` without a box
`own_box: true`.

## Tests

| Where | What |
|---|---|
| `fax/ccitt`, `fax/document` | The codings against the Go x/image test files, round trips, TIFF and PDF output, hostile files (truncated, looping offsets, huge sizes), uploads and the limits of the rasterizer |
| `fax` | The store, the queue with retries, cancel and retry, internal delivery, mails, retention, the resolver; the automatic boxes, their names and moves, what goes with a person or department, new numbers under each setting, what a fax goes out as, the sender checked again at each try, the limits on conversions and sends, the forward count in the database (two at once, a restart, the hour) and where a fax may be forwarded |
| `fax/progress_test.go` | Every stage of a fax sent with a retry in between, the retry's reason, time and try, cancel mid-page with its pages and no retry, the readers of a box, a running fax on the socket at most once a second, a restart that finishes faxes whose call ended and waits for the others, every res_fax error has a reason |
| `engine/faxpace_test.go`, `fax/ccitt/size_test.go` | The estimate as a table (sizes, speeds, a change of speed, a page without a size, the last page, what the pages before teach) and the bits of a page against what the encoders write |
| `fax/follow_test.go` | A running fax says how far its page is in the API and on the socket, one that ran on through a restart shows its page and sends no webhook twice, a page of a fax coming in is seen once it is whole |
| `fax/push_test.go` | A fax sent wakes its sender when it went out and when it failed, not when the sender stopped it; a fax received wakes the readers of its box and nobody else |
| `engine/faxprogress_test.go` | Against the fake Asterisk playing a fax page by page (`fake.FaxScript`): a sent and a received fax report each stage and page in order, a sent fax is a fax call from its first moment, cancel while it rings, negotiates and mid-page, a far end that hangs up, a fax that ran on while the engine restarted comes back as its result and makes no call |
| `reports/fax_test.go` | A fax call counts as a fax and in no voice figure, the lines count it, the call log says which calls were faxes |
| `webhooks/fax_test.go` | The fax events reach the webhooks of the fax's department that subscribed to them |
| `console/fax_live_test.go` | Through the socket, in two departments: a fax's events reach who reads its box and `fax.view` in its department, and nobody else |
| `pbxcli/follow_test.go` | `neopbx fax show --follow` prints each change and exits 0 for a fax sent, 1 for one that failed |
| `ipp`, `ipp/ipptest` | The client against a scripted printer: found by its address alone, refused addresses, another certificate, huge and foreign answers, redirects, logins, no password unencrypted unasked, only port 631 on the computer itself, a lost answer |
| `fax/paper` | A framed page on A4 and Letter in every format: nothing cut, the proportions kept, the back of a sheet turned, a long page over several sheets; the memory a fax of 200 pages of noise takes (`NEOPBX_TEST_LONG_FAX=1` sends all of them as pictures too) |
| `fax/computers_test.go`, `faxprinter/local_test.go`, `local_windows_test.go`, `apps/mobile/test/features/desktop/paper_printers_test.dart` | Through a computer: the server's, the program's and the app's side, each with a job that comes twice, one that is taken back and a person who may no longer serve the box |
| `faxprinter/local_windows_paper_test.go` | On Windows, in CI on a runner, on printers the test makes: a long page over several sheets with every thin line, both sides with copies through Windows' IPP driver, a landscape default, a program killed in the middle of a job, a job deleted from the queue |
| `fax/prints_test.go` | Printed once over lost answers and restarts, no paper for over a week, a jam in the middle, PDF refused, a deleted fax, a restored backup, a fax that ends the server, a box that changes company |
| `console/fax_printers_routes_test.go` | Who sets printers up, who sees only names, who prints, Admin home |
| `calls/faxcalls/fax_paper_test.go` | A fax from the simulated carrier comes out of the printer as the page that was sent |
| `console/store` | Migration 0063 on an install from before and on a new one |
| `fax/mailfax_test.go` | Mail to fax against the fake IMAP server `console/mail/imaptest`: a proven mail becomes a fax, each refusal (unknown sender, no box or extension, failed proof, forged headers, outbound rules, emergency numbers, too many pages, too large, an attachment of another kind, no number, nothing to send, automatic mails), a mail bomb, a mail fetched twice, the secret, STARTTLS |
| `console/mail/imap`, `console/mail/inbound` | The IMAP client against the fake server (limits, certificates, link-local addresses); reading mails, `Authentication-Results` and automatic mails |
| `engine` | Receiving, detection on a number and on a line and sending against the fake Asterisk: the destination rings at once, a tone stops the ringing phones as answered elsewhere, a person's answer ends the listening, a tone while two talk still takes the call, the busy and congestion tones of an answered caller, taking a call as a fax and its refusals, hold, transfer and listening in refused on a fax, the hangup during a fax and while a call listens |
| `ringgroups`, `queues`, `ivr` | A ring group, a queue and a voice menu behind a number that listens, against the fake Asterisk: they start at once, and a tone stops the members' phones, gives up the queue place or stops the menu |
| `recording` | A recorded call taken as a fax keeps the conversation up to the take and nothing of the fax after it, a sent fax is never recorded, and recording cannot start on either |
| `asterisk/astconf` | The helpers and T.38 on adapters in the generated configuration |
| `console` | The routes, permissions and audit entries; detection on a line in two departments and in two companies; a new person faxing without setup, the switch without a box, a person's numbers in two departments, deleting with a token, the CLI commands without a box; page pictures, the preview with each refusal, marking unread and forwarding in two departments, with tokens and the limits (`fax_reader_routes_test.go`); the forwarding setting, its refusals and who may change it, and each account drawing one page at a time (`fax_forward_routes_test.go`) |
| `fax/archive_test.go`, `console/fax_archive_routes_test.go` | The archive: names on the target, deleted faxes and boxes, a target that fails, the retention with and without the copies kept, who may pick the target and read its error |
| `console/contract` | The answers of every role and the cases of `cases_fax_test.go` |
| `calls/faxcalls/fax_test.go` | Real Asterisk against the carrier simulator's fax peer: a fax in and out over T.38 and as audio, page by page compared with what was sent, a fax detected on a voice number, and a fax and a voice call to a line by digits only |
| `calls/faxcalls/adapter_test.go` | Real Asterisk with an analogue adapter in T.38 gateway mode and a fax machine that speaks audio only behind it (`carriersim.StartAdapter`): a page from the machine into a fax box and to a fax machine outside, and one from outside to the machine, each over T.38 and compared pixel by pixel; and the machine behind an adapter without T.38, whose page arrives as audio |
| `calls/faxcalls/progress_test.go`, `service_test.go` | Real Asterisk, its manager interface with the server's own user, and the fax peer: three pages out and in over T.38 and as audio report dialling, connected, pages 1, 2 and 3 in order at a speed a modem runs and the end; each page of a sent fax takes about as long as estimated; a fax keeps to the top speed; cancel mid-page ends the call, the far end keeps the first page and the result says cancelled with it; through the fax service, a busy fax machine gives the retry state with its reason, time and try, then the fax goes out, and a fax cancelled mid-page keeps its page and is not tried again |
| `calls/faxcalls/faxlisten_test.go`, `faxlisten_dest_test.go`, `faxlisten_more_test.go` | Real Asterisk, the fax peer and phones of the farm: a number that listens rings as fast as one that does not (within a second; it was five seconds late before), a fax stops a ringing phone and a ring group as answered elsewhere and lands page by page, an answered voice call stays a call with audio and keys both ways and a ringback tone and a steady 1100 Hz tone in it, a person takes a call as a fax and someone not on the call cannot |
| `web-ui/tests/unit/fax`, `web-ui/e2e/fax` | The page logic; the pages in a browser against a seeded server: the switches on a number, in the number list, on a line and on a person, the box form, the settings and the menu entry by role (`listen.spec.ts`, `fax.spec.ts`) |

The fax tests of the call tests are a package of their own, `calls/faxcalls`, which CI runs beside
the other call tests ([call-tests.md](call-tests.md)). The carrier simulator's fax peer receives on
+49 30 23125 94x (over T.38 when NeoPBX offers it, else as audio), +49 30 23125 95x (audio only) and
+49 30 23125 96x (audio, busy while a test makes it busy), and sends a TIFF to NeoPBX on request
(`carriersim.SendFax`, files in `/var/lib/carriersim-fax`); the call tests compare every page pixel
by pixel, apart from the header line the sender prints.

## Limits

- The calling tone is the only sign fax detection uses; a fax machine that calls without CNG (some
  older machines do) is not detected and reaches the voice destination, where the person who
  answers can take it as a fax.
- Sending supports one recipient per fax; a list of recipients is one fax each.

## A slow fax for screenshots and browser tests

A stack with the simulated Asterisk ([test-stack.md](test-stack.md#a-simulated-asterisk)) plays
every fax sent from the console page by page: two seconds to negotiate, then four seconds a page,
with the pages and the speed in the fax and in the call. Send a fax of ten pages (a PDF or ten
images) to any outside number from a seeded box, and it runs for about 40 seconds:

```sh
STACK_SESSION_LIMIT=off .github/test-stack/up.sh start live /tmp/neopbx-bin NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on
neopbx --url "$URL" fax send --box 2 --number 03023125950 --file ten-pages.pdf
neopbx --url "$URL" fax show <id> --follow
```

`cmd/devseed` seeds a fax in every stage a fax keeps without a call: waiting for its first try,
waiting for a retry (no answer, try 2 of 3), sent, failed (busy after three tries; the line dropped
at page 2; no fax machine), cancelled after one page, received, received incomplete and failed with
no pages. The running stages come from the simulated fax above.

