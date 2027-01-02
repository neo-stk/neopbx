# Media settings and music on hold

This page covers how calls carry their audio: the codecs in order, SRTP and TLS, DTMF, NAT, ICE
with STUN and TURN for web and app callers, the tone zone, and music on hold with its classes. It
builds on [calling.md](calling.md) (devices, trunks), [asterisk-config.md](asterisk-config.md) and
[prompts.md](prompts.md) (the media folder, the converter).

The code:

| Package | What it is |
|---|---|
| `neopbx-server/mediaconf` | The settings per device kind and for trunks, the overrides per device and trunk, the checks and warnings, the `pbx.Part` that writes them into the endpoints, and the restrictions for devices and trunks that cannot meet a required setting |
| `neopbx-server/music` | Music on hold classes: the pack's classes, uploaded classes and their files, the class per department, the `pbx.Part` for `musiconhold.conf` |
| `neopbx-server/asterisk/astconf` | DTMF, NAT, ICE and optional SRTP per endpoint, TURN and the ICE host candidates in `rtp.conf`, the 40 tone zones in `indications.conf` (`tones.go`, `tone_zones.json`) |
| `neopbx-server/console/routes/mediasettings`, `.../music` | The API |
| `web-ui/src/lib/settings/tabs/MediaTab.svelte`, `web-ui/src/routes/(console)/music-on-hold`, `web-ui/src/lib/media` | The console pages |

## Levels

Each setting is read from three levels; the first that sets it wins:

1. the device's or trunk's own settings (an override),
2. the settings of its kind: desk phones, web callers, apps, adapters, other SIP devices, trunks,
3. the built-in defaults.

| Kind | Codecs | SRTP | TLS | DTMF | NAT |
|---|---|---|---|---|---|
| Desk phones, other SIP devices | G.722, A-law, µ-law | off | optional | RFC 4733 | automatic |
| Web callers | Opus, G.722, A-law, µ-law | required | required | RFC 4733 | with ICE |
| Apps | Opus, G.722, A-law, µ-law | optional | optional | RFC 4733 | automatic |
| Adapters | A-law, µ-law | off | optional | RFC 4733 | automatic |
| Trunks | A-law, µ-law | the template's | optional | the template's | the template's |

A trunk made from a provider template keeps the template's codecs, SRTP, DTMF and NAT unless the
trunk kind or the trunk's own settings set them. Web callers always run over the server's HTTPS
with DTLS, RFC 4733 and ICE ([web-caller.md](web-caller.md)); only their codecs can change.

## Codecs

The codecs are a list in order of preference. The build's codecs are Opus and G.722 (wideband),
G.711 A-law and µ-law, and GSM; Asterisk converts between all of them. G.729 passes through only,
without conversion, so both ends must speak it. Web callers and apps may only use the codecs
browsers have (Opus, G.722, G.711). A provisioned phone's file carries the codecs of its device, so
a change here tells the phones whose list changed to fetch their files again. A phone's own list is
its device's override. The settings answer names each codec with `transcoded`,
`browsers` and `wideband`.

While Asterisk runs without its Opus module, the server leaves Opus out of every device's and trunk's
codecs and out of the phones' files, and an endpoint that has only Opus gets G.722 and G.711. It asks
Asterisk (`core show translation paths opus`) before the first apply, after every connect and after
every reload. Admin Home shows `opus_missing` until the module is back; the settings stay as they are.

## SRTP and TLS

Each is `off`, `optional` or `required`. SRTP here is SDES: the keys travel in the signalling, so
SRTP needs TLS. `optional` offers SRTP where the device uses TLS and plain RTP elsewhere.

A setting a device or trunk cannot meet does not take it out of service for emergencies:

| Combination | What happens |
|---|---|
| TLS required, the device uses UDP or TCP | Held to emergency calls |
| TLS off, the device uses TLS | Held to emergency calls |
| SRTP required, the device does not use TLS | Held to emergency calls |
| A web caller without a codec browsers have | Held to emergency calls |

A held device sits in the failsafe's dialplan context, which dials only emergency numbers, and the
engine does not ring it. A held trunk stays in Asterisk, because every trunk is in the emergency
route, but carries no other call in or out. The settings answer lists what is held in `held`, and
the Media tab shows it. An override of a single device or trunk that asks for SRTP without TLS is refused
(`media_srtp_needs_tls`), since the admin chose that device by hand.

The answer also carries warnings for combinations that phones and providers often cannot do,
without refusing them: Opus first on desk phones or adapters, no G.711 at all, G.729 (no
conversion), an adapter that does not start with G.711 (fax), SRTP required with TLS only
optional, TLS required for a device kind, ICE on desk phones.

