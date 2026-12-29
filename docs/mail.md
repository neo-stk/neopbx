# Mail

This page is for people who work on the server. It describes how NeoPBX sends mail: the settings,
the queue, the mails it sends and how tests read them.

The code: `console/mail` (settings, message, transports, queue), `console/brandmail` (the one
layout), `console/securitymail` (the mails about accounts and sign-in) and the routes in
`console/routes/mailsettings`.

## Settings

The SMTP settings are one row of `server_config`, key `mail.smtp`, as JSON. An admin with
`server.config` reads them under Settings, Mail, sends a test mail, and changes the sender and the notices, also with
`PUT /api/settings/mail`, after a step-up. Only an owner changes the mail server itself (403 `owner_only_setting`):
every password mail goes through it ([identity.md](identity.md#what-only-an-owner-changes)).
An API token with `server.config` may change the sender's address and name and the notice switches,
for example with `neopbx settings mail-set`, which keeps settings you leave out; `--notices`
replaces all notice switches, with omitted notices on. The mail server, port, **Connection**, user
name and password stay with a signed-in administrator after a step-up: whoever controls the relay
receives every password reset link, the owner's too, and a token carries no second factor. A token
that changes one of them gets 403 `token_sign_in_settings_off`, unless **API tokens may change
sign-in and mail server settings** is on under Settings, Server. Then every active owner with an
address is mailed through the mail server as it was, before the change takes effect, also when the
token turns mail off. When that mail cannot go out (mail is off, the mail server refuses it, or no
owner has an address), the change is refused with 409 `relay_notice_not_sent` and the mail server
stays as it was ([identity.md](identity.md#routes), decisions P148 and P151). On a server on which
no mail server was ever saved, a token may set the first one; the notice then goes out through it
after the change (P151a, P151b). A server whose mail was switched off is not such a server. The
sender's name may not hold what a mail program turns into a link (400 `name_has_link`,
[identity.md](identity.md#routes)).

| Field | What it holds |
|---|---|
| `host`, `port` | The mail server. An empty host turns mail off. Port 0 is the default of the security: 587, 465 or 25. |
| `security` | `starttls` (default), `tls` from the first byte, or `none` for a relay on the same machine or network. |
| `username`, `password` | The login, AUTH PLAIN. `none` refuses a user name, so a password never goes over a connection without TLS. |
| `from_address`, `from_name` | The sender. |
| `notices` | One switch per security notice, each on unless switched off. |

The password is sealed with the server secret (the same key as the TOTP secrets) and no answer
carries it; `password_set` says whether one is stored. A save that leaves the password out keeps
it, unless it changes the host, the port or the user name: then it is refused with
`mail_password_required`, so the stored password never goes to another server. The mail server's
certificate is always checked, and a mail server address that is link-local (where cloud metadata
services answer) is refused.

`POST /api/settings/mail/test` sends a test mail at once, outside the queue, and answers the mail
server's refusal in its error (502 `mail_test_failed`).

## The queue

Every mail goes into `mail_queue` in the transaction of the change it tells about, then the route
wakes the worker. The worker (`mail.Service.Run`, a background job) sends due rows one by one over
a connection of its own. A mail that fails is tried again after 1, 5, 15 and 60 minutes, then every
3 hours, eight tries in all, then marked `failed`. The rows survive a restart. `welcome` mails wait behind every
other: they go one at a time, each after what else has come meanwhile, since an import queues up to a thousand.

While a mail waits, its text and HTML parts are sealed with the server secret, because a password
link is in them. Once the mail is sent or given up on, its body is emptied; subject, recipient,
status, tries and the last refusal stay for the outbox list (`GET /api/settings/mail/outbox`).
Housekeeping deletes rows after 30 days.

## The mails

Mail always uses the console address under Settings, Server, even when the administrator
opens the console under a different name. First-run setup suggests the address in the browser
unless the server already has one. Without it, notifications omit the console link and footer
address, and a link mail (welcome, password link, app invitation, address confirmation) is
refused with 409 `public_url_required` when it would really go out: mail is set up, or the
request asked for the mail with `send_mail`. Without mail, an administrator still gets the link
to copy, built from the console address or, when none is saved, from the address their own
request came in on; it is never mailed. The console offers to send a link by mail only when the
server can send mail (`mail_ready` in the console's bootstrap). Whoever lacks `server.config` is
told to ask an administrator for the console address.

All mails are written in the recipient's language (the account's, else the server's default
language) from the keys `server.mail.*` in the language files, and laid out by `brandmail`: an HTML
part with the NeoPBX logo as an inline image, and a plain-text part that says the same.

| Kind | When | Switch |
|---|---|---|
| `welcome` | An account is made without a password and has an address (`send_mail` on `POST /api/users`, on by default) | none |
| `password_link` | An admin makes a password link with `send_mail` | none |
| `password_reset` | "Forgot password" on the sign-in page | none |
| `new_sign_in` | A sign-in from a browser the account has not used before | `new_sign_in` |
| `password_changed` | The own password changed, or set with a link while the account had one | `password_changed` |
| `second_factor_added` | The authenticator app or a passkey was added | `second_factor_changed` |
| `second_factor_removed` | The authenticator app or a passkey was removed, or an admin removed them all | `second_factor_changed` |
| `second_factor_locked` | Too many wrong codes after the right password, so the codes are refused for an hour ([accounts.md](accounts.md#sign-in)); goes to the person, the owners and the system admins | none |
| `token_created` | An API token was made | `token_created` |
| `email_confirm` | The person typed a new address under Your account, or asked to confirm the one they have; goes to that address with the link that confirms it ([accounts.md](accounts.md#e-mail-addresses)) | none |
| `email_changed` | A new address was confirmed; goes to the old address | none |
| `identity_linked` | A provider's person took over the account (Link accounts by e-mail address) and every earlier way into it ended ([identity.md](identity.md)) | none |
| `test` | The test mail of the settings | none |

A new browser is known by a random value in the cookie `neopbx_browser`; the store keeps its
SHA-256 per account in `known_browsers` for 400 days. The first sign-in of an account sends no
notice. A new address alone sends nothing, because addresses of phones change all the time.

Admins change these texts per mail and language on System, Mail texts; the changed texts win
over the language file's in that language only ([system.md](system.md)). The system
notifications (`system_alert`) are mails of this kind too.

## Forgot password

`POST /api/auth/password-reset` takes a username or an email address. Every active local account
it fits that has an address gets a password link by mail that works for an hour, at most one such
mail per account in five minutes. The answer is the same whether an account fits or not, and it
takes at least 400 ms either way. The `Login` rate limiter counts the requests per address.

The link is built from the console address (`NEOPBX_PUBLIC_URL`, saved `server.public_url`) and
never from the request: whoever asks chooses the request's Host, and a link to their own site would
hand them the token. The route answers 409 `mail_not_configured` while the server cannot send mail
and 409 `password_reset_unavailable` while no console address is set. `GET /api/auth/state` says
in `password_reset` whether the sign-in page offers the link.

## Tests

- `console/mail/mailtest` is an SMTP server inside the test process with STARTTLS, implicit TLS,
  AUTH PLAIN and a certificate the test trusts (`Server.Roots`). Console tests pass a transport
  with those roots in `Options.MailTransport` and run the queue with `Mail.RunOnce`.
- With `NEOPBX_MAIL_SINK_DIR` set, the transport is the sink: every mail becomes a JSON file in
  that folder (kind, from, to, language, subject, text, html, sent_at) and nothing is sent. The
  test stack sets it for every instance (`up.sh mail <name>` prints the folder), and devseed saves
  mail settings for the made-up server `smtp.fernhill.example`, so every mail path runs. The stack
  also sets `NEOPBX_PUBLIC_URL` to the instance's own address, which "Forgot password" needs. The
  browser tests read the files with `readMails()` from `web-ui/e2e/stack.ts`.
