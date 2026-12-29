# The call flow editor

The editor under **Admin › Incoming calls › Call flows** is where a person says what happens to a
call. This page says who it is for, why it looks and works as it does, and how it is built. How
flows run is in [call-flows.md](call-flows.md); the menus are in [ivr.md](ivr.md).

## Who it is for

- **The office manager** wants "outside office hours, say we are closed and take a message",
  done in a minute, without learning a word of the tool. They pick "Closed hours" from what
  should happen, see the flow as four sentences, change the mail address in the one place it is
  wrong, try it with the office closed and publish.
- **The integrator** wants a flow that asks for a customer number, looks it up over HTTP,
  branches on the answer, reads out a balance, offers a callback and writes the result to a
  CRM. They need variables, expressions, secrets, error paths, a try-out with made-up answers,
  versions and an export they can keep in git.

Both use the same page. Neither reads a manual: every word on the page says what happens to a
caller, and every setting the step does not need is folded away.

## The form: one map

**The map is the flow, and everything is done on it.** It reads from top to bottom, the ways of a
step side by side. Each step says what it does in words, with its settings in the sentence ("Put
the call through to Support line (600)"); each line says when it is taken ("Presses 1", "No key",
"Closed, Break or Holiday"). Ids, ports and component names never show.

- **Nobody has to place a step, and everybody may.** `layout.ts` works out where everything stands
  from the flow alone. A step dragged onto free room stays where it is dropped, and what follows it
  comes along; **Back to its place** in its menu puts it back, **Tidy up** every step. The step a person works on stays where it is on the
  screen while the flow changes around it.
- **The steps are beside the flow**, to drag onto it: onto a + or a row of the list to put the step
  on that line, onto free room of the map to leave it there and connect it later. A click takes a
  step up, and the next click on a + puts it there. The button before the flow's name hides them.
- **A + on every line and at every open end** opens the step picker right there, the common steps
  first. The new step is connected at once, and what came after it follows each of its ways. A way
  that leads nowhere ends in a visible **Add step**.
- **The settings are docked at the side** and only there while a step is selected: what the step
  needs to work, the rest under **More settings**. The map changes while a person types.
- **The editor fills the window**: one bar, then the map. Everything about the flow as a whole is
  under **More**.
