# Certificates and HTTPS

NeoPBX holds one certificate for its public host name. The server uses it for HTTPS (the console,
the API, the web caller and provisioning) and hands the same certificate to Asterisk for SIP over
TLS. The code is in `neopbx-server/certs`; the routes in `console/routes/certificates`.

## Where the certificate comes from

| Source | What it is | Renewal |
|---|---|---|
| `acme` | A certificate from Let's Encrypt or any RFC 8555 directory, for the public host name | By the server, a third of its time before the end |
| `uploaded` | A certificate and key uploaded in the console, through the API or with `neopbx local cert import` | By you, with a new upload |
| `files` | A certificate file and a key file on the server that another tool keeps up to date | The server reads them again when their time or size changes |
| `self_signed` | A certificate the server's own authority signs, valid for a year | By the server, when a third of its time is left or the host name changes |

The setting `NEOPBX_CERT_SOURCE` (saved: `certs.source`) chooses the source. The certificate in
use is the chosen source's when it is valid now and names the public host. When it does not, the
server keeps the certificate it used before while that one is still valid (an ACME order is
running, a file is being replaced), else it uses the self-signed one. The status then says
`warning: fallback`. A first start always has the self-signed certificate, so HTTPS and SIP over
TLS work from the start, with a warning in browsers and phones.

## The store

Everything lives in the data folder, never in the database:

```
DATA_DIR/certs/                0700
  acme/cert.pem, key.pem       0600   the ACME certificate with its chain, and its key
  acme/account.key             0600   the ACME account's key (ECDSA P-256)
  acme/account.json            0600   the account's URL, directory and mail address
  acme/state.json              0600   the last order, failures and the backoff, kept over restarts
  uploaded/cert.pem, key.pem   0600
  self_signed/cert.pem, key.pem 0600
  in_use/cert.pem, key.pem     0600   a copy of the certificate in use
  in_use/state.json            0600   which one it is, and since when another one waits
  authority.pem                0600   the server's own authority, its certificate and key
  authority-next.pem           0600   its successor, only in its last two years
```

No answer of the API, no log line and no audit entry holds a private key. The status names the
certificate (names, issuer, dates, serial, SHA-256 fingerprint, key type), never the key.

## The server's own authority

