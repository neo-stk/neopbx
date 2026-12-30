# Desk phone provisioning

NeoPBX configures desk phones itself: it writes the files a phone fetches at its start, serves them
to that phone and to nobody else, and makes the phone fetch them again or reboot through a SIP
NOTIFY. This page is for people who work on the server: how it is built, how a phone gets its files,
what protects them, what the store must provide, and how to add a vendor.

| Folder | What it is |
|---|---|
| `neopbx-server/provisioning` | The engine: the profile, the catalog, the drivers, the phone-facing handler and its rules, resync, redirect services, SIP PnP, the phones' listener |
| `neopbx-server/provisioning/dbstore` | The store: the tables `phones` and `phone_fetches`, the device lookup over core calling and the presence part's keys |
| `neopbx-server/provisioning/vendors/<vendor>` | One vendor's data (`vendor.json`), templates (`*.tmpl`) and certificate authority (`ca/`) |
| `neopbx-server/provisioning/testdata/golden` | The reviewed golden files, per model |
| `neopbx-server/console/routes/provisioning` | The phone-facing routes and the admin API |
| `neopbx-server/pbx/notify.go` | NOTIFY through Asterisk's control socket, and the hosts a device is registered from |
| `web-ui/src/routes/(console)/phones`, `web-ui/src/lib/phones` | The console pages: phones, a phone, supported phones, the fetch log, the provisioning settings |

## How it fits together

```
phone ── HTTPS ──> GET /provisioning/<phone id>/<token>/<file>   (its own URL)
                   GET /provisioning/mac/<file>                  (DHCP option 66, SIP PnP)
                        │
                        ▼
               Handler: limits, token, user agent, MAC, device certificate,
                        HTTPS, first-contact rules, fetch log, audit log
                        │
                        ▼
   Store (phone, device) ─> Build ─> Profile ─> Driver + templates ─> the file
```

1. **Profile** (`profile.go`) is what a phone should do, without any vendor's names: its lines (SIP
   user, password, display name, voicemail number, auto answer), the server (host, port, transport,
   SRTP, lowest TLS version, registration time), codecs in order, time zone and time servers,
   language, the country for the tones (the server's country unless an admin picks another; a
   maker whose list lacks the country, as Yealink's, Snom's and Auerswald's lack Luxembourg, leaves
   the phone's own tones, and the phone's page names it among the warnings of its files), the
   phone's admin password, the programmable keys, the remote phone book, firmware, syslog, VLAN and
   LLDP, multicast paging, the phone's own URL and the resync interval. `Profile.Validate` checks every field; every value that reaches a file passes
   through it.
