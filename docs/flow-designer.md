# The call flow designer: the plan

This is the plan for the call flow designer under **Admin › Incoming calls › Call flows**. It
says who the designer is for, the form it takes, what a flow can do, what makes it simple, how
a flow is tried before it is live, where it lives and what the engine needs for it. How flows
work today is in [call-flows.md](call-flows.md); the menus are in [ivr.md](ivr.md).

## What the designer is like today

I used the designer on main on a seeded test stack: I built the closed-hours flow (office hours,
then the office, or a message that goes out by mail) from a blank flow, and opened the seeded
order line (680) and the menu (682). The runtime behind it is complete and well tested: a
checked document, drafts and versions, secrets bound to a host, a debugger on the simulated
phone system. The designer in front of it is where people get stuck:

- **The canvas comes first.** New steps land under the selected one and wires cross as soon as
  a menu has three keys. The order a call takes is not visible; the outline view shows it, but
  as a second tab.
- **Connecting is the main work.** The closed-hours flow has 7 steps and 10 connections. Each
  connection is a select in the side panel that lists every step by its internal id
  (`record`, `record_2`). Nothing connects itself when a step is added after another.
- **Prompts are typed as catalogue keys** (`hours.closed`). Nobody who has not read the
  catalogue knows them, and the field does not say what the caller will hear.
- **Variables live in another sheet.** Recording a message needs a variable, and the variable
  must be made first under More › Flow settings, then picked in the step.
- **Every setting is on screen at once.** A menu shows timeouts, repeats, wrong-key counts and
  a variable before the person has said which keys it has.
- **Problems are listed under the canvas**, apart from the step they are about, in the
  server's words for the field ("prompts.0.vars").
- **The test run is a form of its own**: keys as one line per wait, HTTP answers as raw JSON.
  It says what happened as a table of events, not as what the caller heard.
- **Nothing says what changed** between two versions; a version is a number and a note.
- **The ready flows are three**, and the closed-hours one uses fixed times instead of the
  company's office hours, so it is wrong for everyone who has office hours set.

