# Chat and SMS

NeoPBX has a chat for the people of the company and for conversations with people outside it. A
message channel interface carries the outside conversations; SMS is its first channel. This page
is for people who work on the server and the console, and the source of the docs page on
neopbx.org.

| Package | What it is |
|---|---|
| `neopbx-server/chat` | Conversations, members, messages, read marks, files, quick replies, contacts, SMS numbers, the outbox, digests, retention ([access.go](../neopbx-server/chat/access.go) decides who reads what) |
| `neopbx-server/chat/channel` | The message channel interface: `Channel`, `Receiver`, `Inbound`, `Outbound`, `Status`, `Identity` |
| `neopbx-server/chat/sms` | The SMS channel over a provider: seven.io and the test provider |
| `neopbx-server/console/routes/chat` | The API, the webhook, the mails (transcript, digest) and the jobs |
| `web-ui/src/lib/chat`, `src/routes/(console)/phone/chat/manage`, `src/routes/(console)/admin/messaging`, `src/routes/(caller)/phone/chat` | The console's Chat page and Messaging settings, the web caller's chat |

## Conversations

| Kind | Who is in it | Who reads it |
|---|---|---|
| `direct` | two accounts, one conversation per pair | its two members |
| `group` | accounts with a role: `owner`, `admin`, `member` | its members |
| `department` | everyone with a membership in the department; made the first time a member lists conversations | the department's members |
| `external` | a contact through a channel: an SMS sender, or a website visitor of the live chat (channel `web`, [live-chat.md](live-chat.md)) | its assignee, the agents it waits for, and supervisors |