2. **Build** (`Service.Profile` in `service.go`) makes a profile from a phone, its device and the
   settings: the phone's own settings first, then the user's language, then the server's. The
   transport and SRTP are the device's: the transport its endpoint in Asterisk uses, and SRTP as
   the media settings make the endpoint ([media.md](media.md), `mediaconf.DeviceEndpoint`), so the
   phone and its endpoint never disagree (#436). The codecs are the endpoint's too, in its order
   (#2572): a codec the model lacks is left out with a warning, and a model that has none of them
   keeps its own codecs and warns that its calls fail. A device the media settings hold to emergency
   calls does not encrypt, and its phone gets SRTP off. A device set to TLS while the server does
   not offer SIP over TLS runs on UDP, and so does its phone's file (#2573, [media.md](media.md)).
   The provisioning setting **Transport** is only the transport of the device made for a new phone
   (a DECT handset's new device takes its base's). Each phone keeps what its last fetched file was
   written for (`served_endpoint`); at the server's start and when SIP over TLS comes on or goes off,
   a phone whose devices' endpoints differ from that is told to fetch its files (the check-sync
   NOTIFY, `phone.resynced` with `endpoint_changed`). A phone that is not registered then is not
   told and takes the change at its own next fetch. The
   keys are the device's keys (the presence part's `device_keys`, which the device's own person may
   change) when it has any, else the phone's own; `FitKeys` leaves out keys past the model's
   capacity and turns a key the profile cannot write (a line the phone does not have, DTMF letters)
   into an empty key. A queue login key becomes a BLF key on `*64<queue>*<own number>`
   on every model with BLF keys. A status key becomes a speed dial key on the
   [dial code](forwarding.md#dial-codes) of its status; the one for do not disturb dials
   `status.dnd_toggle`, so a second press ends it. A status whose code is off gives an empty key. The phone's
   own do not disturb button dials `status.dnd` when it is turned on and `status.available` when it is
   turned off (#2624, [below](#the-do-not-disturb-button)). A phone's own BLF or intercom key names an extension the person
   who saves it sees, in the phone's company; any other number is refused with `key_target_hidden`,
   the same answer for a number that is no extension (#2557). A key answered without its number
   comes back empty and keeps it. The audit entry `phone.updated` names the changed key positions,
   not their targets. When the phone gets another device, or its extension or a key's target moves
   to another department, the keys to an extension of another company go empty in their place, as
   device keys do; `positions_emptied` of `phone.updated` names them, and the phone is told to fetch
   its files again (#2576). In one company nothing is emptied.
3. **Catalog** (`catalog.go`) reads `vendors/*/vendor.json`: the vendor's documents, its maps from
   generic values to its own (languages, tones, time zones, codecs), its redirect service, its
   certificate authority, and its models with their capabilities: lines, keys on the phone,
   expansion modules and their keys, codecs, TLS versions, SRTP, and the values a template needs
   (the common file's name).
4. A **driver** (`driver.go`, `yealink.go`, `snom.go`) knows the file names a model fetches, the
   form of the URL to give a phone, the file names of the MAC path, the vendor's User-Agent header,
   and makes the data its templates read. The templates are `text/template` files next to the
   vendor's data. What the profile holds but the model or the driver cannot carry is left out of
   the file and named in the preview's warnings.

The engine renders the same profile the same way every time: no timestamps, keys and accounts in
order. A phone's keys are written in full: a key the profile leaves out is a line key while there
are lines, and empty after that, so a key removed in NeoPBX is removed on the phone too.

## The vendors

| | Yealink | Snom |
|---|---|---|
| Models | [yealink.md](provisioning/yealink.md) | [snom.md](provisioning/snom.md) |
| Files | `y0000000000XX.cfg` (XX from the hardware, per model), then `<mac>.cfg` | `snom-<MAC>.xml` (the URL ends in `snom-{mac}.xml`) |
| Format | `parameter = value` lines, `#!version:1.0.0.1` first | XML: `<settings>` with `<phone-settings>` and `<functionKeys>`; the M300, M400, M700 and M900 DECT bases `<settings>` with `<global>`, `<server>` and `<extension>`; the C620 and C520 conference phones `<module>.<setting> = <value>` lines |
| MAC path names | `<mac>.cfg` (moves the phone), `y0000000000XX.cfg` (empty) | `snom<type>-<MAC>.htm` and `snom-<MAC>.xml` (move the phone), `snom<type>.htm` (empty); `snomM900-<MAC>.htm` and `snomM900.htm` for a base; `snomC620-<MAC>.htm` or `C620_<MAC>.cfg`, and `snomC620.htm` or `C620.cfg`, for the C620; `C520-WiMi_<MAC>.cfg` and `C520-WiMi.cfg` for the C520 |
| Moving a phone to its own URL | `static.auto_provision.server.url` and a one-time `reboot_force`; `pnp_enable` and `dhcp_option.enable` 0, as the phone would ask PnP and DHCP first at every start. The own common file (a multi-cell manager's `<mac>.cfg`) says the same | a `<setting-files>` list naming its own file, which sets `setting_server` |
| User-Agent | `Yealink SIP-T54W 96.86.0.100`, MAC added with `user_agent_mac.enable` | `Mozilla/4.0 (compatible; snomD385-SIP 10.1... <MAC> ...)`; a base `Mozilla/69.0 (compatible; Snom M900 4.50.0005 <MAC>)` |
| Resync, reboot | NOTIFY `check-sync;reboot=false`, `check-sync;reboot=true` (with `sip.notify_reboot_enable = 0`) | the same events |
| Device certificate | per phone, from Yealink's CA: not checked ([below](#device-certificates)) | per phone with its MAC, from Snom's CA: checked (`vendors/snom/ca/SOURCE.md`) |
| Redirect service | RPS through the Management Cloud Service API: built | SRAPS: API reference only inside the portal, not built |
| SIP PnP | yes | yes |

The sources, with versions, are in each `vendor.json` and in the comments of the templates, next to
every parameter that is not obvious:

- Yealink: Administrator's Guide for SIP-T2, T3, T4, T5, CP92X and CP935W IP Phones, version 86.60
  (November 2022, the current guide of the V86 firmware line); Administrator Guide V83.10 for the
  firmware 83 line and the T54S and T52S; Auto Provisioning Guides 1.3 and V83.13 for the common
  file names; Release Notes of Version 81 for TLS 1.2; API for Yealink Management Cloud Service,
  guide version 38.10.0.2. For the W70B: the Number Assignment page of Yealink's W73P (W70B+W73H)
  documentation on support.yealink.com, and the Administrator's Guide for DECT IP Phones V85.30,
  which is not on Yealink's site; the copy cited is a third party's, so the W70B's accounts and their
  parameters, `handset.X.name` and the common file `y000000000146.cfg` are unconfirmed against
  Yealink until the guide turns up there (#1316).
  For the multi-cell managers: the Administrator's Guide for W80 DECT IP Multi-Cell System V83.80 and
  V85.10, two copies outside Yealink's site, and Yealink Support's pages Account Registration (W90DM)
  and System Setup (W75DM, W80DM, W90DM), which confirm the IPUI, account and template parameters and
  how a file removes a handset. The W75DM's and
  W90DM's User-Agent is unconfirmed: the guide shows `Yealink W80B` for the W80DM, so each manager is
  known by its own name and its base station's (`user_agent_also`).
- Snom: the Service Hub pages for Auto Provisioning, the configuration file tags, every setting
  used, the function key index ranges and types, the codecs of firmware 10.1.226.13, the deskphone
  comparison list, TLS Support and SIP Plug & Play. For the DECT bases: the Provisioning Guide M900,
  M700, M300 v1.06 (firmware 4.50 and higher), the Service Hub page DECT M-Series Provisioning and
  the datasheets; the M400 datasheet says it shares the M900's architecture, and its manual points to
  the same guide. For the C620: its Administrator and Provisioning Manual (Rev. 3 12/24). For the C520: the C520 WiMi
  Administrator and Provisioning Manual (Rev. 2 6/17, software 1.1.6 and newer) and its datasheet.

The C620 is a wireless conference phone with three SIP accounts. Its manual gives two pairs of names
for the MAC path, `snomC620.htm` and `snomC620-<MAC>.htm` (provisioning.server_address) and
`C620.cfg` and `C620_<MAC>.cfg` (The Provisioning Process); NeoPBX answers both. The MAC file
sets `provisioning.server_address` to the phone's own file with the MAC address written in, because
the C620 fetches exactly the file its URL names. That file is `snom-<MAC>.xml` like every Snom
phone's, in the C620's own text format. Unused accounts are switched off with their password set to
`%NULL`, which clears it. A value with spaces at either end, or `%NULL` itself, is refused, because
the line cannot carry it as written.

Both ask SIP PnP and DHCP for a server before they ask `provisioning.server_address`, so the MAC file
and the own file switch the two off (`provisioning.pnp_enable`, `provisioning.dhcp_option_enable`).

The C520 WiMi takes the same file with the same settings and three accounts. Its manual names
`<model>.cfg` and `<model>_<MAC>.cfg` for a URL without a file name, with `C520-WiMi` as the model,
and no MAC macro. So the URL NeoPBX gives a C520, for setting it up by hand, names its own file with
the MAC address written in (`.../snom-<MAC>.xml`), and the MAC path answers `C520-WiMi.cfg` (empty)
and `C520-WiMi_<MAC>.cfg`, which moves it to that file. The C520 has five codec slots, a web
interface in English, French and Spanish only (another language stays as the phone has it, with a
warning) and takes an IPv4 syslog address.

The PA1+ announcement system runs the desk phones' firmware as phone type `PA1P` (10.1.226.13
Release), so it gets the desk phones' XML file and the MAC path answers `snomPA1P.htm` and
`snomPA1P-<MAC>.htm`. NeoPBX gives it one account, the extension a page or an announcement calls.
It has no function keys; key 1 is its small button,
written as `pa1_nr_to_dial`, the one number the button dials. A speed dial to an extension or ring
group goes in, a button left out or emptied keeps the number set on the unit, and any other key kind
is refused. The old PA1 (firmware 8, end of life) is not in the catalog.

The SP800 desk phone terminal (no display or keypad) runs the same firmware as phone type `SP800`
and gets the same file with its eight accounts and no keys. Its firmware ships as `.swu` like the
D8xx's, so it takes the D8xx line with `webserver_admin_name` and `webserver_admin_password`.

### Older Yealink phones

The T4G (T48G, T46G, T42G, T41P), T4S, T40, T2 (T29G, T27G, T23P/G, T21P E2, T19P E2) and T5S (T54S,
T52S) phones take the same files as the current models. What differs comes from the guides and is in
the model's data, its firmware line (`firmware`: `vendors/yealink/firmware/<line>.json` lists the
parameter names the guides document for it, every number written as X) and the driver's setting
set of that line (`yealinkSettingSets`):

| Firmware line | Models | Language parameter | Languages left out | Codecs |
|---|---|---|---|---|
| 83 | T48G, T46G, T42G, T41P, T29G | `static.lang.gui`, `static.lang.wui` (V83.10) | Arabic, Czech | no Opus |
| 84 | T40P, T40G, T23P, T23G, T21P E2, T19P E2 | `lang.gui`, `lang.wui` | Arabic, Czech | Opus, no G.723 |
| 86 | the T4S, T5S, T27G, T3, the CP920, CP925 and CP935W conference phones and the current models | `lang.gui`, `lang.wui` | none | all |
| 86 on Android (`86-android`) | T58A, T58W, CP965 | `lang.gui`, `lang.wui` | none | all |
| 83 on Android (`83-android`) | T56A, T58V | `lang.gui`, `lang.wui` | Arabic, Czech | Opus, one iLBC setting |
| 86 without Opus (`86-noopus`) | T44U, T44W, T34W | `lang.gui`, `lang.wui` | none | no Opus (their datasheets) |
| 85 (DECT, `85-dect`) | W70B, W73P, W76P, W79P | `lang.wui` only | Arabic, Czech, Chinese | Opus, one iLBC setting, no G.723 |
| 83 and 85 (DECT multi-cell, `multicell`) | W75DM, W80DM, W90DM | `lang.wui` only | Arabic, Czech, Chinese | as `85-dect`; the W75DM without Opus (its datasheet) |

The Android phones follow their own guides: V86.11 for the T58A, T58W and CP965, V83.25 for the T56A
and T58V. The T58A and T58V name themselves T58 and share their common file, so only the model an
admin picks tells them apart. The CP965's datasheet leaves Opus out and its guide lists it; NeoPBX
follows the guide.

`TestFilesUseOnlyTheirFirmwaresSettings` checks every Yealink file against its line's list.
`TestYealinkFilesUseOnlyTheModelsSettings` also holds its own copy of the guides' tables (accounts, line
keys, module keys, codecs, the language parameter) and fails when a file of any Yealink model
writes a parameter that model's firmware does not list. The T19P E2, T30P and T30 have no line keys,
the T42G, T41P, T40P/G, T42S, T41S and the T2 models other than the T29G and T27G take no expansion
module, and the T29G and T27G use module keys 1 to 20 (the guide skips key 21).

The phones' listener speaks TLS 1.2 and 1.3 with ECDHE cipher suites only (`certs.ServerTLSConfig`).
TLS 1.2 came with firmware x.81.0.70 (Release Notes of Version 81). The T29G, T46G and T48G before
x.83.0.136 and the T41P and T42G before x.83.0.145 offer only DHE suites, which Go does not speak
(3CX's page on these releases): they reach NeoPBX only with that firmware. The model's
`min_firmware` names it; a phone whose newest request names older firmware (over plain HTTP the
request still arrives and is refused) gets `firmware_needed` in its answer, and its page says in one
sentence which version to install. A phone that only tries HTTPS on such firmware fails in the TLS
handshake and leaves a `tls_refused` line with its address (see the fetch log below). The T27P got no such firmware and is not in the
catalog: set it up by hand.

`go test -tags calls ./provisioning/` runs a fake T46G on 28.83.0.136 through the listener as the
server sets it up (TLS 1.2 at most, an ECDSA certificate): it fetches, registers and calls. The same
phone with only the older suites gets no handshake.

### Fanvil and Grandstream

| | Fanvil | Grandstream |
|---|---|---|
| Models | [fanvil.md](provisioning/fanvil.md) | [grandstream.md](provisioning/grandstream.md) |
| Files | `<mac>.cfg` in Fanvil's sectioned text format | `cfg<mac>.xml` with `<gs_provision>` and the MAC. The desk phones use named settings in config version 2. The DECT bases, ATAs and doors use P-values in config version 1 |
| Model and binary probes | The phone can request a common file before its MAC file. A missing common file returns 404. Set the static file name to `$mac.cfg` to select the per-device file directly | Several releases start with binary `cfg<mac>`, then XML by MAC. Some release guides put the MAC XML first. The model and global fallbacks are `cfg<model>.xml` and `cfg.xml` where applicable. These probes receive 404 |
| MAC path | Enter the phone's own HTTPS folder and `$mac.cfg` in its web UI | `cfg<mac>.xml` switches the device to its own HTTPS folder. The bootstrap includes no SIP or web password |
| HTTP and HTTPS | Static provisioning supports both. NeoPBX sends the device file over HTTPS | The devices support both. NeoPBX sends the bootstrap and device file over HTTPS |
| User-Agent | The parser accepts a model and software version, with optional Fanvil prefix and MAC. Name variants such as X3U Pro, V62 Pro and X5U-R are read without spaces and hyphens (X3UPRO, V62PRO, X5UR) | The parser accepts a model and software version, with optional Grandstream prefix and MAC |
| Resync and reboot | Use Autoprovision Now or reboot on the phone | The engine sends `check-sync;reboot=false` or `check-sync;reboot=true`. Whether the phone accepts the NOTIFY also depends on its authentication settings |
| Device certificate | No CA is shipped | No CA is shipped |
| Redirect service | FDPS requires partner API documentation | GAPS is offered through certified partners. The public GDMS API guide covers device enrollment, which has different inputs and behavior |
| SIP PnP | The phone supports SIP PnP. Set up static provisioning for NeoPBX | GRP and GDS manuals describe multicast provisioning. NeoPBX's PnP exchange still needs a phone test |

The Fanvil door stations and intercoms (i61, i62, i63 and i64 from the i6X User Manual and their
data sheets, the i10, i10S and i12 families and the i16S from theirs) get the same file as the desk
phones: their two accounts register with NeoPBX. Their call button is a DSS key, and like every
Fanvil key it is set on the device, as are door opening, SRTP and the rest (#380, #1197). The i61
and i62 sheets name no SRTP, so the catalog lists none for them.

See each vendor's `vendor.json` for the document links and revisions. Use the vendor's exact hardware
revision when comparing published capabilities. The count of Grandstream SIP accounts is separate
from the number of fixed keys, virtual keys and module keys. DP750 and DP752 take 10 SIP accounts
and five DECT handsets, the DP755 20 accounts and ten handsets. Pair the handsets on the base;
NeoPBX gives each paired handset its account.

#### Fanvil configuration

The batch configuration guide V1.1, section 2, shows the text header version `2.0002`, the
`SIP CONFIG MODULE` and `SIP Line List` layout. It shows the exact spelling of `Phone Number`,
`Display Name`, `Register Addr`, `Register Port`, `Register User`, `Register Pswd`, `Enable Reg`
and `Enable Rport` with the SIP line number in each field. NeoPBX writes the SIP login as both the
phone number and authentication name, and disables unused accounts. The line endings are CRLF,
as in the batch tool's sample.

The X303/X303P/X303G manual (2024-10-24), V64/V65 manual (2024-07-16), XU V2 manual
(2022-06-10), i6X manual V1.0 and H3W/H5W manual (2024-07-16) describe the same static
provisioning options. The phone can fetch CFG, TXT or XML and can hold separate decryption keys
for the common and device files. These keys must already be on the handset. The engine writes
text and relies on HTTPS. Factory trust roots, a client certificate naming a device MAC, and a
public CA download could not be confirmed for these models.

Set the SIP transport, lowest TLS version, certificate checks and SRTP on the phone before its
first fetch. The account fields in the public batch guide do not identify their file parameters.
The device also needs its own configuration for codec order, time and time servers, language and
tones, web credentials, DSS keys, phonebook, syslog, VLAN, LLDP, intercom auto answer and
multicast paging. The manuals describe these in the corresponding web UI sections. The preview
lists settings that require manual setup. Fanvil's device file contains the SIP password and
must travel over HTTPS.

Fanvil's DHCP Option 66 guide V1.1 shows a separate text file with version `2.0003`,
`AUTOUPDATE CONFIG MODULE` and `Auto Image Url`. The current release pages list model-specific
`.z` images, including separate XU V1 and V2 hardware images. NeoPBX leaves the firmware
guidance file to the operator until the device's firmware and hardware selection rules are
confirmed.

#### Grandstream configuration

The SIP Device Provisioning Guide (2026-03-12) describes both XML formats and the fallback
to a model or global file. XML is readable and supported by the vendor's current configurations.
The legacy binary format needs a separate encoder and is unnecessary for these devices. The
guide describes AES-256-CBC with OpenSSL-compatible derivation and a preinstalled password
(`P1359`). The engine uses ordinary XML over HTTPS. Client-side authentication is described in the
guide, but it does not link a CA for factory device certificates or specify a MAC identity the
engine can check.

The 2026-12-02 configuration archive is the parameter reference. The desk templates are
GRP26xx and GRP26xx Pro 1.0.15.23, GRP260x 1.0.7.71, and GXP21xx 1.0.11.106. For legacy GRP261x
hardware the archive also has 1.0.13.127. The named settings in the driver use the following
groups.

| Template section | Fields used |
|---|---|
| Account General, SIP and Codec Settings | `account.N.enable`, `name`, `sip.server.1.address`, `sip.userid`, `sip.subscriber.userid`, `sip.subscriber.password`, `sip.subscriber.name`, `sip.voicemail.number`, `sip.transport`, `sip.registerExpiration`, `sip.validate.domainCertificates`, `sip.validate.certificationChain`, `audio.srtpMode`, `codec.choice.N` |
| Account Call Settings and Intercom | `account.N.call.autoAnswer` is for lines set to answer all calls. The GRP26xx administration guide names Call-Info and Alert-Info, with `alert-autoanswer` as the default Alert-Info token. The driver switches answering by header off ([ring-groups.md](ring-groups.md#auto-answer-headers-per-vendor)) |
| System Settings | `security.minimum.TLS.version`, `users.admin.password`, `language.gui`, `dateTime.ntp.server.N`, `dateTime.ntp.updateInterval`, `dateTime.timezone`, the DHCP overrides for NTP and time zone |
| Programmable keys | `pks.vpk.N` for virtual keys, `pks.mpk.N` for separate physical keys and `pks.ext.N` for GBX20 or GXP2200EXT keys. Each record has `keyMode`, `account`, `description` and `value`. Line mode is available on fixed virtual keys. The GBX20 Quick Installation Guide gives 40 positions per module and four modules |
| Network, phonebook and diagnostics | `network.lldp.enable`, `network.port.eth.1.vlan.*`, `phonebook.download.*`, `maintain.syslog.*` and `multicast.listening.N.*`. The GRP guides document the optional syslog port. SSL/TLS and UDP are the supported syslog transports |
| Upgrade and provisioning | `provisioning.config.protocol` and `serverPath`, the common DHCP override, certificate hostname and trust checks, the config file processing switch, and `provisioning.auto.mode` and `minute`. SIP registration and these check intervals are in minutes |

Each family's firmware line (`vendors/grandstream/firmware`) is that family's template from the
archive: the XML alias names, with the account and key numbers written as `N` because the templates
list account 1 and key 1 as the pattern for every index, or the P-values, also those the templates
leave commented out as optional (the DP75x admin password `P2`).

The GXP16xx (1.0.9.1) and GXP17xx (1.0.1.133) desk phones use P-values too. Their accounts 1 to 3
are the door station's numbers with the voicemail number (`P33`, `P426`, `P526`); account 4 of the
GXP1780/1782 is the 600 block. Their keys:

| Keys | Mode, account, description, value | Modes |
|---|---|---|
| GXP16xx line keys, GXP17xx VPKs 1 to 6 | `P1363`, `P1364`, `P1465`, `P1466`, two further per key | 0 line, 10 speed dial, 11 BLF, 15 DTMF, 16 voicemail, 19 park, 20 intercom, -1 none (GXP17xx) |
| GXP17xx VPKs 7 to 32 | `P23800` to `P23803`, four further per key | fixed keys 7 and 8 of the GXP1780/1782 as above; dynamic keys 0 speed dial, 1 BLF, 5 DTMF, 6 voicemail, 9 park, 10 intercom, -1 none |
| GXP1628/1630 MPKs 1 to 8 | `P323` to `P329` for the modes, `P301` to `P321` for the rest, MPK 8 at `P353` to `P356` | as dynamic keys, without none |

A GXP16xx line key or MPK has no "none": an empty line key stays a line key, an empty MPK a speed
dial with nothing to dial. These phones speak TLS up to 1.2 (`P22293` takes 10, 11 or 12), have
seven vocoder choices on the GXP16xx and eight on the GXP17xx (Opus is 125), and check for their
files every `P193` minutes with `P194` = 1. The GXP17xx template has no `P22030`.

The GAC2570 conference phone (1.0.3.38, two accounts) takes the same alias file with Android names:
`account.N.sip.subscriber.userId`, `security.tls.minversion` (up to TLS 1.2), TLS as `TlsOrTcp`,
optional SRTP as `EnabledButNotForced` (it has no Optional), one time server, no NTP interval, the
VLAN by tag alone, and `provisioning.validateCertificationChain.enable` in place of the two
certificate checks. Its time zone list has no Europe/Berlin, Paris, Prague, Rome, Vienna or Warsaw;
those zones get Europe/Amsterdam, which keeps the same offset and EU summer time, and a zone the
list lacks entirely (UTC) is left to the phone with a warning. NeoPBX sets no keys on it. The older
GAC2500 (1.0.3.51) is not in: its template uses the numbered layout but swaps the firmware and
config transports (`P212`, `P6767`) and gives no P-value for the time zone (#1248).

The GHP61x(W)/GHP62x(W) hotel phones (1.0.1.101), the WP816/WP826/WP836 (1.0.3.44) and the
WP810/WP822/WP825 (1.0.11.86) Wi-Fi phones use the same XML aliases as the desk phones, less what
their templates lack: the GHP6xx have no language, phone book or programmable keys, the Wi-Fi phones
no LLDP, Ethernet VLAN or programmable keys (`grandstreamLacks`); the preview names what it left
out. The WP810/822/825 write SRTP off as `No`, take seven vocoder choices and their own language
codes (Czech is `cs`, no Swedish). The GHP6xx and WP8x6 speak TLS up to 1.2.

Five more families differ from the desk phones in names and values (`grandstreamDialects`, each from
its own alias template; `TestGrandstreamPhonesWriteTheirTemplatesValues` holds the values):

| Family | Template | What differs |
|---|---|---|
| GHP630(W), GHP631(W) | 1.0.1.52 | every name in lower case; six soft keys (`pks.vpk.1` to `6`) as speed dial, DTMF or voicemail |
| WP820 | 1.0.7.90 | `sip.subscriber.userId`, `TlsOrTcp`, `security.tls.minversion` as `TLS1.2`, languages as `de_DE`, codecs as `G_722`, one time server, no LLDP, VLAN or keys |
| WP856 | 1.0.3.16 | no codec settings, `EnabledButNotForced` for optional SRTP, its automatic time zone switched off, no LLDP, VLAN or keys. Its template says of Validate Server Certificates "alias not working yet": turn it on at the phone |
| GXV3450, GXV3470, GXV3480 | 1.0.5.47 | the Android names of the WP820, LLDP and a VLAN by tag, up to TLS 1.3 |
| GXV3350, GXV3370, GXV3380 | 1.0.3.57 | the same up to TLS 1.2, `EnabledButNotForced` for optional SRTP, phone book refresh from two hours on |

Programmable keys and firmware images of the WP820, WP856 and the GXV phones stay on the phone, and
so does the firmware of the GHP63x: no document read names its image file.

The numbered mappings use DP75x 1.0.21.33, DP755 1.0.3.27, HT80x V2 and HT81x V2 1.0.15.3 and
GDS372x 1.0.3.9. The DP755 gives every account its own SIP settings block, like the GXP desk phones;
its twenty account tables are read off the template by setting name, because the numbers follow no
pattern past account 2. Its VLAN is `P22174`, `P51` and `P87`, and `P194` = 1 checks every `P193`
minutes.
The account tables in the driver name the source sections. In particular, `P271`, `P47`, `P35`,
`P36`, `P34`, `P130`, `P32` and `P183` are the first profile's enable, server, login,
authentication ID, password, transport, registration period and SRTP fields where applicable.
DP75x and HT81x V2 share a SIP server profile and use `P4060`, `P4090`, `P4120`, `P4150`,
`P4180` and `P4595` as the first entry in their respective account or port arrays. See
`grandstream_numbered.go` for the separate HT80x V2 and GDS tables. System values include
`P22293` for the TLS minimum, `P2` for the admin password, `P212` and `P237` for the config
transport and folder, `P145` for its DHCP override, and `P22030` and `P8463` for certificate
checks. GDS372x uses the opposite polarity for `P8463`. Both XML formats escape values before
writing them. Unused accounts are disabled and their password fields are cleared.

The GDS3710 and GDS3712 video door stations (1.0.13.15) and the GDS3702 and GDS3705 audio ones
(1.0.3.18) share one layout, the GDS37xx family: four accounts with the GDS372x numbers plus a
fourth in the 600 block, four vocoder choices each, and none of the settings their templates lack
(`P31` registration, the account label, `P2367` certificate chain, `P22030` hostname check,
`P238`). Auto answer is one switch for the station, `P14580` Disable Auto Answer, set from line 1.
The bell calls what key 1 dials: a speed dial to an extension or ring group goes into `P10462`
Number Called When Doorbell Pressed, with `P14856` Call Mode on SIP number where the model has a
keypad (not the GDS3712). A station whose key 1 is not set keeps the number set on it by hand, an
emptied key 1 empties it, and any other key kind or a number with more than digits is refused.
Their time zones are numbered fixed offsets and stay on the station; `P5006` turns NTP on with the
server, `P10006` sets its interval (60 to 1440 minutes) and `P194` = 1 checks every `P193` minutes.
Opening the door from a call (#1197) and the camera picture (#1198) are not provisioned.

Grandstream firmware uses a server folder and a model-specific basename. The cited firmware
release notes give examples including `grp2600fw.bin`, `grp26xxafw.bin`, `grp26xxbfw.bin`,
`grp26xx_profw.bin`, `ht80xv2fw.bin`, `ht81xv2fw.bin`, `gds372xfw.bin`, `gds37xx_fw.bin` (GDS3710,
GDS3712), `gds3702fw.bin` and `gds3705fw.bin`. The engine omits the
firmware settings once the recorded firmware equals the configured target version. A model
shared by multiple hardware generations can require a transition image. Follow the release
notes for that hardware before switching the firmware server. The renderer does not select an
upgrade path from firmware versions alone.

The GDMS API Guide (2024-03-15) and its public Postman collection show token requests to
`POST /oapi/oauth/token`, organization and site lookup under `/oapi/v1.0.0`, device enrollment
through `POST /oapi/v1.0.0/device/add` and tasks through `POST /oapi/v1.0.0/task/add`.
Enrollment requires a serial number, site and organization. The public examples do not describe
binding a MAC to an arbitrary third-party provisioning URL and removing that binding. Those
are the operations the engine's redirect interface needs. The Fanvil FDPS partner portal and
Grandstream partner redirection require the corresponding contract before a client can be built.

#### Open device checks

- Fanvil. Exact HTTP User-Agent syntax, common `f0<model>hw<version>.cfg` names and ordering for
  each hardware revision, the XML field layout, the remote provisioning URL field and the
  resync and reboot NOTIFY events need a parameter reference or device capture. The manuals
  describe the basic fields and the operation of the web UI. The per-MAC account file is the
  implemented format. The catalog does not include model or revision variants without
  corresponding vendor data.
- Grandstream. Confirm each HTTP User-Agent and the first-contact switch to the assigned folder
  on a real phone. Firmware branches differ in the order of the binary and XML probes. Verify
  codec list replacement, SIP NOTIFY authentication, paging and module key behavior on the
  intended firmware before rolling out across models. Country tones use individual tone settings,
  and device user passwords have no separate profile field. DECT handset files, GDS door
  controls other than the code that opens the door ([doors.md](doors.md)) and per-family fields omitted by the
  preview stay on the device.
- Grandstream model coverage. GXP17xx appears in the historical firmware section. DP755 uses a
  separate account layout and its 1.0.3.27 template specifies a 32-character password limit.
  NeoPBX issues 40-character SIP passwords. GRP260x Lite, HT V1, HT813, HT841/881 and earlier GDS
  releases need their own mapping review. Suffixes tied to hardware revisions must match the phone.
- Redirect, device CA and encryption. Confirm a partner API for FDPS or GAPS/GDMS URL binding,
  factory certificate roots and MAC identity, plus how to install an encryption password before
  using encrypted files.

### Panasonic

The KX-HDV130, KX-HDV230, KX-HDV330, KX-HDV340 and KX-HDV430 take one file per phone,
`Config<mac>.cfg`, in the format of the KX-HDV Administrator Guide (Document Version 2019-02): lines
end in CR LF, the first is `# Panasonic SIP Phone Standard Format File # DO NOT CHANGE THIS LINE!`,
every setting is `NAME="value"`, and an empty line ends the file. `_n` is the line, so
`SIP_PASS_1` is line 1's password. NeoPBX writes:

| Settings | What |
|---|---|
| Lines (2 to 16 by model) | `PHONE_NUMBER_n` and `SIP_AUTHID_n` (the device's SIP login), `SIP_PASS_n`, `DISPLAY_NAME_n`, `SIP_RGSTR_ADDR_n` and `PORT`, `SIP_PRXY_ADDR_n` and `PORT`, `SIP_SVCDOMAIN_n`, `REG_EXPIRE_TIME_n`, `SIP_TRANSPORT_n` (0 UDP, 1 TCP, 2 TLS), `SIP_TLS_MODE_n` 1 (SIP-TLS), `SRTP_CONNECT_MODE_n` (0 SRTP only, 3 SRTP with RTP when the answer has no `a=crypto`, 1 RTP outgoing: the guide has no mode without SRTP for incoming calls), `SIGNALING_AUTO_ANS_ENABLE_n` and `SIP_DETECT_SSAF_n` Y (pages and intercom, [ring-groups.md](ring-groups.md#auto-answer-headers-per-vendor)), `VM_NUMBER_n`, `CODEC_ENABLEx_n` and `CODEC_PRIORITYx_n` (x: 0 G.722, 1 G.711 A-law, 3 G.729A, 4 G.711 µ-law); an unused line has an empty number and password |
| Keys | `FLEX_BUTTON_FACILITY_ACTx`, `ARGx` and `LABELx` (2 keys on the KX-HDV130, 24 on the others): `X_PANASONIC_IPTEL_LINE` (line), `_BLF` and `_ONETOUCH` (number and line), `_CALLPARK`; `DSS_BUTTON_*` for the KX-HDV20 consoles, 40 keys each, console 1 keys 1 to 40 |
| Device | `ADMIN_PASS`, `NTP_ADDR` (one server), `LOCAL_TIME_ZONE_POSIX` (a POSIX rule per zone, so summer time follows the zone), `DEFAULT_LANGUAGE`, `VLAN_ENABLE`, `VLAN_ID_IP_PHONE` and `VLAN_PRI_IP_PHONE` or `LLDP_ENABLE`, `SYSLOG_ADDR` and `SYSLOG_PORT`, `CFG_CYCLIC` and `CFG_CYCLIC_INTVL` |
| Provisioning | `CFG_STANDARD_FILE_PATH` the phone's own URL, `OPTION66_ENABLE`, `OPTION159_PROV_ENABLE`, `OPTION160_PROV_ENABLE`, `DHCPV6_OPTION17_PROV_ENABLE` and `SIPPNP_PROV_ENABLE` off, so no other source takes the phone elsewhere, and `CFG_RESYNC_FROM_SIP` `check-sync` |

| | Panasonic |
|---|---|
| Models | [panasonic.md](provisioning/panasonic.md) |
| Files | `Config<mac>.cfg`; the phone's URL ends in `Config{mac}.cfg`, `{mac}` is a macro the phone replaces with its MAC in lower case |
| MAC path | DHCP option 66 the MAC path and option 67 `{MODEL}.cfg`: the pre-provisioning file names the phone's own URL as `CFG_STANDARD_FILE_PATH`, over HTTPS only. The name carries the model, the User-Agent the MAC address |
| By hand | the phone's own URL as Standard File URL (web: Maintenance, Provisioning Maintenance) |
| User-Agent | `Panasonic_{MODEL}/{fwver} ({mac})`, the default of `HTTP_USER_AGENT` |
| Resync | NOTIFY `check-sync`, set as `CFG_RESYNC_FROM_SIP`; no reboot event |
| Device certificate | not checked ([below](#device-certificates)) |
| Left on the phone | tones, phone book, multicast paging, firmware, auto answer of every call, DTMF, intercom and voicemail keys (no key type) |

Not confirmed: the TLS versions (the guide and the release notes name none; the catalog lists 1.2);
that the phone moves to the Standard File URL at first contact.

### What is not confirmed

These follow the vendors' documents as far as they go; a real phone has to confirm them (the
owner's acceptance run):

- Yealink: the exact place of the MAC address in the provisioning User-Agent (the guide only says it
  is added); the parser takes it from anywhere in the header. That `reboot_force` after the
  bootstrap file makes the phone fetch from its new URL after the reboot. That a duplicated
  parameter takes the last value (NeoPBX writes each parameter once, so only the user password is
  left out). The phone's default trust list holds ISRG Root X1, so Let's Encrypt certificates work.
- The authority of the server's certificate, on every maker: that the phone loads it the way its
  document says and checks the server with it at the next fetch and at the registration; for the
  phones that load it from an address, that they do so before the check goes on, and that loading the
  same file again at each provisioning does not fill the phone's list (Yealink holds ten). That a phone
  whose file holds two certificates reads both.
- Answering by header: that a Yealink, Snom and Mitel phone answers a page and an intercom call, rings
  for every other call, and still takes calls with the setting that lets in the server alone
  (`sip.trust_ctrl`, `filter_registrar`, `sip whitelist`).
- Yealink: that `%NULL%` clears a value on every firmware. A Yealink phone keeps what a file leaves out or
  blank (`overwrite_mode` works in a boot file only, and NeoPBX serves none), so the files clear paging
  groups, the voicemail number, a removed phone book and the login of a handset that is gone by that
  name. The Auto Provisioning Guide V73.40 says so, V86.60 shows it for one parameter, the guides in
  between do not mention it.
- Older Yealink phones (nobody here has one; the list a person with a T46G checks is in the pull
  request that added them): that firmware 83 takes `static.lang.gui` (V83.10) and the 84 line
  `lang.gui`; that 28.83.0.136 completes TLS 1.2 with an ECDSA certificate and AES-GCM (the guide
  lists only older suites and "ECDHE"); that the T46G's trust list holds ISRG Root X1 or the
  company CA uploaded to it; that `reboot_force` and `user_agent_mac` behave on these firmware lines
  as on 86.
- Yealink device certificates: the guide says each phone has a unique certificate from the Yealink
  CA. The one authority Yealink offers for download seems not to cover the newer models
  ([Device certificates](#device-certificates)), so `client_ca` is empty and Yealink phones are never
  checked by certificate.
- Snom: the expanded User-Agent (`$(firmware_version)` is assumed to start with the phone type).
  That `{mac}` in `setting_server` needs no escaping (the setting's default value shows `\{mac\}`).
  How the MAC appears in the device certificate (the page says "in the CN"); separators are ignored.
  That SRTP "optional" works as `user_srtp on` with `user_savp off` against Asterisk. The function
  key values `icom`, `orbit` and `dtmf` with an argument (the type list names the types, the
  examples only show `speed` and `blf`). Multicast paging: no setting was
  found in the documents, so the driver leaves it out with a warning. Syslog over TCP or TLS is
  not documented.
- Snom D335 and D862: no index page names the D335's keys, and the two pages that name the D862's
  disagree (0 to 31 and 0 to 35). Both get the 32 keys every page and the comparison list agree on
  (eight on four pages) and no expansion modules until a phone shows where module keys start. The
  same holds for the D810W, D812, D815W, D815WB, D892M and D895M: their keys come from the
  comparison list and no page names their module keys. SHA-1 device certificates (older D3xx and D7xx) cannot be
  checked (Go refuses SHA-1 chains); Snom upgrades them to SHA-2 through SRAPS.
- Yealink RPS: the signing is tested against the guide's printed examples; the answers of a real
  account (the error codes for a MAC that another account holds) are not.
- Snom M300, M400, M700, M900: no document names the M400's User-Agent; it is taken to follow the
  guide's "Snom M900 4.50.0005" form. The guide names no timer to fetch the settings again, no LLDP
  setting and no way to require SRTP (`user_srtp` and `srv_srtp_auth` go on together for optional
  and required alike, with a warning). That an empty setting (`<user_pass idx="3"/>`) clears the
  stored value, as the Service Hub's example for removing an account does. That a slot without
  `subscr_dect_ipui` in the file keeps the handset paired to it: the file never writes the IPUI, so
  pairing stays on the base. TLS versions: the documents name none, the catalog says 1.2. Whether
  the bases carry a device certificate from Snom's CA: with `client_certificates = require` a base
  without one is refused.
- Snom C620: the HTTP User-Agent (the manual names only the SIP form `snomC620/1.0.5.17
  (MAC=...)`). That the C620 moves to the URL the MAC file sets at once. That the header comment
  `#Model Number = C620` is enough without `#SW Version`. TLS versions. Over SIP PnP NeoPBX hands a
  Snom phone `snom-<MAC>.xml` on the MAC path, which is the desk phones' XML: set a C620 up through
  DHCP option 66 or by hand.
- Snom SP800: that its admin login is the D8xx's `webserver_admin_*` (the setting pages name the
  D8xx only), and the User-Agent (taken in the desk phones' form with `snomSP800`).
- Snom PA1+: how many accounts it holds (the data sheet names none; the old PA1 had four, NeoPBX
  writes one), that its admin login is `http_user` and `http_pass` like the other models with `.bin`
  firmware, and the User-Agent (taken in the desk phones' form with `snomPA1P`).
- Snom C520: the HTTP and SIP User-Agent (no document names either; the guard takes the C620's
  form with C520). Whether `#Model Number` is `C520` or `C520-WiMi`. Whether
  `log.syslog_server_address` takes a host name (the manual says IPv4). That firmware newer than the
  manual's 1.1.6 still reads every setting.
- SIP PnP: the answer follows Snom's message flow. Whether Asterisk, which listens on port 5060
  too, also answers the multicast SUBSCRIBE and confuses the phone, is not tested. PnP is off by
  default. On one host with Asterisk the listener cannot open the port at all, see
  [Phones found on the network](#phones-found-on-the-network).
- Yealink T56A and T58V: that firmware 83 offers an ECDHE cipher suite for TLS 1.2; the V83.25 guide
  lists none, and without one the phone leaves `tls_refused` lines. That the T56A names itself T56A
  in its User-Agent.
- Grandstream GHP63x, WP820, WP856 and GXV: the User-Agent of their requests (taken as
  `Grandstream <model> <version>`, the default the templates and guides give for SIP), and that the
  GHP63x reads the lower-case names.

### Mitel

The 6863i, 6865i, 6867i, 6869i, 6873i, 6905, 6910, 6915, 6920, 6930, 6940 and 6970 read
`parameter: value` lines, as the Mitel 6800/6900/6900w Series SIP Phones Administrator Guide
(Release 6.4 SP3) describes. A `#` starts a comment unless it is in double quotes, so NeoPBX quotes
a value that holds one. A phone fetches `startup.cfg`, then `<model>.cfg` (`6930.cfg`), then
`<MAC>.cfg` with the MAC address in upper case. NeoPBX writes:

| File | What |
|---|---|
| `startup.cfg`, `<model>.cfg` | comments only, the same for every phone |
| `<MAC>.cfg` | `sip transport protocol` (1 UDP, 2 TCP, 4 TLS), `sip customized codec` (`payload=9;ptime=20;silsupp=off,...`: 0 G.711 µ-law, 8 A-law, 9 G.722, 18 G.729, 120 Opus); per line (2 or 24 by model) `sip lineN auth name` and `user name` (the device's SIP login), `password`, `display name`, `screen name`, `mode` 0 (generic), `proxy ip` and `port`, `registrar ip` and `port`, `registration period`, `srtp mode` (0 off, 1 preferred, 2 only) and `vmail`; an unused line has an empty login. Keys: `prgkeyN` (6863i, 6865i, 6905, 6910) or `topsoftkeyN` (the others) and `expmodN keyM` for the M685i and M695 modules, each with `type`, `label`, `value` and `line`: `line`, `blf`, `speeddial` (also for DTMF: it sends its digits during a call), `speeddialmwi` (voicemail), `icom`, `park`, `none`. Then `admin password` (up to 15 letters and digits), `time server1`, `time zone name` (`DE-Berlin`, `US-Eastern` and the other names of the guide's table), `tagging enabled` and `vlan id`, `log server ip` and `port`, and `auto resync mode` 1 for the daily check |

| | Mitel |
|---|---|
| Models | [mitel.md](provisioning/mitel.md) |
| Files | `startup.cfg`, `<model>.cfg`, `<MAC>.cfg` in the phone's own folder |
| MAC path | `startup.cfg` and `<model>.cfg` go to anyone; `<MAC>.cfg` sets `download protocol` HTTPS, `https server`, `https port` and `https path` to the phone's own folder, over HTTPS only, and `dhcp config option override` -1, without which the server DHCP names goes first at every start |
| By hand | the phone's own folder as its configuration server (web: Advanced Settings, Configuration Server: HTTPS server, port and path) |
| Resync | NOTIFY `check-sync` compares and loads the files |
| Device certificate | not checked ([below](#device-certificates)) |
| Left on the phone | language (Mitel loads language packs), tones, paging, firmware, auto answer of every call, bottom softkeys |

The own `<MAC>.cfg` repeats the folder and `dhcp config option override`, so the phone keeps to it, and
names itself in `config files mandatory download`: a phone that does not get it keeps the configuration
it has.

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header that names Mitel
or Aastra and a 68xx or 69xx model); that the phone takes the new configuration server from
`<MAC>.cfg` at once rather than at its next start; that the 6900 series knows the mandatory download,
which the guide describes for the 6800 series.

### How a phone checks the server's certificate

A phone checks the server's certificate when it fetches its files and when it registers over TLS. A
certificate from a public authority (the `acme` source of [certificates.md](certificates.md)) is
checked with the phone's own list, and NeoPBX writes nothing about it into the files. Phones whose
documents name no such list, or one without the authority, get the public one too
(`provisioning.checksGivenOnly`: Panasonic, Mitel, Cisco ATA, Snom C520 and C620, Algo). Any other
certificate has an authority phones do not know: the server's own (the `self_signed` source), a
company's, or the certificate itself. NeoPBX then hands the authority to the phones, so the check
stays on. `provisioning.AuthorityWay` says how for each model:

| Phones | How they get it | Document |
|---|---|---|
| Yealink, all | `static.trusted_certificates.url`, and `static.security.ca_cert` 2 (the phone's own list and the loaded certificates); `trust_certificates` and `cn_validation` stay on | V83.10, V80.14, V86.60, DECT V85.30, W80 V83.80 |
| Snom D1xx to D8xx, PA1+, SP800 | in the file, in the `certificates` tag as base64: "immediately available after processing the line" | Service Hub, "certificates tag" |
| Snom C520 | `file.provisioning.trusted.certificate`, `file.sips.trusted.certificate.x`, and both `check_trusted_certificate` settings on | C520 manual Rev. 2 |
| Snom C620 | `file.certificate.N.url`, one per authority (the phone holds 20), and both `check_trusted_certificate` settings on | C620 manual Rev. 3 |
| Grandstream GRP26xx, GRP260x, GHP6xx, WP8x6 | in the file, `trustedCACertificates.trustedCACertificate.N` with `trustedCACertificates.load` on All Certificates, two places | templates of 2026-12-02. The XML template of the GRP26xx writes place 1's name six times; the text template of the same firmware numbers the places P8433 to P8438, as the GRP260x's does, and the administration guide has "Trusted CA Certificates (1 - 6)" |
| Grandstream WP820, GXV34x0, GXV33xx | in the file, `CACertificates.N`, two places | the same. The XML template of the GXV33xx names one place; its text template has the sixteen numbers from P2386 on of the GXV34x0's |
| Grandstream GAC2570 | in the file, `CACertificates.1`, one place | the same |
| Grandstream GXP16xx, DP75x, DP755 | in the file, `P8433` and `P8434` with `P8502` = 2 | the same |
| Grandstream HT8xx V2, GDS372x | in the file, `P2386` and `P2486` with `P8502` = 2 | the same |
| Grandstream GDS37xx | in the file, `P8433` and `P8434` | the same |
| Mitel | `https user certificates` and `sips trusted certificates` name the file in the phone's folder | 6.4 SP3 |
| Avaya | `TRUSTCERTS` names a file per authority in the phone's folder (`MAX_TRUSTCERTS`: ten) | 4.0.11 |
| AudioCodes | `security/ca_certificate/N/uri`, one per authority (0 to 4), `security/SSLCertificateErrorsMode` Disallow | 3.5.1 |
| Panasonic | `CFG_ROOT_CERTIFICATE_PATH`, `SIP_TLS_ROOT_CERT_PATH`, and `HTTP_SSL_VERIFY` and `SIP_TLS_VERIFY_n` 2 (1 while the certificate does not name the server) | 2019-02 |
| Cisco ATA 191, 192 | `Custom_CA_URL` | provisioning guide of 2018-02-05 |
| Auerswald | in the file, `certificate` of each identity on TLS | settings 1.34.0 |
| Grandstream GXP21xx, GXP17xx, GHP63x, WP810/822/825, WP856 | not at all: their templates have no setting for a certificate. NeoPBX turns the check off for these models, and only while the certificate is not from a public authority | templates of 2026-12-02 |
| Algo | `prov.data.cacert` names a ZIP file in `prov.download.fwpath`, with an `.md5` next to it. The unit loads it after a restart, so `prov.download.cert` and `sip.tls.validate` go on with the next file, once it has the authority | Central Provisioning, page updated 2026-12-23; Paging Adapter Provisioning Parameters, 5.5 |
| Fanvil, Snom M300 to M900, Alcatel-Lucent, Mediatrix | the documents read name no setting for the file: a person loads the authority on the phone | |

Phones meet the server's certificate in two places, and the files treat them apart (`PhoneTrust.HTTPS`
and `SIP`): when they fetch, if the address for phones is one of the server's own HTTPS listeners
(`Settings.OwnHTTPS`), and when they register, if their device is on TLS. Behind a reverse proxy they
meet the proxy's certificate at the fetch, which NeoPBX takes for one from a public authority. A phone
that meets the server's certificate in neither place is told nothing about it.

The phones that load it from an address get `neopbx-ca.pem` in their own folder, with the right
token and over HTTPS only. It holds public certificates, no key, and is in the preview of the phone's
files, where it can be copied for a phone that needs it by hand. Makers that name one address per
certificate get them one by one, as `neopbx-ca-1.pem` and so on.

The phone's page and the list say in words when a model is not given the authority
(`server_unchecked`, `authority_by_hand`), when the server does not have the authority itself
(`authority_missing`: the uploaded certificate file ends before it), when the model cannot hold the
next certificate's authority (`authority_one_place`), and when the certificate does
not name the address phones use (`certificate_name`). Admin Home counts the phones that cannot get
it (`phones_cannot_check`) and those that have not fetched it yet (`phones_without_authority`). The
server remembers which authorities each phone took (`last_fetch_authorities`) and asks a phone
that lacks the one in use, or the one that comes after it, to fetch its files, over the connection it
registered with: at once when the phone is registered, then once a day.

#### What protects the first hand-over

A phone that takes the authority from its files trusts whoever answered that fetch. The phone's own
URL, its window, the MAC address and a factory certificate prove the phone to the server. None of
them proves the server to the phone. So the first hand-over is as safe as the phone's own check of
that one fetch:

| Phones | At the first fetch from a server they do not know |
|---|---|
| Yealink, Mitel, AudioCodes, Snom desk phones on firmware 10, Cisco ATA | The phone refuses the server (its check is on from the factory). A person loads the authority on the phone by hand once. The server's next authority then comes with the files, while the phone still trusts the one before |
| Grandstream, Panasonic, Snom C520 and C620 | The phone does not check from the factory and takes the authority with that fetch. Somebody who controls the network between the phone and the server at that moment can give it another one. Set these phones up in a network you trust |
| Avaya, Auerswald | The documents do not say what the phone does before it has the authority |

NeoPBX does not hand the authority out over plain HTTP (#225).

The check of Panasonic, the Snom C520 and C620 and Algo is off from the factory. Algo's units load the
authority after a restart, and the documents of the others do not say whether they load it before they
check. So the file that names the authority says nothing about the check, and the next one turns it on,
once the phone has loaded the authority (`checksOnceGiven`, `PhoneTrust.Held`). The server asks for that
fetch.

#### When the certificate changes

A phone that lacks the next certificate's authority refuses the server after the change and can no
longer fetch what it lacks. So a certificate of another authority, or one without a host name phones
use, waits ([certificates.md](certificates.md#a-certificate-that-waits-for-phones)). Meanwhile:

- The phones' files hold what checks the certificate in use first, then the authority of the one that
  waits, then the server's own successor. A model without a setting for an authority gets the file
  that turns its check off before the server stops using a public certificate.
- The server asks phones that lack something to fetch their files: at once when the phone is
  registered, then once a day (`Service.Behind`).
- `Service.Lacking` names the phones that are not ready. The reason is `waits` (it has not fetched
  yet), `one_place`, `never` (`authority_by_hand`, or the server does not have the authority) or `host`.
- A phone whose files never turned its check on (Panasonic, Snom C520 and C620, Algo) takes any
  certificate and is ready.

Panasonic's settings and those of the Snom C520 take "the" certificate at an address, and the GAC2570
has one setting. Whether they hold two authorities is not documented. Panasonic and the C520 are handed
both in one file, the one in use first, and only the first counts as held. These phones stay on the list
until an admin goes ahead, their page says so before the change (`authority_one_place`), and they may
need the new authority by hand after it. Between two public certificates of one authority, and at every
renewal, nothing changes for them.

A phone that was given one host name keeps it while the certificate in use names that one and not the
new one (`Service.hostsFor`), and moves with its next fetch once the certificate names both. The server
remembers the hosts each phone's files named (`last_fetch_hosts`).

Asterisk checks the certificate of every server it connects to and would check a phone's too. It never
has to: a device on TLS is called over the connection it registered with (`rewrite_contact`, also with
`nat` off), never over one Asterisk opens to the phone. When that connection is gone, the phone is
reached again once it registers anew (#110).

### AudioCodes

The 425HD, 445HD and C450HD take one file per phone, `<mac>.cfg`, of `name=value` lines without
spaces around `=` ("File Syntax", 400HD Series IP Phones Administrator's Manual Ver. 3.5.1, Generic
SIP). NeoPBX writes `system/type`; the SIP server for every line (`voip/signalling/sip/proxy_address`,
`proxy_port`, `use_proxy_ip_port_for_registrar` 1, `transport_protocol` UDP, TCP or TLS,
`proxy_timeout` the registration expiry); `voip/media/srtp/mode` (DoNotSupportEncryption,
SupportEncryption, RequireEncryption); up to five codecs in `voip/codec/codec_info/n/enabled` and
`name` (G722, PCMA, PCMU, G729); per line (`voip/line/n/`, from 0; 30 lines on the 445HD and C450HD,
8 on the 425HD) `enabled`, `id` and `auth_name` (the device's SIP login), `auth_password`,
`description` and `line_mode` PRIVATE; the voicemail number (one for all lines); the function keys
`personal_settings/functional_key/n/type`, `line`, `key_label` and `speed_dial_number` with
`SIP_ACCOUNT` and `SPEED_DIAL` (the 445HD numbers its keys 1-12 as 0-11 and 13-33 as 18-38, the
C450HD's module keys follow its own from 8); `system/ntp/*` with the zone's offset as `gmt_offset`;
`personal_settings/language`; the VLAN; and `provisioning/method` Static with
`provisioning/configuration/url`, the URL of the phone's own file.

| | AudioCodes |
|---|---|
| Models | [audiocodes.md](provisioning/audiocodes.md) |
| Files | `<mac>.cfg`; the phone's URL names that file |
| MAC path | `<mac>.cfg`, which Yealink spells alike: the phone's own vendor answers. The file sets `provisioning/method` Static and the phone's own URL, over HTTPS only |
| By hand | the phone's own URL as the static provisioning URL, with the provisioning method Static |
| Resync | no NOTIFY event is documented |
| Device certificate | not checked ([below](#device-certificates)) |
| Left on the phone | the admin password (the phone takes it only encrypted by AudioCodes' tool), daylight saving dates, tones, BLF, DTMF, intercom, voicemail and park keys (no key type), polling, paging, syslog, firmware, Opus (the manual does not say which models have it) |

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header that names
AudioCodes and a 400HD model); the TLS versions; the exact value `Static` of `provisioning/method`
(the manual writes "Static URL"); that the phone moves to the static URL at first contact.

### Alcatel-Lucent Enterprise

The Myriad M3, M5 and M7 take one XML file per phone, `config.<mac>.xml`: a `<settings>` list of
`<setting id="..." value="..." override="true"/>` entries, as the template of ALE's Cloud Edition and
Myriad Series SIP Phones Deployment Guide shows. NeoPBX writes:

| Settings | What |
|---|---|
| Accounts 1 to 8 | `SipUserPhoneEnable<n>`, `SIPGroup<n>DeviceUri` and `AuthenticationName` (the device's SIP login), `AuthenticationPassword`, `DisplayName`, `LabelName`, `DomainName`, `DtmfMode` (RFC 2833), `TransportMode` (0 UDP, 1 TCP, 2 TLS), `SrtpWorkingMode` (0 none, 1 best effort, 2 strict), `SIPServer<n>Address`, `Port`, `RegisterExpire`, `SIPPreferredVocoder<n>` (RTP payload types: 8 G.711 A-law, 0 G.711 µ-law, 9 G.722, 18 G.729), `TelephonyVmNumber<n>`, `TelephonyInterphonyStatus<n>` (auto answer); an unused account is switched off with empty credentials |
| Program keys | `PhoneProgKey<n>Type`, `Account`, `Label`, `Number`: 60 account, 59 BLF, 1 speed dial, 5 voicemail, 14 DTMF, 17 call park, 21 intercom, 0 not used; 20 keys on the M3, 28 on the M5 and M7 |
| Device | `DmAdminPasswd`, `DmEnetcfgSntp` (one time server), `DmEnetcfgSntpRefreshPeriod`, and for the zones with Paris's rules `DmAdmcfgTimeZoneUtoffset` `+1:00`, `DmAdmcfgTimeZoneLocation` `Paris` and `DmAdmcfgDstEnable` `2`, the guide's own example |

| | Alcatel-Lucent Enterprise |
|---|---|
| Models | [ale.md](provisioning/ale.md) |
| Files | `config.<mac>.xml` in the phone's own URL |
| MAC path | nothing: the guide names no setting for the provisioning URL, so NeoPBX cannot move a phone to its own URL |
| By hand | the phone's own URL as Provision URL (web: Settings, Auto Provision). A URL from DHCP option 66 takes precedence over it, so leave the option off for these phones |
| Resync | no NOTIFY event is documented; the phone fetches its file at start |
| Redirect service | ALE's Easy Deployment Server: not built |
| Device certificate | not checked ([below](#device-certificates)) |
| Left on the phone | display language and tones (the guide lists no codes), time zones other than Paris's, polling, phone book, paging, syslog, firmware, VLAN, keys on the EM20 and EM200 modules |

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header that names ALE or
Alcatel-Lucent and an M3, M5 or M7, and the fetch log shows any other); the NOTIFY events. The M8,
the Halo series (H3G, H6) and the Cloud Edition phones are not in the catalog yet (#1167).

### Auerswald

The COMfortel D-100, D-110, D-200, D-210, D-400 and D-600 (also sold as FONtevo) take one XML file
per phone: a `<configuration>` with the settings sections the Auerswald DokuWiki documents, each as a
patch (`patch="true"`), so the elements NeoPBX leaves out keep the phone's values. NeoPBX writes:

| Section | Elements |
|---|---|
| `identities` | all six identities: `active`, `username` and `authenticationUsername` (the device's SIP login), `password`, `displayname`, `registrar`, `registrarPort`, `registerInterval` (5 to 60 minutes), `protocolType` (`udp` or `tcp`; TLS is `tcp` with `secureConnection`), `srtp`, `dtmfMethod`, `vmb` (voicemail), `audiocodecs` (G.711 is one entry for both laws); an unused identity is `active` false with an empty password |
| `provisioning` | `active`, `dhcp`, `redirect` and `pbx` off, `url` the phone's own URL, and `sip` on with the SIP server as the one allowed sender, so `check-sync` starts a fetch |
| `timeAndDate` | `ntpServer` (one), `timezone` from the phone's own list (Vienna, Zurich, Rome and the other zones with Berlin's rules map to `Europe/Berlin`, Paris and Luxembourg to `Europe/Brussels`) |
| `locales` | `deviceLanguage`, `webserverLanguage`, `deviceLocation` (the country's tones) |

| | Auerswald |
|---|---|
| Models | [auerswald.md](provisioning/auerswald.md) |
| Files | `auerswald-<MAC>.xml`; the phone's URL ends in `auerswald-{mac}.xml`, `{mac}` is a marker the phone replaces with its MAC in upper case |
| MAC path | DHCP options 66 and 67 combine to one URL: option 66 the MAC path, option 67 `auerswald-<MACADR>.xml`. The answer is a reference file (`<referencedSettings>`) with the phone's own URL, over HTTPS only |
| By hand | the phone's own URL as Provisioning server URL (phone: Settings, Provisioning; web: Provisioning, Basic Settings) |
| Resync | `check-sync` from the SIP server; no reboot event is documented |
| Redirect service | Auerswald's redirect service is for registered partners: not built |
| Device certificate | not checked ([below](#device-certificates)) |
| Left on the phone | function keys (not written yet), the admin password (the phone takes it only as a hash its web interface makes), phone book, paging, syslog, firmware, VLAN, auto answer |

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header that names
Auerswald, FONtevo or COMfortel and a D model, and the fetch log shows any other); that a patch of the
`identities` list changes the identities in order; the Event header `check-sync;reboot=false`
(the documents say "check-sync"); TLS versions (firmware 2.12 enabled TLS 1.3; no setting for the
lowest version is documented).

### Avaya

The J129, J139, J159, J169, J179 and J189 in Open SIP read scripts of `SET NAME "value"` lines, as
"Installing and Administering Avaya J100 Series SIP IP Phones in Open SIP" (Release 4.0.11)
describes. A phone fetches `J100Supgrade.txt`, which GETs `46xxsettings.txt`, which GETs
`$MACADDR.txt`, its MAC address in lower case. A successful GET ends the script it is in, so each
GET is the last line. NeoPBX writes:

| Script | What |
|---|---|
| `J100Supgrade.txt` | `GET 46xxsettings.txt` and no firmware. A phone that finds no upgrade script looks in the server's root, so NeoPBX serves one |
| `46xxsettings.txt` | `ENABLE_3PCC_ENVIRONMENT` 1, `3PCC_SERVER_MODE` 0 (any call server) and `GET $MACADDR.txt`; the same for every phone |
| `<mac>.txt` | `SIP_CONTROLLER_LIST` (`host:port;transport=udp, tcp or tls`), `SIPDOMAIN`, `FORCE_SIP_USERNAME` and `FORCE_SIP_EXTENSION` (the device's SIP login), `FORCE_SIP_PASSWORD`, `REGISTERWAIT`, `MEDIAENCRYPTION` (1 AES-CM-128 HMAC-SHA1-80, 9 none; `1,9` when SRTP is optional), `TLS_VERSION` 1 (TLS 1.2 only), `CODEC_PRIORITY`, `PSTN_VM_NUM` (voicemail), `ADMIN_PASSWORD` (6 to 31 letters and digits), `SNTPSRVR`, `GMTOFFSET`, `DAYLIGHT_SAVING_SETTING_MODE`, `DSTOFFSET`, `DSTSTART` and `DSTSTOP` (Europe: `LSunMar1U` and `LSunOct1U`, the last Sundays of March and October at 1:00 UTC; the US zones: `2SunMar2L` and `1SunNov2L`), `L2Q` and `L2QVLAN`, `LLDP_ENABLED`, `LOGSRVR`, and `PHONEKEY` per key: `Type=line;Name=primary`, `Type=feature;Name=blf;attr1=<extension>`, `Type=autodial;Name=autodial;attr1=<number>`, with `Label` and `Forced` |

| | Avaya |
|---|---|
| Models | [avaya.md](provisioning/avaya.md) |
| Files | `J100Supgrade.txt`, `46xxsettings.txt`, `<mac>.txt` in the phone's own folder |
| MAC path | the two common scripts go out when `<mac>.txt` does, because a phone that gets `J100Supgrade.txt` clears the settings it had; a request whose User-Agent names no MAC address gets them too. `<mac>.txt` sets `HTTPSRVR` empty and `TLSSRVR`, `TLSPORT` and `TLSDIR` to the phone's own folder, over HTTPS only, as the guide's MAC address file on a cloud server does. DHCP option 242 points the phone at the MAC path: `TLSSRVR=<host>,TLSDIR=provisioning/mac` |
| Keeping to its folder | the own `<mac>.txt` names it as `TLSSRVR`, `TLSPORT` and `TLSDIR` too, which go before DHCP option 242 |
| By hand | the phone's own URL on the Enter provisioning details screen (Config soft key) |
| Resync | no NOTIFY event is documented for Open SIP; the phone fetches its scripts at start |
| Device certificate | none documented |
| Left on the phone | language (the phone loads it from Avaya's language files), tones, polling, phone book, paging, firmware, auto answer, DTMF, intercom, voicemail and park keys (no key type in Open SIP), and a time zone NeoPBX has no rule for: the preview says so, and you set it in the phone's web interface under Date & Time, Daylight Saving (Daylight Saving Mode automatic, DST Offset, DST Start and DST Stop in the same `LSunMar1U` form) |

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header that names Avaya
and a J1x9 model, as `AVAYA/J179-4.0.6.1.6 (MAC:...)` in a log an admin published); that the phone
takes the new server from `<mac>.txt` at once rather than at its
next start; the NOTIFY events. The guide asks for a DNS name as SIP controller in Open SIP, and the
preview warns when the server is an address. The button modules (JBM24, JEM24) are not in the
catalog: the guide numbers `PHONEKEY` keys 1 to 96 and does not say where module keys start.

### Cisco

The ATA 191 and ATA 192 analogue adapters (two phone ports each) on multiplatform firmware read an
XML `<flat-profile>`, as the "Cisco ATA 191 and ATA 192 Analog Telephone Adapter Provisioning Guide
for Multiplatform Firmware" (first published 2018-02-05) describes. Port N's parameters end in
`_N_`, as in the guide's sample profile; time, VLAN, syslog and the admin login sit in
`<router-configuration>`. cisco.com refuses automated downloads, so the guide was read from the copy
attached to Cisco's community forum; a newer revision may exist.

| | Cisco |
|---|---|
| Models | [cisco.md](provisioning/cisco.md) |
| File | `cisco-<mac>.xml` in the adapter's own folder |
| MAC path | none: the factory `Profile_Rule` is `ata$PSN.cfg` without a scheme, which the adapter fetches over TFTP and which names no MAC address |
| By hand | Voice, Provisioning, Profile Rule: the adapter's own URL, ending in `cisco-$MA.xml` (`$MA` is the adapter's MAC address in lower case) |
| Profile | `Profile_Rule` (the own file), `Resync_On_Reset`, `Resync_From_SIP`, `Resync_Periodic`, `Upgrade_Rule`; per port `Line_Enable`, `Proxy` (`host:port`), `SIP_Transport`, `Register_Expires`, `Display_Name`, `User_ID`, `Password`, three codecs (G.722, G.711 a-law and µ-law, G.729a), `Secure_Call_Setting` (SRTP on every outbound call when SRTP is required), `DTMF_Tx_Method` AVT; `Time_Zone` from the guide's table (`+01 2 2` for central Europe), `Time_Server`, `WAN_VLAN_Enable` and `WAN_VLAN_ID`, `Syslog_Server_IP` (an IPv4 address only), `Web_Login_Admin_Password` |
| Fax | per port `FAX_Enable_T38` Yes and `FAX_Passthru_Method` ReINVITE with the profile's first G.711 codec (`FAX_Passthru_Codec`): a fax relays over T.38 when NeoPBX's `adapter_t38` is on (the default) and switches to G.711 audio by re-INVITE when it is off. The guide's sample profile has T.38 off and pass-through by NSE, which is Cisco's own method and not one Asterisk speaks |
| Resync | NOTIFY `Event: resync` (`reboot_now` to restart); the adapter challenges it with 401 and acts on an authenticated one only |
| Device certificate | none NeoPBX can check |
| Left on the adapter | optional SRTP (the adapter encrypts every call or only those dialled with `*18`), voicemail (Mailbox_ID is the mailbox, not the number to dial), tones and region, CDP and LLDP, a syslog server given by name |

Not confirmed: that `Proxy` takes `host:port`; that Asterisk answers the adapter's 401 to the
resync NOTIFY; the TLS versions; which of the two documented settings `Time_Server_Mode` and
`Time_Mode` the adapter reads (NeoPBX writes both); the guide's Pacific value `-08 1 1`, which
differs in its second field from the other US zones. The guide's own VLAN example writes
`WAN_VALN_ID`; NeoPBX writes `WAN_VLAN_ID` as the parameter table names it.

### Mediatrix

The Mediatrix 4102S (two phone ports) and 4108, 4116 and 4124 (8, 16 and 24) analogue adapters on
DGW firmware read configuration scripts of `Module.Parameter = "value"` lines and commands, as
Media5's DGW 50.4 Reference Guide (2026-11-19) describes. A port is an endpoint: `Phone-Fax1` and
`Phone-Fax2` on the 4102S, `Port01` to `Port24` on the 4108, 4116 and 4124 (DGW Software
Configuration Guide, endpoint examples). The C7 series names its ports `FXS1` and up, but no
document gives its port counts, so it is not in the catalog.

| | Mediatrix |
|---|---|
| Models | [mediatrix.md](provisioning/mediatrix.md) |
| File | `mediatrix-<mac>.cfg` in the unit's own folder |
| MAC path | DHCP option 66 set to `https://<server>/provisioning/mac/mediatrix-%mac%.cfg` (the unit downloads the script DHCP names when it starts, and expands `%mac%`). That file sets `Conf.ScriptsTransferProtocol` Https, `Conf.ScriptsTransferSrvHostname` and `Conf.ScriptsLocation` to the unit's own folder, `Conf.ScriptSpecificFileName` to `mediatrix-%mac%.cfg`, a fetch at start and every 10 minutes, and adds `%mac%` to the unit's HTTP User-Agent (`Hoc.HttpUaHeaderFormat`), so the guard can check its MAC address from then on. It holds no login and goes out over HTTPS only |
| By hand | Management, Configuration Scripts: HTTPS, the server and location of the unit's folder, specific file name `mediatrix-%mac%.cfg` |
| Script | `SipEp`: one gateway `default` (proxy and registrar NeoPBX, UDP, TCP or TLS), per port `UserAgent[EpId=…]` Username, FriendlyName, Register and an `Authentication` row bound to the endpoint; `CRout`: auto-routing on, each used port routed to and from `default`, `ApplyConfig`; `Mipt`: G.722, G.711 and G.729 by priority, DTMF as RTP events, SRTP off, with fallback or forced (SDES); fax as below; `Hoc.StaticTimeZone` (POSIX), one SNTP server; `Nlm.SyslogRemoteHost` |
| Fax | T.38 on (`Mipt.DefaultCodecT38DataEnable`), G.711 a-law and µ-law enabled as data codecs, and a re-INVITE to G.711 clear channel when the other side answers 488 or 415 to T.38 (`SipEp.BehaviorOnT38InviteNotAccepted`). That fits NeoPBX's fax side either way: with `adapter_t38` on (the default) the fax relays over T.38, with it off it stays G.711 audio. A call set up with SRTP keeps fax as G.711, because the unit refuses T.38 after SRTP unless told to (and NeoPBX does not, T.38 being unencrypted) |
| Resync | NOTIFY `check-sync` runs the configured scripts again (`SipEp.GwEventHandling.CheckSync` TransferScript); `reboot` restarts the unit |
| Left on the unit | the admin password (`Aaa.Users.Password` holds a hash, the reference names no plain form for a script), VLAN and other network settings (a wrong one in a script cuts the unit off), country tones and ringing, firmware, a display name with characters past ASCII or a double quote (left out with a warning; a password with them is refused) |

Not confirmed: the form of `%product%` in the User-Agent (taken as `Mediatrix 4102S`); the case of
`%mac%` in the DHCP URL (the MAC path takes both); that a unit fresh from the factory has no routes of
its own that win over the automatic ones; that `SipEp.Authentication.DeleteAllRows` numbers the 20 new
rows from 1; that the unit applies the SIP settings without a restart; the TLS versions.

What a person with a Mediatrix should check: the unit registers each used port and an analogue
phone on it calls out and rings; a fax machine on a port sends and receives a page through a fax box
(with `adapter_t38` on, over T.38, and once with it off); NeoPBX's Resync makes the unit fetch its
file; the fetch log shows the unit's MAC address in the User-Agent after the first fetch.

### Patton SmartNode SN200 (by hand)

For each analogue phone port you want to use:

1. In **Desk phones**, choose **Add phone** and select **Another phone** as the vendor. Choose the
   extension and name the device after the adapter and port, for example `SN200 port 1`.
2. In the adapter's own setup, give that port the SIP server, port, transport and password shown by
   NeoPBX. Use the SIP user as the authentication name too. Do not reuse another port's login.
3. Check that the device shows as registered in **Desk phones**. Call the extension from another
   extension, check which phone rings and make a return call from that port.

NeoPBX does not send this adapter a configuration file. Patton lists HTTPS provisioning on the
[SN200 product page](https://www.patton.com/voip-gateway/sn200/), but its
[SN200 manual and Trinity guides](https://www.patton.com/manuals/index.asp?model=SN200) require
sign-in. We could not verify how to fetch a file directly from NeoPBX and apply the SIP settings
without replacing the adapter's network settings. The steps above have not been tested on an SN200.

### Algo

The Algo 8301, 8305 and 8373 paging adapters read `parameter = value` files, as Algo's "Paging
Adapter Provisioning Parameters" (firmware 5.5) describes. A unit fetches `algop<model>.conf`, the
same for every unit of a model, and `algom<MAC>.conf`, its own with the MAC address in upper case,
from the server DHCP option 66 names; the option may carry the protocol and path ("Central
Provisioning of Algo IP Endpoints"). Line 1 is the page extension (`sip.u1`), which the unit answers
and plays; line 2, on the 8301 and 8305, is the ring extension (`sip.alert1`), which rings the
speaker with a tone.

| | Algo |
|---|---|
| Models | [algo.md](provisioning/algo.md) |
| Files | `algop<model>.conf` (empty) and `algom<MAC>.conf` in the unit's own folder |
| MAC path | DHCP option 66 `https://<server>/provisioning/mac`; there is no `algop<model>.conf`, because a unit without its own file takes it and sets everything it leaves out to the factory values. `algom<MAC>.conf` sets `prov.server.method` static, `prov.server.static` and `prov.download.cfgpath` to the unit's own folder over HTTPS, and holds no login |
| By hand | Advanced Settings, Provisioning: Server Method Static, the server and the configuration path of the unit's folder, Download Method HTTPS |
| File | `sip.proxy` (`host:port`), `sip.transp`, `sip.regexp`, `sip.srtp` (`avp` when SRTP is optional, Algo's non-standard AVP offer; `savp` when required), `audio.codec.g722`, DTMF as RTP events, the page and ring extensions, `admin.timezone`, one NTP server, syslog (`log.server`, the standard port), `admin.pwd`, the authority of the server's certificate and its check ([above](#how-a-phone-checks-the-servers-certificate)), and `sip.interop.checksync` conditional-reboot: a check-sync NOTIFY reboots the unit only when its file changed |
| Device certificate | per unit since 2019 (firmware 1.7.1) with its MAC in the common name, from Algo's CA: checked (`vendors/algo/ca/SOURCE.md`). The unit shows it as Manufacturer Certificate under System, About |
| Left on the unit | VLAN (a wrong one cuts the unit off), multicast zones, tones and volumes, firmware, a daily sync time |

Not confirmed: the HTTP User-Agent (no document names it; the parser takes a header naming Algo and
the model, and the MAC address when there is one); that `prov.server.static` takes a port with the
address (the page says "IP address"); that `admin.pwd` is the web login (Algo's partner guide sets it
in its sample file, the parameter page lists it with the API and SCI settings); the time zone names
past the page's example `US/Eastern`; that G.711 a-law is offered (the page names only µ-law, so the
catalog lists G.722 and G.711 µ-law); that the unit reads the `.md5` as the sum alone, and trusts a
certificate from `prov.data.cacert` for its fetches and for SIP; how the MAC address is written in the
device certificate's common name (separators are ignored).

What a person with an Algo should check: the fetch log shows the unit's certificate as checked; a call
to the page extension is answered and heard on the speaker; a call to the ring extension plays the
ring tone; NeoPBX's Resync makes the unit fetch its file without a reboot when nothing changed.

## Supported models

Every vendor's models are in a file of their own, `docs/provisioning/<vendor>.md`, written from
`vendors/<vendor>/vendor.json` by `go run ./cmd/phonedocs` in `neopbx-server`; a test fails when a
file is not what the catalog says. Each file lists per model the firmware line its files are written
for (each line's `vendors/<vendor>/firmware/<line>.json` lists the settings the vendor's reference
documents for it, and a test fails when a file uses another), lines, keys, expansion modules,
codecs, TLS versions, SRTP and the firmware a real phone of the model was tested on (`tested_firmware`
in `vendor.json` and in the API; a model without it is built from the vendor's documents alone).

## DECT bases

A DECT base is one phone with several handsets, and each handset rings for its own extension. A
model with `dect_handsets` in its `vendor.json` is a base. Handset 1 uses the base's own device
(the phone's `device_id`). Every further handset gets a device of its own, kept in the table
`phone_handsets` (phone, slot from 2, device), and so gets a line in the base's file:
`Service.Profile` adds one line per handset in slot order and marks each line with its handset
(`Line.Handset`). The driver binds the account to the handset. For the Grandstream DP75x that is
handset N's first line setting (`P4300`, `P4310`, `P4320`, `P4250`, `P21328` in 1.0.21.33). The
handset's name is `P27020` onwards, and every other line setting of every handset is 0: a handset
without a line gets no account and cannot call with somebody else's login. Pairing a handset stays
on the base. The DP755 (1.0.3.27) binds the other way round: each account's Account Assignment names
the handsets it rings on. Account N's Ringing Mode (`P27080` onwards) is its handset's number, and of
its HS 1 to HS 10 switches (`P31700` onwards, handset blocks 20 numbers apart) only that handset's is
on. An account without a line is off and rings on no handset. Because account N moves to another person's handset when a handset before it leaves, every account
also gets, at each fetch, no secondary SIP server and no outbound proxies, the template's dial plan
without a prefix, and the incoming checks at Grandstream's defaults. Accept Incoming SIP from Proxy
Only and Check SIP User ID for Incoming INVITE are off, as in every Grandstream file NeoPBX writes: the
guide says the first rejects a call whose Request-URI does not name the SIP server, and Asterisk sends
calls to the base's own address (whether either can be on is #1384). Authenticate Incoming INVITE
stays off, because the handset would challenge NeoPBX's own calls. Every handset gets its name
(`P27020` onwards): a handset without a line, or with a name past the base's 10 characters, gets
the template's own `HS N`, so it shows nobody's name from before.

The Yealink W70B base (and its W73P, W76P and W79P bundles, which are a W70B with one handset) has
ten accounts and pairs ten handsets (Administrator's Guide for DECT IP Phones V85.30, see the sources
for what is unconfirmed). Account N
belongs to handset N: the driver writes handset N's line as account N and sets
`handset.N.incoming_lines`, `handset.N.dial_out_lines` and `handset.N.dial_out_default_line` to N
alone, so a handset rings on and calls out with its own extension only. Every account without a
handset is off with its login, names and password emptied (a base keeps what a file leaves out), and a handset without one gets a blank `handset.N.name`, which shows the base's own
"Handset N". The base has no `lang.gui` (only `lang.wui`, whose languages leave out Arabic, Czech and
Chinese) and no auto answer per account; its firmware line is `85-dect`.

The Yealink multi-cell systems (W75, W80, W90) are set up on their DECT manager, the W75DM, W80DM or
W90DM with 20, 100 or 250 handsets and as many accounts. The base stations find the manager
themselves; their sync and placement stay on it. The manager gets one file, `<mac>.cfg`, with
everything in it (`multicell.cfg.tmpl`): Yealink's guide names the common file of the W80DM alone, and a
setting in the MAC file wins over it. An account does not carry the SIP server but names one of ten
server templates (`account.N.sip_server.template`, `template.N.sip_server.1.*`), so the driver writes one
template for each transport the handsets' devices have. Account N belongs to handset N, and the manager
takes the handset in by its IPUI, its DECT hardware ID of 10 letters and digits (`handset.N.ipui`,
`handset.N.reg.enable = 1`): `handset_ipui` in `vendor.json` marks such a model, `ipui` of
`PUT /api/phones/{id}/handsets/{slot}` sets it, for handset 1 too, and `phones.ipui` and
`phone_handsets.ipui` hold it. Each IPUI is on one handset of the system. A handset without one gets its
account and the warning `ipui_missing`; it works once it is registered on the manager under its number.
A handset taken off in NeoPBX, or whose IPUI is cleared or replaced, is dropped by the manager:
`phones.last_fetch_ipuis` holds the IPUIs of the last file the manager fetched, and the next file names those
that are gone in `operation.handset.unregister_list` ("Delete Handsets" on Yealink Support's page System Setup
of the W75DM, W80DM and W90DM), 46 at most, the rest in the file after it. A file fetched after that names them no
more, so a handset without an IPUI can be paired by hand.
Accounts nobody has are off and emptied, their handset settings are left alone.
The Snom M300, M400, M700 and M900 hold one account per handset: account N on handset N
(`subscr_sip_hs_idx`), and the M300 also gets handset N's bit in
`subscr_sip_ua_subscribed_hs`. Every account without a handset is written off with its login,
name and password emptied, because a base keeps any setting a file leaves out. Every account's
forwarding, dial-out PIN, preferred outgoing identity and shared-line flag go back to the guide's
defaults at each fetch: set by hand on the base, they would carry over to whoever gets the handset
next. Forwarding is set in NeoPBX instead. The file never sets a handset's IPUI,
so a slot takes the next handset paired on the base. The M300 and M400 pair 20 handsets. The M700
and M900 are multicell systems with up to 1000 handsets in the guide's settings (the M900 datasheet
names 4,000 with a later firmware, #1225): register the primary base, whose file carries every handset's
login. Secondary bases and repeaters stay set up on the bases (#1224).

A handset's device has an endpoint of its own in Asterisk, and the file says for each handset what
that endpoint does: its transport, SRTP and codecs (`Line.Media`, set where they differ from the
base's own device, #2574, #2602). The W70B and the DP755 take them per account. A Snom base takes them
per SIP server, up to ten: the first is the base's, and each other set of the three gets one more,
which the handsets that share it use. The DP750 and DP752 have one SIP setting for every handset:
the file lists the codecs of all of them, the base's own first, so each handset finds one its
endpoint takes. The devices of its handsets
move with the base's own: when a handset gets a device, when the base gets another one and when the
transport of the base's device changes (`device.updated` with the reason `handset_set`,
`base_changed` or `base_transport`, #2616). A change that would leave a handset on another transport
(409 `handset_transport`) or with other audio encryption than its base (409 `handset_encryption`) is
refused where it is saved: the device, the media settings, the phone or the handset. A handset that
differed before an update does not stop other changes; the file's preview warns and names it. The
eleventh set on a Snom base gets the base's own: `GET /api/phones/{id}` names those handsets
(`handsets_over_sets`) and the base's page shows them.

| Rule | Where |
|---|---|
| A handset's device is in the base's department, of a kind a phone may use, and on no other phone or handset (409 `device_taken`) | the route; the store checks both tables in one transaction and holds the device row (`FOR UPDATE` on PostgreSQL); a unique index holds it among handsets |
| Putting a device on a handset needs `device.edit` there and a step-up from a browser session, because its SIP password goes into the base's file (#579) | `PUT /api/phones/{id}/handsets/{slot}` |
| Another device in place of a handset's old one gives the base a new URL | the route |
| The base cannot move to a device of another department, or to none, while it has handsets (400 `handset_department`) | `PATCH /api/phones/{id}` |
| A handset whose device is turned off, deleted or now in another department gets no line | `Service.Profile`; a deleted device takes its handset row with it |
| An extension that moves to another department takes its handsets off the bases of the department it left, and a base whose extension moves leaves the handsets that stay, in the move's transaction; the device is free in its new department at once (#1118). Each device the move takes off a base gets a new SIP password in the same transaction, since the base still holds the old one (audit `device.password_regenerated`, reason `extension_moved`, #1246). The base is then told to fetch its file again (the check-sync NOTIFY), which no longer carries the account (#1382). Rows an older move left behind go with migration 0056, and the base's page offers Remove on a handset whose extension is in another department | `calling.RegisterMoveHook` in the phone store |
| A handset slot the model lacks, or handsets on a phone that is no base, are refused (404 `handset_not_found`, 400 `phone_invalid`) | the route, `CheckPhone` |
| A change of a phone made on a copy read before another change landed is refused (412 `changed_meanwhile`), so an edit of the base cannot write back a handset removed in the meantime or an older URL (#1119) | `UpdatePhone` compares the phone's `updated_at` with the copy's (`Phone.Version`) and holds the row (`FOR UPDATE` on PostgreSQL); every write moves `updated_at` |
| A base set up by hand shows its handsets' logins: `GET /api/phones/{id}/provisioning` answers `manual.handsets` (slot, extension number, SIP user and device) for every handset the base's file carries, after the same step-up, and the console's provisioning dialog lists them with a **Show password** each (#1121, decision P91) | the provisioning route |
| The device that leaves a handset (removed, or replaced by another device) gets a new SIP password at the moment of the change, so a base that keeps its old file cannot go on registering or calling with it; the audit line is `device.password_regenerated` with the reason `handset_left`. The base is then told to fetch its file again (the check-sync NOTIFY, as `POST /api/phones/{id}/resync`). When the base cannot be told (no Asterisk, not registered), the change stands, the answer has `resync_error` and the console says the base takes it at its next fetch (#1120) | the handset routes |
| When a device gets a new password, including **New password** on an extension, Asterisk briefly pauses registration on that device. The server verifies the pause, clears its old contacts and records completion for that password change before enabling registration again. Calls already ringing or connected continue. A retry after registration resumes leaves the new contacts alone (#1382) | `calling.Store.RegeneratePassword`, `pbx.Service` |
| A phone that lets go of a login ends it the same way: the old device of a phone moved to another device (reason `phone_device_changed`), and the own device and every handset's device of a deleted phone or base (reason `phone_deleted`), which can no longer fetch a file without them (#1246) | `PATCH` and `DELETE /api/phones/{id}` |

During the change a new call may find no phone until the replacement registers. A phone still
using the old password cannot place calls, including emergency calls, once Asterisk loads the new
password. Keep another phone available. **Desk phones** shows the pending change. **Phone engine**
counts changes for active devices and retries them automatically. Other configuration changes still
apply. A disabled device or extension resumes the change when enabled. A device on an unavailable
transport waits for the server to offer it again. Restoring a backup from before contact removal
on the same server can clear newer registrations too. The phone must then register again.

The audit entry for a handset removed by an extension move says whether
the server sent the base a request to fetch its file. Only a later fetch confirms the base asked
for it.

NeoPBX saves the assignment, any new handset device, the new passwords and pending login changes
for released devices, and their audit entries together. If any write fails, the phone keeps its
assignments and passwords. Deleting a phone also checks its version before writing. If a handset
changed during the request, reload the phone and check its assignments before trying again.

`PUT` takes an existing device (`device_id`) or makes a new desk phone device on an extension
(`new_device`), like `POST /api/phones`. `DELETE` takes a handset off its extension. The audit log
records `phone.handset_set` or `phone.handset_removed` with the change, then `phone.handset_resync`
with the outcome of asking the base to fetch its file. The commands are `neopbx phones handset`
and `neopbx phones handset-remove`.
On the base's page in the console, the Handsets section lists every handset the model pairs: handset
1 with the base's extension, the others with theirs or none. "Give an extension" opens a sheet that
offers the extensions of the base's department, then one of their desk phone devices or a new one. A
base that pairs more than 30 handsets lists only the handsets with an extension and the next free
one; that one's sheet has a Handset field that takes any free number up to the model's last.

## How a phone finds its URL

Every phone has its own URL: `<base URL>/provisioning/<phone id>/<token>/`, and for Snom
`.../snom-{mac}.xml`. The token is 43 characters of base64url, 256 bits: an HMAC of the phone's id
and its token generation under a key derived from the server's secret (`provisioning.Tokens`). The
database holds no token, so a copy of the database alone opens no phone's files. A new generation
(`POST /api/phones/{id}/provisioning/rotate`, and a move to another device) makes the old URL
useless at once; so does a new server secret, for every phone.

| Way | How | What the admin does |
|---|---|---|
| By hand | the phone's own URL in its web interface (Yealink: Settings, Auto Provision, Server URL; Snom: Advanced, Update, Setting URL; Auerswald: Provisioning, Basic Settings, Provisioning server URL; other makers: the By hand row of their section above) | copies the URL from `GET /api/phones/{id}/provisioning` |
| QR code | the same URL as an SVG, `GET /api/phones/{id}/provisioning/qr` | scans it into the laptop that sets the phone up |
| DHCP option 66 | the MAC path `<base URL>/provisioning/mac/`; the phone appends its file names | sets the option on the DHCP server; the answer of the settings route names the URL |
| SIP PnP | the server answers the phone's SUBSCRIBE to 224.0.1.75 with the MAC path | turns `pnp` on in the provisioning settings |
| Redirect service | NeoPBX hands the phone's own URL to the vendor's service; a factory-new phone asks it at its start | stores the account in the settings, `POST /api/phones/{id}/redirect` |
| Manual configuration | no provisioning: the SIP server, port, transport, user and password | reads `manual` in `GET /api/phones/{id}/provisioning`, and the password with `POST /api/devices/{manual.device_id}/password/reveal` |

On the MAC path a phone is known only by its MAC address, which is printed on the box and easy to
guess. It gets a small file that moves it to its own URL, and only under the first-contact rules
below.

## Threat model

What is worth protecting: a phone's files hold its device's SIP password. Whoever has them can
register as the user, place calls on the company's trunks (toll fraud), listen to the user's
voicemail once that exists, and receive the user's calls. The common file also holds the phone's
admin password.

Who attacks, and what holds them off:

| Attacker | What they try | What stops them |
|---|---|---|
| A scanner on the internet | guesses phone URLs or MAC addresses | 256-bit tokens; the same 404 for every refusal (unknown phone, wrong token, wrong MAC, wrong model, closed window, locked address); 30 refusals in 15 minutes lock the address out for 30 minutes; 600 requests a minute per address at most; no listing of any folder |
| Someone who knows a MAC address | fetches `/provisioning/mac/<mac>.cfg` | the MAC path answers only while a window is open that a person opened, or to a valid device certificate, for some makers also from an address the phone used ([The MAC path](#the-mac-path)); it hands out the phone's URL, never a password; a browser session opens a window that would hand out a SIP password (a new phone with a device, another device, the window by hand, a redirect) only after a step-up (#579) |
| Someone who saw a phone's URL (a screenshot, a ticket) | fetches the phone's files from elsewhere | after the window, only the phone's known addresses get files (setting `first_contact = window`, the default); the URL can be rotated; with a vendor CA and `client_certificates = require`, only the phone itself |
| A program that is not a phone | fetches with the URL | the User-Agent must be the vendor's and name the phone's model; a MAC address in it must be the phone's |
| Someone on the network path | reads the files in transit | files with a password go out only over HTTPS (directly or through a trusted proxy); over plain HTTP only the empty placeholder files. The file encryption documented by the vendors requires a key on the phone first |
| Someone who reads the database or a backup | takes the URLs | the store has no token; SIP passwords and admin passwords are sealed by the store with the server's secret (the device model's job) |
| An admin of another department | reads or moves another department's phone | every route checks `device.view` or `device.edit` in the department of the phone's device; a phone it does not reach is 404; phones without a device only for system roles |
| Someone with console access or an API token | quietly reads URLs or SIP passwords | no answer about a phone carries a SIP password: each comes from Show password for one device. Every way to a working login counts against one hourly limit of the account that acts and goes into the audit log: Show password, New password, a phone's URL and QR code, its window, a login put into its file, and adding a device has a limit of its own (decisions P91 and P98, "SIP logins from the console" below) |
| Someone at a phone's known address, such as another computer in the office | fetches the phone's files | a known address is no proof of the phone. Its own URL has the token, and the MAC path hands that out in a window a person opened; the makers for which more is allowed are listed under [The MAC path](#the-mac-path). A phone that once proved itself with its factory certificate always needs it |

Every request of a phone goes into the fetch log: time, address, User-Agent, file, answer, the
reason (`config`, `bootstrap`, `placeholder`, `address_locked`, `rate_limited`, `unknown_phone`,
`wrong_token`, `unknown_file`, `user_agent_mismatch`, `mac_mismatch`, `certificate_invalid`,
`certificate_required`, `needs_https`, `first_contact`, `window_closed`, `not_ready`, `identity_changed`, `error`,
`tls_refused`), whether it came over HTTPS, what the device certificate was
([Device certificates](#device-certificates)), and whether the phone
identified itself differently from its last fetch (`identity_changed`, shown under the answer). On the phones' own HTTPS listener a connection
that ends before its TLS handshake did is a `tls_refused` line with the address and nothing else: the
client sent no request, so there is no file, User-Agent or phone. That is a firmware without TLS 1.2
or the listener's cipher suites, or a phone that does not trust the server's certificate. The
listener notes each client hello and reports a connection that closes without a finished handshake
(`provisioning.PhoneServer`). An address (an IPv6 address counts as its /64) gets one such line a
minute, the whole server at most 60 a minute (`TLSRefusedPerMinute`); failures past that are only
counted, and the count goes into the server's log in one line with the first failure of the next
minute. A port scan that sends no client hello gets no line. Such a line names a phone only through addresses the server knows for it:
where it fetched from, the address its short window is bound to, or a host its device is registered
from. When it does and the model has a `min_firmware`, the phone's answer names that firmware in
`firmware_needed`, also without a plain-HTTP request first (a phone set up by hand and then switched
to automatic set-up on old firmware is the usual case). An address that is locked out or over its limit gets one
line per lockout or minute, not one per request, so a scanner cannot fill the store or push the
phones' lines out. Requests that name a known phone also go into the audit
log (`phone.config_fetched`, `phone.config_refused`), and a lockout as `provisioning.address_locked`;
requests for unknown phones stay out of it, so a scanner cannot flood it.

A name the phone probes on its way with the right token, such as Yealink's `<mac>.boot`, is a 404
that does not count against the address.

What is not covered: a phone's own web interface is protected by its admin password only; anyone on
the phone's network who knows it can read the SIP password there. Asterisk's own guards against
registration attacks are the security phase's work.

### First-contact rules

A phone's provisioning window opens when it is added, when its window is opened by hand, and with a
redirect. It stays open for `window_seconds` (one day by default) for any address.

A resync or reboot opens a short window instead: ten minutes (`ShortWindow`), bound to one address.
It counts for the phone's own URL. The address is the host the device is registered from, as Asterisk's
`pjsip show aor` names it (rewrite_contact is on for devices, so it is the address the registration came
from), else the address of the phone's last fetch. A phone with neither gets no window and fetches from its known
addresses. A full window that is open stays as it is. The window is written before the NOTIFY and
put back when the NOTIFY fails; the audit entry names the window it opened.

| Setting `first_contact` | Own URL | MAC path |
|---|---|---|
| `window` (default) | while the window is open; after that from the addresses the phone used while it was open | while a window is open that a person opened ([below](#the-mac-path)) |
| `open` | always | as `window` |

A valid device certificate passes the rule in both cases. An IPv6 address counts as its /64. A phone
keeps its last eight addresses.

### The MAC path

On the MAC path a request names the phone and proves nothing. So the phone's own URL goes out there only
while a window is open that a person opened (when the phone is added, by hand, with a redirect), or to a
valid device certificate. The short window of a resync does not count.

A phone keeps its own URL and does not need the MAC path again, except in these cases. It gets the URL
once its window is open:

- after a factory reset;
- after **Get a new URL**, another device on the phone, or another device on a DECT base's handset. A
  phone whose file tells it to keep to its folder also needs the new URL entered by hand, or a factory
  reset first.

A refused phone at an address the server knows for it is `window_closed` in the fetch log. That does not
count against the address: after a power cut a whole office may ask at once. Until its next served fetch
Admin home names the phone under **Needs attention**, and its page says so next to **Open the window**
(`window_closed` in the `warnings` of `GET /api/phones/{id}`). A refusal within two minutes after a
served fetch belongs to the same start and is left out (`SameStart`).

A phone with settings must never lose them because it is refused here, or it could not call any more. So
the rule follows what each maker's documents say (`macPathUseOf`):

| Makers | Rule | Why |
|---|---|---|
| Grandstream, Panasonic, Auerswald | closed outside the window | their files switch DHCP and the other sources off, so a phone with settings does not come back |
| Mediatrix | closed outside the window | runs the script DHCP names at every start; one that is not found is not run |
| Yealink, Avaya, Mitel, Algo, Snom desk phones, C520 and C620 | from a known address until the phone has fetched its own files from this version once, then closed outside the window | their file keeps the phone to its own folder. Without it Avaya, Mitel and Algo phones can lose settings when they are refused; Snom does not say. A Yealink keeps its settings, as `overwrite_mode` works in a boot file only and NeoPBX serves none, but its guides do not say that it goes on to its own URL |
| Snom M300, M400, M700 and M900 | from a known address too | the guide does not say which source comes first and what a refusal does |
| AudioCodes | from a known address too | the manual does not confirm the value that keeps the phone away from DHCP |

The mark that a phone has such a file is `last_fetch_config`. Only the fetch that took the file sets it.
Where a known address counts, the phone must
identify itself as before ([next section](#identity-outside-the-window)).

### Identity outside the window

This keeps a phone's own URL to the phone it was given to; it does not prove who asks. A known address is
often a whole office's, and a resync's window is bound to the address the phone registers from. So outside
a window a person opened (when it is added, by hand, with a redirect), a
request is served only when it identifies itself as the phone did at its last fetch:

- the User-Agent parses with the phone's maker and names the phone's model;
- it names the same MAC address, or none when the last one named none;
- the firmware line is the same: the version's parts but the last, two at most (96.86 of Yealink's
  96.86.0.100, 11 of Panasonic's 11.190), so an update within the line keeps the identity, and so
  does the version the phone's own firmware setting tells it to install;
- the User-Agent with its version and MAC address taken out is the same text.

A phone that gets another MAC address is another phone: it takes a window once, whatever addresses are
known. Behind a proxy no window opens; there it comes in only while the first contact is open, as a new
phone does.

Any other request is refused with `identity_changed`, which does not count against the address, so
one phone after a firmware update to another line cannot lock its office out: open its window once.
Admin home lists such a phone under **Needs attention** until its next served fetch.
Every fetch whose identification changed is marked in the fetch log, also the ones a window lets in.
A valid device certificate passes without the check.

Behind a reverse proxy that `NEOPBX_TRUST_PROXY` does not name, every phone's request comes from the
proxy's address. The handler notices it (the client's address is the socket's, and the request has a
forwarding header or comes from the loopback address) and fails closed: neither the window nor a
known address lets the request in (reason `untrusted_proxy`), the proxy's address is not remembered,
and refusals through it do not lock it out, which would refuse every phone. With `first_contact =
open` the token alone still serves the phone's own URL. `GET /api/provisioning/settings` answers the
last time it happened (`untrusted_proxy_seen_at`), and the console warns with it. Name the proxy in
`NEOPBX_TRUST_PROXY`, or let phones reach the phones' own port directly.

### Device certificates

Snom and Algo build a certificate with the device's MAC address into their devices, issued by an
authority of their own. When a phone sends it in the TLS handshake, NeoPBX checks that it chains to the
vendor's authority in `vendors/snom/ca/` or `vendors/algo/ca/` and names the phone's MAC address.
Algo's units have one since 2019 (firmware 1.7.1); an older unit counts as a phone without one.
With `client_certificates = require`, a phone of a vendor with a known authority must send a valid
one. A phone that once fetched with a valid certificate needs it from then on, in its window too,
whatever the setting says. The server keeps the MAC address it was proven for (`certified_mac`), so
another phone on the same entry starts without the rule.

What the certificate was is in the fetch log (`certificate`) and decides what the request gets:

| Certificate | `certificate` | `verify` (default) | A phone that proved itself, under `verify` | `require` |
|---|---|---|---|---|
| the vendor's for this phone | `verified` | the file | the file | the file |
| none | `none` | the first-contact rules | refused, `certificate_required` | refused, `certificate_required` |
| not the vendor's, such as one an admin loaded onto the phone | `unknown` | as none | as none | as none |
| the vendor's for this phone, the vendor's authority has ended | `authority_expired` | the first-contact rules | the first-contact rules | refused, `certificate_required` |
| the vendor's for this phone, which has ended itself | `expired` | the first-contact rules | the first-contact rules | refused, `certificate_required` |
| the vendor's for another phone, or not valid yet | `invalid` | refused, `certificate_invalid` | the same | the same |

- A certificate signed with SHA-1 (older Snom phones) cannot be checked, since Go refuses such
  signatures, and counts as `none`.
- `authority_expired` and `expired` give no settings by themselves. The phone showed in the handshake
  that it has the certificate's key, and still needs an open window or an address it is known at. To
  give one its settings again, open its window; **Reset certificate requirement** is not needed.
- With `authority_expired` and `expired` no refusal counts towards the lockout of the address: on the
  day an authority ends, every phone of the vendor is in that state, and they share the address with
  the office's other phones.
- When the certificate and the vendor's authority have both ended, the authority counts
  (`authority_expired`).
- NeoPBX looks at the first three certificates a phone sends behind its own, as many as the longest
  chain has (Algo's).
- For a certificate that is `unknown`, `authority_expired`, `expired` or `invalid`, the audit entry of
  the fetch has its subject and SHA-256 fingerprint (`certificate_subject`, `certificate_sha256`), and
  the server's log says why. The certificate itself is in neither.
- Admin Home names a vendor whose authority ends within a year, or has ended, while phones of it are
  set up (`phone_maker_authority_ending`). The last to end of the authorities that sign the vendor's
  devices counts (`Vendor.ClientCAEnds`): Algo's on 2028-12-14, Snom's on 2037-12-31. A version that
  ships the vendor's next authority clears it, whether that has the same key or a new one, except for
  the phones that still have a certificate of the earlier one: Admin Home names those until that one
  ends. With each verified fetch the server keeps when the authority ends (`certificate_ends`).
- Admin Home names the phones that get no settings since their certificate or its authority has ended
  (`phone_certificate_ended`): the last answer was a refusal with `expired` or `authority_expired`, and
  no file was served since. Opening the phone's window lets it in; with `require` another setting is
  needed first. The vendor's item gives way to it while it names phones of that vendor.
- The file of an ended authority stays when the vendor's next one comes. Without it the certificates
  it signed are `unknown`, and a phone that proved itself with one is refused.

If a proxy now ends TLS before the request reaches NeoPBX, check the phone and its network first.
On that phone's page choose **Reset certificate requirement** and confirm your identity. This
clears only the rule learned for this MAC address (`certificate_bound`). It does not open a window,
change the URL or override `client_certificates = require`. The next verified fetch restores the
rule. The same action is `neopbx phones reset-certificate <id>` or
`POST /api/phones/{id}/provisioning/reset-certificate`. It needs `server.config` and `device.edit`
for the phone. The audit log records `phone.certificate_reset`. If the server requires certificates
and the phone has no learned rule, a missing certificate gives the same refusal but there is no
reset button. The phone must send a valid certificate.

An authority goes in only from the vendor's own site over HTTPS, and only when the vendor's documents
say where the certificate names the device. For the other makers something is missing (the
vendor's `device_ca_missing` code in "unconfirmed"), so their phones are not checked this way. What
their documents say, read on 2026-12-24:

| Maker | What is known | What is missing |
|---|---|---|
| Yealink | a certificate per phone "based on the MAC address" since firmware 72, else a generic one all phones share ("Using Security Certificates on Yealink IP Phones" V1.1). Yealink's download server has [Yealink Equipment Issuing CA](https://support-cdn.yealink.com/attachment/upload/attachment/2015-9-17/5/78c0701a-10f7-41bf-8dea-bcd0e71e3bdb/Yealink+Equipment+Issuing+CA.rar) of 2013, SHA-256 `94:A6:95:1C:52:B6:50:E5:EC:23:39:1D:F7:A4:09:5D:2E:4C:CB:6E:46:EB:12:AC:1D:5C:97:DF:5F:7F:8E:E1` | the authority of newer models: [a user of Yealink's forum](http://forum.yealink.com/forum/showthread.php?tid=44726) reports another one for the T46U, which Yealink gives out only on request. A document that says where the MAC address stands |
| Panasonic | firmware updates of the KX-HDV230 replaced a client certificate and its key (its release notes); `CFG_CLIENT_CERT_PATH` loads one of the operator's (Administrator Guide 2019-02) | whether any phone has a certificate of its own, its authority and its fields |
| Grandstream | two generations per device, RSA with SHA-256 and ECDSA with SHA-384 ("Update Grandstream Device Certificate") | both authorities, which the Helpdesk hands out, and where the MAC address stands |
| Fanvil | a default certificate built into the device (H601/H602 manual) | whether it differs per device, its authority and its fields |
| Cisco ATA | a certificate per adapter with product name, MAC address and serial number, which the provisioning guide's example reads from OU, L and S. It comes from the Sipura CA Client Root, which Cisco gives to service providers; newer ones come from Cisco Manufacturing CA III or the High Assurance SUDI CA (field notice FN72302), which Cisco publishes | the older root's file, and the fields of the newer certificates. The newer authorities are not for phones alone, so the check also has to pin what marks an ATA |
| Mitel | two certificates in the 6800 and 6900 phones (Administrator Guide 6.4 SP3): a "common" one that all phones share, for fetching files over HTTPS, and a "MAC based device certificate" below the Mitel Root Certificate, for LDAP with mutual TLS | whether a phone can send the second one when it fetches its settings, the root's file, and where the MAC address stands |
| Alcatel-Lucent Enterprise | a certificate per phone "based on the MAC address" from the ALE authority (Myriad and Halo Administration Manual, edition 4) | the authority's file, and where the MAC address stands |
| AudioCodes | a certificate per phone "based on its MAC address"; the 400HD manuals 3.5.1 and 3.5.4 print a root (`O=ACL, CN=RootCA`) | where the MAC address stands, and whether that root signs the phones and what else it signs |
| Auerswald | client certificates in the D series, which the COMtrexx checks (COMtrexx help V08) | the authority's file, and the certificate's fields |
| Mediatrix | factory-installed certificates that survive a factory reset (DGW Software Configuration Guide) | whether they differ per unit, their authority and their fields |

A listener that also serves browsers must not ask for client certificates (a browser would offer
the person's own), so phones get listeners of their own:

| Setting | Default | What |
|---|---|---|
| `NEOPBX_PROVISIONING_PORT` | 0 (the installers set 3377) | HTTPS for phones only, with the server's certificate (`certs.ServerTLSConfig`) and `provisioning.TLSConfig` over it: it asks every client for a certificate, TLS 1.2 or later, and the handler checks it against the phone's vendor |
| `NEOPBX_PROVISIONING_HTTP_PORT` | 0 | Plain HTTP for phones only: the handler serves no file with a secret there, only the vendors' empty probes |

Both answer only `GET` and `HEAD` under `/provisioning/` (`provisioning.PhoneServer`); the console and
the API answer 404 there. Phones reach them directly, so the address and the scheme there are the
connection's: forwarding headers are not read, also when `NEOPBX_TRUST_PROXY` trusts the sender. While the provisioning settings have no base URL, phones get
`https://<public host>:<NEOPBX_PROVISIONING_PORT>/` (`default_base_url` in the settings' answer). The
phone-facing routes stay on the console's listener too, for setups behind a reverse proxy; there the
proxy ends TLS and NeoPBX sees no certificate, so `client_certificates = require` refuses a Snom
phone or an Algo unit that comes that way.

## SIP logins from the console

A working SIP login leaves the server in these ways, and all of them count against one limit of 30
an hour (`siplogins.LoginsPerHour`) of the account that acts: the account of a session, the owner of
an API token, the admin during "sign in as" (a sign-in-as session gets no step-up, so it reaches
none of those that need one):

| Way | Counts |
|---|---|
| Show password, `POST /api/devices/{id}/password/reveal` | 1 |
| New password, `POST /api/devices/{id}/password` | 1 |
| A phone's URL or QR code, `GET /api/phones/{id}/provisioning` and `/qr`, and the new URL of a rotation | one per device the phone's file can hold: its own and a DECT base's handsets, also one that is switched off for now (a base with six handsets: 6) |
| A phone's window, `POST /api/phones/{id}/provisioning/window`, a redirect, and a new phone with a device | the same |
| A login put into a phone's file: a handset on a base, another device on a phone | 1, also when the same change replaces a redirected phone by another MAC address |

A device whose login the account got through a phone in its current hour does not count again; a
device the phone gained since does. The window is an hour from the account's first counted login. Past the limit the answer
is 429 `password_reveal_limited` with `Retry-After` and a sentence that says what the person can do
and in how many minutes; the audit log gets `device.password_reveal_refused` or
`phone.secrets_refused` with `what` (`show_password`, `new_password`, `phone_url`, `phone_window`,
`phone_line`) and `lines`. A rotation stops the old URL also past the limit, and answers the new one
only within it. The counted answers name their lines in the audit log (`phone.secrets_viewed`,
`phone.window_opened`, `phone.created`).

Adding a device, `POST /api/devices`, answers a new working login once. It has its own limit of 100
an hour per account (`siplogins.DevicesPerHour`, 429 `device_add_limited`, audit entry
`device.add_refused`): a new device carries no one else's login, so the limit is set for rolling out
a floor of phones in one go, and a token that leaks still makes at most 100 new identities an hour.

For a rollout, create each device with `POST /api/devices`, then pass its `device_id` to
`POST /api/phones`. The same account can set up as many as 100 phones in that hour. The
initial window, URL, QR code and later windows do not count that device again until the hour ends.
The hour starts when the account adds its first device, not when it adds each phone. A session and
the account's API tokens share both limits. Other accounts still count each line, and a base with a
mix of new and existing devices counts the existing ones as usual.

**Show password** and **New password** still count toward the 30 logins per hour. Adding a line or
creating a phone with `new_device` also counts toward 30: neither uses `POST /api/devices`.

A phone's own fetch of its file is no such login and is not counted. Counts live in the server's
memory and start again with a restart.

## Resync and reboot

`POST /api/phones/{id}/resync` and `/reboot` open the phone's short window (see the first-contact
rules) and send a SIP NOTIFY to its device's endpoint through Asterisk: `pjsip send notify neopbx-check-sync endpoint dev-<id>` over the
control socket (ARI has no call for it). `asterisk/astconf` writes the two types into
`pjsip_notify.conf`:

```
[neopbx-check-sync]
Event = check-sync\;reboot=false

[neopbx-reboot]
Event = check-sync\;reboot=true
```

### A base that has not fetched yet

That Asterisk sent the NOTIFY does not say that a DECT base fetched its file, and a change of one
handset's person leaves the others on the base waiting for it. So the server marks the configuration a
base took (`last_fetch_config`, a keyed hash of its files) once it has fetched all its files, and
compares it with the one of now every minute and whenever the base's page is read
(`Service.Waiting`). While they differ, `config_waiting_since` of `GET /api/phones/{id}` says since
when, and the base's page shows it with a button that sends the resync again, with the same
permission and the same window as Resync. Only a fetch of all files of the current configuration ends
it, or the change being taken back. A base that has not fetched since the update that brought this says
nothing until its next fetch (#1619).

A vendor with other events needs a section there and a line in `notifyTypes` (`notify.go`).
Fanvil events need confirmation before the driver can send them.

## Calls nobody answers

Some phones end an outgoing call by themselves when nobody has answered it for a while. The server ends every call
too: an extension after its ring time, an outside number after two minutes, and a queue answers the caller, so no
phone counts there. An emergency call is what needs longer. It goes from line to line for 14 ring times at most
([lines.md](lines.md)), seven minutes with the default of 30 seconds per line and 28 minutes with the longest of
120, and the line that rings then keeps its ring time. With the server down the failsafe gives the last line two
minutes, and so does a site's own line at the gateway. So the files give the phone an hour, or the maker's highest value where that
is lower (#3476):

| Maker | Setting | By default | Range | In the file | Source |
|---|---|---|---|---|---|
| Yealink | `phone_setting.ringback_timeout` | 180 s | 1 to 3600 | 3600 | Administrator's Guides V83.10, V86.60, V86.11, W70B V85.30 and W80 V85.10, "Call Timeout" |
| Mitel | `ringback timeout`, for incoming calls too | 300 s | 0 to 86400 | 3600 | Administrator Guide 6.4 SP3, "Ringing/Ring Back TimeOut Period Settings" |
| Cisco ATA | `INVITE_Expires`, the Expires header of the call | 240 s | 0 to 2^31-1 | 3600 | ATA 191 and 192 Provisioning Guide, "SIP Timer Values" |
| AudioCodes | `voip/dialing/unanswered_call_timeout` | 60 s | 1 to 300 | **300** | 400HD Administrator's Manual 3.5.1, "Dialing Parameters" |
| Snom SP800 | `pa1_call_timeout`, which ends every call, answered or not | 300 s | any, 0 is off | 0 | Service Hub, pa1_call_timeout |
| Avaya | `WAIT_FOR_INVITE_RESPONSE_TIMEOUT`, how long it waits after `100 Trying`; the server's ringing ends the wait | 60 s | 30 to 180 | 180 | J100 in Open SIP 4.0.11, parameter list |

An AudioCodes phone can therefore still end an emergency call after five minutes, when nobody has answered by then.
The table is about phones people dial emergency numbers on. Two kinds of units keep their own time:

- **Grandstream's door stations** end a call nobody answers after 30 seconds (`P14847`, Ring Timeout: GDS3702, GDS3705,
  GDS3710 and GDS3712) or 90 (Calling Timeout of an account: GDS372x). On the first four that is also how long the bell
  rings each of several numbers set on the station by hand.
- **Snom's PA1+** ends every call after 300 seconds, answered or not (`pa1_call_timeout`). So a page somebody forgot
  to end doesn't stay open.

For these the documentation names no setting that a file could write:

- **Fanvil:** the user manuals have **Call Timeout** on the web interface (**Phone settings**, **Features**; 1 to
  3600 seconds in the i60's), which ends a call nobody answers, and the i10S has **No Answer Auto HangUp**. No
  public document names the parameter for a configuration file, so NeoPBX can't set it. Set it to 3600 on the phone.
- **Snom desk phones, DECT bases, C520 and C620:** the setting pages and the manuals have only `ringing_time`, for
  incoming calls.
- **Grandstream's phones, DECT bases and adapters:** the templates have only Ring Timeout, for incoming calls.
- **Alcatel-Lucent Enterprise:** the Myriad deployment guide has `RingingTimeout` in its template, with 3600, but
  explains neither its range nor whose calls it ends. The files leave it out.
- **Auerswald, Panasonic, Mediatrix:** none in the settings reference.
- **Algo:** the 8301 and 8305 have `phone.timeout.ringback`, no limit by default, for a call their input makes.
  NeoPBX doesn't set up that input.

**When a phone takes it.** An update tells no phone to fetch: at its start the server compares only the transport,
SRTP and codecs a file was written for (`served_endpoint`). A phone takes the new value at its next start, at its
resync interval if one is set, or on **Resync**. A Yealink phone puts a fetch during a call off until the call is
over (Auto Provisioning Guide V83.13), and the guides mark the parameters whose change restarts the phone: this is
not one. (The guide V73.40, older than the firmware here, has it take effect after a restart.) A Cisco adapter
resyncs only when idle, and a Mitel phone waits with the restart until it is idle. Avaya, AudioCodes and
Alcatel-Lucent Enterprise don't say what a fetch does to a call that is up, so send them the resync at a quiet time.

## Redirect services

`Redirector` has two calls: `Assign(mac, url)` and `Remove(mac)`. `YealinkRPS` calls the API of the
Yealink Management Cloud Service (base `https://api-dm.yealink.com:8445`):

| Call | Request |
|---|---|
| Assign | `POST /api/open/v1/manager/rpsDevice/batchAdd` with `{"macs": [mac], "uniqueServerUrl": url}` |
| Remove | `POST /api/open/v1/manager/rpsDevice/batchDelete` with `{"macs": [mac]}` |
| Check | `GET /api/open/v1/manager/rpsDevice/checkDevice?mac=...` |

Every request carries `X-Ca-Key` (the AccessKey ID), `X-Ca-Timestamp` (milliseconds), `X-Ca-Nonce`,
`Content-MD5` with a body, and `X-Ca-Signature`: base64 of HMAC-SHA256 under the AccessKey Secret
over the method, the headers in alphabetical order, the path without its first slash and the sorted
query (chapter 1.3 of the guide). The account is stored in the provisioning settings; the secret is
sealed and never answered. `FakeRedirector` stands in for tests.

The redirect service follows the phone (#247): a new URL (rotate, a move to another device) is
handed over again, a new MAC address replaces the old one there, and a model of a vendor with
another service takes the phone off the old one. The phone's change stands when the service cannot
be told; the answer has `redirect_error` and the audit log `phone.redirect_failed`. A delete takes
the phone off the service first and is refused with `redirect_failed` when that fails, unless
`keep_redirect=true` is given for an account that is gone. When the phone is off the service but
its delete then fails (the database went away), the phone stays, is written down as not
redirected, and the delete answers 409 `phone_delete_redirect_removed` (audit
`phone.delete_failed`, which names the service and never the provisioning URL). The phone's page
then offers **Send through the redirect service** again, which assigns it from the phone as it is
now (`POST /api/phones/{id}/redirect`); deleting it again needs no warning.

Snom's SRAPS has a REST API with Hawk authentication, but its reference is inside the SRAPS portal
behind a sign-in (Snom's wiki page "REST API" points there). An open-source gateway (Nethesis
Falconieri, AGPL-3.0) talks to it through the same protocol as Gigaset's Grape, which shows the
calls exist, but no public document describes them, so NeoPBX has no client yet; `snom-sraps`
answers `redirect_not_available` (#222).

## The API

Permissions: `device.view` and `device.edit` (docs/accounts.md: "See phones and other devices",
"Add, change, provision and restart devices"); the provisioning settings need `server.config` and,
for a browser session, a step-up. The phone's URL and QR code, and a new URL, need a step-up too
for a browser session; an API token with `device.edit` gets them without (decision P26). So do the
changes that put a SIP password into what the MAC path can hand out (#579): a new phone with a
device (`device_id` or `new_device`), moving a phone to another device, opening its window by hand,
the redirect service, which opens the window too, and another MAC address of a phone that is at the
service. Taking a phone off the service needs none.
No new permission names were needed.

| Route | What it does |
|---|---|
| `GET /provisioning/{id}/{token}/{file}`, `GET /provisioning/mac/{file}` | What phones fetch; no sign-in |
| `GET /api/provisioning/vendors`, `/models`, `/models/{id}` | The catalog with capabilities |
| `GET`, `PATCH /api/provisioning/settings` | Base URL, SIP host, the transport of new phones, TLS, first contact, window, certificates, resync, PnP, the Yealink RPS account |
| `GET /api/desk-phones` | Every desk phone, provisioned or set up by hand, with its registration |
| `GET /api/devices/{id}/sip` | What to type into a phone set up by hand, without the password |
| `GET /api/phones`, `POST /api/phones`, `GET`, `PATCH`, `DELETE /api/phones/{id}` | Phones: MAC, model, device, keys, own settings. `can_edit` says whether the person's `device.edit` permission covers this phone. |
| `PUT`, `DELETE /api/phones/{id}/handsets/{slot}` | Assign or remove a handset's extension |
| `GET /api/phones/{id}/provisioning`, `/provisioning/qr`, `POST .../rotate`, `POST .../window` | The URL, the QR code, a new URL, the window |
| `POST /api/phones/{id}/provisioning/reset-certificate` | Clear the certificate requirement learned for one phone. The phone's `can_reset_certificate` says whether the person can do this. |
| `GET /api/phones/{id}/config` | The files the phone gets next, passwords and the URL's token replaced, with warnings |
| `POST /api/phones/{id}/resync`, `/reboot` | SIP NOTIFY through Asterisk |
| `POST`, `DELETE /api/phones/{id}/redirect` | The vendor's redirect service |
| `GET /api/phones/{id}/fetches`, `GET /api/provisioning/fetches` | The fetch log |
| `GET /api/provisioning/discovered` | Phones that asked over SIP PnP (system roles) |

When editing or deleting a phone (`PATCH`, `DELETE`), assigning or removing a handset (`PUT`,
`DELETE`), or resetting the phone's certificate requirement (`POST .../reset-certificate`), send the
phone's `updated_at` from the form you opened in `If-Match`. If the phone has changed, the server
returns 412 `changed_meanwhile` without saving. Load the phone again before retrying. The console
sends this header. A delete checks it before contacting the vendor. API clients that omit it
keep their previous behavior.

A phone uses a device of the kind desk phone, adapter or SIP; a web caller or app device is
refused (`device_kind`, #468), because its credentials end after 12 hours and a second endpoint
would share its SIP identity.

`POST /api/phones` with `new_device` (`extension_id`, `name`) makes the phone's desk phone device in
the same request, in place of `device_id` (#469): the device's SIP password goes to the phone only,
but the phone's open window lets the MAC path hand out its files, so a browser session steps up
first like for any phone with a device (#579), and a phone that is refused (a MAC address that is taken, say) takes the
device with it (`device.created`, then `device.deleted` with the reason `phone_refused`). The
console's "Make a new desk phone device" uses it.

Every change writes an audit entry: `phone.created`, `phone.updated`, `phone.deleted`,
`phone.url_rotated`, `phone.window_opened`, `phone.certificate_reset`, `phone.resynced`, `phone.rebooted`,
`phone.redirect_set`, `phone.redirect_removed`, `phone.redirect_failed`, `phone.secrets_viewed`,
`provisioning.settings_changed`. The command line has them as `neopbx phones ...`.

## The store

`provisioning/dbstore` implements `provisioning.Store` on the server's database (migration
`provisioning`); `serve.go` hands it to the console, and `console.New` makes one when a test gives
none. `provisioning.MemoryStore` stays for the engine's own tests.

| Call | How |
|---|---|
| `Phone`, `PhoneByMAC`, `Phones` | the `phones` table joined to the device and its extension for the department, the device's name and the extension's number and name; ordered by MAC address |
| `CreatePhone`, `UpdatePhone`, `DeletePhone` | in a transaction that names `ErrMACTaken`, `ErrDeviceTaken` and a missing device; unique indexes hold the rule against a race. `UpdatePhone` never writes the last fetch, but clears it with another MAC address, which is another phone |
| `RecordPhoneFetch` | called once the phone has the file, so not for a `HEAD` or a broken connection; one transaction (`FOR UPDATE` on PostgreSQL) that reads the known addresses and writes them with the last fetch, nothing else |
| `SetWaiting`, `Fetched`, `NoteHosts` | write since when a base waits, unless it fetched in between; list the phones that fetched with the authorities and hosts they took; note the hosts of a phone that fetched before the server remembered them |
| `SetWindow` | writes the window and the address it is bound to, nothing else |
| `Device` | core calling's device with its SIP password unsealed, the extension's name and number, the language of its person, enabled only when device and extension are, and the device's keys |
| `RecordFetch`, `Fetches` | the `phone_fetches` table, newest first; a deleted phone's lines stay without the phone. The housekeeping rule `phone fetch log` deletes lines after 30 days |

The `phones` table:

| Column | Type | Notes |
|---|---|---|
| `id` | integer key | the id in the URL |
| `mac` | text, unique | 12 lowercase hex digits |
| `model` | text | catalog id |
| `device_id` | integer, nullable, unique, references `devices` on delete set null | |
| `keys`, `settings` | text (JSON) | `[]Key`, `PhoneSettings` |
| `token_generation` | integer | the token itself is not stored |
| `window_until`, `window_address` | time, nullable; text | the window, and the address a short window is bound to |
| `known_addresses` | text (JSON) | at most eight |
| `admin_password` | text | sealed with the server's secret (purpose `neopbx phone admin passwords`); a Mitel phone and a Snom C520 or C620 take its first 15 characters, which the console shows |
| `redirect` | text | `yealink-rps`, `snom-sraps` or empty |
| `last_fetch_at`, `last_fetch_address`, `last_fetch_user_agent`, `last_fetch_firmware` | time, text | empty again with another MAC address, but for the user agent: without a time it marks that phone |
| `last_fetch_authorities` | text | the SHA-256 of the authorities the phone holds after its last fetch, separated by spaces; `unchecked` for a model whose file turned the check off, `checked` next to them for an Algo unit whose check is on |
| `last_fetch_hosts` | text | the hosts the phone's files named that it reaches over TLS, separated by spaces |
| `last_fetch_config`, `config_waiting_since` | text; time, nullable | the mark of the configuration a DECT base took, and since when it is another one; it starts with `own-folder` for a phone whose file keeps it to its own folder ([The MAC path](#the-mac-path)) |
| `created_at`, `updated_at` | time | |

The department of a phone is its device's; a phone without a device belongs to none and only system
roles reach it.

## The console

`/admin/devices` (Desk phones, `device.view`) has four tabs in the address (`?tab=`):

- **Phones**: every desk phone, from `GET /api/desk-phones`: the phones NeoPBX provisions
  (`setup: automatic`) and the desk phones set up by hand (`setup: manual`), in one list ordered by
  extension number. A phone set up by hand is a device of kind `desk_phone` or `adapter` that no
  provisioned phone uses, so a desk phone device someone added on a person's page is in the list
  without anything else done; a softphone (`sip`), the web caller and the apps are not desk phones.
  Each row says the phone (the model and MAC address, or the device's name), whose it is (the
  extension), how it is set up and whether it is registered now (as on a person's page; unknown
  without a link to Asterisk). The search finds a MAC address in any form, an extension's number or
  name, a device name or a model; one filter shows the phones of one way of setting up or of one
  vendor (`?setup=`, `?vendor=`). The permission reaches a phone by its device's department, a
  provisioned phone without a device only from a system role. A click opens the phone's page, or the
  by-hand page of a phone set up by hand. With no phone at all the list says to add the first one,
  with the button.
- **Add phone** (`device.edit`) opens a sheet for any phone: vendor and model with the model's
  capabilities, the MAC address typed, pasted or from a barcode scanner (the address is read out of
  what the scanner sends, such as `MAC: 00-04-13-...`), and the extension: one of its desk phone
  devices or a new desk phone device made for it. **Another phone** as the vendor is any phone
  NeoPBX does not provision: the sheet asks only for the extension and a name, makes a desk phone
  device (`POST /api/devices`, a step-up for a browser session as on a person's page) and opens the
  by-hand page with the new password shown this once.
- **Supported phones**: per vendor the device certificate check, the redirect service, SIP PnP, the
  documents, what a real phone still has to confirm (the vendor's `unconfirmed` codes in
  `vendor.json`, each a sentence in every language; `provisioning.UnconfirmedCodes` lists the codes
  and the catalog refuses others), and the models with the firmware line their files are written
  for, lines, keys, expansion modules, codecs, TLS versions and SRTP. A model a real phone was
  tested on says Tested after its name.
- **Fetch log**: every request with its answer and reason in words.
- **Provisioning settings** (`server.config`): the address for phones and the DHCP option 66 address,
  the SIP host, the transport of new phones and TLS, the first-contact rule and the window, device
  certificates, the resync interval, SIP PnP, what an extension key does during a call, log servers
  outside the network and the Yealink RPS account; one save with a step-up, and a warning when phones
  came through an untrusted proxy.
- **Found on the network** (`device.view` in every department): the phones that asked over SIP PnP,
  with Add phone, which opens the add sheet with the model and MAC address filled in.

`/admin/devices/phones/by-hand/<device id>` (`device.view`) names under its title whose phone it is
(the extension) and whether it is registered now, kept current by the `device.registration` events,
and shows what to type into a phone set up by hand, each with Copy: the server, the port of the device's transport, the transport, the user name
(also the authentication name) from `GET /api/devices/{id}/sip`, and the password only after **Show
password** (`device.edit`, a step-up, audited as `device.password_revealed`, the same route as on a
person's page and in the provisioning dialog), counted as below. NeoPBX's devices register at the server directly, so there is no outbound proxy to
give. For a model NeoPBX knows, **Set up automatically** takes the model and the MAC address and
makes a provisioned phone on the same device (`POST /api/phones` with `device_id`): the extension,
the device's keys and its history stay. When the model holds fewer keys than the device has, the
page says before the switch which keys will not show on the phone (by position and label); the
phone's Edit sheet says the same for a model change. A device that a provisioned phone uses links to that
phone's page instead. The command line has the same: `neopbx phones list`, `neopbx devices create
--kind desk_phone`, `neopbx phones sip <device id>`, `neopbx devices password <device id>`.

`/admin/devices/phones/<id>` shows the phone's facts, **Set up by hand** (the by-hand page of its
device), Resync (the primary), **Show URL and QR code** (a step-up,
audited), Edit, Reboot, Open the window, Get a new URL, the redirect service, the keys it gets with a
link to the device's keys page (`/admin/devices/<id>/keys`), the preview of its next files, its fetch log
and Delete. The seed (`cmd/devseed`, step `phones`) gives Fernhill IT four phones, one per vendor,
and a fetch log.

A maker without tones for the phone's country, a phone with none of its device's codecs, and a phone
that cannot check the server or refuses it show as a warning under the phone in the list and on its page
(`warnings` of `GET /api/desk-phones` and `GET /api/phones/{id}`) in the reader's language.
The tones' country is a choice in the phone's sheet. The preview of a phone's files translates its
warnings about tones and codecs; the drivers' other warnings are in English.

Where the browser reads barcodes (Chromium on Android, ChromeOS and macOS), the add sheet scans the
MAC address off the phone's label with the camera; elsewhere the button is not there.

**More settings** in the phone's sheet holds the phone book, firmware, log server, VLAN priority,
LLDP, paging groups and what an extension key does during a call. It shows what the model's files
carry: `settings` of the model, which the server finds out by writing the files with and without each
setting (`Service.Carries`). The console leaves out auto answer, which the API takes.

## Firmware and log servers

A phone runs what its firmware address serves and sends its log, with the numbers it calls, to its
log server. Both are set with `device.edit` in the phone's department, and `phone.updated` in the
audit log names the old and the new target.

- The firmware address is on this server (the hosts of the address for phones and the SIP host), or
  https on a download server of the phone's maker (`firmware_hosts` in `vendor.json`:
  `downloads.snom.com`, `firmware.grandstream.com`; the other makers name none) or on a host of
  `firmware_hosts` in the provisioning settings (`server.config`, empty by default). It holds no
  login, and an address inside its query is held to the same rule. Otherwise the API answers 400
  `firmware_address`.
- The log server is inside the server's networks: a private address, one of the local networks of the
  network settings, or this server. A name is looked up when it is saved and again for every file,
  and every address of it has to be inside. The file holds the address, not the name, so a log server
  over TLS needs a certificate that names its address, or `syslog_outside`. Otherwise the API answers 400 `syslog_address`. `syslog_outside` in the provisioning
  settings (`server.config`, off by default) allows others.
- A target that is saved but not allowed now stays out of the file, and the preview says so.
- Without a log server, and without a phonebook to load, the file switches it off, so one removed here does not
  live on in the phone, and one typed on the phone itself is gone after the next fetch. Each maker's
  file says it with the value its guide gives as the default (Yealink `static.syslog.enable = 0`,
  `remote_phonebook.data.1.url = %NULL%` and `features.remote_phonebook.enable = 0`; Snom an empty
  `syslog_server`, on the C620 and C520 `log.syslog_enable = 0`; Grandstream the level None and the
  download mode Disabled; Mitel `0.0.0.0`; Algo `log.method = local`; Avaya, Cisco, Mediatrix and
  Panasonic an empty server). A log server whose name has no address at that moment is left out
  instead, so the phone keeps the one it has.

## The phonebook

The files of Yealink, Grandstream, Snom, Mitel and AudioCodes phones name `phonebook.xml` in the phone's
own folder (`/provisioning/<id>/<token>/phonebook.xml`, `provisioning/phonebook.go`; `.csv` for Mitel and
`.txt` for AudioCodes), and the server writes it in the maker's format. What is in it:
[phonebook.md](phonebook.md#on-desk-phones).

| Phones | Setting | Format | Entries | Source |
|---|---|---|---|---|
| Yealink | `remote_phonebook.data.1.url` | `YealinkIPPhoneDirectory` | 2000 | Administrator's Guides |
| Grandstream | `phonebook.download.server` | `AddressBook` | 2000 | GXP Series XML Phonebook Guide |
| Snom desk phones with firmware 10.1.178.0 or newer; not the D120, D305, D345, D375, D725, D745 and D765, whose last firmware is older | `extdir_url`, `extdir_name`, `extdir_interval` | `tbook` 2.0 | 1000 | Snom Service Hub, Remote XML Directory |
| Mitel 6800 and 6900 | `directory 1`, `directory 1 name`, `directory 1 enabled` | CSV with 17 fields, then the numbers | 2000 | Administrator Guide 6.4 SP3, CSV-based directories |
| AudioCodes 400HD | `provisioning/corporate_directory_uri`, `lync/corporate_directory/enabled` | name, office, home, mobile | 700 | 400HD Series Administrator's Manual, 6.1.2 |

- A Yealink phone gets an address of its own for each person, `phonebook-<extension>-<account>-<department>.xml`,
  so after a login or another person on the extension it loads another list. The server ignores the ids
  and answers the list of now. While the phone may show nothing (a shared phone nobody is logged in at, an
  account that is off) its file switches the remote phonebook off. Desk phones of firmware 83 to 86 also load
  it again whenever somebody opens it (`features.remote_phonebook.enter_update_enable`); the DECT and Android
  guides name no such setting.
- A Grandstream phone copies the list into its own contacts, where only the next load replaces it. Its file
  names the folder, the phone adds `phonebook.xml` itself, and while it may show nothing it gets an empty list.
- A Snom phone copies the list into its own directory too, so it is treated the same: one address, and an
  empty list while it may show nothing. The list says `complete="true"`, the only way an entry goes from the
  phone, so entries somebody typed in at the phone go as well. Snom phones ask with POST, which the server
  takes for this file alone. Snom advises a restart of the phone after its first file with these settings.
- A Mitel phone gets an address of its own for each person, as a Yealink phone does, and none while it may
  show nothing. It loads the list with its files: at a start, at the daily check and after a `check-sync`.
- An AudioCodes phone gets the same, but a shared one loads none: its manual names no NOTIFY, so nobody could
  tell it of a logout. It loads the list at a start and by its own polling. A second number of a kind takes a
  line of its own.
- Mitel and AudioCodes name no way to write a comma in a field, so commas and quotation marks become spaces.
- The request passes every check of a file with a password: the token of the phone's URL, HTTPS, the
  model and the MAC address of the user agent, the device certificate, and the first-contact rules. A
  new URL for the phone ends the old address of the phonebook too. There is no phonebook on the MAC
  path. A request with the right token that names another model or MAC address, or shows the maker's certificate
  of another phone or an expired one, counts towards the lockout of its address as for every file; one with
  another program or without the maker's certificate does not, because phones may load the phonebook that way.
- A phone loads it at most ten times a minute, then the answer is 429. The limit of the address
  counts as for every file.
- The audit log (`phone.config_fetched` with the file) has an entry when another list went out, or the
  same to another address or program, and the fetch log (reason `phonebook`) one more an hour. It does not change what the phone's page shows as its last fetch.
- Phones ask again every six hours, shared phones as often as the maker allows: Yealink every hour,
  Grandstream every five minutes, its GXV33xx every two hours, Snom every hour. What a phone loaded stays on it until then.
- The job `shared-phones` tells a phone to fetch its files after a login or logout, and within a minute after a
  change of its extension (another person, another department, turned off).
- `phonebook` in the provisioning settings (**Phones load the phonebook**) turns it on
  and off: on for a new server, off on one from before (migration 0126). A phone with a phonebook address of its own keeps that one, and door stations get none.
- Not confirmed on a real Snom, Mitel or AudioCodes phone: all of the above, that Mitel and AudioCodes take an
  HTTPS address where their examples show TFTP and a file name, and that a Snom phone loads the list again when its
  files change.
- Not confirmed on a real phone: that Yealink and Grandstream phones ask for the phonebook with the
  same user agent as for their files, and whether a phone reloads it at once when its files change. If a Grandstream
  phone does not, a shared one shows the last person's list for up to five minutes after a logout.

## Phones found on the network

`GET /api/provisioning/discovered` lists who sent a SIP PnP SUBSCRIBE in the last 24 hours. Anyone on
the network can send one with any MAC address, so the list is a hint and gives nothing away: no phone
is made of it, and the MAC path answers 404 until an admin adds the phone. It lives in memory, holds
500 phones and 16 per sender, and when it is full the sender with the most entries loses its oldest.
When every sender holds one entry, the 250 that were there first stay and the oldest of the others
goes, so a new phone is listed also while made-up ones fill the list. A phone that answered
the NOTIFY with its provisioning address is there for certain: it stays for ten minutes whatever else
arrives, and made-up ones only push out those that never answered. What a phone says about itself
is cut to 64 printable characters. Turning SIP PnP off empties the list. Only senders in the server's
networks (private addresses and the local networks of the network settings) are listed and answered,
20 times a minute each and 1,200 times in all.

`pnp_state` in the settings says what the listener does: `off`, `starting`, `listening` or `blocked`.
It is blocked while another program holds UDP port 5060. Asterisk does so on the same host, as in the
standard installation, because it opens the port without address reuse (#226). DHCP option 66 works
there.

## Keys

A change of a device's keys (`PUT /api/devices/{id}/keys`) sends the phone of the device the
check-sync NOTIFY, with `phone.resynced` and `keys_changed` in the audit log. It opens no window: the
device's own person may change their keys without `device.edit`. The phone is answered at the addresses
it fetched from before. A model without keys, such as a DECT base, is not told.

`key_transfer` (`blind`, `attended`) is what a BLF or speed dial key does during a call, in the
provisioning settings for every phone and in a phone's own settings. Empty writes nothing and leaves
it to the phone. NeoPBX writes it as `transfer.dsskey_deal_type` (Yealink), `quick_transfer` (Snom)
and `call.transfer.modeViaVpk` or `P8390` (Grandstream).

### The do not disturb button

Turned on at the phone itself, do not disturb makes the phone turn calls away, and the phone dials
the code of `status.dnd`, so the person's status says it everywhere. Turned off there, it dials the
code of `status.available`. When one of the two codes is off, the files say that there is none.
A changed code reaches a phone at its next fetch, as with status keys.

| Phones | Settings | Source |
|---|---|---|
| Yealink desk phones | `features.dnd.on_code`, `features.dnd.off_code` | Administrator's Guides V83.10, V86.60 and V86.11, and V80.14 for the T56A and T58V |
| Yealink DECT bases | `account.X.dnd.on_code`, `account.X.dnd.off_code`, by handset | Administrator's Guide for DECT IP Phones V85.30, and that of the W80 |
| Grandstream GRP, GXP21xx, GXV, WP816, WP820, WP826, WP836, WP856, GAC2570 | `account.N.featureCodes.dndOn`, `dndOff` | config-template-12022026.zip, and the administration guides of the GRP261x and GXP21xx |
| Snom desk phones | `dnd_on_code`, `dnd_off_code` | Snom Service Hub, the page of each setting |
| Snom C520 and C620 | `sip_account.x.access_code_dnd_on`, `access_code_dnd_off` | the Administrator and Provisioning Manual of each |
| ALE M3, M5, M7 | `TelephonyDndOnCode`, `TelephonyDndOffCode` | Deployment Guide with Open SIP PBXs, 2020 July V1, which names them without describing them |

A Grandstream phone uses these codes only with **Enable Local Call Features** off
(`featureCodes.callFeatures`), so the files switch it off while there are codes. The phone's own star
codes, such as `*72`, then go to NeoPBX as dialled.

Not built, after the makers' own guides:

- Panasonic, Mitel and AudioCodes tell the server by a SIP subscription (`as-feature-event`, or
  BroadSoft's feature key synchronization), which NeoPBX does not answer. Mitel's `dnd key mode` only
  says which accounts the key is for.
- Cisco's `DND_Act_Code` is a code that the ATA itself takes from an analog phone. It has no button.
- Fanvil's manuals name the codes on the web page (**Use Feature Code**), but no guide gives their
  names in the configuration file.
- Auerswald's guide describes the button as the phone's own, with no code.

None of this was tried on a real phone. When the status changes elsewhere, the phone's own do not
disturb stays as it is: turned on at the phone, it is turned off there.

## Adding a vendor

A vendor is data, templates and a small driver:

1. `vendors/<id>/vendor.json`: `id`, `name`, `sources` (title, version, URL of every document used),
   `client_ca` (PEM files in `ca/` with a `SOURCE.md`, or empty), `check_sync` (the Event headers of
   resync and reboot), `redirect`, `pnp`, `maps` (`language` and `tones` where the vendor documents their codes; time zones and
   codecs as the vendor needs) and `models` with `id` (`<vendor>-<model>`), `name`, `family`,
   `user_agent_model`, `lines`, `line_keys`, `expansion` (`name`, `modules`, `keys`, `first_index`
   for vendors that number every key in one range), `codecs`, `tls_versions`, `srtp`, `vars`,
   `firmware` (the firmware line the files are written for) and `tested_firmware` (set only after
   a real phone of the model was provisioned, registered and called). `LoadCatalog` refuses unknown
   fields, a model without its capabilities and a firmware line without its file.
   `vendors/<id>/firmware/<line>.json` has the line's `name`, its `sources` and the sorted
   `settings` the vendor's parameter reference documents for it. The vendor's own test file
   registers a reader of its files' setting names (`readsFirmwareSettings`), so the settings check
   covers its models.
2. Templates `vendors/<id>/*.tmpl` for the configuration files, the bootstrap file of the MAC path
   and the placeholders. Every value goes through the vendor's escaping function (`v` for line
   formats, `x` for XML). Name the document's chapter next to each parameter that is not obvious.
3. `<id>.go`: a driver built on `newTemplateDriver` that registers itself in `driverMakers`, with
   `Files` (names and order), `PhoneURL`, `BootstrapFile`, `ParseUserAgent` and the view function
   that maps the profile with the vendor's maps and `placeKeys`. With a file on the MAC path, a line in
   `macPathUseOf` after what the documents say a phone does when it is refused there, and a phone in
   `macPathPhones` of its test.
4. When its resync events differ from `check-sync;reboot=false` and `check-sync;reboot=true`, a
   section in astconf's `pjsip_notify.conf` and a line in `notifyTypes`.
5. Goldens for every model (`go test ./provisioning/ -run Golden -update` finds the vendor in the
   catalog), reviewed line by line against the vendor's parameter reference; `go run ./cmd/phonedocs`
   for its models file `docs/provisioning/<vendor>.md`; a
   model change test; the injection test, which the vendor's test file joins with
   `checksInjection` (a model, a reader of its files, the fields it leaves out); a fake phone that
   provisions, registers and calls through Asterisk in `<vendor>_calls_test.go` with the build tag
   `calls` (the helpers are in `e2e_calls_test.go`).

## Tests

```sh
cd neopbx-server
go test ./provisioning/...                                # engine, goldens, handler rules, RPS, PnP, the store
go test . -run 'Phones|PortCheck'                         # the phones' listeners
go test ./provisioning/ -run Golden -update               # after a deliberate change; review the diff
go test ./console/ -run 'Phone'                           # the routes through the whole pipeline
go test -tags calls ./provisioning/...                    # fake phones against Asterisk (docs/call-tests.md)
cd ../web-ui && npx vitest run tests/unit/phones && npx playwright test e2e/phones   # console (docs/test-stack.md)
```

`go test -tags calls ./provisioning/dbstore/` provisions a Snom D385 from the database through
`provisioning.PhoneServer` on the sandbox's address: the device and its SIP password come from core
calling's store, the phone sends a device certificate from a test CA that stands in for Snom's, gets
its bootstrap and own file, registers and calls with audio both ways, and a resync opens a short
window for the address Asterisk has its registration from before the NOTIFY makes it fetch again.
A certificate for another MAC address, and none under `require`, are refused and logged.

The end-to-end tests of package `provisioning` run a provisioning server over TLS that asks for
client certificates, in the sandbox next to NeoPBX's Asterisk. A fake Snom D385 with a certificate from a test CA standing in
for Snom's takes the DHCP option 66 way (`snomD385.htm`, `snomD385-<MAC>.htm`, its own file),
registers with the user and password from its file, calls another phone with audio both ways, gets
the check-sync and reboot NOTIFYs through Asterisk, and fetches again. A fake Yealink T54W asks for
its boot file (404), its common file and its MAC file in that order, registers and calls. A fake Grandstream GRP2624 takes its HTTPS bootstrap, probes the absent
binary file and registers with the XML account. A fake Fanvil X303 takes the device text file
from its own URL and registers on the transport set by the test. A
certificate of another MAC is refused over the same TLS. Real phones are the owner's acceptance
step.
