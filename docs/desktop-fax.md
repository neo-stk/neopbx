# Print to fax from the desktop

The other way, this computer's printers for the faxes a phone system receives, is in
[fax.md](fax.md#through-a-computer).

The [native desktop app](mobile.md#the-desktop-app) and the [Electron app](apps.md) both bring a
printer named **NeoPBX Fax**. Print from any program to see the pages and choose where they go.
The app sends them through the phone system you are signed in to, over the send route of
[fax.md](fax.md). No driver is
installed: on Linux and macOS the printer is an IPP Everywhere printer on the loopback address
that the system's own driverless printing drives; on Windows it is Windows' own Microsoft Print To
PDF driver writing into the account's folder, and Windows' own PDF renderer draws the pages.

The printer is a program of its own, `neopbx-fax-printer` (`neopbx-server/cmd/neopbx-fax-printer`,
package `neopbx-server/faxprinter`), written in Go without Electron or Node. Flutter hands its
printouts directly to its own sender; only Electron needs a bridge to the web caller. Each app
ships the program next to itself and starts it. In both installed apps, **Open NeoPBX when
something is printed** is on by default. On Linux and macOS the program runs from the account's
sign-in for as long as the account has a fax queue, and every print waits held in the queue until
that program releases it to itself for an app (P149); the setting decides whether a print opens
the app. On Windows that setting decides whether the program runs from sign-in at all, and in the
native app it does so only for somebody who uses the fax printer: once they switched it on in
Settings, their administrator set it in the policy file, or something was printed to it. Until then
the printer works while the app runs, and a print made while it is closed waits in Windows' queue
for the app's next start. Both apps
use the same program at sign-in, its link and its proof. With the setting off on Windows the
program stops on a normal quit once the app has dealt with every printout it accepted.

| Part | What it is |
|---|---|
| `faxprinter/ipp.go`, `printer.go`, `server.go` | The printer: IPP's encoding, the operations and attributes of an IPP Everywhere printer, the HTTP side on 127.0.0.1 and the app's channel |
| `faxprinter/raster.go`, `jobs.go` | Printed pages to fax pages: PWG raster, Apple raster (URF) and JPEG read and placed on the fax page with the server's own page code (`fax/document`), the printouts in memory with their limits |
| `faxprinter/setup.go`, `cups.go`, `windows.go`, `state.go` | The printer put into the system and taken out (CUPS on Linux and macOS, Microsoft Print To PDF on Windows), the account's secret and port |
| `faxprinter/spool.go` | Windows: the printouts taken from the account's spool file and drawn with `Windows.Data.Pdf` |
| `apps/mobile/lib/features/desktop/fax_printer/` | The native app's channel, printer setting, eligibility, waiting printouts and handover to `features/fax/fax_sender.dart` |
| `faxprinter/keystore.go`, `autostart.go` | The secret in the system's key store, and the program at the account's sign-in |
| `apps/desktop/src/fax/fax-printer-link.ts` | The app's side of the channel: starts the program or attaches to it, follows its events |
| `apps/desktop/src/fax/fax-service.ts`, `fax-client.ts` | Whether the printer should be there, following a sent fax, the notifications |
| `apps/desktop/src/fax/fax-handoff.ts`, `fax-bridge.ts`, `../preload.ts` | Printouts handed to the web caller's sender over the app's bridge: which page gets one, which ones wait, and the main process's check of every call |
| `web-ui/src/lib/fax/printouts.svelte.ts`, `web-ui/src/lib/caller/fax.svelte.ts` | The web caller's side: it listens through the bridge, opens the sender and offers the waiting printouts |

### The channel between the program and the app

For a printer that ends with the app, start `neopbx-fax-printer run --dir <the app's data>/fax-printer`. On every system,
including Windows, write one line of JSON to standard input, `{"secret": <secret>}`, and flush
it without closing the pipe. Use the computer account's saved printer secret, sealed with the
system's key store, or `{"secret":""}` when there is none. Older programs ignore this line.
The first line of output is `{"port": <port>, "token": <token>, "registered": <bool>}` with
an optional `waiting` object. The token is new on every start and goes only through that pipe.
The channel is HTTP on the same
loopback port, under `/app/`, with `Authorization: Bearer <token>`:

| Route | What it does |
|---|---|
| `GET /app/events` | Server-sent events: `printouts` and `refused`. Each includes a complete `jobs` snapshot. |
| `GET /app/jobs` | The same array of outstanding jobs, including documents still arriving or converting. |
| `GET /app/printouts` | The printouts in the order they came: `id`, `name`, `pages`, `bytes` (of the TIFF) and `received_at` (UTC with milliseconds, at acceptance, before conversion). The response header `X-NeoPBX-Pending` counts accepted work not yet in the list. The native app treats `offer_only: true` as waiting even after the initial count has been reached. |
| `GET /app/printouts/{id}/pages/{n}.png` | A page as the receiver gets it (1728 pixels wide, the fax's own resolution), drawn when asked for |
| `GET /app/printouts/{id}/fax.tif` | The pages as the TIFF `POST /api/faxes` takes |
| `POST /app/printouts/{id}/join?max_pages=N` | Adds the next printout's pages to this one (409 `too_many_pages` past N) |
| `DELETE /app/printouts/{id}` | The printout was sent or cancelled |
| `GET /app/printer`, `POST /app/printer {"want", "admin", "keep"}` | The printer's state in the system; put it in or take it out, `admin` with the system's admin prompt. Use `keep` only for sign-out, not when turning the printer off. At sign-out, `want: false, keep: true` returns `kept` when the queue has to stay. |
| `POST /app/quit {"action":"pause"}` | Stop taking new jobs without removing the printer. The answer counts `listed` and `pending` together in one snapshot. The other actions are `resume` and `discard`. |
| `POST /app/agent/quit` | Ends only the sign-in program. A 409 means it is still converting or holding pages. Leave it running. With `?discard=1` (the uninstaller) it ends with its printouts. |
| `GET /app/proof?nonce=<32 to 128 hex digits>` | Without the token: `{"proof": <hex HMAC-SHA256 of "neopbx-fax-printer proof\n" + nonce, keyed with the token>}`. Send the token only to a program that answered it. |
| `POST /app/lost` | The sign-in program: the app took the count of lost printouts (`lost` in `GET /app/printer`). |

For **Open NeoPBX when something is printed**, register the fixed link `neopbx-fax://printouts`
to show the app. It has no document, number or other arguments. In the account's printer folder,
look for `agent.json` (`port`, `token`, `pid`, `version`). Before sending the token anywhere, ask
the port for `/app/proof` with a fresh random nonce and compare the answer with the HMAC you compute
from the token: an `agent.json` left behind by a program that ended without its cleanup (a crash,
a Windows sign-out) names a port anything may listen on. If no program proves itself there, run
`neopbx-fax-printer background on --from-stdin --dir <folder>` as the account, with the same
first line. This sets up sign-in, starts the program now and returns. Read `agent.json` again.
Keep its token private. The program itself starts with `run --background` and reads the queue
value from the account's key store, not from a pipe.
On Linux and macOS start it whenever the account has a queue, whatever the setting says, and post
the setting to `/app/agent/mode` (`{"open_app": false}`: a print waits in the queue and nothing
opens the app; `true`: the print waits in the queue and the program opens the app). Either way the
program takes nothing while no app follows its events, so nothing waits in its memory that a
log-out could lose.
Both `background on` and `run --background` exit with code 4 when run as root or with an
elevated Windows token. Use the foreground printer in that case. Restart NeoPBX without
administrator rights to take printouts while the app is closed. On macOS `background on` exits
with code 5 while the app runs from somewhere other than `/Applications` or `~/Applications` (its
disk image, a translocated or temporary path): use the foreground printer, and the sign-in entry
comes at a start from Applications.
Only one program at sign-in runs for a folder: it holds a lock on `agent.lock` there for its life
and notes its computer's name in `agent.host`. A second one ends at once; one that gets the lock
deletes an `agent.json` left behind. When another program holds the port the queue sends to, the
program at sign-in holds what CUPS would send, moves to another port and runs on; it releases
nothing until the queue sends to its new port. `POST /app/printer` then answers `port-taken` where
only the set-up step with the admin prompt can point the queue there: say "Another program uses
the fax printer's port. Set up the printer to move it to a free port." and offer **Set up the
printer**. A folder that roams with the account (a network home, a redirected
AppData) is shared by the account's computers, and only one of them runs the printer at sign-in:
on another computer `background on` and `off` exit with code 6 and print
`{"background":"elsewhere","host":"<name>"}`, and Settings says "The fax printer is in use on
<name>.". GET `/app/printer` carries `lost` (#1566) until the app posts `/app/lost`.
Prove the program with `/app/proof` before every use of its port: when you attach, before the
first event request, before each reconnect, and before each request while no event stream of it is
open (a kept queue, the sign-in after one). Once it ended, another program may answer on its port.
A program that does not prove itself is sent nothing and asked for nothing; read `agent.json`
again, since a program the system started again has a new token. If what answers there still does
not prove itself, say "Another program uses the fax printer's port." with **Set up the printer**,
and leave the program at sign-in on.

Offer any pages already in `GET /app/printouts` separately from jobs still in the spooler.
Send `POST /app/printer` to enable the queue before following `GET /app/events`. An open event
stream tells the program that an app is there to receive printouts. Closing the stream leaves
the program running. To change builds, ask the idle program to quit, wait for `agent.json` to
go, then run `background on` again. `background off --dir <folder>` stops the idle program,
removes the sign-in entry and removes its copy of the queue value. Keep the app's own copy
until the printer reply says to delete it.

The first event on every connection is `{"type":"printouts","replay":true,"jobs":[...]}`.
An empty array means no outstanding work. Replace the previous set on every event. Match by
opaque `id`, never by position. A job keeps its ID and `received_at` through these states:

- `receiving`: the program has admitted a request but has not accepted a document yet.
  A request can end here. Do not open anything.
- `pending`: the program accepted the document, before conversion. Both fresh and waiting
  jobs get this event. For example, a fresh job can arrive as
  `{"type":"printouts","jobs":[{"id":"0123456789abcdef","state":"pending","offer_only":false,"received_at":"2026-12-13T08:15:00.123Z"}]}`.
  A client may open a preview in progress once for a new live `pending` ID with explicit
  `offer_only: false`. Never do that on replay or for an unknown or waiting job.
- `listed`: the pages are ready under the same ID in `GET /app/printouts`.

A cancelled, discarded, joined-away or sent job disappears from the next set. A refusal
also names the ID at the top level: `{"type":"refused","id":"0123456789abcdef","reason":"unreadable","jobs":[]}`.
The other reasons are `too_many_pages` and `full`. Reconcile the whole set even on a refusal.
A slow reader can miss intermediate sets but never a refusal, and the last event always
carries the current set. The program sends a set only when it changed, but reconcile by ID
anyway and never treat a known ID as a new job. A reader that stays far behind loses the stream. Reconnect
for the current set, not a history.

At a sign-in change, buffer events and read `GET /app/jobs`. Offer all IDs already present,
including `receiving` IDs, without opening them automatically. Keep that decision when
processing buffered events and later pages. Retry a failed read without assuming an empty
set. This boundary does not depend on the clock. A job still in the system queue has no
program ID until the program admits it.

The first line and printer replies include `waiting` when the program knows the print queue's
contents. `{"count":0}` means empty. A missing `waiting` means unknown, for example when CUPS is
unavailable. A positive count comes with `since`, the oldest job's time in UTC (RFC 3339 with milliseconds).
On startup and after a pause (`kept`, `stuck` or failed set-up), the program answers printer
queries but accepts no CUPS jobs until it has checked the queue and counted the waiting jobs.
If a delivery interrupts the count, the program counts once more before accepting jobs.
If that count is interrupted too, the reply omits `waiting`.
Buffer printout events until `want: true` returns `ready`, including across retries. Use that
reply's `waiting` rather than adding it to the hello count. The count is for the notification
only. A phone system going offline does not undo `kept`.

For each managed printout, the events, `GET /app/jobs` and `GET /app/printouts` give `offer_only` from acceptance and, when known,
`queued_at` (UTC, RFC 3339 with milliseconds, `.000` where the print system keeps whole seconds). Use that time for the waiting row, otherwise `received_at`.
Always offer `offer_only: true`, even after a zero count. Never open or send it automatically.
Only `false` identifies a fresh job. The print that made the program at sign-in open the app
(P149) comes with `false` too when the app takes it within two minutes: open its sender once the
page of the signed-in system listens, and only then (in the native app, only while the app is not
locked). Prints that waited from before stay offers. On CUPS the program checks the single processing
job in the local queue. Its creation time must be later than the last activation of the printer
on the same computer. Any ID present at startup or activation stays an offer even if the clock
moves back. CUPS records whole seconds, so the activation second itself, a missing or future
time and an ambiguous job are offers too. A routine check of a ready printer does not start a
new activation. On every system `want: false` marks all accepted work `offer_only: true`,
including pages already listed and conversions that finish after sign-in. The app need not
have read the list before signing out.

On Windows the program checks the full queue, including jobs still printing, and the account's
spool file before taking deliveries. A file already there is offered, and every other job
stays held until the program has taken it. If a file and jobs are
both present, the program cannot tell whether the file belongs to one of them, so the count
is unknown. For a released job it uses the job number and submission time from the spooler.
Jobs present at activation, submitted no later than activation or missing a reliable time
are offered. If the spooler cannot be read at activation, every job the program finds at its
next successful read is offered too. A cancelled job does not change how a later print is classified.

Read `GET /app/printouts` one request at a time and finish applying each answer before the
next read. If events arrive during a read, read again. Both printer routes report `pending`:
incoming documents the program has admitted, documents in line and conversions in progress.
`want: false` stops new admissions. After `kept` or `off`, close standard input only when a
fresh list is empty and its own `X-NeoPBX-Pending` is zero. The list and header come from
one snapshot. Retry failed reads with backoff even when the phone system is offline. An error
or a missing header does not mean empty.

When leaving the sign-in program running, close the event stream without pausing it. For a
program that ends with the app, post `pause` to `/app/quit` and wait for the answer. If `listed + pending`
is positive, ask whether to discard that many printouts. On cancellation post `resume` to the
same route. Retry a failed resume with backoff and do not show the printer as ready until it
answers. A print submitted during the question and delivered after Go back is a fresh print
and opens like any other. This is intended.
Only after confirmation post `discard`. None of the quit actions changes the installed queue.

After a quit pause or `want: false`, closing standard input ends the program once nothing
remains or the app has confirmed discard. If the app crashes or is killed without pausing,
the program exits within seconds to free the installed printer's port. Accepted work that
has not reached the app is lost, including pages still converting. Jobs still in CUPS stay
there and are offered on the next start. The program keeps how many accepted printouts it
holds in the file `held` in its folder, a number and nothing else. When a program ends with
printouts still held, the next start puts that number in its first line as `lost` (absent when
nothing was lost). Tell the person once, by count only, to print them again. After a confirmed
discard the number is zero.

If removal cannot reach CUPS, the reply is `stuck`. Keep the registration and saved value and
try again. A `failed` reply with `message: "registration_not_saved"` means the program could not
save the change. Report that the printer needs setting up again, also if the app cannot save or
delete the queue secret.

What the native app does:

- start the program with `run --dir`, `--media=letter` where people print on Letter and `--icons`,
  hand it the secret on its first line of input, read its first line, and close its standard input
  to stop it;
- keep the secret sealed in the system's key store (else a file of the account's only), replace it
  when the answer of `POST /app/printer` has `secret_changed` (with `secret`, missing or empty to delete it), and
  never write it into a log;
- follow the events: show a new printout in a separate window, and tell the person why on `refused`;
- give its fax sender the printout's pages as a document (`GET /app/printouts/{id}/fax.tif`), the
  next waiting one when the person asks (**Add its pages to this fax**), and offer printouts that
  waited with how many and since when, never opening or sending them by itself; the print that
  opened the app (`offer_only: false`) opens the separate window, but only while the app is signed
  in and not locked;
- follow the program at sign-in through `agent.json`, prove it before every use of its port, and
  find it again when it stops proving itself; on Linux and macOS keep it running whatever the
  setting says, post the setting to `/app/agent/mode`, and never run `background off` at a sign-out
  that keeps the queue; say "The fax printer is in use on <name>." for `background on`'s code 6 and
  "Another program uses the fax printer's port. Set up the printer to move it to a free port." for
  `port-taken`, with **Set up the printer**;
- decide whether the printer should be there (the setting, the administrator's policy file, a phone
  system with the person signed in and a box to send from) and say so with `POST /app/printer`
  (`keep` at a sign-out: a printer an administrator added for the account stays);
- show the printer's state in its settings (`GET /app/printer`), with **Set up the printer**
  (`POST /app/printer` with `admin`) where the account needs an administrator once;
- delete the printout after sending or **Discard** (`DELETE /app/printouts/{id}`), not when
  closing the preview or the full sender;
- follow the fax with `GET /api/faxes/{id}` and say how it went;
- run `neopbx-fax-printer remove` when uninstalled on Windows (not on an update); on Linux the
  deb and rpm remove the computer's fax queues. The AppImage and macOS have no uninstall hook.

The Windows uninstallers of both apps run `remove --discard`: it also takes out the sign-in entry
and ends the program at sign-in, with the printouts it holds.

Everything else stays in the program.

The native app keeps the channel token in memory only, never follows redirects and uses no proxy.
Only `secret_changed: true` on a printer POST changes the separate printer secret in the computer
account's protected store. With that flag an empty or missing `secret` means delete it. A failed
write is reported and retried before another operation. The older program ignores `keep` and
manages its own printer secret. A program that replies `kept` could not remove the queue at
sign-out: new jobs wait in the print system until the app asks for the printer again. An offline
check does not reverse sign-out. The app keeps the process alive while it holds pages.

The data folder is `%APPDATA%\NeoPBX\fax-printer` on Windows (Roaming, also for both uninstallers),
`~/Library/Application Support/org.neopbx.app/fax-printer` on macOS and
`$XDG_STATE_HOME/neopbx/fax-printer` on Linux (`~/.local/state` by default).
Only Electron passes `run --debug` when it runs with `NEOPBX_FAX_PRINTER_DEBUG=1`.

`neopbx-fax-printer add --dir <folder>` puts the account's printer into the system (on Linux and
macOS with the secret on standard input) and `neopbx-fax-printer remove --dir <folder>` takes it out
and deletes its spool (the Windows uninstaller runs it); both print the printer's state as JSON, and
with `--admin` ask for the system's admin prompt. `neopbx-fax-printer cups-setup add|remove --dir
<folder>` is the admin step on Linux and macOS, run as root by that prompt. With or without the
prompt, removal ignores the folder. It takes out every NeoPBX fax queue that allows only the
requesting account and points to `ipp://127.0.0.1:<port>/ipp/print`, including duplicates on
different ports. A matching name alone does not make an office printer a fax queue.
On Windows an administrator can set the printer up for another account with
`add --dir <that account's folder> --account <name>`, run from a program that has the
administrators' rights. The program only reads that account's folder and writes nothing there,
whoever owns it; that account's own app records the printer at its next start. With the
administrators' rights the program writes and deletes only in its own account's profile and AppData
folders, and only where every folder on the way is a plain folder (no link or junction) that sits
inside the one before it; `add` without `--account`, `remove`, `run` and `background` refuse any
other folder with exit code 2 and change nothing.
Through the admin prompt the step acts only for the account that asked; the step reads that from
the program that started it, and a process that started after the step does not count as it.
With `NEOPBX_FAX_PRINTER_ASK_WINDOWS=1` the program asks Windows' prompt for its administrator's step
even when it has the rights already (the Windows runner's tests take the prompt's way with it).
On Windows the printer writes into the local AppData in the account's profile,
`<profile>\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`, the folder the elevated step
takes from the profile; folder redirection by group policy does not move it, and where the system's
known folder for the local AppData was moved elsewhere the printer still writes into the
profile's. The printer's folder with its state stays in the roaming AppData where the app keeps
its data. The program takes the local folder when `--dir` is the app's own folder in the
account's roaming AppData (also a redirected one), or another account's roaming folder, also one
on a share, given with `--account`. An app started with `--profile` keeps the spool in its own
folder, and Windows setup refuses it with `state: "failed"` and `message: "profile_mismatch"`;
Settings says to start NeoPBX without `--profile`, the one case left that gets that message.

A printer set up before the spool moved (its port in the roaming AppData) keeps working as before
(P140b): the program goes on using it and its old folder until an administrator's step points it
at the local folder. The printer itself stays, with its queue and
whatever waits in it. The program tries that step with the account's own rights at every start,
which works for an administrator without a prompt; in both apps a standard account sees once, in a
notification at the first start after the update, "NeoPBX Fax works as before. An administrator
sets it up once more to finish an update.", and after that the same sentence in Settings with
**Set up the printer**, which asks for elevation once. Cancelled, the printer goes on as it was.
Once moved, a printout left in the old folder moves along and is taken first, and the old folders
go; a program that starts after the move does the same with what is still in the old place. A
running program also follows a move another step made (an administrator's `add --account`, the
app in another session): its next set-up finds the printer on the local file and its spool goes
there. With a move pending, setting the printer up again (off and on) sets it up for the local
file. The step removes the old port once no printer uses it (on the runner it went also with a job
held through the move); where the spooler still held it, the next elevated step, set-up or
removal, removes it. The account's own attempt runs once a run of the program, the elevated one
whenever Settings asks for it. Only where the roaming AppData is redirected to a share, where
the old printer never worked, the printer counts as not set up yet, and the administrator's set-up
points that old printer at the local folder too instead of adding a second one. The step
re-points only a printer whose descriptor gives the account the rights to print and to delete it
and lets no other account print (besides the system, the account's app containers and the
administrators); a printer whose descriptor it cannot read, or whose port is a local AppData's
spool file, it leaves where it is.
`neopbx-fax-printer serve --port N --secret S` runs only the printer, for the conformance tests.

## How to print to fax

1. Sign in to a phone system in the app where you may send faxes: a fax box you read, or the
   permission `fax.send` for a department's boxes, and an extension of your own.
2. Print from any program and pick the printer **NeoPBX Fax**. Pick the paper as for a letter, A4
   or Letter, portrait or landscape.
3. In the native app the fax window opens in front, a window of its own, while the main window
   stays in the tray. It comes up as soon as the print reaches the computer's print queue, with the
   document's name and the cursor in **To**, and shows the pages once they are drawn.
   Turn the pages with the arrows. Type the number in **To** or choose a contact's fax number or a
   recent recipient. Choose **From** if you have more than one line. **More options** takes the
   pages, recipient and line to the full sender, where you can add a cover page. Electron opens
   the Fax tab's sender directly. A call in the app goes on.
4. Choose **Send fax** or press Enter in the preview. A refusal leaves the pages there and says
   what to change. A notification says when the fax waits, went out, or failed and why, with what
   to do about it (busy and no answer: send it again later from the list of sent faxes; not a fax
   machine; no right to call the number: ask the administrator). A click opens the fax in the
   app's Fax tab (`/phone/fax?box=…&fax=…`).

In the native app the fax window stays after **Send fax** and shows how far the fax is: the page, about
how long it still takes, and **Stop fax**. A fax that is out says so and the window goes; one that waits
for its next try says when; one that failed says why and offers **Send again**. Closing the window
leaves the fax alone: the app shows it above every page outside **Fax**, under the strip's Fax entry and
in the tray's menu. The next printout takes the window over.

A second printout waits. Choose **Add pages** in the preview, or **Add its pages to this fax** in
the full sender, for a document printed in parts. Closing the preview or pressing Escape keeps
the printout in **Fax**. **Open** there brings the preview back. **Send fax** or **Discard** releases
the current printout, including joined pages. Closing the full native sender keeps it in **Fax**
too, as closing the web caller's sender does in Electron. Both offer older printouts in Fax with **Open**
and **Discard** (asked first).

A printout that is not opened is never silent. The native app offers waiting printouts with their
count and the time of the oldest once the active phone system can send. When printouts start to
wait (none waited before), Electron shows a notification with the reason where it knows it
("Sign in to Fernhill IT to send this fax." or "Fernhill IT cannot be reached right now."); a click
shows that system's Fax tab. The tray's menu names waiting printouts under its status line. A
printout whose pages cannot be read is reported ("The printout could not be read. Print it again.")
and let go, so the ones after it are not stuck behind it.

Printouts live in the printer program's memory. The sign-in program keeps them when the app quits.
When the program ends with the app, quitting NeoPBX while some wait, even if they are still being converted, asks first ("2
printouts are waiting and will be discarded", **Go back** or **Quit and discard**). When the
printer program cannot say how many wait (a program of another version, or one that does not
answer), the question says so instead of taking none: "Printouts may be waiting. Go back to check
the printer or quit and discard them." In the native app a program that does not answer at all
keeps the app open and says the printer is unavailable. Signing out of
the last phone system stops new admissions and removes the printer when the account can do so and
nothing waits in it. A queue with prints waiting in it stays, also for an account that may remove
it, and they are offered at the next sign-in; only the person's own Discard or removing the printer
in Settings drops them. Otherwise the queue stays and new jobs wait in CUPS. The program keeps printouts for the next
sign-in without asking or discarding. The native app stops the program only after a fresh list
is empty with zero pending, so pages still being converted are offered too. A call, Settings or a change of tab
leaves a draft in place. Only sending or discarding releases the printout.
NeoPBX never holds or delays a shutdown, restart or sign-out of the computer (P141). When the
session ends, both apps quit without the question and the printer program stops taking jobs at
once: what is still in the system's print queue stays there and is offered at the next start.
What each system tells the apps: on Linux logind's PrepareForShutdown and the session's SIGTERM
and SIGHUP, on macOS the workspace's power-off notice and loginwindow's quit event with its
reason (logout, restart, shutdown), on Windows WM_ENDSESSION on the Electron app's windows. The
native app on Windows and Linux never answers the session's end with a question, so the system
ends it. A page of the phone system that holds its unload (the console's call flow editor with
unsaved changes) does not hold the Electron app's quit then, and should anything still hold it
the app ends five seconds after the signal. The end of the session counts for 30 seconds: after a
logout another program cancelled, a later Quit asks again. Printouts the program already took
live only in memory and are not written anywhere to carry them over; the program counts a
printout before it takes the file from the Windows spool.
If NeoPBX ended without that question, because it crashed, was killed or the computer's session
ended, the printouts it held are gone. At the next start the app says once how many ("2
printouts were lost when NeoPBX closed. Print them again.").

Printouts that waited are offered, never opened or sent by themselves (P93): ones printed while you
were signed out of the phone system on screen (the printer stays while another system has you
signed in) and ones printed while NeoPBX was closed. When the page starts listening it says "2
printouts waiting since 08:15", and the Fax tab offers them with **Open**.
Both apps offer waiting jobs however late they arrive, even if a new job overtakes one.
The native app reads `waiting.count` and `waiting.since` at startup and on return from `kept`.
It waits for `ready` before handing over pages. The activation count replaces the startup count.
With no per-job marker, the native app offers deliveries from an existing queue of unknown size
and treats a known zero as empty. No timer turns a waiting printout into a new one in the native
app. Without a count or a marker, Electron treats printouts in the first 45 seconds after startup
and in the 20 seconds after each of them as waiting ones.

Printing while the app is closed opens it, in both apps; that print opens the fax sender once the app is signed in and not locked (the native app's fax window; its main window stays in the tray unless the app is locked or signed out), and prints that waited from before are offered. The printer
program runs from the account's sign-in for that, as the account and never elevated, and takes
no printout while no app follows its channel, so the job waits in the computer's print queue,
and it opens the app through its link `neopbx-fax://printouts` with the system's
own opener (`xdg-open`, `open`, Windows' own call `ShellExecute`). The link carries nothing
from the printout, and nothing a printout or another account sends can change what is started.
With CUPS every print is held in the queue from the moment it is made: the queue's
`job-hold-until-default` is `indefinite`. A queue set up before that is set up again: an account
that may manage printers does it at once, any other account sees "NeoPBX Fax works as before. An
administrator sets it up once more to finish an update." with **Set up the printer**, and until
then the program holds each print it finds, about a second after it is made. A program that prints
and asks for its print to go at once (`job-hold-until` `no-hold`, as `lp -H immediate` does) is
not held by the default; GTK's print dialog does not ask so. The program releases one print
at a time (an owner may release its own jobs), and only while the queue sends to the port it
listens on and it has just proven so to itself, by asking its own port for the proof of its
channel's token; while the person is signed in; and while an app follows its events. It releases
the next one once the one before arrived. A print CUPS would still send otherwise (a retry, a print
on its way when the app went) is held again. A print the person held for later in another way
(`lp -H` with a time) or one CUPS holds for something else stays as it is; one held with
`lp -H hold` is released like the rest. With no app there, a print opens the app (at most once a
minute), and the print that opened it opens the sender once the app takes it, when the page of the
signed-in system listens within two minutes; prints that waited from before are offered. On
Windows the spooler holds the jobs the same way until an app shows them. The setting **Open
NeoPBX when something is printed** (Settings, **Fax printer**, on by default) turns that off. On
Windows the program then ends with the app and the printout waits until the app
runs. On Linux and macOS the program stays and prints wait held in the queue, offered at the
app's next start. Signed out of every phone system, prints wait in the queue and nothing opens the
app until the next sign-in. The
native app follows only its own build's program at sign-in: one of another build (left by an update)
quits at the first moment it holds no printout, and the app starts its own copy; a printout that waits
in the old one is never lost for it.

A CUPS queue sends to a port on the loopback address, which any program of the computer could
listen on once nothing of the account does: after a crash or a kill, while the program restarts,
or before it starts. So nothing is ever on its way to that port while no program of the account
listens there: a print goes out only once the program released it, and only one at a time. A print
that is on its way when the program is killed or crashes, and the queue's secret with it, can
reach another program that takes the port in that time: a print of one page is on its way for
about a second, one of 40 pages for several seconds. A program that is ended (a sign-out, a
shutdown, an update) holds that print first. After an end without the program's cleanup, the
queue gets a new secret at the next set-up where the account may change its queue itself; for any
other account the secret stays until the next set-up step with the admin prompt. The program of
the account runs from sign-in for the whole session while
the queue exists, started again when it dies, whatever the app does. Before it ends (sign-out,
shutdown, a kill that leaves it time), it also holds whatever CUPS would still send. When another
program holds the queue's port at the program's start, the program moves to another port and runs
on, and releases nothing until the queue sends there (the program tells a moved port from the
queue's address in CUPS, so a later session says it too): an account that may manage printers points
the queue there at the app's next look, any other account sees "Another program uses the fax
printer's port. Set up the printer to move it to a free port." in Settings, and **Set up the
printer** does it with an administrator's password. The program never ends and restarts in a loop
over a taken port.

The program at sign-in is a systemd user service (`~/.config/systemd/user/org.neopbx.fax-printer.service`,
`Restart=on-failure`) on Linux, or an XDG autostart entry
(`~/.config/autostart/org.neopbx.fax-printer.desktop`) where the account has no systemd user
manager; a launchd agent (`~/Library/LaunchAgents/org.neopbx.fax-printer.plist`, kept alive
unless it ended by itself) on macOS; and the value "NeoPBX Fax" of the account's `Run` key on
Windows. On Linux and macOS it runs a copy of the program in the printer's folder (`agent/`), so an
update of the app never finds it in use and the copy is still there when the app is gone. On Windows
it is the installed program itself, and the app writes the entry: antivirus programs take a program
that copies itself into a person's data and enters the copy to start by itself for a harmful one
(#3060). There an update and the installer ask it to end first; one that holds printouts stays, and
the update says so. The copy that 1.0.0 kept goes at the app's first start. The new app replaces
a program of an older build once it holds no printout, and a printout that arrives in between
waits in the queue. It goes with the printer: turning the printer off, signing out of every phone
system with nothing waiting, turning the setting off on Windows, and uninstalling take the entry
out and end it; the Windows uninstaller ends it also when it holds printouts, which go with the
app. The deb's and rpm's removal takes the queues out but cannot reach each account's home: the
program notes how the app was installed (`agent/app-kind`, from the `package-kind` file next to
the app's program) and, at its start and every 10 seconds while it runs, looks whether that
program is gone and `dpkg-query` or `rpm -q` no longer has `neopbx-desktop`. Then it takes out
its entry, its copy and the printer's state at once, unless prints still wait in a queue. An app that went without
its uninstaller (a Mac app moved to the Bin, an AppImage deleted) is noticed by the program at its
starts, from the app's place noted in `agent/app`: once starts on 14 different days found the app
missing, with none finding it in between, and no print waits in the queue, the program takes the
queue out, then its entry and its copy. A start with a wrong clock adds one day at most. An app
missing at one start (an update by hand, a renamed or moved AppImage, a disk mounted after
sign-in) changes nothing, and a start that finds it again starts the count anew
(`agent/app-missing` lists the days). Where only an administrator may take the queue
out, it stays, and the program keeps its port with prints held in the queue. On Windows the program has no
console (a program of the GUI subsystem), so its start at sign-in opens no window, and it waits for
no signal at a sign-out or shutdown: Windows ends it at once, and the session's end never waits for
it (P141). On Linux and macOS a signal (SIGTERM, SIGHUP) ends it with code 1, so systemd and
launchd start it again unless the session ends.
What the program at sign-in reports, such as a failed attempt to open the app, goes into
`agent.log` in the printer's folder, readable by the account only. Past 1 MB it starts again, also
while the program runs, and keeps the part before as `agent.log.1`. Like the program's other output
it holds no secret, no token and nothing of a printout, and of a refused request only its kind:
no text the client chose, and five a minute with a count of the rest.

Windows writes every printout into the same file, so the program lets the spooler print the
account's jobs one at a time: it pauses each job as it comes (an account may pause and resume its
own jobs) and resumes the next once it has taken the last one's file. The spool folder exists only
while that one job is written, so any other job, also one printed while the app is closed or after
it crashed, cannot be written: the spooler keeps it with an error until the program releases and
restarts it.

## What each system needs

If the account cannot add its own queue, choose **Set up the printer** in **Settings → Fax**.
The system asks an administrator once. On Linux and macOS this changes the account's fax queue,
not its group memberships. The native app never requests the older CUPS setup that changed groups.

| System | How the printer gets there | Rights | What the installers do |
|---|---|---|---|
| Linux | A CUPS queue `NeoPBX_Fax` (Linux's print dialogs show the queue's name; a second account of the computer gets `NeoPBX_Fax_<account>`), described as "NeoPBX Fax", whose driver CUPS builds from the printer itself (`ppd-name everywhere`). The program adds it over cupsd's local socket. | An account that administers the computer (in `sudo`, `wheel` or `admin`) adds it itself, without a password. Any other account sees "An administrator adds the fax printer for your account once." and **Set up the printer**: pkexec asks for an administrator's password (on a deb or rpm with the sentence "NeoPBX wants to add its fax printer for your account, or take it out again."), and `neopbx-fax-printer cups-setup` adds the queue of the account at the prompt as root, under a fax queue's name only; from pkexec the program runs that step and nothing else, since polkit cannot limit its arguments. The account never joins CUPS's admin group, which would let it change every queue of the computer, another account's fax queue among them. Such a queue stays while the person is signed out: what they print waits in CUPS, and at the next sign-in the window says how many waited and since when, and offers them. Turning the printer off asks an administrator once. | Removing the deb or rpm takes every account's fax queue out of CUPS; an upgrade keeps them. The AppImage has no uninstall step: turn the printer off in the settings before deleting it. |
| macOS | The same CUPS queue, shown as "NeoPBX Fax". macOS's cupsd does not build the driver itself: `lpadmin -m everywhere` builds it from the printer's address without the secret, and the address with the secret goes in over the socket. | Administrators add it themselves. A standard account gets **Set up the printer**, which shows macOS's password dialog once ("NeoPBX wants to add its fax printer for your account to this Mac."); the admin step adds the account's queue as root. The queue stays while the person is signed out, as on Linux. | None: a macOS app is removed by moving it to the Bin, which runs nothing. Turn the printer off in the settings first, or remove it in System Settings, Printers. |
| Windows 10 and 11 | A printer "NeoPBX Fax" on Windows' own Microsoft Print To PDF driver, whose port is a file in the account's local AppData (`NeoPBX\fax-printer\spool\printout.pdf`). The program takes each printout from there and draws its pages with Windows' own PDF renderer (`Windows.Data.Pdf`). Its security descriptor lets only this account (and the system, which Windows needs) print to it; administrators may not. Windows' IPP class driver against the IPP printer was the first choice: Windows adds that printer and renders a printout, but on the GitHub runners its IPP port never sent the job (#1112). | Windows adds local printers only for administrators: the app tries with the account's rights, and when Windows refuses, **Set up the printer** asks for elevation (UAC) once. The printer's security descriptor lets the account delete it, so turning the printer off, signing out and uninstalling need no administrator; its port stays behind (only administrators delete ports) and the next set-up takes it again. If a printer cannot be removed, Settings says so and **Remove the printer** asks for elevation once. The administrator's step is the program itself (`neopbx-fax-printer admin-step add|remove --sid <SID> [--queue <name>]`), which the program starts with raised rights (UAC) or runs in itself when it has them already; it runs no script. With an install for one account (the setup program, not the MSI) the program Windows raises sits in that account's own folder, which the account can change; and a build without a code signature shows no publisher in the prompt. It checks each argument itself: the account by its SID, the printer's name only if it is "NeoPBX Fax" or "NeoPBX Fax (<account>)". It takes the account's spool file from the account's profile in Windows' list of profiles (under `AppData\Local`; removal also takes a printer from before under `AppData\Roaming`), refuses a junction anywhere on the way, and does the printer's work through the spooler's own interface. The app checks first that the file is the one it writes to, and makes the folder itself, as the account. Removal takes the printers on the account's spool files, whatever their descriptor. When another account's printer has the name "NeoPBX Fax", the step names the account's "NeoPBX Fax (<account>)"; when both names are taken it says so (`name_taken`). | Uninstalling runs `neopbx-fax-printer remove`, which removes this account's printer. An update keeps it. |

Setup and removal leave the account's existing group memberships alone, including any rights an
administrator already gave it to manage printers.

The builds are unsigned (P60). Nothing of the printer needs a signature: Microsoft Print To PDF
and CUPS's driverless printing are the systems' own. Unsigned builds still bring the warnings of
[apps.md](apps.md#signing-notarising-and-updates) when they are installed.

## Only this person's printouts

- In Flutter the printout goes as TIFF bytes to the active system's sender, never through a web
  page. A different system cannot take over an open printout. A printout that waited belongs to
  the computer account: the next person signed in to NeoPBX there may choose to open it.
- In Electron the pages reach a page only through the app's own bridge (`window.neopbxDesktop`), which the
  app's preload makes only in the top frame of a configured phone system's own origin; the main
  process answers only that frame (`validatedBridgeHost`, at every call) and hands a printout only
  to the page of the system on screen that listens; a system in the background cannot take one.
  Taking or discarding a waiting printout needs a click on the page, one call per click (a trusted
  click with its transient user activation, checked in the preload), and the window on screen
  (checked in the main process), so a script on the page cannot take printouts by itself; only a printout the app pushes opens without
  a click. Nothing comes through a URL parameter, a global another page
  could call, or `postMessage`. The pages cross as data (one TIFF), never as a path the page could
  ask the app to read. A printout can come from any program on the computer, so the sender treats
  it as an upload from a stranger: the server's preview and limits judge it as any file.
- The printer listens on 127.0.0.1 only, on a port of its own (20000 to 32000, kept in the app's
  data), and refuses requests whose Host is not the loopback address, so nothing from the network
  and no web page reaches it.
- Every print job over IPP needs the account's secret (32 random bytes, written as lowercase
  letters and digits): in CUPS as the password of the printer's address, which CUPS shows to no
  other account (`lpstat -v` shows `ipp://127.0.0.1:<port>/ipp/print`). Without it the printer
  answers what it is and takes nothing. The secret is new each time the queue goes into CUPS (at
  every admin set-up too), and taking the queue out deletes it.
- On a computer with several signed-in accounts each has a printer of its own. Another account
  cannot print through it: CUPS takes jobs for the queue only from its account
  (`requesting-user-name-allowed`) and checks who is on its socket instead of the name a program
  claims (`printer-op-policy` `authenticated`, so `lp -U` with another account's name is
  refused), and the Windows printer's security descriptor grants printing to its account and to the
  system only (P146a; Windows does not create the printer without the system's right). Administrators
  cannot print to it.
- On Windows the account may manage every document on its own printer. Windows' spooler says nothing
  of a job's owner by SID (the security descriptor of `JOB_INFO_2` is empty, seen on the runners), so
  the rule goes by who may print at all: a job whose user is the system account (its name looked up
  from S-1-5-18) is taken out, and the app says once "A print from another account was removed.
  NeoPBX Fax takes prints from your account only."; it is never taken, counted or offered as the
  account's. Every other job is the account's own; no name of a user is compared with the account's,
  which also holds on Entra ID. On a printer that still has the descriptor from before (until the
  administrator's step of P140b gives it the account's), a job the account may not take out keeps the
  program from letting the account's own jobs print until it is gone, so it never prints into the
  account's spool file.
- A file in the spool folder that the program did not release a job of the account's for never
  becomes a printout: a file that lands there while the folder is there (a print of the system
  while one of the account's jobs is written, or a file a program of the system writes while the
  app is closed) is deleted and said once, with the same notice as a print of another account. When the queue takes
  that print out as it is written as well, it is still said once. The program writes a mark
  (`released`, next to the spool folder, with the job and the time) before it releases a job and
  deletes it once the job's file is taken. At the next start a file in the folder is taken only
  when the mark is there and the file was written between that release and the five minutes a
  released job has to land; any other file is deleted and said to the app once it connects. A
  printout that waited in the folder from before the move (P140b) comes along marked as released
  when it was written, and is offered. An earlier version of the program marked nothing: at the
  first start of one that does (no `release-marks` file beside the spool folder yet), a file there
  is that version's printout and is taken once; the file is written then, and from that start on
  an unmarked file is never the account's.
- What this leaves: the spool folder, and so the file the printer writes into, is there while a
  released job is written, while its printout waits for the person to sign in, and after the
  program ended with a job on its way. A print of the system to this printer does not land there:
  on Windows Server 2025 the spooler fails to write it into the account's folder, and it waits in
  the queue until the program takes it out. A program running as the system that writes a file into
  the folder itself in that time can replace the account's file before the program takes it, and
  its document is then shown as the account's printout, as can a file written there between the
  update and the first start after it. That needs such a program installed by an administrator; the
  system can read the account's files anyway, so nothing of the account's goes anywhere.
- The account's descriptor leaves administrators the right to read and change it, and to manage
  documents, nothing more: Windows' own tools (Settings, Print Management, `Remove-Printer`) refuse
  them. An account removes its printer by uninstalling NeoPBX or with
  `neopbx-fax-printer remove --dir <its folder> --admin`; an administrator removes another account's
  printer with `neopbx-fax-printer admin-step remove --sid <that account's SID>`, run from a program
  that has the administrators' rights; that account's app asks for the printer again at its next
  start. The administrator's set-up step adds the
  printer with the account's descriptor from its first moment and sets it again as its last step,
  after re-pointing the printer; a repair first gives the printer the account's descriptor with full
  rights for the administrators, which cuts every other account off before their waiting prints are
  taken out, and makes the administrators the printer's owner again. Only a step with the administrators' rights sets the owner; the account's own set-up writes the access list alone, as Windows refuses it the administrators as owner. A removal Windows refuses at first gives the administrators every right and makes them the owner, then deletes the printer. A step cut off in between (a crash, a closed window) can
  leave the administrators able to print, or Windows' default, which lets every account print. The
  program reads its printer's descriptor (the account may read it) and calls the printer ready only
  when that works and nobody but the account, the system and the account's app containers may
  print, and nobody but the account, the administrators and the system may change who prints (write
  the access list, take ownership, or own the printer), also a printer from before on its earlier
  port; anything else needs setting up, and the
  next elevated set-up step puts the account's descriptor back (and moves a printer from before,
  P140b). The descriptor is read entry by entry: Windows' shorthands for a mask (`FA`, `KR`, `KX`
  and the like) count with the rights they stand for, and a descriptor it cannot read whole, a right
  it does not know, or an object or conditional entry for anyone else counts as letting another
  print.
- Besides the account, two others may print to its printer, each for a reason: the system, without
  whose print right Windows does not create the printer (a print of the system is taken out and
  said once, never offered), and the account's own app containers (`AC`, Windows' default for
  printers, and the printing capability Windows adds to a new printer, `S-1-15-3-1024-…`; within an
  app container Windows also checks the account's own rights, so these grant nothing beyond what
  the account itself may). Only a printer that no other account may print to counts as ready.
- A printer of the account that other accounts may print to (one from an earlier build, or one
  whose descriptor someone changed) is "set up again" (`set-up-again`): the app says once that "The
  fax printer needs setting up again by an administrator" and shows it in Settings, with the
  step, while it lasts. The step repairs it in place: the printer on the account's own spool file
  (the local one, or the roaming one from before the move) keeps its name and its queue, is pointed
  at the local folder and gets the account's descriptor; prints of other accounts waiting in its
  queue are taken out, so none becomes the account's printout. It never adds a second printer.
  The program's `remove` takes such a printer out as well.
- A step that fails says what to do in the person's language, one sentence per cause: both of the
  fax printer's names are taken by other printers (`name_taken`), the app writes elsewhere than the
  account's profile (`profile_mismatch`), an administrator is needed (`needs-admin`), the prompt was
  closed, or try again and restart the computer if that does not help (`step`). Each cause has its
  own exit code from the administrator's step, through the prompt too. Windows' own words go into the
  program's log, never to the person; the raised step passes them back over a pipe the asking
  program makes.
- On Windows the printouts go into the account's own local AppData folder, and the program moves each one away
  from the spooler at once. The spooler writes that file as the account, so a junction in the
  folder leads nowhere the account could not write itself, and other accounts cannot reach the
  folder. The account may delete its printer but not change it. Even when run by an administrator,
  removal checks that the printer grants the requesting account both print and delete rights
  directly. The second account to set up gets the name "NeoPBX Fax (<account>)".
- The secret is never on a command line or in a log: the app keeps it sealed with the system's key
  store and hands it to the program on its standard input, CUPS gets it over its socket, and the
  admin step on its standard input (on macOS in a file of the account's that it reads once and
  deletes). On macOS the program at sign-in keeps its copy in the account's login Keychain through
  `/usr/bin/security`, so the item's access list trusts that tool: any program of the account can
  read it there without a prompt, as it can the account's own files. That is accepted: other
  accounts cannot, and a program of the account can print to the account's queue anyway.
- The app's channel needs a token that is new on every start and goes only through the pipe
  between the app and the program, or `agent.json`, which only the account can read.
- Printouts are held in the program's memory only, from the moment they arrive until they are
  sent or cancelled; nothing of them is written to disk. Only their number is, in
  `fax-printer/held`. The printer's settings (port, UUID, name) are in
  `fax-printer/state.json` in the app's data, readable by the account only.

On Windows the printer writes into the account's own folder and has no address and no secret;
its security descriptor is what keeps other accounts out.

## Limits

The printer takes documents up to 512 MB after decompression and 200 pages; the app holds at most
1000 pages waiting. A fax goes out only within the phone system's limits (`GET /api/fax/limits`,
50 pages and 20 MB by default): the sender's preview (`POST /api/faxes/preview`) checks the pages,
the size and the number before anything is sent, and the sender says what to change ("A fax takes
at most 50 pages. Leave some pages out or send two faxes."). Emergency numbers and the outbound
rules are the server's to check, and its refusal shows as it comes.

## The pages

The printer offers PWG raster (sgray_8, srgb_8 and black_1) and Apple raster at 300 dpi, and JPEG,
with gzip and deflate, the same way a printer does. It offers A4 and Letter, portrait and landscape (A4 first, Letter first where
people print on Letter), with margins of 1/6 inch, so programs keep their content where a fax
machine prints it. Every page becomes a fax page 1728 pixels wide at 204 dpi and 196 lines an inch
(fine): A4 keeps its size, centred on the fax line; Letter, a little wider than the line, is scaled
to fit whole, on a page of A4's height as the server sends every fax; a page that lies on its side
is turned to stand upright. Text is cut black or white at the middle; a page that is mostly a
picture is drawn in dots (Floyd and Steinberg). The pages go to the server as one TIFF of MH-coded
pages, written and read by the server's own page code (`fax/document`, WriteTIFF and ReadTIFF).
All of this is NeoPBX's own code under AGPL-3.0; no tool of the computer is called.

## Settings and policy

In the native app, **Settings → Fax → Fax printer** is on by default, and below it **Open
NeoPBX when something is printed**, on by default too; the administrator's `fax_printer` policy
wins over both. Switched off, that row says "Printouts wait in the print queue until you open
NeoPBX.". In Electron, **Settings →
Fax printer** offers **Send faxes from any program with the printer NeoPBX Fax** and, in an
installed app with its default profile, **Open NeoPBX when something is printed**. Both switches
are on by default. Below the settings one
sentence says how the printer is (ready, not set up, needs an
administrator once, no print system, waits for a sign-in, turned off by the administrator) and,
where it helps, the one action **Set up the printer**.

The printer is in the system while the switch is on and at least one phone system has the person
signed in with a box to send from. When every phone system says the person is signed out or has no
fax box, or the switch goes off, the app takes it out. A phone system that cannot be reached
changes nothing.

An administrator turns the printer off for everyone with the policy file of [apps.md](apps.md#policy-for-administrators):

```json
{ "fax_printer": false }
```

The switch then shows as off and cannot be turned on, with the sentence "Your administrator turned
the fax printer off.", and the app takes the printer out. In the native app `true` fixes the
switch on, still subject to sign-in and a sendable box. Leave the key out to restore the person's
choice. The native app's Linux file is `/etc/neopbx/policy.json`, not Electron's `desktop-policy.json`.

## The server's side

The app asks the phone system through the person's own session whether the printer should be
there: `GET /api/auth/state`, `GET /api/fax/boxes?sendable=true` (the boxes one may send from: the
ones one reads and those where `fax.send` reaches together with `fax.view` or `fax.edit`) and
`GET /api/fax/limits`, and follows a sent fax with `GET /api/faxes/{id}`. Flutter uses its own
signed-in sessions, previews and delivery tracking just as for files picked in its sender.
Electron uses the [web caller's sender](web-caller.md).

## Tests

| Where | What |
|---|---|
| `apps/mobile/test/features/desktop/fax_printer_test.dart` | Printer setting, policy, account, refusal notices, waiting, joining and closing the native sender |
| `apps/mobile/integration_test/desktop_fax_printer_test.dart` | Real system print with `lp` or `Out-Printer` through the packaged program's channel to the native sender; a sample account and test fax repository, no outbound fax |
| `neopbx-server/faxprinter` | IPP's encoding with hostile messages; the printer's operations and refusals (no secret, too large, a gzip bomb, another format, bad requests); the loopback server with the secret in the path and as the password, the Host check; the app's channel (its token, pages, TIFF, join, delete); PWG raster in three colour kinds and Apple raster read back pixel for pixel, hostile raster; A4 and Letter on the fax line with the frame at the margins intact, landscape turned upright, the TIFF read by the server's own reader, golden pages (`testdata/golden-pages.json`); CUPS against a fake cupsd on a Unix socket (PeerCred, the queue's address, its account, a second account); the Windows security descriptor and scripts; the state file and its rights; the limits of waiting pages |
| `apps/desktop/tests/unit/fax-parts.test.ts` | The policy, finding the program, the client of the server's routes |
| `apps/desktop/tests/unit/fax-handoff.test.ts`, `fax-bridge.test.ts` | Which page gets a printout: one made now opens the sender and brings the window up; ones that waited, also those the print system hands over right after the program started, are only offered; a second one joins when asked; sent or closed lets them go and the next comes; a page that loaded again gets the first one back and the rest wait again; another system, also one in the background, gets nothing; a frame, another origin or another window gets no answer from the main process; the bridge's values checked both ways; a printout not opened said outside the page once per burst; closing the sender keeps its printouts waiting, Discard lets only the waiting ones go; an unreadable printout reported and let go so the next one opens; one navigation listener per window, the page's own unlisten, take and discard only while the window is on screen |
| `apps/desktop/tests/unit/fax-quit.test.ts`, `session-end.test.ts` | Quitting while printouts wait asks once, with how many, Go back first, and with an unknown count when the program cannot say (another version, no answer), never taking it as none; at the end of the computer's session nothing is asked, also not for a quit held while asking, and which events count as that end |
| `neopbx-server/cmd/neopbx-fax-printer`, `faxprinter/agent_test.go`, `gate_test.go`, `autostart_test.go`, `apps/desktop/tests/unit/fax-background.test.ts`, `fax-link.test.ts`, `fax-handoff.test.ts` | The program at sign-in: a print without an app waits in the queue and opens the app only when the mode says so, the mode kept across starts; the queue holds every print by default; the gate releases one held print at a time, the next once it arrived, only to an app, only while signed in, only on the queue's port and after its own proof, leaves prints held for later or by CUPS alone and holds what CUPS would send otherwise; the print that opened the app opens the sender, older ones are offered; a taken port moves the program, which runs on and says `port-taken`, also in a later session, and its queue stays at sign-out; a queue without the hold default is set up again (`set-up-again` for a standard account); after an unclean end the queue gets a new secret where the account may; the program holds what CUPS would send before it ends; an app missing on fewer than 14 different days keeps the printer, and a wrong clock adds one day at most; code 1 on SIGTERM and SIGHUP, no wait on Windows; another computer named; the systemd service and the launchd agent that start it again; the app running it on Linux and macOS whatever the setting, leaving it on its port for a kept queue, proving it before every use (after its events end, without events, after a restart with a new token) and finding it again, code 6 read from the program's own answer |
| `apps/desktop/e2e/fax-background-cups.sh` (CI job `apps`, Linux, real cupsd) | The program at sign-in with another account that binds the queue's port: after kill -9, after a restart, with the setting off and with an AppImage renamed between sessions, and a SIGTERM while a released print of 40 pages is on its way; nothing reaches the other account, prints stay held, and come one at a time once the set-up step points the queue at the program's new port; a queue whose hold default was taken away is set up again |
| `web-ui/tests/unit/fax/printouts.test.ts` | The web caller's side: nothing without the app's bridge, a printout as a TIFF file named without a path, waiting ones said once and opened only when asked, the ids the sender lets go, Discard through the app |
| CI job `apps`, Linux | `ipptool` with `ipp-1.1.test`, `ipp-2.0.test` and `ipp-everywhere.test` against `neopbx-fax-printer serve`, with sample documents from `faxprinter/testdata/ipp-samples.sh`; `e2e/fax-printer.spec.ts`: the app with the seeded server (its web caller built from the branch) and a fake second system, the printer in a real CUPS, documents printed with `lp`, the web caller's sender driven like a person (pages, a page opened large enough to read and back to the sender, number refused as the server refuses it, a second printout joined, cover page), a printout opening the sender while the web caller shows another tab and the window is in the tray, the fax checked page by page in the server's PDF of it, landscape and Letter, printouts that waited offered and never opened by themselves (right after the printer started, and at sign-in after printing while signed out), the session's SIGTERM and SIGHUP quitting the app at once with a printout open while a question would never be answered, the program ending without the app, a print made meanwhile kept by CUPS and offered at the next start with the held printout said lost, signing out takes the printer away; removing the deb takes the queues out |
| CI job `desktop-fax`, Windows and macOS | `e2e/fax-installed.spec.ts` with the installed app and the fake phone system of `e2e/fake-pbx.ts`, whose page stands in for the web caller's sender over the same bridge: the printer in the system, a print from Out-Printer or `lp` into the sender and to the system, three printouts joined into one fax, printouts made while the app was closed offered once it runs, a second account of the computer refused, signing out and back in, uninstalling on Windows; on Windows a printer from before pointed at the local folder by an administrator's app at its first start, with a job held in its queue and a printout from the old folder, and a standard account's printer from before that keeps printing into its old folder until the administrator's step moves it with a job waiting |
| `neopbx-server/console/fax_routes_test.go` | `sendable=true` in two departments |
| `neopbx-server/calls/fax_printed_test.go`, CI job `calls` | A fax printed to the printer on to the carrier: an A4 letter and a Letter page on its side printed in a row and joined into one fax, the printer's TIFF sent through Asterisk to the carrier simulator's fax peer over T.38 and as audio, every page compared row by row with what the printer made ([call-tests.md](call-tests.md)) |