Counted for the closed-hours flow from a blank flow: 51 clicks, picks and fields, 142 characters
typed, one extra sheet for the variable and three catalogue keys typed from memory. At the end
the draft had a problem on the hang-up step (an empty thing to say, left by "Add something to
say"), which showed in the list under the canvas, and the canvas had seven wires crossing
between four steps. The ready flow "Messages after hours" takes 7 actions, but it checks fixed
times (Monday to Friday, 08:00 to 18:00) instead of the company's office hours and mails an
example address, and neither shows until someone opens those two steps.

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

The lesson: the vertical tree (Aircall, Genesys) is what people read without training, and
the free canvas (Twilio, Amazon, Talkdesk) is what people use when they need power. Nobody has
both in one form. The tree products stop at a handful of widgets; the canvas products make the
simple case as hard as the complex one.

## Who it is for

- **The office manager** wants "outside office hours, say we are closed and take a message",
  done in a minute, without learning a word of the tool. They pick "Closed hours" from what
  should happen, see the flow as four sentences, change the mail address in the one place it is
  wrong, try it with "a call at 22:00" and publish.
- **The integrator** wants a flow that asks for a customer number, looks it up over HTTP,
  branches on the answer, reads out a balance, offers a callback and writes the result to a
  CRM. They need variables, expressions, secrets, error paths, a try-out with made-up answers,
  versions and an export they can keep in git.

Both use the same page. Neither reads a manual: every word on the page says what happens to a
caller, and every setting the step does not need is folded away.

## The form: the flow as a story

**Decision: a flow reads from top to bottom like a story.** Each step is one sentence in plain
words with its settings filled in:

```
When someone calls
  Check the office hours "Head office"
    When open
      Put the call through to Sales queue (600)
    When closed, on a break or a holiday
      Say "We are closed right now. Please leave a message after the tone."
      Record a message, up to 2 minutes, as message
        If something was recorded
          Mail it to office@fernhill.example: "Message from {{caller.number}}"
          Say "Thank you, goodbye." and hang up
        If nothing was recorded
          Go on at "Say Thank you, goodbye."
```

- **A step with one way on** is followed by the next sentence at the same depth. A step with
  several ways on (a menu's keys, a condition's branches, office hours, an answer that can
  fail) shows each way as an indented story of its own, headed by when it is taken ("If they
  press 1", "If no key in 5 seconds", "If the request fails"). Branches fold.
- **Ways that meet again** (two keys that end at the same goodbye, a retry that goes back to the
  menu) are written once, where a call meets them first; every other way that leads there says
  "Go on at …" with a link to it. The whole flow stays a tree a person can read aloud.
- **A way that leads nowhere** shows as a row "Nothing happens yet" with a problem mark and an
  Add step button at its place. The call would hang up there, and the row says so.
- **Adding a step** is a button at the end of every story and between any two sentences. It
  asks "What should happen?" with the steps in plain words ("Say something", "Ask for a key",
  "Put the call through", "Check the office hours", "Ask another system") and a search. A new
  step is connected at once: it takes the place where Add was pressed, and what came after it
  follows its first way on.
- **Choosing a sentence** opens its settings under it, in place: the few that make the step
  work first, the rest under "More settings". Nothing opens at the side, so it works at 390 wide
  as at 1440.
- **By keyboard:** the story is a tree. Up and Down go from sentence to sentence, Left and Right
  fold and unfold a branch, Enter opens the settings, Delete removes, Ctrl+C, Ctrl+X, Ctrl+V copy,
  cut and paste a step with everything that follows only from it, Ctrl+Z and Ctrl+Y undo and redo,
  Ctrl+F searches. A screen reader reads each sentence as it is written.

**A second view, the map.** The story shows every step and every way on, so the canvas is no
longer needed for any job. It stays as a second tab for one thing the story cannot show at a
glance: where many ways meet (a flow that sends five branches back to one menu reads as five
"Go on at" lines; the map shows the five wires). The map is the existing canvas, unchanged, and
edits the same document.

Options I rejected:

| Option | Why not |
|---|---|
| A better canvas (auto layout, snapping wires) | The order a call takes is still not visible, a phone cannot show it, and keyboard and screen reader use stay second class. Every product that has a canvas also needs a "logs" view to explain what happened, because the canvas does not tell the story. |
| A form per step type, like FreePBX | A path spread over pages is what the owner's readable lines in Incoming calls replaced. |
| A text language (a script the person types) | The integrator would like it, the office manager would not start. The export of the document stays for the integrator who wants files in git. |
| Two designers, simple and advanced | Two tools for one job is where Dialpad, RingCentral and Zoom end up: the simple flow cannot grow into the complex one. The story starts simple and grows by folding, not by switching tools. |

The document format does not change. A step's place on the map (`x`, `y`) is kept as it is, and
the story is drawn from the nodes and edges, so every flow that exists opens in the story and
saves back as the same document.

## Everything a flow can do

"Today" is what the runtime runs on main. "Adds" is what this plan builds; the part in which it
comes is in brackets (2 is the designer, 3 the engine, 4 trying and figures). The sentence is how
the step reads in the story.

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
| A Discord channel | | When the Discord bridge is on main (#901) as its destination kind | (3) Its destination in the picker | Put the call through to the Discord channel |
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

## What makes it dead simple

- **Start from "what should happen?"** Adding a flow asks what it is for, in plain words, with
  ready flows to pick and change: closed hours, menu, queue with callback, holiday, customer
  lookup, order status, survey after the call (once the engine has it). A ready flow takes the
  department's office hours where it checks them, and leaves only what nobody else can know (where
  the calls go, a mail address) to choose, named at the step.
- **Defaults everywhere.** A step works the moment it is added: a menu has keys 1 and 2, a
  question waits 5 seconds and asks twice, a recording has a beep and stops on silence. The
  variables a step keeps something in are made when the step is added, with a name that says
  what they hold (`message`, `order`), and can be renamed in place.
- **Problems at the step, in plain words, before saving.** The server's check runs half a
  second after each change; each problem shows as a mark and one sentence under the step it is
  about, and the step opens on the setting it names. The check already finds: a way that ends
  nowhere, a step no call reaches, a missing or unknown sound, a transfer to something that
  does not exist or is out of the department's reach, office hours that do not exist, a loop
  without an end, a secret the flow does not have, wrong expressions with the place of the
  mistake. A menu key twice cannot happen in the story: keys are a set.
- **Undo and redo** of every change, by button and keyboard.
- **Copy and paste** of a step with everything that follows only from it, within a flow and
  between flows (the clipboard holds the steps as JSON, so it also works between two browser
  windows and two servers).
- **Search inside a flow**: finds sentences, prompts, numbers and variables, unfolds the
  branch and goes to the step.
- **No setting the step does not need.** "More settings" holds timeouts, repeats, limits,
  variables of the answer and the like, closed until opened.

## Try it before it is live

- **Try it** plays the flow without a phone, against the simulated phone system the engine tests
  use. The person says who calls (a number), when (a time of day and a date), which keys they
  press, what the office hours say, what each HTTP request and lookup answers. The story marks
  the path the call took, step by step, and lists what the caller would hear, in order, as
  sentences. A step-by-step mode goes forward one step at a time. Nothing reaches a phone, a
  provider or a mail server; HTTP requests go out only when asked to, through the same guard.
- **Call it from your own extension** before any outside caller reaches it: a flow's draft can
  be called from the extensions an admin lists as testers, by dialling the flow's number with a
  prefix. Outside callers and every other extension keep reaching the published version.
- **Drafts and published versions**, as today. Saving the draft never changes what calls run.
- **What changed, in words**: between the draft and the published version, and between any two
  versions, as sentences ("Added: Say …", "Changed: Ask for a key: 1 Sales, 2 Support, 3
  Accounting", "Removed: …").
- **Going back** to a version, as today: publish it again or copy it into the draft.
- **Who published what when**, as today in the versions list and the audit log.
- **Figures of real calls**: per step how many calls came through in the last 7 or 30 days, and
  per way on how many took it; where calls left the flow (hung up, transferred, failed). The
  journal already keeps each call's path through the flow; the figures are counted from it.
  The figures follow the flow: after it moves to another department, the people there see its
  whole history, also the calls from before the move.

## Where it lives

One place: the **Call flows** tab of **Incoming calls**. Every number's path that uses a flow
links to it from its readable line. The menus (IVR) and the simple paths of a number stay as they
are for the people who use them. When someone needs more than a menu can do, the menu's page
offers "Turn into a call flow": the menu becomes a flow with the same greeting, keys,
destinations and office hours, gets a new number, and the numbers that pointed at the menu can
be moved to the flow in the same step. The menu stays until someone deletes it, so nothing that
exists breaks.

## What it costs in the engine

The designer (part 2) needs nothing new from the engine. The additions of part 3 each come
with a component, its sentence, its check, a unit test on the fake Asterisk, and a phone farm
call through the real Asterisk that takes the path the story says, for each way on. The order
is by how often a flow needs them:

1. Set the language, tag the call, check the queue (agents free, callers waiting, longest wait)
   and `call.seconds`: engine state that exists already, read into the flow.
2. Sub-flows with inputs and outputs: a call stack in the interpreter, with the visit limit
   counting each entry.
3. A way on after a transfer ends (for surveys and callbacks after the call): the engine hands
   the caller back to the flow when the other side hangs up first.
4. Start and stop recording the call, and consent: through the recording part.
5. SMS, chat and webhook steps: through their parts' queues, so a slow provider never holds a
   call.
6. Lookup providers in flows: through the lookup part's providers with their own guard.
7. Calling a draft from a tester's extension: the resolver picks the draft for those callers.
8. Figures per step: a count over the journal's flow segments.

What Asterisk as it is cannot do:

- Speech recognition while a prompt plays ("barge-in" by voice): Asterisk has no streaming
  speech interface that NeoPBX uses; a flow listens after the prompt, as today.
- Detecting an answering machine on a make-call reliably: Asterisk's AMD application guesses
  from silence patterns; it is not offered.
- Independent branches that compete for a call's audio or decide different destinations.
  An HTTP request or lookup can play a prompt in parallel (#543): choose **Play while waiting**
  in **More settings**. One step waits for both tasks and takes one exit. To ring several
  phones at once, use a ring group.

## Tests

- Every ready flow and every flow of the sample company opens in the story and saves back as
  the same document (a unit test over the documents, and a browser test that saves the seeded
  flows).
- The story's model is plain TypeScript without a page: drawing the story from a document,
  adding, removing, moving, copying and pasting steps, "Go on at" for ways that meet; unit tests
  for each, including that an edit changes nothing else in the document.
- Browser tests make the closed-hours flow from the ready flow and from a blank flow by keyboard
  alone at 390 wide, try it, publish it, and check the accessibility rules.
- Engine additions are tested as in [call-tests.md](call-tests.md): the fake Asterisk for the
  logic, the phone farm through the real Asterisk for each way on.
