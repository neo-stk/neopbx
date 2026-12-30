# Installing NeoPBX

NeoPBX is two programs: the server (console, API, call engine) and Asterisk (SIP and audio). It
installs in one of two ways:

- **On Docker Compose**, as containers from two images: the server, Asterisk and two SIP keepers. `install/install.sh` checks the system, installs
  Docker when it is missing and hands over to `install/neopbx-docker.sh`, which installs NeoPBX
  into `/opt/neopbx` and manages it from then on.
- **Natively**, as two systemd units, without Docker: `install/install.sh --native` hands over to
  `install/neopbx.sh`. See [The native install](#the-native-install).

Both use the same Asterisk build ([asterisk-build.md](asterisk-build.md)) and the same server.
The VM image for Proxmox VE, VMware, Hyper-V and VirtualBox is the native install on Debian 13,
ready to import ([vm-image.md](vm-image.md)).

What is there today, plainly:

- **Releases.** Install a signed release with `--release VERSION`, with either install; the same
  over an install updates it to that release. The installer checks the signature on `SHA256SUMS`
  and the checksum of each file it uses. Besides releases, it installs images you load from
  tarballs (`--images-from`), or the builds of main from the registry (`--pull`). Natively it
  installs files you have (`--from`), or the build of main the script pins by its SHA-256
  (`--download`).
- **HTTPS by NeoPBX.** The server answers HTTPS on port 443 with its own certificate: a
  self-signed one until you set the host name and choose Let's Encrypt (see [HTTPS](#https)).
  Port 3376 stays plain HTTP for a reverse proxy. The Docker and the native install both turn
  HTTPS on in a new settings file; an update adds the HTTPS keys to an older file commented out,
  so it keeps running as before.
- **Linux only.** All containers use the host's network. Docker Desktop on Windows and macOS
  runs containers in a virtual machine, whose network is not the computer's, so phones cannot
  reach Asterisk there the way this compose file expects.

## Requirements

- Debian 12 or 13, or Ubuntu 22.04 or 24.04, on amd64 or arm64. Other Linux systems may work with
  `--any-os`; they are not tested.
- Docker Engine 25 or newer with the compose plugin 2.24 or newer. The installer offers to
  install both from Docker's own apt repository (download.docker.com), after checking the
  repository key's fingerprint. It does not use the distribution's `docker.io` package or
  get.docker.com.
- `curl`, which the installer uses to make the owner account (it offers to install it).
- The ports below free on the machine. The installer checks them with `ss` and stops when another
  program listens on one.

## Ports

All containers use the host's network, so these are the host's ports. Nothing is published
through Docker's port mapping.

| Port | Protocol | Who listens | On | Setting | What for |
|---|---|---|---|---|---|
| 443 | TCP | server | all addresses (`NEOPBX_HOST`) | `NEOPBX_HTTPS_PORT` | Console, API, web caller, provisioning over HTTPS (`NEOPBX_HTTPS`) |
| 80 | TCP | server | all addresses | `NEOPBX_HTTP_PORT` | Let's Encrypt's HTTP-01 challenges; everything else is sent to HTTPS |
| 3376 | TCP | server | 127.0.0.1 on a new install (`NEOPBX_PLAIN_HOST`; without it `NEOPBX_HOST`) | `NEOPBX_PORT` | The same over plain HTTP, for a reverse proxy. For a proxy on another machine, set `NEOPBX_PLAIN_HOST` to the address it reaches |
| 443 | UDP | server | all addresses (`NEOPBX_HOST`) | `NEOPBX_SITES_TUNNEL_PORT` | The remote site gateways' QUIC tunnel ([sbc.md](sbc.md)), open only while there is a remote site; with 0, or when UDP is blocked, gateways use the WebSocket |
| 3377 | TCP | server | all addresses | `NEOPBX_PROVISIONING_PORT` | Desk phones only, over HTTPS: the server asks for their device certificates ([provisioning.md](provisioning.md)). The installers set it; the server's default is 0 (off) |
| off | TCP | server | all addresses | `NEOPBX_PROVISIONING_HTTP_PORT` | Desk phones only, plain HTTP for the files without secrets; 0 (off) by default |
| 5060 | UDP and TCP | Asterisk | all addresses | `NEOPBX_SIP_PORT` | SIP for phones and trunks |
| 5061 | TCP | Asterisk | all addresses | `NEOPBX_SIP_TLS_PORT` | SIP over TLS with the server's certificate (`NEOPBX_SIP_TLS`) |
| 10082 to 10999 | UDP | Asterisk | all addresses | `NEOPBX_RTP_PORT_START`, `NEOPBX_RTP_PORT_END` | Audio and video (RTP). A rule or port forward for 10000 to 10999 still fits |
| 4000 to 4999 | UDP | Asterisk | all addresses, per fax call | (fixed) | T.38 fax |
| 8088 | TCP | Asterisk | 127.0.0.1 only | `NEOPBX_ASTERISK_ARI_URL` | ARI, for the server only |
| 5038 | TCP | Asterisk | 127.0.0.1 only (the ARI address) | `NEOPBX_ASTERISK_AMI_PORT` | Asterisk's manager interface, for the server only: SIP attacks and fax progress (`0`: off) |
| 50000 to 50999 | UDP | LiveKit | all addresses | `NEOPBX_MEETINGS_RTC_PORT_START`, `NEOPBX_MEETINGS_RTC_PORT_END` | Video meetings' audio and video, with `NEOPBX_MEETINGS` on ([meetings.md](meetings.md)) |
| 7881 | TCP | LiveKit | all addresses | `NEOPBX_MEETINGS_RTC_TCP_PORT` | Video meetings' media over TCP for networks that block UDP |
| 7880 | TCP | LiveKit | 127.0.0.1 only | `NEOPBX_MEETINGS_SFU_URL` | The SFU's API and signalling; browsers reach it through the server's `/sfu` socket |
| 3378 | TCP | server | 127.0.0.1 only | `NEOPBX_MEETINGS_EVENTS_PORT` | The SFU's events (webhooks) |
| 3379 | TCP | optional mobile push relay | 127.0.0.1 by default | `NEOPBX_RELAY_LISTEN` | Mobile push relay behind HTTPS ([push-relay.md](push-relay.md)) |
| 5070 | UDP and TCP | LiveKit SIP | 127.0.0.1 only | `NEOPBX_MEETINGS_SIP_PORT` | Phone callers in meetings, bridged by Asterisk (with `NEOPBX_MEETINGS_DIAL_IN`). Its RTP takes the 200 UDP ports after the media range on every address, which only this machine reaches: the native install's unit and, in the Docker install, the meetings fence keep them to it |
| 6390 | TCP | Valkey | 127.0.0.1 only | `NEOPBX_MEETINGS_BUS_ADDRESS` | The bus of LiveKit SIP and Egress, in the Docker install. The native install takes no port for it: Valkey's socket is `/run/neopbx-bus/valkey.sock` |

Open 80, 443, 5060, 5061 and the RTP range in the firewall for phones, trunks and browsers, and
3377 for desk phones that provision from outside the local network. For remote site gateways, also open
UDP 443. With video meetings on, also open UDP 50000 to 50999 and TCP 7881. Keep 3376 closed to the
internet: with HTTPS off, `install` and `status` print the console at the machine's LAN address on
3376 with a note saying so, never at the external address. An update leaves `NEOPBX_PROVISIONING_PORT` commented out in an existing settings file;
set it to turn the phones' port on. SIP and RTP values saved in the console win over the settings file.

## Install

A release installs with `install.sh --release VERSION` (see [Update](#update) for the commands).
For a build of main or your own, build the two images yourself, or pull the builds of main.

From a checkout of this repository, on the machine NeoPBX is to run on:

```sh
version=$(cat VERSION)
docker build -f docker/Dockerfile -t ghcr.io/neo-stk/neopbx:$version .
asterisk=$(docker/asterisk/get.sh)          # pulls or builds the Asterisk image of this checkout
mkdir -p images
docker save -o images/server.tar ghcr.io/neo-stk/neopbx:$version
docker save -o images/asterisk.tar "$asterisk"
sudo install/install.sh --images-from images --load-unchecked-images
```

`--load-unchecked-images` says that these tarballs have no release's `SHA256SUMS` to be checked
against, because you built them yourself.

Or from the registry:

```sh
sudo install/install.sh --pull
```

The images can be built on another machine: copy the tarballs and the checkout's `install/`
folder over and run the last line there.

A release has the same images as tarballs, for a machine that can't reach the registry. Download
the release's `install.sh`, `neopbx-docker.sh` and `compose.yml` from GitHub, and put these into
one folder beside them:

- `neopbx-image-linux-<arch>.tar.gz` and `neopbx-asterisk-image-linux-<arch>.tar.gz`, where
  `<arch>` is `amd64` or `arm64`;
- `SHA256SUMS` and `SHA256SUMS.sig`.

Then run `sudo bash install.sh --images-from .` there. Before it changes anything, the installer
checks the signature of `SHA256SUMS` with the release key, that `compose.yml` is that release's,
and that each tarball matches its line. It loads copies it checked in a folder only root can enter,
so a file changed in the download folder afterwards is not what loads. A tarball the sums don't
name, one that doesn't match, or tarballs from another release stop the install and name the file.
From a folder with both architectures it loads this machine's.

The check covers the tarballs; the scripts that run it are only as trustworthy as where they came
from. Take them from the release on GitHub, or check them first:
`openssl pkeyutl -verify -pubin -inkey release-key.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig`
with the [release key](updates.md), then `sha256sum -c --ignore-missing SHA256SUMS`.

Without `SHA256SUMS` beside them, tarballs load only with `--load-unchecked-images`. A folder that
looks like a release's download (a `SHA256SUMS.sig`, or a release's tarball names) without
`SHA256SUMS` says the file is missing. `status` says for each image whether it came from checked or
unchecked tarballs.

The installer:

1. Checks the system, `curl`, Docker and the compose plugin, and offers to install what is
   missing (`--yes` answers for you).
2. Refuses when NeoPBX is installed already (`/opt/neopbx/compose.yml` or a container named
   `neopbx-server` or `neopbx-asterisk`).
3. Writes `/opt/neopbx/.env` from its template. An existing `.env` is never overwritten; the
   settings it lacks are added at its end, commented out, so an update never changes how the server
   runs (an install from before HTTPS stays on plain HTTP). To start with your own values, write
   `.env` before the
   install. Each install and update sets `.env` to mode 0640, owner root, group 5061 (the server's):
   the server's container mounts it read-only for its backups ([backup.md](backup.md)).
4. Checks the ports, copies `compose.yml` and `neopbx-docker.sh` into `/opt/neopbx`, and makes the
   data folders with their owners (see [Folders and owners](#folders-and-owners)).
5. Loads or pulls the images, starts the stack, and waits until both containers are healthy. It
   then waits up to 30 seconds for the server to connect to Asterisk. When that does not happen
   it prints a warning and goes on, so a finished install does not prove the connection:
   `GET /api/health` shows it in `asterisk`.
6. Makes the owner account (see below) and says where the console is.

When a step after the port check fails, the installer says so and how to start again:
`neopbx-docker.sh uninstall --yes`, which keeps `.env` and the data, then the install once more.
`update`, `start` and `status` warn while the server still has no owner account.

Options: `--dir DIR` (another install folder), `--owner NAME` (the owner's user name, default
`owner`), `--no-setup` (leave the owner account to the console), `--timeout SECONDS` (the health
wait, default 240), `--yes`, `--any-os`. `install.sh --help` lists them.

## The owner account

The server makes no account by itself; its first-run setup (`POST /api/setup` and the setup page)
makes the owner while no account exists. On a server that listens on every address, whoever
reaches the page first would become the owner. So the first-run setup asks for a setup code, as
on the VM image, and the installer runs the setup itself, on the host's loopback address, right
after the first start:

- Before the server starts, the installer writes an 8-character code into the file
  `NEOPBX_SETUP_CODE_FILE` names: `/var/lib/neopbx/setup-code` in the server's data folder for
  Docker (`/opt/neopbx/data/neopbx/setup-code` on the host, mode 0600), `/etc/neopbx/setup-code`
  for the native install (mode 0640, root and the server's group). The setup refuses a request
  without it, so nobody else on the network can make the owner between the start and the setup.
- The installer sends the code with its own setup request and removes the file once the owner
  exists. When the owner is made on the first-run page instead, the next `status`, `start` or
  update removes it; the server ignores the code once an owner exists.
- The data folder belongs to the server's account, so the Docker installer writes, reads and
  removes the code and the first owner's password there as that account (`setpriv`, package
  util-linux), never as root.
- The setup's rate limit (10 tries in 15 minutes per address, as for sign-in) gives the
  installer's own request, from the loopback address without a proxy's forwarding header, a
  bucket of its own: behind a reverse proxy on the same host every visitor comes from loopback
  too, and their tries cannot lock the installer out.
- `status` and `start` ask the running server whether its setup wants a code, and say so only
  when it does.

- The user name is `owner` (or `--owner NAME`), the password 24 random hex characters.
- The password goes into `/opt/neopbx/data/neopbx/first-owner-password`, mode 0600, owned by the
  server's user. It is not printed on the terminal and does not go into any log; the end-to-end
  test checks both containers' logs and the installer's output for it.
- `sudo bash /opt/neopbx/neopbx-docker.sh owner-password` prints the file.
- Sign in and change the password. The server deletes the file when the account it names gets a
  new password (its own change, a password link or `neopbx-server reset-password`), is disabled or
  deleted, or moves to sign-in through an identity provider, and writes
  `account.first_password_file_deleted` into the audit log. When the file cannot be deleted, the
  entry is `account.first_password_file_not_deleted` with the error, and the server log says to
  delete it by hand. `neopbx-docker.sh status` warns while the file exists.

This is NeoDesk's rule for its first admin password: a random password in a file in the data
folder, never in the log. With `--no-setup` the installer makes no account and keeps the code:
open the console's first-run page and enter the code `sudo cat` prints from the file above. While
the owner is still missing, an update, a start or `status` makes a new code if the file is gone.
An update of an install from before the setup code adds the setting set, for Docker too (where
an update adds every other new setting commented out): it acts only while no owner exists, so an
install that has its owner runs as before.

The Helm chart makes the owner from its owner Secret in the pod's startup probe, and the setup
asks for that Secret's password as its code, so nobody who reaches the pod first can make the
owner ([kubernetes.md](kubernetes.md)).

A lost password: `docker exec -it -u neopbx neopbx-server neopbx-server reset-password owner`. For an owner
who signs in through a provider or the directory and cannot any more, add `--sign-in-here`
([identity.md](identity.md#an-owner-who-cannot-sign-in-there)).

## HTTPS

People sign in over HTTPS, and the web caller needs it: browsers allow the microphone only on
secure pages. Phones use the same certificate for SIP over TLS. The Docker install turns HTTPS on
(`NEOPBX_HTTPS=on` in `.env`) and starts with a self-signed certificate, so the first visit shows
a browser warning.

For a certificate browsers and phones trust:

1. Point a DNS name at the machine, such as `pbx.example.com`, and open ports 80 and 443.
2. In the console, Settings, Certificates: set the public host name, choose Let's Encrypt, enter a
   mail address for its notices, save. Or on the command line:

   ```sh
   neopbx certificates settings --public-host pbx.example.com --acme-email admin@example.com
   neopbx certificates use --source acme
   ```

   Or in `/opt/neopbx/.env`, then `neopbx-docker.sh update` (a value saved in the console wins):

   ```sh
   NEOPBX_PUBLIC_HOST=pbx.example.com
   NEOPBX_CERT_SOURCE=acme
   NEOPBX_ACME_DIRECTORY=letsencrypt-staging   # first; then letsencrypt
   ```

3. The order takes a few seconds. The server renews the certificate by itself 30 days before its
   end and hands it to Asterisk. A change of the directory, from `letsencrypt-staging` to
   `letsencrypt`, orders a new certificate at once.
4. Once the trusted certificate is in use, turn on `NEOPBX_HSTS=on` if the name is only ever
   served over HTTPS.

You can also upload a certificate and key, or name files another tool renews.
[certificates.md](certificates.md) describes the sources, the checks and the renewal.

With HTTPS on, the plain HTTP port 3376 answers on the machine itself only
(`NEOPBX_PLAIN_HOST=127.0.0.1`), so nobody signs in from the network without TLS; the health
check and `neopbx` on the machine use it. A reverse proxy on another machine needs the port on the
network: set `NEOPBX_PLAIN_HOST` to the address the proxy reaches, then
`neopbx-docker.sh update`. Installs made before this setting keep the port open on every address
(an update adds the line commented out), and Admin Home warns "The console also answers without
TLS" until the line is in.

The server container keeps one capability, `NET_BIND_SERVICE`, so it can open 80 and 443 as its
own user (`compose.yml` adds it, the entrypoint passes it on as an ambient capability). To drop
blocked addresses' SIP packets in the firewall, run `neopbx-docker.sh install --sip-firewall` or
`update --sip-firewall`: it adds a helper container of its own with `NET_ADMIN`
([security.md](security.md#where-the-server-may-change-the-firewall)). With this version's Asterisk the
firewall drops none of them, because [emergency calls](security.md#emergency-calls-from-a-blocked-address)
from there have to reach Asterisk, which refuses the rest. With dial-in by phone, the
meetings fence is the other container with `NET_ADMIN` ([meetings.md](meetings.md#the-compose-install)).

### Behind your own reverse proxy

Set `NEOPBX_HTTPS=off`, let the plain HTTP port listen on the loopback address only and trust the
proxy, in `/opt/neopbx/.env` (for a proxy on another machine, `NEOPBX_PLAIN_HOST` names the address
it reaches instead):

```sh
NEOPBX_HTTPS=off
NEOPBX_PLAIN_HOST=127.0.0.1
NEOPBX_TRUST_PROXY=loopback
```

`NEOPBX_HOST` stays as it is: desk phones fetch their settings on port 3377 of that address, past
the proxy.

Then `sudo bash /opt/neopbx/neopbx-docker.sh update` applies them. The server still makes a
certificate for SIP over TLS; upload the proxy's certificate or name its files there (source
`uploaded` or `files`) so phones see the same one. A Caddy configuration for a name that points
at the machine:

```
pbx.example.net {
	reverse_proxy 127.0.0.1:3376
}
```

The proxy must pass WebSocket upgrades; Caddy does that by itself.

A server with [remote sites](sbc.md) takes UDP 443 for their tunnel, which a proxy with HTTP/3 on the same
machine wants too. Caddy does not start when it cannot have that port. Turn HTTP/3 off in it, with this
block at the top of the file:

```
{
	servers {
		protocols h1 h2
	}
}
```

When the proxy was there first, Admin home says that the port for remote sites is not open. Without a remote
site the server leaves the port alone.

## Settings

`/opt/neopbx/.env` holds the settings of both containers. Compose reads it for the image names
and the data folder, and hands every line to the server, which reads the `NEOPBX_` variables
(docs/server.md lists them all). After a change, `neopbx-docker.sh update` recreates what the
change touches.

| Key | Default | What it does |
|---|---|---|
| `SERVER_IMAGE`, `SERVER_TAG` | `ghcr.io/neo-stk/neopbx`, the version of `compose.yml` | The server image. `SERVER_TAG=dev` follows main; set `ASTERISK_TAG` to the ref main's `compose.yml` names along with it. A tag set here takes the image by tag, not by a release's digest ([Images and tags](#images-and-tags)). |
| `ASTERISK_IMAGE`, `ASTERISK_TAG` | `ghcr.io/neo-stk/neopbx-asterisk`, the recipe of `compose.yml` | The Asterisk image. |
| `DATA_ROOT` | `./data` | The data folders, relative to `/opt/neopbx` or absolute. |
| `NEOPBX_PORT` | `3376` | The server's plain HTTP port. |
| `NEOPBX_HTTPS` | `on` | HTTPS with the server's certificate; `off` behind your own proxy. |
| `NEOPBX_HTTPS_PORT`, `NEOPBX_HTTP_PORT` | `443`, `80` | The HTTPS port and the port for Let's Encrypt and the redirect (`0`: none). |
| `NEOPBX_PROVISIONING_PORT`, `NEOPBX_PROVISIONING_HTTP_PORT` | `3377`, `0` | The ports for desk phones only: HTTPS that asks for device certificates, and plain HTTP for files without secrets (`0`: none). |
| `NEOPBX_PUBLIC_HOST` | none | The host name of the certificate. The console can save it too. |
| `NEOPBX_CERT_SOURCE`, `NEOPBX_ACME_DIRECTORY`, `NEOPBX_ACME_EMAIL` | `self_signed`, `letsencrypt`, none | Where the certificate comes from, which ACME directory, and the account's mail address ([certificates.md](certificates.md)). |
| `NEOPBX_HOST` | `0.0.0.0` (the image's) | The server's address, also of the ports for desk phones. |
| `NEOPBX_PLAIN_HOST` | none | The address of the plain HTTP port alone: `127.0.0.1` closes port 3376 to the network, for example behind a proxy on the same machine. The VM image sets it. |
| `NEOPBX_SIP_PORT`, `NEOPBX_SIP_TLS_PORT` | `5060`, `5061` | SIP ports, from 1024 up: Asterisk runs without any capability and cannot listen below 1024, so the installers, an update and the console refuse such a port. |
| `NEOPBX_SIP_BIND` | none | The one IP address SIP and audio listen on, for a machine with several addresses (a VPN address for phones next to a public one); empty for every address. It replaces the IPv6 transports and needs a restart of Asterisk. |
| `NEOPBX_SIP_TLS_CIPHERS` | none | TLS 1.2 suites of SIP over TLS in OpenSSL's names; empty takes ECDHE with AEAD only. |
| `NEOPBX_SIP_IPV6` | `off` | SIP and audio over IPv6 next to IPv4: `on`, `off`, or `auto`, which is on when the machine has a public IPv6 address. Also under Settings, **Network and certificates**, More network settings. |
| `NEOPBX_RTP_PORT_START`, `NEOPBX_RTP_PORT_END` | `10082`, `10999` | The RTP range. It must not hold 10080: browsers never send to that port, so a browser call that gets it has no sound. The old default 10000 to 10999 becomes 10082 to 10999 by itself; another range that holds 10080 is kept and named on Admin Home until you change it. |
| `NEOPBX_EXTERNAL_ADDRESS`, `NEOPBX_LOCAL_NETWORKS` | none | NAT: the public IPv4 address or host name, and the networks that reach the server directly. See [Behind NAT](#behind-nat). |
| `NEOPBX_TRUST_PROXY` | `off` | Which proxies may name the client. |
| `NEOPBX_TIMEZONE` | `UTC` | The server's time zone. Asterisk always runs in UTC. |

Don't set `NEOPBX_ASTERISK=off` in a Docker install: Asterisk would then never get its
configuration.

### Behind NAT

Set the external address to the router's public IPv4 address or a host name with an IPv4 address.
Forward the SIP ports you use and the UDP audio port range to the server. In local networks, list
the CIDRs of phones and other SIP peers that reach Asterisk directly. NeoPBX adds host routes
for its own private, shared, loopback and link-local IPv4 addresses so Asterisk can advertise the
external address for audio outside the local networks. Asterisk also uses the external address in
Contact and Via for those peers, and in From when it sends a request to a desk phone on any
network. Check the added routes in Settings › Network or run `neopbx settings network`.

With a changing public address, enter a host name your router keeps current (dynamic DNS): the server
looks it up every minute and keeps the last address while the name gives no answer. Admin Home says when the external address is missing, private, or a
name that leads nowhere, and **Test connection** on a line asks the line's provider at which address
it sees the server and names a difference.

The Docker install shares the host's network with Asterisk. If you run both on a Docker bridge,
they need to share a network namespace for the server to see the addresses Asterisk uses.

## Mobile push

Choose the mobile push relay in Settings → General. The default is `https://push.neopbx.org`.
Run your own relay with your own app builds and Apple or Google credentials, or turn mobile push
off. The relay runs separately from Asterisk and the server. [Mobile push relay](push-relay.md)
has the image, systemd and Compose setup, ports and key rotation.

## Folders and owners

Everything lives in `/opt/neopbx`:

```
/opt/neopbx/
  compose.yml, neopbx-docker.sh, .env
  data/                    root 0700
    neopbx/                the server's data: database, secret, ARI password,
                           certs/ with the certificates and their keys (0600)
    neopbx/media/          sound packs, uploaded prompts, music on hold, voicemail
    asterisk/etc/          Asterisk's configuration, written by the server, and
                           keys/neopbx-tls.pem, the certificate for SIP over TLS (0640)
    asterisk/spool/        recordings and faxes; recording/ is where Asterisk records
                           voicemail before the server moves it into the media folder
    asterisk/lib/          Asterisk's own database
```

The control socket's folder `/run/asterisk` is a Docker volume in memory (`asterisk-run`),
emptied at each boot.

Asterisk runs as `asterisk` (uid and gid 5060) and the server as `neopbx` (uid 5061), a member of
group 5060. docs/pbx-link.md says why: the configuration files have mode 0640 and the control
socket 0660, so Asterisk reads the server's files and the server reaches Asterisk's socket through
the group.

| Folder | Mounted at | Owner:group | Mode | Who writes | Who reads |
|---|---|---|---|---|---|
| `data/neopbx` | `/var/lib/neopbx` (server) | 5061:5061 | 0700 | server | server |
| `data/neopbx/media` | `/var/lib/neopbx/media` (server; Asterisk read-only) | 5061:5060 | 2750 | server | Asterisk, through the group |
| `data/asterisk/etc` | `/etc/asterisk` (server; Asterisk read-only) | 5061:5060 | 2750 | server | Asterisk, through the group |
| `data/asterisk/spool` | `/var/spool/asterisk` (both) | 5060:5060 | 0750 | Asterisk | the server, through the group |
| `data/asterisk/lib` | `/var/lib/asterisk` (both) | 5060:5060 | 0750 | Asterisk | the server, through the group |
| `asterisk-run` volume | `/run/asterisk` (both) | 5060:5060 | 0750 | Asterisk (socket 0660) | the server, through the group |

The setgid bit on `etc` and `media` makes every file and folder the server writes there belong to
group 5060, whatever the server's own group is. Asterisk plays prompts and music on hold from
`media` by the same path the server names, so both containers mount it at `/var/lib/neopbx/media`
([prompts.md](prompts.md)).

Who makes them: the manager script makes the folders with these owners before the first start.
The server container's entrypoint starts as root, checks the same owners and modes at every
start, fixes a folder whose top has another owner (a restored backup, a new bind mount) with
everything below it, and then runs the server as `neopbx`. It keeps only the capabilities this
needs (CHOWN, FOWNER, FSETID, SETUID, SETGID, and NET_BIND_SERVICE, which the server process
keeps for ports 80 and 443) and a read-only root file system. The Asterisk container keeps no
capabilities. The tmpfs volume is made with uid, gid and mode 5060:5060 0750.
The end-to-end test checks every row of the table, the processes' users and groups, and the
socket's mode.

## Start order and restarts

On the first start the configuration folder is empty, and Asterisk stops with status 78 without
`asterisk.conf`. So Asterisk starts only after the server is healthy, and the server's health
check passes only once `GET /api/health` answers and `asterisk.conf` exists. A first start runs
each container once, without a restart; the test checks the restart counts.

Both containers have `restart: unless-stopped`. The dependency orders only the first start:
Docker does not stop or recreate Asterisk when the server stops, restarts or is recreated. While
the server is down, Asterisk keeps the calls that are up, and new calls take the failsafe
dialplan (emergency calls go out, inbound calls ring the fallback). After a reboot Docker starts
both; the configuration is there by then.

A third container, `neopbx-sip-keeper`, runs the server's image as the server's user (5061) with
`neopbx-server sip-keeper`. It holds Asterisk's side of the web caller's calls while the server
restarts or is recreated, so they go on ([web-caller.md](web-caller.md#across-a-server-restart-the-sip-keeper)).
It shares only its socket with the server, in the in-memory volume `sip-keeper` at
`/run/neopbx-sip-keeper`, and has no capability and no health check of its own. A fourth,
`neopbx-sip-keeper-b`, is the keeper's second slot on its own socket in the same volume: an
update starts the new keeper there while the one before still holds calls.

Both logs go to Docker's json-file driver with at most five files of 10 MB each. Asterisk logs to
its output only and writes no log file in its container ([asterisk-config.md](asterisk-config.md#logs));
under a SIP flood the 50 MB hold the last minutes. `NEOPBX_ASTERISK_LOG_FILES=on` would add
`messages.log` and `security.log` inside the container, where nothing rotates them: leave it off in
the Docker install.

Docker runs a health check the way `docker exec` runs a command. On a full disk it cannot start one,
so both containers turn "unhealthy" although the console answers and Asterisk runs; they turn
healthy again once there is space.

## Manage

`sudo bash /opt/neopbx/neopbx-docker.sh COMMAND`:

| Command | What it does |
|---|---|
| `status` | Both containers, their health, `GET /api/health`, the calls Asterisk has up, the connections of signed-in apps and web callers the SIP keeper holds, where the console is |
| `logs [server\|asterisk] [--follow] [--tail N]` | The logs |
| `stop [server\|asterisk]` | Stops both, or one. With calls up it asks before Asterisk stops. |
| `start [server\|asterisk]` | Starts both, or one, and waits for health |
| `update` | See below |
| `rollback [--force]` | The way back from the last update that replaced the server ([The way back](#the-way-back)) |
| `uninstall [--purge]` | See below |
| `owner-password` | Prints the first owner password file |
| `realnet-timer on\|off\|status` | Runs the real-network smoke test every night, stops that, or shows the timer and the last result ([real-network-test.md](real-network-test.md)) |

## Update

To a new release, the installed manager fetches that release's `SHA256SUMS` and checks its
signature with the release key the install holds, checks the release's `neopbx-docker.sh` and
`compose.yml` against it, and hands the update to them. The Updates page shows the command for the
release it offers. A release older than the install gets a warning. A native install takes a release
from the Updates page, where the server checks it with its own key.

```sh
sudo bash /opt/neopbx/neopbx-docker.sh update --release X.Y.Z
```

Without a new release:

```sh
sudo bash /opt/neopbx/neopbx-docker.sh update                     # pull the images again
sudo bash /opt/neopbx/neopbx-docker.sh update --images-from DIR   # a release's tarballs and sums
sudo bash install/neopbx-docker.sh update --images-from DIR --load-unchecked-images  # your own build
```

Run from a newer checkout, the script first copies that checkout's `compose.yml` (the old one stays
as `compose.yml.prev`) and itself into `/opt/neopbx`. Then it adds the settings `.env` lacks,
checks the folders, loads or pulls the images, and:

1. When the server's image changed, first makes a backup with the running server (without keys,
   recordings, voicemail and faxes), and notes it with the images it replaces in
   `/opt/neopbx/rollback.env` (see [The way back](#the-way-back)). It always goes into
   `data/neopbx/backups`, also when `NEOPBX_BACKUP_DIR` names another folder. When the backup fails, or the
   server does not run, the update stops before it changes anything; `--no-backup` updates
   without it, and without a way back.
2. Recreates the server when its image or configuration changed, and waits until it is healthy.
   When the server that runs then is not the new version, the update fails and names both. Only a
   `SERVER_TAG` of your own in `.env` keeps another version, and the update says so at its end.
   Calls that are up go on ([updates.md](updates.md#calls-during-an-update)); new calls take the
   failsafe for those seconds.
3. Recreates Asterisk only when its image changed and no call is up. Asterisk counts the calls
   itself (`core show calls`), so the script needs no sign-in. With calls up, or when Asterisk
   does not answer the question, it keeps the old Asterisk and says so; `update --force`
   recreates it anyway and ends those calls.
4. Gives the SIP keeper the server's new image in its free slot: the one whose keeper does not
   answer (drained by an update before) or holds no connection of a signed-in app or web caller.
   Once the new keeper answers, the keeper in the other slot is drained: it takes no new device,
   the server moves its idle signed-in apps and web callers to the new keeper one after the other
   (one in a call stays until the call is over, [web-caller.md](web-caller.md#across-a-server-restart-the-sip-keeper)),
   and once its connections are over it closes its socket and waits idle in its container until
   the next update recreates it. It
   stays drained: its restart policy is off, so a reboot does not start it; `start` leaves its
   slot out (noted in `sip-keeper-drained` in the install folder); and a restart of its
   container finds the mark it left beside its socket and comes back idle. A new keeper that does
   not answer leaves the one before taking connections, and
   the update says so. When both slots hold connections it waits up to a minute for one to hold
   none; otherwise both keep the old image and the next update tries again. `--force` does not
   change this ([#2319](https://github.com/neo-stk/neopbx/issues/2319)).
5. Once all of that is healthy, removes the server's and Asterisk's images that are older than
   the ones the update replaced, and the backup of the update before. The replaced images, the
   way back's images and an image a container still runs (an Asterisk or a SIP keeper that waits
   for calls) are never removed.

### The way back

```sh
sudo bash /opt/neopbx/neopbx-docker.sh rollback
```

`rollback` goes back to the version before the last update that replaced the server, only when you
run it: after an update that does not come up, or one you do not want. Going back to an image
from before the SIP keeper's second slot (#2319), which dials only the first slot's keeper, puts
the compose file from before the update back, so the first slot's keeper runs that image, and
removes the second slot's container. That cuts the connections the keepers hold, so while they
hold any the rollback changes nothing and says how many; `--force` goes back anyway.

1. It says what changes, also with `--yes`. It counts what came since the update (calls in the
   journal, voicemail, faxes, recordings and chat messages), all of which leaves the lists, and so do
   accounts, settings, extensions and API tokens changed since then. A token revoked or a password
   changed since then works again, and everyone signs in again. Then it asks.
2. It checks that the backup folder has room for a copy of the database, and stops the server.
   Asterisk keeps running.
3. The server's image from before the update restores the backup it made, with
   `neopbx-server restore --database-as-is`: it does not open the database the update left, which
   may be ahead of it or half migrated, and keeps it as it lies in
   `DATA_ROOT/neopbx/backups/database-as-is-<time>` instead of a safety backup. An image from
   before that option leaves the restore to the update's image. If neither can, the update's server
   starts again, and the output says whether it is healthy.
4. The files of voicemail, faxes and recordings made since the update are kept in
   `DATA_ROOT/after-update-<time of the update>` beside the data folder too, so the server's
   housekeeping, which removes files no row names, cannot delete them. On the same disk they take
   no more room. They stay in place as well, since the backup holds what came in while the update
   was starting. Items deleted since the update come back in the lists without their files.
5. The server's image from before the update starts; then Asterisk's, if the update replaced it.
   That ends Asterisk's calls, so with calls up, or when Asterisk cannot say how many, it keeps its
   image from after the update until `rollback` runs again with none up, or with `--force`.

The backup holds no keys, so the way back needs no passphrase: the update leaves the keys in the
data folder, and a restore there keeps them. It holds no recordings, voicemail or faxes either;
step 4 keeps their newer files. It is a backup like any other in Admin › Settings › Backup and updates, named "Before
the update", and the next update that replaces the server removes it; so does an update after one
that did not end healthy. The way back can be used once; the next update installs the new version
again (pin `SERVER_TAG` and `ASTERISK_TAG` in `.env` to stay). When the server from before does not
come up after the restore, `update` goes forward again.

### From a checkout to another machine

`install/remote-update.sh` does the whole update of a machine you reach over ssh in one command,
so a test instance can follow main. It runs on the machine with the checkout and Docker:

1. Builds the server's image from the checkout and gets Asterisk's image with
   `docker/asterisk/get.sh` (local copy, registry, or a build).
2. Saves them with `docker save` and copies them with `scp`, together with the checkout's
   `compose.yml`, `neopbx-docker.sh` and `install.sh`. Asterisk's image goes only when the host
   does not have the same build already.
3. Runs `neopbx-docker.sh update --images-from --load-unchecked-images` from the copied files on
   the host (or `install.sh` with the same options and `--yes` with `--install`): the images are
   its own build, with no release's sums. The manager first copies the new `compose.yml` and
   itself into the install folder.
4. Asks `GET /api/health` on the host's loopback address until the server answers with the
   checkout's version and `"asterisk":"connected"`, then removes the copied files.

```sh
git pull
install/remote-update.sh --dry-run pbx1     # print every command, run none
install/remote-update.sh pbx1               # update the install on pbx1
install/remote-update.sh --install pbx1     # the first install
```

The host is anything ssh takes: a name from `~/.ssh/config` or `user@host`. ssh runs with
`BatchMode`, so the key must work without a password, and the user there must be root or may use
sudo without a password. The host needs the same architecture as the machine that builds. Write
the host's `.env` before the first install to start with your own settings (external address,
local networks, a trusted proxy); the update never overwrites it.

Options: `--checkout DIR` (default: the checkout the script is in), `--dir DIR` (the install
folder on the host, default `/opt/neopbx`), `--remote-dir DIR` (where the files go on the host,
default `/var/tmp/neopbx-update`), `--port PORT` (the server's port for the health check, default
3376), `--force` (hand `--force` to the update), `--timeout SECONDS` (default 240),
`--keep-images` (leave the tarballs on the host), `--dry-run`. `--help` lists them. After a
failure the copied files stay on the host for a second try. The scripts in the upload folder run
as root, so the script makes that folder for the ssh user alone (mode 0700) and refuses one that is
a link or belongs to another user.

## Backup

```sh
sudo bash /opt/neopbx/neopbx-docker.sh backup --passphrase-file /root/neopbx-passphrase
sudo bash /opt/neopbx/neopbx-docker.sh restore FILE --passphrase-file /root/neopbx-passphrase
```

`backup` makes a backup while NeoPBX runs, into `data/neopbx/backups` or the folder `NEOPBX_BACKUP_DIR` names, with `.env` when it has a
passphrase. `restore` stops the server, restores FILE (after a safety backup) and starts it again;
Asterisk keeps running. Without a passphrase the backup holds no keys and only restores on this server, or with this
server's secret. To be able to start over on a new machine, make one with a passphrase, copy it off this one and keep
the passphrase apart from it.

Backups are also made in the console (Admin › Settings › Backup and updates) and by a schedule
that copies them to a folder, an SFTP server or S3 storage. A system admin may make backups there (`backup.run`).
Setting a passphrase, downloading a backup with keys, setting up targets, uploading and restoring take
`backup.restore`, which only the owner has by default. [backup.md](backup.md) describes what a
backup holds, the passphrase and the rules of a restore.

## Uninstall

```sh
sudo bash /opt/neopbx/neopbx-docker.sh uninstall           # asks first
sudo bash /opt/neopbx/neopbx-docker.sh uninstall --purge   # also deletes data, settings, images
```

Without `--purge` the containers and the SIP keeper's volume go, and `.env` and `data/` stay; an install into the same folder
uses them again, with the same owner account. `--purge` deletes `/opt/neopbx` and both images;
with `DATA_ROOT` elsewhere it deletes the `neopbx` and `asterisk` folders in it and leaves the
rest of that folder.

## The native install

Without Docker, NeoPBX runs as two systemd units: `neopbx-server.service` runs the server binary,
`neopbx-asterisk.service` runs Asterisk from the same tarball the Asterisk image is made from. The
server binary is the one the server image carries (the `binary` target of `docker/Dockerfile`).
A third unit, `neopbx-sip-keeper.service`, runs the same binary as the SIP keeper, which keeps the
web caller's calls up while the server restarts. `neopbx-sip-keeper-b.service` is its second slot,
where an update starts the new keeper while the one before still holds calls.
The units do not depend on each other, so Asterisk keeps running when the server stops (decision
P20), and its failsafe dialplan carries emergency and inbound calls then.

It needs Debian 12 or 13 or Ubuntu 22.04 or 24.04 on amd64 or arm64, with systemd, and nothing
else installed that listens on the [ports](#ports). The ports are the same as in the Docker
install. Asterisk from the distribution must not be installed: the installer refuses an
`asterisk.service` and an `/etc/asterisk` NeoPBX did not write.

### Install natively

From a checkout of this repository:

```sh
sudo install/install.sh --native --download     # the build of main install/neopbx.sh pins
sudo install/install.sh --native --from DIR     # a server binary and an Asterisk tarball you have
```

`--download` takes the server binary and the Asterisk tarball for the machine's architecture
from the public registry packages, by the SHA-256 that `install/neopbx.sh` names for each, and
checks each file against it before anything is installed. It needs no login. The four digests are
in the script's pinned block, which the workflow Native pins writes on main after each published
build (see [Images and tags](#images-and-tags)); a checkout whose block is empty refuses
`--download`. It also fetches the sound packs the image of that build carries: it reads
`neopbx-server/prompts/packs.json` of the pinned commit and takes each pack it names from the
registry by its SHA-256, as `docker/fetch-sounds.sh` does for the image ([prompts.md](prompts.md)).

`--from DIR` takes `neopbx-server-<version>-linux-<arch>` and
`neopbx-asterisk-<ref>-linux-<arch>.tar.gz` from DIR, each with a `.sha256` file next to it. That
is how CI installs, and how a machine without internet gets NeoPBX. Sound pack archives
(`<name>-<version>.tar.gz`) in `DIR/sounds` are taken too; without them the server keeps the packs
it has. To build both from a checkout:

```sh
docker buildx build -f docker/Dockerfile --target binary --output type=local,dest=dist .
mv dist/neopbx-server dist/neopbx-server-$(cat VERSION)-linux-amd64
(cd dist && sha256sum neopbx-server-*-linux-amd64 > neopbx-server-$(cat ../VERSION)-linux-amd64.sha256)
docker buildx build docker/asterisk --target tarball --build-arg RECIPE_REF="$(docker/asterisk/ref.sh)" --output type=local,dest=dist   # writes its own .sha256
sudo install/install.sh --native --from dist
```

The runs of Docker publish and Asterisk build keep the same files as workflow artifacts.

The installer:

1. Checks the system, systemd, `curl` and the tools it calls, and refuses a NeoPBX that is
   installed already or another Asterisk.
2. Writes `/etc/neopbx/neopbx.env` (never over an existing one), checks the ports, and gets and
   checks the build.
3. Makes the system users `asterisk` and `neopbx`, with the uids and gids 5060 and 5061 of the
   images when they are free, and puts `neopbx` into the group `asterisk`.
4. Makes the folders below, unpacks Asterisk into `/opt/neopbx/asterisk`, puts the server binary
   into `/opt/neopbx/bin`, adds the server's settings to the settings file as commented-out
   lines, and writes the units, the log rotation with its timer and the command `neopbx`.
5. Starts the server, waits until it answers `GET /api/health` and wrote Asterisk's
   configuration, then starts Asterisk and waits until it is fully booted and the server is
   connected to it.
6. Makes the owner account the way the Docker install does (see
   [The owner account](#the-owner-account)): the password goes into
   `/var/lib/neopbx/first-owner-password`, mode 0600, and nowhere else.

A failed install says how to start again: `sudo bash /opt/neopbx/neopbx.sh uninstall --yes`, which
keeps the data and the settings, then the install once more. When a command fails where the scripts
(`install.sh`, `neopbx.sh`, `neopbx-docker.sh`) expect no failure, they stop with the line and the
command and say that the fault is the installer's, not your system's: report those lines as an
issue. Options: `--owner NAME`,
`--no-setup`, `--timeout SECONDS`, `--yes`, `--any-os`. `--dir` is for Docker only: the native
folders are fixed.

### Where everything lives

| Path | Owner:group | Mode | What it is |
|---|---|---|---|
| `/opt/neopbx/neopbx.sh` | root | 0755 | The manager |
| `/opt/neopbx/bin/neopbx-server` | root | 0755 | The server binary; `neopbx-server.prev` is the one before the last update, `neopbx` a link to it |
| `/opt/neopbx/asterisk/` | root | read-only | The unpacked tarball; `asterisk.prev/` is the tree before the last Asterisk update |
| `/opt/neopbx/livekit/livekit-server` | root | 0755 | With `NEOPBX_MEETINGS=on`: LiveKit, which `neopbx-livekit.service` runs as a user of its own ([meetings.md](meetings.md#the-native-install)) |
| `/opt/neopbx/livekit-sip/`, `/opt/neopbx/valkey/` | root | read-only | With `NEOPBX_MEETINGS_DIAL_IN=on` too: LiveKit SIP and Valkey with their licences and `SOURCE`, which `neopbx-livekit-sip.service` and `neopbx-valkey.service` run as users of their own |
| `/opt/neopbx/state` | root | 0644 | The installed version and ref, and the SHA-256 of each file |
| `/etc/neopbx/neopbx.env` | root:neopbx | 0640 | The settings |
| `/etc/systemd/system/neopbx-server.service`, `neopbx-asterisk.service`, `neopbx-sip-keeper.service`, `neopbx-sip-keeper-b.service` | root | 0644 | The units, written again by each update |
| `/etc/logrotate.d/neopbx-asterisk` | root | 0644 | The rotation of Asterisk's own log files, when `NEOPBX_ASTERISK_LOG_FILES` is on |
| `/etc/systemd/system/neopbx-asterisk-logrotate.timer`, `.service` | root | 0644 | Run that rotation every 15 minutes |
| `/usr/local/bin/neopbx` | root | 0755 | The command line |
| `/var/lib/neopbx/` | neopbx:neopbx | 0700 | The server's data: database, secret, ARI password, the first owner password, `before-update/` with the database copy of the last update |
| `/var/lib/neopbx-media/` | neopbx:asterisk | 2750 | The media folder (`NEOPBX_MEDIA_DIR`): sound packs, uploaded prompts, music on hold, voicemail messages and greetings (`voicemail/`). The server writes, Asterisk reads through its group; it lies outside `/var/lib/neopbx`, which only the server may enter |
| `/usr/share/neopbx/sounds/` | root | 0755 | The sound pack archives of the installed build (`NEOPBX_SOUND_PACKS_DIR`); the server installs them into the media folder at its start |
| `/etc/asterisk/` | neopbx:asterisk | 2750 | Asterisk's configuration, written by the server; `custom/` for local additions |
| `/var/lib/asterisk/` | asterisk:asterisk | 0750 | Asterisk's own database |
| `/var/spool/asterisk/` | asterisk:asterisk | 0750 | Recordings and faxes. `recording/` (asterisk, 0750) is where Asterisk records voicemail; Asterisk does not make it, the installer does. The server reads a recording over ARI and moves it into the media folder |
| `/var/log/asterisk/` | asterisk:asterisk | 0750 | `messages.log` and `security.log`, only with `NEOPBX_ASTERISK_LOG_FILES` on |
| `/var/cache/asterisk/` | asterisk:asterisk | 0750 | Asterisk's cache |
| `/run/asterisk/` | asterisk:asterisk | 0750 | The control socket (0660), made by systemd for the Asterisk unit and gone when it stops |
| `/run/neopbx-sip-keeper/` | neopbx:neopbx | 0700 | The SIP keepers' sockets `sock` and `sock-b` (0600), made by systemd for their units |

These are the folders [pbx-link.md](pbx-link.md) names, at their default paths, and the media
folder outside the data folder. The installer refuses a settings file that moves the data folder,
the media folder, the sound packs or one of Asterisk's: the units allow writes
to these paths only. To keep the data on another disk, mount it at the folder.

The manager gives each folder its owner and mode at every install and update; a folder whose top
has another owner (a restored backup) gets the owner for everything below it.

### The units

`neopbx-server.service` runs `/opt/neopbx/bin/neopbx-server` as `neopbx` with the supplementary
group `asterisk` and `NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env`. It restarts always, after two
seconds; exit status 3 is a restart the server asked for. It may write `/var/lib/neopbx`,
`/var/lib/neopbx-media` and `/etc/asterisk` and nothing else (`ProtectSystem=strict`), and runs with `NoNewPrivileges`,
private `/tmp` and devices, no access to home folders, kernel settings, modules, logs, the clock
or control groups, only IP, Unix and netlink sockets, no new namespaces, no writable and
executable memory, and the system call filter `@system-service`. It holds no capability, unless
it listens on a port below 1024 (`NEOPBX_PORT`, and with `NEOPBX_HTTPS` on `NEOPBX_HTTPS_PORT`
and `NEOPBX_HTTP_PORT`): then it gets `CAP_NET_BIND_SERVICE` as its one ambient capability. The
install checks the same ports before it starts. `install --sip-firewall` and `update
--sip-firewall` add the unit `neopbx-sip-firewall.service`, the firewall helper, which alone holds
`CAP_NET_ADMIN` and keeps the firewall set of blocked SIP addresses
([security.md](security.md#where-the-server-may-change-the-firewall)); updates keep the choice and
`--no-sip-firewall` removes it.

`neopbx-asterisk.service` runs `/opt/neopbx/asterisk/sbin/asterisk -f -n -C
/etc/asterisk/asterisk.conf` as `asterisk`, in UTC. That is the tarball's launcher, which keeps the
lines of SIP packets Asterisk's ACL rejects out of the journal and counts them instead
([security.md](security.md#without-the-firewall)), and sets
the bundled OpenSSL's configuration before it starts `asterisk.bin`. Without
`/etc/asterisk/asterisk.conf` the start fails at once (`AssertPathExists`). It restarts always,
may write only its four folders under `/var`, has the same sandbox as the server except the
memory rule, and holds no capability. systemd makes `/run/asterisk` for it.

`neopbx-sip-keeper.service` runs `/opt/neopbx/bin/neopbx-server sip-keeper --socket
/run/neopbx-sip-keeper/sock` as `neopbx` with the server's sandbox, no capability and
`Restart=on-failure`. `neopbx-sip-keeper-b.service` is the same on `sock-b` in the same folder;
both keep the folder when they stop (`RuntimeDirectoryPreserve`). They name neither of the other
units, so the server's restart leaves them and the web caller's calls they hold alone. A keeper an
update drained exits once it holds nothing, and its unit is disabled, so it stays stopped.

Neither unit names the other: stopping, restarting or a crash of the server never touches
Asterisk. On the first install the manager starts Asterisk after the server wrote its
configuration; at a boot both start at once, and the configuration is there.

Both programs log to the journal, which rotates itself and by default keeps at most 10 % of the
file system (journald.conf `SystemMaxUse=`): `journalctl -u neopbx-server -u neopbx-asterisk`.
Under a SIP flood Asterisk logs a line or two per packet, so its unit has a rate limit of its own
(`LogRateLimitIntervalSec=60s`, `LogRateLimitBurst=1000`; journald multiplies the burst by a factor
of 1 to 6 that grows with the free disk space). Beyond it the journal drops Asterisk's lines for
the rest of the minute and logs how many it dropped, and the flood cannot push everything else out
of the journal.

Asterisk writes no log file unless `NEOPBX_ASTERISK_LOG_FILES=on` is in the settings file. Then it
also writes `messages.log` and `security.log` into `/var/log/asterisk`. logrotate keeps eight
weeks of them and tells Asterisk to reopen them; `maxsize 50M` rotates a file early, and
`neopbx-asterisk-logrotate.timer` runs that rule every 15 minutes, with its own state file, so a
flood is cut within a quarter of an hour and not only at the system's daily logrotate run. The run
is skipped while there are no log files. A minimal system has no logrotate: `install.sh --native`
installs it after asking, and an update warns while the log files are on without it.

### The settings file

`/etc/neopbx/neopbx.env` holds the server's settings, as `.env` does in the Docker install, with
`NEOPBX_HOST=0.0.0.0` and `NEOPBX_DATA_DIR=/var/lib/neopbx` set. It is written once and never
overwritten; an update adds the keys of its template it lacks, and the server's other settings
as commented-out lines (`neopbx-server env add-missing`). After a change:
`sudo systemctl restart neopbx-server`. The same keys as in the [settings](#settings) table apply,
without the Docker ones (`SERVER_IMAGE`, `DATA_ROOT`, ...).

### Manage natively

`sudo bash /opt/neopbx/neopbx.sh COMMAND`:

| Command | What it does |
|---|---|
| `status` | Both units and the SIP keeper's, the versions, `GET /api/health`, the calls Asterisk has up, where the console is |
| `logs [server\|asterisk] [--follow] [--tail N]` | The journal of both units, or of one |
| `stop [server\|asterisk]` | Stops both, or one, and keeps it stopped after a reboot. With calls up it asks before Asterisk stops. |
| `start [server\|asterisk]` | Starts both, or one, and waits until they are up |
| `update --from DIR \| --download` | See below |
| `rollback [--with-database \| --undo]` | See below |
| `uninstall [--purge]` | See below |
| `owner-password` | Prints the first owner password file |
| `realnet-timer on\|off\|status` | Runs the real-network smoke test every night, stops that, or shows the timer and the last result ([real-network-test.md](real-network-test.md)) |

The command line is `neopbx` ([cli.md](cli.md)). `neopbx local ...` runs the server's own commands
with the settings file and, started by root, as the user `neopbx`, so the files they write keep
their owner. A lost password: `sudo neopbx local reset-password owner`. For an owner who signs in through a
provider or the directory and cannot any more, add `--sign-in-here`
([identity.md](identity.md#an-owner-who-cannot-sign-in-there)).

### Update and rollback

```sh
sudo bash /opt/neopbx/neopbx.sh update --download          # the build this copy pins
sudo bash /opt/neopbx/neopbx.sh update --from DIR          # files you have
sudo bash install/neopbx.sh update --download              # from a newer checkout
```

Run from a newer checkout, the script first puts itself into `/opt/neopbx`. Then it adds the
settings the file lacks, checks the folders and:

1. The server, when its binary changed (`--force`: also when not): it checks that the disk has room
   for a copy of the SQLite database, writes the new binary and a copy of the one that runs beside
   it, stops the server, renames both into place (the one before stays as `neopbx-server.prev`;
   `--force` with the same binary leaves that one alone), and starts it. Without room in `/opt` the
   server is not stopped, and when a later step fails before the start, the server before runs again.
   The new server works on a copy of the database until it is healthy, and then keeps the one from before in
   `/var/lib/neopbx/before-update` ([updates.md](updates.md#the-database-at-an-update)). When the server does not
   answer `GET /api/health` within `--timeout` (240 seconds), or systemd restarted it three
   times, it rolls back: the binary before goes back, with the database from before the update, the server starts
   again, and the update ends with an error that says so. Calls that are up go on while the
   server is away; new calls take the failsafe for those seconds.
2. Asterisk, only when its tarball changed and no call is up. Asterisk counts its calls itself
   (`core show calls`). With calls up, or when Asterisk does not answer, the old one keeps
   running and the script says so; `update --force` replaces it anyway and ends those calls. The
   new tree is unpacked next to the old one and must start (`asterisk -V`) before Asterisk stops.
   The tree before stays as `asterisk.prev`; when the new Asterisk does not come up, it goes back.
   After a power cut between the two renames, the unit puts the tree back that was in place before
   it starts, and the next `update`, `rollback` or `start` brings the notes in line with it.
3. The units are written again; a change to the Asterisk unit applies at its next start.
4. The SIP keeper, after a new server binary, starts with it in its free slot: the one whose
   keeper holds no connection (restarted in place), else the unit that does not run. Once the new
   keeper answers, the one in the other slot is drained: it takes no new device, the server moves
   its idle signed-in apps and web callers to the new keeper (one in a call stays until the call is
   over), it ends once its connections are over, and its unit is disabled. A new keeper that does not answer leaves the one before taking connections, and
   the update says so. When both slots hold connections it waits up to a minute for one to hold
   none; otherwise both keep running the binary before and the next update tries again. The
   update from the console does the same once `neopbx.sh update` has written the second slot's
   unit; before that it renews the one keeper as earlier releases did
   ([#2319](https://github.com/neo-stk/neopbx/issues/2319)).

With PostgreSQL there is no database copy: the update says so, and a rollback works only while
the new binary added no migration. [Take a backup](#back-up-and-move-natively) first. Set
`max_locks_per_transaction = 256` on a PostgreSQL server that also runs other databases, so a
restore finds room in its lock table ([backup.md](backup.md#postgresql)).

`rollback` swaps `neopbx-server` and `neopbx-server.prev`, so a second rollback goes forward
again. The database stays as it is, which works while the newer binary added no migration. When the
older one could not open the database, the rollback changes nothing, says so before it stops the
server, and names the way with the database. `rollback --with-database`
also puts back the database from before the last update, whether `neopbx.sh` or the Updates page
installed it. It names the copy, its version and its time and asks first. What came since then is
lost: settings, accounts, the call log, and the entries of new recordings, voicemail messages and
faxes. The copy is used up by that, and the server deletes it 14 days after the update. When the
version before does not come up, either rollback puts everything back and the newer one runs again.
After a power cut in the middle, `rollback --undo` takes back the newest database
([updates.md](updates.md#ways-through-updates-and-rollbacks)). When
the update that brought the running version also changed Asterisk, the rollback puts the Asterisk
tree from before back in its place too (the two trees change places like the binaries). That ends
calls, so while calls are up the rollback changes nothing and says so; `--force` goes back anyway.
A rollback gives the SIP keeper the other binary as an update does. Going back to a server from
before the keeper's second slot (#2319), which dials only the first slot's keeper, restarts the
first slot's keeper with that binary and stops the second. That cuts the connections the keepers
hold, so while they hold any the rollback changes nothing and says how many; `--force` goes back
anyway.

### Back up and move natively

```sh
sudo NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env /opt/neopbx/bin/neopbx-server backup --passphrase-file /root/neopbx-passphrase --out /root
```

The server keeps running. The backup holds the database (SQLite or PostgreSQL), Asterisk's `custom/` folder, the
recordings of calls and meetings, voicemail, faxes, chat files, uploaded prompts and music, and with a passphrase also
the server's keys and settings.
Without one it only restores on the same server, or with the old server's secret. With PostgreSQL
the machine needs `pg_dump`, at least as new as the database server
([backup.md](backup.md#postgresql)). Copy the file to another machine and keep the passphrase
apart from it. Backups by a schedule and to a target are under Admin › Settings › Backup and updates; who may do what
there is the same as [in the Docker install](#backup).

A copy of the folders is no replacement: the data lies in several of them
([Where everything lives](#where-everything-lives)), not in `/var/lib/neopbx` alone, a copy of an SQLite database that
is in use can be damaged, and with PostgreSQL the database is in none of them.

To move to a new machine, install NeoPBX there, copy the file and the passphrase to it, then:

```sh
sudo systemctl stop neopbx-server
sudo NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env /opt/neopbx/bin/neopbx-server restore /root/FILE --passphrase-file /root/neopbx-passphrase --yes
sudo systemctl start neopbx-server
```

### Uninstall natively

```sh
sudo bash /opt/neopbx/neopbx.sh uninstall           # asks first
sudo bash /opt/neopbx/neopbx.sh uninstall --purge   # also deletes data, settings and the users it made
```

Without `--purge` the units, `/opt/neopbx`, the command `neopbx`, the log rotation, the sound
packs in `/usr/share/neopbx/sounds`, `/var/log/asterisk` and `/var/cache/asterisk` go. The data
(`/var/lib/neopbx`, `/var/lib/neopbx-media`, `/etc/asterisk`, `/var/lib/asterisk`,
`/var/spool/asterisk`), the settings in `/etc/neopbx` and the two users
stay; an install uses them again, with the same owner account. `--purge` deletes those too, but
only the users, groups and group memberships the install made: it notes them in
`/etc/neopbx/accounts-made`, so an `asterisk` user or group that was there before, for example of a
removed distribution package, stays. An install from before that note keeps both users at a purge
and says so.

## Images and tags

- `ghcr.io/neo-stk/neopbx`: the server, built from `docker/Dockerfile` for amd64 and arm64.
  `.github/workflows/docker-publish.yml` publishes it after each version bump on main with the
  tags `dev`, the version (such as `1.0.0-rc.1` or a build's `1.0.0-rc.1.dev.3`) and `sha-<commit>`.
  There is no `latest`: a release's `compose.yml` names its images by digest. Only main writes to the registry; a run by hand on another branch only builds.
- `ghcr.io/neo-stk/neopbx-asterisk`: Asterisk, tagged with its recipe's ref
  ([asterisk-build.md](asterisk-build.md)).
- For the native install, next to the images: `ghcr.io/neo-stk/neopbx:<version>-linux-<arch>`,
  the server binary of that version, and `ghcr.io/neo-stk/neopbx-asterisk:<ref>-linux-<arch>`,
  the Asterisk tarball, each an OCI artifact with one blob whose digest is the file's SHA-256.
  Docker publish and Asterisk build push them on main, after the image's source for Asterisk,
  and then start Native pins (`.github/workflows/native-pins.yml`). That workflow looks up the
  four digests for the version and the recipe main names, writes them into the pinned block of
  `install/neopbx.sh` with `repotool native-pins --set` and pushes the commit "chore: pin the
  native install to <version>". While one of the four is not published yet it does nothing.
  `repotool native-pins --check` checks the block; `repotool bump-version` moves only the
  script's own `VERSION`.

`install/compose.yml` names the version of its own commit and the Asterisk ref of its own recipe,
so a checkout installs the images that belong to it.

Images by digest: each image's default in `compose.yml` names it by tag and, where one is known, by
digest (`tag@sha256:...`). The meetings' images (LiveKit, Valkey, LiveKit SIP, Egress) always;
`install/test/image-digests.sh` checks that each digest is still the one the registry has for the
tag next to it. A release's `compose.yml` also names the server's and Asterisk's images by digest:
the release workflow takes the digests of the images Docker publish built from the tag's own commit
and writes them in with `install/pin-digests.sh` before it signs `SHA256SUMS`, so a release install
pulls exactly the images the signature covers. A tag set in `.env` (`SERVER_TAG`, `ASTERISK_TAG`,
`LIVEKIT_TAG`, ...) replaces the default whole and takes its image by that tag alone, also for a
`docker compose` run by hand; `SERVER_TAG=<tag>@sha256:<digest>` names a digest of your own.
`neopbx-docker.sh` sets such a tag itself, as two marked lines in `.env`:

- with `--images-from`, for the server, Asterisk and each meetings image a tarball brought, since a
  loaded tarball carries no registry digest; a meetings image no tarball brought keeps its digest;
  the next update from tarballs sets them to its own, and one without `--images-from` removes them;
- at `rollback`, which runs the image from before the update under its tag; the next update removes
  the lines.

An image taken by tag instead of the release's digest says so in one line at every install, update
and `status`.

`repotool bump-version` moves the server tag
with every version; CI fails when the Asterisk tag is not what `docker/asterisk/ref.sh` prints,
so a recipe change updates `compose.yml` in the same pull request.

The server image: Alpine with `ca-certificates`, `tzdata`, `su-exec` and `setpriv`, the static binary at
`/usr/local/bin/neopbx-server` and as `neopbx` (the command line), data under `/var/lib/neopbx`,
a health check on `/api/health`, no secrets inside (the server makes its secret and the ARI
password in the data folder at the first start). The web app and the Go binary are built on the
build machine's platform and cross-compiled, so a multi-arch build emulates only the last
stage. `.node-version` and the Dockerfile's `ARG NODE_VERSION` must agree; CI checks it.

## Tests

| What | Where it runs | What it proves |
|---|---|---|
| `install/test/unit.sh` | CI (install-checks), anywhere | The settings file (written once, missing keys added once, values kept), versions, the supported systems, which `COMPOSE_PROFILES` turn the meetings fence on, the update's plan for the meetings' containers (made again, removed, and held while meetings are live or the count fails, `--force` going ahead), the update's plan for Asterisk (start, keep, recreate, wait for calls), the SIP keeper at an update (the one-slot install: started, replaced at 0, kept with calls or without an answer; the two slots: the free one recreated and the one before drained, swapped back at the next update, the one before kept when the new keeper does not answer, both kept while both hold calls), the backup before an update (without keys and the optional groups, a failure or a stopped server stopping the update, `--no-backup`) and the backup of the update before removed after a healthy one, `rollback` (refused without a way back or without room for the safety backup; the question with what came since and where its files go; the restore as-is with the image from before, else the update's, else the update's server started again and said as it is; the files since the update kept beside the data and in place; Asterisk kept while calls are up or uncounted, put back by the next rollback; used once), the arguments, refusal to install a release without a key |
| `install/test/remote-update.sh` | CI (install-checks), anywhere | `remote-update.sh`: the arguments (hosts, folders and numbers it refuses), the quoting of commands for the remote shell, the upload folder (made for the ssh user alone, links refused), the host check (sudo, architecture), when Asterisk's image is copied, the health check, and a dry run that prints the whole update and calls no ssh, scp or Docker |
| `install/test/native-walk.sh` | CI (native-walk), anywhere | Every way of up to four steps through updates and rollbacks of the native install, with servers that are scripts: after each step a version runs with its data, the kept database is one its version opens, and every command a message names helps |
| `install/test/native-unit.sh` | CI (install-checks), anywhere | The native manager: the settings file, the fixed folders, the database file, `--from` (one file per kind, copies checked and used, the folder left as it is, `.sha256` checked, a binary that is no server refused), a tarball with files outside `opt/neopbx/asterisk` refused, `--download` (refused without pins, both files fetched and read, a blob with another digest refused, the sound packs of the pinned commit's lock fetched and checked), the sound packs of `--from DIR/sounds` and their replacement, both units (no dependency on each other, hardening, the capability only below port 1024, also for the HTTPS ports, the launcher), the SIP keeper's two units (the second on its own socket in the same folder) and the update that starts the new keeper in the free slot and drains the one before once it answers, meetings (dial-in and recordings refused naming Docker, an ICE TCP port below 1024 refused, the meetings folder fixed, LiveKit's unit as a user of its own with a root step copying the configuration into its runtime folder, no credentials and no capability, its tarball checked against the pin, dial-in refused without LiveKit SIP's and Valkey's builds, taken with their pins or both beside the build, their tarballs checked against their `.sha256` and the pin, and without `--from` downloaded from their own packages by the pinned digests, their units of LiveKit's kind and in order after Valkey, the server's unit saying dial-in runs natively, their ports named when another program holds one, dial-in off removing both, its restart decided from what it was started with: held while meetings are live or the count fails, done at the next update with none or with `--force`, meetings off held the same way, changed meetings settings restarting the server once), the update's plan for Asterisk, the calls count, the binary and tree swaps with `.prev`, the database copy, the arguments, `install.sh --native` |
| `install/test/livekit-pins.sh` | CI (install-checks), with the network | LiveKit's pins in `install/neopbx.sh`, amd64 and arm64, against the `checksums.txt` of LiveKit's release |
| `install/bundled/check-pins.sh`, `install/bundled/check.sh` | Native bundled builds (for a pull request that changes `install/bundled/`), with the network | The tags of LiveKit SIP and Valkey still name the pinned commits and the versions are `compose.yml`'s; both tarballs, built for amd64 and arm64, carry their licences and `SOURCE`, LiveKit SIP starts on Debian 12 and 13 and Ubuntu 22.04 and 24.04 with the distribution's libraries, and Valkey answers only with its password, on 127.0.0.1 only, without writing to disk ([meetings.md](meetings.md)) |
| ShellCheck | CI (install-checks) | Every script |
| `install/test/e2e.sh IMAGES` | CI (install), or a container with its own network | Install, owners and modes, first start without restarts, the owner's password in no log, sign-in, `GET /api/pbx/status` connected and matching the disk, the failsafe loaded, the SIP keeper running the server's image as its user, an update of the server that leaves Asterisk running and the SIP keeper with a held connection in the same process and keeps a backup without keys with the images it replaced as the way back, an update of Asterisk that gives the keeper the new image once it holds nothing, the server stopped alone with Asterisk running on with the failsafe, start, dial-in by phone turned on by an update: the meetings fence with `NET_ADMIN` alone, the meetings folder read-only and its table, LiveKit SIP running after it, the server offering dial-in, UDP from Docker's bridge reaching a port past LiveKit SIP's RTP ports but none of them, other media ports moving the table and starting LiveKit SIP again, LiveKit SIP waiting and the server saying `fence_down` while the fence and its mark are gone, Valkey, LiveKit and LiveKit SIP started by that update from `compose.yml`'s images and Egress not, another Valkey tag making Valkey again and a new media range starting LiveKit again, an update without dial-in removing LiveKit SIP, the fence and its table, and one with meetings off removing LiveKit and Valkey, `rollback` across a real migration (CI's update image has one more): the image from before restores its backup over the migrated database and keeps that database, both images from before run again, the sessions made after the update end, and a second rollback is refused; then an update whose extra migration fails stops naming the way back, and `rollback` brings the server from before back healthy over the half-migrated database, uninstall keeping data and removing the keeper with its volume, a second install over it, purge, and no `ERROR` in either log outside `install/test/log-allow.txt` |
| `install/test/native-container.sh SYSTEM FIRST SECOND` | CI (native install, on Debian 12 and 13 and Ubuntu 22.04 and 24.04) | Runs `install/test/native-e2e.sh` in a container of that system that boots systemd: install from the files in FIRST, both units active and started once, their sandbox and that the server's does not name Asterisk, users, owners and modes, the processes' users, groups and capabilities, Asterisk started through the launcher, the owner's password in no log, sign-in, `neopbx local` as `neopbx`, `GET /api/pbx/status` connected and matching the disk, the failsafe loaded, `core restart now` in the same process through the launcher, no log files by default and Asterisk's output in the journal with a rate limit, the log files and their rotation (timer and logrotate) with `NEOPBX_ASTERISK_LOG_FILES=on`, the SIP keeper's unit running and hardened, an update to the server build in SECOND with Asterisk running on and the SIP keeper with a held connection in the same process, rollback and forward with the keeper replaced once it holds nothing, the server stopped alone with Asterisk answering with the failsafe, an update to a broken binary rolled back, an update of Asterisk to a changed tarball, uninstall keeping only the data, a second install over it, purge leaving no file, no `ERROR` in the journal outside `install/test/log-allow.txt`, then an install with meetings off and an update that turns them on: LiveKit's tarball checked, the server started again, LiveKit's unit running as neither root nor `neopbx` with no capability and reading neither the database, the settings nor its configuration file (against a file it can read), its sockets only the API on 127.0.0.1:7880, ICE on 7881 and UDP in the media range, the server's meetings status reaching it, an update that turns meetings off removing it, and a purge stopping it and leaving no unit, binary or runtime folder; then dial-in turned on with LiveKit SIP and Valkey downloaded from their packages by the pinned digests: both checked, both units running their programs as users of their own with no capability, reading neither the database, the settings, the server's configuration files nor each other's copy, Valkey's password only in the server's files (neopbx:neopbx 0640) and in no unit or the settings, Valkey on 127.0.0.1:6390 alone and not on another address and answering nothing without its password, LiveKit SIP on 127.0.0.1:5070 alone, a call from Asterisk that LiveKit SIP decides with LiveKit over Valkey, `status` showing both, dial-in off removing both while LiveKit runs on, and the purge removing them too |

`e2e.sh` takes the host's ports; run it only on a machine where nothing else uses them. On a
shared machine run it inside docker-in-docker:

```sh
docker run -d --privileged --name neopbx-e2e docker:29.1.3-dind dockerd --host=unix:///var/run/docker.sock
docker exec neopbx-e2e apk add --no-cache bash curl iproute2 coreutils
docker cp install neopbx-e2e:/src/install                      # and the image tarballs to /images
docker exec neopbx-e2e bash /src/install/test/e2e.sh /images --any-os
docker rm -f neopbx-e2e
```

`native-container.sh` needs Docker on a host with cgroup v2 and runs the container privileged,
with a private cgroup namespace and its own network, so it takes no port of the host and several
systems can run side by side. CI runs it on GitHub's `ubuntu-24.04` runners: their Docker uses
cgroup v2, so systemd as the container's first process gets a cgroup tree of its own and runs
the units with their sandbox as on a real machine. A virtual machine image would also work but
takes minutes to boot and needs an image per system; the container starts in seconds from the
system's official image. The container is a test bed, not a supported way to run NeoPBX.

## Not there yet

- The installer's terminal logo, which the owner draws (#122). The header is one plain line.