Provisioned desk phones follow their device: the phone's files take the device's transport and
the SRTP its endpoint gets from these settings, so a phone is told to require SRTP exactly when its
endpoint requires it ([provisioning.md](provisioning.md)). A change here or of a device's transport
that moves a phone's endpoint tells that phone to fetch its files again (the check-sync NOTIFY,
audited as `phone.resynced` with the reason `media_changed`); a phone that cannot be told takes the
change at its next fetch.

A device is never left out of Asterisk because of its transport. A device set to TLS runs on TLS
while the server offers SIP over TLS: the configuration writes the TLS listener, which needs
Asterisk's copy of the certificate, and the running Asterisk has that transport
([certificates.md](certificates.md)). While it does not, the device runs on UDP (TCP when only TCP
is offered), its phone's file says the same, and its setting stays TLS. The rules above then apply
to the transport it runs on: a device that requires TLS, or requires SRTP (the keys would travel in
the clear), is held to emergency calls and appears in Held.

The server keeps one answer to "is TLS offered": that of the last configuration Asterisk took. The
phones' files, Held, the engine's restrictions and Admin Home all read it, so a configuration that
fails to apply changes none of them. Admin Home lists the enabled devices set to TLS under Needs
attention (`devices_without_tls`) until SIP over TLS is back: while the configuration writes the
listener and Asterisk does not have it, it says that SIP over TLS takes effect after a restart of
Asterisk and leads to the phone engine; otherwise it leads to the certificates. When the transports
that devices run on change, every provisioned phone whose endpoint moved is told to fetch its files
(`phone.resynced` with the reason `endpoint_changed`) once Asterisk took the configuration that moved
it, so it moves by itself; a call that is up stays.

## DTMF

`rfc4733` (nearly every phone), `inband`, `info` (SIP INFO), `auto` and `auto_info`, Asterisk's
`dtmf_mode` values. Empty takes the next level's.

## NAT, ICE, STUN and TURN

`nat` is `auto` (Asterisk's NAT helpers: `rtp_symmetric`, `force_rport`, `rewrite_contact`), `off`
(none, for the local network or a VPN; a device on TLS keeps `rewrite_contact`, so it is called over the
connection it opened) or `ice` (the helpers and ICE). The server's own NAT
settings (external address, local networks) are in Settings › Network.

For web and app callers on another network:

- **STUN server** (`media.stun_server`): Asterisk's `stunaddr` in `rtp.conf`, and the STUN entry
  web callers get.
- **TURN server** with **TURN user** and **TURN password**: Asterisk's own TURN login
  (`turnaddr`, `turnusername`, `turnpassword`), needed only when Asterisk itself sits behind a strict
  router. The password is sealed with core calling's key.
- **TURN shared secret**: with it, `GET /api/media/ice-servers` gives each signed-in person (a
  browser session or an API token, so the phone apps too) TURN credentials of their own that end
  after 24 hours, in the TURN REST form of coturn's `use-auth-secret` (the user is
  `<end as Unix time>:<account>`, the password the base64 of its HMAC-SHA1 under the secret), with
  `expires_at`. The web caller asks for them each time it gets its SIP credentials; without them
  calls go on without a relay. The secret is sealed with core calling's key, is write-only and is
  never answered (`has_turn_secret` says whether there is one).
- **Ways to reach the TURN server** (`turn_transports`): `udp`, `tcp` and `tls`, by default UDP
  and TCP. Each becomes an address: `turn:host:port?transport=udp`, `…?transport=tcp`, and for TLS
  `turns:host:5349?transport=tcp`. TCP and TLS get through networks that block UDP; TLS on port
  443 also through networks that let only HTTPS out. **TLS address of the TURN server**
  (`turn_tls_server`) names the TLS listener when it is not the TURN server's host on 5349.
- **Public address for local addresses**: pairs of a local and a public IPv4 address, written as
  `[ice_host_candidates]` in `rtp.conf`, for a server behind a router with a fixed public address.
  **Offer the local addresses too** keeps the local candidates for callers in the office.

Asterisk offers every address of the machine for a call's sound, and the browser or app tries each. NeoPBX leaves out
those that nobody outside comes in by (`ice_deny` in `rtp.conf`, `pbx.ClosedAddresses`): the addresses of a bridge with no
network card and no gateway behind it, such as Docker's, Podman's and libvirt's own networks, and of its ports. The LAN, a
bridge over a network card, a VPN and IPv6 stay, an address in the setting above stays, and so does everything when no
other address with a link would be left. The server looks every 10 seconds, and a network that comes or goes needs no restart of
Asterisk. The addresses phones and providers get in SIP don't come from this list.

