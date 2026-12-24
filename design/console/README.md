# NeoPBX console, Rail

Phone, Supervisor and Admin sit on a slim rail at the left edge so switching areas takes one click and never hides where you are. Next to the rail, each area lists its entries as a short flat list of words with nothing nested, while related sections live as tabs under the page title. Forms keep a fixed reading width and lists use the full width; on a phone screen the rail moves to a bottom bar and the entry list opens as a sheet.

`tokens.css` extends Quiet's tokens (`../quiet/tokens.json`) for the console shell.

## Menu tree and addresses

```
Rail (hidden when the signed-in role has only one area)
├── Phone (/phone, Quiet web caller plus personal console pages)
│   ├── Phone (/phone, dial pad, recent, team, chat, voicemail, contacts, settings)
│   ├── Chat (/phone/chat/manage, full console chat with group rename, members and read receipts)
│   ├── Meetings (/phone/meetings)
│   ├── My queues (/phone/queues)
│   ├── Status and forwarding (/phone/status)
│   ├── Voicemail settings (/phone/voicemail/manage)
│   ├── Fax (/phone/fax)
│   ├── Recordings (/phone/recordings)
│   ├── Transcripts (/phone/transcripts)
│   ├── Call log (/phone/calls)
│   └── Click to call (/phone/click-to-call)
├── Supervisor (/supervisor)
│   ├── Live (/supervisor/live)
│   │   ├── Live calls (/supervisor/live)
│   │   ├── Queue monitor (/supervisor/live/queues)
│   │   ├── Statuses (/supervisor/live/statuses)
│   │   ├── Switchboard (/supervisor/live/switchboard)
│   │   └── Parking (/supervisor/live/parking)
│   ├── Wallboard (/supervisor/wallboard)
│   ├── Calls (/supervisor/calls)
│   │   ├── Call log (/supervisor/calls)
│   │   ├── Recordings (/supervisor/calls/recordings)
│   │   ├── Transcripts (/supervisor/calls/transcripts)
│   │   └── Faxes (/supervisor/calls/faxes, the boxes in reach and their faxes; numbers take faxes by a switch on their own page)
│   └── Reports (/supervisor/reports)
├── Admin (/admin)
│   ├── Home (/admin)
│   ├── People (/admin/people)
│   │   ├── People (/admin/people, a person's page /admin/people/users/<id>)
│   │   ├── Departments (/admin/people/departments)
│   │   ├── Roles (/admin/people/roles)
│   │   └── Phonebook (/admin/people/phonebook)
│   ├── Incoming calls (/admin/incoming-calls)
│   │   ├── Numbers (/admin/incoming-calls)
│   │   ├── Office hours (/admin/incoming-calls/office-hours)
│   │   ├── Menus (/admin/incoming-calls/menus)
│   │   ├── Ring groups (/admin/incoming-calls/ring-groups)
│   │   ├── Queues (/admin/incoming-calls/queues)
│   │   ├── Call flows (/admin/incoming-calls/call-flows)
│   │   ├── Announcements and music (/admin/incoming-calls/announcements)
│   │   └── Shared voicemail (/admin/incoming-calls/voicemail)
│   ├── Lines (/admin/lines)
│   │   ├── Providers (/admin/lines)
│   │   ├── Outgoing rules (/admin/lines/outgoing-rules)
│   │   ├── Emergency calls (/admin/lines/emergency)
│   │   └── Sites and links (/admin/lines/sites, the links to other phone systems below the sites)
│   ├── Devices (/admin/devices)
│   │   ├── Desk phones (/admin/devices)
│   │   ├── Rooms and doors (/admin/devices/rooms, extensions of no person and the number plan)
│   │   ├── Hot desking (/admin/devices/hot-desking)
│   │   ├── Paging (/admin/devices/paging)
│   │   ├── Parking slots (/admin/devices/parking)
│   │   └── Conference rooms (/admin/devices/conferences)
│   ├── Messaging (/admin/messaging)
│   │   ├── Team chat (/admin/messaging)
│   │   ├── Live chat (/admin/messaging/live-chat)
│   │   ├── SMS (/admin/messaging/sms)
│   │   └── Meetings (/admin/messaging/meetings)
│   └── Settings (/admin/settings, vertical side list of eight sections)
│       ├── Server (/admin/settings/server, /appearance, /calling)
│       ├── Network and certificates (/admin/settings/network, /media, /certificates, /phone-engine)
│       ├── Sign-in and security (/admin/settings/security, /sso, /directory, /protection)
│       ├── Mail and fax (/admin/settings/mail, /fax)
│       ├── Recording and speech (/admin/settings/recording, /rules, /speech)
│       ├── Backup and updates (/admin/settings/backup, /system)
│       ├── Integrations and API (/admin/settings/integrations, /lookup, /tokens, /api, /click-to-call)
│       └── Logs (/admin/settings/logs, /events)
├── Help (rail bottom: Docs, keyboard shortcuts, version)
└── Account (rail bottom: status, Your account, theme, language, accessibility, sign out)
```

Entries whose pages are merged into one place in later rebuild steps use temporary plain-word tabs under the page title (for example Live calls, Queue monitor, Statuses, Switchboard and Parking under Live; Call log, Recordings, Transcripts and Faxes under Calls).

## Flat

A page is one surface. Structure comes from space, the type scale, alignment and, between the
rows of a list, one hairline. Nothing on a page sits on a card, a panel or a tinted box.
`e2e/flat/flat.spec.ts` in `web-ui` walks every page of the console and fails on the looks ruled
out here; its allow list names each exception and why.

