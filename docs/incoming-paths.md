# Incoming paths

The console's Incoming calls page opens on "what happens when someone calls": for every number
from outside (DID) one short line of steps, while office hours are open and outside them. The
server computes the lines (package `neopbx-server/incoming`, routes in
`console/routes/incoming`); the page only draws them.

## Where the line comes from

The first step is the engine's own choice. `engine.Routing.InboundDestination` picks where a
trunk call goes (the number's inbound rules, then its destination by its office hours, then the
trunk's default), and the engine routes every trunk call with it. The path asks the same
function over the same routing data, once for each state of office hours (open, closed, break,
holiday), varying the number's own schedule (or the first schedule on the path when the number
sets none). A break or a holiday is only told when it differs from closed.

The step after the first is what that destination does when nobody answers, read from the
settings its own part runs on:

| First step | The step after it |
|---|---|
| Menu | Its keys, and where the call goes when the caller presses no key (after the menu's wait). A menu with office hours of its own sends the call on by them when the number sets none. |
| Ring group | Its no-answer destination, after its ring time (for a hunt, the ring time of each reachable member in turn); at once, and marked offline, when no member has a device online or a phone app woken by push. |
| Queue | Its timeout destination, after its maximum wait; nothing when callers wait without limit. With no agent on duty (logged in and not on a break) it is marked so, and its destination for that takes the call at once (`queues.Queue.SendsOn`, which the queue itself asks). While the phone engine does not run, the stored logins count. |
| Person (extension) | Their status's rule for outside callers that nobody answered (`forwarding.State.Expect`), after the ring time; at once when nothing rings (do not disturb, no device online and no phone app woken by push). Without a rule, their voicemail box when it takes unanswered calls, else the call ends. An exception that takes every call at any time comes before all of it, unless the person forwards all calls (`forwarding.State.ExpectExceptions`). |

A number whose line is off or that has no destination refuses calls; the line says so. The
path is that of a caller no caller rule picks out: rules for single callers are counted in
`caller_rules`.

Where the path depends on something it cannot tell, its first step says so in a few words, and the
ordinary case says nothing:

| Words | When |
|---|---|
| only during {name} (`during`) | An inbound rule for every caller, or a menu, follows other office hours than the ones the line is told for, and the call goes elsewhere outside them. "Only at some times" when the person may not see those hours, or there are several. |
| not every call (`elsewhere`) | The person has forwarding exceptions for some callers or times that can take a call from outside to this number, or only a break or a holiday of such other office hours changes the path. It stands alone when other office hours count too. |

The number's page also counts the exceptions and links to where each is changed.

`calls/incoming_test.go` proves the line against real calls: numbers set up in different ways
(a menu, its keys and a nested submenu, closed office hours with and without their own
destination, a holiday today, a manual close, a break right now, a rule for every caller and a
matching caller rule, a trunk's default, a menu nobody answers, a queue whose longest wait
sends the caller on, a person on do not disturb and one forwarding to a mobile, a ring group
with no member online, a queue without an agent on duty, a forwarding exception, a rule with office hours of
its own, a fax number, and a number that refuses) are called from the carrier
simulator, and each call ends where the line says.

## Routes

| Route | Permission | What it answers |
|---|---|---|
| `GET /api/incoming-paths` | `number.view` | The paths of the numbers in the departments the permission reaches, by number, with `q`, `department_id`, `trunk_id`, `limit` and `offset` |
| `GET /api/incoming-paths/{did_id}` | `number.view` in the number's department | One number's path; 404 outside it |
| `POST /api/incoming-paths/{did_id}/preview` | `number.view` in the number's department | The path with a destination, office hours and a menu's, ring group's or queue's settings that are not saved yet; nothing is saved |

A path never tells more than the separate pages would. A destination is named only within the
departments the destination pickers show (`number.view`, `route.view`, `trunk.view`,
`extension.view`); outside them only its kind is told, and nothing of what it does next. A
menu's keys, a ring group's, a queue's and a person's next step need the view permission of
their own page in their department (`ivr.view`, `ringgroup.view`, `queue.view`, and
`extension.view`, `extension.edit`, `forwarding.edit` or `status.edit`). A person's next step, which follows
their status, that they are offline and that some calls go elsewhere show only when the signed-in person sees their presence; office hours are named with `officehours.view`; the reason
"line off" when `trunk.view` reaches the line.