### Running coturn next to NeoPBX

NeoPBX does not ship a TURN server. coturn is the usual one; run it next to the server, on a host
with a public address, and give NeoPBX its address and shared secret. A compose file for it:

```yaml
services:
  coturn:
    image: coturn/coturn:4.7.0
    network_mode: host                 # the relay ports must be reachable as they are
    restart: unless-stopped
    volumes:
      - /etc/letsencrypt/live/turn.example.net:/certs:ro   # for TLS; leave out for UDP and TCP only
    command:
      - -n
      - --log-file=stdout
      - --no-cli
      - --fingerprint
      - --realm=turn.example.net
      - --use-auth-secret
      - --static-auth-secret=${TURN_SECRET}  # the same value as NeoPBX's TURN shared secret
      - --listening-port=3478
      - --tls-listening-port=5349
      - --cert=/certs/fullchain.pem
      - --pkey=/certs/privkey.pem
      - --min-port=49160
      - --max-port=49999
      - --external-ip=203.0.113.20     # the host's public address, when it is behind NAT
      - --no-multicast-peers
      - --denied-peer-ip=10.0.0.0-10.255.255.255
      - --denied-peer-ip=172.16.0.0-172.31.255.255
      - --denied-peer-ip=192.168.0.0-192.168.255.255
      - --allowed-peer-ip=203.0.113.10 # NeoPBX's address: the relay may reach it and nothing else in private ranges
```

Open 3478 (UDP and TCP), 5349 (TCP) and the relay range (UDP) in the firewall. Then, in the
console under Settings, Media, or with the command line:

```sh
neopbx media set --turn-server turn.example.net:3478 --turn-secret "$TURN_SECRET" --turn-transports udp,tcp,tls
neopbx media ice-servers      # what a web caller gets now
```

The denied ranges keep the relay from being used to reach other machines in private networks; the
allowed address must be the one Asterisk's ICE candidates name. When NeoPBX runs in the same
private network as coturn, allow that address instead.

## Tone zones

Callers hear the dial tone, ringing and busy tone of a tone zone. The 40 zones of Asterisk 24's
`indications.conf.sample` are data in `astconf/tone_zones.json`; `tones.go` maps a country to its
zone (`GB` to `uk`). `media.tone_zone` empty follows the server's country, and Germany's zone when
the country has none.

## Music on hold

A class is a set of music that plays shuffled (`random`) or in the order of its files (`alpha`).

- **Pack classes**: `default` plays the music pack `music-default` from `<media>/moh/default`
  ([prompts.md](prompts.md)); other music packs add a class each. They cannot be changed.
- **Uploaded classes**: names of lowercase letters, digits, `-` and `_`, up to 40, not `general` and
  not starting with `class-`. Each takes up to 50 files, WAV or MP3 up to 20 MB and 10 minutes.
  The converter trims the silence, sets the loudness to -24 LUFS, under the prompts, and writes
  each format Asterisk plays into `<media>/moh/class-<id>/`, named `NNN-<token>.<format>` so the
  order of play is the order of the names. A reorder renames the files in two steps.

