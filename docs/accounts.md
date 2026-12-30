# Accounts, departments and permissions

This page is for people who work on the server. It describes how NeoPBX knows who someone is and
what they may do: accounts, departments, roles, permissions, sessions, sign-in, API tokens and the
audit log. Every later part builds on it, so read the section on scoping before you add a table.

The code: `auth` (passwords, TOTP, recovery codes, the permission names and built-in roles),
`console/access` (grants, the department scope, panel access, the navigation),
`console/session`, `console/authn` (sign-in and the pipeline steps), `console/admintoken`,
`console/auditlog`, `console/lifecycle`, `console/passwordlinks`, `console/allowfrom`, and the
routes under `console/routes/{signin,shell,users,departments,roles,tokens,me}`.

## The model

- A server has **departments**. The first migration makes the default department; first-run setup
  renames it. A department has a name, a language, a time zone, a published flag, an optional
  number range and `hide_number`, the default its extensions take for the number on their
  outside calls (calling.md, #1873). More fields (office hours, prompt set, music on hold) come with their features.
- An **account** is a person: username, email, names, language, formats, clock, status (`active`
  or `disabled`), identity source (`local`, `ldap` or `oidc`, [identity.md](identity.md)), password hash, second
  factor and last sign-in.
- An account belongs to departments through **memberships**. Each membership carries the
  account's role in that department.
- An account may also hold one **system role** on the account itself, valid in every department.

### Roles

| Role | Kind | Rank | Default rights |
|---|---|---|---|
| `owner` | system | 100 | Everything, fixed. Only the owner gives and takes system roles, after a step-up; an API token only while tokens may change sign-in settings ([identity.md](identity.md)). |
| `system_admin` | system | 90 | Everything except recordings, reports and listening in. |
| `manager` | department | 40 | Everything of a group admin, and recordings, reports, listening in and queue agents in the department. |
| `group_admin` | department | 30 | Everything of a receptionist, and accounts, call handling configuration, numbers and routes, and the department's settings. |
| `receptionist` | department | 20 | Presence, call control, status of others, office hours override and provider search. |
| `user` | department | 10 | Presence, phonebook, chat, meetings. Their own calls, voicemail, fax boxes (reading and sending) and profile need no permission. |

The defaults are in `auth/roles.go`. Each role also has a **ceiling**: the permissions it may ever
hold. `role_permissions` holds overrides (granted or taken away) of a role's defaults; an override
above the ceiling is refused, and a department role never holds a permission marked *system*,
whatever a row says.

A **custom role** has a key, a name and a base role (any built-in role but owner). It has the base
role's rank, kind and ceiling, and exactly the permissions of its rows.

Ranks decide who may manage whom:

- An account may give a department role only below its own rank in that department, and only one that
  holds nothing the account does not hold there itself (`access.Grants.CanAssign`); what `user` has by default
  does not count. The default rights of
  the department roles are nested, each with everything of the ones below it, so this shows with custom roles
  and changed rights. The built-in system administrator gives every department role, a custom system role only what it holds, and the owner gives every role. Nobody
  changes their own membership.
- An account may change, disable, delete or sign in as another account only when it outranks that
  account in every department the account belongs to, or holds the permission from a system role
  and outranks the account's top rank (`access.Grants.CanManage`). Only the owner manages an owner.
- Only the owner and roles above a role's rank change that role's permissions and panel access.
- The last active owner who can sign in (a password here, an enabled provider, or the directory while it is on) can be neither disabled, deleted nor lose the owner role.
  Nor can the provider or the directory they sign in at be switched off, or the owner be put back to a password (`last_owner`).

### Panel access

Panel access sets a level (`none`, `read`, `write`) per console section, for a role or for one
account. An account's row wins over its roles' rows. A section is capped only when every role the
account holds has a row for it, and then by the highest of them. Panel access only lowers what the
permissions allow: a section's read permission needs `read`, any other permission of the section
needs `write`. The owner is never capped. The sections and their read and write permissions are in
`console/access/nav.go`.

### Multi-company mode

Decision P14: a server is one company by default. Switching multi-company mode on (setting
`accounts.multi_company`, in `PATCH /api/settings/accounts`) turns departments into companies:

- an account belongs to at most one department; the switch is refused while one belongs to more;
- the number ranges of departments may not overlap;
- only a system role with `department.edit` can change a company's number range or published flag;
  `hide_number` and `video_calls` are the company's own preferences, which its administrator
  changes.
  The department editor shows both read-only for everyone else. GET and PATCH on
  `/api/departments/{id}` return `can_edit_company_settings` for this decision;
- a published department stays visible inside its own company only (`Grants.Directory`);
- a link across companies grants nothing while the mode is on (#766). An account belongs to the
  company of its department, an account with a system role to every company; an extension belongs
  to its department's company while its person, if any, belongs there too. A member of another
  company gets nothing from a shared voicemail or fax box, a direct or group chat, a queue it
  supervises or works in (its live numbers and follow-up events included), a report schedule or a
  phone key that watches an extension. The rows stay and count again when the mode goes off.
  Every area asks the SQL conditions of `console/access/company.go`, which read the memberships on
  each request, so a move between departments counts at once;
- a group chat's company is its department's. A group without a department keeps the company its
  creator had when it was made in multi-company mode, or when the mode went on for older groups
  (`chat_conversations.company_id`); nothing the creator does later moves it. A group a system role
  made, or one whose creator was deleted before the mode went on, belongs to no single company: it
  stays with a member only while all its other members without a system role share that member's
  company. A direct chat whose other member was deleted is gone for the remaining member while the
  mode is on;
- an account that leaves a department in multi-company mode (taken out by an admin, by a group
  mapping at sign-in, or a system role taken away) leaves the extensions it held in that company
  there, unassigned, in the same transaction: the person's own devices go, the others get new SIP
  passwords, the extension's voicemail box stays with it, messages and all, and its PIN is reset.
  The answer of `DELETE /api/departments/{id}/members/{user_id}` names them
  (`unassigned_extensions`); an admin of the company assigns them to someone there. A box the
  person kept of an extension they held there earlier loses them too and goes as the box of a
  deleted account does. An extension moved to another company arrives without its person and
  leaves its voicemail box behind with the messages in it: a person who stays in the old company
  keeps the box without the extension, any other box goes as the box of a deleted account does,
  and the extension starts with a new empty box in the new company. It also leaves the old
  company's ring and paging groups, queues (as agent and supervisor), shared voicemail boxes and
  conference rooms, and every blf or intercom key between it and an extension of the old company
  becomes an empty key in its place, in the same transaction. The old company's recording rules
  for the extension go, so only the new company's rules decide on its calls; its own forwards and
  exceptions to places of the old company go (outside numbers stay); people outside the new
  company lose it as a favourite; and its hot desk logins on shared phones of the old company
  end, as do logins of the old company's extensions on its own shared phones; the Hot desking
  page hears of each (`hotdesk.changed` with `by` `company_move`). The audit entry
  `extension.left_company` in the old company names those records with what it takes to set them
  up again (`details`: a forward's conditions and target, a recording rule's mode, direction,
  announcement and retention, who was logged in at a shared phone) and counts the keys. A
  server-wide recording rule is named in an entry of its own outside any department, which only
  readers of the whole log see. Neither names anything of the new company. Switching
  the mode on unassigns every extension whose person is not in its company;
- open console and API event sockets, the presence view and the message lamps follow a move or a
  switch of the mode at once (`events.TypeAccessChanged`), and desk phones whose blf or intercom
  keys the change turns on or off are told to fetch their files again (check-sync).

The switch names what stands in its way: the usernames of accounts in more than one department
(`many_memberships`) or the pairs of departments whose ranges overlap (`number_ranges_overlap`).
Switching on writes the audit entry `settings.multi_company_links_inactive` with the number of links
per area that stopped counting.

The rest of the mode (number ranges enforced on extensions, trunk limits per company, prompt sets,
phonebooks) comes with those features. They read `access.MultiCompany`.

## Permissions

Every permission the server checks is in `auth.Permissions`. *Department* permissions count per
membership; *system* permissions count only from a system role. Later parts use these names and
add new ones to the list, a role's defaults and this table in the same change.

| Permission | Section | Scope | Allows |
|---|---|---|---|
| `account.view` | users | department | See the accounts of a department. |
| `account.create` | users | department | Add accounts to a department. |
| `account.edit` | users | department | Change accounts: names, contact, status, password links, second factor. |
| `account.delete` | users | department | Delete accounts. |
| `account.sessions` | users | department | See and end other people's sessions. |
| `account.impersonate` | users | system | Sign in as another account (step-up first). |
| `department.view` | departments | department | See departments and their members. |
| `department.create` | departments | system | Add departments. |
| `department.edit` | departments | department | Change a department's settings. |
| `department.delete` | departments | system | Delete empty departments. |
| `department.members` | departments | department | Add and remove members of a department. |
| `role.view` | roles | department | See roles and their permissions. |
| `role.assign` | roles | department | Give department roles up to one's own rank. |
| `role.edit` | roles | system | Change role permissions, panel access and custom roles. |
| `extension.view` | extensions | department | See extensions. |
| `extension.edit` | extensions | department | Add and change extensions. |
| `extension.delete` | extensions | department | Delete extensions. |
| `door.edit` | extensions | department | Set up door stations: the code, the camera and who may open the door; also needed to give an extension of a door's list to somebody or to set up a phone for it, and to manage how its person signs in ([doors.md](doors.md)). Only the owner and the system administrator hold it by default. |
| `device.view` | phones | department | See phones and other devices. |
| `device.edit` | phones | department | Add, change, provision and restart devices. |
| `presence.view` | - | department | See the status and presence of others. |
| `status.edit` | - | department | Set the status of others. |
| `forwarding.edit` | - | department | Change the forwarding, exceptions and status schedule of others. |
| `officehours.view` | office_hours | department | See office hours and holidays. |
| `officehours.edit` | office_hours | department | Change office hours and holidays. |
| `officehours.override` | office_hours | department | Switch a department to open, closed or break by hand. |
| `ringgroup.view` | ring_groups | department | See ring groups. |
| `ringgroup.edit` | ring_groups | department | Change ring groups. |
| `queue.view` | queues | department | See queues, their agents and the wallboard. |
| `queue.edit` | queues | department | Change queues. |
| `queue.agents` | queues | department | Log agents in and out of queues. |
| `ivr.view` | receptionists | department | See digital receptionists. |
| `ivr.edit` | receptionists | department | Change digital receptionists. |
| `callflow.view` | call_flows | department | See call flows. |
| `callflow.edit` | call_flows | department | Change call flows. |
| `prompt.view` | prompts | department | See prompts and prompt sets. |
| `prompt.edit` | prompts | department | Upload and change prompts. |
| `phonebook.view` | phonebook | department | See the company phonebook. |
| `phonebook.edit` | phonebook | department | Change the company phonebook. |
| `lookup.search` | phonebook | department | Search lookup providers and add contacts. |
| `trunk.view` | trunks | department | See trunks and bridges. |
| `trunk.edit` | trunks | system | Add and change trunks and bridges. |
| `number.view` | numbers | department | See numbers (DIDs). |
| `number.edit` | numbers | department | Assign and change numbers. |
| `route.view` | call_rules | department | See inbound and outbound rules. |
| `route.edit` | call_rules | department | Change inbound and outbound rules. |
| `parking.view` | parking | department | See parking slots and the calls parked on them. |
| `parking.edit` | parking | department | Add and change parking slots. |
| `conference.view` | conferences | department | See conference rooms and who is in them. |
| `conference.edit` | conferences | department | Add and change conference rooms and their PINs. |
| `conference.moderate` | conferences | department | Mute, remove and call in people, lock and end conferences. |
| `call.view` | live_calls | department | See the calls of others, live and in the log. |
| `call.control` | live_calls | department | Pick up, transfer, divert, park and end the calls of others. |
| `call.listen` | live_calls | department | Listen, whisper and barge in. |
| `recording.view` | recordings | department | Play and download the recordings of others. |
| `recording.delete` | recordings | department | Delete recordings. |
| `recording.edit` | recordings | department | Change recording rules: which calls are recorded and how ([recording.md](recording.md)). |
| `voicemail.view` | voicemail | department | Listen to the voicemail of others and shared boxes. |
| `voicemail.edit` | voicemail | department | Change voicemail boxes and greetings of others. |
| `fax.view` | fax | department | See received and sent faxes of others. |
| `fax.send` | fax | department | Send faxes from the boxes `fax.view` reaches; from a box one reads oneself no permission is needed. |
| `fax.edit` | fax | department | Change fax boxes of a department. |
| `report.view` | reports | department | Run call, queue and chat reports. |
| `report.schedule` | reports | department | Schedule reports by mail. |
| `chat.view` | chat | department | See shared chats and conversations of the department. |
| `chat.edit` | chat | department | Change chat channels, live chat and SMS settings. |
| `meeting.view` | meetings | department | See video meetings. |
| `meeting.edit` | meetings | department | Change meeting settings. |
| `integration.view` | integrations | system | See webhooks, lookup providers, LDAP and OIDC. |
| `integration.edit` | integrations | system | Change webhooks, lookup providers, LDAP and OIDC. |
| `token.create` | tokens | department | Make API tokens with one's own permissions. |
| `token.manage` | tokens | system | See and revoke everyone's API tokens. |
| `audit.view` | audit | department | Read the audit log. |
| `log.view` | logs | system | Read the event and activity logs. |
| `backup.view` | backup | system | See backups and their schedule. |
| `backup.run` | backup | system | Make backups and download them without keys, and change the schedule. |
| `backup.restore` | backup | system | Make and download backups with keys, upload backups and restore them, and manage backup targets. Only the owner holds it by default (#263). |
| `server.config` | settings | system | Change the server's settings, security and updates. |
| `metrics.view` | - | system | Read GET /metrics. |

## How a route declares its permission

A route names the permission that lets an account reach it at all, first in its middleware list:

```go
d.Router.Get("/api/extensions", h.list, d.RequirePermission("extension.view"))
d.Router.Patch("/api/extensions/{id}", h.update, d.RequirePermission("extension.edit"))
```

The guard answers 401 without a sign-in and 403 `permission_denied` when the account holds the
permission in no department. `openapi.json` names the same permission in `x-permission`; the test
compares both. The guard is only the first check: the handler then narrows to the departments the
permission reaches.

Other guards: `d.RequireAuth` (any signed-in account), `a.SessionOnly` (no API token, not while
signed in as someone else; for the account's own sign-in data) and `a.RequireStepUp` (the password,
and the second factor if the account has one, proven again within five minutes).

In a handler, `authn.From(r)` is the principal (account, session or token, impersonator) and
`authn.Grants(r)` its grants. Changes are written with `auditlog.Write(ctx, tx, authn.Actor(r),
auditlog.Entry{Action: "extension.updated", ...})` in the same transaction; the action is a literal
string at the call.

## How a table scopes by department

Every table whose rows belong to a company carries a department id, as memberships do:

```sql
CREATE TABLE extensions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    department_id INTEGER NOT NULL REFERENCES departments (id),
    ...
);
CREATE INDEX extensions_department ON extensions (department_id);
```

Lists filter with the scope of the route's permission, never with their own logic:

```go
scope := authn.Grants(r).Scope("extension.view")
cond, args := scope.SQL("e.department_id") // "1=1", "e.department_id IN (?,...)" or "1=0"
rows, err := db.Query(ctx, `SELECT ... FROM extensions e WHERE `+cond+` ORDER BY e.number LIMIT ? OFFSET ?`,
	append(args, limit, offset)...)
```

A single record checks its department with `Grants.HasIn(permission, departmentID)` and answers
404, not 403, for a record the permission does not reach, so ids cannot be probed. A record that
moves to another department needs the permission in both. Directory-style views (presence,
phonebook) use `Grants.Directory(published, multiCompany)`. Accounts belong to departments only
through memberships; `routeutil.Reaches` checks a permission against an account.

The scope comes from `access.Grants`, which also applies API token limits and panel access. It is
the one place department isolation depends on, and `console/access/access_test.go` tests it.

## Sessions

The cookie is `neopbx.sid`: 64 random hex characters, HttpOnly, SameSite=Lax, Secure over HTTPS.
The `sessions` table holds its SHA-256. A session ends after the idle time (not with "remember
me"), at its absolute end, at sign-out, sign-out everywhere, a password change (the other
sessions), a disable or when the account holds more sessions than allowed (the oldest ends).
Requests with `X-NeoPBX-Background: 1` do not count as activity. A guard answers an ended session
with `session_idle`, `session_expired` or `session_signed_out`.

The shortest idle limit is one minute and the shortest maximum age is one hour. Set either to
0 to switch that limit off. The server uses the minimum for shorter positive values from the
environment or older saved settings and reports the effective limits once at startup.

`GET /api/me/sessions`, `DELETE /api/me/sessions/{id}` and `POST /api/auth/logout-everywhere`
take a browser session or the person's own phone app ([app-sign-in.md](app-sign-in.md)), never an
API token and not while signed in as someone else. From the phone app, ending a session and
signing out everywhere need the app's step-up (`POST /api/app/step-up`, five minutes) and
otherwise answer 403 `step_up_required`; the list does not. Signing out everywhere ends every
browser and app session of the account, the one that asked too.

The CSRF token (cookie `neopbx_csrf`, header `X-CSRF-Token`) is bound to the session: its MAC
covers a value only the session has, so a token from another session or from before sign-in fails.
The console reads it from the bootstrap; the sign-in and setup pages from `GET /api/auth/state`.

| Setting | Variable | Default |
|---|---|---|
| `session.idle_seconds` | `NEOPBX_SESSION_IDLE_SECONDS` | 1800 |
| `session.max_age_seconds` | `NEOPBX_SESSION_MAX_SECONDS` | 43200 |
| `session.remember_seconds` | `NEOPBX_REMEMBER_ME_SECONDS` | 2592000 |
| `session.max_per_account` | `NEOPBX_SESSIONS_PER_ACCOUNT` | 10 |
| `login.max_failures` | `NEOPBX_LOGIN_MAX_FAILURES` | 10 |
| `login.lockout_seconds` | `NEOPBX_LOGIN_LOCKOUT_SECONDS` | 900 |
| `login.address_max_failures` | `NEOPBX_ADDRESS_MAX_FAILURES` | 30 |
| `auth.require_second_factor` | `NEOPBX_REQUIRE_SECOND_FACTOR` (#301; a saved on or off wins) | off |
| `auth.passkey_sign_in` | (none) | on |
| `server.public_url` | `NEOPBX_PUBLIC_URL` | empty |
| `console.allow_from` | (none) | empty |

The saved settings are changed with `PATCH /api/settings/accounts` (server.config and a step-up)
and apply within seconds.

## Sign-in

1. `POST /api/setup` makes the owner while no account exists. A row in `first_run` makes it work
   once, also for two requests at the same moment.
2. `POST /api/auth/login` checks the lockout, then the password (PBKDF2-SHA256, 600,000 rounds, 8
   to 128 characters). An unknown account does the work of a password check too. A wrong password
   and an unknown account get the same answer.
3. An account with a second factor gets a challenge; `POST /api/auth/login/second-factor` takes a
   TOTP code or one of the 8 recovery codes. A TOTP code works once; a recovery code too. A
   challenge takes five codes and lives five minutes.
4. With `auth.require_second_factor` on, a local account without one gets a session that may only
   enrol a factor (`second_factor_enrolment_required` for everything else).

The lockout: `login.max_failures` failures of one account from one address lock that account for
that address for `login.lockout_seconds`; `login.address_max_failures` failures from one address
in that window block it for every account. An IPv6 address counts as its /64. The `Login` rate
limiter counts attempts per address on top. The `SecondFactor` limiter counts the second step and
step-ups per address, whatever the method: the code (`POST /api/auth/login/second-factor`) and the
passkey (`POST /api/auth/passkey` with a `challenge`) of the second step, and the step-up
(`POST /api/auth/step-up`) with its passkey options (`POST /api/auth/step-up/passkey`). A passkey
sign-in without a username counts on `Login`. The right password of an account with a second factor is
no successful sign-in yet: the count of failures starts again only once the second factor passed.

**Wrong codes** also count per account over all addresses (`authn/codes.go`), at the sign-in, in the app, at a
step-up and wherever else a code goes with the password. After 20 within an hour the account's codes from the
authenticator app are refused for an hour from the last of them: 429 `second_factor_locked`. Passkeys and
recovery codes still work, open sessions stay, and nobody without the password can bring it about. The person,
the owners and the system admins get a mail (`second_factor_locked`), and the audit log an
`auth.sign_in_failed` with that reason. A right code, a recovery code too, starts the count again; a right
password, a passkey or a password link does not. 60 wrong codes within seven days do the same: the codes are
refused for an hour after each further wrong one, and right codes in between do not start that count again, but a
new password or a new authenticator app does. `neopbx-server reset-password` ends both at once. While an
authenticator app is being set up, the 20th wrong code ends the setup (409 `totp_not_started`), and the next one
has a new secret.

TOTP secrets are sealed with AES-GCM under a key made from the server secret
(`NEOPBX_SECRET` or `DATA_DIR/secret`); recovery codes are stored as salted PBKDF2. A server whose
secret changes can no longer read its TOTP secrets: those accounts sign in with a recovery code or
get the factor removed (`neopbx-server reset-password USERNAME --remove-second-factor`).

**Passkeys** (`console/passkeys`, go-webauthn): an account adds passkeys and security keys under
Your account (`/api/me/passkeys`, a step-up first, because a passkey signs in without a password).
An account without a password here steps up at its source first: a directory account with its
directory password, a provider account at its provider ([identity.md](identity.md)).
The first one of an account without a second factor turns it on and answers recovery codes. A
passkey then works three ways:

- as the second step after the password, next to the app's code and the recovery codes
  (`POST /api/auth/passkey` with the `challenge`); a wrong answer counts like a wrong code;
- as a sign-in without a username or password, when its authenticator keeps it and verified the
  person, while `auth.passkey_sign_in` is on (the default); the lockout applies as for a password;
- at a step-up: one that verified the person proves both password and second factor, one that did
  not (a security key without a PIN) stands for the second factor.

`accounts.second_factor` is `totp` while the app is on, else `passkey` while the account has one,
else empty; `authn.SyncSecondFactor` keeps it right after every change and drops the recovery codes
with the last factor. The mandatory second factor counts a passkey, and while it is on a local
account cannot remove its last factor. An admin's removal of the second factor removes the passkeys
too.

Whoever may edit an account (`account.edit` over all of its departments) sees its passkeys on the
person's page (`GET /api/users/{id}/passkeys`) and removes one, such as a lost phone's, after a
step-up (`DELETE /api/users/{id}/passkeys/{passkey_id}`; an API token cannot). The others stay, and so
do the browsers and apps that are signed in. An account with a system role follows the rules of the
sign-in settings ([identity.md](identity.md)). A passkey that is a local account's only way to sign in
(no password, no other passkey for this address) is marked `only_sign_in`, the console says so before
it goes, and the API refuses it with 409 `passkey_only_sign_in` unless `allow_no_sign_in=true` is sent;
a password link lets the person in again. The person gets the notice of a removed passkey, and the
audit log `account.passkey_removed` with the passkey's name and whether a way to sign in was left.

Passkeys are bound to the host of the page (read with the trusted proxy rules), or to the host of
the public URL (`NEOPBX_PUBLIC_URL`, saved `server.public_url`) when one is set; an IP address and
plain HTTP other than localhost cannot use them. Each ceremony waits in `passkey_ceremonies` under a
token the browser sends back, bound to the session or the sign-in challenge, once and for five
minutes.

**Sign in as**: `POST /api/impersonation/start` (account.impersonate, a step-up, an account the
admin may manage, a reason) makes the admin's session speak for the account for 30 minutes,
extendable once by 15. For a person on a door's list it takes `door.edit` too ([doors.md](doors.md)). The bootstrap carries the banner data; audit entries name the admin as
impersonator. Session-only routes refuse while it lasts. The rule is the API's: while it lasts,
the session has the rights **both** hold, the person and the admin, in each department and
server-wide (`access.Both`). Nothing the person may do comes on top of the admin's own rights, and
none of the admin's comes on top of the person's. Every route, the live events, the bootstrap and the
navigation take that one set, worked out anew for each request and at every check of an open socket, so a right
the person gets or loses meanwhile counts at once. The bar at the top names what is left out
(`impersonation.left_out` in the bootstrap). A system administrator signed in as a manager, for
example, sees everything of that manager except recordings, reports and listening in, unless the
system administrator has those rights too; the owner has every right, so nothing is left out.

What people have as their own without a permission is there too, with one exception: the person's own
call and meeting recordings can be listed, played and downloaded only where the admin holds
`recording.view` as well (`Grants.OwnScope`).

Voicemail messages and chats are closed while it lasts: every route that lists, reads, writes, moves or
deletes them, their transcripts and the visitors of a live chat answer 403 `not_while_impersonating`
(`authn.NotSignedInAs`), the search in transcripts finds recordings only, the history with somebody has calls
and faxes, and the live events leave them out (`live.OfMessages`). The console and the web caller don't offer
them then. How many messages a mailbox has reads as 0, a mailbox is not deleted, and whether and where it mails
its messages (`delivery`, `mail_address`) cannot be changed then either. Everything else of the person can be
seen and changed as before: status, forwarding, the mailbox with its greetings, PIN and other settings, and the
settings of chat and live chat.

No call is placed for the person meanwhile. The routes that place one answer 403 `not_while_impersonating`:
calls from a device, click to call, transferring, diverting and adding somebody to a call, picking up, taking
a parked call, listening in, calling somebody into a conference room or a meeting, joining a meeting by phone,
Call my phone of a call flow and recording a greeting or an announcement by phone (`routeutil.NoCallsAs`,
`routeutil.RefuseCallAs`). A conference room gets no call list then. Emergency numbers stay possible.

What would go on with the person's rights once the admin has stopped is refused with 403
`not_while_impersonating`: report schedules (making, changing and sending one), webhooks, API tokens,
password links, app invitations and app sign-ins, notifications of the web caller and the phone app,
click to call pairings, kiosk links, new devices and their passwords, the person's PIN for shared
phones and a new secret of their fax address. The fax address itself, which holds the secret, is left
out of the answer.

**Password links**: an account made without a password gets a one-time link
(`/set-password#<token>`, 72 hours); `POST /api/users/{id}/password-link` makes a new one
(account.edit, an account the admin may manage, and a step-up in a browser; an API token and the
command line need none). When the server can send mail and the account has an address, the link of
a new account goes there by mail (`send_mail`, on by default), and a new link does with
`send_mail`; the answer still carries the link and says in `mail_queued` whether it was mailed.
"Forgot password" on the sign-in page sends a link that works for an hour, and only while the
console address is set ([mail.md](mail.md)).

Whoever holds a link an admin made sets the account's password, so the link works only while the
admin who made it may still manage the account: it stops working when the account gets a role at
or above the maker's or a department outside the maker's reach, and when the maker loses the
permission (account.edit, or account.create for the first link of a new account), is disabled or
deleted, and while the account's extension is on the list of a door the maker may not change
([doors.md](doors.md)). It works again if that changes back before it expires. A link made with an API token is
its account's. Such a link answers 404 `link_invalid` like any unknown, used or expired one. A link
the person asked for with "Forgot password" has no maker and is not affected.

**Disable**: a disabled account cannot sign in, its sessions end at once and its tokens are refused.
The phones of its extension stay registered and ring, but call emergency numbers only
(`engine.Extension.EmergencyOnly`), and they hand no call on. It is logged out of shared phones, and its PINs
for shared phones and voicemail open nothing. Its forwards go on; switch them or the extension off on the
extension's page. All of it works again once the account is enabled.

## E-mail addresses

Mails about an account go to its address, and with **Link accounts by e-mail address** a
provider's person takes over the one local account with their address ([identity.md](identity.md)).
So the server keeps apart an address that was proven to be the account's from one somebody typed:
`accounts.email_confirmed`, `email_confirmed` in every account the API answers.

An address is confirmed when:

- an admin who may manage the account set it (`POST /api/users`, `PATCH /api/users/{id}`), or
  vouched for the one it has (`email_confirmed: true` in `PATCH /api/users/{id}`, the person's page
  in the console, **Mark as confirmed**; `neopbx users update ID --email-confirmed=true`); `false`
  takes it back;
- the person opened the link mailed to it;
- the directory gave it, or a provider gave it as verified (`email_verified`).

An address the person typed themselves stays unconfirmed until its link is opened, and an empty
one is never confirmed. Only a confirmed address links a provider's person.

**One account per address.** An address is confirmed on one local account only: one confirmed on
two links neither (rule 2 finds two accounts). So nothing confirms an address that another local
account has as a confirmed one (`authn.ConfirmedElsewhere`, in any letter case): an admin's
`email_confirmed: true` is refused with 409 `email_confirmed_elsewhere`; an address an admin sets
or gives a new account stays unconfirmed; the mailed link is refused on its button with 409
`email_confirmed_elsewhere` and ends (`profile.email_confirmation_refused`). The refusal of the
link names no account, and the person who asked for the change only sees it not happen, as when
the mail is ignored, so asking for an address tells nobody whether another account has it. The
mail and the page of the link say what confirming allows: where single sign-on links accounts by
address, a sign-in with this address can then use the account. What a directory or a provider
vouches for is not checked: such an account is found by its entry or `sub` first. Duplicates from
before show on the Admin home and in People (below).

**What an admin learns of other accounts.** The rule is the server's: an address links one account
on the whole server, in every department and company. So when an admin's confirmation is refused,
or an address they set stays unconfirmed, they learn that some account of the server has that
address as a confirmed one. Nothing says which: no answer carries its name, id, department or
company, the 409 says "another account of this server", and the bulk action's `skipped` has only
the admin's own account and the code. The row **N accounts share a confirmed address** and the
People flag count an account only when the admin may see the other account too, so a department's
or company's admin is never told of an account they may not see; the owner and those who see every
department see every pair. Each such attempt changes an account and is in the audit log.

**Changing one's own address** (`PATCH /api/me` with `email`) needs a step-up and does not change
the address at once: the server mails the link `/confirm-email#<token>` to the new address
(`email_confirm`, `console/emailconfirm`) and answers the waiting address in `email_pending`. Until
the link is opened the old address stays the account's and gets every mail. The link works once
and for 24 hours; a new change, `DELETE /api/me/email-confirmation` or an admin's change of the
address ends it. It is built from the console address (`NEOPBX_PUBLIC_URL`, saved
`server.public_url`) and never from the request, whose Host the asker chooses. Without mail or the
console address the change is refused with 409 `email_confirmation_unavailable`; an admin sets the
address then. Opening the link (`GET` reads it, the page's button sends
`POST /api/auth/email-confirmations/{token}`; no sign-in needed) makes the address the account's,
as a confirmed one, mails the old address (`email_changed`) and writes `profile.email_confirmed`.
`POST /api/me/email-confirmation` mails the link again, or, with no change waiting, a link that
confirms the unconfirmed address the account has. One account gets at most one such mail a minute
(429 `email_confirmation_recent`), whichever route sent it and whether its change was cancelled
since or not. On top, one recipient address gets at most three such mails an hour from all
accounts together (in any letter case), and one address of the askers sends at most ten an hour
(the limiters `ConfirmMailTo` and `ConfirmMailFrom`, same answer), so several accounts cannot
mail one outside address through the company's mail server once a minute each. The source is
counted first, so a request it refuses spends nothing of the recipient's three. A link to the
account's own stored address counts against three of its own per address an hour: others asking
for changes to that address cannot keep its holder from getting the link. Taking the own address away
(an empty `email`) needs the step-up too.

**Addresses from before.** Migration 0050 leaves every address that existed unconfirmed, except
a directory account's. None of them links a provider's person until it is confirmed
([upgrade-notes.md](upgrade-notes.md)). An admin sees them as **Not confirmed** next to the address
on the person's page (`email_confirmed: false` in `GET /api/users`), and either marks the address
confirmed after checking it is the person's, or asks the person to open Your account, where the
address has **Send a confirmation link**.

Where they are: while a provider that is on has **Link accounts by e-mail address** on, the Admin
home has the row **N addresses do not link to single sign-on** under Needs attention, for those
who may change accounts (`account.edit`), counted in their departments or companies. It counts the
local accounts without a system role (only those link) with an address nobody confirmed, leads to
People with **Address not confirmed** (`GET /api/people?flag=email_unconfirmed`), and goes away
when none is left or the setting is off. Likewise **N accounts share a confirmed address** leads
to People with **Address on several accounts** (`flag=email_duplicate`).

**Many at once**: with **Address not confirmed** set, People has **Mark addresses as confirmed**,
for an admin who checked that the addresses on the page are their people's
(`POST /api/users/email-confirmations` with `user_ids`, at most 200; `neopbx users confirm-emails
--ids 14,15`). It needs a step-up in a browser. Each account is checked as the single mark checks
it: one the admin may manage (never the own, never an owner), with an address no other local
account has as a confirmed one. Each confirmation is audited on its own (`account.updated` with
`many`); the answer lists the others in `skipped` with the reason (`account_not_found`,
`cannot_manage_account`, `owner_account`, `email_missing`, `email_already_confirmed`,
`email_confirmed_elsewhere`), and the console says how many it left out for each reason.

**When a provider's person takes over an account**, every credential the account had ends in the
same transaction (`lifecycle.EndCredentials`): console sessions with their step-ups, app sessions
and grants, sign-in challenges and the impersonations that speak for it, API tokens, passkeys, the
second factor and recovery codes, the password and its links, open app invitations, an address
change that waits, web push subscriptions, the secret of faxes sent by mail, and click to call
pairings that were approved but have not fetched their token yet. The profile picture goes as well,
and the new holder's is taken from the provider or the directory at their sign-in. The audit entry
`account.identity_linked` counts what ended, and the account's address gets `identity_linked`.
That address is the one the account had confirmed and the provider's verified one, so the person
who signed in and the account's former holder both read it. What belongs to the account and is no
credential stays: its extension and devices, forwarding, voicemail and memberships.

The extension is the account's, but what signs in to it changes hands too:

- The voicemail PIN and the PIN for shared phones are reset; the `identity_linked` mail tells the
  person to set new ones. A box without a PIN opens only from the extension's own devices where
  the box allows that, and a shared phone takes no login without a PIN.
- The web caller's and the apps' SIP logins work only through the server's socket, which needs a
  session of the account ([web-caller.md](web-caller.md)), so they end with the sessions.
- Phones that sign in with a password of their own (desk phones, adapters, SIP clients, and shared
  phones logged in as the extension) keep working: a phone on a desk is a thing, not the person's
  credential, and a new password would take its line down. The audit entry names them
  (`phones_kept`, with `voicemail_pin_reset` and `hotdesk_pin_reset`), and the event log tells the
  admins (`accounts.linked_phones_kept`, mailed with the topic `accounts`), so an admin can set
  them up again when they are not the new holder's.

The same happens when an admin gives a directory account another entry
([identity.md](identity.md)).

**Network allow list**: with `console.allow_from` set, the console answers only those addresses
(the health check, the OpenAPI description at `/api/openapi.json` and the metrics stay open). A
list without the admin's own address is refused. On the server, `neopbx-server console-allow-from clear` empties it.

## Profile pictures

A person's picture comes from one of four places. Their own upload on their profile wins over
the others until they remove it; an admin who may edit the account (`account.edit`) can set or
remove it on the person's page, and that counts as the person's own. Without one, the picture
comes from the sign-in provider's `picture` claim or the directory entry's photo
(`thumbnailPhoto`, else `jpegPhoto`) at each sign-in ([identity.md](identity.md)). The job
"directory entries" also reads the directory's photos every six hours, so a photo changed or removed
there changes here without a sign-in. With a direct bind it removes none, since the server may see
less than the person does.

The server never hands on a file it was given and never sends a viewer to the provider. It
decodes the image (JPEG, PNG, WebP, or the first frame of a GIF; SVG and everything else is
refused), turns a photo upright by its EXIF orientation, cuts the middle square and encodes it
again at 96 and up to 512 pixels: JPEG, or PNG when the picture has transparent parts. Metadata
(EXIF, GPS, comments) and anything else hidden in the file is gone. An upload may have 8 MiB; a
picture from the provider or the directory 2 MiB; neither more than 10,000 pixels on a side or
24 million pixels, nor a progressive JPEG of more than 64 scans. The server decodes two pictures
at a time; others wait for their turn. One person can upload ten a minute, for themselves and for
others together (429 `avatar_rate_limited`). The copy lives in the database (`account_pictures`), so
a backup holds it and a restore brings it back, and it goes when the account is deleted.

**From the provider**: a claim that is a `data:` address of a PNG, JPEG, WebP or GIF is decoded
in place. Any other address must be https and is fetched once, beside the sign-in: through
`console/ssrfguard`, with at most two redirects (each to https), 10 seconds and 2 MiB. Only the
issuer and endpoint hosts may use the provider's allowed private networks. Every other host must
have a public address, including after a redirect. The sign-in never waits for the picture: when the
host does not answer, the person keeps the picture they had and the next sign-in tries again. A
picture refused for what it is (SVG, a broken file) is not read again until the claim changes.
The server remembers a hash of the last claim and of the last directory photo it saw: the same
one is not fetched again, also not after the person removed the picture. A new one is taken
unless the person has their own. When a sign-in brings no `picture` claim although the provider's
userinfo endpoint answered, the provider's picture is removed; the person's own stays. Without a
userinfo endpoint the picture stays, since the claim may only be missing from the ID token.

**Who sees it**: anyone who sees the person's name in a directory. That is the person; the
members of the departments the team chat reaches (their own, those `presence.view` reaches, and
outside multi-company mode the published ones); the extensions of the presence directory, which
adds the departments shared with theirs; and everyone `account.view` reaches. A picture is served
only with a session or a token, never to the meeting guest page, which shows no pictures. The one
exception is the website chat widget: a visitor sees the picture of the agent who answers their
chat when the agent agreed to it on Your account (**Show my picture to visitors of our websites**,
`picture_on_websites`) or the widget shows every agent's ([live-chat.md](live-chat.md#the-look)).
Anyone else gets 404 `avatar_not_found`, the same as for a person
without a picture.

**Routes**: `GET /api/users/avatars` lists the people the caller sees who have a picture, with
the version and the extension numbers of the presence directory, so a call screen that knows only
a number finds the picture. `GET /api/users/{id}/avatar?v=<version>&size=small|large` serves it;
with the current version the answer is `Cache-Control: private, max-age=31536000, immutable`, and
a new picture has a new version, so an address never shows an old one. `PUT` and
`DELETE /api/me/avatar` (a browser session) and `/api/users/{id}/avatar` (`account.edit`) set and
remove one; the body of a `PUT` is the image. `GET /api/me` and the console's bootstrap give
`avatar_version` (null without a picture) and `avatar_source` (`upload`, `admin`, `provider`,
`directory`). The command line has `neopbx users avatars`, `avatar`, `set-avatar` and
`remove-avatar`. The audit log has `account.picture_set` and `account.picture_removed`.

**Where it shows**: every avatar finds the picture in the list by account id, username or
extension number and shows the initials until the picture has loaded. In the console: the
account menu, the People list and a person's page, the live board's people and transfer sheets.
In the web caller: Team, favourites, colleagues, search, the transfer list, new chats and direct
chats, and above the name on the call and ringing screens (only when there is a picture). The
phone app shows it in the same places and on its call screens. The desktop app fetches a calling
colleague's picture with that phone system's session and puts it on its incoming call window and
notification. A person sets their own on Your account (**Choose picture**, **Remove picture**).

**The switch**: **Pictures from the sign-in provider and the directory** in the sign-in
settings (`pictures_from_sign_in` of `/api/settings/accounts`, `auth.pictures_from_sign_in`) is on
by default. Switched off, the server takes none, and the pictures it took go; uploads stay.

## API tokens

`npt_<12 characters>_<40 characters>`, the form the gitleaks rule finds. The store keeps the
SHA-256. A token is sent as `Authorization: Bearer`, skips the CSRF check, gets no cookie and no
session. A full token acts with its creator's permissions at every use; a scoped token with the
permissions chosen at creation that the creator still holds; a read-only token only reads. A token
of a disabled account, a revoked and an expired one answer 401 `token_invalid`. Tokens cannot make
tokens or change the account's own sign-in data.

A person acts on their own extension without a permission: their calls (placing, the live list,
hanging up, holding, transferring, parking), their phones and their keys, their status and
forwarding, their favourites, voicemail, recordings and queue log-ins, Your devices with their
live calls (`/api/me/devices`, `/api/me/calls`), the lookup of a caller, the chats that wait for
their extension, ring groups and queues, and the click-to-call routes. A browser session,
the phone app and a full token do that, and the click-to-call token on its own routes. A scoped
token does not: it reaches the account's extension only through the
permissions it carries, as it would anyone's (call.control in the extension's department places
and ends its calls, device.edit sets its keys). Code asks `routeutil.OwnExtension`, which finds no
extension for a scoped token (`access.Grants.ActsForSelf`). A route of one's own extension refuses
a scoped token with 403 `token_not_for_self` ("This token acts only through its permissions and
has no extension of its own"), not with the answer for an account without an extension
(`routeutil.RefuseTokenNotForSelf`). A route that also serves others, like the chat list, answers a
scoped token without what reaches the account through its extension. The person's own chats (direct
and group conversations, those of their departments, conversations with people outside that they
took) take `chat.view` or `chat.edit` among the token's permissions, as their own meetings take
`meeting.view`: without one the lists are empty, a conversation answers 404, and starting one,
sending files, the list of people and the chat's preferences answer 403. Presence and statuses,
in the API and on `/ws/api-events`, take `presence.view` among the token's permissions; the status
of an extension also a permission over that extension
([presence.md](presence.md#who-may-see-whom)).

The boxes and faxes the person reads take `fax.view`, `fax.send` or `fax.edit` among the token's
permissions, and the personal phonebook `phonebook.view` or `phonebook.edit`. Without one the lists are
empty, a fax, box or entry answers 404, and sending a fax or adding an entry 403.

A token can also be made for one purpose. The browser extension's token (purpose `click_to_call`,
made by its pairing, [apps.md](apps.md)) holds no permission and reaches only the routes that place
calls from the account's own extension; any other route answers 403 `token_purpose`.

| Route | Who |
|---|---|
| `POST /api/tokens` | token.create, browser sessions only, after a step-up |
| `GET /api/tokens` | any account, for its own tokens; a token without token.create lists only itself; `all=1` (or `true`) needs token.manage from a system role |
| `DELETE /api/tokens/{id}` | any account, for its own tokens (a token without token.create only itself); token.manage for anyone's |
| `GET /api/tokens/current` | API tokens only: the token, its account and the permissions the request may use now |

A token for automation on the server machine (a nightly job, a setup job that reaches the server
over ssh) is made there with a local command instead, because no browser session is there to make
it (see [Local commands](#local-commands)).

Listing and revoking one's own tokens needs no permission, so an account that lost token.create
can still end the tokens it made. A token may always list and revoke itself, a read-only one too;
it lists and revokes the other tokens of its account only when it carries token.create, so a
token given to one script cannot see or cut off the others. While signed in as someone, the
admin lists and revokes that account's tokens only when the account holds token.create, and
answers 403 and 404 otherwise. The command line's `login`, `whoami` and `logout --revoke`
use the last two routes ([cli.md](cli.md)).

## Audit log

`auditlog.Write` stores who (account, impersonator, `session`, `token`, `local` or `system`, the
address), what (the action, a target, details) and where (the department). Details whose name holds
password, secret, token, code, hash or key are stored as `[redacted]`. `GET /api/audit-log` lists
entries with filters, `limit`, `offset` and `total`: everything for a system role with audit.view,
else the entries of the departments audit.view reaches. When an administrator changes an account,
each department the person belongs to gets an entry. The same holds for an account a directory or
provider makes, for the roles their groups give or take (with the departments the person leaves),
for the directory entries about an account, whether the directory check or the person's sign-in
notices the change, for local commands such as `neopbx-server reset-password`, and for an administrator signing in as
someone (`impersonation.started`, `.extended`, `.stopped`), so the person's managers see that too.
Deletion uses the memberships before removal. Someone whose audit.view reaches only some
departments reads who did what to their members, when, and the stated reason, but not the address
the change came from (`ip` is empty) and no names or ids of directory entries (`dn`,
`previous_dn` and the entry ids are left out), which may be another department's people (decision
P151). The audit report and its export (`GET /api/reports/audit`, `/export`) leave the address out
for them the same way; `auditlog.ForViewer` decides it for all three (P151a).
An account without a department gets one server-wide entry. Entries are kept 365 days.

## Local commands

```sh
neopbx-server reset-password USERNAME                         # prints a new password
neopbx-server reset-password USERNAME --password-stdin        # reads it from standard input
neopbx-server reset-password USERNAME --remove-second-factor  # also turns the second factor off
neopbx-server reset-password USERNAME --sign-in-here          # an owner of a provider or the directory signs in here (identity.md)
neopbx-server console-allow-from show
neopbx-server console-allow-from clear
neopbx-server forget-directory-entry USERNAME [--dn DN]      # after the person's directory entry moved; ends every credential
neopbx-server forget-directory-entry USERNAME --release      # a disabled directory account lets its entry go (identity.md)
neopbx-server api-token create USERNAME --name NAME --permission P --expires-in 30d --out FILE
neopbx-server api-token revoke ID
```

They run on the server machine with the server's settings, end the account's sessions where it
applies, and write an audit entry with `via` `local`.

### API tokens made on the server

```sh
neopbx-server api-token create USERNAME --name NAME --permission P [--permission P ...] \
  --expires-in DURATION --out FILE [--read-only] [--replace]
neopbx-server api-token revoke ID
```

`api-token create` makes an API token for automation without a browser session. The rule:

- **Who may run it**: whoever can open the server's database with its settings, the same as
  `reset-password`. On an install that is root and the service user: `sudo neopbx local api-token
  ...` runs it as `neopbx`, and in the Docker install `docker exec -u neopbx neopbx-server
  neopbx-server api-token ...`. Someone who can do that can read every table anyway, so the
  command asks for no password.
- **Whose token it is**: the named account's, which must be active. The token acts as that
  account and never as more: it holds only the permissions named with `--permission`, each of
  which the account must hold when the token is made, and each counts only while the account
  still holds it (a scoped token, as in the console). A token that follows the whole account
  cannot be made here.
- **It always ends**: `--expires-in` is required (such as `720h` or `30d`, at most 366 days).
- **Notice**: the server emails the account the token's name, never the token itself. This uses
  the same mail settings and notification switch as creating a token in the console. If the
  server is stopped, it sends the queued notice when it starts.
- **It never reaches the terminal**: it goes into the file `--out` names, made with mode 0600 and
  owned by the user who ran the command. An existing file or link is refused unless `--replace`
  is given, which replaces it through a temporary file. If the file cannot be written, the token
  is revoked at once.
- **Audit**: `token.created_locally` and `token.revoked_locally`, with `via` `local`, the local
  user's name as the actor (`$USER`, or the user the command runs as), the token's id as the
  target, and the account, name, permissions and end in the details. The token itself is in no entry and no log.

`api-token revoke ID` revokes a token by its id (the 12 characters after `npt_`), whoever made
it. The account's owner sees both kinds of token under Admin › Settings › Integrations and API,
API tokens, and can revoke them there too.

## Seams for the parts that follow

- A second-factor method that takes a code implements `authn.Factor`; one with its own ceremony,
  like passkeys, answers the sign-in challenge through `authn.AnswerChallengeWith`.
- `accounts.identity_source` and `external_id` record where an account comes from: `local`,
  `ldap` and `oidc` exist ([identity.md](identity.md)); SAML and SCIM add theirs. Only `local`
  accounts sign in with a password stored here.
- The bootstrap's `nav` comes from `console/access/nav.go`: a new console page is a line there with
  its permission and panel section, and a text key `server.nav.<page>` in every language file.
- Notifications, search results and avatars answer empty lists or 404 until their features exist;
  the shapes are those of `web-ui/API-NEEDS.md`.
