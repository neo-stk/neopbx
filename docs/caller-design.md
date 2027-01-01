# The caller's design: Quiet

The web caller (`/phone`), the desktop app that shows it, and the phone apps share one design,
"Quiet". Type carries it: ink on the background, hairlines and generous space. Lime fills the button
that starts or picks up a call, red only ends one, and amber appears only when a call goes bad.
Controls are large and round, and a call always sits in the same place: under the field at the top,
on a phone over the whole screen.

The console keeps its own look. The caller's tokens live in `web-ui/src/lib/caller/tokens.css`,
which only the caller's layout (and the component kit) loads. The console has tokens of the same
names, so the caller's apply only while the caller is in the document (`.np-app`, or the mini
window's `.np-mini-root`): a console page opened after the caller keeps its own values. Ink 3 is
the console's, which reads at AA on the background and the fill. This page is the reference for builders; [web-caller.md](web-caller.md) describes what the
caller does.

## Rules for builders

Colour:

- Ink on the background for everything by default. Secondary text is ink 2, hairlines are line,
  key and control rings are line strong.
- Lime fill only on what starts or picks up a call: Call beside the field and on a person's page,
  Answer, Hold and answer, Resume. Call in a list's row is a plain pill.
- Buttons are words without a frame (`Btn`); only the one primary action of a sheet or page is
  filled with ink; the actions of a person's page are filled pills. What a list shows is chosen with
  words above it, the chosen one in ink; a filter under them is underlined. Icon buttons
  (favourite, new conversation, call) have no ring; fields keep their outline. Small lime dots mean Available and
  nothing else.
- Red fill only on what ends a call: Hang up, and Decline of a call that rings large. The record dot
  is the one other red fill. A missed call's name and a sentence that says something failed are red
  ink (`--np-red-ink`).
- Amber only for a call in trouble: the quality bars and the sentence that says why.
- Flat, as the console ("Flat" in design/console/README.md): no cards, frames or shadows on the page.
  The bar of the running call has the tint, the rows of other calls under it the raised surface; the
  row that is picked or pointed at has the hover fill with a radius of 10 px. Lists have no hairlines
  between their rows, facts and settings do. The fill of a round key and of a pill is `--np-face`; on
  a row that is picked or pointed at a button takes `--np-face-hover`.
- High contrast (a11y.css in the kit) and a contrast theme of the system both keep what is open,
  pressed and switched on visible: the end of `tokens.css` has the rules for them.
- Text on lime is white in light and on-lime (dark) in dark. Text on red is white.

Numbers:

- IBM Plex Sans with tabular figures for every number (`--np-numbers`).
- Funnel Display only for the typed number, names on call screens and page titles.
- Phone numbers go through `formatPhone` in `lib/i18n/format.ts`: "+49 30 23125 417" or
  "030 23125 417", one space between groups. Extensions plain: "202". Times of day through
  `formatTime`, lengths through `formatClock(seconds, { pad: true })`: "03:18".
- The typed number steps down 44, 32, 24 px so it never wraps (`fit.ts`).

Sizes:

- Type scale: 12, 14, 16, 24, 32, 44 px (`--np-size-1` to `--np-size-6`). Nothing else.
- Dial pad keys 72 px on a phone, 64 px where the pad opens beside the field. A call shown large has
  every action as a round key, a filled disc without a frame, with its word under it, four to a row
  (three below 360 px), the last row in the middle: 64 px on a phone, 76 px elsewhere. In the bar the keys are 52 px without
  words; each has its name and a tooltip. A key that works again in a moment (while the call rings
  out or reconnects, Transfer and Add person during a second call) stays in its place, dimmed, so the
  grid never jumps; one this server or device cannot do is not drawn. The other calls' actions (Swap,
  Join, Transfer, Decline, Hold and answer) are pills. Answer and Decline 72 px, the Call button on a
  phone 56 px high and as wide as the key grid, Hang up 56 px high.
- Touch targets at least 44 px. Rows 62 px. Radius 10 (fields, rows), 12 (buttons), 16 (sheets), round
  (keys, pills).
- The on-state of a control: filled with ink, icon reversed, 120 ms. Recording shows a red dot and
  its own timer in the label.

Sheets: one component (`Sheet.svelte`) for transfer, add a person, move this call, audio, status,
the phone system and the keypad: a title, rows with hairlines, one primary action in ink at the
bottom end (full width on a phone). On a phone it rises from the bottom over a scrim; elsewhere it
is a popover next to its control.

Motion: digits fade and slide in over 80 ms; the Call button scales to 0.97 while pressed; sheets
move in over 160 ms, ease out; an on-state fills in 120 ms. With reduced motion all of it is
instant and the ringing pulse stops.