- **The same flow as a list** is what a phone shows first and what a screen reader hears. It is no
  second editor: the list and the map are two drawings of the same rows and share the selection,
  the settings, the picker, the step's menu, the keys and every edit. In the page's own structure
  the map *is* that list, with its rows laid out in two dimensions. The list numbers the steps, so a
  way that goes on at a step further down says which one on its own line ("Otherwise → 8 Put the call
  through to 200"); a line down the side shows which ways belong to which step.

What was considered and not taken:

| Option | Why not |
|---|---|
| A canvas where every step has to be placed and every wire drawn | Placing and connecting is work that says nothing about the call. Placing is an offer instead: the flow is in order without it, and a step put elsewhere keeps its distance from its own place while the flow changes |
| The story beside the map as a second editor | Two ways to add, connect and set the same step; every change had to be learned and built twice |
| A form per step type | A path spread over pages shows nowhere whole |
| A graph or layout library | See [The layout](#the-layout) |
| Lines drawn all the way back for a retry | In a long flow such a line crosses the whole map. The way ends in a mark that names the step ("Back to: Ask for a key"); a click goes there |

## The layout

`lanes.ts` finds the flow's shape and `layout.ts` turns it into places. Both are plain functions on
the document, without DOM.

- **Lanes.** A line is one way of a step, or several that belong together and lead to the same
  place: a mail that goes on whether it was sent or not, office hours that are closed, on a break or
  on a holiday. Each key of a menu, each branch of a condition and the main way of a step always
  keep a line of their own.
- **Where a step hangs.** A step only one line reaches stands under that line. A step several lines
  reach stands under the step where the ways to it part (its dominator), below all the ways that
  lead to it, so ways that meet again join in sight of where they parted.
- **Blocks.** A step with all that hangs under it is a block. Its ways stand in columns; a line that
  leaves the block goes straight down through room the block keeps free. Lines change their column
  only in the channel above a row of joined steps, each at a height of its own. So nothing overlaps
  and no line runs through a step, by construction and not by trying.
- **Steps no call reaches** stand beside the flow under a heading.

No library is used. Of the layout libraries, dagre places any graph and moves steps around when one
is added, and elkjs is more than a megabyte with a licence that needs care next to the AGPL. The flows here
start at one step and mostly branch and join, which `layout.ts` uses to keep the
order of the keys and the picture calm. A flow of 300 steps, the maximum, is laid out in a few
milliseconds.

- **Steps placed by hand.** A step a person put elsewhere has an `offset` in the document: how far it
  stands from its own place, in map units, at most 100,000 each way. Nothing else is stored, so a step
  added above still moves everything below it. `placed.ts` moves the step, what hangs under it and
  their lines; a line whose two ends moved apart finds a new way, and only there can lines cross or
  run behind a step. A step moved onto a line loses its `offset`. Where a step stands is no change to
  publish.

The document also keeps `x` and `y` for each step, from a former canvas. The editor ignores them and
writes them back as they are.

## What a person does

| | Mouse | Keyboard | Touch |
|---|---|---|---|
| Add a step | + on a line | + on a step, or go to the + with the arrows and press Enter | tap the + |
| Open its settings | click | Enter | tap |
| Add a step from the sidebar | drag it onto a + or free room, or click it and then a + | Enter on it, then the arrows and Enter | on a wide screen: tap it, then a + |
| Place it by hand | drag it onto free room | Shift and the arrows | |
| Move it to another line | drag it onto a +, also past the steps that follow it; Escape takes the drag back | M, then the arrows and Enter | Move in the step's menu, then tap a + |
| Send a line to another step | drag the line onto the step | **Go on at another step** in the picker | the same |
| Copy, cut, paste, duplicate, remove | right-click | Ctrl+C, X, V, D, Delete | the step's menu |
| Look around | the wheel zooms, drag the background | the arrows; Ctrl+0 shows the whole flow | one finger, two fingers |
| Undo, redo, save, search | the bar and More | Ctrl+Z, Y, S, F | the bar and More |

What goes along with a step that is moved, copied or removed: a step with one way on goes alone,
and what is left joins. A step whose ways part takes what follows only from it. The editor asks
first when more than the step goes, or when ways of several other steps would lead nowhere.

**The new step already knows what the flow knows.** Office hours are the department's own, a
recording has a variable to be kept in, a mail after a recording has the message attached and a
subject and text. The first setting that is still empty has the keyboard.

**What a step says is typed as it should be heard.** The prompts the server has recordings of are
offered by their words; anything else is spoken by text to speech. **Conditions** are built from a
value, a comparison and what to compare with (`condition.ts`); the expression can be written
instead, and one that is more than such parts is never rewritten.

**A flow that starts empty** asks "What should happen when someone calls?" with the common steps
and the ready flows. A ready flow takes the department's office hours and leaves only what nobody
else can know, which the check names at the step.

Counted for "closed hours: say we are closed, take a message, mail it" from an empty flow, ready to
publish: 16 clicks and picks and 39 characters typed, no line dragged. The editor before this one
took 51 clicks, picks and fields and 142 characters.

## Problems

The server checks the draft half a second after each change. A problem shows as a mark on the step
and in words at the exact setting in the panel; a way that leads nowhere shows at its open end; what
is about the whole flow shows at the start. The count in the bar goes from one to the next and puts
the keyboard there. Loops name their steps by what they do.

## Trying it

**Try it** plays the flow beside the map against the simulated phone system the engine tests use.
The person is the caller: they hear what the flow says line by line, press keys on a keypad, speak
or stay silent at a recording. Office hours, a queue, a lookup, an extension's state and another
system's answer are asked when the call reaches that step. The map marks the way the call took,
shows where it stands and follows it. **Back** takes the last answer back.

The server takes a whole script and answers with the whole call. `try.ts` reruns the call with the
longer script after each answer and shows the part up to the first question nobody has answered; the
same script always gives the same call. The server tries the saved draft, so **Try it** saves first.

Because each answer runs the call again from its start, requests to other systems are never sent while
playing. At the end **Send the requests for real** runs the same call once more, in one go, with real
requests. A flow this one runs asks its own questions; the map shows only the flow tried.

**Call my phone with the draft** (More) rings the person's own phone. Drafts, versions, what the
draft changes in words (in the publish dialog), rollback and the figures of real calls on the map's
steps and lines are in [call-flows.md](call-flows.md).

## How others do it

From the public documentation and pictures of each product:

| Product | Form | Where it is hard |
|---|---|---|
| 3CX Call Flow Designer | A Windows program; a vertical sequence of components with branches as columns; projects are compiled and uploaded | A separate install, a build step before every change goes live, C# for anything the components lack; no test without a phone |
| Twilio Studio | A free canvas of widgets with wires; Liquid templates; revisions and a publish step; execution logs per call | Wires everywhere once a flow grows; the logs explain a call after it happened, there is no try-out before |
| Amazon Connect | A free canvas; every block has an error branch; save and publish; logs to CloudWatch | Very many blocks with jargon names; error branches double the wires; testing needs a phone number and the logs service |
| Genesys Cloud Architect | Tasks of actions in a vertical list, each action folds; reusable tasks; validation that jumps to the action; debug by calling the flow | The power is there, but the vocabulary (tasks, states, common modules, expressions) needs training |
| Aircall Smartflows | A vertical tree: widgets one under the other, branches side by side, a + on every line to insert, copy and paste, undo, warnings for branches without steps | Few widgets (audio, ring to, voicemail, time rule, menu); no variables or lookups beyond one API widget |
| Dialpad, RingCentral, Zoom Phone, Talkdesk | Forms for menus and hours (Dialpad, RingCentral, Zoom Phone's auto receptionist); a canvas for the contact centre editions (Talkdesk Studio, Zoom Contact Center) | Two tools for one job: the simple one cannot grow, the canvas one is a different product |
| FreePBX | Separate modules (IVR, time conditions, call flow control, dynamic routes, custom destinations) linked by destination selects | A path is spread over five pages; nothing shows it whole |

The lesson: people read a vertical tree (Aircall, Genesys) without training, and a free canvas
(Twilio, Amazon, Talkdesk) makes the simple case as hard as the complex one. The editor is the
vertical tree with every component and with ways that may meet again anywhere.

## Everything a flow can do

"Today" is what the runtime had when this list was made, "Adds" what was added to it since. The
sentence is how the step reads on the map.

| What | The best of the others | NeoPBX today | Adds | The sentence |
|---|---|---|---|---|
| Answer | Implicit or a block (Amazon, Twilio) | Implicit at the first prompt | | (none: the first step that speaks answers) |
| Play a prompt | Every product | Catalogue prompts with placeholders, text to speech, own recordings of the call | (2) Pick a prompt by what it says; text to speech in the flow's language | Say "We are closed right now." |
| Upload a sound for a flow | 3CX, Twilio, Amazon | Prompt sets: a recording per prompt in Settings | (2) Upload links to the prompt set page | Say "Welcome" (recorded) |
| Menu by key | Every product | Keys, timeout, repeats, wrong keys | (2) Each key's way named by what it does | Ask for a key: 1 Sales, 2 Support |
| Menu by speech | Genesys, Amazon (Lex), Twilio (Gather speech) | Speech input to text, branch with a condition | (2) "Ask a question" with answers to match as its ways | Ask "Sales or support?" and listen |
| Collect digits | Every product | Fewest and most digits, stop key, timeouts, check, retries | | Ask for 4 to 10 digits, as order |
| Collect speech | Genesys, Amazon, Twilio | Speech input | | Listen to the caller, as reason |
| Validation and retries | Genesys, Amazon | Check expression and repeats | | (part of the sentence: "checked by …") |
| Time and date | Every product | Weekdays, times, dates, numbers dialled | | Check the time: Mon to Fri 08:00 to 18:00 |
| Office hours and holidays | 3CX V20, Zoom, Dialpad | The company's office hours with open, closed, break, holiday | (2) Default to the department's hours; one way for "closed, break or holiday" unless split | Check the office hours "Head office" |
| The caller's number, the number dialled, what was entered, variables | Every product | Conditions in the expression language | (2) Condition builder: "If caller's number starts with +4930" without typing an expression; expressions stay for the integrator | If the caller's number starts with +49 30 |
| Queue state, agents available, wait time | Amazon, Genesys, 3CX (queue status) | Not in flows (#544) | (3) "Check the queue": agents free, callers waiting, longest wait | Check the queue "Support": if nobody is free |
| How long the caller has waited | Amazon, Genesys | Not in flows | (3) `call.seconds` in expressions | If the call has waited more than 2 minutes |
| The caller's language | Genesys, Amazon | `call.language` in expressions | (3) "Set the language" step | Speak German from here |
| Lookups | 3CX (CRM lookup), Twilio (functions) | HTTP request with values from JSON; the company phonebook | (3) The server's lookup providers, not only the phonebook | Look up the caller in the phonebook |
| Set and compute variables | Every product | Set with expressions | (2) Variables are made where a step needs one | Set tries to tries + 1 |
| Ask another system over HTTP | Twilio, Amazon (Lambda), Genesys (data actions), 3CX | GET to DELETE, headers, body, secrets bound to a host, the SSRF guard, values from the answer | | Ask shop.example for the order, keep state |
| Put the call through | Every product | Any destination (person, ring group, queue, menu, voicemail, another flow, conference, fax, paging, route point) or a number | (3) Queue with priority and skills for this call | Put the call through to Support queue |
| Voicemail of a person or a shared box | Every product | As destinations | | Send the call to the voicemail of Lea Brandt |
| Another flow, with inputs and outputs | Genesys (reusable tasks, common modules), Amazon (modules) | Transfer to a flow; no inputs and outputs | (3) Sub-flows: "Run the flow X with order and come back with state" | Run "Customer check" with number, then go on |
| A meeting, a parked slot | 3CX | Conference rooms as destinations; parking not a destination | (3) Park and the parking slots as a destination | Park the call and say the slot |
| A Discord channel | | As a destination, for numbers and menus | A step with a way for each end: nobody there, not reachable, not let in, conversation over, time is up, declined, sent on from Discord; the call joins at once or rings there first | Connect the call to the Discord channel Support |
| Queue options: position and wait, callback instead of waiting, overflow | Amazon, Genesys, Aircall | In the queue's own settings ([queues.md](queues.md)) | (3) Overflow and callback per flow transfer | (settings of "Put the call through to a queue") |
| Callback | 3CX (make call), Aircall | Make call after the call | (2) Ready flow "Queue with callback" | Call +49 30 23125 017 back from 200 after the call |
| Record and stop recording the call | Amazon, Genesys | Record a message only | (3) "Start recording the call", "Stop recording" through the recording part with its rules | Start recording the call |
| Consent announcements | Aircall, Amazon | Recording rules announce on their own | (3) A consent step that branches on a key | Ask for consent to record: 1 agrees |
| Voicemail and transcription | Every product | Record a message; speech to text in speech input | (3) Transcribe the recording into a variable; attach it to the mail (#545) | Record a message and write it down as text |
| Send mail | 3CX, Twilio | Mail through the mail queue | | Mail office@fernhill.example "Message from …" |
| SMS and chat messages | Twilio, Aircall, Dialpad | Not in flows | (3) Send an SMS through the SMS part; post into a team chat channel | Text the caller "Your order has shipped" |
| Webhooks | Every product | HTTP request | (3) "Tell the webhooks" with the call's facts, through the webhook part | Tell the webhooks "order_checked" |
| Surveys after the call | Amazon, Genesys, Talkdesk | Not possible: a flow ends at the transfer | (3) A transfer whose way on after the call ends goes back into the flow; a ready flow "Survey after the call" | After the call: ask for a key 1 to 5 |
| Set caller ID and name | Amazon, Genesys, 3CX | Not in flows | (3) "Show the call as": a name prefix the answering person sees, and a caller ID for outgoing make-call | Show the call as "VIP Max" |
| Tag the call for reports | Amazon (contact attributes), Genesys (participant data) | The journal keeps the flow's path | (3) "Tag the call" with words that reports filter by | Tag the call "order line" |
| Loops and limits | Amazon (loop block), Genesys | Loop with a count; step, time, request, mail and call limits; a visit limit; the check refuses loops that never wait | (2) "Go on at" for retries; the check's loop finding shown at the step | Repeat 3 times, then … |
| Error paths for every step that can fail, and a default one | Amazon (error branch per block) | Error ports on HTTP, lookup, mail, speech; the flow's fallback for the rest | (2) The fallback shown as the flow's last story "If anything goes wrong" | If anything goes wrong: put the call through to 200 |
| Time-outs | Every product | Per step | | (part of the sentence: "If no key in 5 seconds") |
| Hang up | Every product | Hang up after prompts | | Say "Goodbye" and hang up |
| Log for the trace | Twilio (functions log), Genesys | Log step | | Write "checked {{order}}" into the log |
| Extension state | 3CX (queue extension status) | Extension status into a variable | | Check what 200 is doing, as status |

## Where it lives

One place: the **Call flows** tab of **Incoming calls**. Every number's path that uses a flow
links to it from its readable line. The menus (IVR) and the simple paths of a number stay as they
are for the people who use them. When someone needs more than a menu can do, the menu's page
offers "Turn into a call flow": the menu becomes a flow with the same greeting, keys,
destinations and office hours, gets a new number, and the numbers that pointed at the menu can
be moved to the flow in the same step. The menu stays until someone deletes it, so nothing that
exists breaks.

## What Asterisk cannot do

- Speech recognition while a prompt plays ("barge-in" by voice): Asterisk has no streaming
  speech interface that NeoPBX uses; a flow listens after the prompt, as today.
- Detecting an answering machine on a make-call reliably: Asterisk's AMD application guesses
  from silence patterns; it is not offered.
- Independent branches that compete for a call's audio or decide different destinations.
  An HTTP request or lookup can play a prompt in parallel (#543): choose **Play while waiting**
  in **More settings**. One step waits for both tasks and takes one exit. To ring several
  phones at once, use a ring group.

## Tests

- `layout.test.ts`: over the order line, the ready flows, 1500 random flows and flows of 300 steps,
  nothing overlaps, no line runs through a step or lies on another step's line, and every way is
  drawn.
- `placed.test.ts`: places in older documents move nothing; what follows a placed step comes along;
  over 600 random flows with steps placed anywhere, every line leads from its step to the right one.
- `edits.test.ts`: adding, moving, removing, copying and pasting, on the order line and on random
  flows, with the check that nothing else in the document changes and no step is lost.
- `list.test.ts`, `condition.test.ts`, `try.test.ts`: the list's rows, conditions both ways, and the
  part of a tried call that is shown.
- `e2e/callflows`: the closed-hours flow from an empty flow by mouse, by keyboard alone and by touch
  at 390 px; the seeded flows drawn without overlaps and saved back unchanged; dragging steps, lines
  and steps from the sidebar; placing a step by hand and tidying up; a try; Arabic; the Flat rules in light and dark; axe in every state.
