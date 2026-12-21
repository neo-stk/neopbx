# The caller's design: Quiet

The web caller (`/phone`), the desktop app that shows it, and the phone apps share one design,
"Quiet". Type carries it: ink on the background, hairlines and generous space. Lime fills the one
button that starts or picks up a call, red only ends one, and amber appears only when a call goes
bad. Controls are large and round, and the live call always sits in the same place: the whole
screen on a phone, the right column on a desktop.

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
- Lime fill only on the button that starts or picks up a call: the dial pad's Call button, Answer,
  Hold and answer, Resume. One lime fill per view. Call buttons in lists and the desktop's side
  column are plain icons, because the dial pad's Call button is already lime.
- Buttons are words without a frame (`Btn`); only the one primary action of a sheet or page is
  filled with ink. List filters are words, the chosen one in ink and underlined. Icon buttons
  (favourite, new conversation, call) have no ring; fields keep their outline. Small lime dots mean Available and
  nothing else.
- Red fill only on what ends a call: Hang up, Decline. The record dot is the one other red.
- Amber only for a call in trouble: the quality bars and the sentence that says why.
- Flat, as the console ("Flat" in design/console/README.md): the live call is drawn on the page
  itself, without a tinted surface or a coloured bar on an edge. What marks it is its content: the
  name, the timer and the red Hang up. The other call, "Back to the call" and "In a call on your
  desk phone" are plain rows with a hairline under them.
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
- Dial pad keys 72 px. Every action of a call is a 64 px round key, a filled disc without a
  frame, with its word under it, four to a row (three below 360 px). A key that works again in a
  moment (while the call rings out or reconnects, Transfer and Add person during a second call)
  stays in its place, dimmed, so the grid never jumps; one this server or device cannot do is not
  drawn. The other call's actions (Swap, Join, Transfer, Decline, Hold and answer) are pills.
  Answer and Decline 72 px, the Call button 56 px high and as wide as the key grid, Hang up 56 px
  high and the full width of the call area.
- Touch targets at least 44 px. Rows 56 px. Radius 8 (inputs), 12 (buttons), 16 (sheets), round
  (keys, pills).
- The on-state of a control: filled with ink, icon reversed, 120 ms. Recording shows a red dot and
  its own timer in the label.

Sheets: one component (`Sheet.svelte`) for transfer, add a person, move this call, audio, status,
the phone system and the keypad: a title, rows with hairlines, one primary action in ink at the
bottom end (full width on a phone). On a phone it rises from the bottom over a scrim; elsewhere it
is a popover next to its control, and for a control in the call column it opens beside the column.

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
| phone | below 720 px | Top bar, one screen, the tab bar (Dial pad, Recent, Team, Chat, Voicemail, and Fax for someone who reads a fax box). A live call covers the screen; looking at a tab during a call shows the "Back to the call" strip. |
| split | 720 to 1099 px | The dial pad (312 px) beside one column with the tabs on top; a live call covers that column. |
| wide | from 1100 px | Dial pad (312 px), the lists with their tabs, and a 364 to 480 px column with the call, the chosen item, or the team's favourites; capped at 1600 px on very wide screens. Settings and chat take the last two columns while no call is up. Search in the top bar. |

Nothing overflows from 320 px to 2560 px: below 360 px the dial pad's gaps and the call controls
shrink.

## Keyboard

`lib/caller/keyboard.ts` is the map; the layout carries it out.

| Key | Where | Does |
|---|---|---|
| 0 to 9, *, #, + | dial pad | type the number |
| letters, space | desktop dial pad | search by name |
| Backspace | dial pad | delete the last character |
| Enter | dial pad | call the best match, or the number as typed |
| Enter | a call rings | answer (Answer has the focus) |
| 0 to 9, *, # | desktop, in a call | send tones |
| M, H | in a call | mute, hold |
| Escape | a sheet is open | close it |
| Escape | a call rings | decline |
| Escape, Escape | in a call | the first says "Press Escape again to hang up", a second within 2 seconds hangs up |
| Ctrl+K, Cmd+K | desktop | open the search; arrows move, Enter calls or opens, Escape closes |

Keys never reach the dial pad while a field, a select or a sheet has the focus. The mini window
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
| `QualityBars`, `PresenceMark`, `Avatar` | Four bars (on the call screen only when the call goes bad), the presence mark, initials in a hairline circle (lists, not the call screen) |
| `Row`, `Rows`, `Option`, `LineRow`, `Chips`, `SearchField` | List rows with hairlines, choices in sheets, quiet rows with a switch or chevron, the list filter, a search field |
| `Sheet` | The one sheet: bottom sheet or popover |
| `CallPanel`, `IncomingPanel`, `MiniCall` | The call screen, the incoming call (screen or panel), the mini window's content; plain props from `types.ts` |
| `ReturnStrip`, `DeskCallStrip`, `MoveCallSheet` | "Back to the call"; "In a call on your desk phone, take it here"; the devices of "Move this call" |
| `StateScreen`, `ListState` | A screen that says one thing (no microphone, no calls yet); a list's loading and error lines |
| `DialPad`, `CallArea`, `SheetHost`, `SearchBox`, `StatusButton`, `SystemButton`, `FirstRun`, `NoMicrophone`, the lists and details | Containers wired to the softphone (`ui.svelte.ts`, `lib/webcaller/caller.svelte.ts`) |

## For the parts that connect later

The call components take plain props, so the parts being built next connect in a few lines in
`CallArea.svelte` (the live call) and `views.ts` (the call's view). Nothing on main has their state
yet, so the controls stay hidden until they set it.

| Part | Prop | Where it comes from | Shown as |
|---|---|---|---|
| Several devices | `CallView.movedTo: string \| null` | the device the call moved to | "Now on {device}" with Move back instead of the controls |
| Several devices | `CallFeatures.move: boolean` | the person has another device that can take the call | the round key "Move this call" |
| Several devices | `on.move(anchor)`, `on.moveBack()` in `CallArea` | open `MoveCallSheet` with `devices: MoveDevice[]` and `picked`; call the move route | the sheet; `SheetHost` keeps the kind `move` for it |
| Several devices | `DeskCallStrip` props `device`, `name`, `busy`, `ontake` | a call of another device of the person | the strip above the screen ("In a call on your desk phone, take it here") |
| Call quality | `CallView.quality: 'unknown' \| 'good' \| 'weak'`, `CallView.weakText` | `quality.ts` from the softphone's numbers (round trip, jitter, loss); the part may replace the thresholds there | the bars, amber with the sentence |
| Reconnecting | `CallView.reconnectingSeconds: number \| null` | today the softphone's `recovering` state, timed by `ui.recoveringSince` | "Reconnecting, 4 s", controls dimmed, Hang up live |
| Noise suppression | `Snapshot.noise_suppression`, `caller.setNoiseSuppression(on)` | the browser's suppression on the microphone, on unless the person turns it off; kept per browser (#671) | the switch row under the microphones in the Audio sheet |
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