Never: dot separators between attributes (write "Missed, 030 23125 234"), headings that repeat the
tab's name (pages carry a screen reader heading instead), slogans, status badges, colour for
decoration, a second strong colour next to lime, exclamation marks, emoji. Hang up is never hidden
or moved, also not while a call reconnects.

The words follow the mock-up's voice: plain, sentence case, German says du. Every sentence is a key
under `caller.` (or an older `webcaller.` key) in all 26 language files.

## Layouts

`lib/caller/viewport.svelte.ts` picks the layout from the window's width:

| Layout | Width | What it shows |
|---|---|---|
| phone | below 720 px | One page at a time and one bar at the bottom: Keypad, Calls, People, Chat, More. What is picked from a list takes the page, with Back. A call covers the screen, the bar too, and shrinks to a strip above the page. The field stands above Calls and People. |
| narrow | 720 to 1099 px | The menu at the left as icons with their names under them (84 px). |
| wide | from 1100 px | The whole menu (216 px). |

Beside the menu stand, from the top: the field with the dial pad's button, Call and, where there is a
choice, the device and the number a call goes out with; a strip when the phone is open in another tab
or cannot register; the rows of calls (`CallHost`); and the page. The page uses the whole width: a
list of a fixed width (`--np-list`: 520 px from 1500 px on, 440 px, below 1100 px 340 px; the field on
top ends on the line beside it) and at its side what is picked, whose text and rows stop at a readable width. With nothing picked the side is
empty. From 900 px on list and side stand next to each other, below that they take turns (`Split`).

A call shown large, and one that rings with no other call up, lies over the page, which stays mounted
and `inert` behind it. A call that rings while a field has the focus is a row instead and takes no
focus. No microphone (`NoMicrophone`) lies over the page the same way, so a message or a contact that
was being written is still there after it; Back and Escape lead there too. A sheet about a call (Transfer,
Add person, Keypad, Move this call) closes when another call takes that call's place.

A row's button takes the place of the time or the extension while the row is pointed at or has the
keyboard's focus; on the row that is open it stands beside it. Transfer has a place of its own, and
the place of Call stays empty during a call.

Nothing overflows from 320 px to 2560 px: below 360 px the dial pad's gaps and the call controls
shrink.

## Keyboard

`lib/caller/keyboard.ts` is the map; the layout carries it out.

| Key | Where | Does |
|---|---|---|
| 0 to 9, *, #, + | nothing has the focus | go into the field, on a phone onto the keypad |
| letters | nothing has the focus, not on a phone | go into the field |
| Backspace | keypad | delete the last character |
| Enter | the field, or nothing has the focus and something is typed | call the typed number or the chosen Call, else open the person |
| Ctrl+Enter, Cmd+Enter | the field | call the person Enter would open |
| Up, Down | the field | move through what it found |
| Right, Left | a hit is chosen | choose its Call, and back |
| Enter | a call rings large | answer (Answer has the focus) |
| 0 to 9, *, # | in a call, nothing has the focus, not on a phone | send tones |
| M, H | in a call | mute, hold |
| Escape | a sheet, the dial pad or what the field found is open | close it |
| Escape | a call rings | decline |
| Escape, Escape | in a call | the first says "Press Escape again to hang up", a second within 2 seconds hangs up |
| Ctrl+K, Cmd+K | not on a phone | go to the field |

None of these reach a call or the field while another field, a select or a sheet has the focus. The mini window
takes M, H and Escape twice too.

## Components

Everything is in `web-ui/src/lib/caller`, Svelte 5 runes, and in the component kit (`/kit`,
section "Caller (Quiet)") in every state.

| Component | What it is |
|---|---|
| `tokens.css`, `tokens.json` | The design's values; the phone apps read the JSON. `tests/unit/caller/tokens.test.ts` keeps the two equal. |
| `Glyph` | Icons: the console's Material Symbols, small drawings for the few the subset lacks |
| `Key`, `Keypad` | One 72 px key; the 3 by 4 grid with plus and delete under it (left to right in every language) |
| `TypedNumber` | The typed number with its size steps |
| `CallButton`, `Hangup`, `RoundAction`, `Pill`, `Btn` | The lime Call button, red Hang up, the 72 px Answer and Decline, the pills of panels, the plain button |
| `Control`, `KeyTip` | A 64 px round control with its on-state; the tooltip with key caps |
| `QualityBars`, `PresenceMark`, `Avatar` | Four bars (only when the call goes bad), the presence mark, initials in a hairline circle (lists, not the call screen) |
| `Row`, `Rows`, `TransferButton`, `Option`, `LineRow`, `Chips`, `SearchField` | List rows with their second button (Call, Pick up), Transfer with its menu, choices in sheets, quiet rows with a switch or chevron, a filter, a search field |
| `Split`, `ListTabs`, `ListHead`, `MorePages`, `IconBtn` | The frame of a list and its side, the words and icons above a list, the menu of the console's pages that belong to it |
| `SideMenu`, `PhoneBar`, `menu.svelte.ts` | The menu, a phone's bar, and what stands in both |
| `TopField`, `Hits`, `PadOffers`, `find.ts`, `finder.svelte.ts` | The field, what it found, redial and paste, and the search behind them |
| `PersonPage`, `PersonHistory`, `ContactForm` | The one page of a person, what happened with them, and their contact filled in in place |
| `Sheet` | The one sheet: bottom sheet or popover |
| `CallBar`, `CallPanel`, `CallRow`, `IncomingPanel`, `MiniCall` | The running call as its bar and large, a row for every other call, the incoming call, the mini window's content; plain props from `types.ts` |
| `MoveCallSheet` | The devices of "Move this call" |
| `StateScreen`, `ListState` | A screen that says one thing (no microphone, no calls yet); a list's loading and error lines |
| `DialPad`, `CallHost`, `SheetHost`, `SystemButton`, `FirstRun`, `NoMicrophone`, the lists | Containers wired to the softphone (`ui.svelte.ts`, `lib/webcaller/caller.svelte.ts`) |