| Wrong | Right |
|---|---|
| ![Tinted boxes with a coloured bar and outlined buttons](flat/attention-wrong.svg) | ![Plain rows with a mark, a sentence, one more line and a text action](flat/attention-right.svg) |
| ![A tinted card with boxed rows and a count](flat/group-wrong.svg) | ![A heading and rows with one hairline between them](flat/group-right.svg) |
| ![A framed fieldset with a tinted panel](flat/form-wrong.svg) | ![A plain heading, labels and fields on the page](flat/form-right.svg) |
| ![Every action an outlined box](flat/buttons-wrong.svg) | ![One filled primary action, the rest text buttons](flat/buttons-right.svg) |

- No cards. A group of content is not put on a tinted or bordered surface. Group with a heading
  and space; separate the rows of a list with one hairline (`--rule`).
- No box with a coloured bar at its edge, anywhere: not for warnings, hints or empty states.
  Something that needs attention is a plain row (`AttentionRow`): a mark that carries the
  severity in its shape and colour, with a word for screen readers; one sentence that says
  what is wrong; at most one more line that says what to do; its one action at the end as a
  text button. Red for outages and destructive actions, amber for warnings; the colour is in
  the mark and never fills the row. A message that is not a problem is a `Notice`: a mark and
  the sentence, on the page.
- No box inside a box. Forms are labels and fields on the page, grouped under a plain heading;
  no fieldset frames, no panel per group. A field keeps the outline it needs to be seen and
  focused, and nothing more.
- Lists are rows; a table only where columns are compared. Row actions sit at the end, the
  rare ones behind one "more" menu that works by keyboard.
- One primary action per page, filled. Everything else is a text button in blue (`Button`, the
  default) or a link, never an outlined box, so an action reads as one even when it stands
  alone. An action repeated at the end of every row may be a ghost button in ink. A chosen
  filter or segment is underlined in ink like the open tab, not filled or framed; hover only
  darkens the ink, so it never looks like the chosen one.
- One field style: inputs, selects, text areas and search fields are outlined in `--field-line`
  on the page, with `--field-radius`. A page that draws its own field uses the `--field-*`
  tokens; a bare `<select>` gets the frame and chevron from the kit's base styles (set
  `background-color` on it, never `background`, or the chevron goes).
- Corners: 4 px (`--radius`) on everything that has a corner. Round things stay round: avatars,
  status dots, switches.
- Layers that float over the page (menus, sheets, dialogs, toasts, tooltips) have a hairline
  (`--float-line`) and no shadow; dialogs and sheets have a scrim behind them. No frames inside
  a layer. The save bar of a changed form is a line across the page above it, not a box.
- Words: a heading says what the thing is. No caption that repeats it, no count that tells
  nothing ("2 items" over two rows), no hint that states the obvious, no placeholder that
  repeats the label. Help stays only where a person cannot act without it. An empty state says
  what to do next in one sentence, with its one action.
- Every page works at 390 and 1440 px, light and dark, by keyboard and screen reader, with AA
  contrast; focus is always visible. Blue for links, actions and the primary button, lime only
  for calling. In Windows contrast themes, where fills disappear, a chosen item gets a frame.
- Nothing is lost: every setting, action and piece of information stays reachable in at most
  as many steps as before. Where a rule and usability pull apart, usability wins, and the pull
  request says where and why.

The tokens make this the easy path: there are no tint tokens, no card radii and no shadows for
the console. `--np-fill` and `--np-pressed` fill the open entry and the open area, `--np-raised`
is the surface of floating layers, and the "Look" block of the kit's `tokens.css` holds the
rest (fields, buttons, the frame, layers).

The exceptions, each named in the check's allow list:

- The rail keeps its own tone: it is the console's frame, not content on a page.
- A block of code (`CodeBlock`) sits on its own surface, so it reads and copies as one piece. A
  value to copy (`ValueField`) is the value as text with its copy button beside it.
- A chart's plot area is drawn, not a container.
- The steps on a call flow's map are drawn shapes with an outline, as in a diagram. The editor around
  them follows the rules, and it is the one page that fills the window: one bar, then the map.

## Rules for builders

- Structure: keep the rail to at most three areas (Phone, Supervisor, Admin). Hide areas the signed-in role cannot open; hide the rail altogether when the user has only one area. Never add collapsing groups, chevrons or "show more" to the flat entry list.
- Tabs and settings: sub-pages of an entry go into one horizontal tab row under the page title, hidden when only one tab is visible. Settings uses its own vertical side list next to the content column, aligned flush with the Settings heading, and collapses to a native select on narrow screens.
- Column widths: forms and detail pages stay within 720 px so labels and inputs never stretch across wide screens. Lists and the Supervisor Live board use the full content width.
- Look: the Flat rules above. Colour: ink on the background with 1 px hairlines by default. Blue is for links, text actions and the one primary action on a page. Lime is only for calling, picking up, active call accents and Available dots. Red is only for destructive actions, outages and recording dots. Amber is only for warnings and unreachable states. Keep WCAG AA in both light and dark themes (dark blue button uses dark text `--np-on-blue`).
- Typography: IBM Plex Sans with tabular lining numerals everywhere; titles and section headings semibold, labels, row titles, setting names and table headings medium (`--strong`), error text regular; counts next to entries and tabs in blue, never amber; Funnel Display only for page titles and large summary figures; IBM Plex Mono only for copyable hostnames, links and dial codes.
- Density and copy: plain sentence-case words, no Asterisk/trunk/IVR/DID menu labels, no filler captions under headings, no middle dots between attributes, no exclamation marks, no emoji.
- Keyboard and phone: `Ctrl+K` (or `Cmd+K` or `/`) opens search from anywhere, arrow keys and Enter navigate results, `Escape` closes every dialog, drawer and sheet. Below tablet width the rail moves to a bottom bar and the flat entry list opens as a bottom sheet, with 44 px minimum touch targets.