Team conversations are private: no permission lets anyone else read them, not even the owner of
the server. People chat with the accounts of the departments in their reach: their own
departments, the ones `presence.view` reaches, and in single-company mode the published ones. In
multi-company mode no conversation joins two companies; a system role belongs to the host and
counts for none. A scoped API token reaches its person's conversations only when its permissions
name `chat.view` or `chat.edit` ([accounts.md](accounts.md#api-tokens)).

A group's owner renames it, adds and removes people, makes members admins and hands the group on
(the old owner becomes an admin). An admin adds people and removes members. Everyone may leave; an
owner leaves only after handing the group on, unless nobody else is in it.

### Messages

- Text up to 4000 characters (1530 on SMS, ten parts), a reply to a message of the same
  conversation, up to ten files, and `@username` mentions. A mention reaches only readers of the
  conversation and notifies them even when they muted it.
- The author changes their own text within the edit window (`chat.edit_minutes`, 60 by default).
  A message a channel already took cannot change.
- The author deletes their own message at any time; on a channel only while it waits to go out,
  because an SMS cannot be called back. The owner and admins of a group delete any message, and
  supervisors any message of an external conversation. A deleted message keeps its place without
  text and files.
- The server writes lines of its own into a conversation ("Ben took the conversation") as a code
  and its values (`system.code`, `system.vars`); the apps translate them as
  `chat.system.<code>`.
- Read marks move only forward (`POST .../read`). The unread count of a conversation counts the
  messages of others after the mark.

### Files

Files are uploaded first (`POST /api/chat/files`) and sent with a message (`file_ids`); an upload
no message takes within a day is deleted. The chat takes PDF, Office and OpenDocument files, plain
text and CSV, PNG, JPEG, GIF and WebP (inventory CHAT-09), each only when its content matches its
name: an HTML page named `.png` is refused, and SVG and HTML are refused always. The largest file
is `chat.max_file_bytes` (25 MB by default, at most 100 MB); the server reads no more of an upload
than that limit, after it checked who sends it.

With `chat.clamd_address` set (`host:port` or a socket path), every upload goes to clamd's
`INSTREAM` first, once clamd answered a `PING` there. Setting the address needs `server.config`
besides `chat.edit`. An address no clamd has, such as a link-local one, does not count. Malware is
refused (`chat_file_infected`, audit `chat.file_refused`) and a file clamd cannot check is refused
too (`chat_scan_failed`). The server tries the check with a short text at its start, every five
minutes, after an upload it could not check and when the settings are saved. While it fails, Admin home
says since when to whoever has `chat.edit`, and why to whoever has `server.config` too. The
`chat.Scanner` interface is the seam for another scanner.

A website visitor of the live chat uploads files through the widget with the same checks for a
stricter list of kinds (`UploadWeb` with `VisitorFiles`: no `.doc`, `.xls`, `.ppt` or `.log`,
[live-chat.md](live-chat.md#files)); such a file belongs to the visitor's session instead of an
account, only a message of that session takes it, and unsent it is deleted after 30 minutes.
File names keep no invalid UTF-8, control characters or format characters (such as the direction
overrides), for every upload.

Files lie in the media folder under `chat/<two characters>/<token>` (mode 0640) and go into every
backup (`chat_files`). They are served only to readers of their conversation, pictures inline and
everything else as a download, with `X-Content-Type-Options: nosniff` and a sandboxing
`Content-Security-Policy`.

## Conversations with people outside

An external conversation belongs to a department and waits for its destination:

| Destination | Who it waits for |
|---|---|
| `extension` | the extension's account, which gets the conversation at once |
| `ring_group` | the accounts of the ring group's members |
| `queue` | one agent of the queue at a time, by the queue's strategy ([Chats in a queue](#chats-in-a-queue)) |

Only agents with `chat.view` in the conversation's department are offered it. The first agent who
answers takes it, or one presses Take (inventory CHAT-04); the others lose it at once. Its
assignee or a supervisor hands it to another agent with `chat.view` there, or back to a
destination, where it waits again (CHAT-05). Marking it dealt with closes it (CHAT-06): it leaves
the open lists, stays readable for its assignee and the supervisors, can be opened again, and the
person's next message starts a new conversation. Closing can mail the transcript to an address in
the language of the request. `chat.close_after_days` closes conversations without a message for
that long (CHAT-20).

Whoever took a conversation holds it while they have `chat.view` or `chat.edit` in its department.
Without either (another role, another department or company, a disabled account) they neither read
nor answer it from then on, also a closed one, and get no message of it. The chat's upkeep lets an open one
wait at its destination again, as soon as somebody's role, membership or account is changed and
otherwise within a minute, with the line that the server sent it back
and an audit entry `chat.conversation_transferred` (`reason: assignee_without_permission`). The
supervisors of the department see it throughout. When nobody can be offered it there, as at the
extension of the agent it leaves, they get a push. Somebody who gets the permission back reads
their closed conversations again.

Supervisors (`chat.edit` in the department) read, take, hand on, close, reopen and delete every
external conversation of the department, and change its quick replies (CHAT-07), SMS numbers and
contacts.

The conversations of an SMS number belong to the department of its destination (the team that
answers them), or to the number's department without one.

Call flows send SMS and team chat posts too ([call-flows.md](call-flows.md)). A flow's SMS goes
out from the number called when it takes SMS, else from the first SMS number of the flow's
department, with the flow's name as its author. Both the flow's department and the SMS number's
handling department must allow the recipient, when the flow queues the text and again when chat
sends it. No person's extension or account stands in for the flow. It goes into the open conversation with the
number, or into a closed one, so it waits in nobody's list; an answer opens a conversation as any
other. STOP, a number turned off and emergency numbers refuse it as they refuse a person's. A
flow's team chat post goes into the conversation of its department and counts as unread like a
person's message.

### Chats in a queue

A conversation that waits for a queue is offered like a call (#523): by the queue's strategy, to
one agent at a time, each offer for the queue's ring time (`ring_seconds`). Ring all, also the
skills-based one, offers it to every agent who may take it at once, whatever their skill level.

- **Who may be offered it.** An agent of the queue whose account is active and extension enabled,
  who is logged in, not on a break, has `chat.view` in the conversation's department and holds fewer open conversations with people
  outside than the queue's **Chats per agent at once** (`chat_limit`, 0 to 100, 3 by default, 0 is
  no limit). Open conversations the agent took and chats offered to them now both count.
- **Calls.** With **Offer chats during calls** off (`chat_during_calls`, the default), an agent on
  a call (also one that rings, or a queue call offered to them) or in the wrap-up of a queue call
  is skipped. While every agent who may otherwise take it is busy, the chat waits, offered to
  nobody, and goes to the first one who is free; it does not run out round the busy ones. A
  ring-all chat leaves a busy agent's list, search and waiting number and pushes them nothing, but
  they still open it by its link, answer it and take it. With it on, calls do not count.
- **The order.** The strategy orders the agents with the same inputs as calls: the agent list for
  hunt and the prioritized hunt by threes, a random start per chat for hunt with a random start,
  the next agent after the one last offered a chat of the queue for round robin, the time since the
  last queue call for longest waiting, and the talk time and the answered calls in the queue since
  the counters were reset for least talk time and fewest answered. The random hunt by threes goes
  in a random order per chat. The skills-based strategies keep the best level that has an agent
  who may take the chat; their escalation by time does not apply to chats. Without the call engine
  every agent counts as free and the counters as zero.
- **Moving on.** An offer the agent neither takes nor declines moves to the next agent after the
  ring time. **Decline** (`POST /api/chat/conversations/{id}/decline`, the agent it is offered to,
  409 `chat_not_offered` for anyone else who reads the chat, audit `chat.conversation_declined`) moves it at once and
  answers only the chat's id, as the agent no longer reads it.
  Once every agent who may take it had it, the next round starts a ring time later. A missed or
  declined chat never logs the agent out or puts them on a break. The chat's upkeep looks at the
  offers every five seconds, so a chat also goes to an agent who logs in, comes off a call or has
  room again within that time.
- **Who sees it.** The agent it is offered to lists it, reads it, takes it (Take, or by answering)
  or declines it; its answer has `offered_to_me` and `can.decline`. The console, the web caller's
  chat and the phone app show **Decline** beside **Take** (the web caller and the app also in
  the conversation's actions) and say "offered to you" in the conversation's line; after Decline the chat leaves the agent's
  list and the open conversation closes. The queue's other agents do not
  see it, but it counts in their waiting number (`GET /api/chat/unread`, `waiting`). Supervisors
  see every chat with `offered_to` and take or hand it on at any time; nobody else learns whom it
  is offered to. With ring all every agent who may take it sees it, and an agent who becomes free
  gets it as a live event and a push. An agent who may no longer be offered the chat (logged out,
  on a break, without `chat.view` there, account or extension disabled) loses it at once, also
  the one it is offered to, and the upkeep offers it to the next agent.
- **The live event and push.** The agent a chat is offered to gets `chat.conversation` and a push
  as for a new chat, also when the chat comes to the queue by a hand-on or is opened again into
  it; the agent who loses the offer gets the conversation as gone.
- **At the same moment.** An offer is written only while the chat still waits unassigned, so a
  Take and the upkeep moving the offer at once leave one owner: the agent who took it, or the next
  agent it is offered to. A Decline that comes after a Take is refused (409 `chat_not_offered`).
- **A restart.** The offer is stored in `chat_conversations.offered_to` and `offered_at`, so after
  a restart the ring time runs on from when it was offered. Who had the chat in the current round
  is kept in memory: after a restart a round starts again.

A chat nobody may be offered at all (no agent logged in, everyone on a break or without room)
waits as before the offers: unassigned and offered to nobody, seen by the chat's supervisors, who
can be mailed about it ([When nobody takes an SMS](#when-nobody-takes-an-sms)); the website
chat shows its offline form while no agent of the queue is logged in and there; an SMS number can
send new conversations elsewhere outside its office hours and answer them with an auto reply
([Office hours](#office-hours)); a queue's own office hours log its agents out, so its chats wait
the same way. The first agent who may take it is offered it. A chat whose queue is deleted loses
its destination and its offer and waits for the supervisors. The chat does not take a place in the
queue's call order. The queue counts its chats beside its calls, in its live view, the live board
and the wallboard: waiting, the longest wait, taken and the share taken within the queue's SLA time
([queues.md](queues.md#chat-numbers)).

### Office hours

An SMS number can follow office hours ([office-hours.md](office-hours.md)), as a DID does (inventory
CHAT-03, #517): **Office hours** (`schedule_id`, a schedule's id, empty for none) and **Outside office
hours goes to** (`closed_destination`, an extension, ring group or queue of the number's
department, or null) and **Auto reply** (`closed_reply`, a text, empty for none). The fields are in
the dialog that adds a number and under Office hours… in the number's menu under Messaging, SMS,
the last two once a schedule is picked; the table names the schedule. On the API they are members
of the SMS number; `neopbx chat sms-number-add` and `sms-number-update` take them as `--schedule`,
`--closed-destination` and `--closed-reply`. Changing them writes `schedule_id`,
`closed_destination_kind`, `closed_destination_id` and `closed_reply` into the audit entry of the
change.

- **When the hours count.** When an SMS starts a conversation: a message from a person with no open
  conversation on the number, also the first message after their last one was closed. If the
  schedule is not open at that moment (closed, a break or a holiday, also by an override or a
  feature code), the new conversation waits for the closed destination instead of the number's
  destination, and belongs to that destination's department. A closed destination that is an
  extension gives its person the conversation at once, as the number's destination does.
- **What stays.** A conversation that waits already is not moved when the hours open or close:
  the person's next message goes into it, in the department where it waits. A conversation an agent
  starts, a hand-on and a reopening keep their destination.
- **Always open.** A number without a schedule, or with a schedule and no closed destination,
  sends every conversation to its destination. A schedule that cannot be read counts as open, and
  the server log says so, and sends no auto reply. An empty `schedule_id` clears the closed
  destination too.
- **Auto reply.** An SMS that comes in while the schedule is not open (by the same check as
  above) gets the auto reply, also when it goes into a conversation that waits already. Each
  person gets one per closed stretch: when our number last sent them one is stored per our
  number and theirs (`chat_sms_auto_replies`), and the next goes out only once the schedule was
  open at some minute since, by its hours, breaks, holidays and the override from when it was
  set. A stretch of more than 31 days counts as having been open. Five messages in one night get
  one reply; the next night's messages get one more, also after a restart. The reply is a message
  of the conversation like a call flow's text: written by the system, with the office hours' name
  as its author, queued for the outbox, counted, logged (`chat.message_sent` with `auto_reply`)
  and charged like any SMS. It is no agent's answer: the conversation keeps waiting, and the
  supervisor notice still counts the wait from the person's message. No reply goes to an
  alphanumeric sender or a short code (fewer than seven digits), to one of our own SMS numbers,
  to a person who opted out of the number (in any department), or to STOP and START themselves;
  the outbox asks `mayText` again before it sends, so a STOP that comes before the reply goes
  out marks it failed. Every rule for texts holds as for a call flow's text: the number on, the
  departments' blocks and country limits, the refused ranges and emergency numbers; a refused
  reply is left out with a log line. Delivery reports never come in as messages, and the
  providers mark no incoming SMS as an auto reply, so the one reply per stretch is what keeps two
  auto replies from talking on. One number sends at most 60 auto replies an hour, however many
  people write (`AutoRepliesPerHour`); the ones over it are left out, with one log line an hour.
- **Checks.** The schedule exists and, in multi-company mode, lies in the number's department; a
  closed destination comes only with a schedule (else 400 `schedule_invalid`), and is an
  extension, ring group or queue of the company (else 400 `chat_destination_invalid`). The auto
  reply is trimmed, comes only with a schedule (else 400 `schedule_invalid`) and is at most 1530
  characters, the length of an SMS conversation's text (else 400 `chat_body_too_long`). An
  empty `schedule_id` clears it too.
- **Deleting.** Office hours an SMS number follows cannot be deleted (`schedule_in_use`, the number
  is listed under the schedule's uses). A closed destination that is deleted lets go of the number:
  the schedule stays, and outside the hours new conversations wait for the number's destination.

### When nobody takes an SMS

An SMS number's **Tell supervisors after (minutes)** (`supervisor_notice_minutes`, 1 to 1440, 0 by
default for none; 400 `chat_settings_invalid` outside) mails the supervisors when a conversation on
the number has waited that long with nobody taking or answering it (inventory CHAT-15, #516). The
setting is in the number's row under Messaging, SMS (Tell supervisors… in its menu, and in the
dialog that adds a number), on the API, and in `neopbx chat sms-number-add` and
`sms-number-update` as `--notice-after`. Changing it writes `supervisor_notice_minutes` into the
audit entry of the change.

- **Waiting.** The conversation waits (state `waiting`, nobody holds it) and has a message of the
  contact that no agent answered: an inbound message after the last message an account sent. The
  wait starts at the first such message, or at the latest hand-on to a destination or reopening
  when that came later, since the conversation then waits for its new destination. Taking it
  (Take, a transfer to a person, or the first answer, which takes it) ends the wait. A message of
  the contact after an agent answered starts a new wait once the conversation waits again.
- **Once per wait.** Each wait is mailed once. The message that started it goes into
  `chat_conversations.supervisor_notice_id` in the transaction that queues the mails, so a second
  sweep, another server or a restart does not mail it again. The chat's upkeep job checks every
  minute and works everything out from the stored messages, so a restart neither loses nor repeats
  a notice. A number that is off sends none, and nothing is marked while the server has no mail
  settings.
- **Who.** For a queue: the queue's supervisors (`queue_supervisors`) who hold `chat.edit` in the
  conversation's department, so they can open it. For a ring group, an extension, no destination,
  or a queue without such a supervisor: everyone with `chat.edit` in the conversation's department,
  the chat's supervisors. Agents of the destination get nothing. Each one is active, has a mail
  address and did not turn the chat's mails off (Chat, Notifications, the same switch as the
  digest).
- **What.** The mail `chat_waiting` (a mail template, [system.md](system.md)) in the supervisor's language
  and time zone names the SMS number it came in on, the sender's number with only its last three
  digits ("...831"), the extension, ring group or queue it waits for, since when and how long, and
  a button to the conversation (`/phone/chat/manage?c=<id>`). It holds no text of a message and no
  file; the supervisor opens the conversation under their own permissions.

## The message channel interface

```go
type Channel interface {
	Name() string                                     // "sms"
	Ready(ctx context.Context) bool                   // set up and able to send
	Send(ctx context.Context, m Outbound) (string, error)
}

type Receiver interface {                          // package chat is the receiver
	Receive(ctx context.Context, m Inbound) error
	Status(ctx context.Context, s Status) error
}
```

An adapter sends `Outbound` (from the server's own address to an `Identity`), hands every message
that comes in to the receiver as `Inbound` (to the server's address, from an `Identity`), and every
change of a sent message as `Status` (`sent`, `delivered`, `failed`) by the provider's id. An error
wrapped with `channel.Permanent` is not tried again. The chat keeps the conversations, contacts,
assignment and opt-outs; an adapter knows none of that.

The outbox sends queued messages at once and every 30 seconds, up to five tries per message, then
marks it failed with the provider's word. A message that has to wait holds the later ones of its
conversation, so they arrive in order.

Nobody gets a text twice. The outbox reads each message again right before it hands it over and
stores that it does (`delivery` is `sending` in the table, the API says `queued`). From then on the
message can no longer be changed, and by its author no longer deleted. When it is not known whether
it went out, the message fails with `delivery_error` `outcome_unknown` and is not sent again: the
provider gave no answer in time or an unclear one (`channel.Unknown`), or the server stopped before
the answer came. The chat then says "Not known whether it went out". An answer that the database does
not take is stored in the next pass. As it stops, the server waits up to five seconds for the answer
to the message on its way.

An incoming message whose provider id the number already received (a webhook the provider sent again
because it got no answer in time) is skipped.

A new channel (WhatsApp, Facebook Messenger and RCS are deferred by the owner) adds a package that
implements `Channel`, registers it in `console/routes/chat` next to SMS, and calls
`Receive`/`Status` from its own webhook route.

## SMS

### The provider: seven.io

seven.io (formerly sms77, Kiel) is a German SMS provider with a documented REST API and webhooks
for incoming messages and delivery reports, signed with HMAC-SHA256. sipgate's API sends SMS but
has no webhook for SMS that come in to a number, so it cannot carry conversations. The adapter was
written from seven's public documentation (docs.seven.io, December 2026) without an account; the
owner tests it with an account later.

| | |
|---|---|
| Sending | `POST https://gateway.seven.io/api/sms` with `X-Api-Key`, the form fields `to`, `text`, `from`; `success` `"100"` is accepted, every other code a refusal (refused numbers, unsubscribed recipients, bad keys and `402`, the same text to the same number within three minutes, are permanent). `600`, an HTTP 5xx other than 503, an unreadable answer and none after the request was sent leave open whether the text went out |
| Incoming | webhook `sms_mo`: `data.sender`, `data.system` (the number it was sent to), `data.text`, `data.id` |
| Delivery | webhook `dlr`: `data.msg_id`, `data.status` (`DELIVERED`; `NOTDELIVERED`, `EXPIRED`, `REJECTED`, `FAILED`; the rest leaves it at sent) |
| Signature | `X-Signature` is the hex HMAC-SHA256 with the signing key of `X-Timestamp`, `X-Nonce`, the method, the full address and the hex MD5 of the body, one per line; at most 30 seconds old, each nonce once (`chat_webhook_nonces`) |

Setting it up: an admin chooses seven under Chat settings, SMS, enters the API key and the signing
key from seven's developer settings, and gives seven the webhook address the page shows, for the
events `sms_mo` and `dlr`. The address holds a random token; Make a new webhook address replaces
it. Only those who may change the provider see the address. It works only when the console's address is reachable from the internet
(`server.public_url`); the signature covers that address.

The keys are sealed in `server_config` (`sms.seven.api_key`, `sms.seven.signing_key`) and never
answered. The provider is the server's: changing it needs `chat.edit` from a system role and, from
a browser, a step-up.

### The test provider

`test` sends nothing, keeps what it took, refuses `+4930231259999` for good, and takes unsigned
webhooks:

```json
{"event": "inbound", "from": "+493023125821", "to": "+493023125005", "text": "Hello"}
{"event": "status", "id": "test-1", "state": "delivered"}
```

It can be chosen only on a database of the test stack (the marker of `cmd/devseed`), so the browser
tests and screenshots have SMS without a provider.

### Numbers, formats and opt-outs

- An SMS number is a DID that takes SMS (`/api/chat/sms/numbers`), with a destination, an on
  switch and the minutes before a waiting conversation is mailed to the supervisors
  ([When nobody takes an SMS](#when-nobody-takes-an-sms)); one per DID. An SMS to a number without one is dropped with a log line.
- Numbers are E.164. A sender a provider writes as `4930…` or `004930…` becomes `+4930…`; an
  alphanumeric sender stays as it is and cannot get an answer (`chat_contact_not_reachable`). A
  number a person types to start a conversation is read with the server's number plan and area
  code. Chat reads decimal digits from other scripts and ignores spaces, invisible formatting
  and phone number separators. It checks for emergency numbers before adding the area code.
  Call the emergency number instead. New texts and replies follow the sender's extension
  barring, the conversation's department and server blocks and country limits, and the refused
  ranges. The outbox checks the destination again before handing a text to the provider,
  including on retries.
- A message that is only STOP, STOPP, ABMELDEN, ABBESTELLEN, ENDE, UNSUBSCRIBE, CANCEL, END or QUIT
  opts the person out of texts from the number they sent it to, until they send START, ANMELDEN,
  UNSTOP or SUBSCRIBE to it, or a supervisor lifts it under Contacts. Both write a line into the
  conversation and an audit entry. The opt-out belongs to our number and the person's number
  (`chat_sms_opt_outs`), not to a department's contact: it holds in every department the person's
  conversations land in, also after the number's destination changes or outside its office hours
  at a closed destination in another department, and it stays when the SMS number or a
  conversation is deleted. Another of our numbers may still text the person. Every text asks the
  same check (`mayText` in `chat/external.go`) before it goes out: an agent's answer and a new
  conversation (`chat_contact_opted_out`), a call flow's text, and the outbox, which marks a text
  queued before the STOP failed. A conversation shows the opt-out of its own number in its header;
  the contacts list shows a contact as opted out from one of the numbers it has conversations on,
  and lifting or setting it there applies to all of them. A contact with no SMS conversation left
  (retention removed them) counts with every SMS number of its department, as migration 0096 keeps
  its earlier opt-out; in a department without an SMS number, setting it is refused (409
  `chat_contact_no_number`).
- The channels carry text only; files stay in team chat. A website visitor's message can bring
  files in ([live-chat.md](live-chat.md#files)); answers to a visitor are text.

## Live events and notifications

The chat uses the console's events socket (`/ws/console-events`, [live-events.md](live-events.md))
with five message types. Conversation events go only to the conversation's readers; `chat.online`
goes only to accounts that may see the person in `GET /api/chat/people` or share a direct or group
conversation:

| Type | `chat` holds |
|---|---|
| `chat.message` | `conversation_id`, `message_id` and the whole `message` (new, changed or deleted) |
| `chat.conversation` | `conversation_id`: the page loads it as the reader sees it; `gone: true` for a reader who lost it |
| `chat.read` | `conversation_id`, `account_id`, `last_read_id` |
| `chat.typing` | `conversation_id`, `account_id`, `name`; at most every three seconds per person, not to the typist |
| `chat.online` | `account_id`, `online` (`true` when the first active socket opens, `false` when the last closes) |

The audience is a list of accounts (`live.Audience.Accounts`); for external conversations
supervisors get them by `chat.edit` in the department too.

- **In the app**: a message for a conversation that is not in front of the reader gives a toast
  with Open, a short sound and, while the tab is hidden, the browser's notification (each the
  browser's own choice, CHAT-21).
- **Web Push**: readers without an open tab get a push `{"type":"chat","conversation_id":"…"}`
  through the web caller's push service ([web-push.md](web-push.md)); it names no sender and no
  text, and a click opens `/phone/chat?c=<id>`. Muted conversations push only mentions.
- **Mail digest**: with `chat.digest_minutes` set, everyone with a mail address gets one mail per
  run (every five minutes) with the conversations that have messages older than that they have
  not read, without the texts, once per message. People turn it off for themselves
  (`PATCH /api/chat/preferences`, Chat, Notifications).

## The API

| Route | Permission | What it does |
|---|---|---|
| `GET /api/chat/conversations` | signed in | the readable conversations, newest first; `show` = team, external, waiting, mine, closed |
| `POST /api/chat/conversations` | signed in | start a direct conversation, a group, or an SMS conversation |
| `GET`, `PATCH`, `DELETE /api/chat/conversations/{id}` | signed in | read, rename and mute, delete |
| `GET`, `POST /api/chat/conversations/{id}/members`, `PATCH`, `DELETE …/members/{account_id}` | signed in | members, roles, leave |
| `GET`, `POST /api/chat/conversations/{id}/messages` | signed in | a page of messages (offset back from the newest, `before_id` for older pages, or `after_id`), send (non-empty `client_id` deduplicated per conversation and author) |
| `POST …/read`, `…/typing`, `…/take`, `…/decline`, `…/transfer`, `…/close`, `…/reopen` | signed in | read mark, typing, the external workflow |
| `GET …/export` | signed in | the transcript as text or JSON |
| `PATCH`, `DELETE /api/chat/messages/{id}` | signed in | edit, delete |
| `POST /api/chat/files`, `GET /api/chat/files/{id}` | signed in | upload, download |
| `GET /api/chat/search`, `/people`, `/unread`, `GET`/`PATCH /preferences` | signed in | search, people, unread counts, own settings |
| `GET /api/chat/quick-replies` | signed in | the quick replies of the departments with chat.view |
| `POST`, `PATCH`, `DELETE /api/chat/quick-replies…` | chat.edit | change quick replies |
| `GET /api/chat/contacts`, `PATCH /api/chat/contacts/{id}` | chat.edit | contacts and opt-outs |
| `GET`, `PATCH /api/chat/settings`, `GET`, `PATCH /api/chat/sms` | chat.edit (writes from a system role, step-up from a browser) | the chat's settings, the SMS provider |
| `GET /api/chat/sms/numbers`, `POST`, `PATCH`, `DELETE …` | signed in to read, chat.edit to change | SMS numbers, with their destination, on switch, supervisor notice, office hours and auto reply |
| `POST /api/chat/sms/webhook/{token}` | none: the token and the provider's signature | incoming SMS and delivery reports |

The webhook is a `kit.MachineCall`: a write without cookies passes the CSRF gate, because a
provider sends no cookies and proves itself with the token and the signature; a request with
cookies still needs the CSRF token. Every change writes an audit entry (`chat.*`, the actions are
listed in openapi.json). The command line has the group `chat` (`neopbx chat list`, `send`,
`take`, `decline`, `sms-numbers`, `sms-set --api-key-stdin`, …).

A new conversation with a person outside and each message from one are also the webhook events
`chat.conversation_started` and `chat.message_received`, without the text or files
([webhooks.md](webhooks.md)); team chat sends none.

## Settings

| Key | Default | What it does |
|---|---|---|
| `chat.retention_days` | 0 | delete messages (and their files) older than this; 0 keeps them. While the archive is on, not before it wrote them (Archive, below) |
| `chat.close_after_days` | 0 | close external conversations without a message for this long |
| `chat.edit_minutes` | 60 | how long authors may change a message |
| `chat.max_file_bytes` | 26214400 | the largest file |
| `chat.digest_minutes` | 0 | mail unread messages after this long; 0 sends no digests |
| `chat.clamd_address` | empty | check uploads with clamd |
| `chat.visitor_retention_days` | 30 | delete a website visitor of the live chat (1 to 3650 days after they were last seen), with the chat with them ([live-chat.md](live-chat.md)) |
| `chat.archive_target_id` | empty | the backup target the chat is archived to every day; empty archives nothing (below) |
| `chat.archive_team_chats` | 0 | archive the chats of colleagues with each other too |
| `sms.provider`, `sms.seven.api_key`, `sms.seven.signing_key`, `sms.webhook_token` | | the SMS provider |

## Archive

Chat settings, Archive chats to, picks one of the backup targets (a folder, SFTP or S3,
[backup.md](backup.md)); Off is the default. Changing it, and the box for team chats, needs
`chat.edit` and `backup.view`, both from a system role, and a step-up from a browser: the archive
sends conversations off the server, and `backup.view` is what shows the targets. Only existing
targets can be picked; targets are made and changed under Backups. Each change writes
`chat.archive_changed` with the old and the new value (`previous_target_id`, `target_id`,
`previous_team_chats`, `team_chats`) and whether the archive is encrypted (`encrypted`). Only a
backup target that is on can be picked (`chat_archive_target_off` otherwise). The command line:
`neopbx chat settings-set --archive-target 3`, `--archive-team-chats`; without a passphrase on the backup schedule the files are written
unencrypted, which the command line does not ask about first. The target the archive writes to
cannot be deleted under Backups (409 `backup_target_used_by_chat_archive`) until the archive moves
to another target or is turned off.

**What goes.** Conversations with people outside (SMS, website visitors, every other channel)
always; the chats of colleagues with each other (direct, group, department) only with
`chat.archive_team_chats`, off by default. While it is on, every team conversation says so in its
line (web console and phone app: "Archived to a backup target"), so nobody's chats are archived
without them seeing it. A conversation that is open when the box is ticked shows the line after it
is loaded again.

**From when.** The archive starts with the day it is switched on: that day's conversations with
people outside go, nothing from before. Team chats go from the moment their box is ticked
(`chat.archive_team_since`), or the archive is switched on with the box ticked: their messages from
earlier that day stay out. Switched off and on again, the archive starts again with that day, and
the days it was off are not written; the box off and on again starts the team chats again at that
moment, also for days not written yet. Another target keeps the mark: it gets the days after it.
For history from before, export the conversations by hand (Export as JSON in a conversation's
menu, or `GET /api/chat/conversations/{id}/export?format=json`).

**When.** A job looks a minute after the start and then every hour. It writes each day after the
last one written up to yesterday (days in the server's time zone), from five past midnight on, so
yesterday goes out within the first hour after midnight. Days missed while the server was off or
the target down or failing are caught up, oldest first, at most 30 days per run; the next run goes
on. A day without messages writes no file. A day is written once: a message edited or deleted
after its day was written stays on the target as it was. Changing the server's time zone moves
where a day begins, so the day of the change can hold a few hours twice or miss a few hours.

**What a day's file holds.** `chat-archive/<server id>/chat-YYYY-MM-DD.tar.gz` on the target, next
to the backups; the server id (`bridges.server_id`) keeps servers that share a target apart. A
gzip-compressed tar with:

- `transcripts.json`: the day, the time zone and, per conversation, the conversation and the day's
  messages in the JSON of the transcript export (`GET …/export?format=json`): author, text,
  reply, mentions, system lines, delivery state, times. A direct conversation is titled with both
  names; nothing of one reader (read marks, unread counts, mutes) is in it. Deleted messages are
  there as deleted, without their text. A conversation deleted while the file is made is left out.
- `files/<file id>/<name>`: the files and pictures of those messages, as people sent them; the
  transcript names them under `attachments` with the same id.

A complete file of the day on the target already (a standby that took over from a backup whose
mark was behind, for example) is not overwritten: the day goes in as `chat-YYYY-MM-DD-2.tar.gz`,
and Chat settings names that file under the status line.

**Encryption.** As the target's backups: when the backup schedule has a passphrase, the file is
encrypted with it, with age and scrypt like a backup's payload, and named `….tar.gz.age`
(`age -d chat-2026-12-16.tar.gz.age | tar -xz`). Each day is encrypted with the passphrase of the
run that wrote it, so after a change of the passphrase older days need the one they were written
with. Without a passphrase the files are written unencrypted: Chat settings says so under the
select before saving, and the status line says "not encrypted". An archive saved, or once written,
while the schedule had a passphrase does not go unencrypted by itself: when the passphrase is
removed, the run stops with "the backup schedule has no passphrase any more; give it one again, or
choose Archive without encryption from now on in Chat settings" and writes nothing. Chat settings
then says that the archive stopped and offers the box Archive without encryption from now on.
Saving with the box ticked (`archive_without_encryption: true` in the API,
`--archive-without-encryption` on the command line, both with `backup.view`) writes the next days
plain and `chat.archive_changed` with `previous_encrypted: true` and `encrypted: false`; a save
without it, also of other settings, leaves the archive encrypted and stopped. The answer's
`archive.stays_encrypted` says that the archive holds on to encryption. Switching the archive off
and on again starts it as the schedule is, plain without a passphrase, with a new start (From
when, above). A sealed passphrase that no longer opens (a database restored without its server
secret) stops the archive with an error too.

**The mark.** `chat.archive_through` is the last day written; `chat.archive_last_run_at` and
`chat.archive_last_error` the last run. Chat settings shows "Archived up to 16 December 2026" or
that the last run failed. The error itself can name the target's path, host or bucket, so only
`backup.view` from a system role reads it; everyone else who opens Chat settings reads "The last
archive run failed." A failed day leaves the mark where it was and is written again on the next run.

**Behind.** Admin home lists "The chat archive is N days behind" under Needs attention once a day
that is due is not written: a run failed while yesterday or an older day was due, or yesterday is
still not written two hours after its time (02:05 in the server's time zone; the job runs every
hour), or two days or more are not written. N counts the days after the mark up to yesterday. The
line under it says "Archived up to <date>." and, after a failed run, that it failed; the error
itself only for `backup.view` from a system role, as on Chat settings. Everyone who opens Chat
settings (`chat.edit` in any department) sees the entry, and it links there. It goes as soon as
the archive caught up.

**Retention waits.** While the archive is on, chat retention (`chat.retention_days`) does not
delete a message the archive takes and has not written yet: a message from the start of the day
after the mark on (in the server's time zone) in a conversation with someone outside, or in a
team chat while `chat.archive_team_chats` is on and the message is from
`chat.archive_team_since` on. It stays, with its files, until the archive wrote its day and the
next retention run deletes it. Everything else goes on time: team chats while their box is off,
team messages from before the box was ticked, and messages from before the archive's start (the
mark is set to the day before the start, so they are never written). The live chat's visitor
retention waits the same way: a website visitor whose conversation has messages from the day
after the mark on stays, with the conversation, until the archive wrote them, also when the
widget is gone. Conversations and messages deleted by hand go at once.

**Switching it off.** Off releases what retention held back: the next run deletes it on time, and
the archive never writes it. Chat settings asks first when `archive.not_archived_days` is more than
0: "N days of chats were not archived yet. Retention may delete them once the archive is off."
`not_archived_days` counts the days after the mark up to yesterday that hold messages the
archive takes (days without such messages and today are not counted); the audit entry
`chat.archive_changed` keeps the number. Switching the archive or its team chats off, or moving the archive to
another target, takes a signed-in person after a step-up: an API token gets 403 `retention_token`.

**A target without its files.** While the target does not hold the last file written to it, as with its drive
away or after it was pointed at another place, no day is written there and none counts as archived, so
retention keeps the chats. Admin home says so
([recording.md](recording.md#retention-archive-encryption-backups)). An archive from
before the server kept the name of that file learns it from the target within an hour of the update, while
the target answers and holds a file; until then the server cannot tell.

**Deleting.** A conversation or message deleted by hand, and what retention deletes, is deleted on
the server at once. What is already on the target stays: the archive is the owner's to clean up on
the target, as the backups are.

## Tests

```sh
cd neopbx-server
go test ./chat/... ./webpush/ ./console/livepush/ ./console/routes/chat/ ./console/housekeeping/
go test ./queues/ -run 'TestChat'
go test ./console/ -run 'TestChat|TestAnSMS|TestLiveChatVisitors'
cd ../web-ui && npx vitest run tests/unit/chat tests/unit/caller/chat-decline.test.ts
cd ../apps/mobile && flutter test test/features/chat/
npx playwright test e2e/chat --project chromium    # against a seeded stack (docs/test-stack.md)
```

`chat/chat_test.go` covers privacy of team conversations and companies, group roles, the
department conversation, edits and deletes, notifications and mutes, live events and their
audience, the external workflow (ring group, take, transfer, close, reopen, gone), opt-outs, the
outbox's retries, search, transcripts, digests and closing idle conversations; `offers_test.go`
the chats of a queue: the strategy picks the agent (`TestAQueueOffersAChatByItsStrategy`), the
chat limit and 0 for none (`TestAQueueOffersNoChatOverTheAgentsLimit`), breaks and logouts
(`TestAQueueSkipsAgentsOnABreakOrLoggedOut`), calls and wrap-up, the wait while everyone is busy
and the setting that offers during calls (`TestAQueueOffersNoChatsDuringCallsUnlessItSaysSo`),
the ring time and Decline (`TestAnOfferMovesOnAfterTheRingTimeOrADecline`), the push to the
agent offered a chat opened again into the queue (`TestAChatReopenedIntoAQueuePushesTheOfferedAgent`),
a busy agent opening a ring-all chat by its id (`TestABusyAgentOpensARingAllChatByItsID`), a take
and the upkeep at the same moment (`TestATakeAndTheSweepLeaveExactlyOneOwner`),
who sees the chat,
the waiting number and a supervisor's take (`TestOnlyTheOfferedAgentSeesTheChatAndASupervisorTakesIt`),
a restart (`TestARestartResumesTheOffersFromTheStore`) and a chat nobody may take
(`TestAChatNobodyMayTakeWaitsAsBefore`); `queues/chat_test.go` the agents' states from the call
engine and the strategies' order (`TestChatAgentStatesFollowTheCalls`,
`TestChatOrderFollowsTheStrategy`); `notice_test.go`
the supervisor notice: it goes out after the minutes and not before
(`TestASupervisorNoticeGoesOutOnceAfterTheMinutes`, also once per wait and again after an answer),
not with the setting at 0 or without mail (`TestNoSupervisorNoticeWithTheSettingOff`), not when
someone takes or answers first (`TestNoSupervisorNoticeWhenSomeoneTakesOrAnswersFirst`), across a
restart (`TestTheSupervisorNoticeSurvivesARestart`), to the right people
(`TestTheSupervisorNoticeGoesToTheSupervisorsOfTheDestination`) and with its bounds
(`TestTheSupervisorNoticeBoundsAreChecked`); `console/routes/chat/notice_test.go` the mail itself
(`TestTheSupervisorNoticeMailCarriesNoTextAndAMaskedNumber`); `hours_test.go` the office hours: a
new conversation goes to the destination in the hours and to the closed destination outside them,
or to the destination without one (`TestAnSMSFollowsTheNumbersOfficeHours`), a closed extension
takes it at once (`TestAnSMSOutsideTheHoursGoesToAClosedExtensionAtOnce`), no schedule is always
open (`TestAnSMSNumberWithoutOfficeHoursIsAlwaysOpen`), holidays and overrides count
(`TestAnSMSFollowsHolidaysAndOverridesOfTheHours`), a waiting conversation is not moved
(`TestAWaitingSMSIsNotMovedWhenTheHoursChange`), a deleted closed destination lets go
(`TestADeletedClosedDestinationIsReleased`), the schedule cannot be deleted while the number follows
it (`TestOfficeHoursAnSMSNumberFollowsCannotBeDeleted`) and bad hours are refused
(`TestAnSMSNumbersOfficeHoursAreChecked`); `autoreply_test.go` the auto reply: one outside the
hours through the outbox and none inside them (`TestAnSMSOutsideTheHoursGetsTheAutoReply`), one
per closed stretch and one more after open hours (`TestOneAutoReplyPerClosedStretch`), across a
restart (`TestTheAutoReplyMarkSurvivesARestart`), none without a text or a schedule
(`TestNoAutoReplyWithoutTextOrSchedule`), none to a name, a short code or our own number
(`TestNoAutoReplyToAShortCodeOrANameOrOurNumber`), none to an opt-out from another department or
to STOP and START (`TestNoAutoReplyToAnOptOutOrTheKeywords`), none to a delivery report
(`TestADeliveryReportGetsNoAutoReply`), a STOP before the outbox sends it fails it
(`TestTheAutoReplyAsksMayTextInTheOutbox`), the supervisor notice still goes out
(`TestTheAutoReplyDoesNotEndTheNoticesWait`), a number sends at most 60 an hour
(`TestAnSMSNumbersAutoRepliesAreCappedPerHour`) and the text is checked
(`TestTheAutoReplyIsChecked`); `schedules/schedules_test.go` finds the open minute between two
moments (`TestOpenBetweenFindsAnOpenMinute`); `optout_test.go` the opt-out of a number: it holds at a
closed destination in another department (`TestAStopHoldsAtTheClosedDestinationInAnotherDepartment`)
and after the number's destination moves, also for a new conversation
(`TestAStopHoldsAfterTheNumbersDestinationMoves`), START ends it in every department
(`TestStartEndsTheOptOutInEveryDepartment`), another number still texts the person
(`TestAStopToOneNumberLeavesAnotherNumberAlone`), and the outbox and call flows ask the same check
(`TestEverySendPathAsksMayText`), and a contact without a conversation holds for its department's
numbers or is refused without one (`TestAnOptOutWithoutAConversationHoldsForTheDepartmentsNumbers`);
`archive_test.go` the archive:
yesterday's conversations with people outside go, team chats and today's messages do not
(`TestTheArchiveWritesYesterdaysConversationsWithPeopleOutside`), team chats and their files only
with their switch (`TestTeamChatsAndTheirFilesGoOnlyWithTheirSwitch`), nothing from before the
switch-on (`TestSwitchingTheArchiveOnSendsNothingFromBefore`), no catch-up of days it was off
(`TestDaysWhileTheArchiveWasOffAreNotCaughtUp`), team messages only from their switch
(`TestTeamMessagesFromBeforeTheSwitchStayOut`), missed days caught up oldest first and a failed day
written on the next run (`TestMissedDaysAreCaughtUpOldestFirstAndAFailedDayIsTriedAgain`), at most
30 days a run (`TestARunWritesAtMostThirtyDays`), from five past midnight
(`TestYesterdayIsWrittenFromFivePastMidnight`), a second name instead of an overwrite
(`TestADayOnTheTargetAlreadyGetsASecondNameAndOtherServersAreLeftAlone`), a conversation deleted
meanwhile left out (`TestAConversationDeletedWhileTheDayIsWrittenStaysOut`), nothing with the
archive off (`TestNothingIsArchivedWithTheArchiveOff`), the encryption
(`TestTheArchiveIsEncryptedWithTheBackupPassphrase`) and nothing unencrypted after the passphrase
is removed until it is saved again (`TestARemovedPassphraseStopsTheArchiveUntilItIsSavedAgain`);
`retention_test.go` retention that waits for the archive and lets go of team chats while their box
is off, of messages from before the start and of everything with the archive off, with the count of
days not archived (`TestRetentionWaitsForTheArchive`), and when the archive counts as behind
(`TestTheArchiveIsLateAfterOneFailedDay`); `console/housekeeping` a rule's condition that keeps rows
(`TestUnlessKeepsRowsPastTheirTime`); `console/chat_archive_behind_test.go` the Needs attention
entry: not while current, after one failed day with the days behind, the error only with
backup.view, gone after the catch-up, and turning the archive off through the API
(`TestChatArchiveBehindIsOnAdminHome`); `console/livechat_inbox_test.go` website visitors kept
until the archive wrote their chat (`TestLiveChatVisitorsWaitForTheChatArchive`);
`backup/service_test.go` a schedule passphrase that does not open is an error
(`TestASchedulePassphraseThatDoesNotOpenIsAnError`); `console/chat_routes_test.go` (archive,
archive-run) the permission: backup.view besides chat.edit, only a backup target that is on, the
audit entries, the wired archive that stops on a passphrase that does not open and the error only
for backup.view, and that only Archive without encryption from now on takes it plain;
`web-ui/tests/unit/chat/archive.svelte.test.ts` the settings page (the confirm when turning it off,
the box after a lost passphrase) and the line in team conversations;
`web-ui/tests/unit/home/home.test.ts` the Needs attention entry's text; `console/store/migration_0096_test.go` carries the earlier opt-outs over, also of a contact with no
conversation left (`TestMigration0096KeepsEveryOptOutPerNumber`); `files_test.go` the
file types, uploads, the scanner and clamd's protocol; `sms/sms_test.go` seven's sending, its
signed webhooks and the test provider. `web-ui/tests/unit/caller/chat-decline.test.ts` and the
`#523` tests in `apps/mobile/test/features/chat/chat_screen_test.dart` cover Decline in the web
caller and the phone app: shown only with `can.decline`, it calls the route and the chat leaves
the list. The browser tests let two browsers chat through the real
server, take an SMS that comes in through the webhook, and save the chat settings.

## Not built here

WhatsApp, Facebook Messenger and RCS (deferred by the owner), chats in a queue's live numbers, the
wallboard and the reports (#523), adding an unknown contact to the phonebook from the chat (CHAT-08; a
supervisor names contacts under Contacts), MMS, and chat reports. Each has an issue.
