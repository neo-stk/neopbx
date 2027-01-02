## [Unreleased]

### Changed
- _(none yet)_

---

## [1.5.0] — 2026-12-31

NeoPBX 1.5.0 has a new web caller, stricter rights for admins, and emergency calls that find a working line faster. It
closes security problems, so please update soon, and read
[Upgrading from 1.4.0](https://github.com/neo-stk/neopbx/blob/v1.5.0/CHANGELOG.md#upgrading-from-140) first.

### Added
- The web caller is new: one menu, one field for names and numbers, and one page per person with their numbers and what
  happened with them. A running call is a bar above the page and opens large on a click (#3331).
- A remote site can have a line of its own for emergency calls, such as an analogue adapter or the office's router. The
  gateway uses it while it can't reach the server (#2868).
- Snom, Mitel and AudioCodes desk phones load NeoPBX's phonebook by themselves, as Yealink and Grandstream phones do
  (#2664).
- The do not disturb button of Yealink, Grandstream, Snom and ALE desk phones sets the person's status (#2624).
- Phone and desktop app: a forwarding exception offers the office hours, queues, ring groups, menus, call flows and fax
  boxes, as the console does. The status by office hours is there too (#2681).
- Admin home says when Asterisk needs an update, with the command for this kind of install.
- Admin home says when the malware check of chat files fails, and what is left to do after a failed takeover (#3393, #3408).
- API: `GET /api/me/history` answers one's own calls, voicemail, faxes and messages with a number or an extension.
- The steps **Put the call through** and **Call someone** have a setting **May reach** when their number is filled in
  during the call (#3616).

### Changed
**Emergency calls**
- A line whose provider sends nothing back at all is left after 4 seconds, 8 over TCP and TLS, and has its turn again
  later. The server checks such lines meanwhile and dials one that is back at once (#3262, #3422, #3432).
- A call no line takes ends with the announcement: with the usual ring time after about seven minutes, and the two more that
  the line that rang last still gets, since the emergency service may answer late (#3437, #3503).
- Phone and desktop app: an emergency call that waits for the connection is on the screen at once, with the time left and
  the advice to use another phone (#3219).
- The web caller neither transfers nor parks a call with the emergency service.
- A call with the emergency service can no longer be taken as a fax (#3578).

**Rights and signing in**
- Only an owner changes the mail server, the console address, the certificate's host name, and where sign-ins go.
- Managers and group admins have the rights of the roles below them in their departments. A role in a department is given
  only by somebody who holds its rights there.
- An account's API tokens end when it gets its first system role and when it becomes an owner.
- Phones of a disabled account can call emergency numbers only. They still ring.
- An admin signed in as somebody sees neither their voicemail messages nor their chats, and places no calls for them
  (#3206). Only click to call still rings the person's own phone for an emergency number; the web caller has no phone then.
- After a restore on the same server, API tokens you revoked, accounts you disabled and passkeys you removed since the
  backup stay that way. Going back to the version before an update does the same and signs everybody out.
- The console asks for your password before a backup with a passphrase, a change of a backup target and a new API token.
- With several companies on one server, a Discord server belongs to the companies it was set up for.

**Calls**
- An outside call goes on to the next line after 4 seconds, 8 over TCP and TLS, when a provider sends nothing back at all.
  It took 32 (#3222, #3390).
- What a phone may send inside a call has a limit of its own, far above what phones send.
- An agent who hands a queue call on gets the next waiting caller at once, and their wrap-up starts then (#3426).
- A dial code without digits after it may start another one, such as `*21` beside `*21*` and a number (#3305).
- Outside calls without a department count together against the server's call limits, three at once by default (#3616).

**Standby server**
- It takes only backups its passphrase opens, checks everything before the hook runs, and tries a failed takeover again.
  The old active server can become the new standby with the data folder it has (#3388, #3393).
- After a takeover the old server signs its lines out once it is the standby (#3418).

**Apps**
- Desktop app: documents and pictures from a chat open with a click.
- iPhone: only the phone systems you are signed in to ring, and a reply on the locked phone asks for Face ID or the code.

### Fixed
**Calls**
- Web caller in Firefox: the sound is there right after the answer, no longer a second later, a call put on hold right
  away keeps its sound, and the camera can be turned on (#3582, #3583, #3584).
- Somebody who changed their network during a call while muted is heard again when they turn the microphone back on. This
  comes with this version's Asterisk (#3314).
- Calls at remote sites keep their sound when the server restarts, crashes or is updated: they are silent for a few seconds,
  not until somebody hangs up. The gateways need no update for it (#3480).
- Calls stay up when several phones transfer at the same moment. This comes with this version's Asterisk.
- When the emergency service calls back, the call rings also when the line is at its limit of calls or takes no incoming
  calls (#3508).
- Emergency calls survive more moments of a restart of the server or Asterisk (#3274, #3279, #3334).
- A call is recorded as answered when somebody hangs up right as it is answered (#3420).
- Somebody outside who is added to a call is no longer called over two lines at once (#3411).
- Queues: a callback booked while the introduction plays is offered to the agents, levels by time are asked again after each
  round, announcements follow a change of the settings, and an agent who moves a call to their mobile stays busy
  (#3426, #3430).
- Yearly holidays keep their dates in leap years and after them (#3426).

**Phone and desktop app**
- The app stops ringing when the caller hangs up, also when its network changed meanwhile, and rings at once after its line
  stood still (#3346, #3299).
- The number typed is called as typed, whoever else matches it. A number with an emergency number beside it is never
  dialled as one (#3416, #3427).
- With two callers or two phone systems, Hang up ends the call you are in, and the conversation comes back when nobody takes
  the second call (#3427, #3439).
- Desktop app: a call keeps its sound when the computer changes its network, and Quit never cuts an emergency call
  (#3344, #3428).
- iPhone: the speaker chosen for a call stays after a hold, and a new call beside a held one starts off the speaker (#3436,
  #3439).
- Android: a reply typed in a chat notification goes out also when the app was closed (#3436).
- Every chat message missed while offline is loaded, and one the server refused stays as not sent (#3436).
- Setting up a phone from an invitation goes on after you leave the screen, and a locked keyring is named before a setup
  code is spent (#3421, #3436).
- A fax scan with a missing page is refused instead of sent (#3436).

**Console**
- When two people edit the same number, office hours, queue, line or phone keys, a save keeps what the other one changed.
- An admin of one department can add queues, groups, numbers, mailboxes and menus there.
- The page of a person without an extension offers to add one (#3594).
- Searches find names with a capital umlaut in any case, and search fields keep what you type while the list loads.
- A changed time zone counts for mails, call limits and queue counters at once.
- With more than 500 extensions the console offers all of them as queue agent, destination and supervisor.
- An agent who signed out stays signed out when somebody edits the queue.
- Call flows: Publish is offered only when calls would run something new, and copied steps stay when the list of steps is
  hidden.
- Website chat: many visitors can open one at the same time, and a visitor whose chat is gone is offered a new one.

**Meetings, voicemail and fax**
- The participant limit of a meeting holds when a whole lobby is admitted, and the speaker view shows who spoke last.
- A temporary voicemail greeting plays again when it is switched on after its end. A message that doesn't fit into its mail
  stays in the box.
- A mail to the fax mailbox is tried again for an hour when something on the server fails (#2566).

**Desk phones**
- Yealink: paging groups, a voicemail number and a phone book you removed in NeoPBX go from the phone too (#3352).
- Nobody whose account is disabled stands as signed in at a shared desk phone (#3509).
- A desk phone replaced by another one gets its firmware with the first file (#3352).

**Server**
- Installed without Docker: an update on a full disk no longer leaves the server stopped, and calls work again after a power
  cut in the middle of an update of Asterisk (#3355).
- Docker: calls, those to 112 included, are no longer refused from about 55 to 100 calls at once (#3495).
- Docker: `rollback` works with PostgreSQL and with a backup folder of your own (#3355).
- With many calls in the call log, the server knows the calls that are up right after a restart (#3595).
- A server that runs for weeks no longer uses more and more memory for connections to its SIP keepers (#3611).
- An update that runs out of time while the new version starts goes back to the old one, and a failed download says why
  (#3367, #3448).
- Backups: a copy ends when the target stops answering, and a full disk is named as such (#3367, #3418).
- A webhook, a vCard, a caller's name and a mail no longer fail for a moment's trouble somewhere else (#3349).

### Upgrading from 1.4.0
- **Asterisk has to be updated too, please don't put it off:** calls stay up more reliably with this version's build. With
  Docker and Kubernetes it comes with the update; when the update says that calls are up and Asterisk keeps running, run it
  again at a quiet moment. A native install that you update from the console keeps the old one until you run
  `sudo bash /opt/neopbx/neopbx.sh update --download` at a quiet moment, because calls end then.
- **Native install with PostgreSQL:** the update keeps no copy of the database, and 1.4.0 can't open one that 1.5.0 has used.
  Make a backup first if you want to be able to go back.
- **Call flows that call a number the caller enters** reach internal numbers only until you allow outside numbers at the
  step. Admin home names them. Outside calls without a department now have the server's call limits: raise **Outside
  calls at once per extension** if you forward more than three that way.
- **Docker with many calls at once:** the higher limit counts once Asterisk has started again. When the update says that
  calls are up and Asterisk keeps running, run it again at a quiet moment. The ports for sound are enough for about 229
  calls; `NEOPBX_RTP_PORT_END` makes the range larger.
- **Remote sites:** calls there go on over a restart of the server, as elsewhere, but not over one of Asterisk. Restarting a
  gateway still takes their sound until somebody holds and resumes the call, so do that when nobody there is calling.
- **Standby server:** look at the active server's backup schedule before the update. Without a passphrase, set one there and
  enter it on the standby. After the update look at **Newest checked backup** there: while it is empty, the standby can't
  take over. If you changed the SIP or TLS port, restart Asterisk under **Settings**, **Network** once a standby has taken
  over: until then phones can't sign in there, and no call goes out, 112 included. 1.4.0 has this too.
- **Several companies on one server:** look through the channels under **Messaging**, **Discord** once.
- **API tokens:** a token with chosen permissions reads and writes chats only with one of the two chat permissions.
- **Snom phones:** where **Phones load the phonebook** is on, NeoPBX's list replaces the phone's own directory, and entries
  typed in at the phone are deleted. Turn it off before the update to keep them.
- **Grandstream desk phones:** the phone's own star codes and call features are off from its next fetch. A call forward set
  in the phone's own menu may stop. Set it in NeoPBX.
- **Yealink phones:** paging groups typed in at the phone are cleared at its next fetch. Enter them in NeoPBX.
- **Remote sites:** run the gateway's install line again after the update to use a line of its own for emergency calls.
- **Meetings:** if you set another folder than `meetings` for recordings, move the files there or change the setting back
  before the update.
- **Queue reports:** talk time ends when an agent hands a call on, so it can be shorter for transferred calls.
- **Filters in the web caller:** Incoming, Outgoing and "favourites only" are gone.

---

## [1.4.0] — 2026-12-29

NeoPBX 1.4.0 keeps emergency calls up in more moments of a restart, brings Discord into call flows, and has a new call flow
editor. Asterisk stays the build of 1.3.0. If you use Discord, read
[Upgrading from 1.3.0](https://github.com/neo-stk/neopbx/blob/v1.4.0/CHANGELOG.md#upgrading-from-130) first.

### Added
- Call flows have a step for Discord channels, with ways for nobody there, not reachable, not let in, conversation over and
  time is up. A call can ring in Discord first and joins once somebody answers (#3277).
- The Discord bot writes one message per call into the voice channel's own chat and keeps it current. It can notify a role,
  and people with a role you pick answer, mute, hang up and send the caller on with the buttons under it (#3277).
- Soft sounds in the Discord channel when a caller joins, leaves or rings, each standard, off or your own (#3277).
- Say what callers of a Discord channel hear, per channel or per step of a call flow: your own welcome, music, ringing or
  nothing while they wait, and whether they hear how to mute (#3277).
- A sidebar in the call flow editor has every step to drag onto the flow. A step can stand anywhere on the map, what follows
  it comes along, and **Tidy up** puts every step back (#3297).
- Admin Home names a block that keeps a phone, a person or a remote site out, and lifts it with one click (#3205).

### Changed
- A call no longer just ends when a Discord channel can't take it. A channel has a destination for when it cannot be reached,
  nobody is there or the connection breaks, and a time after which a caller alone in the channel goes on (#3277).
- In the call flow editor the wheel zooms the map. The list numbers the steps and says on one line where a way goes on
  (#3297).
- People, Incoming calls, Lines, Devices, Messaging and Calls show their pages as a list at the side, like Settings, instead
  of a second row of tabs. In a narrow window the list is a select beside the title (#3296).
- Android app without push: the server checks its connections at the same moment, not one by one, so a resting phone wakes
  less often (#3235).
- What parking, conference rooms, hot desking and Discord channels say follows the language the caller chose in a menu or a
  call flow.
- Desktop app: the switch for fax notifications is always under **Settings**, **Fax**, also for people who may not send faxes
  (#3294).
- A phone, the web caller or an app with a valid sign-in reaches emergency numbers from a blocked address, whoever or
  whatever blocked it. Everything else from there stays refused. It starts once this version's Asterisk runs (#3205).
- Logging a colleague in at a shared phone from the console or the API needs the right to change devices in the
  colleague's department too. The PIN at the phone works as before.
- API tokens with chosen permissions reach the fax boxes of the person who made them only with **See faxes of others**,
  **Send faxes** or **Change fax boxes**, and the personal phonebook only with **See the phonebook** or **Change the
  phonebook**. Tokens with all your permissions work as before.
- API tokens that may not send faxes get the fax address without its secret.
- Sending a phone through the redirect service asks for your password, and so does changing the MAC address of a phone
  that is at the service.
- Turning a file into a fax has a time limit that grows with the number of pages you allow. A picture has a minute.
- With several companies on one server, `*4`, pickup and the supervisor codes treat a number of another company like one
  that doesn't exist.

### Fixed
- An emergency call that rings while the server starts is no longer ended when Asterisk is slow to answer (#3230).
- An emergency call goes back to a line the server had just left when it stopped, and goes on with the next line when
  Asterisk hangs a line up late, after its answer (#3246).
- The same holds when the server restarts between that hang-up and its end, a caller who waits after a restart is
  connected as soon as Asterisk can tell their line, and a recording ends with its line (#3321).
- Phone and desktop app: an emergency call goes out 5 seconds after you dial it at the latest, also when the phone has
  just changed its network. It could take over half a minute (#3327).
- A restore whose rollback was interrupted twice no longer deletes recordings, voicemail, certificates and custom
  Asterisk files, and one reported as failed no longer runs at the next restart (#3325).
- A standby server pointed at another server or backup target needs a checked backup from there before it takes over. It
  took over with the old server's data (#3325).
- **Delete all matching** in the recordings deletes exactly the ones the question counted, and says how many are gone
  when the connection drops (#3330).
- Changing the backup time no longer turns the automatic backups off when somebody else turned them on meanwhile, and
  deleting a shared mailbox asks again when a message came in (#3330).
- Phone and desktop app: a key pressed while the call is muted reaches the other side, for example in a voice menu or for a
  conference PIN. The keypad showed it, but it was lost (#3298).
- Phone and desktop app: a call no longer ends about 30 seconds after the phone left Wi-Fi and came back (#3314).
- Phone and desktop app: a call comes back faster when the network changes twice in a row, and no longer ends when that
  happens within a moment (#3327, #3335).
- Phone and desktop app: a call you put on hold while it reconnects has hold music for the other side, not silence, and
  Mute off works after muting twice while the call changes (#3327).
- Phone and desktop app: keypad entries arrive in the order you pressed them, and the app says when one may not have
  arrived (#3327).
- Phone and desktop app: a new fax without a connection says so and offers to try again, and the list no longer shows
  the faxes of the phone system you switched away from (#3327).
- Fax: **To** in a new fax finds every contact by name, the fax numbers first, and says when nobody matches (#3332).
- Mail to fax: failed tries no longer count for another mail after the mailbox is changed, and the notice about a mail
  that was set aside says how to try it again (#3333, #3337).
- Voicemail with several companies: the code to leave a message reaches a new mailbox as soon as it is there (#3333).
- The setup page says where the setup code is for every kind of install (#3323).
- Installed without Docker: time zones work on a system without the `tzdata` package (#3317).
- Known limit of the phone app: if you're muted while your phone changes its network during a call, for example from
  Wi-Fi to mobile data, the other side may not hear you after you take Mute off. Put the call on hold and resume it,
  then they hear you again (#3314).
- Known limit of the desktop app: a call can lose its sound when the computer changes its network, for example when
  you unplug the cable and go on over Wi-Fi. If it doesn't come back, hang up and call again (#3344).
- Phone and desktop app: a call that starts muted keeps the microphone closed until you take Mute off. Android showed it as
  in use (#3291).
- Android app: it finds its updates on an x86 device that runs the ARM app too, such as many Chromebooks. If a version has no
  package for the device, Settings says so (#3295).
- Android app: it no longer crashes when it opens signed out while the screen is off (#3282).
- Faxes by mail wait up to an hour when the server is busy with other files. If it is still busy then, the sender gets
  an answer.
- A backup target you switch off gets no more recordings, and Admin home says so until you switch it on again or choose
  another one. If you move recordings to the target instead of copying them, they stay on the server for that time.
- Desktop app: Fax no longer jumps into the settings menu after it opens, and stands in the sidebar from the start (#3294).

### Upgrading from 1.3.0
- **Discord:** a bot added before this version cannot write messages yet. Copy its invitation link under **Settings**,
  **Integrations and API**, **Discord**, open it again and add the bot to the same server. Until then calls work without a
  message. The upgrade notes say what else to set.
- **Discord channels you have** stay as they are: silent, without messages, and calls end as before until you set something
  else.
- **Android app on a Chromebook or another x86 device:** 1.3.0 finds no update there. Install this version by hand once.
- **Blocked addresses:** phones with a valid sign-in reach emergency numbers from there once this version runs. The upgrade
  notes say what else changes.
- **Recordings archive:** it stops when the backup target it copies to is switched off. Up to 1.3.0 it went on. Look at
  **Settings**, **Recording** and choose a target that is on.
- **Roles of your own:** whoever logs colleagues of another department in at shared phones needs the right to change
  devices in that department.
- **Limited API tokens:** a token that reads faxes or personal contacts needs one of the permissions above. A person
  whose role has none of the fax permissions uses a token with all their permissions for faxes.
- **Fax addresses:** if you gave somebody a read-only or limited API token, make a new secret for your fax address, in
  the web caller under **Settings**, **Fax**, or with `neopbx fax mail-new-secret`. The old address stops working then.
- **nginx in front:** a very large file may take longer than nginx's default of 60 seconds. When it gives up, the fax
  isn't sent. Raise `proxy_read_timeout` if you send such files.

---

## [1.4.0-rc.1] — 2026-12-29

This release candidate came before 1.4.0: see the changes there.

---

## [1.3.0] — 2026-12-27

NeoPBX 1.3.0 has a new build of Asterisk, and some people see less than before, so read
[Upgrading from 1.2.1](https://github.com/neo-stk/neopbx/blob/v1.3.0/CHANGELOG.md#upgrading-from-121) first.

The changes most people will notice:

- **Apps that update themselves:** the desktop app installs updates when nobody uses it, and there is an Android app now,
  as a preview.
- **Forwarding from the phone:** `*21*` and a number, as people know it from other phone systems. A forwarded call can show
  who is calling.
- **Emergency calls:** they try every line before they end, go on when the person is signed out, tell people on site, and
  can carry the caller's address.
- **Office hours:** single open days, such as one Saturday before Christmas.
- **After a restart of the server:** apps ring again within a second. It could take a minute.

### Added
- The Android app comes with each release as an APK, a preview for Android 9 and later. It looks for new versions itself,
  over Wi-Fi alone if you like, checks their signature and installs one when you tap **Update**, never during a call. An
  administrator can switch that off in the device management (`app_updates`) (#3231).
- Without a push service this app stays connected, so that it rings while it is closed: also after a restart of the phone
  or an update, before you open it. That costs battery, and Android or the maker's battery saver may still stop it, so
  don't make it your only phone. The switch is **Stay connected for calls** under **Calls when the app is closed**
  (#3231).
- The desktop app installs an update by itself when nobody uses it: ten minutes without a call, a fax, a key or a click.
  It comes back as it was, in the tray or with its window; on a Linux desktop with Wayland the window comes back
  minimised. **Restart now** in the strip installs it at once. You can switch it off under **Settings**, or for everyone
  with `"update_install": "on_quit"` in the policy file. This is for the Windows installer and the AppImage. The MSI stays
  with your administrator (#3228).
- The desktop app from the `.deb` or `.rpm` installs updates too: **Install version …** in Settings asks for an
  administrator's password, and the app comes back when it is done. Before, somebody had to download the package and
  install it as root (#3229).
- Forward your calls from the phone: `*21*` and a number sends every call there, `*61*` the unanswered ones, `*68*` the ones
  while you are busy. The code alone takes the last number, `#21`, `#61` and `#68` switch off. The same is under **Status and
  forwarding**; the web caller and the apps show an active forward and switch it off with one tap (#3187).
- The phone of an extension without a person, such as one in the shop, can forward its calls to an outside number by dial
  code when you allow it: for all of them under **Settings**, **Calling**, or for one extension on its forwarding page. Off
  at first (#3260).
- A call that is forwarded to a mobile or another outside number can show who is calling instead of your number. Choose it
  for the server under **What a forwarded call shows**, or for one extension on its forwarding page. The line needs **The
  provider allows other numbers than ours** (CLIP no screening). If the provider refuses the caller's number, the call
  goes out once more with yours. Emergency calls stay as they are (#3188).
- Office hours take single open days with hours of their own, such as one Saturday before Christmas: **Add open day** on
  the page of the office hours. A run of days works too, and a day can come back every year. On such a day only its hours
  count, not the week, the breaks or a holiday. On the command line: `neopbx office-hours update 3 --open-days` (#3189).
- NeoPBX tells people on site when somebody dials an emergency number. They are called, get a message in the app and a
  mail: who called, from which phone, where it is, and the number to call back. You choose them for the main office and
  for each site on the **Emergency calls** page. The emergency call never waits for it (#2696).
- The main office, a site or a single phone can have an address with floor and room. A line with **Send the place with
  emergency calls** sends it with the call. If the provider refuses such a call or does not answer it, the call goes out
  again over the same line without the address. This needs a line over TCP or TLS and the new build of Asterisk (#2696).
- The **Emergency calls** page names each place in the United States that has no address or nobody to tell (#2696).
- On the command line: `neopbx emergency places`, `set-place` and `set-phone` (#2696).
- Importing people: a switch in the console leaves out the mails with the password links. Such mails now go out behind
  every other mail, so a password reset does not wait for them. The check says when the console address is missing (#2637).
- Every CSV import: **Save the rows left out** gives a file with the refused rows and the reasons, to correct and import
  (#2637).
- **Your account** lists a new address an administrator set and a session they ended (#2637).

### Changed
- An emergency call goes on until somebody hangs up, also when the session ends or the person signs out. Everything else
  of the session ends at once (#2598).
- When a provider was gone for a moment, calls go out over its line again within seconds of its return, also while the
  server is down. Until now it took up to a minute. Over TCP and TLS it can take up to two minutes. This needs this
  version's Asterisk (#3224).
- Mail to fax: a DMARC pass alone no longer proves who sent a mail. The trusted mail server has to report a DKIM or SPF
  pass for the sender's domain as well, or the mail goes to the person's own address with their secret. Whoever is refused for
  that is told by mail what helps, and the log says what was missing. Some mail servers need a change, see
  [upgrade-notes.md](docs/upgrade-notes.md) (#2567).
- Signed in as somebody, an admin has only the rights both have. Until now it was every right of that person (#3159).
- Who sees a person's status, whether they are on a call included, depends on **See the status and presence of others**
  alone, in the apps, call flows and webhooks too (#2629).
- Outside calls over a bridge need minutes per day and your password to turn on. A bridge has a number of outside calls at
  once of its own, 3 at first, and a call that came in over a bridge no longer goes out over another one (#2641).
- A new voice menu repeats its greeting twice before a caller who presses nothing leaves it. Existing menus stay as they
  are.

### Fixed
- An emergency call tries every line before it ends, also those whose provider missed NeoPBX's last check: they are
  checked again within 4 seconds and called when the provider answers. 1.2.1 did this for the last line only (#3224).
- An emergency call goes on to the next line in time when Asterisk does not answer for a while, and a line that was just
  answered is no longer hung up. Until now every call on the server waited while Asterisk was asked about it (#3224).
- An emergency call that is being dialled while the server restarts or updates goes on, however long the stop takes and
  also when no line took it at that moment: the server that starts tries all its lines again (#3271).
- With 120 seconds of ring time per line an emergency call went no further than the first line that rang.
- Phone and desktop app: a call back from the emergency service stays up when the session ends (#3183).
- Phone and desktop app: after a line that stood still for more than 15 seconds the app could stop ringing until somebody
  tapped **Try again**, because it took its own late connection for another copy of the app. It connects again now (#3284).
- Phone and desktop app: the microphone is released also when a call ends while its sound is still connecting, and a second
  call answered in the moment the first one ends has sound (#3286).
- Phone and desktop app: a call comes to the front also while Settings or another page is open. Afterwards you are back
  where you were (#3280).
- An emergency call from a site in another country shows its caller ID the way that country's line expects it (#2525).
- A call to an app or the web caller right after a restart of the server rings as soon as the app is connected again. Until
  now it could go to voicemail or another number at once, and the app could stay out of reach for up to a minute (#3247).
- When Asterisk is busy, lines and phones no longer show as gone, and a sent fax no longer ends as "maybe sent" after a
  restart of the server.
- Holding and transferring a call no longer wait for a slow database.
- The wait a queue announces counts only calls that have ended. Before, it was too short.
- Click to call shows on your own phone whom the call is for, not "anonymous" (#3197).
- With several companies: a help line dialled at a shared phone of another company's site goes over a line of the caller's
  own company in that country. Without such a line the call is refused. Emergency calls stay as they are (#2526).
- The ready-made call flow for after hours asks for your mail address before you can publish it. It had an example
  address, so check flows made from it.
- Park and retrieve codes can swap places.
- The page of the office hours no longer says that they open at midnight when a holiday comes next.
- Importing extensions: a number that already leads somewhere keeps its destination and is named. Before, it moved to the
  new extension without a word (#2637).
- A database error for a moment no longer signs people out or closes their page.
- A person's page keeps unsaved edits when a device, role or passkey changes beside them, and says when the extension,
  forwarding or voicemail box could not be loaded.
- An administrator who signs in at a provider and has no password here can confirm an app invitation. Changing somebody's
  role in a department asks for the password when it needs one.
- **Add member** in a department offers only people who are not in it yet.
- A link to confirm at the sign-in provider still works after a mail program looked at it for a preview.
- The directory follows an entry that moved when its unique id is an `objectSid`.
- A name in use is refused also when only the case of an umlaut differs (Ämter and ämter).
- Notes, titles and names with umlauts or other scripts may use the full length.
- The words of durations in mails and PDFs are in the language of the text, also with the formats of another country.
  Numbers and dates keep following **Formats** (#2593).
- When the desktop app starts in the tray and its fax printer cannot start, the app says so once you open its window.
  Before, the notice was gone by then (#3226).
- Run as root on a native install, `neopbx-server restore` and `backup` leave no files the server cannot read. They work
  with the rights of the account that owns the data folder, also with a backup, a passphrase or a settings file only root
  may read, or stop before they change anything (#3191).
- A restore by root repairs what a restore by root up to 1.2.0 left: files in the data folder that the server could not
  read (#3191).
- `neopbx.sh update` goes back to the version before also when systemd reports an error at the start of the new server.
  Before, the script stopped there and the server stayed down (#3190).

### Upgrading from 1.2.1
- **Asterisk:** this version has a new build. With Docker it comes with the update. A native install that you update from
  the console keeps the one before until you run `sudo bash /opt/neopbx/neopbx.sh update --download` at a quiet moment,
  because calls end then. Everything goes on with the build before, but lines come back later after an outage of their
  provider, and no address goes out with emergency calls.
- **Rights:** some people see less than before. Read [upgrade-notes.md](docs/upgrade-notes.md) if you give out the right to
  see others' status, sign in as others, or let calls go outside over a bridge.
- **Mail to fax:** if your mail server reports only DMARC, faxes by mail are refused until it reports SPF or DKIM too. The
  upgrade notes say what to change.
- **Dial codes:** `*21*`, `*61*`, `*68*`, `#21`, `#61` and `#68` are new. A code of your own that gets in the way stays, and
  the new one goes in switched off. Look at **Dial codes** after the update.
- **Desktop app:** install this version as before. From then on the app updates itself.
- **Many lines at one provider:** while the provider is gone, Asterisk asks each line every 8 seconds or so whether it is
  back, for ten minutes, then more rarely. With 100 lines that is about 750 requests a minute.

---

## [1.3.0-rc.1] — 2026-12-27

This release candidate came before 1.3.0: see the changes there.

---

## [1.2.1] — 2026-12-27

NeoPBX 1.2.1 fixes emergency calls, remote sites and the desktop app. Update soon, the phone and desktop apps too. If you
have remote sites, read [Upgrading from 1.2.0](https://github.com/neo-stk/neopbx/blob/v1.2.1/CHANGELOG.md#upgrading-from-120)
first.

### Changed
- After 20 wrong codes within an hour, an account's authenticator codes are refused for an hour. Passkeys and recovery
  codes still work, and the person, the owners and the system administrators get a mail (#3237).

### Fixed
- An emergency call over the last line left failed at once when the provider had missed NeoPBX's last check. The line is
  now checked again right away, and the call goes out as soon as the provider answers (#3241).
- If that provider really is gone, the caller hears so after 4 seconds (#3241).
- Phone and desktop app: an emergency call that you dial during another call goes out at once. Until now it waited until
  the first call was on hold (#3239).
- Phone and desktop app: a call dialled or running while the network is gone has sound on both sides once it is back, or
  ends on both sides. Until now it could ring or stay up without sound (#3240).
- Remote sites: when many calls come at once, emergency calls get their sound first. Update the gateways too (#3238).
- A restore checks a backup's manifest against its contents and signature. Backups of every earlier version still
  restore (#3236).
- The desktop app for Linux stays in the tray when you close its window, so calls still ring. It asks the first time, as on
  Windows. Before, closing the window ended the app (#3212).
- In a wide window the desktop app asks its questions at closing and quitting. Before, closing did nothing there the first
  time (#3212).
- The desktop app's window on Linux comes back in its own place and size after an unanswered call in the tray (#3213).
- The desktop app in the tray no longer brings its window up every ten minutes while the fax printer cannot start. It says
  so once (#3214).
- The desktop app for Linux starts on Debian 12, Ubuntu 22.04 and openSUSE Leap 15.6. It was built for newer systems
  before (#3207).
- The `.deb` and `.rpm` of the desktop app name every library the app needs. On a bare system it did not start, or its
  window stayed black (#3207).
- After a restart of the server, the gateway of a remote site is connected again within about a second of the server being
  up. Until now it took up to 40 seconds. A phone at the site that dials in the meantime hears at once that the call does
  not go through, so its user can take another phone. A call to 112 first waits 2 seconds for the server to be back. If
  the server vanishes without a stop, ordinary calls hear it after 12 seconds. A call to 112 goes on waiting then, since
  the line may only stand still, and hears it after up to about 30 seconds, as before. Calls that are up live through a
  line that stands still (#3209).
- Phones at a remote site ring again as soon as their gateway is back after a restart of the server or a long break of the
  line. Until now they rang only once they had registered again (#3210).

### Upgrading from 1.2.0
- **Site gateways:** update them too, after the server: run
  `curl -fsSL https://raw.githubusercontent.com/neo-stk/neopbx/v1.2.1/install/sbc/install.sh | sudo sh -s -- --version 1.2.1`
  on the gateway while nobody is on the phone. It stays paired. An old gateway goes on working, but emergency calls do not
  get their sound first there when many calls come at once, and phones are not told at once that the server is away.
- **Remote sites:** during this update a site is still away for up to 40 seconds, 112 included, so have a mobile phone there
  until the server and the gateway are back. The site's phones ring once they have registered again; restart a phone to
  have it do so at once. From the next restart on both are quick.
- **Sites without a mobile phone:** nobody there reaches 112 while the server is away, and nothing dials again by itself.
  Tell them to hang up and dial again until the call goes through, and restart the server while nobody is there.
- **Authenticator codes:** when the mail about too many wrong codes comes, somebody knows that person's password, so change
  it. If the person has neither a passkey nor a recovery code and cannot wait, run `neopbx-server reset-password USERNAME`
  on the server.

---

## [1.2.0] — 2026-12-26

NeoPBX 1.2.0 has a new build of Asterisk, so read
[Upgrading from 1.1.0](https://github.com/neo-stk/neopbx/blob/v1.2.0/CHANGELOG.md#upgrading-from-110) first.

The changes most people will notice:

- **Faxes on paper:** a fax box prints what it receives, on a network printer or through a computer with the desktop app,
  and everyone who reads a fax can print it on another printer.
- **Parked calls:** a caller stays on the slot with the music while no phone of whoever parked them can be reached. The
  call comes back every minute, for ten minutes.
- **After a standstill or a restart of Asterisk:** calls that are up stay up, new ones ring sooner, desk phones on TCP and
  TLS are back within about 90 seconds, and Admin Home names those that are not.
- **Emergency calls in the phone app:** a call the app places itself keeps its sound and its notification, and no limit of
  the app ends it.
- **Rights:** setting a colleague's status and changing their forwarding are two rights now, and whoever the identity
  provider refuses is stopped everywhere.
- **Locked out:** one command on the server lets an owner back in who signs in through a provider.

### Added
- A fax box can print each fax it receives, on a network printer you add once under **Settings**, **Mail and fax**.
  The server finds printers in its network or takes a name or IP address. Every fax comes out once, also after a
  restart. While the printer is off or out of paper, the fax waits, and the fax and Admin home say why. **Print** on
  an open fax prints it again, also in the web caller and the apps. On the command line: `neopbx fax printer-add` and
  `neopbx fax print` (#3036).
- When the server cannot reach the printer, as from a data centre, a computer with the desktop app prints for it: turn on
  **Print received faxes on this computer's printers** in the app's settings under Fax. While that computer is off,
  the faxes wait, and after a day you can print them on another printer (#3036).
- The certificate of a door camera can be pinned: **Take the one it shows now** in the door's settings. The camera's login
  then goes to no other certificate, and the page says when the camera shows another one. On the command line:
  `neopbx doors camera-certificate` and `neopbx doors set --camera-certificate` (#2784).
- **Print on another printer** on a fax, in the console, the web caller and the apps, for everyone who reads the fax, also
  in their own fax box. It shows when the fax box may use more than one printer. On the command line:
  `neopbx fax printers` and `neopbx fax print --printer` (#3049).
- Android app: it trusts your organisation's own certificate authority when an administrator enters it for NeoPBX in the
  device management, as the managed configuration `certificate_authorities`. The message about a certificate the app does
  not trust says so (#2807).
- A right of its own for the forwarding of others: **Change the forwarding of others**. **Set the status of others** sets
  the status alone (#2722).
- `neopbx-server reset-password USERNAME --sign-in-here` lets an owner who signs in through a provider or the directory
  sign in with a password on this server. The VM image asks for it on its screen (#3160).
- Admin Home says how many desk phones are not back after a restart of Asterisk, and names them after five minutes (#3149).
- Admin Home names the phones that get no settings since their certificate expired, and beforehand those whose maker's
  authority ends within a year (#3155).
- Trying a call flow: each recording takes its own answer, `recordings` in the script (#3041).

### Changed
- A fax shows the number of its fax box where the line has it, also when an outbound rule sets another one (#2642).
- For an hour after an emergency call no lookup provider is asked about the department's incoming calls (#2852).
- When the identity provider refuses a person, their passkeys, app sign-ins, API tokens and faxes by mail stop too, until
  they sign in there again. After an answer that was lost, the person signs in there again within 7 days. The last owner
  who can sign in is not stopped (#2643, #2659).
- For somebody who can open or set up a door, managing how they sign in and **Sign in as** take the right to set up doors
  too (#2799).
- **Highest speed** for faxes offers 4.8, 9.6 and 14.4 kbit/s, the three speeds Asterisk holds a fax to. **Lowest speed**
  is gone (#3035).
- The host of a line or a bridge is an IPv4 address in full. Short forms such as 10.1 are refused (#3030).
- When the directory or the sign-in provider cannot name a person's groups at a sign-in, their roles stay as they are, and
  somebody without an account yet signs in for the first time only once it can. The connection test says when groups
  cannot be read (#3174).
- The audit log has an entry for every play of a recording or voicemail message and for the download of a meeting
  recording. Managers see there when a directory or provider made an account in their department or changed its roles
  (#3174).
- Voicemail messages can be forwarded only to the mailboxes the list offers, and a Discord channel lets a person in from
  their own mobile only while their extension is on (#3174).
- The console's allow list also ends web caller connections that are open. An emergency call goes on (#3174).
- The phone sockets take only whole SIP messages, as the web caller, the widget and the apps send them (#3173).
- Scheduled backups: a run that cannot read its passphrase or its schedule ends as failed with a notice. After a time
  without the database, the schedule goes on by itself (#3177).
- Transcripts, summaries and lookups are only made when the caller's number could be checked against emergency numbers and
  help lines, and what a caller said in a speech step is deleted after a day (#3177).
- A request to an https address follows no redirect to http, also for sign-in providers and private text services (#3177).
- Browser extension: plain http only for this computer. A pairing with another http address asks to pair again (#3185).
- The metrics count sign-ins, refused codes and lockouts. Two database metrics that never had a value are gone (#3177).
- Installs and updates set the rights inside a service's folder as that service. When such a folder is a link to something
  the service does not own, they stop and say so. A data folder on another disk goes on working (#3185).
- Desk phones that look for their settings address again, for example after a factory reset, get it once you open their
  provisioning window. Admin Home names the ones that wait (#3201).
- Automatic blocks count failed SIP requests over TCP and TLS. They leave the console, the web caller and the apps open, and
  never hit a line's provider, a registered phone or a site gateway. After failed sign-ins, whoever is signed in at the
  address goes on, and an admin there can remove the entry (#3202).

### Fixed
- Phone app: an extension such as 142 can be called while the phone is in a country that has a help line with these
  digits. Police, fire, ambulance and 112 always go to the phone's own dialer, and so does the help line while the app
  cannot ask the server. Before the app knows its server's emergency numbers, extensions such as 102 to 108 are no
  emergency calls anymore because Belgium has help lines there (#2692).
- Android app: an emergency call it places itself, on a device without a phone dialer or to another country's number,
  keeps its sound, its notification and running in the background when Android's call system refuses it (#3162).
  It is not ended after two minutes of ringing either, also with a number only the server knows as an emergency number,
  such as one with the prefix of an outside line (#3167).
- After the server was away, one mail brings the hourly report of all the hours it missed, also after more than a day.
  Every call that ended is in exactly one hourly report, also one that a restart cut off (#2800).
- Windows Firewall no longer asks for permission in the middle of the desktop app's first call (#3111).
- Native install: after a rollback that was cut off, `neopbx.sh status` says where the newest database lies, until when
  it stays and how to take it back. `rollback --undo` names the command that puts in the right build of Asterisk when
  the rollback had already put back the older one (#3133).
- Native install: a new version that comes up only after `neopbx.sh update` has given up stays when there is no copy of
  the database to go back to. Until now the older server could stay down (#3130).
- Removing the desktop app installed from the .msi also takes out the phone links and the start at sign-in of the
  account that removes it, as with the .exe (#3121).
- Apps: a conversation says that its messages are loading, or why they could not be loaded. "No messages yet" shows only
  when there are none (#3057).
- A parked caller is no longer hung up when no phone of whoever parked them can be reached (#3014).
- Calls stay up when Asterisk does not answer the server for a moment, and go back to the server after a restart in that
  moment (#3015, #3028).
- A call right after Asterisk stood still goes through instead of being refused (#3168).
- A line shows as up only once its provider has answered its sign-in (#3106), and desk phones on TCP and TLS are back
  within about 90 seconds after a restart of Asterisk (#3077).
- Hanging up in the browser during a long outage of the server ends the call for the other side as soon as the server is
  back (#3042).
- A caller who is alone in a Discord channel stays connected and waits (#2704).
- Site gateways: a slow download at a site, such as a phone's firmware, holds up only itself, no longer the site's calls
  (#3173).
- Recordings end exactly at the stop, also over a restart of the server (#3027, #3054).
- With very many provider addresses, the server still applies its configuration and names the lines with the most (#3031).
- A Snom or Algo phone whose own certificate has expired gets its settings in its window (#3021), and the notice about a
  maker's authority goes once the next one is shipped (#3020).
- A moderator's mute in a conference stays after a restart (#3173).
- Meetings: somebody who could not be removed because the media server did not answer stays in the People list, and
  **Remove** can be pressed again. Only one recording runs at a time, and one **Stop** ends all that run (#3173).
- Every owner is told about each stored change to a sign-in setting or a system role (#3174).
- Shared phones are all logged out at their logout time, also when one of them fails. After a lockout, a shared phone's
  sign-in has all its tries again (#3174).
- The test mail and the check of the mail to fax mailbox have a limit of their own (#3045).
- Android: the navigation bar follows the phone's change to dark (#3044).
- Long file names in the chat are shortened with their ending kept (#3173).
- For a push relay of your own: a caller who hangs up, or one phone over its limit, no longer pauses a whole provider
  (#3173).
- Native install: after a restore, callers hear uploaded greetings and recordings again. Until now they were silent, also with
  1.1.0. A server where that happened puts its files right at the next start (#3198).
- Mitel phones get the first 15 characters of the admin password, and the console shows the same 15, because these phones take
  no more. Snom C520 and C620 get their settings file again (#3177).
- Phones with special characters in the name they send are recognised again, and no phone stays at its maker's redirect
  service after an unclear answer (#3177).
- A block list with a line that is too long shows an error and keeps the last good one (#3177).
- Chat drafts and their files stay with their conversation (#3180).
- A website call that is ended or muted before it connects stays ended or muted (#3180).
- Meetings: leaving while it still connects ends it, and a camera or microphone that opens late is closed again (#3180).
- Settings pages save nothing while a field is marked wrong, and an emptied number is no longer saved as 0 (#3180).
- Long lists in the console show every entry (#3180).
- Phone app: the short reply to a caller goes only to that colleague's own chat, and the app says when it was not sent. The
  microphone goes off when a greeting or the level test is left early (#3185).
- iPhone: people suggested by Siri are forgotten when their phone system signs out (#3185).
- Native install: a rollback with the kept database checks before the server stops whether the server can use the copy, and
  names what helps (#3185).
- Linux AppImage: the fax printer's administrator step uses the program of the app that is open (#3185).
- VM image: the menu on the VM's screen shows again. Until now Enter opened it, but nothing appeared, also with 1.1.0
  (#3203).

### Upgrading from 1.1.0
The [upgrade notes](https://github.com/neo-stk/neopbx/blob/v1.2.0/docs/upgrade-notes.md) have more on each point.

- **Asterisk:** this version has a new build. With Docker it comes with the update. A native install puts it in with
  `sudo bash /opt/neopbx/neopbx.sh update --download`, while no call is up. After an update from the console, run that
  command too: until then 1.1.0's build goes on, which works, and Admin Home does not remind you. Calls end when
  Asterisk is replaced, so pick a quiet moment.
- **Site gateways:** update them too. An old one works with the new server, but a slow download still holds up its calls.
- **Receptionists:** the built-in **Receptionist** role sets a colleague's status, but no longer changes their forwarding. Tick
  **Change the forwarding of others** for the role if yours need it. Managers, your own roles and API tokens keep both.
- **Doors:** managers can no longer send password links or app invitations to somebody who opens a door, unless they have
  the right to set up doors.
- **Identity provider:** with **Ask the provider about each person every (hours)** set, a script that runs with the API
  token of somebody the provider refuses stops.
- **Networks with only IPv6:** addresses under `64:ff9b:1::/48` are refused for mail relays, IMAP, printers, door cameras
  and webhooks unless the allowed networks name them. `64:ff9b:1::/96` goes on as before.
- **Fax speed:** a saved **Highest speed** of 2400, 7200 or 12000 becomes the speed faxes ran at with it: 4800, 9600 or
  14400. In the API `min_rate_bps` is gone, on the command line `--min-rate`.
- **Desk phones:** after a factory reset, **Get a new URL** or a move to another device, open the phone's window (**Desk
  phones**, the phone, **Open the window**). Restart Avaya phones once after the update. Give a phone a new URL only after its
  **Fetch log** says "The phone got its configuration." since the update.
- **Automatic blocks:** scanners over UDP are no longer blocked by themselves, they are listed as **Sender not proven**. If
  you relied on that, add their addresses by hand or use an address feed. Remove an old entry that holds a provider or a
  site gateway by hand.
- **Redirects:** a sign-in provider, text service, address feed or call flow request at an https address that
  redirects to http is refused now. Enter the address it answers at in the end.
- **Browser extension:** pair it again if it was paired with an http address other than this computer.
- **Going back:** the update makes a backup of the database first, and 1.1.0 needs that one.

---

## [1.2.0-rc.1] — 2026-12-25

The candidate of [1.2.0](#120--2026-12-26), whose section has everything since 1.1.0.

---

## [1.1.0] — 2026-12-25

NeoPBX 1.1.0 has a new build of Asterisk, so read
[Upgrading from 1.0.0](https://github.com/neo-stk/neopbx/blob/v1.1.0/CHANGELOG.md#upgrading-from-100) first.

The changes most people will notice:

- **Lines:** a line behind a router tells its provider the right address, follows its provider's DNS records and keeps
  working while the name server is away. Admin Home says when an address is missing or leads nowhere.
- **Emergency calls:** they go out also while the external address is unknown, the name server is away or the server is
  restarting, and the phones of the department stay reachable for an hour afterwards.
- **Faxes:** the console, the web caller and the apps show how far a fax is and how long it still takes.
- **Desk phones:** they check the server's certificate, answer pages and intercom calls by themselves, and load the
  phonebook. A shared phone takes the settings of whoever is logged in.
- **Call flows:** the editor is one map that fills the window, and everything is done on it. **Try it** plays a call.
- **Door stations:** the camera shows while it rings, and the people you list open the door from the call.
- **Conference rooms:** record them, call outside numbers into them, and have them call people when they open.
- **Recordings and voicemail:** transcripts per queue, extension and mailbox, a mood score, recordings in the apps, and
  backups that hold greetings, music and meeting recordings.

### Added
- With SIP over IPv6 on, a line reaches its provider over IPv6 also by name: by itself when the name has no IPv4
  address the server can reach, or set on the line under **Internet protocol**. Sign-in, calls and audio go the
  same way. SIP over IPv6 stays off by default (#2657).
- Admin home says when the external address is missing, private or leads nowhere, or when the local networks do not fit,
  so that calls may have no sound. **Test connection** on a line compares the external address with the one the
  line's provider sees (#156).
- A host name as the external address is looked up by the server every minute. While the name server gives no answer,
  calls keep the last address, emergency calls included, also over a restart. A change of the external address or the
  local networks needs no restart of Asterisk (#2980). Until the name had an address for the first time, calls to
  outside numbers are refused on lines that need it. Emergency calls still go out.
- With SIP over IPv6 on, a line follows its provider when that changes between IPv4 and IPv6, and goes by the
  provider's SRV records (#2972, #2981).
- A line whose provider is a host name is resolved by the server, which writes the addresses for Asterisk. Calls on
  such a line, emergency calls included, keep working while the name server is away, over a reload and a restart, as the
  external address does. A line's requests go only to addresses the server looked up and checked. This needs the new
  Asterisk image; an older one resolves a line's names itself as before (#2991).
- When a provider moves to other addresses while its line is unreachable, calls go out again within seconds, emergency
  calls included. Until now it took up to a minute (#3024).
- A line no longer follows its provider's NAPTR records, so its IP version is the same whether or not the provider
  publishes them (#2998).
- While the server is down, the inbound fallback does not dial its outside number over a line that has no address to
  name to its provider, since the call would have no sound; the fallback's own devices still ring (#2997).
- Backups hold uploaded music on hold, and meeting recordings unless you leave them out (#2916).
- When another server with the same id uses a backup target, such as a copy of the whole install, neither of the two
  removes anything there until an administrator says which one goes on. Admin home and the target say so (#2924).
- A limit of SIP requests per phone and per address, before a password is checked: 30 and 100 a second, both
  settings under **Automatic blocks**. What is over is left out and blocks nobody. Emergency calls and your
  lines are never limited, and Admin home names who sends too much. It needs the new Asterisk image (#409).
  Phones that restart register again within seconds, also while their address is over its limit (#2887).
- Phones at a remote site can register at the gateway over TCP too, on the same port (#637). Update the gateway
  for it.
- A recording of a conference room says where and why it ends early, and so does the room's page. When a
  recording ended because the announcement was missed too often, a moderator can allow recording again:
  everybody hears the announcement first (#2795).
- One person cannot hold up the recording of a conference room again and again. Whoever comes back a second time
  without having heard the announcement is left out of the recording for the rest of the conference, and it goes on
  for the others. The room's page names them, and the recording and the audit log say so. When the announcement was
  missed six times in a conference, the recording ends until a moderator allows it again. Everybody hears the
  announcement then and is recorded, also whoever was left out before (#2895). Whoever is left out hears that the
  conference is recorded without them, and nobody else does (#2931).
- Yealink and Grandstream desk phones load the phonebook: the colleagues, company contacts and personal contacts
  their person sees. A shared phone shows those of whoever is logged in, without personal contacts. On for a new
  server; on one you update, **Phones load the phonebook** in the provisioning settings turns it on (#2664).
- A queue and a number can show their name before or after the caller's on ringing phones of their department
  (**On ringing phones**, off by default) (#2663).
- Public holidays of Belgium, Czechia, Denmark, Ireland, Liechtenstein, Poland, Spain, Scotland and Northern
  Ireland. New office hours of a server in one of these countries or the United Kingdom start with them (#2672).
- Lookup providers sign in with OAuth 2: an admin signs in at the provider once in the browser, or the
  server signs in by itself. When the provider refuses to renew the sign-in, its row and Admin home say
  so, and calls go on without a name (#594).
- Every lookup provider with OAuth 2 has a redirect address of its own, and a sign-in counts only when its
  answer comes from the provider it started at. The provider's form shows the address to register (#2849).
- Signing out of a lookup provider, deleting it or changing its client ends the access at the provider too,
  when it has a revocation address. If the provider does not confirm, the console says so (#2851).
- One person may search a lookup provider 200 times an hour. The number is a setting of the provider. Looking
  up the names of callers is never limited (#2850).
- The web caller's search finds the contacts of your lookup providers, for people with the right
  `lookup.search`, and a caller nobody knows can be added there, from the call screen or a recent call.
  Everybody who may search a provider sees all contacts its account can read (#595). A provider with a
  mapping of your own needs `numbers` added to its `contact` under **Advanced** before a search result
  can be called; NeoDesk providers have it by themselves. The search and new contacts now also need the
  right `phonebook.view`, which every built-in role with `lookup.search` has.
- Recording transcripts can be set per queue and per extension: as on the server, on or off. One "off" on a call
  wins over every "on". Emergency calls, calls to help lines and calls on which someone objected to being
  recorded never get a transcript. For an hour after an emergency call, neither do calls from outside to that
  department, because one may be the emergency service calling back. A transcript is made once its call is over (#602).
- A mood score from 1 to 5 for recorded calls, next to their transcript, and a report with the average per queue
  and day. Off by default, in the departments that get summaries (#601).
- Voicemail transcripts can be set per extension and mailbox: as on the server, on or off. You can turn them off for
  your own mailbox yourself. A message of an emergency call, of a call back from the emergency service or of a help
  line gets none (#2843).
- A webhook and a lookup provider can get the mood score of a recorded call. Off by default, because it is personal
  data that leaves the server, and only for people who may see the recordings (#2844).
- When a visitor of the live chat gives an email address, the agent sees the contact your lookup provider has for it.
  A mapping of your own needs a `lookup_email` request for that (#2842).
- A stereo recording says which side is missing, from when and until when, in the console and in the apps. The API has
  it as `missing_sides` (#2984).
- The phone and desktop apps list the call recordings you may hear, under **Recent**: play them, and delete
  them where you may (#417).
- The browser extension makes links of national numbers in countries without a national prefix, such as
  `06 1234 5678` in Italy and `Tél. 4796 1234` in Luxembourg (#1264).
- `GET /api/me/conference-rooms` and `neopbx conferences mine` list the conference rooms you moderate, without
  a permission. The phone app offers them in the car (#940).
- When the apps do not connect because of the server's certificate, they say why: it has expired or is not
  valid yet, it is another server's, or the device does not trust who issued it (#1405).
- A call's technical details say why it went where it went: the rules that matched, the office hours, the
  trunks tried and why one did not take it (#537).
- A shared desk phone shows the extension, name, language and keys of whoever is logged in, and keeps no
  key and, on Yealink and Grandstream, no list of calls of the person before. While nobody is logged in, a
  newly shared phone calls emergency numbers alone; phones shared before keep calling, see the upgrade notes
  (#454).
- Door stations: the people you list open the door from an answered call, with one key or with **Open the
  door** in the web caller, the desktop app and the phone app. Every opening is in the audit log. Setting a
  door up needs the new right `door.edit`, which only the owner and the system administrator hold by default.
  So does giving somebody an extension that opens a door, or setting up a phone for it (#1197).
- The camera of a door station shows while it rings and during the call (#1198).
- Yealink's multi-cell DECT managers W75DM, W80DM and W90DM, with their handsets by IPUI. A handset taken off
  is dropped by the manager (#1279).
- Call quality reports over many calls: the share of poor calls per day, extension, device, network and
  reason, and the worst calls of a period (#650).
- Write a record of each ended call to a file, a file per call or a TCP address, with the fields you
  pick, for billing programs. Off by default; a call to a help line reads "Help line" (#536).
- Reports by mail every hour. An hour without calls sends no mail (#540).
- Inbound calls by number can be grouped and filtered by the inbound rule they took, which the call log
  now keeps (#538), and call reports filter by the tag a call flow gave (#1004).
- Select several recordings to delete them or download them as one ZIP file (#415).
- A phone's key shows whether an extension of a bridged server is free, ringing or busy (key kind
  `bridge`). The other server allows it per bridge (`share_presence`, off by default) and sends nothing
  else about the extension (#445). Each state is
  proven with the bridge's password, in every bridge mode. A bridge by address made before this version
  has none: delete it on both servers and pair them again to get lamps (#2716).
- An outside caller looks for 30 names in 24 hours when dialling by name, over every call; Settings,
  Calling, **More calling settings** changes it (`dial_by_name_per_day`, #2706).
- Record conference rooms: a recording rule can apply to one conference room, always or when a moderator
  starts it on the room's page. The room hears the rule's notice before a recording starts, and whoever
  comes later hears it before they enter. Only people with the recording permission of the room's
  department hear it (#452).
- Call outside numbers into a conference room with your own outbound rules, caller ID and call limits.
  Whoever answers presses 1 to join. The page shows who was called and did not come in, and calls them
  again (#453).
- A conference room with an opening time calls a list of extensions and numbers when it opens, with the
  rights of whoever set it up. When it could not call them, the room's page says why. **Limits** on the
  rooms page caps the people in any room and the people called by schedule in 24 hours (#453).
- Set the status of a colleague from Supervisor › Live, and show its lists with one line per person
  (#496).
- Announcements of your own: upload one on Incoming calls, **Announcements**, give it a name
  and pick it by that name in queues, menus, call flows and for a holiday. A recording per language;
  `/api/announcements` and `neopbx announcements` do the same (#2331).
- A menu's greeting takes MP3 files, a menu can speak with a prompt set, and a holiday can play an
  announcement before the call goes on (#337).
- A key of a menu can dial by name: the caller spells a first or last name on the keypad and hears who
  fits. People hidden in the phonebook are never found (#336).
- Forwarding exceptions can follow the office hours of the department, leave out holidays and come back
  to the extension when nobody answers. A status can change with the office hours. A possible call-back of
  the emergency service still rings the person (#322).
- Forwards can go to a queue, a ring group, a menu, a call flow or a fax box (#324).
- A server or a site can be in ten more countries: Belgium, Czechia, Denmark, Ireland, Liechtenstein, the
  Netherlands, Poland, Spain, the United Kingdom and the United States, each with its emergency numbers,
  help lines, refused ranges and tones from the regulator's own documents. The country setting says that a
  country missing from the list has no emergency numbers here (#1858).
- A server that changes its country now also refuses that country's premium numbers, once (#1858).
- A number can be always allowed inside a refused range (the Dutch police's 0900-8844 is from the start), and
  a US server refuses 976 numbers in every area code but the toll-free ones (#2695).
- Recordings uploaded into the prompt set Standard now play in every call: queues, voicemail, call flows,
  refusals and meetings, not only in an IVR menu that names the set (#2679). With several companies on
  one server the set stays with the menus that name it.
- The desktop app on a Mac rings without a pause between the rounds of a ring tone (#2702).
- A phonebook page under Admin › People: the company phonebooks of every department, with search, add,
  change, import, export and deleting several contacts at once (`POST /api/phonebook/delete`). Its
  settings name a caller by the last 5 to 15 digits of the number and set the order of the lists (#401).
- **Hide in the phonebook** on an extension leaves it out of the lists people pick colleagues from. It
  can still be called (#401).
- The web caller's dial pad says which number a call will show when an outbound rule sets it (#402).
- A trunk can sign in once for its whole block of numbers (RFC 6140): Telekom DeutschlandLAN's **All
  numbers in one registration**, and **Register all numbers at once** (`bulk_registration`) on a trunk
  made by hand. Telekom trunks from before keep signing in for one number until you turn it on on the
  trunk's page (#211).
- **Add provider** takes Plusnet IPfonie Extended block by block, each with its own login, and adds one
  trunk per block (#104).
- SIP and audio over IPv6 can be switched on in Settings, Network and certificates (`sip_ipv6`,
  `neopbx settings network-set --ipv6`). It stays off by default (#154).
- An outbound rule sets the number its calls show: the extension's, the trunk's main number, or one of
  the trunks' numbers (`shows`, `caller_id`). Emergency calls and help lines never follow it (#346).
- An outbound rule may name a bridge next to trunks, so calls go out over another server's trunks when
  ours fail. The other server allows it per bridge (`outside_calls`, off by default) and applies its
  own rules, blocks and limits; emergency calls and help lines never cross a bridge (#443).
- The dial code `*88` brings your own call from another of your devices to the phone that dials it
  (#678).
- Change several extensions at once on Rooms and doors: select them, then **Change…** for the department,
  on or off, outside calls, showing the number and the ring time. `POST /api/extensions/bulk/update` and
  `neopbx extensions update-many` do the same, all or nothing (#330).
- Import numbers from a CSV file on Incoming calls (More, **Import CSV**), with `POST /api/dids/import` or
  `neopbx dids import`: number, name, trunk, department and destination (#345).
- `neopbx extensions import` and `POST /api/extensions/import` read extensions from a CSV in the layout of
  3CX's user export. The console's import uses them too, so it now takes files Excel saves in
  Windows-1252 and up to 1000 rows (#332).
- On People: import accounts from a CSV and export them, change the sign-in, department and role of
  several people at once, and sort the list by extension or last sign-in. Your account lists the newest
  sign-ins and security changes of the account (#145).
- Try a number and Try an emergency call warn when an emergency call goes out without its caller ID
  (#381).
- `GET /api/roles`, `/api/me/sessions`, `/api/users/{id}/sessions` and `/api/users/avatars` take
  `limit` and `offset`; without a limit they answer everything, as before (#165).
- A longest internal or incoming call (Settings › Security, **More call limits**;
  `max_internal_call_seconds` in the call limits, for the server and each department): an answered
  internal call, a call over a bridge or a call that came in from a trunk ends after it. It is off
  by default, so nothing changes for an existing installation until it is set. Emergency calls never
  end by it, nor does an incoming outside call within 60 minutes of an emergency call from its
  department or with the server's emergency number, which may be the call-back (#406, #2581).
- Pick up a call that rings at a colleague through the API: `POST /api/calls/pickup` or
  `neopbx calls pickup` rings your own devices, and the one that answers takes the call. The rule is the
  one of the pickup code (#500).
- The webhook event `recording.ready` says that a recording can be played, without the audio or a link to
  it. It needs the permission to listen to recordings (#498).
- A call flow's mail step can attach the message a caller left (**Attach the recording**). It goes to one
  address typed into the step and needs the permission to listen to the department's recordings (#545).
- The call log keeps each step a call took through a call flow, with its times and the output it left by,
  in `GET /api/calls/{id}` and the webhook event `call.record`. What a caller typed is never in it (#549).
- With several companies, a line's page names the other lines that count as the same provider, and says
  since when one no longer does (#2761).
- A call flow's record step has an output for a message that could not be recorded, for example to put the
  caller through to a person. Admin home and the event log tell when messages are lost (#2828).
- A menu in a call flow can keep the key a caller pressed out of the call's record, the webhook and the
  exports (#2829).
- After a restore the server lists the voicemail, faxes, recordings, prompts and chat files its database does not
  know, on its disk and on the backup targets, under **Files without an entry** in **Backup and updates**. An
  administrator takes them back or deletes them. Admin home says how many there are (#2755).
- Algo devices made since 2019 prove themselves with their factory certificate when they fetch their settings from the
  phones' own port, as Snom phones do (#1416).
- Admin home says a year before the certificate authority of Snom or Algo ends that NeoPBX can no longer check their
  devices after that day (#3012).

### Changed
- The call flow editor is one map that fills the window. Steps are added, connected, moved and set up right there, and
  problems show where they are. On a phone and for screen readers the same flow is a list with the same functions.
  **Try it** plays a call: you press keys and choose what the office hours, queues and lookups answer (#586).
- From the first release of 2027, versions are year, release and fix: `27.1.0` is the first release of 2027, `27.1.1` a fix for it.
  The server and the apps of a release share the first two numbers.
- A device certificate that is not the maker's counts as none, so a Snom phone that sends one gets its settings by the
  same rules as a phone without. The fetch log says whether a certificate was not the maker's or has expired, and the
  audit log has its subject and fingerprint (#3010).
- A new certificate of the server waits until every desk phone can check it: one from another authority, or without the
  host name the phones use. NeoPBX hands the phones what they need first. The certificates page and Admin home name or
  count the phones that are not ready, and **Use it now** goes ahead. An hour before the old certificate ends the new one
  comes into use in any case, and the page names that day (#2986, #2992, #3005).
- Desk phones get the authority of the server's certificate with their settings where their maker documents a way, and
  check the server with it (#110). Panasonic, Mitel, Cisco ATA, Snom C520 and C620 and Algo get the one of a public
  certificate too (#2987).
- Yealink, Snom and Mitel desk phones and Panasonic KX-HDV answer pages and intercom calls by themselves, from the
  server alone (#315, #2988).
- A status with **Notify the apps of incoming calls** off now holds for every call: ring groups and
  queues no longer wake the phone app, and browsers without an open tab get no push. Until now only a
  direct call to the phone app followed it, and do not disturb still sent pushes to browsers. The
  emergency service calling back within an hour always gets through to them (#400).
- For an hour after an emergency call, calls from outside to its department ring every device of a
  person, also in do not disturb or a status that rings none, and as a ring group member, because it
  may be the emergency service calling back. When the emergency call showed the server's or a line's
  main number, that holds for everyone (#400).
- A queue that rings agents' mobiles rings the mobile alone, once per offer, for an agent whose only
  device is a phone app their status keeps out of calls (#400).
- The templates of 1&1 Versatel, M-net, Placetel, fonial, sipgate and Vodafone Anlagen-Anschluss Plus
  follow the providers' current guides. Placetel gets the caller's number in P-Preferred-Identity,
  fonial numbers as E.164 with the called number read from To, Vodafone its domain in From, and M-net an
  optional proxy for further accounts; see the upgrade notes (#106).
- Each handset of a DECT base registers and calls with the transport, SRTP and codecs of its own
  device in the media settings. Until now the base's file gave every handset those of the base's own
  device, and a handset whose device differed could get 488 on its calls. The Grandstream DP750 and
  DP752 have one SIP setting for all handsets: the file lists every handset's codecs, a device given
  to a handset moves to the base's transport, and the file's preview names a handset whose transport
  or SRTP differs. A base whose file changes takes it at its next fetch (#2574, #2602).
- When a phone gets another device, or an extension moves to another department, the phone's own blf
  and intercom keys to an extension of another company go empty in their place. The audit entry
  `phone.updated` names their positions (`positions_emptied`), and the phone is told to fetch its
  files again (#2576).
- A call counts toward the daily minutes of the call limits from the moment it ends, not up to 30
  seconds later (#2582).
- One person can upload ten profile pictures a minute, their own and those they set for others
  together (429 `avatar_rate_limited`, #1148).
- The provider's picture of a person goes at the next sign-in when the provider has none any more,
  and the directory's photos are read every six hours without a sign-in (#1147, #1100).
- A line's "since" is "since at least" the start when the server was away for more than two minutes
  or crashed: nobody watched the line meanwhile (#924).
- `neopbx_asterisk_ws_closed_total` and the server's log count a web caller's socket that went quiet
  as `heartbeat`, no longer as `browser` (#2467).
- A provisioned phone's files take the transport and SRTP of its device's endpoint in Asterisk, so a
  phone set to require SRTP no longer gets 488. Provisioning's own SRTP setting is gone: encrypted
  audio is set in the media settings only, per device kind and device, and a saved provisioning
  value is ignored. Provisioning's **Transport** now only sets the transport of the device made for
  a new phone. At the update, migration 0102 moves the devices of provisioned phones and DECT
  handsets to the transport provisioning gave the phones (TLS unless you saved UDP or TCP), and at
  the first start every provisioned phone that fetched its files before is told once to fetch them
  again; a call that is up stays. A phone that is not registered then takes them at its own next
  fetch. With the media defaults (desk phones: SRTP off) a phone's audio stays as it was (#436).
- A provisioned phone's files take the codecs of its device in the media settings, in that order, so
  a phone and its endpoint in Asterisk share one (they were set in two places and a phone could get
  488 on every call). A model that has none of the device's codecs keeps its own, and the phone's
  preview warns that its calls fail. Provisioning's own codec lists, the server's and a phone's, are gone
  from the API and the command line (`codecs` in `/api/provisioning/settings` and in a phone's
  `settings`), and saved ones are ignored: set a phone's own list as its device's media override. At
  the update a phone keeps its list unless one was saved in provisioning or in the media settings;
  phones that fetched their files before are told once to fetch them again, and a call that is up
  stays. A later change of the codecs tells the phones whose list changed. A codec a model lacks is
  left out with a warning in the phone's preview (#2572).
- easybell SIP-Trunk with a separate sign-in name follows easybell's Asterisk guide: a new line
  registers the head number with 00, signs in with the SIP user name and names the head number with 49
  in its Contact. It asks for one name instead of two. A line saved before registers and signs in
  exactly as it did: migration 0106 keeps what it registers as, and its sign-in name now stands in
  the field for the SIP user name. To move such a line to the guide's form, add it again (#105).
- A device set to TLS is no longer left out of Asterisk, emergency calls included, while the server
  does not offer SIP over TLS (no certificate for Asterisk yet, SIP over TLS off, or a running
  Asterisk without the TLS transport). It runs on UDP, its phone's file says the same, and Admin
  Home lists such devices under Needs attention. A device that requires SRTP or TLS takes emergency
  calls only until then. Devices move onto TLS only once Asterisk has the TLS transport, and their
  phones are told after Asterisk took the configuration that moves them; an apply that fails leaves
  phones and files as they were. If Asterisk does not bring the TLS transport up after SIP over TLS
  is switched on, the phones stay on their old transport and Needs attention says to restart
  Asterisk (#2573).
- The audit entry `extension.left_company` of a move to another company gives with each record it
  names what it takes to set it up again: a forward's conditions and target, a recording rule's
  mode, direction, announcement and retention, who was logged in at a shared phone. A server-wide
  recording rule is named in an entry outside any department, which only readers of the whole log
  see. The Hot desking page hears of the logins a move ends. A certificate pair is written whole:
  a failed write keeps the old key and certificate (#2536).
- A console built for a base path (`NEOPBX_UI_BASE`) is served under it, and every redirect of the
  sign-in stays there: a refused provider sign-in, the way back and its default, a step-up's way
  back, the provider's sign-out and the app sign-in's refusal. The server reads the base from the
  build. The sign-in page under a base asks for no session. Such a console signs out at the
  provider back to `<base>/login`: register that address at the provider (#2563).
- A caller who came over a bridge and types the number a call flow's transfer goes to reaches
  only what the bridge reaches, as in a menu; a number the admin wrote into the step is not
  limited. This holds for every transfer number built from names (the digits of an input step, a
  variable): for such callers it can no longer be an outside number, and the flow goes to its
  fallback instead. A call taken over after a restart knows its bridge by its caller's trunk
  (#2559).
- A scoped API token gets 403 `token_not_for_self` from the lookup of a caller
  (`GET /api/phonebook/lookup`), and the chat answers it without the chats that wait for its
  account's extension, ring groups and queues (#2558).
- A phone's own blf or intercom key is saved only to an extension the saver sees, in the phone's
  company: any other number is refused with 400 `key_target_hidden`, the same answer as for a
  number that is no extension. A key saved back unchanged stays. The audit entry `phone.updated`
  names the key positions that changed, not their targets (#2557).
- A new self-signed certificate is kept only once its audit entry is committed. The installer's
  first owner password file also goes when that account is disabled, deleted or moves to sign-in
  through a provider; a file that cannot be deleted gets the audit entry
  `account.first_password_file_not_deleted` with the error. An upload whose request is cancelled
  while it waits to be converted is not converted (#2536).
- A sign-in provider's PNG or WebP icon is refused with `icon_invalid` when a side is under 1 or
  over 1024 pixels (#2531).
- A caller who came over a bridge and reaches a menu with direct dialling dials only the
  extensions the bridge reaches: its exposed numbers, and those of its department when it is
  limited to one. Other callers dial every extension the menu offers, as before (#2529).
- Test a flow by calling me (`POST /api/call-flows/{id}/call-me`), the Discord channels one may
  dial (`GET /api/me/discord-channels`) and the favourites (`GET` and `PUT /api/me/favourites`)
  refuse a scoped API token with 403 `token_not_for_self`, as the other routes of one's own
  extension do (#2539).
- A phone's own blf and intercom keys to an extension the reader may not see are answered without
  their number and label, as the device key list and the preview show them; saved back so they
  keep both (#2544).
- In multi-company mode an extension moved to another company also leaves the old company's
  recording rules for it, its forwards and exceptions to places of the old company, the old
  company's favourites of it and its hot desk logins on the old company's shared phones; the
  audit entry `extension.left_company` names them. A new web caller takes as keys only the
  favourites its person may see (#2543).
- A scoped API token on a route of one's own extension (`POST /api/calls` without
  `extension_id`, `/api/me/status`, `/api/me/calls`, `/api/me/devices`, the click-to-call routes,
  queue log-ins and the other routes of Your devices) gets 403 `token_not_for_self`: such a token
  acts only through the permissions it carries and has no extension of its own (#354), and was
  told the account has no extension. Name the extension and give the token the permission, or use
  a full token (#1051).
- A bridge without exposed numbers now reaches only extensions, ring groups, queues, IVR menus and
  call flows from the other side, also a bridge set up before this update. Paging groups,
  intercom, shared voicemail boxes, conference rooms, park slots, fax numbers and every other kind
  of number need to be in the bridge's exposed numbers. A call to an extension still goes to that
  person's voicemail when nobody answers. To let people on the other server page here or reach a
  shared voicemail box, add those numbers to the bridge (#2229).
- Intercom and the office hours codes are rows of the dial code table (Dial codes page,
  `/api/feature-codes`), so one check keeps every code from starting another (#395). A fresh
  installation gets `*90` for intercom and `*51*`, `*52*` and `*53*` for office hours (open, closed,
  back to the schedule). An existing installation keeps its intercom code, `*9` or the one saved;
  its office hours codes move from `*31*`, `*32*` and `*33*`, which the status codes `*31` to `*33`
  start, to `*51*`, `*52*` and `*53*`, so tell the people who switch office hours by phone. A code
  another feature already held goes in switched off. Codes saved before that overlap (`*9` and the
  voicemail menu `*97`) keep working as before, and the Dial codes page shows the overlap on both
  rows (`overlaps` in the API) until one of them changes; a new or changed code that would overlap
  another is refused.
- Messages callers leave in a call flow are recordings now: people who may listen to the department's
  recordings find them under Recordings, with the notices, encryption, archive and storage limit of every
  recording (#546). They are kept for 30 days as before, with a setting of their own; see the upgrade notes
  (#2827).

### Fixed
- Native install: a `rollback` to a version that cannot open the database changes nothing any more. It says so before it
  stops the server and names the way back with the older database. Until now the older server stayed down. `rollback --with-database` also works
  right after such a rollback. When the version before does not come up, the newer one runs again with all its data,
  and after a power cut in the middle `rollback --undo` takes the newest database back (#3101).
- The tray menu of the desktop app on Linux shows its shortcut and its checkbox beside their own entries only (#3117).
- Settings of the desktop app says when NeoPBX writes no log on this computer, why, and what to do about it (#3096).
- The desktop and phone apps, the web caller and the console load what they could not load once the server answers
  again, also when it could not be reached at their start: the status, the last calls, the badges and the fax list no
  longer stay missing. In the fax window, **Send fax** says that it waits for the phone system and comes on as soon as
  it answers (#3086).
- Removing the desktop app installed from the .msi takes the fax printer along while a printout waits: its background
  program, its start entry, the printer and the app's folder go, as with the .exe (#3082).
- The fax printer of the Electron desktop app starts with Windows also when the person's folder has a space in its
  name (#3091).
- A policy file an account may not read counts as unreadable for the desktop app on Windows, whatever rights the app
  runs with.
- A native install always has a way back from an update with its SQLite database, also when the console installed it
  and when 1.0.0 started it. The new version works on a copy until it is healthy, and the version before comes back
  with its own database when it is not. `neopbx.sh rollback --with-database` works after every update and names the
  copy, its version and what is lost. When it fails, the server runs on as before. The server deletes the database
  from before 14 days after the update; the Updates page says until when it stays. Without room for the copy, or with
  PostgreSQL, the Updates page says so first (#3051).
- `neopbx.sh update` on a native install really checks the free disk space before it copies the database; the check never
  took effect (#3051).
- Calls to a phone whose registration Asterisk kept no longer go straight to voicemail for up to a minute after
  Asterisk restarts, which every update that replaces it does. The phone rings at once, also as a member of a ring
  group, and the console no longer shows it as offline for that time (#3064).
- A Docker install made from release tarballs takes the new version when it is updated from the next release's
  tarballs. It kept the old server and said "Updated". Docker and native updates now fail when the server that runs
  afterwards is not the new version (#3055).
- The desktop app on Windows is left alone by antivirus programs that watch what programs do: one took the app away
  seconds after the first sign-in. NeoPBX now starts everything from the folder it is installed in, starts no
  command-line tools of Windows, and its fax printer starts with the computer only once somebody uses it (#3060).
- A policy file the desktop app cannot read never gives a managed computer more than its administrator allowed: the
  policy read last applies, or the fax printer and the start at sign-in stay off, and Settings says so (#3060).
- The desktop app's Windows packages no longer bring a test program along (#3058).
- The desktop and phone apps take calls again right after signing out and in, without a restart. When an app's phone is
  not registered for 15 seconds, the app says so with the reason on every page and keeps trying (#3059).
- A native install installs its sound packs, so callers hear the spoken prompts, the tone after a voicemail greeting and
  the music on hold. Installs that lack them get them at the first start after the update. Admin Home says when a
  sound pack could not be installed (#3065).
- The desktop and phone apps work with a server that has not been updated yet: forwarding, voicemail, the call list,
  recordings, contacts and the team are read, and a forwarding exception can be saved (#3068).
- After a restart of Asterisk, calls go out on a line that signs in within two seconds of its sign-in. It took up to 15
  seconds before. Emergency calls never waited.
- The line under a chosen filter is straight. Its ends used to bend up.
- The file of a mixed recording ends exactly where the recording was stopped, or where somebody came into a
  conference without having heard the announcement, however many keys were pressed before. It needs the new Asterisk
  image; with an older one the server cuts a little more off (#2996).
- A parked caller, or one who is transferred, is no longer hung up when Asterisk is slow to ring the next phone. The
  server tries again, and a parked call waits on its slot meanwhile (#2995).
- When a dialog asks for your password as you save, it stays open under the question. It keeps what you entered and
  says why the server refused it (#2994).
- When one side of a call hangs up after Asterisk stood still while the server restarted, the other side is hung up
  too. The server noticed only sometimes that it got no more events, and not while a call was up (#3013).
- A call that is up while the server restarts goes on when Asterisk is too busy to answer a question about it. It was
  hung up two seconds later before (#3022).
- An external address entered as a host name follows a changed IP address within a minute. Asterisk read it only at
  its start before (#156).
- Behind a NAT, a line without a From domain tells its provider the external address in From and
  P-Asserted-Identity, not the server's private one (#156).
- After a restore, a voicemail message or a fax is taken back only from an archive copy this server made that is still
  the same file. **Files without an entry** says why another one cannot be taken back. Let the archive run once after
  the update before you restore an older backup (#2945).
- Uploaded greetings of IVR menus are in every backup, and can be uploaded in a Docker or native install (#2948).
- A meeting recording that starts while its drive is away has its file also when the server was restarted
  meanwhile (#2949).
- A voicemail message that was moved to another mailbox after a backup plays from its archive copy when that backup is
  restored without the voicemail (#2956).
- A recording in the archive plays, and is taken back after a restore, only when its copy is the file the server
  archived (#2926).
- A voicemail message whose file is gone from the server can be forwarded before anybody played it (#2919), and the
  archive copy of a message that was moved names its new mailbox (#2918).
- A greeting, also one of a menu, a prompt, music or a chat file uploaded while its drive is away is refused with the reason. A greeting
  spoken on the phone waits and moves to the drive once that is back (#2917).
- A meeting recording is kept when its drive goes or comes back while it runs, and ends before the server's own disk
  is full. One without a file says so (#2925).
- A restore works also when a drive is mounted at a folder of recordings, voicemail or faxes.
- A slow disk of the database no longer holds calls while a recording starts or ends, and a recording that was
  stopped ends at the stop also when the server stops before anything was saved (#2897).
- No call to an emergency number waits for the database, whether it is dialled directly or a recorded call is
  transferred there. Other calls no longer wait either for what was changed in the settings to be read again (#2927).
- A server that starts while the database is slow takes over all calls at once, and their recordings go on. Each
  recorded call made all calls wait for up to nine seconds, and its recording ended (#2922).
- A stop also ends a recording Asterisk has not begun yet. A recording that is stopped before it holds anything leaves
  no failed entry, and a conference's recording that was stopped no longer stays open in the server (#2944).
- When Asterisk does not confirm in time that a recording began, the call or the conference says that it is not
  recorded, and nothing is recorded later either, also when the server restarts meanwhile. The same holds for voicemail
  messages, greetings and what a call flow records (#2963).
- A recording is kept, and a pause silences it, also when the server did not hear from Asterisk that it began. It was
  lost before (#2983).
- A conference's recording whose entry was not written yet when the server restarted is listed right after the restart.
  It could stay unlisted until the next one (#2977).
- The recording of a call can be played right after the call. It could be listed as being processed for half a
  minute (#2951).
- When Asterisk makes the channel of a line too late and the call goes out over the next line, nothing of the first
  attempt stays in Asterisk, also for an emergency call (#2964).
- Click to call and `POST /api/calls` from your own extension to an emergency number no longer wait for the
  database (#2937).
- When the last hour's emergency calls cannot be read as the server starts, it asks until the database answers. Before,
  every outside call counted as a possible call back for an hour (#2941).
- The call log keeps what a call did before a restart when the database answers late (#2942).
- Admin Home says since when calls run on older settings because the database cannot be read (#2943).
- A paused recording that cannot go on says so: the call hears that it stopped, the API answers 409
  `recording_resume_failed`, and nobody believes that they have a recording (#2899).
- A conference room's recording keeps nobody who had not heard the announcement, also when nothing could be saved
  before the server stopped and everybody left before it was back (#2896).
- Moving a number to another line takes a signed-in person who confirms the password when the recording rules
  there keep its calls for less, or do not record them (#2908).
- The recording rule of an extension or a queue moves with it to its new department (#2898).
- A caller who withholds their number is anonymous everywhere, also when the provider passes the number on:
  on phones, in the call log, exports, webhooks, apps and lookups. Blocks and rules for anonymous callers apply
  to them, and a block of a number catches a person who hides it. A fax still shows the station ID the sender's
  machine transmits. Numbers already in the call log stay (#2886). Asterisk hides them from the first step of the
  call on, also in conference rooms (#2909). With the new Asterisk image they stay hidden until the call ends,
  whatever the provider sends about them during it (#2933).
- A person who hides their number for a call stays anonymous to the other side until the call ends, also once it
  is answered, held or passed on, towards a line and over a bridge. It needs the new Asterisk image (#2936).
- A call goes on when the provider asks to carry it on over a new connection: NeoPBX refuses the new connection and
  keeps the one the call has. A caller who withholds their number stays anonymous then too. It needs the new
  Asterisk image (#2940).
- A provider keeps the caller ID a call went out with until the call ends, also after a transfer. It is told no name
  or internal number of anybody here, and nothing at all when somebody else takes the call over (#2950).
- On a line whose provider needs the real number, the messages that keep a hidden call's session alive are marked
  private like the call itself. It needs the new Asterisk image (#2958).
- A call of the web caller no longer ends after 45 seconds while both sides hear each other and nobody has a camera on.
  It happened with **Video calls between colleagues** on for the department, which is the default. It needs the new
  Asterisk image (#3016).
- An emergency call back reaches the person who called also while the new holder of their old extension is on an
  emergency call (#2882), and says which extension it came in for (#2881). Both hold when the server restarts
  while it rings (#2900).
- A phone's keys show only whom it may see as soon as its department changes. This needs the new Asterisk
  image; Admin home says when the old one still runs (#2871).
- Moving an extension, a queue or a number to a department whose rules keep its recordings for less, or do not
  record, needs a signed-in person who confirms the password. API tokens get `retention_token` (#2891).
- A recording that cannot be paused stops, and the call hears that it stopped (#2889).
- Cancel while you record a prompt by phone ends the call. A server restart leaves no recording by phone in
  Asterisk's folder, and a menu that still named another company's prompt set can be saved again (#2802).
- In the desktop app a faster voicemail keeps the voice's pitch, and the player offers no earpiece (#2808).
- When the emergency service calls back within the hour, it also reaches a device that was removed after
  the emergency call if the server restarted since, and a softphone an administrator had set up whose
  extension went to somebody else (#2854).
- The call back wakes the phone app that called when its device was removed since, and rings the person at
  their new extension when they have another one now. The new holder of the old extension declines for
  themselves alone (#2858).
- The call back also rings the device that called, and the person at another extension, when the extension
  the emergency call came from was deleted or switched off since (#2870).
- A phone that is removed after an emergency call shows nobody's state from that moment on. Update the
  Asterisk image together with the server (#2859).
- Call recordings and voicemail play in the desktop app; until now it had no player for them (#417).
- The browser extension no longer makes one link of an emergency number and the number beside it, as in
  "112 / 118" (#1264).
- A person keeps their own calls and recordings when they get another extension or none. Whoever has the old
  extension next still sees none of them (#2098).
- A call at a desk phone that runs while its extension goes to another person stays with the person on it, in
  the live calls and with every control, until it ends. The same goes for whoever logs out of a shared desk
  phone during a call. A call in their web caller or app ends at the change, as before (#2777).
- An emergency call in the web caller and the apps goes on, with audio both ways, when its device is removed
  or switched off, its extension goes to another person or the session ends. The emergency service's call
  back still reaches the person for an hour (#2840).
- A call recording whose entry was not saved before the server stopped is found again after the start, with
  the call it belongs to. When that is not known, Home says so. A recording that was cut off by a stop of the
  server is deleted when its time is over, as any other (#2836). A conference room's goes on over the restart,
  listed and with its stop (#2855).
- A dial code for opening hours holds up no other call while the database is slow (#2835).
- A lookup provider whose last department is deleted goes off. It served every department from then on.
- A call handed on to you is in your own call log (#2837).
- After Asterisk stood still for some seconds, the server notices when it gets no more events and connects
  again, so a hang-up reaches the other side (#2841).
- A call that came to an extension after it changed hands is in the call list of the person who took it, also
  when it began or rang before (#2777).
- A person who gets another extension during an emergency call stays busy for calls to the new one until the
  emergency call ends (#2838).
- When two NeoPBX servers are down at once, each takes only its own calls for ones its fallback number sent
  back (#2778).
- The steps in a call's technical details say when more followed than are kept (#2778).
- A call to a help line no longer names the outbound rule it took, which could give the number away.
- A fax that a call limit refuses says so (`call_limit`) instead of "No trunk could take the call", and the
  lines' state stays as it is. It is tried again like a fax that found every line full (#2753).
- Call record files are deleted with the call journal's retention, up to a day after their calls. **Keep
  records for** (`keep_days`) keeps them for a time of their own, for billing programs that need them longer.
  A file holds the calls of at most a day and begins anew after a restart or a change of the settings, so its
  first line always fits its records. An API token cannot make files go sooner (#2756).
- A recording whose copy in the archive cannot be removed is not deleted and says so
  (`recording_archive_copy_failed`). Its row and Admin home show it, and the server tries again every hour
  until it is gone. A signed-in person who may delete recordings on the whole server can delete it and leave
  the copy; the audit log then names the backup target and the place where the copy was last found, also
  after the target was moved (#2824). One deleted while it was being archived
  leaves no copy behind, and recordings that have to stay do not hold back the others (#2758, #2789).
- A backup target that does not hold the copies the server expects is a fault of the target, which Admin home
  names: a folder whose drive is away, also on an SFTP server and also when nothing was in it, a missing
  bucket or prefix, and a target that was pointed at another server, account, bucket or folder. No copy of a
  recording, a voicemail message or a fax counts as removed, no day of chats as archived, and nothing is
  written there. Admin home says where the copies are and how to go on (#2790, #2811, #2812, #2816, #2817).
  It also says when recordings are not being archived for another reason, such as an S3 access key without
  the right to list the bucket. A recording whose copy is there plays all the same.
- A backup counts as copied to a folder or an SFTP server only when the target holds the earlier ones. While
  its drive is away nothing is written there, Admin home names the target, and the server keeps its own
  scheduled backups until the target has a new one. It makes no more of them before they fill its disk (#2823).
- While the drive with the call recordings is away none is deleted, not for its age and not by hand; Admin home
  says that the files are missing (#2792).
- Calls recorded while the drive with the call recordings is away can be played meanwhile, and the server moves
  them to the drive once it is back. Admin home says how many wait (#2873).
- Voicemail, faxes and meeting recordings that arrive while their drive is away wait in the data folder and move to
  the drive once it is back. Admin home says how many wait (#2888).
- Copies of call recordings go into a folder of the server on the backup target. A server lists, takes back and
  deletes only copies it made itself, also when several servers share a target (#2907).
- On a backup target that several servers share, each server's schedule counts and removes only the scheduled backups
  that server made (#2915).
- A voicemail message or fax whose file is gone from the server is read from its copy in the archive, on the phone
  too, and put back (#2903).
- After a restore, **Files without an entry** lists meeting recordings, uploaded music and faxes the server had not
  read yet. A meeting recording can be taken back to its meeting (#2902).
- While the drive with the meeting recordings is away none is deleted, and Admin home says that the files are
  missing (#2862).
- Recordings that a stop of an earlier version cut off are deleted when their time is over, a week after the
  update at the earliest (#2860).
- A recording that was stopped or paused, or that somebody objected to, stays so when the server stops right
  after, also while its database does not answer (#2878).
- Admin home says how many recordings could not be archived while others went through, how old the oldest is
  and why (#2834).
- A second backup target at the place of another one is refused, and what a failed try of the voicemail or fax
  archive left is removed only when no message or fax has a copy of that name (#2833).
- The list of backup targets and Admin home name targets that were at the same place before (#2874), and a target
  whose first copy never arrived is no longer called away (#2863).
- Keeping something for less time takes a signed-in person who confirms their password: calls, recordings and
  recording rules, voicemail, faxes, chats and website visitors, meeting recordings, the logs and the
  schedule's backups. An API token can only keep more (`retention_token`, #2791). The same holds for deleting or
  switching off a recording rule that keeps longer than the setting, for changing what it applies to and for a
  rule that takes calls from one that keeps them longer (#2861, #2866), for emptying the event log, for more frequent backups that then reach less far back, and for
  switching off or moving the archive of voicemail, faxes and chats; the console says first how many get no
  copy (#2820, #2821). Two changes at the same moment are held against each other (#2818).
- A standby whose sync fails says so on Admin home with the reason, and in the metric
  `neopbx_standby_sync_ok` (#2815).
- Restoring an uploaded backup without a passphrase or a signature this server can check warns and asks for
  its name, and wrong passphrases of backups on the server count in the limit of five. A standby's download
  ends at `NEOPBX_BACKUP_UPLOAD_MAX_BYTES`, the certificate directory cannot send the server on to plain http,
  and the clock check takes only the answer to its own question (#2786).
- The call journal and meeting recordings delete nothing while their retention setting cannot be read,
  instead of going by the default number of days (#2781).
- Recordings that cannot be archived do not hold back the ones after them (#2780).
- Recorded conference rooms (#2760): what somebody says who missed the notice, and came back while the server
  was down or had lost Asterisk, is cut from the file. When the same person makes the notice start again for
  the third time, the recording ends for the rest of the conference, and the room and its page say so. A key
  pressed during the notice is answered after it, so everyone hears the whole notice. A notice that ended while
  the connection to Asterisk was lost plays again; until now the room was never recorded, and people at the
  door waited for ever.
- An hourly report counts the calls that ended in its hour, so a call over the full hour is no longer left
  out of every one. A server that was away makes up for the hours it missed (#2759).
- A download of recordings or of a backup is cut off when nobody reads it for a minute (#2759).
- Voicemail and faxes no longer expire while the drive with their files is away, also when something new
  has made the folder again on the empty mount point. Admin home says that the files are missing (#2763).
- A phone that announced itself on the network stays listed for ten minutes once it answered, whatever
  else arrives (#2766).
- Removing the last key of an expansion module removes that module's keys from the desk phone too (#2769).
- With several companies, two lines that name one provider's server by different host names count as the
  same provider while both names lead to the same addresses, so a call for the other company's number reaches
  its own line (#2728). The names are looked up after a line is saved, so a slow name lookup does not hold up
  the save, and the line's page says when no answer came (#2798).
- Someone whose phone had a recorded conference room on hold during the notice hears it when they come back,
  before they are recorded (#2721).
- Texts a phone sends inside a call over a bridge no longer delay the lamps of that bridge (#2762).
- A US number blocked as an area code and a star without the 1, such as `3125550*`, now matches (#2701).
- A voicemail greeting recorded in the console or the phone app shows as recorded, not as uploaded (#2730).
- A state of a bridged server's extension counts once, also across a server restart (#2726), and texts sent
  inside a running call have the same limit as other texts (#2727).
- A search in the phonebook and the list of numbers takes digits for a phone number only when no letters
  were typed with them: a name like `ezb2f6` no longer finds a number with 26 in it. The list of numbers
  finds `030 2312` as the phonebook does, and the web caller's search finds `030.2312` (#2750).
- A log server or phone book removed from a phone's settings is switched off on the phone; one typed on the
  phone itself is gone after its next fetch. Saving the phone's sheet keeps a log level and a phone book
  interval the form cannot show exactly, and a new phone is listed under **Found on the network** also
  while made-up ones fill the list (#2744).
- Android: Answer and Decline on the incoming call screen act at once instead of waiting for Android to
  deliver a message, which could take seconds. A call that ends just as somebody taps Answer on a locked
  phone no longer asks for the PIN (#2735).
- While somebody is on an emergency call, every call to them takes their busy rule instead of ringing, also
  a possible call-back of the emergency service, so it cannot put the emergency call on hold. Everyone
  else still rings (#2697).
- In the web caller and the phone app, Transfer and Add person let you pick a colleague in do not disturb while
  the emergency service may be calling back; the phone system then rings them (#2690).
- An agent a queue offers a call to, and a person added to a call, get a push in browsers without an open web
  caller, by the same rules as for a direct call (#2677).
- With callers matched by the last digits, a lookup provider that knows the whole number names the caller
  before a phonebook entry that only ends in the same digits (#2676).
- An outbound rule that takes an outside-line 9 or 0 off now works for ordinary calls in every country: the
  prefix and a whole national or international number is that number. Until now such calls were refused as
  an unknown number in many countries, such as 9 in the United States and 0 in Spain and Poland. Emergency
  calls and refused numbers are read as before. Digits that are also a help line stay hidden: a call to a
  number such as 03 211 60 00 in Antwerp, dialled behind an outside-line 0, is logged as "Help line" (#2691).
- A forwarding rule newly names only people and mailboxes the account sees, as it does for queues, groups
  and menus. Rules that are set stay (#2707).
- A call that waits where a forwarding exception sent it still rings back to the person after a server
  restart, and the rules of the phone that rings say what follows, not those of who sent the call on
  (#2705).
- The recordings of the prompt set Standard stop for other companies the moment multi-company mode goes on,
  also when reading the recordings fails; Admin Home names that failure (#2717). A menu that names no
  prompt set shows the set it plays (#2718).
- Asterisk hands the server at most 100 SIP texts of one phone or line at once and 20 a second after that,
  and none longer than 4,096 bytes (#2715).
- On a server in the Netherlands `*31*112` is an emergency call, as some landlines there hide the number
  with `*31*`; with the server down and in the apps too (#2687).
- With the server down, a blocked caller in the United States is refused also when the line sends ten
  digits without the 1 (#2673).
- With several companies on one server, a call for a number of another company's trunk goes to that
  number's own trunk. It went to the default destination of the trunk it arrived on, when two companies
  have trunks at one provider address and the provider does not say which one a call is for. A call that
  names no trunk's number or account is refused there, and on a trunk several companies share. With one
  company nothing changes (#2666, #2708).
- After a blind transfer to an outside number only the minutes from its answer on count for that number,
  and the minutes before for the number that was on the call (#2709).
- A trunk behind an outbound proxy also takes the calls that come from the proxy's address, and a
  registrar name without DNS records, such as Telekom's `sip-trunk.telekom.de`, no longer costs the
  trunk its other addresses or writes errors into Asterisk's log (#2656).
- Whoever acts for a colleague on Supervisor > Live adds themselves to the colleague's call, or merges
  it with a call of their own, only with the right to listen in on it (`call.listen`) (#2671).
- An outside number that someone adds or merges into an outside call counts against the calls at once
  and the minutes of the day of whoever added it, beside the first. The call log names both numbers
  (`also_called`) and finds the call by either (#2669).
- The minutes of the day stop counting for an outside number that leaves a call of three while the other
  two talk on (#2699).
- The address block list never blocks a trunk's outbound proxy or second server (#2656).
- A call keeps its number in the call log when a help line someone adds to it does not answer (#2670).
- A call goes on when the server restarts at the moment it is being connected, and when it had three
  people on it before and the one who was called left (#2652).
- A help line is never called into a meeting, and nothing keeps its number (#2712).
- Turning SIP over IPv6 off is refused while a trunk or bridge in use has an IPv6 address, and the
  message names them (#2667). A bridge to an IPv6 address no longer holds back every change to Asterisk
  while SIP over IPv6 is off.
- `POST /api/trunks` takes at most 1000 numbers, and one answer names every number that is on a trunk
  already or given twice (#2668). **Add provider** finds blocks that overlap before it adds the first.
- While Asterisk's Opus module is not loaded, no device, trunk, web caller or live chat visitor is
  offered Opus, so their calls keep their audio, and Admin Home says so (#2650).
- The app takes over at once from one of its processes that crashed while it renewed the sign-in, and
  never from one that is only suspended (#2660).
- New SIP passwords on Rooms and doors asks for the password when it has to; until now the button did
  nothing then (#331).
- A call that may be the emergency service calling back, joined into a colleague's call, was ended by
  the longest internal call. It is not any more (#2581).
- After Asterisk stalled, the server could take a connection attempt that it or its former process
  had given up for another server and stay away for 30 seconds, while calls took the failsafe. It now
  connects again at once when nobody holds the connection (#2520).
- The web caller's dial pad on a phone was a few pixels taller than its screen and moved under the
  finger; it now fits (#1441).
- The native installer tries a download again when the registry resets the connection (#2605).
- A PostgreSQL restore holds about half the locks at once (3,290 instead of 6,230), so it fits a
  PostgreSQL server with default settings beside other work: the data it replaces is dropped in a
  transaction of its own, after the restore is committed. A restore that fails still leaves the data
  from before in place. When PostgreSQL's lock table is full all the same, the error says so and names
  the setting, `max_locks_per_transaction = 256` (#2583).
- After an update from the Updates page a native install also gets the release's own
  `/opt/neopbx/neopbx.sh`; it kept the one of the release before (#2596).
- Images, server builds, sound packs, the speech engine and meeting dial-in download from
  `ghcr.io/neo-stk` again: the organisation is called neo-stk now, and the registry answers the
  old paths with 403 (#2505).
- The number plan answers for a department range of any length: a range of more than a million
  numbers no longer shows an error, no request walks the whole space, and the free runs come a page
  at a time (`runs_limit`, `runs_offset` and `ranges_total` on `GET /api/numbers/space`). A
  department the account cannot see answers 404 there, as elsewhere (#373).
- A recording track that started in the moment before a server restart is no longer left out of the
  file: the new server starts it when it was asked for, mutes it when the recording is paused, and
  asks for the recording of a stereo track whose channel came up during the restart (#2140).
- A call the server places (a ring of a phone, a meeting's dial-out) waits for its channel to enter
  the application before it dials, instead of trying the dial again for up to a second: on a slow
  machine such a dial no longer fails (#1048).
- The dry run of call routing (**Try a number**) shows a number with a bridge's prefix going across
  the bridge, as the engine sends it, with `bridge` true in the answer; it showed it as unknown
  before (#444).
- A parking slot without a music on hold class of its own plays its department's class, and the call
  handling settings' class only when the department has none (#455).
- The daily minutes of the call limits count the talk of calls that are still up, so a long call
  holds back the next one of its kind while it lasts (#407).
- A Docker update changes the `SERVER_IMAGE` and `ASTERISK_IMAGE` lines of `.env` that name
  `ghcr.io/neodeskapp`, set or commented out, to `ghcr.io/neo-stk`, and removes the images under the
  old path once the way back no longer needs them.
- The Docker manager reads a setting that `.env` sets with `export` (`export NEOPBX_SIP_PORT=5070`)
  and no longer adds the template's line for it again at every update (#208).
- A Docker update recreates Asterisk when compose.yml changed its container, such as a new mount,
  also when the image stayed the same. As with a new image, it waits while calls are up (#259).
- Turning SIP over TLS on, or a new certificate under the same file, no longer asks for a restart of
  Asterisk: the reload that the change starts brings the TLS transport up. Turning it off and a
  changed SIP or TLS port still need the restart, because Asterisk keeps the old listener until then.
  The phone engine's status and the setting's text say so (#2587).
- An update's log says the SIP keeper holds connections of signed-in apps and web callers, not
  calls (#2319).
- Linux: removing the desktop app's deb or rpm package stops the fax printer's program at sign-in
  and takes out its entry. Before, it went on running in each person's session and started again at
  every sign-in (#2494).
- The desktop app removes the download folders (`neopbx-update-*`) that earlier updates left in the
  temp folder, on Windows about 30 MB each (#2503).
- After leaving a message in a call flow, a caller hears the next step after about two seconds at most,
  also while the server is busy saving it; they could wait up to 30 seconds in silence (#2830).
- A caller whose message a call flow could not keep hears that, and no longer that it was recorded (#546).
- What a caller says at a call flow's speech input is deleted once it was turned into text; it stayed on
  the server for 30 days (#546).
- A call flow that calls your phone and records you, and a voicemail message left through click to call, hold
  everything you say. About half was missing (#2787).
- Calls go on while the disk of the database stalls at the start or end of a recording (#2803).
- A line whose provider name got no answer when the configuration was written is checked again every 15
  seconds, and taken out when the name leads to this server (#2810).
- A line that does not sign in and whose provider is not checked says "Not checked" instead of waiting for the
  phone engine (#2568).
- The apps wait less for a renewal of the sign-in that another copy of the app started and did not finish (#2660).
- A restore no longer deletes files made after the backup. Without an entry they stay for 30 days, also after a
  database was put back by hand (#2755, #2801).
- With the server down, nothing a caller presses reaches a door station (#2783).

### Upgrading from 1.0.0
1.0.0 names the registry path from before the organisation's rename (`ghcr.io/neodeskapp`), which
answers 403 now. GitHub forwards the old release and API addresses, so the update itself works.

- Docker: update from the console's Updates page, or run
  `sudo bash /opt/neopbx/neopbx-docker.sh update --release 1.1.0`. The 1.0.0 manager downloads and
  checks the release and hands over to the release's own manager, which puts its `compose.yml` and
  itself into `/opt/neopbx`, pulls the images from `ghcr.io/neo-stk` and fixes `.env`. Only
  `compose.yml.prev` keeps the old path, for the way back with `neopbx-docker.sh rollback`.
- Native: update from the console's Updates page. It replaces the server; about a minute after its
  start the new server has the update service replace 1.0.0's copy of `/opt/neopbx/neopbx.sh`, which
  downloads from the old path, with the release's own, checked against the release's signature
  (#2596). Nothing restarts for it. For the release's Asterisk build run
  `sudo bash /opt/neopbx/neopbx.sh update --download` afterwards; it changes Asterisk only while no
  call is up. Without the Updates page:
  `curl -fsSLO https://github.com/neo-stk/neopbx/releases/download/v1.1.0/neopbx.sh && sudo bash neopbx.sh update --download`.
- Desktop app on Windows: 1.0.0 downloads the update by itself and installs it when you quit the app, or with the
  button in Settings. Where Bitdefender removed 1.0.0, download the new version and install it by hand.
- Desktop app on Linux: nothing to do. Once the new app replaces the fax printer's program, the
  program knows how the app was installed and goes with a removed deb or rpm.

After the update, look at these. [upgrade-notes.md](docs/upgrade-notes.md) has every change of behaviour.

- **Docker with HTTPS on, installed before 1.0.0-rc.1:** the plain HTTP port 3376 stays open on every address until
  `/opt/neopbx/.env` has `NEOPBX_PLAIN_HOST=127.0.0.1`. Admin Home warns about it. Add that line and run
  `sudo bash /opt/neopbx/neopbx-docker.sh update --release 1.1.0`, unless a reverse proxy on another machine uses the
  port. Installs since 1.0.0-rc.1 have it closed (#857).
- **External address:** behind a router without one, Admin Home says that calls may have no sound. Enter the router's
  public address or host name under **Settings**, **Network and certificates**.
- **Desk phones:** leave them switched on. They fetch their settings and from then on refuse a server whose certificate
  they cannot check.
- **Highest fax speed:** the setting had no effect and holds now. Set it back to 14400 if you once lowered it and your
  line carries more.
- **S3 backup targets with an archive:** the access key needs `s3:ListBucket`.
- **Greetings of menus:** backups from before the update do not hold them, so make a new one.

---

## [1.1.0-rc.3] — 2026-12-25

A release candidate of 1.1.0. What changed is listed under [1.1.0](#110--2026-12-25).

---

## [1.1.0-rc.2] — 2026-12-24

A release candidate of 1.1.0. What changed is listed under [1.1.0](#110--2026-12-25).

---

## [1.1.0-rc.1] — 2026-12-24

A release candidate of 1.1.0. What changed is listed under [1.1.0](#110--2026-12-25).

---

## [1.0.0] — 2026-12-20

First stable release of NeoPBX: a self-hosted phone system built on a Go server and NeoPBX's own
Asterisk build, with a web console, a web caller, and unsigned desktop packages for Windows and
Linux with a left sidebar and an integrated borderless top bar. Install with Docker Compose,
natively as systemd units, or as a VM appliance (qcow2, raw, OVA, VHDX), with signed releases and
browser updates.

### Fixed
- On Windows, the desktop app now shows its window after relaunching from an `.exe` or `.msi`
  self-update instead of staying hidden in the background (#2504).

---

## [1.0.0-rc.2] — 2026-12-20

### Added
- Browser updates and Go back for Docker Compose installs through a host systemd path unit, without
  exposing the Docker socket to the container ([updates.md](docs/updates.md), #2497).

### Changed
- The desktop app puts its navigation sidebar on the left in normal window mode and integrates the
  top bar into a borderless window frame on Windows, Linux and macOS (#2498).

### Fixed
- Server release notes rewrite relative documentation links to absolute tag URLs, and desktop
  releases list their packages and link to the matching server release and `CHANGELOG.md` (#2493,
  #2496).
- The VM image ships with a release-pinned `neopbx.sh` instead of the pre-release commit's pin
  ([vm-image.md](docs/vm-image.md), #2474, #2496).

---

## [1.0.0-rc.1] — 2026-12-18

The first release candidate of NeoPBX 1.0: a phone system you run yourself, a Go server with a web
console, a web caller and apps, on top of NeoPBX's own Asterisk build.

### Added
- Install with Docker Compose, natively as systemd units on Debian 12 and 13 and Ubuntu 22.04 and
  24.04, or as a VM image (qcow2, raw, OVA, VHDX). Each release is signed; the installer checks
  `SHA256SUMS` against the release key ([install.md](docs/install.md)).
- Updates from the console or the command line, with a way back to the version before. A Docker
  install updates to a release with `neopbx-docker.sh update --release X.Y.Z`, which checks the
  release with the key the install holds ([updates.md](docs/updates.md)).
- Extensions, devices with provisioning, trunks and call rules, ring groups, queues, IVRs and the
  call flow designer, office hours, forwarding, transfers, parking, conferences and voicemail.
- Recordings, fax with the desktop fax printer, chat, live chat for websites, the phonebook and
  caller lookup, presence and reports.
- Video meetings through LiveKit, with dial-in by phone in the Docker and the native install
  ([meetings.md](docs/meetings.md)).
- The web caller in the browser, and the desktop app for Windows and Linux (unsigned packages,
  released on their own `desktop-v` tags).
- Sign-in with passwords, passkeys, a second factor, OpenID Connect and LDAP; roles and
  departments; blocked SIP addresses dropped in the firewall with `--sip-firewall`.
- The API with its OpenAPI description, the `neopbx` command line, webhooks and backups.
- The console in English and German, with 24 more languages translated in part.

### Known limits
- An emergency call can wait on a line that rings without an answer before it moves on (#2264).
- Help lines of a site's own country are recorded as help lines, but not yet routed by the site's
  plan (#2477).
- In multi-company mode, an extension moved to another company leaves its voicemail box behind;
  the box stays only if its person stays in the old company ([accounts.md](docs/accounts.md)).

---
[1.0.0-rc.1]: https://github.com/neo-stk/neopbx/releases/tag/v1.0.0-rc.1
[1.0.0-rc.2]: https://github.com/neo-stk/neopbx/releases/tag/v1.0.0-rc.2
[1.0.0]: https://github.com/neo-stk/neopbx/releases/tag/v1.0.0
[1.1.0-rc.1]: https://github.com/neo-stk/neopbx/releases/tag/v1.1.0-rc.1
[1.1.0-rc.2]: https://github.com/neo-stk/neopbx/releases/tag/v1.1.0-rc.2
[1.1.0-rc.3]: https://github.com/neo-stk/neopbx/releases/tag/v1.1.0-rc.3
[1.1.0]: https://github.com/neo-stk/neopbx/releases/tag/v1.1.0
[1.2.0-rc.1]: https://github.com/neo-stk/neopbx/releases/tag/v1.2.0-rc.1
[1.2.0]: https://github.com/neo-stk/neopbx/releases/tag/v1.2.0