## For the parts that connect later

The call components take plain props, so the parts being built next connect in a few lines in
`CallHost.svelte` (the live call) and `views.ts` (the call's view). Nothing on main has their state
yet, so the controls stay hidden until they set it.

| Part | Prop | Where it comes from | Shown as |
|---|---|---|---|
| Several devices | `CallView.movedTo: string \| null` | the device the call moved to | "Now on {device}" with Move back instead of the controls |
| Several devices | `CallFeatures.move: boolean` | the person has another device that can take the call | the round key "Move this call" |
| Several devices | `on.move(anchor)`, `on.moveBack()` in `CallHost` | open `MoveCallSheet` with `devices: MoveDevice[]` and `picked`; call the move route | the sheet; `SheetHost` keeps the kind `move` for it |
| Several devices | `caller.own.elsewhere` | a call of another device of the person | a row under the field ("In a call on your desk phone", Take it here) |
| Call quality | `CallView.quality: 'unknown' \| 'good' \| 'weak'`, `CallView.weakText` | `quality.ts` from the softphone's numbers (round trip, jitter, loss); the part may replace the thresholds there | the bars, amber with the sentence |
| Reconnecting | `CallView.reconnectingSeconds: number \| null` | today the softphone's `recovering` state, timed by `ui.recoveringSince` | "Reconnecting, 4 s", controls dimmed, Hang up live |
| Noise suppression | `Snapshot.noise_suppression`, `caller.setNoiseSuppression(on)` | the browser's suppression on the microphone, on unless the person turns it off; kept per browser (#671) | the switch row under the microphones in the Audio sheet |
| Echo cancellation | `Snapshot.echo_cancellation`, `caller.setEchoCancellation(on)` | as the noise suppression (#785) | the switch row under it, with the sentence when to switch it off |
| Video | not yet | | a round key in the grid |
| Fax | `CallFeatures.takeFax: boolean`, `on.takeFax()` | an answered call from outside, for a person with a fax box of their own | the round key "Take as fax" (`POST /api/calls/{id}/fax`) |
| Fax | `CallView.fax: { direction, box, page } \| null` | the live call data once it says a call is a fax (#1451) | the fax mark instead of the person, "Incoming fax, {box}" and the page; no controls, Hang up stays |

## The phone apps

The phone apps take the same tokens from `web-ui/src/lib/caller/tokens.json`: `color.light` and
`color.dark` (one set per theme), `type` (size, line height and use of each of the six steps),
`radius`, `space`, `size` (touch target, row, key, control, answer, avatars, call button), `shadow`
and `motion` (durations, the ease-out curve, the press scale). A change of the design is a change
of both files in one commit; the token test fails otherwise.

## The mini window

The call's small window (320 by 120) that stays on top: in Chromium through Document
Picture-in-Picture, in the desktop app as its own window that the app keeps on top at the screen's
corner and opens where it was last moved to (apps/desktop, `src/mini.ts`). Both are documents of
the caller's origin, so the page draws `MiniCall` into them (`lib/caller/mini.ts`). The call screen
shows the control "Mini window" only where one of the two exists. The window closes by itself when
the last call is over.

## The demo line

Builds with the component kit (`NEOPBX_KIT=1`) play a stand-in far end with
`/phone?demo=<scenario>` (`lib/caller/demo.ts`): idle, incoming, active, hold, waiting, two, weak,
reconnecting. The softphone, the caller and the pages are the real ones; only the SIP library is
replaced. The browser tests (`e2e/webcaller`) and the screenshots use it to reach every call state
on a server without Asterisk; other builds ignore the parameter.
