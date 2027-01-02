# Sign-in through identity providers and a directory

This page is for people who work on the server. NeoPBX signs people in three ways: a password
stored here (local accounts), the password of an LDAP directory or Active Directory, and an
OpenID Connect identity provider. [accounts.md](accounts.md) describes accounts, roles and
sessions; this page describes the two outside sources.

The code: `auth/oidc` (the OpenID Connect client), `auth/ldap` (the directory client),
`console/identity` (settings, accounts, the provider sign-in), `console/routes/identity` (the
routes), `console/ssrfguard` (where the server may connect to). The tests use
`internal/fakeoidc` and `internal/fakeldap`.

NeoPBX is only a client of identity providers. NeoDesk is one too, so one provider signs people
into both. Neither product is a provider.

## Accounts

An account has an identity source (`accounts.identity_source`):

| Source | Signs in with | `external_id` | Password here |
|---|---|---|---|
| `local` | the password stored here | empty | yes |
| `ldap` | the directory's password, on the sign-in form | the entry's DN (its unique id in `directory_entry_id`) | no |
| `oidc` | a button for its provider (`identity_provider_id`) | the provider's `sub` | no |

A local account never signs in with a directory password, even when the directory has an entry
of the same name. A directory or provider account has no password link and no password change, and
`reset-password` refuses it, except for an owner with `--sign-in-here` ([below](#an-owner-who-cannot-sign-in-there)).

When a person comes back from the directory or a provider, `identity.Account` decides:

1. The account of that source is the person's: for a provider the account with that provider and
   `sub`, for the directory the directory account of that entry (its unique id, else its DN in any
   spelling). Its
   names follow the source, and its e-mail address too, as a confirmed one: a directory's always,
   a provider's only when the provider says it is verified. A disabled account is refused.
2. Otherwise, for a provider with **Link accounts by e-mail address** on and a verified address,
   the one local account that has that address as a confirmed one (`email_confirmed`: an admin
   set it, or the person opened the link mailed to it; [accounts.md](accounts.md#e-mail-addresses))
   becomes the provider's account. An address someone typed and never confirmed links nothing,
   so nobody can catch a colleague's first sign-in by typing the colleague's address. Every
   credential the account had ends, the audit log says `account.identity_linked` with what ended,
   and the account's address gets the mail `identity_linked`. An account with a system role is
   never linked this way.
3. Otherwise, with **Create accounts at sign-in** on, a new account (`account.created_at_sign_in`).
   A name another account has is refused (`account_signs_in_otherwise`); NeoPBX never takes over
   an account by its name.
4. Otherwise the sign-in is refused with `no_account`.

**Directory entries.** A directory account keeps the DN of the entry it was made for, and the
entry's unique id where the directory gives one: an attribute the directory sets once for each
entry and never changes, `entryUUID` (RFC 4530: OpenLDAP, 389 Directory Server and others) or
`objectGUID` (Active Directory). **Unique ID attribute** in the directory settings names it
(`attr_entry_id`); empty, the server takes the first of the two an entry has. The id is kept as
`<attribute>:<value>` in `accounts.directory_entry_id` (a binary `objectGUID` as hex), filled in at
the first sign-in, or by the job "directory entries" the first time it finds the entry at the
account's DN. **Test connection** with a name says which attribute it found, or that there is none.

With the id, a sign-in finds the account by the id wherever the entry is now: an entry renamed or
moved, alone or with its OU, signs in to its account, which takes the new DN
(`account.directory_entry_moved` with both DNs). An entry at the account's DN with another id is
another entry, made after the account's was deleted, and never signs into it. Without the id the
DN alone decides, as below; then a renamed or moved OU looks to the server like entries that are
gone, and each account needs `forget-directory-entry`.

Name an attribute in **Unique ID attribute** only when the directory sets it and people cannot
change it in their own entry. As a guard against one they can change, an id found under another DN
counts as the account's entry only when the entry's name attribute still gives the account's name.
Otherwise a sign-in goes on as without the id (by DN, then by name), and the job treats the answer
as unclear and changes nothing. An entry renamed and moved at once is then not found by its id.
If the directory gives two people the same id, the account that already has it keeps it. The
other person can still sign in at their own DN, but the account does not take the shared id.
An account the job follows by its DN alone is gone when another account's entry, found by its id,
now sits at its DN: its own entry left and another person's entry moved into its place. The job
disables it like any account whose entry is gone, which ends its sessions and tokens, and
leaves its extension's phones emergency calls only ([accounts.md](accounts.md)).
An id value that a colleague's entry carries too disables nobody: the owner's entry is still at
its own DN.

A DN belongs to one directory account, in every spelling of it: the server keeps
`accounts.directory_dn_key`, the one spelling `ldap.SameDN` reduces a DN to, unique (migration
0072), and the job's follow, the sign-in and `forget-directory-entry` compare by it. The job does not
move an account to a DN another account has, and a sign-in that would do so is refused with
`account_signs_in_otherwise`. When the account that holds the DN is disabled (the gone account
above), an admin whose `account.edit` reaches the whole server (a system role, not a department
manager, since only the server's local command binds the account again) lets its entry go: on the
person's page, **Let the directory entry go** (a step-up),
or on the server `neopbx-server forget-directory-entry USERNAME --release`. The account's DN and id
are cleared, it stays disabled, the audit log says `account.directory_entry_released`, and the next
sign-in of the person whose entry moved there takes the DN. An active account keeps its entry
(`directory_release_needs_disabled`).

The server fills the keys when it starts, before it serves a sign-in. A DN that one account holds
gets its key at once. Where two directory accounts already held one DN before the key, the
directory's own entry at that DN decides at the next directory check, never the accounts' age
(decision P151): the account whose entry id is the entry's keeps it, else the one whose name is the
entry's name. The others let it go, and when no account or more than one matches, or the DN holds
no entry, all of them do. Until that check, such a DN has no key and every sign-in onto it is
refused. Each account that lets its DN go gets an audit entry `account.directory_entry_released`
with reason `shared_dn`, and the directory settings list it under **Released directory entries**. An account without a DN is gone for the job,
waits and is disabled like any other, until an admin gives it an entry with
`forget-directory-entry`.

Another entry that the user filter finds for a name and whose name attribute gives the same account
name never signs into the account: the sign-in is refused with `account_signs_in_otherwise` and the
audit log says `auth.directory_entry_refused` with both DNs (and both ids). This matters where the name attribute is not unique,
such as `uid` in several containers, or a user filter that searches the mail address. No sign-in
takes an account by its name, not even one without a DN.

DNs are compared as the directory compares names (`ldap.SameDN`), so a directory that hands back
the same entry in another spelling still lets the person in: attribute types in any letter case,
by name, alias or OID (`cn`, `commonName` and `2.5.4.3`); values in any letter case, escaped or not,
in either Unicode form of an accented letter (NFC); spaces before and after a value (an escaped
`\20` too) and between the parts; the attributes of a multi-valued RDN in any order. Spaces inside
a value, the parts, their order, types and values count. A property test with generated DNs holds
both sides: every spelling of an entry matches, and no changed entry does.

When a person's entry moved to another DN, give the account the new one on the server:

```sh
neopbx-server forget-directory-entry USERNAME --dn 'uid=lea,ou=staff,dc=fernhill,dc=example'
neopbx-server forget-directory-entry USERNAME
```

With `--dn` the entry must exist, the user filter must find it, and its name attribute must give
the account's name. The account keeps the entry's id. An entry at the account's own DN with
another id is another entry, so the command gives it to the account as it would one of another
DN. Without it the command asks the directory for the entries that would sign in
under the name (the user filter with any name, whose name attribute is that name) and takes the one
it finds. With none or more than one it refuses, lists the DNs it found and asks for `--dn`. An
entry another account has (its DN or its id) is refused. The command reads the directory's settings and the server's
secret, so it runs where the server runs, like `reset-password`.

The new entry may be another person's (a directory that reuses a name), so a change of entry is a
change of holder: everything that signed in to the account before ends, as when a provider's
person takes over a local account (`lifecycle.EndCredentials`): console and app sessions, API
tokens, passkeys, the second factor and recovery codes, app invitations, the extension's voicemail
PIN and PIN for shared phones, and the rest. Phones that sign in with a password of their own keep
working and are named ([accounts.md](accounts.md#e-mail-addresses)). The command prints what ended
and those phones, and the audit entry `account.directory_entry_changed` names both DNs and counts
it. The person signs in with the directory password and sets up passkeys, a second factor and
tokens again.

**When the entry is gone.** A directory account signs in only while the directory has its entry,
also without the password:

- A passkey sign-in or step-up of a directory account asks the directory each time for the entry,
  with the user filter, inside the base DN as a password sign-in searches: by its id where it
  moved, else at its DN. It passes only when the filter finds the entry, it is the account's own
  (the same id), and Active Directory does not mark it disabled (`userAccountControl`); otherwise
  it is refused with `account_disabled`.
  While the directory cannot be reached it is refused with `directory_unavailable`, as a password
  is: during a directory outage passkeys do not let directory accounts in. Local and provider
  accounts never ask the directory, and their passkeys work as before.
- Sessions, app sessions and API tokens do not ask the directory at each request. The job
  "directory entries" (`identity.CheckEntries`) asks every 15 minutes for the entry of every
  directory account. First at its DN; when the DN has no object, or holds an entry of another id,
  it looks for the account's id under the base DN, with the user filter. An entry found there
  moved: the account takes the new DN, audited as `account.directory_entry_moved`, and nobody is
  disabled. So a renamed or moved OU, with any number of people in it, only changes their DNs.
- It disables an account only on a clear answer for that one entry: the entry is **missing** (no
  object of the DN, and the id nowhere under the base DN), **disabled** (Active Directory's
  `userAccountControl`), or **replaced** (the DN holds an entry of another id, and the account's id
  is nowhere under the base DN). It acts only when the next run, at least seven and a half minutes
  later, hears the same, so a directory that answers wrongly for a moment (a replica catching up)
  disables nobody. A replaced entry is another person's, so its account also loses every
  credential at once (below), and the job never gives it to the new entry: an admin does, with
  `forget-directory-entry`, and the next run enables it. Without ids the job cannot see an entry
  deleted and made again between two runs: the new entry's person then signs in to the former
  holder's account.
- An answer that found less than it should proves nothing and changes nothing: an entry the user
  filter does not find or that is outside the base DN and whose id is not found under it (a filter
  or base an admin just changed by mistake looks the same), a referral, a malformed DN, two entries
  of one id. A directory that cannot be reached, or does not let the service account bind, stops
  the run. A search the directory refuses for one entry (a right the service account lacks on one
  OU, a limit, an error) is that entry's alone: the job checks the others and counts it. What an
  admin does to the account while the job runs wins over the job.
- Accounts whose entry the job could not check (a refusal, an unclear answer, a directory that
  cannot be reached) for longer than **Not checked for (hours)** (`unchecked_alert_hours`, 24 by
  default) are marked (`accounts.directory_unchecked_late`). The Admin home shows **N directory
  accounts could not be checked** to those who may change them, leading to People with
  **Directory entry not checked** (`flag=directory_unchecked`), and the event log says
  `accounts.directory_unchecked` once when the first account is marked (mailed with the topic
  `accounts`). The mark goes when the entry answers clearly or the account signs in with its
  directory password.
- When the directory says of too many entries at once that they are gone (all of two or more, or
  at least three and **Hold back from (%)** of them, `hold_back_percent`, 50 by default), the job
  takes that for a fault of the directory or its settings and disables nobody. Only clear answers
  for active accounts count towards that share. The Admin home
  shows **The directory check held back** to those who see the sign-in settings, and the event log
  says `accounts.directory_check_held` once. With ids this is a second net; without them it is the
  only one against a renamed OU, so set it lower than the share of people in your largest OU.
  When people really left at once, an admin raises it for one run or disables the accounts by
  hand.
- A disabled account's sessions and app sessions end and its API tokens are refused. Each one is
  audited (`account.directory_entry_gone`, with the DN and `missing`, `disabled` or `replaced`,
  and for `replaced` both ids and what ended), the event log
  names them (`accounts.directory_disabled`, mailed with the system notification topic
  `accounts`), and the Admin home shows **N directory accounts were disabled** to those who may
  change accounts, leading to People with **Directory entry gone**.
- It is reversible: when the account's own entry is back, the next run enables the account again
  (`account.directory_entry_back`, `accounts.directory_enabled`); its sessions stay ended. An
  entry Active Directory disabled and enabled again is the same object, and so is an entry of the
  same id (one restored from a recycle bin): its API tokens and passkeys work again. Followed by
  its DN alone, an entry the directory had no object of and has again may be another person's (a
  directory that reuses a name), so the account comes back as after a change of entry: every
  credential ends (above), the audit entry counts what ended, and the person signs in with the
  directory password. An account an admin enabled or disabled
  meanwhile is the admin's: the job never enables it again. Enabling an account whose entry is
  still gone lasts until the job hears it twice more. Giving the account another entry (`forget-directory-entry`) lets the next run
  enable it.

So an account whose entry was removed or disabled keeps working through what it opened before for
at most 30 minutes (the next run and the one after), and its passkeys stop at once. While the
directory cannot be reached, nothing is disabled: sessions and tokens keep working until they end
or the directory answers again. With the directory switched off, nothing is asked and directory
accounts keep their passkeys, sessions and tokens.

**E-mail addresses from a provider.** `email_verified` speaks of the `email` claim. An address read
from another claim (**E-mail claim**) counts as verified only when it is the `email` claim's
address, and a userinfo answer that names another address than the ID token without its own
`email_verified` makes it unverified. An unverified address never replaces the address of an
existing account and never links one (rule 2); a new account starts with it as an unconfirmed one.

**A provider that never verifies addresses.** Link accounts by e-mail address is refused (409
`link_needs_verified_addresses`) for a provider whose discovery document lists the claims it sends
without `email_verified`, as Microsoft Entra ID's does: such a provider never says an address is
verified, so the setting would link nobody, and its `email` claim is one people and tenants can
set. The check runs when the setting is switched on and when the issuer changes. A provider whose
document lists no claims, or cannot be read at that moment, passes; each sign-in still links only
a verified address.

**Linking an account by hand.** On a person's page, **Change sign-in method…** (or
`PUT /api/users/{id}/sign-in-source`, `neopbx users sign-in-source`) decides where the account signs
in (`identity.LinkAccount`):

- at a provider, as the person with that `sub`. An account is the provider's from then on, as if the
  person had signed in for the first time; the audit entry of a refused sign-in
  (`auth.provider_sign_in_failed`) has the `subject` and the username the provider gave, so an admin
  can copy it from there when the provider does not show it;
- at the directory, as the entry with that DN, or without a DN as the only entry that signs in with
  the account's username. The user filter must find the entry, and its name must be the account's;
- with a password here again. The account has none until somebody makes a password link.

Whoever signs in afterwards may be another person, so every way in from before ends
(`lifecycle.EndCredentials`, as for a link by address), phones with a password of their own keep
working and are named, and the person gets the mail `identity_linked` (not when the account becomes a
local one: the password link tells them). The audit log says `account.identity_linked` or
`account.identity_unlinked` with who did it, the source before and after, and the provider's `sub` or
the DN (a department's manager does not see DNs). A person of a provider or an entry has one account:
`provider_subject_taken` and `directory_entry_taken` refuse a second one.

It takes `account.edit` in every department and a step-up in a browser session; an account with a
system role follows the rules of the sign-in settings (below). One active owner has to keep a
password here (`last_local_owner`; one who has none yet does not count), so that a provider or a directory that is down or set up wrongly
never locks everybody out.

### An owner who cannot sign in there

When the provider or the directory no longer lets an owner in, root on the server does:

```sh
sudo neopbx local reset-password USERNAME --sign-in-here                                           # native
docker exec -it -u neopbx neopbx-server neopbx-server reset-password USERNAME --sign-in-here       # Docker
```

The account signs in with a password here from then on, and the command prints a new one
(`identity.SignInHere`). Without the option the command changes nothing and names it.

- Its sessions, app sign-ins, passkeys, API tokens, open links and app invitations end, and what the
  provider's check had set is cleared. Nothing the provider had stopped works again.
- The role and the extension with its phones and PINs stay. An authenticator app stays the second factor;
  `--remove-second-factor` turns it off too. A second factor that was a passkey is off, with its recovery
  codes, as the passkeys are gone; the command says so.
- On the VM image, **New password for an account** on the VM's screen asks whether to do this.
- A disabled account stays disabled; another owner enables it.
- A later sign-in at the provider or the directory does not link the account again. An owner can, with
  **Change sign-in method…**, while another owner has a password here.
- Only for owners. For everybody else an owner changes the sign-in method in the console.
- The audit log has `account.identity_unlinked` and `account.password_reset_locally`, both with `via` `local`.

No API route does this.

## Roles from groups

Each provider and the directory have a default department, a default department role and a
group map: rules of a group, a role and, for a department role, a department. System roles
(never owner) may be in a rule only when the owner saves it; the server refuses anyone else with
`only_owner_assigns`, and keeps such rules as they are when someone else changes other fields.

At a sign-in the matching rules give, per department, the highest role, and the highest system
role. A person no rule matches gets the default department and role. In multi-company mode only
the department of the highest role stays. When the map has rules, the groups decide at every
sign-in: memberships the groups no longer give are removed (`account.roles_synced`). Without
rules a new account gets the default and an existing one keeps what an admin gave it. The owner
role is never given or taken this way.

When the directory cannot say a person's groups (the group search fails), the sign-in goes on and
the roles stay as they are. A person without an account cannot sign in until the groups can be read.

A provider's token without the groups claim means no groups, as an empty list does. Two cases differ:

- The signed ID token names the claim in `_claim_names`, as Microsoft Entra ID does for a person in more
  than 200 groups. The roles stay as they are, also when the person left a group, and the audit log says so once a
  day (`account.roles_kept`). A new account gets the default.
- The provider has sent the claim before, and this time it granted fewer scopes than the server asks for, or its
  token answer does not name the granted scopes. When the sign-in would change the person's roles or make a new
  account, it is refused (`provider_refused`). An owner gets in and keeps their roles; the audit log says so once a
  day (`account.roles_kept`).

A directory group matches a rule by its full DN (when the rule is written as a DN of several
parts), by its CN, or by the group name a group search found. A provider group matches by its
name in the groups claim.

## The provider sign-in

1. The sign-in page lists the enabled providers (`GET /api/auth/sign-in-options`). A provider with an icon shows it beside its name.
2. `GET /api/auth/oidc/{id}/start` makes a state, a nonce and a PKCE verifier (S256, on by
   default), stores them in `oidc_sign_ins` (the state as its SHA-256, the verifier sealed), puts
   the state into the cookie `neopbx_oidc` (HttpOnly, SameSite=Lax, path `/api/auth/oidc`, 10
   minutes) and sends the browser to the provider.
3. The provider sends the browser to `GET /api/auth/oidc/callback` on the host the sign-in started
   on, where the cookie is. The callback works only when the cookie holds the state, and once: the
   row is taken out of the table before anything else. The address to register at the provider,
   which the provider settings show (`GET /api/settings/oidc/redirect-url` before a provider is
   saved), is on the console address when one is set
   (`NEOPBX_PUBLIC_URL`, the address mails link to), else on the host the admin uses; a sign-in
   from another host name needs that host's address registered too.
4. The code is exchanged; the ID token must be a JWS with one asymmetric signature (no `none`, no
   HMAC) by a key of the provider's JWKS, its `iss` the provider's issuer, its `aud` the client ID
   (and `azp` the client ID when it is there), `exp` not past and `iat` not ahead (one minute of
   leeway), `nonce` the sign-in's, `sub` set. The userinfo answer must name the same `sub`.
5. The account is found, linked or made, and a session starts. The session remembers the
   provider, so the sign-out can send the browser on to the provider's sign-out when the provider
   has **Sign out at the provider too** on (`provider_sign_out_url` in the answer of
   `POST /api/auth/logout`).

A refusal sends the browser to `/login?error=<code>`: `sign_in_ended`, `provider_unavailable`,
`provider_refused`, `no_account`, `account_disabled`, `account_signs_in_otherwise`,
`external_name_invalid`. Each writes `auth.provider_sign_in_failed`. Provider accounts get no
second factor here; the provider asks for one.

A console built for a base path (`NEOPBX_UI_BASE=/pbx` when the web app is built) is served under
it, and the server reads that base from the build's page, so it needs no setting of its own. Every
redirect of the sign-in stays under it: a refusal goes to `/pbx/login?error=<code>`, the way back
(`return_to`) must lie under `/pbx/` also after its dot segments, a sign-in without one opens
`/pbx/`, a step-up comes back under it, and the provider's sign-out returns to `/pbx/login`, the
address to register at the provider. The callback stays at `/api/auth/oidc/callback`. So do the links
the server writes for people to open, in answers and in mails: password, invitation, confirmation and
meeting links, the kiosk path of a wallboard and the buttons of its other mails.

**Step-up**: a provider account has no password to prove. `GET /api/auth/oidc/step-up` sends it to
its provider with `prompt=login` and `max_age=300` (`identity.StepUpMaxAge`, five minutes). The
callback sets the session's step-up only when the ID token names the same person (`sub`) and an
`auth_time` inside those five minutes (plus the minute of clock leeway); a token without
`auth_time` is refused. It comes back to the page with `?step_up=<answer>`:

| Answer | When |
| --- | --- |
| `done` | the step-up counts |
| `not_signed_in_again` | `auth_time` is older: the provider let the person through on an earlier sign-in |
| `no_sign_in_time` | the ID token has no `auth_time`: the provider confirmed but did not say when (Microsoft Entra ID until an administrator adds the optional claim) |
| `other_person` | someone else signed in at the provider |
| `too_late` | the step-up took longer than the sign-in waits (ten minutes) |
| `refused` | the provider answered with an error (also when the person cancelled there) or its token failed a check |
| `unavailable` | the provider could not be reached or is switched off |
| `signed_out` | the session that asked ended (signed out, timed out, or this browser signed in anew) before the provider answered; the console offers the sign-in page |

Each failure writes `auth.step_up_failed` with the answer as `reason`. The browser's `neopbx_oidc` cookie holds the states of up to four sign-ins at once (two tabs that each confirm a change); each callback takes out only its own. A stored step-up outlives its session (`session_id` becomes NULL), so the callback still knows where it came from.

The two parameters together work with the providers we know of. One that honours `prompt=login`
asks every time. authentik honours `prompt=login` only once per session (its authorize view keeps
the last sign-in it forced and lets every later `prompt=login` through on the old one) and ignores
`max_age=0`, but asks again whenever its sign-in is older than a `max_age` above 0. A step-up
inside five minutes of a sign-in at the provider therefore passes without a new password, which is
the window the server accepts anyway. A provider that ignores both never re-authenticates: its
step-up is refused with `not_signed_in_again` once its sign-in is older than five minutes, and the
person gets in by signing out at the provider and signing in there again. In those five minutes
they can add a passkey, which steps up without the provider from then on. The server never accepts
the provider's word without `auth_time`. The phone and desktop apps confirm the same way in the system browser
([app-sign-in.md](app-sign-in.md), "Step-up through the identity provider").

**`auth_time` and the providers that leave it out.** Microsoft Entra ID sends `auth_time` only as an
optional claim an administrator adds to the app registration (Microsoft: "Optional claims
reference"); its discovery document does not say it takes the `claims` parameter. So:

- every sign-in asks a provider whose discovery document says `claims_parameter_supported` for
  `auth_time` as an essential claim (`claims={"id_token":{"auth_time":{"essential":true}}}`, OpenID
  Connect Core 1.0, 5.5), which such a provider must then send; others get no `claims` parameter;
- each sign-in notes in `oidc_providers.auth_time_claim` whether its ID token carried `auth_time`
  (`sent`, `missing`, `unknown` before the first), and nothing else of the token. The provider's
  answer has it, with `kind` (`oidc.ProviderKind`: `microsoft_entra_id`, `keycloak`, `authentik` by
  the issuer address, `""` for others). The provider list in Settings says under a provider with
  `missing` what to change, and the provider sheet says so too, for Microsoft Entra ID already before
  the first sign-in and after **Test discovery** (whose answer has `kind` and `asks_auth_time`);
- a step-up whose token has no `auth_time` is refused with `no_sign_in_time`, its own sentence and
  a link to the provider check page of the website (`identity_provider_kind` of `GET /api/me` picks
  the section).

The console opens the step-up in a window of its own (`lib/identity/provider-step-up.ts`): the
callback brings that window back to `/step-up?attempt=<id>&step_up=<answer>`, which hands the
answer to the page on a `BroadcastChannel` and closes. The page keeps what the person typed and
sends the request again after `done`; any other answer shows why in the dialog, with Try again.
Where no window opens (a blocked pop-up, a desktop app without the step-up window) the page goes to
the provider itself and comes back with `?step_up=<answer>`, which it says once.

`.github/authentik` holds a real authentik (the version pinned in `up.sh`) for the nightly test
`web-ui/e2e/identity/authentik-step-up.spec.ts`, which runs two step-ups in one authentik session
with the window in between:

```sh
.github/authentik/up.sh start stepup                 # prints the issuer, waits until it answers
AUTHENTIK_ENV="$(.github/authentik/up.sh env-file stepup)" NEOPBX_URL=... E2E_SECRETS_DIR=... \
  npx playwright test identity/authentik-step-up
.github/authentik/up.sh stop stepup
```

**When a person signs out at the provider or leaves it.** A provider account signs in through the
provider each time it uses the provider's button, but a passkey, a session, an app session or an API
token never asks the provider by itself, and OpenID Connect has no lookup by `sub` like the
directory's search. Three things tell the server; the last one needs nothing from the provider:

*Back-channel logout* (OpenID Connect Back-Channel Logout 1.0, `identity.ProviderLogout`). The
provider's server posts a signed logout token to `POST /api/auth/oidc/{id}/backchannel-logout`, the
**Back-channel logout URI** of the provider's settings, to be registered at the provider. The token is
checked in full before anything ends (`oidc.VerifyLogout`): one asymmetric signature by a key of the
provider's JWKS (no `none`, no HMAC), `typ`, when it has one, `logout+jwt` or `JWT`, `iss` the provider's issuer, `aud` the client ID, `iat` not
ahead, `exp` not past (without `exp`, `iat` at most ten minutes ago), the back-channel logout event in
`events`, no `nonce`, a `jti` this server did not take before (`oidc_logouts`, kept until the token
would be refused by its age), and a `sid` or a `sub`.

- With a `sid`, the browser sessions and app sign-ins that came from that session of the provider end.
  With a `sub` next to it, so do the person's sign-ins from before the server kept the provider's session
  (migration 0107), since any of them may have come from it.
  The server keeps the SHA-256 of the ID token's `sid` with each (`provider_sid_hash`). A `sub` next to
  it must be the account's. A sign-in from that session that is still on its way is refused.
- With a `sub` alone, every browser session and app sign-in of the account ends, whatever way it came,
  and `provider_signed_in_at` is cleared: while the sign-in age below is set, its passkeys and API
  tokens stop until the person signs in at the provider again. Without a sign-in age they keep
  working, because a sign-out is not proof that the person left.

Anything else ends nothing and answers 400 `invalid_request`, the same for every reason; the server's
log says which check failed, never what the token held. While the provider's keys cannot be read the
answer is 503, and the server asks the provider again every five seconds at most, however many tokens
arrive. A provider that is switched off here is not heard. The route needs no session and stays
open whatever the console's allow list says. The audit log has `auth.provider_logout` with the
provider as the actor, the scope and how many sign-ins ended. A closed session closes its sockets
within five seconds; a call on them ends after the grace time, an emergency call does not
([web-caller.md](web-caller.md)). Keycloak and authentik send logout tokens; Microsoft Entra ID sends
none.

*Front-channel logout* is not taken: there the provider's page loads an address of the console in the
person's browser, without a signature, so the server could not tell the provider from anybody else.

*Refresh tokens* (`identity.CheckPeople`, the job "provider people"). With **Ask the provider about
each person every (hours)** set (`refresh_check_hours`, 0 to 168, 0 by default: off), sign-ins ask for
the scope `offline_access`, and the server keeps the refresh token of each account's last sign-in,
sealed with its secret (`oidc_refresh_tokens`). It uses each one that often. When the provider answers
`invalid_grant`, the account's sign-ins end as with a `sub` alone, audited with the reason
`refresh_refused`. Until the person signs in at the provider again, nothing else lets them in either,
whether or not a sign-in age is set: passkeys, app sign-ins, API tokens and faxes sent by mail are
refused as below (`accounts.provider_sign_in_due`). Desk phones keep working, as they do for every
account that cannot sign in. The account is not disabled: a provider also ends refresh tokens after times
of its own (Keycloak an offline session after 30 idle days), and the person then only signs in again. Any
other answer, and a provider that is down, change nothing.

When an answer is lost on the way, the provider may have replaced the token. If it refuses the old one
then, the server forgets the token and cannot ask about the person any more. They stay signed in for 7
days, and then sign in at the provider again as above (reason `provider_sign_in_due` in the audit log). A
sign-in or step-up at the provider before that starts anew.

The last owner is never locked out by this. While no other active owner is known to have a way in
(`lifecycle.LastOwner`: a password here, the directory, or a provider that has not asked for a new
sign-in), the owner's sign-ins, passkeys and tokens go on, the audit entry has `last_owner`, and the
server's log warns. As soon as another owner can sign in, the provider's word counts for the first one too.
The server knows only that the other owner has a password, or a provider that is on, not that they
still know it or that the provider lets them in. A sign-in age, when one is set, counts for the last owner as
for everybody. Should no owner get in, root on the server lets one back in
([above](#an-owner-who-cannot-sign-in-there)).

The tokens go when the setting is switched
off, when the issuer, the client ID or the token address changes, and with everything else that ends
when an account changes hands. `refresh_token_sent` says whether the last sign-in brought one; the
provider's settings warn when it did not.

SCIM, where the provider's directory deactivates the user here, is not built (#1071).

*A sign-in age*: **Sign in at the provider again after (days)** per provider
(`fresh_sign_in_days`, 0 to 3650, 0 by default: off). With it set, an account of the provider must
have signed in or stepped up at the provider within that many days
(`accounts.provider_signed_in_at`). After that, until it does:

- a passkey sign-in or step-up is refused with 403 `provider_sign_in_needed`;
- an API token gets 401 `provider_sign_in_needed`;
- a session and an app session end with 401 `session_provider_sign_in`, and the sign-in page and the
  phone app ask for a sign-in again;
- the console and app sockets of the account close;
- the person cannot send faxes by mail.

A person the provider no longer has cannot sign in there, so their account stops within that many
days of leaving. A logout token for the person stops it at once, and a refused refresh token does without
a sign-in age too. Turn it on when people can leave the provider without an admin here hearing of it.
The shorter the days, the sooner the account stops, and the more often everyone signs in at the
provider. The audit log records each refused passkey sign-in with `provider_sign_in_needed`. Local
and directory accounts are never asked.

A directory account steps up with its directory password. The password must prove the session's
own account: when the directory's entry for the account's name belongs to another account now, the
step-up fails. Either kind of account adds its first passkey after such a step-up.

A provider's `picture` claim becomes the person's profile picture, fetched beside the sign-in
using the provider's allowed networks only for its issuer and endpoint hosts. The sign-in never
waits for it (see "Profile pictures" in [accounts.md](accounts.md)). Answers of the token and
userinfo endpoints may have 4 MiB,
because a provider may put an uploaded picture into both as a `data:` address.

## Sign-in button icons

Open Settings, Single sign-on, and edit a saved provider. Choose a file next to the button name
to upload and preview it. **Remove icon…** clears it after confirmation. Both actions apply
immediately. A button without an icon shows its label on its own.

The limit is 128 KiB (131,072 bytes). The server checks the PNG signature, the RIFF/WebP header
or an XML document with an `svg` root in the SVG namespace; a PNG or WebP icon must be 1 to 1024
pixels on each side (`icon_invalid` otherwise). SVG documents with a document type
or entity references are refused. The browser loads the image from the console in an `img`
element. Image loading disables SVG scripts and external resources. If someone opens the image
URL directly, the response policy sandboxes the document, blocks scripts and external resources,
and allows inline styles. The response sends the checked media type with `nosniff`.

The database stores the image, its checked type and its SHA-256 with the provider. Provider
responses give `icon_set` and an admin preview `icon_url`. The public sign-in options give
each enabled provider's public `icon_url`. Both URLs are empty without an image and include
the content hash when one is present. Public images at the current version can be cached for
one year. After removal, replacement or disabling the provider, the server answers 404 for an
old public URL. A browser that already cached the image can retain those bytes until expiry.

## The directory sign-in

A name without an account here, and a directory account, sign in on the normal form: the server
binds the service account, searches the person with the user filter (exactly one entry), binds as
the person with the typed password, and reads the groups from `memberOf` or with the group
filter (as the service account). The lockout counts these attempts like any other. A directory
that cannot be reached answers 503 `directory_unavailable`. A second factor of a directory account
is asked for as for a local one.

Connections are StartTLS by default, LDAPS or plain on request. Certificates are verified against
the system's authorities and an optional CA certificate unless **Skip certificate check** is on.

**The directory sync** (`identity.SyncDirectory`). Without it an account's names, address and roles
follow the directory only when the person signs in. With **Update accounts from the directory every
(hours)** set (`sync_hours`, 0 to 168, 0 by default: off), the job "directory sync" does for every
active directory account what a sign-in does for one: names, the mail address and, with a group map,
the roles. With **Create accounts ahead of the first sign-in** on (`sync_create`, off by default) it
also makes an account for every person the user filter finds, under the same rules as a first
sign-in. **Sync now** in the directory settings (`POST /api/settings/ldap/sync`, `neopbx ldap sync`)
first shows what a sync would do (`dry_run`) and runs it once that is confirmed.

- It lists the people with the service account (`ldap.People`, the user filter with any name, in pages
  of 500), so it needs a base DN and no direct bind. The service account has to see the groups
  (`memberOf`, or what the group filter finds).
- It never disables or deletes an account: entries that are gone or disabled are the job "directory
  entries". It leaves accounts that are not the directory's alone, also one that has an entry's
  username, never gives or takes the owner role, and takes no account by its name.
- For new accounts an entry has to be a person by its object classes (a group or a computer in Active
  Directory has a `sAMAccountName` too), not disabled, and the only one with its username.
- A search that fails, on any page, changes nothing. The settings then say that the directory did not
  answer, and the job tries again five minutes later.
- It holds back and changes nothing when the directory answers nobody while accounts are linked to it
  (`empty`), when all or **Hold back from (%)** of the linked accounts are not among the people found
  (`missing`), and when it would change the roles of that many at once (`roles`), as when the service
  account no longer sees the groups. As for the directory check, a share counts from three accounts
  on, or when it is all of two or more. The directory settings say why, and the event log says
  `accounts.directory_sync_held` once (mailed with the topic `accounts`). An admin who changed the
  group map on purpose confirms the numbers with **Sync now** (`accept_role_changes`).
- Each account changes in a transaction of its own with its audit entry: `account.directory_synced`
  (which of name, email and dn), `account.roles_synced`, `account.created_by_directory_sync`; the actor
  is the directory. An admin's start is `settings.ldap_sync_started`. A first system role that a group
  gives tells the owners, as at a sign-in.

The entry's `thumbnailPhoto`, else its `jpegPhoto`, becomes the person's profile picture at each
directory sign-in unless they set their own (see "Profile pictures" in [accounts.md](accounts.md)).

## Where the server may connect

The issuer, the endpoints and the directory's host are typed by an admin, so every connection
goes through `console/ssrfguard`: the dialer checks the address each connection goes to (after
the name was resolved, also after a redirect) and refuses loopback, private, link-local,
multicast and reserved addresses, unless the address is inside one of the target's **Allowed
private networks**. Cloud metadata addresses are refused always. An issuer may be plain http only
when the provider has allowed networks.

## Secrets

The client secret and the bind password are sealed with the server's secret like the TOTP
secrets. The API never answers them: `client_secret_set` and `bind_password_set` say whether one
is stored. In a change, a secret left out stays, an empty one is removed. Audit entries name the
fields that changed, never their values.

## Routes

| Route | Permission |
|---|---|
| `GET /api/auth/sign-in-options` | none |
| `GET /api/auth/oidc/{id}/start`, `GET /api/auth/oidc/callback` | none |
| `POST /api/auth/oidc/{id}/backchannel-logout` | none, the provider's signed logout token |
| `GET /api/auth/oidc/step-up` | a session |
| `GET /api/auth/oidc/{id}/icon` | none, enabled providers only |
| `GET /api/settings/oidc/providers`, `GET /api/settings/oidc/providers/{id}` | integration.view |
| `GET /api/settings/oidc/redirect-url` | integration.view |
| `POST /api/settings/oidc/providers`, `PATCH` and `DELETE /api/settings/oidc/providers/{id}` | integration.edit |
| `GET /api/settings/oidc/providers/{id}/icon` | integration.view |
| `PUT` and `DELETE /api/settings/oidc/providers/{id}/icon` | integration.edit |
| `POST /api/settings/oidc/discover` | integration.edit |
| `PUT /api/users/{id}/sign-in-source` | account.edit in every department |
| `GET /api/settings/ldap` | integration.view |
| `PATCH /api/settings/ldap`, `POST /api/settings/ldap/test`, `POST /api/settings/ldap/sync` | integration.edit |

### What only an owner changes

These decide where sign-ins, password links and passwords go. They change only with an owner's session or token, else
403 `owner_only_setting` (`signinsettings.OwnerOnly`):

- the mail server: host, port, **Connection**, user name and password;
- the console address and the certificate's host name;
- a provider's issuer and endpoints, and adding a provider;
- the directory's connection: host, port, **Security**, certificate check and authority, the service account and its
  password, base DN, person filter, direct bind DN, and the attributes of the user name and the entry id;
- while a group map gives a system role: how groups are read, which is the provider's groups claim, or the directory's
  group search (base DN, filter and name attribute).

The permissions `backup.restore` and `server.ssh` reach all of this too: a restore replaces every setting and account, and
SSH gives root. By default only owners hold them, so an owner gives them to a system administrator only on purpose.

Whoever has `server.config` or `integration.edit` still sees them, without the secrets, and changes everything else. They
send the test mail through the saved mail server, test the saved directory, and test the discovery of a saved provider.
Without an owner at hand, root on the server gives one a new password: `neopbx-server reset-password USERNAME`, with
`--sign-in-here` for an owner who signs in through a provider or the directory (see above).

A test of the directory connection (`POST /api/settings/ldap/test`) lays the settings in the request
over the saved ones and connects. When it names another host, port, **Security**, certificate
check or certificate authority than the saved one, it needs the bind password in the request (400
`directory_password_required`), for a browser session and a token alike: the stored password goes
only to the server it was saved for (decision P151b). A save (`PATCH /api/settings/ldap`) follows the
same rule, and a change of a provider's issuer or token address needs its client secret in the
request (400 `client_secret_required`). When it finds the person but the search of
their groups fails, it answers with the directory's words for that.

Changes need a step-up in a browser session. An API token with the permission, as the command line
uses (`neopbx oidc ...`, `neopbx ldap ...`), changes single sign-on providers and the directory
connection, and the texts of sign-in mails ([system.md](system.md#the-texts-of-the-mails)), only
while **API tokens may change sign-in and mail server settings** is on (Settings,
Server, API tokens; `api_tokens_change_sign_in` in `/api/settings/accounts`), and else gets 403
`token_sign_in_settings_off`. The setting is off on a new server and is switched only in the console
after a step-up, never by a token. With it on, each change by a token writes its usual audit entry,
with the token as its way in, and is mailed to every active owner (decision P148). Whoever sets up
servers by script switches it on once. The same setting covers the mail server
([mail.md](mail.md), whose notice goes out through the mail server as it was) and the
certificate's host name, which the console address and so every link in a sign-in mail follow
on a server with HTTPS and no console address of its own ([certificates.md](certificates.md)), the
phone and desktop apps' sign-in settings (`PATCH /api/settings/apps`: return addresses, team ID,
bundle ID, package name, fingerprints), and the backup target of a standby server with automatic
take-over ([failover.md](failover.md)).

An account that holds a system role is itself one of these settings, because a system role carries
the right to change server settings, integrations and roles (decisions P151c, P151d). Department
roles never grant those rights, and panel access only lowers what a role grants, so these are the
accounts with a system role (`owner`, `system_admin`, or a custom role based on it). Everything about
such an account follows the rules:

- how one signs in as it: its password and password links, its mail address and whether that address
  is confirmed (a password reset goes there), its second factor and recovery codes, its passkeys, its
  sign-in method (a provider's or the directory's entry it is linked to, and releasing that entry),
  and app invitations for it;
- its sign-ins: ending its browser sessions, its app sign-ins, or the phone app's device behind one;
- its state and role: disabling, enabling or deleting it, giving or taking a system role, and its
  memberships in departments, since the highest panel level of an account's roles counts;
- its panel access, and what a system role grants: a system role's permissions and panel access, and
  the panel access of a department role that such an account also holds.

A browser session needs a step-up for these; a token needs the setting on, and the owners are told
before the change. A person changes the sign-in of their own account (password, address, second
factor, passkeys) only in a browser session, and ends their own sign-ins and devices in a browser
session or the phone app, never with an API token and never while viewing the console as another
account, after a step-up, or with their current password where the page asks for it. That proof of
their own covers their own account's sign-in and nothing else: never a role, a membership, panel
access, the account's state, a new account or a setting (decision P151e). Signing out always works.
Accounts without a system role, department roles held by none, and creating a role, which has no
holders yet, are not affected.

When an account without a system role gets one, through the console, a new account made with one,
or a directory's or provider's group mapping, what others set up to sign in as it ends in the same
transaction (decisions P151e, P151f): its browser and app sign-ins, its API tokens (not the browser
extension's, which hold no rights; the tokens end too when a system administrator becomes an owner), its open password links, app invitations and address changes
waiting for their link end, and its address counts as confirmed
only when its holder confirmed it through the mailed link (or set it up as the first owner). A
sign-in that brings the role through a mapping keeps the session it opens. The person's phone app
stops ringing until they sign in to it again; a call that is up stays up. A password reset of an
account with a system role goes only to an address its holder confirmed that way; the holder
confirms it again from their own signed-in session (the account page says so, and a note once after
each sign-in, with **Send a confirmation link**), and nobody else may mark it confirmed (409
`email_confirmed_by_holder_only`). The password, the second factor, passkeys and a provider's link
carry over. Before the role is given, the console names the account's address, where it signs in
when that is a provider or the directory, and everything another party did to how it signs in since
it was made: the account made with a password its maker chose, a password link made, a password set
through a link or on the server, the address set or confirmed by someone else, an app invitation
made, used and its set-up finished, a sign-in provider linked, the second factor removed, and by
whom. Each kind of change by one party is one line with how often and the last time, so a run of
one kind never hides another. The other owners' notice names the same. When a group mapping gives the
role, the owners get that notice too, naming the mapping as the cause, and the event log names the
sync as the one that changed the roles. A token with user rights may take over an ordinary account
by design; giving such an account a system role is the owner's decision, and this is what they see
before it.

The server's own writes follow fixed rules, each named in one place
(`console/signinproof/server.go`) and allowed only in the packages listed there: the first setup
makes the first owner; a person's own sign-in brings their password hash up to date and uses up a
recovery code; whoever holds a password link, a reset mail sent to the account's own address or an
app invitation sets the password once; a confirmation mail confirms the address it went to; the
directory decides about the accounts it holds as its settings say; a provider's sign-in links an
account as its settings say, never one with a system role; and `neopbx-server` commands on the
server itself act as root does.

The stores enforce this, not only the routes. Every function that writes one of these settings, a
provider, the directory, a standby's backup target, a role's permissions, panel access, or any of
the above about an account with a system role, takes a proof that only the one check of
`signinsettings` can make (a value whose zero refuses), or one of the server's own kinds. Whatever
route, command, import or job calls these functions, they do not write without such a proof. A
restore does not go through them: it puts a whole backup's database back, each row written under
the check of its own time (kind `restore`), and only a signed-in person with `backup.restore` after
the step-up, or `neopbx-server restore` on the server, starts one; every sign-in ends after it. A
standby's take-over is a restore. Whether an account holds a system role is read under a lock on its
row in the write's own transaction, so a role given meanwhile is the role the write sees. A write
refused for want of a proof answers as a refusal with its sentence (403 `step_up_required`,
`token_sign_in_settings_off` or `not_while_impersonating`), never as a server error. A test of the
server's code finds every function whose SQL writes these tables or the accounts' columns of
signing in, state and role, and fails for one that calls no check of a proof (it does not follow
whether the check's answer is used, or for which account); the few that write state only (a
passkey's use count, an expired session, an invitation used up) are listed with their reason.

The owners are told of a token's change of the mail server or of a system role before it takes
effect, through the mail server as it is: the first decides where mail goes, the second who the
owners are. When they cannot be told first (mail off, no owner with an address, the mail server
refusing), the token's change does not happen (409 `relay_notice_not_sent`, with the reason, in a
sentence of its own for each of the two). Every other change by a token is told after it. A change
of the system roles in a browser session needs the step-up and is not held back by mail: every other
owner gets a notice with the change whenever mail works, and the audit log has it either way. When
an owner could not be told, the audit log also has one entry `security.owners_not_told` with how
many owners there were and how many were told.

The console address (`public_url`) and the setting for tokens itself change only in a browser
session after a step-up, never by a token.

Every route that writes or tests one of these settings also says so where it is registered
(`signinsettings.Changes`, `ChangesPart`, `Tests`, or `SessionOnly` for the console address and the
setting for tokens), and one piece of code applies the setting for tokens, the step-up and the
notice to all of them (decisions P151b, P151c). This is the second net next to the stores: a test
of the server's code fails for a route that
reaches the stores of these settings or of the system roles, panel access included, without saying
so, for a route it finds
in the code but the test server does not run (`GET /metrics`, which needs a metrics token, is named
with its reason), for a handler it cannot read as a function, and for SQL outside the store that
writes the settings table or a provider table.

A person's name, a token's name and the mail sender's name may not hold what a mail program turns
into a link: anything with a scheme such as `https://` or `mailto:`, with `www.`, or a host name
followed by a path (400 `name_has_link`), since sign-in and security mails carry them. Plain dotted
names such as "J.Robert" can be saved. A mail that names a token, an app or a passkey shows the name
only when it holds nothing a mail program may link: no `@`, no word with a dot that looks like a
host name, no bracketed address, no digits with dots, no scheme and no `www.`. Otherwise it says "an
API token", "an app" or "a passkey" in the reader's language (decision P151c). Usernames show as
they are. A new username may not start with `www.`. A directory or provider that sends a name with
a link leaves the account's name as it was, and a mail to an account whose name still holds one
greets the username (decisions P151, P151b). A name the server builds itself, such as a
click-to-call token's from the browser extension's name, leaves such a part out instead. A provider
accounts still sign in through cannot be removed (`provider_in_use`).

The directory's settings are the row `ldap.directory` of `server_config`; the providers are rows
of `oidc_providers`.
