# Webhooks

A webhook sends what happens on the phone system to another system: each event it subscribes to
arrives at its address as a signed HTTP POST. This page is the contract for receivers and describes
the console page, the routes, the commands and the tests. The docs pages for people who run NeoPBX
are written from it.

The code:

| Where | What |
|---|---|
| `neopbx-server/webhooks` | The catalogue, the queue, deliveries, signing, retries, pausing, the bridge from the event bus |
| `neopbx-server/console/routes/webhooks` | The routes |
| `web-ui/src/routes/(console)/admin/settings/integrations` | The Integrations page with the delivery log |
| `web-ui/src/routes/(console)/admin/settings/integrations/ApiPart.svelte` | The API part with the event catalogue |

## What a webhook is

| Member | What it holds |
|---|---|
| `name` | 1 to 80 characters |
| `url` | Where the deliveries go: an `http` or `https` URL without a user name or a fragment |
| `events` | The event types it gets, from the catalogue below; at least one |
| `department_id` | The department whose events it gets; empty for every department |
| `allowed_networks` | Private networks the address may lie in, like `10.20.0.0/16`; up to 20 |
| `enabled` | Whether it gets deliveries |
| `send_sentiment` | Whether `call.record` carries the [mood score](#the-mood-score) of a recorded call; off by default |
| `paused_reason` | Why the server paused it: `failures` or `gone`; empty otherwise |

A webhook of a department gets only the events of that department: a call's department is its
caller's extension's, or the DID's for a call from outside, and stays that when the call is
transferred to another department, in every event and in the call log; a device's and an extension's
are their own; an audit entry's is the department the change happened in. Events of the whole server (trunks,
the link to Asterisk) reach only webhooks of every department.

Webhooks are server settings. Seeing them needs `integration.view`, changing them
`integration.edit` (both from a system role). A change from a browser session needs a step-up
(decisions P26 and P34); an API token with the permission needs none. The test button and sending a
delivery again are no settings changes and need no step-up. Every change writes an audit entry:
`webhook.created`, `webhook.updated`, `webhook.deleted`, `webhook.secret_rotated`, `webhook.tested`,
`webhook.redelivered`, and `webhook.paused` when the server pauses one.

The events carry people's data, so the integration permission is not enough for them (decision
P130). One check decides who may see and send them, from an event's type and the department it came
from (decision P151b). For the events a webhook carries, that department is the webhook's: a
webhook of every department needs the permission from the system role, one of a department needs
it there. For a delivery, it is the department of the delivery's own event, whichever department
the webhook is in now.

| Events | Permission |
|---|---|
| Calls (`call.*`), route points (`route_point.offered`) | `call.view` |
| Devices, trunks, presence, queues | `device.view`, `trunk.view`, `presence.view`, `queue.view` |
| Voicemail, fax | `voicemail.view`, `fax.view` |
| Listen in (`supervision.started`) | `call.listen` |
| Chat (`chat.conversation_started`, `chat.message_received`) | `chat.edit` |
| Reports (`report.sent`) | `report.schedule` |
| Accounts | `account.view` |
| Security (sign-ins, tokens), audit entries | `audit.view` |
| The link to Asterisk, `webhook.paused`, `webhook.test` | none |

`call.record` names the call's recordings by their IDs only. An ID grants nothing: playing or
fetching a recording needs `recording.view` over its department, or one's own extension in the call
([recording.md](recording.md)), so the event needs `call.view` alone.

### The mood score

