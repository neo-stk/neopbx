# Voicemail

NeoPBX keeps voicemail itself: the call engine plays the greeting, records the caller through
Asterisk and runs the dial-in menu; the recordings are files in the media folder and everything
else is in the store. This page describes the model, the calls, the dial-in menu, the API, the
command line and the console pages.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/voicemail` | The model, the store, the engine applications (leave a message, the dial-in menu, a greeting by phone), PINs, mails, housekeeping, the backup entry |
| `neopbx-server/console/routes/voicemail` | The API |
| `neopbx-server/engine/background.go` | What an application needs that the engine did not offer: work outside the loop, placing a call as an extension dials it, segments, leaving the bridge |
| `neopbx-server/asterisk/ari/recordings.go` | Reading and deleting a finished recording over ARI |
| `web-ui/src/lib/voicemail`, `web-ui/src/routes/(console)/voicemail` | The console pages |

## Boxes

- Every extension has a box (`kind` `extension`). The server makes it the first time it needs it:
  at its start, after a change of extensions, and when someone opens their voicemail. A personal
  box belongs to the account. Its owner can still open it without an extension and takes it to
  their next extension. Without an extension, the mailbox shows the person's name or, if they
  have no name on file, their username. Direct numbers and menu options for the extension's voicemail follow
  the extension, even while nobody has it. Deleting the account removes the box and records
  its ID and the number of messages removed in the audit log. On upgrade, existing boxes go to
  the accounts linked to their extensions at that time. A box without an account stays with
  its extension until it is assigned or deleted, then housekeeping removes that box and its files
  and records `orphaned` as the reason in the audit log.
- A shared box (`kind` `shared`) has a number of its own in the number space and a name, for a
  group or a department. Its members are extensions: they listen to it in the console and in the
  menu, and their phones' message lamps count its messages.
- A box is a destination `{kind: "voicemail", id}`: DIDs, inbound rules, a trunk's default, IVR
  options, ring groups and forwarding rules can send a call to it. `{kind: "voicemail_menu", id:
  <department>}` is the dial-in menu, which a DID can point at so people call in from outside.

What a box holds:

| Field | Meaning | Default |
|---|---|---|
| `enabled` | Callers can leave messages; off also darkens the lamp | on |
| `take_unanswered` | A call to the extension that nobody answered, that was busy or found no phone, and that no forwarding rule took, ends in the box | on |
| `skip_pin_own_device` | The extension's own devices open the menu without the PIN | on (extension), off (shared) |
| `play_caller_id`, `play_received_at` | The menu says who called and when before a message | on |
| `language` | The prompts' language; empty follows the department and the server. A caller who chose a language (a menu's language key, a call flow's language step) hears the box's prompts in theirs first | empty |
| `temporary_greeting`, `temporary_until` | The temporary greeting plays instead of the others, until the time if one is set. Switched on or recorded again after that time, it plays without an end | off |
| `delivery`, `mail_address` | Mail about a new message (below) and where it goes | the server's default delivery |
| `operator` | Where * during the greeting sends the caller | none |
| `max_messages` | How many messages the box keeps; 0 takes the server's setting | 0 |
| `dial_out` | The dial-in menu calls any number as the box's extension (below); an extension's box only, changed with voicemail.edit; off again when the box goes to another extension | off |

## Leaving a message

The engine's application `voicemail`:

1. The caller is taken out of the call's bridge (after a blind transfer they wait there), answered,
   and the segment `voicemail` opens for the box's extension.
2. A full box (its message limit, or the server's quota) says so and ends the call.
3. The greeting by why the caller came: the temporary one while it is on; the busy one when the
   extension was busy (the forwarding rule's segment says `busy`); else the not-available one; else
   the default prompt with the recorded name, or "the person at extension 202", or the plain one.
   Then the tone.
4. The caller speaks. The recording runs until # (Asterisk's `terminateOn`), the longest message,
   the silence limit, or a hang-up. During the greeting # skips to the tone and * goes to the
   operator.
5. After # or the time limit the caller chooses: 1 send, 2 listen, 3 record again. Nothing within
   ten seconds sends it.
6. The message is saved in the background, so a caller who hangs up after speaking leaves it too:
   the server reads the WAV over ARI (`GET /recordings/stored/{name}/file`) once Asterisk has
   written its header, drops one shorter than the shortest message, writes it into the media folder
   (`voicemail/messages/<box>/<token>.wav`, mode 0640, folders 2750 like the rest of the media
   folder, #136), stores the row, queues the mails, writes the audit entry
   `voicemail.message_received` and deletes the recording from Asterisk's folder. The message
   names the caller on the line: after a transfer or a join, the one who was transferred to the
   box, not whoever started the call. A colleague who took the call on their own mobile is named by
   their extension, an outside party in E.164, and a caller who hid their number by no number and
   no name, however they reached the box. The call ends
   with the outcome `voicemail`.

On a number that listens for fax machines, a call whose fax machine is heard during the greeting,
the recording or the review leaves no message: the recording is discarded with its file, nothing
is mailed, pushed, counted or transcribed, the segment `voicemail` ends with `fax`, and the fax goes
to the fax box. When no page of the fax began, the call is a missed call for the extension it was
for, which is the box's person when the call came from their extension
([fax.md](fax.md#a-detected-fax-that-brings-no-page-is-a-missed-call)).

Asterisk records into `<spool>/recording`, which it does not make itself; the installers make it
(owner asterisk, 0750). The recording is 16-bit PCM WAV at 8 kHz, which Asterisk plays back in the
menu and every browser plays.

What sends a call to a box:

| How | Reason (greeting) |
|---|---|
| `engine.Config.Next`: the extension's application gave up with no answer, busy or unavailable, and the box takes unanswered calls | busy or not available |
| A blind transfer to an extension that does not answer (the same seam) | not available |
| A forwarding rule, IVR option, DID or ring group with the destination `voicemail` | busy when the rule's condition was busy |
| The dial code `*4` with an extension's or a shared box's number after it (`*4202`) | direct |
| A shared box's number | direct |

## The dial-in menu

The dial code `*97` (feature `voicemail.menu` in the feature code table, changed under the dial
codes) opens the menu at the box of the extension whose phone dialled it: without the PIN from its
own devices when the box allows it, else after the PIN. So `*97` on a colleague's phone opens the
colleague's box; to hear your own from there, call a number that points at `voicemail_menu`. From the
phone of an extension without a box, through a DID that points at `voicemail_menu`,
or on a call that someone transferred, diverted, forwarded or parked there, the caller enters the box's
number and the PIN, each ended by #. An unknown box
is asked for its PIN all the same, so nobody learns which numbers have a box.

- The PIN: digits only, the server's minimum length (4) to 12, nothing trivial (one digit repeated,
  runs up or down such as 1234 or 7890, a short pattern repeated such as 1212, the box's number or
  its reverse). It is stored as HMAC-SHA256 under a key made from the server secret with a random
  salt, never in a log or an audit entry. Wrong PINs count across calls; after the server's limit
  (5) the box is locked for the lockout time (15 minutes), the menu says so, and the audit entry
  `voicemail.box_locked` is written. Each further lockout lasts twice as long as the one before, up
  to a day, until the PIN is entered right, set anew or the box is unlocked. A try is counted before
  the PIN is compared, so calls at the same moment share the tries that are left. The owner or
  voicemail.edit ends it early. While a box is locked for the third time in a row or more, Admin home
  lists **Wrong voicemail PINs, again and again** to whoever has voicemail.view for it.
- A caller has ten wrong PINs an hour over all boxes, then the call ends (`voicemail/tries.go`). The
  count is by extension or outside number, and by line for callers who hide their number. It is kept
  in memory and starts anew with the server; the lockouts of the boxes do not. Three wrong tries in
  one call end the call.
- After the login: how many new and saved messages there are, then the main menu.

| Key | Main menu | During or after a message | Greetings | Settings |
|---|---|---|---|---|
| 1 | new messages | play again | not available | change the PIN |
| 2 | saved (heard) messages | call the caller back | on a call | |
| 3 | greetings | | your name | |
| 4 | settings | | for a while | |
| 5 | change the status | | switch the temporary greeting off | |
| 6 | call a number | next message | | |
| 7 | | delete | | |
| 8 | | forward to another box | | |
| 9 | | save, next | | |
| * | | back to the main menu | back | back |

Keys count from the moment the menu answers, also between its questions: whoever knows the menu types
the box, the PIN and a choice in one go, and each question takes its keys in order without playing its
prompt. A key that does not lead on (a wrong PIN, a choice there is not, the end of the list) clears
the keys that wait behind it. To delete, save or forward a message or to call its caller back, the menu
has to have begun to play it: such a key typed before does nothing and clears what waits. A message
passed over with a key typed before it began stays new. Keys pressed while a greeting is recorded do not
count. Whoever typed a key that did not count hears "not a valid choice" before the menu goes on.

More than 64 waiting keys count as none. After them, and after a number of 32 digits, the longest the menu takes, no
key counts until the caller has pressed none for two seconds: the end of a longer number may be another one, even an
emergency number.

The status part says the status of the extension and sets another: 1 available, 2 away, 3 do not
disturb, 4 and 5 the two own statuses. A status that has a name of its own is called the first or
second own status, because nothing speaks a typed name. The menu offers it only on a call the
box's own phone dialled and that reached the menu directly; from outside, from another
extension's phone or after a transfer the key is refused, also with the right PIN. The change is
saved before the menu says it, and the audit entry `extension.status_changed` names
`voicemail_menu` and the call.

With `dial_out` on, 6 asks for a number, ended by #, and calls it as the box's extension would (the
caller's own extension on its own phone): its barring, block lists, refused ranges and countries,
outbound rules, call limits and the number it shows. The call counts for that extension. A
caller from outside is offered it only after a PIN of at least six digits: the lockouts leave a few
thousand tries a year, enough to find one of four. Whoever knows the PIN can then call any number the
extension may call at the company's cost, and the person called sees the extension's number. On a
phone of this system an emergency number goes out as if that phone had dialled it, also when the call
was transferred to it or there is no routing data (the failsafe takes it then). From outside, neither
an emergency number nor a help line is called, in no form an outbound rule makes of it; the menu says
to hang up and dial the emergency number directly. Dial codes do not work here: * goes back. The audit
entries `voicemail.dial_out` and `voicemail.dial_out_refused` (with the reason) name the extension, the
call, where the menu was reached from and an outside caller's number (`caller_hidden` when they hide
it), and not the number dialled: the call log has it, except a help line's, which nothing keeps. The call's voicemail segment ends with
`dial_out` or `dial_out_refused`.

A message counts as heard once it starts playing. The envelope says the message's number, when it
came and who left it, as the box says. Calling back is offered only with the server's setting
`callback` on, a number to call, and the menu reached from a device of the box's own extension. From
outside (a DID to `voicemail_menu`) or from another extension's phone it is refused unless
`callback_outside` is on too, which is off by default: a caller who knows a PIN could otherwise make
the server call the number a message came from. The call goes out as the caller's own extension
would dial it (the box's extension from outside), with its barring, block lists, refused ranges and
outbound rules. The sender of a message chose the number, so no phone calls an emergency number or a
help line back, in any form an outbound rule makes of it, the person's own neither: the menu says to
hang up and dial it directly. A number with * or # is never called back, so no dial code runs, and a
caller from outside needs a PIN of at least six digits, as for dialling out. A call back writes the
audit entry `voicemail.call_back` and ends the voicemail
segment of the call with `call_back`; a refused one says so, writes `voicemail.call_back_refused`
and a segment that ends with `call_back_refused`. The refusal has the `reason` (`not_allowed`, `emergency` or
`not_reachable`). Both name where the menu was reached from (`own_extension`, `other_extension` or
`outside`) and an outside caller's number. A greeting recorded in the menu is converted
like an upload. Every change by phone writes its audit entry with `by: phone`.

## Greetings by upload and by phone

Uploads go through the prompts' converter (`media.Convert`): WAV or MP3 up to 20 MiB and 10
minutes, trimmed, levelled to the prompts' loudness and written in every format Asterisk plays
(`voicemail/greetings/<token>/sound.<format>` and the original). `POST
.../greetings/{kind}/record` rings the person's own extension (click to call) with a number only
the server knows; when they answer they speak after the tone.

While the drive with the folder `voicemail/greetings` is away (`voicemail/greetings_waiting.go`, #2917), an upload is
refused with 409 `voicemail_greeting_drive_away`: whoever sends it reads why. So is a bulk change that gives mailboxes the
greeting of another one. A greeting spoken on the phone waits in
`voicemail-greetings-waiting` in the data folder and moves to the drive within a minute after that is back. It opens in the
console meanwhile; callers hear the standard greeting, as they do for every greeting on that drive. Whether the
drive is there says a file `.neopbx-files` in the folder, as for the messages ([Archive](#archive)).

The console records a greeting with the computer's microphone too (`web-ui/src/lib/media`,
`RecordDialog.svelte` and `recorder.ts`), up to two minutes: start, stop, listen, save. Each
browser records in a format of its own, which the server does not read, so the browser decodes its
own recording and sends it as a 16 kHz WAV file through the upload route. Nothing leaves the
browser before Save, and the server checks and converts the file like any upload. The console and
the phone app upload their recordings with `recorded=true`, so the list says Recorded and not
Uploaded (`source` is `microphone`). A browser gives
the microphone only to a page on HTTPS or on localhost.

## Message lamps

The service implements `presence.Mailboxes`: an extension with a box that is on, and every member
of a shared box, gets the mailbox `<number>@neopbx` on its devices. After every change the service
sets the counts (new and heard, the extension's own box plus its shared boxes) through
`presence.Service.SetMessages`, which goes to `res_mwi_external` over ARI. It sends them again after
a new connection to Asterisk.

## Mails

| Delivery | Mail |
|---|---|
| `none` | none |
| `notify` | a notice with a link to the message in the console |
| `attach` | the recording attached (a link instead when it is larger than the setting) |
| `attach_delete` | the recording attached; the message is not kept. When the recording is larger than the setting or cannot be read, the mail has a link and the message stays |

A mail goes to the box's mail address, else to the box's account, else (a shared box) to the
accounts of its members, in each recipient's language (`server.mail.voicemail.*` in all 26
languages), through the mail queue in the transaction that stores the message. With `attach` the
queued mails hold a reference to the message (`voicemail:<id>`), and the mail service reads the
recording when each mail goes out, so a message mailed to every member of a shared box is kept
once; a message deleted before its mail goes out is not mailed. With `attach_delete` the message
is gone once its mails are queued, so they carry the recording, sealed with the body. The quota warning
(`server.mail.voicemail_quota.*`) goes to the owners and system admins once when voicemail crosses
the warning share of the quota, and again only after it fell below.

People without an extension can still see new messages in the console, forward them and get
mail notices. The phone app registers itself for the account's notices then, so a new message
still wakes the phone ([push-relay.md](push-relay.md)); calls need a device on an extension.

## Settings, retention and quota

`/api/voicemail/settings` (server.config; a change from a browser session needs a step-up, an API
token does not), saved as JSON under `voicemail.settings`:
`max_message_seconds` (180), `min_message_seconds` (2), `silence_seconds` (5), `max_messages`
(100), `pin_min_length` (4), `pin_max_failures` (5), `pin_lockout_seconds` (900),
`retention_days` (0 keeps), `quota_bytes` (0 is no limit), `warn_percent` (80), `callback` (off),
`callback_outside` (off),
`attach_max_bytes` (10 MiB), `default_delivery` (notify). The job "voicemail housekeeping" runs
every hour: it deletes messages past the retention with their files (the audit entry
`voicemail.messages_expired` names the box and how many went), removes abandoned boxes
with neither an extension nor an account, removes unreferenced files older than an hour (for 30 days after a restore none, see
[backup.md](backup.md)) and
sends the quota warning.

### Archive

`archive_target_id` names a backup target (a folder, an SFTP server or S3 storage, with the login
the backup part keeps); empty for none. Changing it needs `backup.view` from a system role besides
server.config. The hourly housekeeping copies each message that is `archive_after_days` old (0 at
the next run) into `voicemail/<server id>/` on the target, as
`voicemail-<time>-<mailbox>-box<id>-<random>.wav`, a plain WAV file whose name holds no caller. The id says
whose it is after a restore ([backup.md](backup.md)); copies from before it have none. The message stays on
the server.

- A message that cannot be copied stays, the others are copied, and the next run tries it again.
- While the target does not hold the copies the server expects, as with its drive away or after it was
  pointed at another server, bucket or folder, no copy counts as removed and none is made there. Admin
  home says so and how to go on ([recording.md](recording.md#retention-archive-encryption-backups)).
  `archive` in the settings' answer says when the last run was, whether it failed, why (the error
  itself only for `backup.view` from a system role) and how many messages wait. `without_copy` counts
  every message without a copy, also those that are not due. The settings page
  shows the error, and Admin home lists **Voicemail is not being archived**.
- A message somebody deletes takes its copy with it, also when the target does not answer at that
  moment: the table `voicemail_archive_removals` keeps what is still to remove. So do the messages
  of a deleted mailbox or account. A copy the last run could not remove shows on the settings page
  with the reason (`copies_not_removed` and `removal_error` in `archive`), also after the archive is
  switched off, and every run tries it again.
- A message `retention_days` deletes takes its copy too, unless `archive_keep` is on. Fewer days, or
  switching it off, take a signed-in person ([reports.md](reports.md#retention)). Then the
  copies stay on the target, and a message waits past its time until it has its copy.
  One whose recording is missing on the server never gets one: it goes at its time.
- Nothing goes for its age while the drive with the files is away. The server writes the file
  `.neopbx-files` into the folder `voicemail/messages` once and looks for it before the retention runs. In a
  folder without it, the oldest of the recordings the database names and most of the 100 oldest have to be
  there, and all 100, at least one, once the server has written the file before: then it is written, which
  is also how an install from before gets it. Else the drive counts as away, also when something new has made the
  folder again on the empty mount point, and Admin home says so. When the files are lost for good, or a
  backup without them was restored, create an empty file `.neopbx-files` in that folder: then what is
  past its age goes again. Before you mount a drive over a folder that has the file, empty the folder,
  or the server cannot tell when the drive is away.
- Messages that come while that drive is away wait in `voicemail-waiting` in the data folder
  (`voicemail/waiting.go`, #2888). They are heard in the console and the apps, mailed, archived and deleted
  there; on the phone they play once the drive is back. Until then the menu counts them, says that one
  cannot be played now, and it stays new, so the message lamp stays on. The server looks every minute and moves them then;
  the file on its own disk goes only after the copy on the drive was read back with the same size and
  SHA-256. Admin home says how many wait (`files_waiting`). While the server's own disk is full by the limits
  of **Storage**, callers hear that the mailbox is full.
- A message whose file is gone from the server, as after a restore without the voicemail, plays from its copy
  (`voicemail/fromcopy.go`, #2903), in the console and on the phone, and the file is put back. The copy counts
  only when its name has the mailbox's id and the file's name, and it has the size of the message and the
  SHA-256 its name says. Copies made before the name had both are not read. Forwarding such a message reads the copy
  first, before the transaction that writes the new message (#2919). When a backup from before a move is restored, the copy
has the name of the other mailbox by then: the server looks for one it made of the same file, and gives it the name of the
mailbox the message is in again (#2956). While the folder counts as away nothing is written into it: the message
  plays in the console and stays on the target.
- The copy of a message that is moved to another mailbox gets that mailbox's id in its name (`voicemail/moved.go`,
  #2918), so after a restore it goes to the mailbox the message was moved to. The server makes the new copy right
  after the move, from the file or, when that is gone, from the old copy, and removes the old one once the new one
  is on the target. That holds also while the archive is off. A copy from before the name had the mailbox's id goes back to
  nobody after a restore and stays as it is.
- Switching the archive off, or moving it to another target, takes a signed-in person after a step-up; an
  API token gets 403 `retention_token`. Switched off, the messages without a copy never get one: the
  settings page says how many before, and `voicemail.settings_updated` has the number (`without_copy`).
- The archive's target cannot be deleted (409 `backup_target_used_by_voicemail_archive`).

A run writes `voicemail.messages_archived` with the count for each box.

### Deleting every message

`POST /api/voicemail/purge` with `confirm: true` deletes the messages of every box
`voicemail.edit` reaches, or of one department's (`department_id`), with their copies in the
archive, all or nothing. Greetings and settings stay. The console has it under **More** above the list of
mailboxes (voicemail.edit), and asks twice (the entry, then a box to tick) and for the password. An API token cannot do it, so the command line has no command for it. `voicemail.messages_purged` names each box and its count.

The backup registry holds `voicemail` (the folder `voicemail/` of the media folder) as an optional
group; the rows are in the database.

## Transcripts

`voicemail.Transcriber` (`Takes`, `Queue`) and the columns `transcript` and `transcript_status`
are the seam the speech part fills ([speech.md](speech.md)). When it takes a box's message, the
message gets `pending`, then `done` with the text or `failed`, and the mail about it waits for the
transcript (`mail_waits`, also across a restart). The console shows the transcript and the summary
in the message's sheet. A box's `transcripts` follows the server or overrides it
([speech.md](speech.md#per-extension-and-mailbox)).

## The API

| Route | Who |
|---|---|
| `GET /api/voicemail/my-boxes` | any signed-in account: its own box and the shared boxes its extension is a member of |
| `GET /api/voicemail/forward-targets` | any signed-in account with voicemail access (a personal mailbox, an extension, or `voicemail.view`/`voicemail.edit`): enabled mailboxes (`id`, `number`, `name`, `kind`) in its visible directory (own departments, `presence.view`, `voicemail.view`/`voicemail.edit`, and published departments outside multi-company mode) plus its own mailbox and, outside multi-company mode, the specific shared mailboxes its extension is a member of; accounts without voicemail access receive an empty list |
| `GET /api/voicemail/forward-targets?source_box_id={id}` | the console and the phone app send the source mailbox to exclude it and, in multi-company mode, limit the choices to its company even for a system administrator. A missing mailbox or one the caller cannot listen to returns 404 |
| `GET /api/voicemail/boxes`, `POST` | voicemail.view (list), voicemail.edit (a shared box) |
| `GET`, `PATCH /api/voicemail/boxes/{id}`, `PUT .../pin`, `POST .../unlock` | the owner; members read; voicemail.view reads, voicemail.edit changes; name, number, operator, size, dialling out and members need voicemail.edit |
| `DELETE /api/voicemail/boxes/{id}` | voicemail.edit, shared boxes only. The console reads the box with `?messages_revision=true`, asks with the number of its messages, and sends that revision in `If-Match`: when a message came in or went before the answer, nothing is deleted (412 `changed_meanwhile`) and it asks again |
| `GET .../messages`, `GET`, `PATCH /api/voicemail/messages/{id}`, `GET .../audio`, `POST .../forward` | owner, members, voicemail.view |
| `DELETE /api/voicemail/messages/{id}`, `POST .../move` | owner, members, voicemail.edit |
| `GET .../greetings`, `PUT`, `DELETE .../greetings/{kind}`, `GET .../audio`, `POST .../record` | owner or voicemail.edit change; listeners read |
| `GET`, `PATCH /api/voicemail/settings`, `GET /api/voicemail/usage` | server.config; `archive_target_id` needs backup.view too |
| `POST /api/voicemail/purge` | voicemail.edit, only from a browser session with a step-up |

A box or message the account does not reach answers 404. The audio of a message streams with
ranges; a listen writes one `voicemail.message_listened`, whatever range it asks for. Every change writes an
audit entry: `voicemail.box_created`, `_updated`, `_deleted`, `_unlocked`, `_locked`,
`voicemail.pin_changed`, `voicemail.greeting_uploaded`, `_recorded`, `_deleted`,
`_recording_requested`, `voicemail.message_received`, `_updated`, `_moved`, `_forwarded`,
`_deleted`, `_listened`, `voicemail.settings_updated`.

The command line has the group `voicemail`:

```sh
neopbx voicemail mine
neopbx voicemail messages 3 --heard new
neopbx voicemail listen 41 -o message.wav
neopbx voicemail upload-greeting 3 unavailable --file greeting.wav
neopbx voicemail set-pin 3 --pin-stdin
neopbx voicemail create-box --number 690 --name "Support mailbox" --members 4,7
neopbx voicemail set-settings --retention-days 0 --callback true
neopbx voicemail set-settings --archive-target-id 2 --archive-after-days 7
```

## The console

- **Voicemail settings** (`/phone/voicemail/manage`, everyone, under **Phone**; `/phone/voicemail` opens messages in the web caller): the own box and the shared boxes as a choice at the top,
  with three tabs. Messages: the list (all, new, heard), a click opens the message with the player
  (playing it marks it heard), the row menu marks, forwards a copy, calls back and deletes.
  Greetings: each kind with its state, listen, upload, record with the microphone or by phone, and delete. Settings (the
  owner or voicemail.edit): the box's settings, the PIN and the lockout. `?box=` opens another box
  the account reaches, `?message=` one message (the mail's link).
- **Shared voicemail** (`/admin/incoming-calls/voicemail`, voicemail.view, under **Admin › Incoming calls**): every box, Add shared mailbox
  and Delete all messages (voicemail.edit), and the tab Settings (server.config) with the server's settings and the usage.
- **Status and forwarding** (`/phone/status`) and an extension's status page: a forwarding rule or an exception can send calls
  to Voicemail and a mailbox. The list holds every box with voicemail.view, else the account's own
  boxes; a box the list lacks stays as it is and shows as a mailbox the account cannot see.

## Tests

```sh
cd neopbx-server
go test ./voicemail/ ./asterisk/ari/ ./console/mail/
go test -run 'Voicemail' ./console/
go test -tags calls -run TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu ./calls/
cd ../web-ui && npx vitest run tests/unit/voicemail tests/unit/forwarding
NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/voicemail
```

The engine's rules run against the fake Asterisk on a real store (`voicemail/engine_test.go`,
`menu_test.go`): unanswered and busy calls ending in the box with the right greeting, a box that
takes no unanswered calls, send, listen and record again, short messages dropped, a full box, a
recorded and a temporary greeting, the operator key, a shared box with its members' lamps, a blind
transfer ending in the box, a forwarding rule sending the call to another box, the menu with and without the PIN, the lockout across calls, an
unknown box, delete, forward, call back on and off, a greeting and a new PIN by phone. The call
test places the calls through the real Asterisk: Alice leaves her tone, Bob's lamp goes on, Bob
hears the tone in the menu, the lamp goes off, and 7 deletes the message.
