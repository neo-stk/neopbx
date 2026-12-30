# Live chat on websites

A live chat widget puts a chat button on a company's website. Visitors chat with the agents of an
extension, a ring group or a queue, leave a message when nobody is there, and can call the same
team from the browser. This page is for people who work on the server and the console, and the
source of the docs page on neopbx.org.

| Package | What it is |
|---|---|
| `neopbx-server/widget` | Widgets, visitor sessions, messages, limits, the challenge, call grants, the scripts (`assets/`) |
| `neopbx-server/console/routes/livechat` | The console's routes, the public routes the script talks to, the mails |
| `neopbx-server/console/sipws` (`guest.go`) | The guest socket a visitor's call runs over |
| `neopbx-server/engine` (`guest.go`) | Guest calls in the call engine |
| `neopbx-server/asterisk/astconf` (`guests.go`) | The guest endpoints and their dialplan context |
| `web-ui/src/routes/(console)/live-chat`, `src/lib/livechat` | The console's Live chat page |

## Widgets

A widget belongs to a department. Several widgets per server and per department are fine: each has
its own sites, look, texts, hours and destinations (a shop and a support site, a department per
country). What one holds:

| Member | Meaning |
|---|---|
| `allowed_origins` | The sites the widget answers, up to 20, as origins (`https://www.example.com`, a port if not 443). https only; http only for `localhost`, `127.0.0.1` and `[::1]`. No wildcards: each site is listed. |
| `destination` | Where chats go: `{kind, id}` of an extension, a ring group or a queue of the department. None: the widget shows only the form for a message. |
| `call_enabled`, `call_destination` | The call button and the one destination its calls reach. Deleting that destination turns the calls off. |
| `offer_call_after_seconds` | Offer a call after: how many seconds a visitor's chat waits for an agent before the widget offers a call instead, 30 to 1800, or 0 (the default) for no offer. Needs `call_enabled`; a value other than 0 without it is refused (400 `widget_limits_invalid`). Turning the calls off without naming it sets it back to 0, and so does deleting the call destination ([The offer of a call](#the-offer-of-a-call)). |
| `schedule_id` | Office hours ([office-hours.md](office-hours.md)). Outside them the widget shows the form for a message and offers no call. Empty is always open. Office hours a widget follows cannot be deleted. |
| `language` | A fixed language, or empty for the visitor's browser language. |
| `look` | Colour, side of the page (`end` or `start`, mirrored on right-to-left pages), `bubble` or `bar`, theme `auto`, `light` or `dark`, on phones or not, the font, how the chat opens, and what visitors see of the agent who answers: the first name (`first`, what new widgets show), the full name (`real`) or one name for everyone (`default` with `agent_name`), and their picture (inventory CHAT-12, CHAT-14, [The look](#the-look)). |
| `icon_version` | Names the widget's own icon, null while the button shows the speech bubble. `PUT` and `DELETE /api/live-chat/widgets/{id}/icon` set it. |
| `texts` | Title, greetings while agents are there and when nobody is, and a privacy notice, per language. Empty fields take the widget's own texts in the visitor's language (CHAT-13). |
| `prechat` | Name, mail address and phone number before a chat: each `off`, `optional` or `required`. |
| `offline_form`, `offline_mail_to` | The form for a message when nobody is there; its messages go into the chat and, with an address, by mail. |
| `ratings_enabled`, `transcript_enabled` | Ask for a rating at the end; let the visitor have the chat mailed once, after an agent answered. |
| `challenge` | `proof_of_work` (default) or `off`; see below. |
| `limits` | New chats per address and hour (1 to 120), messages per chat and minute (1 to 60), calls per address and hour (1 to 30), calls at once (1 to 50), the longest call (60 to 14400 seconds), chats nobody answered yet that the widget holds at once (`waiting_chats`, 1 to 500, 20 by default), the minutes until such a chat ends (`answer_minutes`, 1 to 1440, 30 by default), new chats per address and day (`chats_per_day`, 1 to 1000, 10 by default) and new chats of the widget per day from all addresses (`widget_chats_per_day`, 1 to 10000, 500 by default); see [A flood of chats](#a-flood-of-chats). A change that leaves out `waiting_chats`, `answer_minutes` or the two daily limits keeps their defaults, and widgets saved before the daily limits have them too. |
| `visitor_files_mb_per_day` | Files from visitors per day: how many MB of files all the widget's visitors may upload in 24 hours together, 0 to 10000, 200 by default; 0 takes no files ([Files](#files)). |

`public_key` names the widget on the website. Giving it a new key (`POST .../key`) stops the old
embed code at once.

### Permissions

`chat.edit` in the widget's department lists, adds, changes and deletes widgets, shows the embed
code, blocks a visitor's address for that department's widgets (one visitor, or every visitor waiting
on a full widget), and lists or lifts those department blocks. `chat.view` there lets an agent see the widget's visitors and end a visitor's chat. A widget
or block the permission does not reach answers 404, and in multi-company mode nothing crosses
companies. Blocking and lifting a block need a step-up for browser sessions; API tokens with
`chat.edit` do not need one. Every change writes an audit entry (`live_chat.widget_created`,
`live_chat.widget_updated`, `live_chat.widget_deleted`, `live_chat.widget_key_changed`,
`live_chat.visitor_ended`, `live_chat.visitor_blocked`, `live_chat.waiting_blocked`,
`live_chat.block_removed`).

A visitor's first message and each later one are the webhook events `chat.conversation_started`
and `chat.message_received`, without the text, files or who the visitor said they are
([webhooks.md](webhooks.md)).

## The look

- **Icon.** A picture of one's own on the button in place of the speech bubble: a JPEG, PNG, WebP or
  GIF, never an SVG. The server decodes it, cuts the middle square and keeps its own copy of 96 pixels
  (`chat_widget_icons`), so nothing of the file reaches a website as it was. The widget asks for it at
  `GET w/{key}/icon?v=<version>`; when it does not load, the speech bubble shows.
- **Font.** The visitor's system font, the font the website has already (what its `body` uses; the
  widget loads nothing for it), a serif from the visitor's system, or IBM Plex Sans from this server
  (`font.css` and `font/{part}`, loaded only by a widget that has it). No website asks a third party
  for a font because of the widget. A shadow root cannot bring a font along, so the page gets the
  stylesheet, which names the font `NeoPBXWidget` and nothing else. A page whose
  Content-Security-Policy allows no styles or fonts from the server keeps the system font.
- **Opening.** At once, fading in or sliding up. A visitor whose system asks for less motion sees it
  at once.
- **The agent's picture.** Beside the name over an answer: of agents who agreed (`agreed`, what new
  widgets do), of every agent (`all`), or none (`off`). An agent agrees under Your account
  (`picture_on_websites` of `PATCH /api/me`); nobody has until they say so, and an admin signed in as
  somebody cannot say it for them. Taking it back counts at once: the picture is served no more.
  A widget that is open keeps the picture it has loaded until that agent writes again, which takes it off the
  earlier answers too. With one name for everyone the widget shows no picture. A message
  names the picture (`picture`), and `POST w/{key}/picture` with the session's token answers it only
  when an agent of that very chat has it and the widget may show it now, so nobody reads a company's
  pictures through its widget. The widget shows it as a `blob:` image; a page whose policy forbids
  those shows the name alone.

The sheet shows the widget beside these settings. It is drawn by the script the websites load
(`web-ui/src/lib/livechat/preview.ts`), with a sample chat and without any request of a visitor's.

## The script

The website embeds one tag, which the Embed code dialog shows with a copy button:

```html
<script src="https://pbx.example.com/widget/v1/widget.js" data-neopbx-widget="KEY" async></script>
```

- `widget.js` is one file without dependencies, at most 11 KB gzipped; `call.js` (the call) loads
  only when a visitor presses Call, at most 4 KB. The server leaves out lines that are only a comment
  and the indentation (`widget.Asset`), and sends them compressed to a browser that takes gzip. A test in `widget/assets_test.go` holds both
  budgets and refuses `eval`, `new Function`, `document.write`, markup from strings, cookies and
  `localStorage` in them.
- It draws itself in a closed shadow root, so the page's styles cannot reach it and its own cannot
  reach the page.
- It sets no cookie. The visitor's token lives in `sessionStorage` of the tab, so a reload keeps
  the chat and closing the tab ends what the browser remembers.
- Texts come from `/widget/v1/lang/<code>`, its own small files in all 26 languages
  (`widget/assets/lang`); Arabic is right to left.
- Everything people write is shown with `textContent`. Links are not made clickable.
- Keyboard: the button, the panel and every control are reachable with Tab, Escape closes the
  panel, new messages are announced to screen readers, and targets are 44 px.

### WordPress and other systems

The tag works on any site that lets an editor add HTML to every page (Joomla, TYPO3, Shopify, Wix
and others with a "custom code" or "footer scripts" setting).

For WordPress 6.5 and newer there is a plugin (`apps/wordpress`, inventory CHAT-16). Each release
carries it as `neopbx-live-chat-<version>.zip`, uploaded under Plugins, Add New Plugin. Its settings
page takes the embed code and the pages without the chat, and names the address the widget must list
as one of its sites. It takes the code apart and keeps only the address of a `widget.js` over https
and the key, so nothing else gets onto the site through it, and prints the tag in the footer. It
does not stand in between: the browser talks to NeoPBX, which checks the page's origin. Its texts are
in the console's languages. `apps/wordpress/pack.sh <version> <folder>` packs it. It is not in the
WordPress plugin directory.

## The public routes

The script talks to `/widget/v1/` on the console's address. These routes face anyone on the
internet:

| Route | What it does |
|---|---|
| `GET widget.js`, `GET call.js`, `GET lang/{code}` | The scripts and texts, the same for every widget, with an ETag |
| `GET font.css`, `GET font/{part}` | IBM Plex Sans for widgets that have it, the same for every site |
| `GET w/{key}/icon` | The widget's own icon |
| `POST w/{key}/picture` | The picture of an agent who wrote in this chat, with the session's token ([The look](#the-look)) |
| `GET w/{key}/config` | The widget's look and texts in the visitor's language, whether agents are there, whether calls are offered and after how many seconds a waiting chat offers one |
| `POST w/{key}/challenge` | A challenge before a new chat or an offline message |
| `POST w/{key}/sessions` | A new chat with the pre-chat fields and the answer to the challenge; answers the token |
| `POST w/{key}/poll` | Messages after an id; waits up to 25 seconds for one, and keeps the visitor's page and title |
| `POST w/{key}/messages` | A message of the visitor, with the ids of its files |
| `POST w/{key}/files` | A file of the visitor for their next message ([Files](#files)) |
| `POST w/{key}/end`, `rating`, `transcript` | End the chat, rate it, have it mailed |
| `POST w/{key}/offline` | A message of the offline form, with the answer to a challenge |
| `POST w/{key}/call` | A grant for a call, or with `back` for the call the visitor is in (below) |

What they hold to:

- **Origins.** Every route of a widget answers only an `Origin` the widget lists, and sends
  `Access-Control-Allow-Origin` only for it. A request without `Origin` is refused. A script
  outside a browser can fake the header; it then meets the limits and the challenge like everyone
  else, and gets only what a visitor gets.
- **No preflight, no cookies.** Writes are `POST` with a JSON body as `text/plain` (or
  `application/json`), or a file as `multipart/form-data`, and no custom header. No route reads or sets a cookie: the token travels in
  the body. A request that carries the console's session cookie needs its CSRF token like every
  other write, so a page cannot use a signed-in agent's session.
- **Sessions.** A token is 256 random bits; the store keeps only its SHA-256, and the token says
  nothing else. A wrong or ended token answers 404 for every route, and each guess counts
  against the address's requests a minute.
- **Sizes and kinds.** Bodies are at most 16 KB of JSON without unknown members. Messages are text
  up to 2000 characters, names up to 80, phone numbers up to 30 of digits and `+ -()/`, mail
  addresses up to 254. Control characters and the Unicode direction overrides are taken out, so a
  visitor cannot turn around what an agent reads. Files have their own rules ([Files](#files)).
- **Limits.** Every address may make 240 public requests a minute in all, hold 20 polls open, start
  the widget's new chats per hour, send its messages per minute and start its calls per hour. A
  refusal is 429 with `Retry-After`. IPv6 addresses count per `/64`. On top of that each widget holds
  only so many chats nobody answered and takes new ones only so fast, whatever the addresses
  ([A flood of chats](#a-flood-of-chats)).
- **Blocks.** The attack protection's server-wide address list (docs/security.md) runs in front of
  every route. In addition, an agent with `chat.edit` can block a visitor's address for an hour, a
  day, a week or 30 days from the visitor's sheet (`POST /api/live-chat/visitors/{id}/block`). That
  block belongs to the widget's department (`chat_widget_blocks`) and shuts the address (or its `/64`
  prefix for IPv6) out of that department's widgets only: chat routes, offline form, browser call
  grants and the guest call socket all refuse it with 403 and no CORS header, so the widget script
  stops as it does for a server-wide block. Active sessions and guest call grants from that address
  in that department end at once. The console, SIP and other departments' widgets are untouched.
  People with `chat.edit` list and lift their departments' active blocks on the Live chat page's
  Blocked addresses tab (`GET /api/live-chat/blocks`, `DELETE /api/live-chat/blocks/{id}`); browser
  sessions need a step-up to block or lift, while API tokens with `chat.edit` do not. Expired blocks
  stop applying at once and housekeeping removes them. Server-wide blocks created from the Live chat
  page before department blocks were introduced cannot be told apart reliably on
  `security_addresses` and stay there until they expire or a system admin removes them on the
  Security page.
- **No markup anywhere.** The server stores and hands on text. The console shows visitor input
  with Svelte's text binding, and the visitor's page is a link only when it lies on one of the
  widget's sites (`page_on_site`). Mails escape it in their HTML part.

### Files

A visitor sends a file in two steps, like an agent in the team chat: the upload, then a message
that names it.

- **Upload.** `POST w/{key}/files` takes a `multipart/form-data` form: the field `token` first, then
  one file part `file`, nothing after it. The form must say its length (a browser's always does;
  400 `widget_body_invalid` otherwise). Until the token's session is accepted the request may send
  8 KB, part headers included, within 5 seconds (413 `widget_body_too_large`, 408
  `widget_files_too_slow`): the route checks the widget, the origin, the department's blocks and the
  session, then the limits below, and takes an upload slot before it reads the file. The file may
  be as large as the chat's largest file (`chat.max_file_bytes`) and must come at 128 KB a second
  or faster after 15 seconds; a sender that falls behind is cut off as it falls behind (408
  `widget_files_too_slow`). The route answers the file's `id`, `name`, `media_type` and
  `size_bytes`.
- **Kinds.** Visitors send fewer kinds of files than the team: pictures (PNG, JPEG, GIF, WebP), PDF,
  plain text (`.txt`) and CSV, and Word, Excel, PowerPoint and OpenDocument files without macros
  (`.docx`, `.xlsx`, `.pptx`, `.odt`, `.ods`, `.odp`). The older Office formats (`.doc`, `.xls`,
  `.ppt`), which carry macros, stay with the team chat; the macro-enabled formats (`.docm`, `.xlsm`
  and the like), archives, programs, scripts, HTML and SVG are refused (415
  `chat_file_type_refused`). Each file must match its name in content, and its name keeps no
  control or direction characters. CSV is plain text to the check, as in the team chat.
- **Checks.** Otherwise the file passes the team chat's checks ([chat.md](chat.md#files)) in the
  same function (`chat.UploadWeb`): the size, and clamd when it is set (422 `chat_file_infected`,
  503 `chat_scan_failed`). Each upload writes the audit entry `chat.file_uploaded`, malware
  `chat.file_refused`, by the system with the session's contact address (`session-<id>`) as the
  actor's name and the widget's department.
- **Limits.** A session uploads at most 10 files in all (429 `widget_files_too_many`) and 5 a
  minute, and an address at most 30 an hour across its sessions and the server's widgets
  (429 `widget_files_rate_limited`, IPv6 per `/64`). All visitors of a widget together upload at
  most its `visitor_files_mb_per_day` in 24 hours, counted with the file (429
  `widget_files_day_full`; with 0, 409 `widget_files_off`). The server reads at most 16 visitor
  uploads at once, one of them per address; each is held in memory up to the chat's largest file.
  Refused files count too. The numbers are constants in `widget/limits.go` and the route. When a
  limit refuses a file, the server log says so once an hour per limit, widget and address (`widget
  <id> (<name>) refuses files from <address>: the limit <name> is reached`).
- **Disk.** While the disk of the chat's files (the media folder, which also holds recordings,
  voicemail and, on SQLite, the database) has less free space than 10 % of its size or 5 GB,
  whichever is smaller, every visitor file is refused (409 `widget_files_disk_full`) and the server
  log says so once an hour. The team chat's uploads do not wait for it.
- **Sending.** `POST w/{key}/messages` takes `files`, at most 5 ids of the session's uploads; a
  message with files may have no text. Each file must be an upload of the same session that no
  message took yet, or the whole message is refused (404 `chat_file_not_found`); a file goes into
  one message only. The visitor's own copy of the message (`chat_widget_messages.files`) lists the
  files as `{name, size_bytes}`, in the answer and in every poll; nothing in it opens a file.
- **The agents.** The file is a file of the visitor's message in the chat (`chat_files` with the
  session in `widget_session_id` and no uploader), opened through `GET /api/chat/files/{id}` by
  whoever reads the conversation, pictures inline and everything else as a download. Until a
  message takes it nobody opens it. An upload no message takes within 30 minutes is deleted (the
  chat sweeps unused uploads every five minutes; the team chat's wait a day); when the session is
  deleted, sent files stay with their messages until the chat's retention deletes those.

- **The widget.** The public config's `files` says what the widget offers: `enabled` (off while
  `visitor_files_mb_per_day` is 0), `types` (the extensions above), `max_bytes` (the chat's largest
  file, at most the widget's MB a day) and `max_per_message` (5). With files on, an attach button
  sits by the message field. The browser checks each chosen file's extension and size first and
  says why it refuses one; the others upload one after another (the server reads one upload of an
  address at a time) and show as lines in a list with their name and state: uploading, their size
  once ready, or the reason the server refused them. Each line has a remove button until the
  message is sent. A sent message shows its files by name and size.
- **Nothing comes back.** No public route answers a file's bytes or a link to one: the visitor
  sees their own files by name, and agents cannot send files into a website conversation (the
  chat refuses files on external channels).

### The challenge

`widget.Challenger` is the seam for anything a visitor's browser must do before a new chat or an
offline message:

```go
type Challenger interface {
	Kind() string
	Issue(widgetID int64) (Challenge, error)
	Verify(widgetID int64, token, answer string) error
}
```

The built-in one is a proof of work: the browser finds a number whose SHA-256 together with a
signed token starts with 18 zero bits, about a quarter of a million hashes, under a second in the
widget's own hash function. The server keeps no state until the answer comes and takes each token
once. A script that wants a thousand chats does the work a thousand times, on top of the limits.
While chats wait on a widget the work grows: one bit more (twice the work) for each half of
`waiting_chats` that waits, up to 20 bits when the widget is full. It grows no further because
a slow phone already needs several seconds for 20 bits, while a script solves even 22 bits in a
fraction of a second. A challenge issued before the
widget got busier counts only with the work it was issued with less one bit, so challenges cannot be
stocked cheaply before a flood.

Google's reCAPTCHA (inventory INT-11) is not built in. It loads Google's script into the company's
page and sends the visitor's address and browser data to Google, which a company in the EU must ask
the visitor about first, and it needs an account there. A server that wants it, or hCaptcha,
Friendly Captcha or a self-hosted service, adds a `Challenger` with that service's check.

## Chats in the agents' chat

A visitor's chat is an external conversation of the team chat on the channel "web"
([chat.md](chat.md)). The server connects the two when it starts (`livechat.Register`): the widget
hands each visitor message to its `Inbox`, which the chat provides, and the chat hands an agent's
answer and close back through its channel "web".

```go
type Inbox interface {
	Deliver(ctx context.Context, d Delivery) (conversationID int64, err error)
	Ended(ctx context.Context, conversationID, sessionID int64, byAgent bool) error
	Staffed(ctx context.Context, departmentID int64, d calling.Destination) bool
	Upload(ctx context.Context, u FileUpload) (File, error)
}
```

- **Who gets it.** The first message of a session opens a conversation that waits for the widget's
  destination by the rules of chat.md: an extension's account gets it at once, the members of a ring
  group or the logged-in agents of a queue who are not on a break are offered it, and the first who
  answers or presses Take has it. Only agents with `chat.view` in the conversation's department are
  offered it. The conversation belongs to the department of the destination, the team that answers
  it, like an SMS number's; supervisors (`chat.edit`) there read every one. Its title is the name
  the visitor typed, else the widget's name. Visitors are not listed under Contacts.
- **Online.** The widget takes chats while it has a destination, its office hours are open and the
  destination has at least one agent who would be offered the chat and is there (`Staffed`): with a
  console, web caller or phone app open on the events socket, or a session used in the last five
  minutes (a browser's, or the phone app's own sign-in while the app is in the background). The answer is kept for five seconds per widget and
  destination, so a busy website does not ask the chat on every page view. Otherwise it shows
  its offline form, and a new chat with a message is refused with `widget_offline` before a session
  is kept. An offline message goes into the chat as a waiting conversation with the line "left a
  message while nobody was available": with a destination its agents see it, without one only the
  supervisors.
- **Answers.** An agent's message goes out through the chat's outbox to `Service.Reply`, which keeps
  it for the visitor and wakes the visitor's poll at once; the widget shows the agent's first name,
  full name or the widget's one name (`look.agent_display`). The chat refuses an answer at once
  (`chat_contact_not_reachable`) when the visitor's session ended or was idle for a day. The channel
  carries text only.
- **The end.** The visitor's End chat closes the conversation with the line "The visitor left the
  chat." End chat on the Live chat page closes it with "An agent ended the visitor's chat." An
  agent who marks the conversation dealt with, the idle rule (`chat.close_after_days`) and a
  supervisor's delete end the visitor's session, and the widget says "The agent ended the chat." A
  closed conversation stays readable for its assignee and the supervisors; the visitor's next chat
  is a new conversation.

`GET /api/live-chat/conversations/{id}/visitor` gives the agent's chat what it shows next to a
visitor's conversation: the name, mail address and phone the visitor gave, the page they are on
and where they came from, the short name of their browser and system ("Firefox, Windows"), and the
rating. The address is sent only to those with `chat.edit` in the widget's department, who may
block it; the full browser string is not kept at all. Whoever reads the conversation in the chat
gets it, and so does `chat.view` in the widget's department, which lists
the widget's visitors; everyone else gets 404. The console's chat shows it under About the visitor
in the conversation's menu, the web caller in the conversation's actions, and the Live chat page in
a visitor's sheet.

When the visitor gave an e-mail address, `GET /api/live-chat/conversations/{id}/contact` answers the contact
a lookup provider of the widget's department has for it ([lookup.md](lookup.md#a-chat-visitors-address)).

## A flood of chats

Nothing about a visitor is known before they write, so the widget limits what reaches the agents,
not who may write:

- **At most `waiting_chats` waiting.** A widget holds at most `waiting_chats` (20 by default) chats
  nobody answered yet: open conversations of its visitors in which no agent wrote and which no agent
  took (a chat to one person's extension is theirs at once and still counts until they write).
  Widgets with the same destination (one team or ring group) share this count: the chats waiting on
  all of them count towards each one's `waiting_chats` (decision P127). Over it a new chat is refused with 429 `widget_busy`, the public config answers `busy: true`, and the
  widget shows "Many people are writing to us right now. Please try again in a few minutes." with
  its offline form in place of the chat. Offline messages have as much room of their own, counted
  the same way: they cannot make the live chat busy, and over their own limit the offline form is
  refused with `widget_busy`. The agents who see the widget's
  chats (`chat.view` in its department or its destination's) see one line above their chat list,
  "Website: 20 visitors are waiting. New visitors are asked to try later." (`GET
  /api/live-chat/busy`), and no notification for it. The room comes back when an agent takes or
  closes a chat, or one ends. The Live chat page shows the same lines.
- **Slowly after a burst.** Each destination takes `waiting_chats` new chats at once, then that many
  every ten minutes (two a minute by default), whatever the addresses and widgets; offline messages
  the same, from a bucket of their own per widget. While no new chat may come in, the config answers `busy: true` as
  well, so a script that ends its chats at once cannot make visitors type a message for nothing.
- **One row for what a flood left.** The chats nobody answered whose address is blocked by now are
  left out of the visitors on the Live chat page and of the closed chats in the chat. One row in
  their place says how many they are and opens them. Both lists count them in `blocked_missed` and
  take `blocked=hidden` or `blocked=only` (`GET /api/live-chat/visitors`,
  `GET /api/chat/conversations?show=closed`).
- **Harder work.** The proof of work grows with the chats waiting (above).
- **Few pushes.** New chats push each agent once in two minutes, whatever the widget, unless the
  agent opened the chat list since. Further messages of a chat nobody answered push nobody; the list
  shows them. A chat an agent answered pushes like any conversation.
- **A day's chats.** One address starts at most `chats_per_day` (10 by default) new chats on a
  widget in 24 hours, an IPv6 address together with its `/64`, and the widget takes at most
  `widget_chats_per_day` (500 by default) from all addresses together. The 24 hours count from the
  first new chat; a new chat is a chat that reached the agents, so sessions without a message and
  offline messages do not count. Over either limit the widget is offline for that visitor: the
  public config answers `online: false`, a new chat is refused with 409 `widget_offline`, and the
  widget shows its offline form, which keeps what the visitor typed. Blocked addresses are refused
  before the limits and do not count. Like the other limits, the counts are kept in memory, so a
  restart of the server starts them again.
- **Unanswered chats end.** A chat nobody answered within `answer_minutes` (30 by default) ends: the
  visitor reads "Nobody could answer in time. Leave us a message and we will get back to you." with
  the offline form, and the conversation closes with "Nobody answered in time." Its supervisors find
  it among the closed ones. Offline messages stay waiting until an agent deals with them.

Two things help against a flood that keeps a widget full:

- **Block waiting visitors.** Whoever may block in the widget's department (`chat.edit`) finds
  "Block waiting visitors…" in the busy line, on the chat pages and on the Live chat page
  (`POST /api/live-chat/widgets/{id}/block-waiting` with `hours` and `reason`, as a visitor's block
  takes them; `neopbx live-chat block-waiting`). It blocks the address of every chat that waits on
  the widget (the chats `waiting_chats` counts) at once, an IPv6 address by its `/64` and each
  address once, as a block from a visitor's sheet does, and ends their chats and call grants in the
  department as that block does: the chats end as ended by an agent and close. Answered chats and
  other widgets' visitors stay. Addresses with an active block already are skipped; the answer
  says how many were blocked and skipped. Browser sessions need a step-up, and one audit entry
  (`live_chat.waiting_blocked`) lists the addresses.
- **Needs attention.** A widget that stayed full for 15 minutes shows on the Admin home under Needs
  attention for those with `chat.edit` in its department: "Website has been full for 20 min",
  leading to the Live chat page. Full is its `waiting_chats` chats waiting, or its
  `widget_chats_per_day` used up; the entry goes as soon as the widget has room again. When it
  became full comes from the stored chats (the newest of its oldest `waiting_chats` waiting chats),
  so a restart keeps it, and the server notes it once a minute, so a flood that fills the widget
  again within two minutes each time its unanswered chats end keeps one stretch. The day's chats
  count in memory, and so does when they ran out.

What a script with a whole IPv6 `/48` (65,536 `/64`s) can still do against one widget with the
defaults: put 20 chats into the agents' list at once, then about 20 more each half hour as the
earlier ones end, so never more than 20 at a time and at most 500 in a day, after which the widget
offers only its offline form until the day is over; make each agent's phone ring for them at most
once every two minutes, however many widgets the company has; and keep the widget's chat answering
busy to honest visitors for as long as it keeps 20 chats waiting. Those visitors can still leave a
message with the offline form. The challenge costs it about a million hashes per chat while the
widget is full, a fraction of a second for native code, so the limit does the work, not the
challenge. Offline messages do not end by themselves: 20 of them keep the offline form refusing
until an agent handles them, and the live chat goes on. Several widgets for the same team share
its `waiting_chats`, so a company with many widgets holds no more waiting chats than one.

## What is kept, and for how long

A visitor's session keeps what the widget learnt: the name, mail address and phone number they
typed, their address, the short name of their browser and system, language, page, page title and
referrer, their messages as the widget shows them, and the rating. Sessions kept before only the
short name was kept lose the full browser string to the hourly clean-up. The chat keeps the
conversation with them (a contact of the channel "web" for the session, and its messages). Agents
see nothing else of a visitor.

`chat.visitor_retention_days` (30 by default, 1 to 3650, under Messaging in the console) says how
long after a visitor was last seen both are deleted: a job runs every hour, deletes the chat's
contact with its conversations and messages first and the session with its messages after it.
Deleting a widget deletes its sessions at once; the chat's conversations with its visitors go when
they were quiet that long. While the chat archive is on, a visitor whose conversation holds
messages the archive has not written yet stays until it has ([chat.md](chat.md), Archive). Each run that deletes something writes one audit entry
`live_chat.visitors_deleted` with the numbers of sessions and chat contacts and the days kept,
nothing of who the visitors were or what they wrote.
The visitor's token stops working after a day without a request (`SessionIdle`) anyway.
`chat.retention_days` can delete the chat's messages earlier; it does not keep visitors longer.
Department blocks are deleted when they expire.

## Calls from the browser

A visitor's call is audio only and can reach exactly one destination, the widget's
`call_destination`:

1. The widget asks for a grant (`POST w/{key}/call`). The server checks that calls are on and the
   office hours open, the address's calls per hour and the widget's calls at once, and that a guest
   slot of the widget is free. It answers a one-time token and the slot's SIP user. A grant waits
   a minute for its socket.
2. The browser opens the guest socket `/ws/widget-sip?grant=<token>`. The socket takes the token
   once and checks the page's `Origin` against the widget's list. It has no session and passes only
   what one outgoing call needs: an INVITE to `call`, and ACK, BYE, CANCEL, UPDATE and PRACK inside
   that call, with `From` naming its slot and no credentials. It ends with the call, 30 seconds
   after it opened without an INVITE, and at the widget's longest call plus two minutes of ringing.
   A socket that closes during the call leaves it up for ten seconds ([below](#when-the-page-goes-away)).
3. The socket passes SIP to Asterisk's WebSocket transport on the loopback address. A guest
   endpoint (`gst-w<widget>-<n>`) has no password and no aor, takes only loopback addresses, and
   enters the dialplan context `neopbx-guests`, which knows only the extension `call`.
4. The call engine asks the widget service for the slot's grant, once. Without one the call is
   refused. With one it sends the call to the grant's destination, names the caller with the
   visitor's name, and ends it after the longest call. The number the browser dialled chooses
   nothing. Visitors choose their name, so every phone, the live board and the call log show where
   the call comes from: `Website: Pia Winter`, in the server's language. Phones show `website` in
   place of a number: without one Asterisk calls them "anonymous", and a phone may refuse such a
   caller. Whoever dials `website` back gets a 404.

A grant needs a visitor session, which the pre-chat form opens with the visitor's first message
(the form asks for a message every time). So the visitor presses Call in the running chat, right
after that first message or later (elevation from chat to call). The agent sees the call as an
inbound call from the visitor's name.

### When the page goes away

A visitor may reload the page, go to another page of the site or change the network. The server keeps
their call for ten seconds (`sipws.GuestAwayFor`): the connection to Asterisk stays, and what
Asterisk says meanwhile waits.

- The widget asks for a new one-time token with the visitor's own (`POST w/{key}/call` with `back`,
  409 `widget_call_over` when there is no such call). It opens the socket of the same call. This does
  not count towards the calls per hour. The token of the first socket is never used again, because it
  was part of an address.
- After a change of the network the script offers its sound anew inside the call.
- A page that is loaded finds what it needs in `sessionStorage`, where the page before left it as it
  went (`pagehide`), and only within ten seconds. When the call still rings, the page waits for the
  answer. When it is up, the page calls once more, because it has new keys and Asterisk keeps those
  of a call that has its sound. The engine puts the new channel in the old one's place
  (`engine.guestBack`), while they talk and while they wait in a queue. Anywhere else, such as in a
  voicemail box, the call ends.
- When nobody comes back, the server hangs up (`engine.HangUpGuest`). So a phone stops ringing, a queue
  gives the place away and an agent is not left with nobody. A browser that is gone without a word is
  noticed after two pings, ten seconds at most.
- A visitor who presses Call us while their old call waits for them gives that one up.

### The offer of a call

When nobody takes a visitor's chat, the widget can offer a call to its call destination instead
(#516). The public config's `offer_call_after_seconds` says after how many seconds of waiting: the
widget's setting while a call can be made now (`call_online`: calls on, the call engine ready, the
office hours open), else 0. The wait starts with the visitor's first message (its `created_at` in
the messages the poll answers). The poll's `waiting` is true while the visitor wrote and no agent
answered in the chat; the first agent message arrives as a message with `direction` `out`. An
agent who took the chat but has not written yet still counts as waiting.

The widget's script shows the offer as one line of text, "Nobody has answered yet. You can call
us instead.", and turns the Call us button under the chat into the primary one while the line
shows; it turns plain again when the line goes. It comes
once per chat, `offer_call_after_seconds` after the first message, while the poll says `waiting`,
and goes away as soon as an agent writes, the chat ends or the visitor calls. The browser's clock
may be off from the server's, and the poll answers no server time, so the script counts in the
server's time: it takes the newest `created_at` in the poll's first answer as now, turns the first
message's time into the browser's clock with it, and keeps that in `sessionStorage` next to the
chat's token. A reload reads that time back instead of starting the wait again, and once the line was
shown it is not shown again for this chat. Both go with the token when the chat ends.

## Command line

`neopbx live-chat` lists, shows, adds, changes and deletes widgets, prints the embed code, makes a
new key, lists and ends visitors, and blocks (one visitor or a full widget's waiting visitors), lists
and unblocks visitor addresses per department
([neopbx live-chat](https://docs.neopbx.org/command-line/reference/live-chat)). The public routes are left out of the
command line on purpose.

## Tests

```sh
cd neopbx-server
go test ./widget/ ./chat/ ./engine/ ./console/sipws/ ./asterisk/astconf/
go test ./console/ -run 'TestLiveChat|TestEveryCodeHasAText'
go test -tags calls ./calls/attack/ -run TestAVisitorsLineReachesNoNumber
go test -tags browsercalls ./calls/browsercalls/ -calls.grep 'visitor|nobody on duty|agent hangs up'
cd ../web-ui && npx vitest run tests/unit/livechat tests/unit/widget tests/unit/home
```

- `web-ui/e2e/calls/visitor.spec.ts` with `calls/browsercalls/visitor_test.go`: a visitor's call from
  the widget on a website of its own through the real Asterisk ([web-caller.md](web-caller.md#browser-call-tests)).
- `calls/attack/visitor_test.go`: a visitor's endpoint on Asterisk's own transport, past the guest
  socket: every number but `call` is unknown, and no call reaches the provider.

- `chat/web_test.go`: who a visitor's conversation is offered to and who reads it, by department;
  answers back through the channel, closes and deletes, a visitor's end, and `Staffed`.
- `chat/files_test.go`: a visitor's uploads pass the team chat's checks, go into a message of their
  session once, are opened only by the conversation's readers and are swept unsent.
- `console/livechat_files_test.go`: the file route through the server: refused bodies, files and
  sessions, the token's few KB and seconds (on a real connection), the limits per session, address
  and widget, and what the agents open.
- `widget/offer_call_test.go`: the offer of a call is 0 or 30 to 1800 seconds and needs calls on,
  goes into the store and back, goes to 0 with a deleted call destination, and reaches the config
  only while calls are offered (calls on, the call engine ready, office hours open).
- `console/livechat_offer_call_test.go`: the offer through the admin routes and the public config.
- `widget/visitor_files_test.go`: the widget's day of files, a widget without files, a full disk,
  and the log that says so once; the files a config offers, and the visitor's copies that list
  their files by name and size.
- `console/routes/livechat/upload_time_test.go`: the read time of an upload, and a trickle cut off
  as it falls behind.
- `console/livechat_inbox_test.go`: the whole path through the server with the real chat, the
  visitor's facts by department, nobody to answer, the retention, office hours in use and a call
  destination that goes; a chat an agent read without writing still waits, an answered one does
  not.
- `console/livechat_routes_test.go`: origins faked without a browser, floods of sessions and
  messages, oversized and wrong-typed bodies, HTML and script in messages, guessed tokens, the
  offline form and office hours, per-department visitor blocks (with step-up, listing, lifting,
  expiry, IPv6 /64 matching, multi-company isolation and audit entries), departments kept apart,
  and call grants that reach only the destination.
- `console/livechat_daily_test.go`: the daily limits through the server: an address's chats a day,
  shared by its `/64` and not by another, refused as offline with the offline form still open, and
  allowed again after 24 hours; the widget's chats a day for everybody; a blocked address refused
  as blocked and not counted; widgets saved without the daily limits and changes that leave them
  out read the defaults; bounds refused with `widget_limits_invalid`.
- `console/livechat_full_test.go`: Block waiting visitors blocks every waiting chat's address, a
  `/64` once, skips addresses blocked already, leaves answered chats and other widgets alone, ends
  the blocked chats, refuses an agent without `chat.edit`, another department's admin and a browser
  session without a step-up, writes one audit entry, and the addresses are refused afterwards. A
  widget full for 15 minutes shows under Needs attention (not a second earlier) for its
  department's admins only, keeps its time over a restart and over a flood's refill, goes when it
  has room, and shows for its day's chats used up too.
- `console/sipws/guest_test.go`: the guest socket opens once for its origin, passes only one call
  and ends with it.
- `engine/guest_test.go`: a guest call reaches only its grant's destination; without a grant or
  without a source it is refused.
- `asterisk/astconf/guests_test.go`: guest endpoints reach only `call` and only from loopback.
- `console/livechat_looks_test.go`: an agent's picture only with their consent or the widget's setting
  and only in their own chat, the icon served to the widget's sites only, and the compressed script.
- `widget/assets_test.go`: the size budgets, no markup from strings, the texts in every language
  with the placeholders of English.
- `web-ui/tests/unit/widget`: the script in a page: shadow root, languages, right to left, the
  offline form, the proof of work, files checked in the browser, uploaded one at a time, removed,
  refused and sent, and the SIP parser of the call script. The offer of a call: the line comes
  after the widget's seconds and its button calls, not with 0 seconds or without calls, not once
  an agent wrote or the visitor called; it goes away when an agent writes and when the chat ends,
  comes once per chat across a reload, counts from the first message across a reload, and counts
  in the server's time when the browser's clock is an hour off. A new chat refused as offline (a
  day's chats used up) turns into the offline form with the visitor's text.
- `web-ui/tests/unit/livechat/components.svelte.test.ts`: the busy line offers Block waiting
  visitors… only where the reader may block, and its dialog sends the hours and the reason and
  shows a refusal; `web-ui/tests/unit/home/home.test.ts`: the Needs attention entry's words.
- `web-ui/tests/unit/livechat`: the console page's logic and parts.
- `web-ui/e2e/livechat/caller-chat.spec.ts`: a visitor on a page of its own and Ben in the web
  caller chat both ways in Chromium and Firefox; Ben sees the visitor, closes the chat, and the
  visitor's End chat closes Ben's conversation.
- `web-ui/e2e/livechat/visitor-files.spec.ts`: a visitor attaches files, removes one, sends the
  rest and sees them by name after a reload, while Ben's conversation has them; an SVG and a file
  over the limit are refused in the browser and a widget switched to no files refuses on the
  server.