Recorded calls can have a mood score from 1 to 5 ([speech.md](speech.md#sentiment-score)). With
`send_sentiment` on, `call.record` has it as `sentiment_score`. It is personal data, and a delivery
takes it off the server, so it is off by default and the console says so next to the switch.

- The score is made after the call, from the transcript of its recording. The event of a call that
  may still get one waits for it, 15 minutes at most, also across a restart, and then goes without.
  It waits for this webhook alone: the others get the event at once, and `call.ended` is never late.
- A call without a score has no `sentiment_score`, not `null` or 0. That holds for every emergency
  call, call that may be the emergency service calling back, call to a help line and call on which someone objected to being recorded, and for a message
  left in a call flow, which is not scored.
- Only recordings of the departments the webhook reaches count, whichever department the call is of.
- The score is read at each try and never stored with the event. Switching `send_sentiment` off stops
  it for the deliveries that wait, and a delivery sent again after its recording is gone has none.
- The delivery log keeps the body without the score and leaves out the signature, which is of the body
  that was sent, and an answer that repeats `sentiment_score`.
- The scores go by `recording.view`, which opens the transcripts they are made of. Turning the switch
  on needs it in the webhook's department, or from the system role for a webhook of every department.
  While it is on, so do a new address, other networks, another department, switching the webhook on,
  a new secret and adding `call.record` (403 `sentiment_send_denied`). So does redelivering such a
  delivery, and reading its bodies needs it in the department of the recording. Turning it off
  needs only the integration permission.

A webhook belongs to its department, not to the person who made it: it keeps its events when that
person loses a permission, leaves the department or is deleted, and whoever has the integration
permission there may change it. What needs the permission, checked at that moment:

- A new webhook, and an event type added to one: the types it names, in its department.
- Changing where its deliveries go (address, allowed networks, department) and switching it on: every
  type it carried, in the department it was in, and every type it carries, in the department it goes
  to. Moving a webhook to another department therefore needs the permission in both, and swapping
  its events in the same request does not get around it.
- A new secret: every type it carries, in its department.
- Reading the request and answer bodies of a delivery, and redelivering it: the delivery's own event
  type, in the department that event came from.

One group is different: events about what people do (`presence`) go to a webhook only while the
person they go by may see them, `presence.view` where the webhook reaches. That is who made the
webhook, or who saved it last while they had the right. When they lose the right, are disabled or
deleted, those events stop within seconds and the webhook's other events go on; the list shows it
(`presence_stopped`). Somebody who has the right saves the webhook to send them again. For a webhook
from before this was kept, the event log names who made or changed it last; without an entry it goes
on until somebody saves it, and stops then if they may not see the events.

Without it the change answers 403 `webhook_events_not_allowed`. A new name, switching a webhook off
and the test button need only the integration permission; a test delivery carries sample data.

Deliveries that wait for a retry are dropped when the address, the allowed networks or the department
change, and when their event type leaves the webhook. Each try also checks that the webhook still
takes the event, by its type and its department, so a delivery queued just before a change is
dropped then: no delivery reaches a receiver it was not made for. The delivery log still shows
deliveries the person may not read, with their status, attempts, times and the receiver's status,
but without the bodies (`body_hidden`); the console says why and offers no redelivery for them.

## The request

```
POST /hooks HTTP/1.1
Content-Type: application/json
User-Agent: NeoPBX-Webhooks/1
X-NeoPBX-Event: call.record
X-NeoPBX-Delivery: 381
X-NeoPBX-Timestamp: 1796536443
X-NeoPBX-Signature: sha256=5b0c...e41f
```

The body is the payload:

<!-- payload:begin -->
```json
{
  "version": 1,
  "delivery_id": "381",
  "event": {
    "id": "1520",
    "type": "call.ended",
    "occurred_at": "2026-12-05T09:14:03.120Z",
    "department_id": "1",
    "data": {
      "id": "8b77f6ec61610162",
      "state": "ended",
      "direction": "internal",
      "department_id": "1",
      "trunk_id": "",
      "trunk_name": "",
      "emergency": false,
      "help_line": false,
      "on_hold": false,
      "from": {
        "extension_id": "1",
        "extension": "200",
        "name": "Clara Fernhill",
        "device_id": "1",
        "number": "",
        "trunk_id": ""
      },
      "to": {
        "extension_id": "6",
        "extension": "301",
        "name": "Ben Schulz",
        "device_id": "",
        "number": "301",
        "trunk_id": ""
      },
      "answered_by": {
        "extension_id": "6",
        "extension": "301",
        "name": "Ben Schulz",
        "device_id": "9",
        "number": "",
        "trunk_id": ""
      },
      "ringing_device_ids": [],
      "started_at": "2026-12-05T09:13:57.120Z",
      "answered_at": "2026-12-05T09:14:03.120Z",
      "ended_at": "2026-12-05T09:15:26.120Z",
      "outcome": "answered",
      "ended_by": "caller",
      "parties": [],
      "held_by": null,
      "adding": null,
      "kind": "",
      "fax": null
    }
  },
  "server": {
    "name": "Fernhill IT",
    "url": "https://pbx.example.com"
  }
}
```
<!-- payload:end -->

- `version` rises when a member is removed or renamed; added members do not raise it.
- `delivery_id` is the same for every attempt of one delivery; `event.id` is the same for every
  webhook that gets the event.
- `server.url` is the console's address (`NEOPBX_PUBLIC_URL`), empty when none is set.

### Checking the signature

`X-NeoPBX-Signature` is `sha256=` and the hex HMAC-SHA256 of the timestamp (the value of
`X-NeoPBX-Timestamp`, Unix seconds as text), a dot and the raw body, keyed with the webhook's
secret. A receiver:

1. computes the HMAC over the header's timestamp and the body as it arrived, before parsing it;
2. compares it with the header in constant time;
3. refuses a timestamp more than five minutes away from its own clock;
4. remembers the delivery ids it took in the last five minutes and refuses one it has seen
   (replay protection: an attempt that is sent again gets a new timestamp and signature, but keeps
   its delivery id).

```python
import hashlib, hmac, time

def verify(secret: str, headers: dict, body: bytes, seen: set) -> bool:
    ts = headers["X-NeoPBX-Timestamp"]
    mac = hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).hexdigest()
    if not hmac.compare_digest("sha256=" + mac, headers["X-NeoPBX-Signature"]):
        return False
    if abs(time.time() - int(ts)) > 300 or headers["X-NeoPBX-Delivery"] in seen:
        return False
    seen.add(headers["X-NeoPBX-Delivery"])
    return True
```

The secret is `whsec_` and 43 characters (32 random bytes). The server makes it, shows it once
when the webhook is made or a new secret is made (`POST /api/webhooks/{id}/secret`, the old one
stops working at once), and keeps it sealed with a key made from the server secret.

### The answer

Any 2xx answer is a success; the body is not read beyond 4 KB. A 410 Gone pauses the webhook at
once. A redirect is not followed and counts as a failure. Every other answer, a time-out (15 seconds)
or a connection that fails is a failure.

## Retries, order and pausing

A failed delivery is tried again after 30 seconds, then 1, 2, 4 minutes and so on, doubling up to 6
hours, with up to 20 % jitter either way, 12 attempts in all. A `Retry-After` answer may ask for a
longer wait (up to 6 hours). A delivery that failed 12 times stays in the log as failed and can be
sent again by hand.

Deliveries run four at a time, so a receiver can get events out of order; it sorts by
`event.occurred_at` and `event.id`. Each event carries the whole thing it is about, so the newest
event says the newest state.

A webhook that failed 20 attempts in a row over at least 6 hours is paused: it is switched off with
`paused_reason` `failures`, the deliveries that wait are cancelled, the audit log gets
`webhook.paused` and the other webhooks get the event `webhook.paused`. A burst of failures within
minutes does not pause it. Switching it on again clears its failures.

Events nobody subscribed to are not stored. Deliveries that ended are kept 30 days for the log.

## Where a webhook may connect

Every connection goes through `console/ssrfguard`, checked on the address the dialer connects to,
so a name that resolves to another address the second time is refused too: public addresses only,
and private, loopback and link-local ones only inside the webhook's allowed networks. The cloud
metadata addresses are refused always. A refused address fails the delivery at once.

## The console

**Integrations** (`/admin/settings/integrations`, `integration.view`) lists the webhooks: name and address, how many
events and for which department, whether it runs or why the server paused it, and its last delivery.
**Add webhook** (with `integration.edit`) opens a sheet with the name, the address, the department,
the events by group with a description each, the allowed networks and whether it is on; after saving
it shows the signing secret once. The row menu opens the delivery log, sends a test, edits, switches
it off or on, makes a new secret and deletes.

The delivery log lists the deliveries newest first, all or only failed or waiting ones. A delivery
shows its status, attempts, the next attempt, the receiver's status, the time it took and the error,
the request's headers and body and the answer's headers and body, and **Send again**.

**API** (`/admin/settings/integrations#api-reference`, on **Admin › Settings › Integrations and API**) lists the event catalogue with an example of each
event.

## Routes and commands

| Route | Command | Permission |
|---|---|---|
| `GET /api/event-types` | `neopbx events types` | signed in |
| `GET /api/webhooks` | `neopbx webhooks list` | integration.view |
| `POST /api/webhooks` | `neopbx webhooks create` | integration.edit and the events' permission, step-up for sessions |
| `GET /api/webhooks/{id}` | `neopbx webhooks show` | integration.view |
| `PATCH /api/webhooks/{id}` | `neopbx webhooks update` | integration.edit and the events' permission, step-up for sessions |
| `DELETE /api/webhooks/{id}` | `neopbx webhooks delete` | integration.edit, step-up for sessions |
| `POST /api/webhooks/{id}/secret` | `neopbx webhooks rotate-secret` | integration.edit and the permission over all its events, step-up for sessions |
| `POST /api/webhooks/{id}/test` | `neopbx webhooks test` | integration.edit |
| `GET /api/webhooks/{id}/deliveries` | `neopbx webhooks deliveries` | integration.view; a body needs the permission over its event, in its department |
| `GET /api/webhooks/{id}/deliveries/{delivery_id}` | `neopbx webhooks delivery` | integration.view; the bodies need the permission over its event, in its department |
| `POST /api/webhooks/{id}/deliveries/{delivery_id}/redeliver` | `neopbx webhooks redeliver` | integration.edit and the permission over the delivery's event, in its department |

```sh
neopbx webhooks create --name "Ticket system" --target https://tickets.example.com/neopbx --events call.record,signin.failed
neopbx webhooks test 2
neopbx webhooks deliveries 2 --status failed
```

## The events

Each event's `data` is one of the server's own types: the live events have the members of
[live-events.md](live-events.md), `call.record` is the journal's call of `GET /api/calls/{id}`, the
account and security events carry the audit entry of `GET /api/audit-log`. The examples below are
made from those types by the test `TestTheDocsShowTheRealPayloads`, which fails when this page and
the types differ (`go test ./webhooks -run TestTheDocsShowTheRealPayloads -update` writes them
again).

The account and security events come from the audit log: every entry is an `audit.entry`, and
`account.*` actions are also `account.created`, `account.updated`, `account.disabled`,
`account.enabled` or `account.deleted`; `auth.signed_in` is `signin.succeeded`;
`auth.sign_in_failed` and `auth.provider_sign_in_failed` are `signin.failed`; `token.created` and
`token.created_locally` are `token.created`; `token.revoked` and `token.revoked_locally` are
`token.revoked`; `voicemail.message_received` (a new message, with its box and call) is
`voicemail.received`. Entries written before the server started are not sent. An entry whose change
commits after a later entry's is sent when it commits, so these events can come out of the entries'
order. Each entry is sent once; only a server that stops between sending entries and saving how far
it got sends them again on start, with the same `data.id`.

Two more come from the audit log with a payload of their own. `report_schedule.sent` with the status
`sent` is `report.sent`: the run of a schedule, at its time or by **Send now**, whose mails went to
the mail queue, as the schedule's runs list it. A run that failed or was skipped sends none. It
names the schedule, the report, the days it covers and how many recipients it went to, never their
addresses or what the report holds. `call.monitor_started` is `supervision.started`: a listen-in,
whisper or barge that started, through the console, the API or a dial code
([supervisor.md](supervisor.md)), with the members of `GET /api/monitor/sessions`. A change of
mode or the end of a session sends none. A report's event belongs to the schedule's department, a
listen-in's to the department of the call listened to.

The chat events come from the chat itself, once the message or the conversation is saved, and only
for conversations with people outside ([chat.md](chat.md)). `chat.conversation_started` is a new
external conversation: the first SMS from a number without an open conversation, a website
visitor's first message ([live-chat.md](live-chat.md)), or an agent who starts an SMS conversation.
`chat.message_received` is each message a person outside sends, by SMS or from the website. Team
chat (direct, group and department conversations) sends nothing, since it is private between its
members. An agent's answer, an auto reply and a call flow's text send nothing either. An event
belongs to the conversation's department and needs `chat.edit` there, the permission that reads
every conversation with people outside in that department.

A chat event never carries what was written. It has no text, no file and no file name, no preview,
no name, e-mail address or IP address of the person: only the conversation's ID, its kind
(`external`) and channel (`sms` or `web`), the department, the message's ID, who sent it
(`contact` for an SMS, `visitor` for the website, `account` for an agent who started the
conversation), for an SMS the sender's number with only its last three digits (`...017`), and the
time. A receiver that needs the text reads it through the API
(`GET /api/chat/conversations/{id}/messages`) as an account that may read the conversation.

A change to an account writes one audit entry for each department the person belongs to
([accounts.md](accounts.md)). A department's webhook gets the entry of its own department; a webhook
of every department gets each of them, so one change to a person in two departments arrives there
as two events with the same action and target and different `department_id` and `id`.

A call to a help line carries `help_line: true` and no number of the help line, in the live
events and in `call.record` alike ([calling.md](calling.md#help-lines)).

<!-- events:begin -->
### Calls

#### `call.started`

A call started.

```json
{
  "id": "8b77f6ec61610162",
  "state": "routing",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": null,
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": null,
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.ringing`

A call rings at a device.

```json
{
  "id": "8b77f6ec61610162",
  "state": "ringing",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": null,
  "ringing_device_ids": [
    "9"
  ],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": null,
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.answered`

A call was answered.

```json
{
  "id": "8b77f6ec61610162",
  "state": "talking",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [
    {
      "extension_id": "1",
      "extension": "200",
      "name": "Clara Fernhill",
      "device_id": "1",
      "number": "",
      "trunk_id": ""
    },
    {
      "extension_id": "6",
      "extension": "301",
      "name": "Ben Schulz",
      "device_id": "9",
      "number": "",
      "trunk_id": ""
    }
  ],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.held`

A party put a call on hold.

```json
{
  "id": "8b77f6ec61610162",
  "state": "talking",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": true,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [
    {
      "extension_id": "1",
      "extension": "200",
      "name": "Clara Fernhill",
      "device_id": "1",
      "number": "",
      "trunk_id": ""
    },
    {
      "extension_id": "6",
      "extension": "301",
      "name": "Ben Schulz",
      "device_id": "9",
      "number": "",
      "trunk_id": ""
    }
  ],
  "held_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.resumed`

A call was taken off hold.

```json
{
  "id": "8b77f6ec61610162",
  "state": "talking",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [
    {
      "extension_id": "1",
      "extension": "200",
      "name": "Clara Fernhill",
      "device_id": "1",
      "number": "",
      "trunk_id": ""
    },
    {
      "extension_id": "6",
      "extension": "301",
      "name": "Ben Schulz",
      "device_id": "9",
      "number": "",
      "trunk_id": ""
    }
  ],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.changed`

The parties of a call changed, by a transfer or a merge.

```json
{
  "id": "8b77f6ec61610162",
  "state": "talking",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": null,
  "outcome": "",
  "ended_by": "",
  "parties": [
    {
      "extension_id": "1",
      "extension": "200",
      "name": "Clara Fernhill",
      "device_id": "1",
      "number": "",
      "trunk_id": ""
    },
    {
      "extension_id": "7",
      "extension": "302",
      "name": "Anna Weber",
      "device_id": "11",
      "number": "",
      "trunk_id": ""
    }
  ],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.transferred`

A phone transferred a call on its own.

```json
{
  "id": "8b77f6ec61610162",
  "state": "ended",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": "2026-12-05T09:15:26.120Z",
  "outcome": "answered",
  "ended_by": "caller",
  "parties": [],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.ended`

A call ended.

```json
{
  "id": "8b77f6ec61610162",
  "state": "ended",
  "direction": "internal",
  "department_id": "1",
  "trunk_id": "",
  "trunk_name": "",
  "emergency": false,
  "help_line": false,
  "on_hold": false,
  "from": {
    "extension_id": "1",
    "extension": "200",
    "name": "Clara Fernhill",
    "device_id": "1",
    "number": "",
    "trunk_id": ""
  },
  "to": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "",
    "number": "301",
    "trunk_id": ""
  },
  "answered_by": {
    "extension_id": "6",
    "extension": "301",
    "name": "Ben Schulz",
    "device_id": "9",
    "number": "",
    "trunk_id": ""
  },
  "ringing_device_ids": [],
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": "2026-12-05T09:15:26.120Z",
  "outcome": "answered",
  "ended_by": "caller",
  "parties": [],
  "held_by": null,
  "adding": null,
  "kind": "",
  "fax": null
}
```

#### `call.record`

The call log's full record of a call that ended.

```json
{
  "id": "8b77f6ec61610162",
  "department_id": "2",
  "direction": "inbound",
  "from_number": "+493023125017",
  "from_name": "",
  "from_extension_id": "",
  "from_device_id": "",
  "to_number": "+493023125000",
  "to_name": "Ben Schulz",
  "to_extension_id": "6",
  "answered_extension_id": "6",
  "answered_device_id": "9",
  "trunk_id": "1",
  "did": "+493023125000",
  "outbound_rule_id": "",
  "inbound_rule_id": "",
  "caller_id_received": "+493023125017",
  "caller_id_presented": "",
  "anonymous": false,
  "emergency": false,
  "help_line": false,
  "kind": "voice",
  "fax_box_id": "",
  "missed_as_fax": false,
  "started_at": "2026-12-05T09:13:57.120Z",
  "answered_at": "2026-12-05T09:14:03.120Z",
  "ended_at": "2026-12-05T09:15:26.120Z",
  "ring_ms": 6000,
  "talk_ms": 83000,
  "outcome": "answered",
  "ended_by": "caller",
  "cause": 16,
  "legs": [
    {
      "channel_id": "8b77f6ec61610162-1",
      "role": "caller",
      "extension_id": "",
      "device_id": "",
      "trunk_id": "1",
      "number": "+493023125017",
      "started_at": "2026-12-05T09:13:57.120Z",
      "ringing_at": null,
      "answered_at": "2026-12-05T09:14:03.120Z",
      "ended_at": "2026-12-05T09:15:26.120Z",
      "result": "hung_up",
      "cause": 16,
      "quality": null
    },
    {
      "channel_id": "8b77f6ec61610162-2",
      "role": "callee",
      "extension_id": "6",
      "device_id": "9",
      "trunk_id": "",
      "number": "",
      "started_at": "2026-12-05T09:13:57.220Z",
      "ringing_at": "2026-12-05T09:13:57.320Z",
      "answered_at": "2026-12-05T09:14:03.120Z",
      "ended_at": "2026-12-05T09:15:26.120Z",
      "result": "answered",
      "cause": 16,
      "quality": null
    }
  ],
  "segments": [
    {
      "kind": "ring",
      "extension_id": "6",
      "device_id": "",
      "trunk_id": "",
      "target_kind": "extension",
      "target_id": "6",
      "started_at": "2026-12-05T09:13:57.120Z",
      "ended_at": "2026-12-05T09:14:03.120Z",
      "duration_ms": 6000,
      "result": "answered",
      "detail": "",
      "recording_id": ""
    },
    {
      "kind": "talk",
      "extension_id": "6",
      "device_id": "9",
      "trunk_id": "",
      "target_kind": "",
      "target_id": "",
      "started_at": "2026-12-05T09:14:03.120Z",
      "ended_at": "2026-12-05T09:15:26.120Z",
      "duration_ms": 83000,
      "result": "hung_up",
      "detail": "",
      "recording_id": ""
    }
  ]
}
```

#### `call_flow.event`

A call flow's step sent an event, with the call and the variables the step names.

```json
{
  "name": "order_checked",
  "call_id": "8b77f6ec61610162",
  "flow_id": "4",
  "flow_name": "Orders",
  "caller": {
    "number": "+493023125017",
    "name": "Jana Weber"
  },
  "did": "+493023125000",
  "values": {
    "items": 3,
    "order": "48213",
    "paid": true
  }
}
```

### Devices

#### `device.registration`

A device registered or lost its registration.

```json
{
  "id": "9",
  "extension_id": "6",
  "department_id": "2",
  "registered": true
}
```

### Trunks

#### `trunk.state`

A trunk went up or down.

```json
{
  "id": "1",
  "name": "Main line",
  "state": "up",
  "registration": "Registered",
  "reachable": true,
  "since": "2026-12-05T07:14:03.120Z",
  "calls_up": 2
}
```

### Presence

#### `extension.presence`

An extension's presence changed.

```json
{
  "id": "6",
  "extension": "301",
  "department_id": "2",
  "state": "on_call",
  "ringing": false,
  "status": "available",
  "status_message": "",
  "registered_devices": 1,
  "calls": 1
}
```

### System

#### `pbx.link`

The link to Asterisk was lost or came back.

```json
{
  "connected": false
}
```

### Queues

#### `queue.changed`

A queue's waiting callers or agents changed.

```json
{
  "queue_id": "3",
  "department_id": "2",
  "waiting": 2,
  "longest_waiting_since": "2026-12-05T09:12:28.120Z",
  "agents": {
    "available": 1,
    "busy": 2,
    "logged_out": 1
  }
}
```

### Listen in

#### `supervision.started`

Someone started to listen in on a call, to whisper to the agent or to barge in.

```json
{
  "call_id": "c41a07d2e9b85f13",
  "mode": "listen",
  "supervisor": {
    "extension_id": "1",
    "number": "200",
    "name": "Clara Fernhill",
    "account_id": "1",
    "username": "clara"
  },
  "target_call_id": "8b77f6ec61610162",
  "party": {
    "extension_id": "6",
    "number": "301",
    "name": "Ben Schulz"
  },
  "source": "api",
  "started_at": "2026-12-05T09:14:03.120Z"
}
```

### Route points

#### `route_point.call_offered`

A call waits at a route point for an application.

```json
{
  "route_point_id": "1",
  "route_point_number": "250",
  "timeout_at": "2026-12-05T09:14:13.120Z",
  "call": {
    "id": "8b77f6ec61610162",
    "state": "ringing",
    "direction": "inbound",
    "department_id": "2",
    "trunk_id": "1",
    "trunk_name": "Main line",
    "emergency": false,
    "help_line": false,
    "on_hold": false,
    "from": {
      "extension_id": "",
      "extension": "",
      "name": "",
      "device_id": "",
      "number": "+493023125017",
      "trunk_id": "1"
    },
    "to": {
      "extension_id": "",
      "extension": "",
      "name": "",
      "device_id": "",
      "number": "250",
      "trunk_id": ""
    },
    "answered_by": null,
    "ringing_device_ids": [],
    "started_at": "2026-12-05T09:13:57.120Z",
    "answered_at": null,
    "ended_at": null,
    "outcome": "",
    "ended_by": "",
    "parties": [],
    "held_by": null,
    "adding": null,
    "kind": "",
    "fax": null
  }
}
```

### Voicemail

#### `voicemail.received`

A new voicemail message arrived.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": null,
  "actor_name": "",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "system",
  "ip": "",
  "action": "voicemail.message_received",
  "target_type": "voicemail_box",
  "target_id": "6",
  "department_id": "2",
  "details": {
    "call_id": "8b77f6ec61610162",
    "duration_ms": 21400,
    "mailed": true
  }
}
```

### Recordings

#### `recording.ready`

A recording is ready to play.

```json
{
  "recording_id": "5be0cd19137e2179",
  "call_id": "8b77f6ec61610162",
  "conference_room_id": "",
  "direction": "inbound",
  "help_line": false,
  "from": {
    "number": "+493023125017",
    "name": "Jana Weber",
    "extension_id": ""
  },
  "to": {
    "number": "+493023125000",
    "name": "Ben Schulz",
    "extension_id": "6"
  },
  "reason": "rule",
  "started_at": "2026-12-05T09:14:03.120Z",
  "ended_at": "2026-12-05T09:15:26.120Z",
  "duration_ms": 83000
}
```

### Fax

#### `fax.received`

A fax arrived.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "in",
  "status": "received",
  "remote_number": "+493023125950",
  "remote_name": "",
  "remote_station_id": "+49 30 23125950",
  "subject": "",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "",
  "detail": "",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 0,
  "max_attempts": 1,
  "next_attempt_at": null,
  "sent_by": null,
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": "2026-12-05T09:14:03.120Z",
  "stage": "done",
  "pages_done": 7,
  "page": 0,
  "page_elapsed_ms": 0,
  "page_estimate_ms": 0,
  "left_ms": 0,
  "print": null
}
```

#### `fax.sent`

A fax went out.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "out",
  "status": "sent",
  "remote_number": "+493023125950",
  "remote_name": "Hamburg office",
  "remote_station_id": "+49 30 23125950",
  "subject": "Offer",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "",
  "detail": "",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 1,
  "max_attempts": 3,
  "next_attempt_at": null,
  "sent_by": "6",
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": "2026-12-05T09:14:03.120Z",
  "stage": "done",
  "pages_done": 7,
  "page": 0,
  "page_elapsed_ms": 0,
  "page_estimate_ms": 0,
  "left_ms": 0,
  "print": null
}
```

#### `fax.failed`

A fax could not be sent or received.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "out",
  "status": "failed",
  "remote_number": "+493023125950",
  "remote_name": "Hamburg office",
  "remote_station_id": "+49 30 23125950",
  "subject": "Offer",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "line_dropped",
  "detail": "The call dropped prematurely",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 3,
  "max_attempts": 3,
  "next_attempt_at": null,
  "sent_by": "6",
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": "2026-12-05T09:14:03.120Z",
  "stage": "failed",
  "pages_done": 2,
  "page": 0,
  "page_elapsed_ms": 0,
  "page_estimate_ms": 0,
  "left_ms": 0,
  "print": null
}
```

#### `fax.cancelled`

Someone stopped a fax.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "out",
  "status": "cancelled",
  "remote_number": "+493023125950",
  "remote_name": "Hamburg office",
  "remote_station_id": "+49 30 23125950",
  "subject": "Offer",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "",
  "detail": "",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 1,
  "max_attempts": 3,
  "next_attempt_at": null,
  "sent_by": "6",
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": "2026-12-05T09:14:03.120Z",
  "stage": "cancelled",
  "pages_done": 2,
  "page": 0,
  "page_elapsed_ms": 0,
  "page_estimate_ms": 0,
  "left_ms": 0,
  "print": null
}
```

#### `fax.progress`

A fax reached its next step: dialling, connected, sending, receiving or waiting for a retry.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "out",
  "status": "queued",
  "remote_number": "+493023125950",
  "remote_name": "Hamburg office",
  "remote_station_id": "+49 30 23125950",
  "subject": "Offer",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "busy",
  "detail": "BUSY",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 1,
  "max_attempts": 3,
  "next_attempt_at": "2026-12-05T09:19:03.120Z",
  "sent_by": "6",
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": null,
  "stage": "retry_wait",
  "pages_done": 0,
  "page": 0,
  "page_elapsed_ms": 0,
  "page_estimate_ms": 0,
  "left_ms": 0,
  "print": null
}
```

#### `fax.page`

A fax started its next page.

```json
{
  "id": "41",
  "box_id": "3",
  "box_name": "Office",
  "department_id": "2",
  "direction": "out",
  "status": "sending",
  "remote_number": "+493023125950",
  "remote_name": "Hamburg office",
  "remote_station_id": "+49 30 23125950",
  "subject": "Offer",
  "pages": 7,
  "rate_bps": 14400,
  "ecm": true,
  "t38": true,
  "error": "",
  "detail": "",
  "call_id": "8b77f6ec61610162",
  "file_bytes": 48210,
  "has_document": true,
  "cover": false,
  "attempts": 1,
  "max_attempts": 3,
  "next_attempt_at": null,
  "sent_by": "6",
  "read_at": null,
  "created_at": "2026-12-05T09:11:03.120Z",
  "started_at": "2026-12-05T09:12:03.120Z",
  "finished_at": null,
  "stage": "sending",
  "pages_done": 2,
  "page": 3,
  "page_elapsed_ms": 500,
  "page_estimate_ms": 21000,
  "left_ms": 102500,
  "print": null
}
```

### Chat

#### `chat.conversation_started`

A conversation with someone outside started, by SMS or on the website.

```json
{
  "conversation_id": "57",
  "conversation_kind": "external",
  "channel": "sms",
  "department_id": "2",
  "sender_kind": "contact",
  "sender": "...017",
  "occurred_at": "2026-12-05T09:14:03.120Z"
}
```

#### `chat.message_received`

Someone outside sent a message, by SMS or on the website.

```json
{
  "conversation_id": "57",
  "conversation_kind": "external",
  "channel": "sms",
  "department_id": "2",
  "message_id": "412",
  "sender_kind": "contact",
  "sender": "...017",
  "occurred_at": "2026-12-05T09:14:03.120Z"
}
```

### Reports

#### `report.sent`

A scheduled report was made and mailed to its recipients.

```json
{
  "schedule_id": "3",
  "name": "Support line, daily",
  "report_id": "calls_by_extension",
  "format": "pdf",
  "kind": "schedule",
  "run_id": "57",
  "period_from": "2026-12-04T00:00:00.000Z",
  "period_to": "2026-12-05T00:00:00.000Z",
  "row_count": 24,
  "recipient_count": 3,
  "sent_at": "2026-12-05T09:14:03.120Z"
}
```

### Accounts

#### `account.created`

An account was created.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "account.created",
  "target_type": "account",
  "target_id": "14",
  "department_id": "2",
  "details": {
    "username": "ben"
  }
}
```

#### `account.updated`

An account was changed.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "account.updated",
  "target_type": "account",
  "target_id": "14",
  "department_id": "2",
  "details": {
    "username": "ben"
  }
}
```