While the drive with `<media>/moh` is away, an upload is refused with 409 `music_drive_away` (`music/files_away.go`, #2917),
as the drive would cover the file once it is back. The recordings of prompts and announcements in
`<media>/custom` and the greetings of menus in `<media>/menu-greetings` (`ivr/files_away.go`) do the same (409 `prompt_drive_away`). A file `.neopbx-files` in the folder says that the drive is there; Admin
home names a folder that lacks its files.

`musiconhold.conf` gets a class per class with files, mode `files` and `sort=alpha` or
`sort=random`. A comment with the revision of the class's files changes with every upload,
reorder and removal, so the apply reloads `res_musiconhold`.

What plays when an extension holds a call: its department's class, else the default class
(`calling.music_on_hold_class`, set on the page by a person with `server.config`), else
`default`. A class in use (the default, a department's, a queue's `music_class`) cannot be
deleted; the class answer lists its uses in `in_use` (`default`, `department:<id>`,
`queue:<name>`). Another part adds its uses with `music.RegisterUse` in an init function, as
`queues/queuestore` does. The call handling's class, a queue's and a parking slot's take only a
class that exists: `music.CheckClass` refuses any other with `music_class_not_found` (400), since
it would play the default class without a word. The console picks them from a list
(`lib/media/MusicClassPicker`).

Music on hold uses the prompt permissions: `prompt.view` to read, `prompt.edit` to change. Classes
belong to the whole server, so changing them needs `prompt.edit` over every department; a
department's class needs it in that department.

## The API

| Route | Permission | What it does |
|---|---|---|
| `GET /api/media/settings` | `server.config` | The settings of each kind, the defaults, the codecs, STUN, TURN, the ICE host candidates, the tone zones, warnings and what is held |
| `PATCH /api/media/settings` | `server.config`, step-up for sessions | Changes them; a kind's profile is replaced as a whole |
| `GET /api/media/overrides` | `server.config` | The devices and trunks with settings of their own |
| `PUT`, `DELETE /api/media/devices/{id}`, `/api/media/trunks/{id}` | `server.config`, step-up for sessions | Sets or removes one device's or trunk's own settings; empty fields take the next level |
| `GET /api/media/ice-servers` | signed in | The STUN and TURN servers of the web caller and the apps, TURN credentials of the person's own and when they end |
| `GET`, `POST /api/music/classes` | `prompt.view`, `prompt.edit` | The classes; adds one |
| `GET`, `PATCH`, `DELETE /api/music/classes/{name}` | `prompt.view`, `prompt.edit` | One class with its files; its order of play; deletes it |
| `POST /api/music/classes/{name}/files` | `prompt.edit` | Uploads a file (multipart: `file`, optional `title`) |
| `PUT /api/music/classes/{name}/order` | `prompt.edit` | The order of the files |
| `DELETE /api/music/classes/{name}/files/{id}` | `prompt.edit` | Removes a file |
| `GET /api/music/classes/{name}/files/{id}/audio` | `prompt.view` | Listens to a file |
| `GET /api/music/departments`, `PUT /api/music/departments/{id}` | `prompt.view`, `prompt.edit` | The class of each department |

Audit actions: `media.settings_updated`, `media.override_set`, `media.override_removed`,
`music.class_created`, `music.class_updated`, `music.class_deleted`, `music.file_uploaded`,
`music.file_deleted`, `music.files_ordered`, `music.department_class_set`.

## The command line

`neopbx media settings|set|overrides|device-set|device-reset|trunk-set|trunk-reset|ice-servers`
and `neopbx music list|show|create|sort|delete|upload|order|remove|listen|departments|department-set`
([neopbx media](https://docs.neopbx.org/command-line/reference/media), [neopbx music](https://docs.neopbx.org/command-line/reference/music)).

## The console pages

- **Admin › Settings › Network and certificates › Media**: a group per kind with the codec order (check a codec to use it, move it
  with the arrows), SRTP, TLS, DTMF and NAT, the warnings under each group; the ICE group; the tone
  zone; and the devices and trunks with settings of their own, with a sheet to add, change and
  remove them. Saving needs a step-up.
- **Admin › Incoming calls › Announcements**: the classes with their order of play, files and uses; a sheet
  per class to upload, listen, reorder and remove files and to change the order of play; the default
  class; the class of each department.

## Tests

- `mediaconf/mediaconf_test.go`: the levels, the checks, the warnings, devices and trunks held to
  emergency calls, the restrictions in the directory and the routing.
- `music/music_test.go`: classes, uploads through the converter, the order on disk, the uses, the
  revision, the `pbx.Part`. `queues/queuestore`: a class a queue plays is not deleted.
- `asterisk/astconf`: DTMF, NAT, ICE, optional SRTP, TURN and the ICE host candidates in the sample
  configuration, checked against Asterisk 24; every tone zone.
- `console/media_routes_test.go`, `console/media_texts_test.go`: permissions, step-up, audit, the
  TURN credentials, a text for every warning and reason.
- `calls/music_test.go`: a phone holds a call and the caller hears the uploaded class of the
  phone's department; a device held to emergency calls still reaches the emergency sink.
- `web-ui/e2e/music/music.spec.ts`, `web-ui/e2e/settings/media.spec.ts`: the pages against the
  seeded server.
- The contract suite's groups `media` and `music`.

The seed (`cmd/devseed`, steps `media` and `music`) gives desk phones optional SRTP and TLS, a STUN
server `stun.example.net:3478` and the first desk phone DTMF over SIP INFO; it makes the classes
`fernhill-lobby` (in order, two files) and `fernhill-sales` (shuffled, one file), and Sales plays
`fernhill-sales`.

## What is not there yet

- The queue sheet takes the music class as text; a picker of the classes is not there yet (#447).
- TLS `required` on a trunk holds it to emergency calls but cannot check the provider's
  certificate beyond what Asterisk does.
- Provisioning keeps its own SRTP mode, which can differ from the device's (#448).