The certificate of the `self_signed` source is signed by an authority the server makes for itself, the
first time it needs one. Desk phones get the authority with their settings
([provisioning.md](provisioning.md#how-a-phone-checks-the-servers-certificate)), so they go on
trusting the server when the certificate is renewed or names another host.

- Its key is made in the data folder, in one file with its certificate, mode 0600 like the other
  keys. It never leaves the server: no phone file, API answer, log line or metric has it. A backup
  holds it only when it is encrypted, together with the server's other keys.
- It can sign server certificates and nothing else: path length 0, extended key usage server
  authentication only. It is valid for ten years, which ends before 2038, where the clock of an old
  phone ends.
- Two years before its end the server makes the next one and hands out both. The next one signs from
  one year before the end on, so phones have both for a year. The server asks a phone that lacks it
  to fetch its files.
- A server from before this has a certificate that signed itself. Phones get both it and the authority
  until its renewal, which waits until they have it.
- While the self-signed certificate only stands in for the chosen source (an ACME order runs or
  failed, a file is gone), phones are told nothing about it (`Trust.StandIn`), unless they had its
  authority before or another certificate waits already.
- A restore of an encrypted backup brings the authority back, and phones go on. Without it (a backup
  without a passphrase, a new machine, a lost data folder) the server makes a new one, which no phone
  knows: Admin Home then counts the phones that do not have it (`phones_without_authority`). A phone
  that checks the server refuses it until it is set up again or the authority is loaded on it by
  hand.
- An authority file that does not read is kept as `authority.pem.unreadable` and replaced, with a
  line in the log.

Servers with a certificate from a public authority, or one an admin uploaded, do not use it.

## A certificate that waits for phones

A desk phone refuses a certificate whose authority it does not have, or that does not name the host it
was given. It can then no longer fetch what it lacks. So handing out comes before presenting
(`certs/change.go`), whatever makes the certificate change: another source, an upload, a replaced
file, an ACME order that succeeded by itself, a renewal by another authority, a new host name.

1. The new certificate is there. When the same authority signed it and it names the same hosts, it comes
   into use at once: every renewal, usually. Otherwise the manager asks which phones would refuse it
   (`Phones.Lacking`).
2. With such phones the certificate waits. HTTPS and Asterisk go on with the one in use. The phones'
   files hold the new one's authority next to the present one, and the server asks the phones to
   fetch them ([provisioning.md](provisioning.md#when-the-certificate-changes)).
3. The manager looks again every minute. The certificate comes into use when every phone took what it
   needs, when an admin goes ahead (**Use it now**, `POST /api/certificates/use-now`), or an hour before the
   one in use ends (earlier than that only for a certificate of less than ten hours: a tenth of its time).

The status says `warning: waits_for_phones`, since when it waits and by when it comes into use at the latest
(`waits.since`, `waits.latest_at`), and names the phones with the reason and their last fetch,
Admin Home counts them, and the page of a model that cannot hold both authorities says so before
the change. Without desk phones, or with phones that meet neither HTTPS nor SIP over TLS of this server,
nothing waits.

- The server keeps a copy of the certificate in use (`in_use`), because the source's own files may
  already hold the next one. A restart goes on with it, also when a file was replaced while the server was
  off, and before the phones are known. When the phones cannot be read, the certificate waits.
- HTTPS and Asterisk have one certificate for everybody, so browsers and apps get the old one too while
  the new one waits. Admin Home and the page say so, and **Use it now** ends it.
- The one in use is not renewed while another one waits, also not the server's own, so a phone that is
  never switched on holds the change back until that end and no longer. It changes only to name another host.
- A phone that already refuses the certificate in use, by what it was given, holds nothing back.
- After a new host name the server's own certificate names the old host too as long as phones use it. An
  ACME order asks for both; when the directory cannot check the old name, it orders the new one alone.
  An uploaded certificate or files that lack the old name wait. Phones get the new host with the first
  fetch after the certificate names it.
- A client that asks for a host only the waiting certificate names gets that one (SNI), so a browser at a
  new host name is not held up by phones.

## Checks

A certificate and key are refused when:

- the PEM text has no certificate, no key, more than one key, or an encrypted key;
- the key does not belong to any certificate in the text;
- the key is RSA below 2048 bits or of another kind than RSA and ECDSA (P-256, P-384, P-521);
- the certificate of the key is a CA certificate, or does not allow server authentication;
- a certificate in the text does not continue the chain from the leaf (the chain is put in order:
  leaf first, then each issuer);
- the certificate is not valid now, or does not name the public host when one is set (wildcards
  count for one level).

Each refusal has a code (`certificate_key_mismatch`, `certificate_chain_broken`, ...) and a
sentence in the request's language.

## ACME

NeoPBX uses the package `acme` of `golang.org/x/crypto` (BSD-3-Clause, maintained by the Go team)
and runs the orders itself. `autocert` from the same module was not taken: it orders a certificate
on the first handshake for a name, has no status, no switch of the directory at run time, and no
way to hand the certificate to Asterisk as a file. Fuller clients such as lego bring every DNS
provider's library as a dependency; NeoPBX answers HTTP-01 and TLS-ALPN-01 only, which the
package covers.

| Setting | Default | What it does |
|---|---|---|
| `NEOPBX_PUBLIC_HOST` | | The host name the certificate is for. Without it, the host of the console address (`NEOPBX_PUBLIC_URL`) when that is a name. Saved: `server.public_host`. |
| `NEOPBX_ACME_DIRECTORY` | `letsencrypt` | `letsencrypt`, `letsencrypt-staging` or the `https://` address of any RFC 8555 directory. Saved: `acme.directory`. |
| `NEOPBX_ACME_EMAIL` | | The account's mail address for the directory's notices. Saved: `acme.email`. |
| `NEOPBX_ACME_CHALLENGE` | `auto` | `http-01` (port 80), `tls-alpn-01` (port 443) or `auto`: HTTP-01 when the HTTP port is open, else TLS-ALPN-01. Saved: `acme.challenge`. |
| `NEOPBX_ACME_CA_FILE` | | Authorities to trust for the directory besides the system's, for a private directory. |

The public host name and the console address (`NEOPBX_PUBLIC_URL`, Settings › General, which
links in mails and passkeys use) are one address. With `NEOPBX_HTTPS` on and no console address
set, the console address is `https://` on the public host name and the HTTPS port; an `https://`
console address on another host is refused at the start and when either is saved (409
`console_address_mismatch`). Behind a proxy (`NEOPBX_HTTPS` off) the two may differ: the proxy's
name is the console address, the public host name the one phones use for SIP over TLS.

Since the console address can follow it, an API token changes the public host name only while
**API tokens may change sign-in and mail server settings** is on (403 `token_sign_in_settings_off`
otherwise), and each such change is mailed to every active owner ([identity.md](identity.md#routes)).
A token's save that keeps the host name, or changes only the other settings, is not affected.

An order needs a host name (not an IP address) that points at this server, and port 80 or 443
open to the internet. The account is registered once per directory and kept. The order runs in
the background; the console and `neopbx certificates status` show it.

Renewal and failures:

- A certificate is renewed when a third of its time is left (30 days for Let's Encrypt's 90), a
  little earlier by a jitter of up to a thirtieth of its time that comes from its fingerprint, so
  servers spread their renewals and a restart keeps the date.
- A redirect of the directory to an address without https is not followed.
- When the directory offers renewal information (RFC 9773), the server asks it when to renew, as
  often as its Retry-After says (every six hours without one, between a minute and a day), picks a
  time inside the suggested window by chance and renews then, also when the window moves forward
  after a revocation. While the directory does not answer, the earlier of that time and the rule
  above counts. A window that does not fit the certificate leaves the rule above. A new
  certificate is not replaced again within 48 hours, or a third of its time.
- A failed order holds the next one back for an hour, then two, four and so on up to a day. Let's
  Encrypt allows five failed validations per account, name and hour.
- A rate limit holds every order back as long as the directory's Retry-After says, three hours
  when it says nothing. The client does not retry against a limit. An order by hand is refused
  then too (HTTP 429).
- The backoff is kept in `state.json`, so a restart does not ask the directory again early. It
  belongs to the directory that caused it: after the directory setting changes, the next order
  starts at once, also after a rate limit of the old directory.
- `state.json` also names the directory that issued the certificate. When the setting names
  another directory, the server orders from the new one at once and keeps serving the old
  certificate until the new one is there.
  A certificate an older server ordered has no directory in `state.json` and stays until its
  renewal; `neopbx certificates order --force` replaces it.

Try a new setup against `letsencrypt-staging` first: its certificates are not trusted, and its
limits are much higher. When the staging order works, set the directory to `letsencrypt`; the
server then orders the trusted certificate by itself. Check it with `neopbx local cert status`:
the issuer of a staging certificate names `(STAGING)`.

## HTTPS

| Setting | Default | What it does |
|---|---|---|
| `NEOPBX_HTTPS` | `off` (`on` in a new Docker or native install) | Serve the console, the API and the web caller over HTTPS too. |
| `NEOPBX_HTTPS_PORT` | `443` | The HTTPS port. |
| `NEOPBX_HTTP_PORT` | `80` | Answers ACME's HTTP-01 challenges and sends every other request to HTTPS (301, 308 for writes). `0` for none. |
| `NEOPBX_HSTS` | `off` | Send Strict-Transport-Security on HTTPS answers. Turn it on only once the certificate is trusted. |
| `NEOPBX_PORT` | `3376` | Stays plain HTTP, for a reverse proxy on the same machine. `NEOPBX_PLAIN_HOST=127.0.0.1` keeps it off the network. |

The HTTPS listener speaks TLS 1.2 and 1.3, with only AEAD cipher suites and forward secrecy for
TLS 1.2, HTTP/2 and HTTP/1.1. It takes the certificate on every handshake, so a new certificate
applies to the next connection while open ones go on: no restart, no dropped call in the web
caller. Behind your own reverse proxy, set `NEOPBX_HTTPS=off` and let the proxy hold the
certificate; the server still hands its own certificate to Asterisk for SIP over TLS.

## SIP over TLS

With `NEOPBX_SIP_TLS` on (the default, saved: `sip.tls`) the server writes the certificate for
Asterisk into its configuration folder, `NEOPBX_ASTERISK_CONFIG_DIR/keys/neopbx-tls.pem`: the key
and the chain in one file, so Asterisk never reads a key with the wrong certificate. The file has
mode 0640 and Asterisk's group (the folder's setgid bit gives it), the same way Asterisk reads
every configuration file. While SIP over TLS is off the file is not there: the server removes it
when the setting goes off and at a start. The TLS transport listens on `NEOPBX_SIP_TLS_PORT` (5061) with TLS 1.2
and 1.3 (`method = sslv23` and the Asterisk build's OpenSSL floor, decision P27).

- Turning SIP over TLS on adds the TLS transport to `pjsip_transports.conf`, and the reload of
  `res_pjsip` that the same change starts brings it up: no restart. Turning it off takes the
  transport out of the file and the devices off TLS, but Asterisk keeps the listener open, with the
  certificate it had, until it restarts: the status of `GET /api/pbx/status` says a restart is
  needed for `pjsip_transports.conf`. A changed `NEOPBX_SIP_TLS_PORT` needs the restart too.
- Devices set to TLS run on TLS only once the running Asterisk has the TLS transport: the server
  reads Asterisk's transports before its first apply, after every connect and after each reload of
  `res_pjsip`, and the next apply moves them ([pbx-link.md](pbx-link.md)). Until then, and while SIP
  over TLS is off or Asterisk has no copy of the certificate, they run on UDP and their phones' files
  say so. Admin Home lists them under Needs attention ([media.md](media.md)).
- A new certificate keeps the file name and changes one comment in `pjsip.conf` (its SHA-256).
  That reloads `res_pjsip`, and Asterisk reads the certificate and the key again, because their
  file is newer than before. No restart, no dropped call.

In the Docker install the configuration folder is the one folder both containers share that the
server writes, so nothing new is shared (issue #136 is about the folders for audio). A native
install needs the same: the server's user in Asterisk's group, and the configuration folder
owned by the server with Asterisk's group and the setgid bit.

## Warnings and metrics

`NEOPBX_CERT_WARN_DAYS` (21, saved: `certs.warn_days`) is how long before its end the certificate
in use raises a warning. An ACME certificate warns with a quarter of its time left at the
earliest, because it renews itself with a third left; without that a short-lived one would warn
all the time. The status then says `warning: expiring`, Admin home shows it, and the log gets a
warning once a day.

The event log gets `certificate.expiring` at the warning days, a week and a day before the end, and
once the certificate has ended; the system notifications mail it ([system.md](system.md)). Web,
SIP over TLS, the phones' files, sites and bridges all use this one certificate. The certificate
authority saved for the directory connection is watched the same way
(`certificate.authority_expiring`): once it ends, nobody signs in through the directory.

| Metric | What it is |
|---|---|
| `neopbx_tls_certificate_expiry_timestamp_seconds{source}` | When the certificate in use ends (Unix time) |
| `neopbx_tls_certificate_self_signed` | 1 while it is self-signed |
| `neopbx_acme_orders_total{result}` | Orders by result: `success`, `failure`, `rate_limited` |

An alert on `neopbx_tls_certificate_expiry_timestamp_seconds - time() < 14 * 86400` catches a
renewal that does not work.

## Routes, commands and audit

| Route | Command | What it does |
|---|---|---|
| `GET /api/certificates` | `neopbx certificates status` | The certificate in use, each source, ACME, HTTPS and SIP over TLS |
| `PATCH /api/certificates/settings` | `neopbx certificates settings` | Public host, ACME account and directory, files, warning days, SIP over TLS |
| `POST /api/certificates/source` | `neopbx certificates use` | Choose the source |
| `POST /api/certificates/upload` | `neopbx certificates upload` | Upload a certificate and key (JSON with the PEM texts) |
| `POST /api/certificates/self-signed` | `neopbx certificates self-signed` | A new self-signed certificate |
| `POST /api/certificates/acme/order` | `neopbx certificates order` | Order now; `force` also when none is due |
| `POST /api/certificates/use-now` | `neopbx certificates use-now` | Use the certificate that waits for desk phones now |

Every route needs `server.config`. Each write changes the key the server and Asterisk use, so a
browser session needs a step-up first; an API token with `server.config` does not, so scripts
keep working (as decision P26 does for an Asterisk restart).

On the server itself, as the server's user:

```sh
neopbx local cert status
neopbx local cert check --cert fullchain.pem --key privkey.pem [--host pbx.example.com]
neopbx local cert import --cert fullchain.pem --key privkey.pem [--no-use]
neopbx local cert self-signed
docker exec -u neopbx neopbx-server neopbx local cert status     # in the Docker install
```

The running server takes an import within a minute, or at once on SIGHUP. Desk phones that are not ready
for it hold it back as they do any other.

Audit actions: `certificate.uploaded`, `certificate.imported`, `certificate.source_changed`,
`certificate.settings_changed`, `certificate.self_signed_requested`,
`certificate.acme_order_requested`, `certificate.used_before_phones` (with how many phones were not
ready), and by the server itself `certificate.activated`, `certificate.waits_for_phones`,
`certificate.acme_issued`, `certificate.acme_failed`, `certificate.self_signed_made`.

## Tests

```sh
cd neopbx-server
go test ./certs/                                   # the store, the checks, the manager, HTTPS, a fake directory
go test -run 'Certificate|HTTPS|Cert' ./console/ . # the routes and the server's listeners
go test -tags asterisk ./certs/certtest/           # Pebble and the real Asterisk, in the sandbox
```

The tests behind the tag run in the sandbox of [call-tests.md](call-tests.md), on an internal
Docker network: no test reaches a real certificate authority. Against Pebble (Let's Encrypt's test
directory) they order with HTTP-01 and with TLS-ALPN-01, serve HTTPS with the result, renew when
the clock reaches the renewal date while a connection stays open, and fail with a backoff when
the directory cannot reach the server. Against NeoPBX's Asterisk image a phone of the phone farm
registers over TLS and checks the certificate, a phone that trusts another authority cannot,
TLS 1.0 and 1.1 are refused, and a new certificate is taken by a reload.