#### `account.disabled`

An account was disabled.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "account.disabled",
  "target_type": "account",
  "target_id": "14",
  "department_id": "2",
  "details": {
    "username": "ben"
  }
}
```

#### `account.enabled`

An account was enabled again.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "account.enabled",
  "target_type": "account",
  "target_id": "14",
  "department_id": "2",
  "details": {
    "username": "ben"
  }
}
```

#### `account.deleted`

An account was deleted.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "account.deleted",
  "target_type": "account",
  "target_id": "14",
  "department_id": "2",
  "details": {
    "username": "ben"
  }
}
```

### Security

#### `signin.succeeded`

Someone signed in.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "ben",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "auth.signed_in",
  "target_type": "account",
  "target_id": "14",
  "department_id": null,
  "details": {
    "method": "password"
  }
}
```

#### `signin.failed`

A sign-in failed.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": null,
  "actor_name": "",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "auth.sign_in_failed",
  "target_type": "account",
  "target_id": "",
  "department_id": null,
  "details": {
    "reason": "wrong_password",
    "username": "ben"
  }
}
```

#### `token.created`

An API token was made.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "token.created",
  "target_type": "token",
  "target_id": "aaaabbbbcccc",
  "department_id": null,
  "details": {
    "name": "Ticket system",
    "read_only": false
  }
}
```

#### `token.revoked`

An API token was revoked.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "token.revoked",
  "target_type": "token",
  "target_id": "aaaabbbbcccc",
  "department_id": null,
  "details": {
    "name": "Ticket system",
    "read_only": false
  }
}
```

### Audit log

#### `audit.entry`

Any entry of the audit log.

```json
{
  "id": "1520",
  "at": "2026-12-05T09:14:03.120Z",
  "actor_id": "1",
  "actor_name": "clara",
  "impersonator_id": null,
  "impersonator_name": "",
  "via": "session",
  "ip": "192.0.2.10",
  "action": "extension.updated",
  "target_type": "extension",
  "target_id": "6",
  "department_id": "2",
  "details": {
    "name": "Ben Schulz",
    "number": "301"
  }
}
```

### Webhooks

#### `webhook.paused`

A webhook was paused after failed deliveries.

```json
{
  "webhook_id": "2",
  "name": "Ticket system",
  "reason": "failures"
}
```

#### `webhook.test`

A test delivery from the test button.

```json
{
  "message": "This is a test delivery of the webhook Ticket system.",
  "sent_by": "clara"
}
```
<!-- events:end -->

## Tests

```sh
cd neopbx-server
go test ./webhooks/
go test ./console/ -run 'TestWebhookRoutes|TestEveryConsoleActionHasARouteAndACommand'
go test ./cmd/devseed/ -run TestTheSeedHasWebhooksAndRoutePoints
cd ../web-ui
npx vitest run tests/unit/integrations
npx playwright test e2e/integrations --project chromium   # with the stacks of test-stack.md
```

- `webhooks`: the signature against an HMAC computed in the test and the replay window, the
  delivery log's request and answer, department scope and subscriptions, events nobody wants are
  not stored, backoff 30 s, 1 min, ..., pausing after 20 failures over 6 hours and not after a burst,
  410 pauses at once, a loopback receiver is refused without an allowed network, the test button and
  sending again, the input checks, the audit feed starting at the newest entry, each on SQLite and
  PostgreSQL. `console` also sends SMS and visitor messages through the chat and checks that the
  chat events carry only their members and nothing of what was written
  (`TestChatWebhooksCarryNothingOfWhatWasWritten`).
- `console`: the routes through the whole pipeline, the step-up for sessions and none for a token,
  the secret answered once, no access for a manager, the catalogue's descriptions in the request's
  language, every audit entry.
- Web: the page's logic (`tests/unit/integrations`); the browser flows on the seeded server
  (`e2e/integrations`).

## Not built yet

- Notification channels (chat services by name) are left out, as the owner chose generic
  integrations only.
- Custom request headers per webhook and mutual TLS are not offered.
