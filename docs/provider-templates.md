# SIP provider templates

The `providers` package embeds product templates. `List("DE")` returns the German
catalog in ID order. `List("")` returns the whole catalog. `Get(id)` looks up a
product by its unique ID. Each call returns its own copy.

The package exposes the catalog and converts account inputs to the fields in
`astconf.Trunk` and the engine's `Profile`. Conversion also returns the
documented settings that still cannot be applied. Trunks are made from the
catalog through `POST /api/trunks` (docs/calling.md) and the console's Add trunk
sheet (docs/trunks-and-call-rules.md).

## File format

Each product occupies `neopbx-server/providers/templates/<country>/<id>.json`.
Use a lowercase directory such as `de` and the uppercase ISO 3166-1 alpha-2
code `DE` inside the file. The
[JSON Schema](../neopbx-server/providers/template.schema.json) describes format
1. The loader also checks rules that depend on multiple fields, such as whether
the recommended transport is offered and whether a citation names a source.

| Product field | Meaning |
|---|---|
| `format` | Schema version. Use `1`. |
| `id`, `country` | A stable, globally unique product ID and the country where the provider sells this setup. IDs use lowercase letters, digits and hyphens. |
| `provider`, `product` | The provider and product names an administrator sees. |
| `aliases` | Other names people know the provider or the product by ("Telekom", "QSC", "Unitymedia", "MagentaZuhause"). The console's search finds the template by them. An alias names one provider of its country and is no other provider's name; the templates of one provider may share it. |
| `sources` | Public provider documentation. Each entry has a `url` and the `read_date` in YYYY-MM-DD format. |
| `variants` | Connection choices for this product. The first is the default. Each variant has its own `id`, settings and citations. |

| Variant field | Meaning |
|---|---|
| `label_key` | The variant in plain words for the console's choice, a key of `providers.variants.*` (encrypted, unencrypted, fixed address, ...). Variants of the same mode need one, each a different one. |
| `mode` | `register` uses SIP registration. `address` uses a known peer. |
| `login_per_number` | Every number of the account registers by itself (consumer and small-office lines, AGFEO's "MSN" accounts). A line then carries one number; see [Accounts with one login per number](#accounts-with-one-login-per-number). |
| `login_per_block` | Every block of numbers of the account registers by itself with a login of its own (Plusnet IPfonie Extended). A line then carries one block; the login field carries `per_number`. See [Accounts with one login per block](#accounts-with-one-login-per-block). |
| `registrar`, `peer` | Service address for the matching mode. Set a published `host` (a host name, an IPv4 address or an IPv6 address without brackets) or name the administrator's `input` field. `dns` values are `address` for direct address records, `srv`, `naptr_srv` for NAPTR then SRV, and `via_proxy` when the service name is a SIP domain reached through the outbound proxy. |
| `outbound_proxy` | A separate signaling destination, using the same address fields. |
| `match` | Additional inbound peers. Each entry is a hostname, IP address or CIDR range. |
| `transports` | One entry per offered `protocol` (`udp`, `tcp`, `tls`). `port` and `alternate_ports` describe the service ports. `host` can override the service host. `proxy_port` is the proxy port. `use_outbound_proxy` can turn off the shared proxy for one transport. `scheme` records a SIP URI scheme when specified. |
| `transports[].srtp` | Media encryption for that transport. `mode` is `none`, `optional` or `required`. Set `keying` to `sdes` when the provider specifies SDES. |
| `recommended_transport` | The provider's preferred transport for this variant, when published. |
| `auth` | Bindings for `username`, `auth_username`, `from_user`, `from_domain`, `contact_user`, `client_domain` and `server_user`. `saved_contact_user` is the contact user of lines saved before the variant took its registration user from the main number (easybell's `separate-auth`, migration 0106): such a line keeps the registration user it was saved with and this contact. The client domain goes in the REGISTER identity and the server user goes in the REGISTER Request-URI. `client_port` sets an explicit port in the REGISTER identity. `realm` is the documented digest realm. |
| `caller_id` | Entries identify the `header` (`from`, `pai` or `ppi`), its accepted number `formats`, optional `purpose` (display, network or either) and optional `use` (required, preferred or accepted). |
| `clir` | Outbound caller ID suppression. `privacy` is the Privacy header value. `anonymous_from` says whether the From URI is anonymous. `notes` carries conditions in plain words. |
| `foreign_numbers` | What the provider says about numbers that are not the line's (CLIP no screening). `always` when every line has it without ordering, `diversion` when a forwarded call names the line's number in Diversion, `display` when From must keep the line's own user and the provider reads the number from From's display name, P-Preferred-Identity or P-Asserted-Identity (easybell). A new line of an `always` template has its switch on ([calling.md](calling.md#what-a-forwarded-call-shows)). |
| `inbound` | Where the provider delivers the called number. Set `source` to `request_uri`, `to` or `header`. Set `header` to the SIP header name when using that source. `format` describes its number format. |
| `dial_formats` | Accepted number formats for regular outbound destinations. List emergency or service short codes separately. |
| `emergency` | Published `numbers`, whether location or registration is required, and `notes` about location, callback identity or dialing. |
| `media` | Asterisk-style `codecs` in the provider's order. `codec_order` is `preferred` for an explicit preference or `listed` for a published list without a stated preference. A provider that publishes no codecs leaves both out and lists `/media/codecs` in `unknown`; the line then offers A-law and µ-law, as a generic trunk does. `g722`, `opus` and `t38` are capabilities. `dtmf` is the PJSIP mode. RFC 2833 and RFC 4733 RTP telephone events use `rfc4733`. |
| `registration` | REGISTER method (`rfc3261`, or `rfc6140` for one REGISTER for the whole block of numbers), requested `expiry_seconds`, and documented `min_seconds` and `max_seconds`. |
| `keep_alive` | `method` is `options` for SIP OPTIONS, `crlf`, `stun` or `none`. Use `seconds` for a stated interval and `min_seconds` for a lower bound. |
| `session_timers` | Asterisk's SIP session timer `mode`, minimum `min_seconds` and requested `interval_seconds`. |
| `limits` | `multiple_registrations` and `multiple_channels` say whether the account can have more than one. `max_registrations` and `max_channels` hold published caps. Use `notes` for plan-dependent limits and exceptions. |
| `nat` | `force_rport`, `rewrite_contact`, `symmetric_rtp` and plain-language `notes`. |
| `quirks` | Short English sentences about settings that need more context, for whoever maintains the template. The console does not show them, nor the `notes` of the other fields. |
| `hints` | What a person adding the line has to know or do, shown in the Add trunk sheet in their language. Each entry names a `text` and, where it has placeholders, its `values`; see [Hints](#hints). |
| `fields` | The account inputs. Each entry has a field `id`, a translation `label_key` and a `required` flag. The IDs are `login`, `auth_login`, `password`, `numbers`, `domain`, `host` and `proxy`. `per_number` marks a value the provider hands out for each number (each number's own password) or each block (its own login), only in a variant with `login_per_number` or `login_per_block`. Only `proxy` for the outbound proxy may be optional; left empty, requests go to the registrar itself. |
| `citations` | Maps variant-relative JSON paths to one or more URLs from `sources`. A path can cover a whole group when its sources support every value in that group. Use individual paths when different values come from different sources. The variant ID, field definitions, citations and unknown list are catalog metadata. |
| `unknown` | Variant-relative paths for omitted settings that the sources did not establish. For example, `/media/opus` means the sources did not establish Opus support. An explicit `false` records a documented negative. |

A binding sets exactly one of `input` and `literal`. The inputs for SIP users
are `login`, `auth_login` and `primary_number`. Domain bindings use `domain`
or `service_host`. The service host comes from the chosen registrar or peer
and any transport override. The primary number is the first entered number. Its
binding can set `format` to `e164` (leading `+`), `e164_no_plus` (country code
without `+`), `international_00` (international access prefix `00`) or
`national` (with the national prefix, `030...`, by the number plan of the
template's country; the loader refuses it for a country without one). Other
number format fields also accept `national` (including the national prefix)
and `subscriber` (local number without the area code).

## Hints

A hint is one of a fixed set of sentences, so one translation serves every template:

```json
"hints": [
  { "text": "alg_off" },
  { "text": "firewall", "values": { "addresses": "192.0.2.0/24", "ports": "UDP 5060, UDP 10000–20000" } }
]
```

The texts are `server.provider_hints.<text>` in the language files, the set with its values is
`hintValues` in `providers/hints.go`, and the loader refuses a hint that is not in it. Values read
the same in every language: addresses, ports, an example login, or the provider's own word for a
menu or an option.

Give a hint only for something the person has to do (order, switch on, open in the firewall) or
look up (where the login is, what it looks like). A protocol detail the template already sets
belongs in `quirks`. What the provider says about emergency calls always gets a hint, also when the
server already does it. A new sentence needs its row in `hintValues` and its text in all 26 language
files.

## Add a product

1. Read the provider's specification or official setup guide. Check that the
   page names the product and connection mode.
2. Copy the shape of an existing variant. Use the actual provider data and
   cite it. Use an input binding for a setting the provider assigns per
   account. Leave out settings the sources do not publish and list their paths
   in `unknown`. Keep credentials and assigned phone numbers out of the file.
3. Save the file in the corresponding country directory. Set stable product
   and variant IDs and label keys for the required account inputs.
4. From `neopbx-server`, run `go run ./cmd/repotool provider-docs --write`,
   then `go test ./providers` and `go vet ./providers`. Every embedded file
   goes through the schema and the catalog checks. The conversion tests use
   example values and check each variant and transport with
   `astconf.Validate`.
5. When the provider names no transport and its host publishes no NAPTR or
   SRV records, SIP goes over UDP to port 5060 (RFC 3263): use `udp` and
   say so in a quirk with the day of the DNS lookup. A published host that
   does not resolve is a finding for a quirk, never a value.
6. A product whose public material does not give at least the address to
   register at or to peer with, the authentication mapping and the transport
   gets no template: add a row under [Products without a
   template](#products-without-a-template) that says what the material
   establishes and what is missing. A wrong template is worse than none.

### What the checks hold

The loader refuses a catalogue where:

- two templates of a country are the same provider and product (compared
  without case, accents and extra spaces);
- an alias names two providers of a country, is another provider's name, or
  repeats its own provider's name;
- a published host does not have the shape of one: a public IP address, or a
  DNS name of at least two labels whose last is letters, with no placeholder
  such as `xxxx.` where the provider hands out a host per account (that is a
  field), and no `.invalid`, `.local` or `.localhost` name;
- variants of the same mode have no plain words (`label_key`) to tell them
  apart.

The scheduled workflow "Provider sources" (`.github/workflows/provider-sources.yml`,
weekly and by hand) runs `go run ./cmd/repotool provider-sources`: it fetches
every source a template cites and fails, and opens an issue, when one is gone
(404 or 410, also after redirects, or a permanent redirect to a site's home
page). A page that moved for good and answers at its new address, and one that
refuses the check, is listed in the run's summary without failing it. Cite a
provider's own short link (Plusnet's `plusnet.de/go/...`) and not the address
it redirects to: the target of such a link carries a download token that
changes, the short link is the one the provider keeps working. A pull
request does not run it: the providers' web servers are not the change's.

## Products in the catalog

Each template file contains its technical sources and the date they were read. This list is
generated from the templates (`go run ./cmd/repotool provider-docs --write` in `neopbx-server`);
the providers package's tests fail when it is not what the templates say.

<!-- catalogue: generated by `go run ./cmd/repotool provider-docs --write`, do not edit -->

### Germany

79 products of 58 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| 1&1 | DSL and Glasfaser telephony | [`1und1-dsl`](../neopbx-server/providers/templates/de/1und1-dsl.json) | `registration` registers over TLS with SRTP, UDP, one login per number | 1und1, Einsundeins, 1&1 Telecom, 1&1 HomeServer |
| 1&1 Versatel | 1&1 Voice SIP | [`1und1-versatel-voice-sip`](../neopbx-server/providers/templates/de/1und1-versatel-voice-sip.json) | `registration` registers over UDP, TCP, TLS with SRTP | Versatel, 1und1 Versatel |
| autphone | aut-trunk | [`autphone-aut-trunk`](../neopbx-server/providers/templates/de/autphone-aut-trunk.json) | `registration` registers over UDP |  |
| Colt | SIP Trunking (VoIP Access) | [`colt-sip-trunking`](../neopbx-server/providers/templates/de/colt-sip-trunking.json) | `fixed-address` by address over UDP, TCP, TLS |  |
| COM-IN | Glasfaser SIP-Trunk | [`comin-sip-trunk`](../neopbx-server/providers/templates/de/comin-sip-trunk.json) | `registration` registers over UDP |  |
| DBN | SIP-Trunk and SIP user | [`dbn-sip-trunk`](../neopbx-server/providers/templates/de/dbn-sip-trunk.json) | `registration` registers over UDP, TCP, TLS | Das Bessere Netz |
| Deutsche GigaNetz | ProNet (SIP trunk) | [`deutsche-giganetz-pronet`](../neopbx-server/providers/templates/de/deutsche-giganetz-pronet.json) | `registration` registers over UDP, TCP | DGN |
| Deutsche Glasfaser | Glasfaser telephony for home customers | [`deutsche-glasfaser-privat`](../neopbx-server/providers/templates/de/deutsche-glasfaser-privat.json) | `registration` registers over UDP, TCP | DG |
| Deutsche Telekom | CompanyFlex SIP-Trunk | [`telekom-companyflex`](../neopbx-server/providers/templates/de/telekom-companyflex.json) | `registration` registers over TLS with SRTP, TCP | Telekom, T-Online |
| Deutsche Telekom | DeutschlandLAN SIP-Trunk | [`telekom-deutschlandlan`](../neopbx-server/providers/templates/de/telekom-deutschlandlan.json) | `registration` registers over TLS with SRTP, TCP; `bulk-registration` registers over TLS with SRTP, TCP; `fixed-ip` by address over TLS with SRTP, TCP | Telekom, T-Online |
| Deutsche Telekom | IP-based fixed line (MagentaZuhause) | [`telekom-ip-line`](../neopbx-server/providers/templates/de/telekom-ip-line.json) | `digest` registers over UDP, TCP, TLS with SRTP, one login per number | Telekom, T-Online, MagentaZuhause, Festnetz, Company Start, Company Pro |
| Deutsche Telekom | MagentaZuhause Regio | [`telekom-magentazuhause-regio`](../neopbx-server/providers/templates/de/telekom-magentazuhause-regio.json) | `registration` registers over UDP, one login per number | Telekom, T-Online, MZ Regio |
| DSLmobil | VoIP | [`dslmobil-voip`](../neopbx-server/providers/templates/de/dslmobil-voip.json) | `registration` registers over UDP, one login per number |  |
| dus.net | DUStel | [`dusnet-dustel`](../neopbx-server/providers/templates/de/dusnet-dustel.json) | `encrypted` registers over TLS with SRTP, one login per number; `registration` registers over UDP, TCP, one login per number |  |
| dus.net | DUStel business flex | [`dusnet-business-flex`](../neopbx-server/providers/templates/de/dusnet-business-flex.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP, TCP |  |
| easybell | Phone numbers (Call Voice, Call Easy) | [`easybell-telefonanschluss`](../neopbx-server/providers/templates/de/easybell-telefonanschluss.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP, TCP | Dstny |
| easybell | SIP-Trunk | [`easybell-sip-trunk`](../neopbx-server/providers/templates/de/easybell-sip-trunk.json) | `registration` registers over UDP, TCP, TLS with SRTP; `separate-auth` registers over UDP, TCP, TLS with SRTP |  |
| echtschnell | SIP and SIP-Trunk | [`echtschnell-sip`](../neopbx-server/providers/templates/de/echtschnell-sip.json) | `registration` registers over UDP, TCP |  |
| ecotel | sipAccount 2.0 | [`ecotel-sipaccount`](../neopbx-server/providers/templates/de/ecotel-sipaccount.json) | `registration` registers over UDP |  |
| ecotel | sipTrunk 2.0 | [`ecotel-siptrunk`](../neopbx-server/providers/templates/de/ecotel-siptrunk.json) | `registration` registers over UDP |  |
| envia TEL | enVoice IP (single and range) | [`enviatel-envoice-ip`](../neopbx-server/providers/templates/de/enviatel-envoice-ip.json) | `registration` registers over UDP | enviaM, envia |
| EWE TEL | SIP Line (single numbers) | [`ewe-sip-line`](../neopbx-server/providers/templates/de/ewe-sip-line.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP | EWE, swb, osnatel |
| EWE TEL | SIP Line over another provider's access (EXT) | [`ewe-sip-line-ext`](../neopbx-server/providers/templates/de/ewe-sip-line-ext.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP | EWE, swb, osnatel |
| EWE TEL | SIP Trunk | [`ewe-sip-trunk`](../neopbx-server/providers/templates/de/ewe-sip-trunk.json) | `registration` registers over UDP | EWE, swb, osnatel |
| EWE TEL | SIP Trunk over another provider's access (EXT) | [`ewe-sip-trunk-ext`](../neopbx-server/providers/templates/de/ewe-sip-trunk-ext.json) | `registration` registers over UDP | EWE, swb, osnatel |
| faserfreunde | Telefonie (Glasfaser) | [`faserfreunde-telefonie`](../neopbx-server/providers/templates/de/faserfreunde-telefonie.json) | `registration` registers over UDP |  |
| fonial | Cloud PBX SIP account (device) | [`fonial-sip-account`](../neopbx-server/providers/templates/de/fonial-sip-account.json) | `registration` registers over UDP |  |
| fonial | SIP-Trunking | [`fonial-trunking`](../neopbx-server/providers/templates/de/fonial-trunking.json) | `registration` registers over UDP |  |
| Glasfaser Direkt | Telefonie (Glasfaser) | [`glasfaser-direkt-telefonie`](../neopbx-server/providers/templates/de/glasfaser-direkt-telefonie.json) | `registration` registers over UDP, TCP |  |
| Greenfiber | SIP Trunk (ProNet and private lines) | [`greenfiber-sip-trunk`](../neopbx-server/providers/templates/de/greenfiber-sip-trunk.json) | `registration` registers over UDP | GREENFIBER Internet & Dienste |
| htp | Business FleX SIP-Trunk pure | [`htp-business-flex-pure`](../neopbx-server/providers/templates/de/htp-business-flex-pure.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP, TCP | htp Hannover |
| htp | Business FleX SIP-Trunk smart | [`htp-business-flex-smart`](../neopbx-server/providers/templates/de/htp-business-flex-smart.json) | `encrypted` registers over TLS with SRTP; `registration` registers over UDP, TCP | htp Hannover |
| htp | SIP-Trunk (with htp's access device) | [`htp-sip-trunk`](../neopbx-server/providers/templates/de/htp-sip-trunk.json) | `registration` registers over UDP | htp Hannover |
| inexio | SIP-Mehrgeräteanschluss (also Deutsche Glasfaser Business) | [`inexio-mehrgeraete`](../neopbx-server/providers/templates/de/inexio-mehrgeraete.json) | `registration` registers over UDP | Deutsche Glasfaser Business |
| inexio | SIP-TK-Anlagenanschluss (also Deutsche Glasfaser Business) | [`inexio-sip-trunk`](../neopbx-server/providers/templates/de/inexio-sip-trunk.json) | `registration` registers over UDP | Deutsche Glasfaser Business |
| Intersaar | DSL and Wireless FON telephony | [`intersaar-fon`](../neopbx-server/providers/templates/de/intersaar-fon.json) | `registration` registers over UDP |  |
| LEONET | LEO REGIO | [`leonet-leo-regio`](../neopbx-server/providers/templates/de/leonet-leo-regio.json) | `registration` registers over UDP, one login per number |  |
| LokalWerke | Telkodata Telefonie | [`lokalwerke-telkodata`](../neopbx-server/providers/templates/de/lokalwerke-telkodata.json) | `registration` registers over UDP | Telkodata |
| lünecom | Telefonie (Glasfaser) | [`luenecom-telefonie`](../neopbx-server/providers/templates/de/luenecom-telefonie.json) | `registration` registers over UDP |  |
| M-net | SIP-Trunk Basic | [`mnet-sip-trunk-basic`](../neopbx-server/providers/templates/de/mnet-sip-trunk-basic.json) | `registration` registers over UDP, TCP, TLS with SRTP |  |
| M-net | SIP-Trunk Premium | [`mnet-sip-trunk-premium`](../neopbx-server/providers/templates/de/mnet-sip-trunk-premium.json) | `registration` registers over UDP, TCP, TLS with SRTP |  |
| MAINGAU Energie | Glasfaser Telefonie | [`maingau-glasfaser`](../neopbx-server/providers/templates/de/maingau-glasfaser.json) | `registration` registers over UDP with SRTP |  |
| NFON | SIP Trunk Flexx | [`nfon-sip-trunk`](../neopbx-server/providers/templates/de/nfon-sip-trunk.json) | `registration` registers over UDP, TCP; `fixed-ip` by address over UDP | Deutsche Telefon Standard, DTS, Cloudya |
| Northern Access | SIP-Trunk and SIP user | [`northern-access-sip-trunk`](../neopbx-server/providers/templates/de/northern-access-sip-trunk.json) | `registration` registers over UDP, TCP, TLS |  |
| outbox | OFFICEConnect SIP trunk and SIP account | [`outbox-officeconnect`](../neopbx-server/providers/templates/de/outbox-officeconnect.json) | `registration` registers over UDP | siplogin, outbox AG |
| Placetel | SIP-Trunking | [`placetel-sip-trunking`](../neopbx-server/providers/templates/de/placetel-sip-trunking.json) | `registration` registers over UDP | finocom |
| Plusnet | IPfonie Basic | [`plusnet-ipfonie-basic`](../neopbx-server/providers/templates/de/plusnet-ipfonie-basic.json) | `registration` registers over UDP | QSC |
| Plusnet | IPfonie Extended | [`plusnet-ipfonie-extended`](../neopbx-server/providers/templates/de/plusnet-ipfonie-extended.json) | `ipfonie-domain` registers over UDP, one login per block of numbers | QSC |
| Plusnet | IPfonie Extended Connect | [`plusnet-ipfonie-extended-connect`](../neopbx-server/providers/templates/de/plusnet-ipfonie-extended-connect.json) | `registration` registers over UDP, TCP; `registration-tls` registers over TLS with SRTP; `fixed-ip` by address over TCP | QSC |
| PŸUR | Telefonie (Glasfaser) | [`pyur-telefonie`](../neopbx-server/providers/templates/de/pyur-telefonie.json) | `registration` registers over UDP | Tele Columbus |
| R-KOM | R-FON VoIP-Trunk | [`rkom-rfon-voip-trunk`](../neopbx-server/providers/templates/de/rkom-rfon-voip-trunk.json) | `registration` registers over UDP | RKOM |
| RASANNNT | SIP-Trunk | [`rasannnt-sip-trunk`](../neopbx-server/providers/templates/de/rasannnt-sip-trunk.json) | `registration` registers over UDP, TCP |  |
| sewikom | Telefonie (sip.sewikom.com) | [`sewikom-sip`](../neopbx-server/providers/templates/de/sewikom-sip.json) | `registration` registers over UDP, one login per number | sewinet |
| sewikom | Telefonie (voice.sewikom.de) | [`sewikom-voice`](../neopbx-server/providers/templates/de/sewikom-voice.json) | `registration` registers over UDP | sewinet |
| sipgate | Cloud phone system SIP device | [`sipgate-cloud-phone`](../neopbx-server/providers/templates/de/sipgate-cloud-phone.json) | `sip-device` registers over TLS with SRTP, TCP, UDP | sipgate team |
| sipgate | trunking | [`sipgate-trunking`](../neopbx-server/providers/templates/de/sipgate-trunking.json) | `tls` registers over TLS with SRTP; `udp` registers over UDP |  |
| sipload | SIP account and SIP trunk | [`sipload`](../neopbx-server/providers/templates/de/sipload.json) | `registration` registers over UDP |  |
| Stadtwerke Karlsruhe | KA Glasfaser Telefonie | [`stadtwerke-karlsruhe-telefonie`](../neopbx-server/providers/templates/de/stadtwerke-karlsruhe-telefonie.json) | `registration` registers over UDP | KA Glasfaser |
| Stadtwerke Marburg | Glasfaser Telefonie | [`stadtwerke-marburg-glasfaser`](../neopbx-server/providers/templates/de/stadtwerke-marburg-glasfaser.json) | `registration` registers over UDP with SRTP |  |
| Stadtwerke Neustrelitz | Telefonie (Glasfaser) | [`neustrelitz-telefonie`](../neopbx-server/providers/templates/de/neustrelitz-telefonie.json) | `registration` registers over UDP | Landwerke M-V Breitband, Regionales Netz |
| Stadtwerke Pforzheim | Telefonie (Glasfaser) | [`swp-telefonie`](../neopbx-server/providers/templates/de/swp-telefonie.json) | `registration` registers over UDP, TCP | SWP |
| Stadtwerke Soest | Glasfaser Telefonie | [`stadtwerke-soest-telefonie`](../neopbx-server/providers/templates/de/stadtwerke-soest-telefonie.json) | `registration` registers over UDP, TCP, one login per number |  |
| Stadtwerke Speyer | SWS Glasfaser Telefonie | [`stadtwerke-speyer-telefonie`](../neopbx-server/providers/templates/de/stadtwerke-speyer-telefonie.json) | `registration` registers over UDP | SWS Glasfaser |
| Stadtwerke Tübingen | TüNetFaser Telefon | [`stadtwerke-tuebingen-tuenetfaser`](../neopbx-server/providers/templates/de/stadtwerke-tuebingen-tuenetfaser.json) | `registration` registers over UDP | swt, TüNetFaser |
| Stiegeler | SIP-Trunk (number blocks) | [`stiegeler-sip-trunk`](../neopbx-server/providers/templates/de/stiegeler-sip-trunk.json) | `registration` registers over UDP, TCP | brain4kom, MURGTEL, HORBnet, oberkirchnet, nswnetz |
| Stiegeler | Telefonie (Glasfaser) | [`stiegeler-telefonie`](../neopbx-server/providers/templates/de/stiegeler-telefonie.json) | `registration` registers over UDP |  |
| TeleData | Telefonie | [`teledata-telefonie`](../neopbx-server/providers/templates/de/teledata-telefonie.json) | `registration` registers over UDP |  |
| Telepark Passau | Telefonie (contracts from April 2026) | [`telepark-passau-telefonie`](../neopbx-server/providers/templates/de/telepark-passau-telefonie.json) | `registration` registers over UDP | TPP |
| TNG Stadtnetz | VoIP (single numbers and SIP trunk) | [`tng-voip`](../neopbx-server/providers/templates/de/tng-voip.json) | `registration` registers over UDP | TNG |
| toplink | Xpress VoIP and SIP trunk | [`toplink-xpress`](../neopbx-server/providers/templates/de/toplink-xpress.json) | `registration` registers over UDP | toplink Xpress |
| Virtual-Call | SIP-Trunk | [`virtual-call-sip-trunk`](../neopbx-server/providers/templates/de/virtual-call-sip-trunk.json) | `registration` registers over UDP |  |
| Vodafone | Anlagen-Anschluss Plus | [`vodafone-anlagen-anschluss-plus`](../neopbx-server/providers/templates/de/vodafone-anlagen-anschluss-plus.json) | `registration` registers over TCP, UDP | Arcor |
| Vodafone | IP Anlagen-Anschluss | [`vodafone-ip-anlagen-anschluss`](../neopbx-server/providers/templates/de/vodafone-ip-anlagen-anschluss.json) | `registration` registers over TCP, UDP, TLS with SRTP; `fixed-ip` by address over TCP, UDP, TLS with SRTP | Arcor |
| VOIP2GSM | SIP-Trunk | [`voip2gsm-sip-trunk`](../neopbx-server/providers/templates/de/voip2gsm-sip-trunk.json) | `registration` registers over UDP |  |
| VSE NET | Phone NGN, Complete and SIP-TRUNK (Class 5) | [`vsenet-sip`](../neopbx-server/providers/templates/de/vsenet-sip.json) | `registration` registers over UDP |  |
| wilhelm.tel | wtSIPfon (SIP trunk) | [`wilhelmtel-wtsipfon`](../neopbx-server/providers/templates/de/wilhelmtel-wtsipfon.json) | `registration` registers over UDP | wtnet, willy.tel |
| wilhelm.tel | wtSIPfon2 (SIP account) | [`wilhelmtel-wtsipfon2`](../neopbx-server/providers/templates/de/wilhelmtel-wtsipfon2.json) | `registration` registers over UDP | wtnet, willy.tel |
| wisotel | SIP-Trunk and SIP user | [`wisotel-sip-trunk`](../neopbx-server/providers/templates/de/wisotel-sip-trunk.json) | `registration` registers over UDP, TCP, TLS |  |
| zollernalb-data | Telefonie | [`zollernalb-data-telefonie`](../neopbx-server/providers/templates/de/zollernalb-data-telefonie.json) | `registration` registers over UDP | Stadtwerke Balingen |

### Austria

10 products of 9 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| A1 | SIP-Anschluss (registering) | [`a1-sip`](../neopbx-server/providers/templates/at/a1-sip.json) | `registration` registers over UDP, TCP | A1 Telekom Austria |
| Drei | Business SIP Connect (festnetz.drei.at) | [`drei-business-sip-connect`](../neopbx-server/providers/templates/at/drei-business-sip-connect.json) | `drei-access` registers over UDP; `other-access` registers over TLS with SRTP | Hutchison Drei, Drei Austria |
| Drei | SIP Connect | [`drei-sip-connect`](../neopbx-server/providers/templates/at/drei-sip-connect.json) | `drei-access` registers over UDP; `other-access` registers over TLS | Tele2, Tele2 Business SIP Connect |
| fonira | SIP-Trunk | [`fonira-sip-trunk`](../neopbx-server/providers/templates/at/fonira-sip-trunk.json) | `registration` registers over UDP |  |
| Innosoft | SIP Trunk (InnoTrunk) | [`innosoft-sip-trunk`](../neopbx-server/providers/templates/at/innosoft-sip-trunk.json) | `registration` registers over UDP | innofon, InnoTrunk |
| Magenta | Business Voice SIP | [`magenta-business-voice-sip`](../neopbx-server/providers/templates/at/magenta-business-voice-sip.json) | `registration` registers over UDP | Magenta Telekom, T-Mobile Austria, UPC Austria, UPC Business |
| peoplefone | SIP-Trunk | [`peoplefone-at`](../neopbx-server/providers/templates/at/peoplefone-at.json) | `registration` registers over UDP, TCP, TLS |  |
| Telecom5 | SIP registration (Tc5IPx) | [`telecom5-sip`](../neopbx-server/providers/templates/at/telecom5-sip.json) | `registration` registers over UDP |  |
| Telematica | SIP Trunk | [`telematica-sip-trunk`](../neopbx-server/providers/templates/at/telematica-sip-trunk.json) | `registration` registers over TCP, UDP, TLS |  |
| TeleTronic | Phone | [`teletronic-phone`](../neopbx-server/providers/templates/at/teletronic-phone.json) | `registration` registers over UDP |  |

### France

2 products of 2 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| Keyyo | SIP account (expert) | [`keyyo-sip`](../neopbx-server/providers/templates/fr/keyyo-sip.json) | `registration` registers over UDP |  |
| OVHcloud | SIP Trunk line | [`ovhcloud-sip-trunk`](../neopbx-server/providers/templates/fr/ovhcloud-sip-trunk.json) | `registration` registers over UDP | OVH, OVH Telecom |

### Italy

4 products of 4 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| CPN | VoIP (CheapVoIP) | [`cpn-voip`](../neopbx-server/providers/templates/it/cpn-voip.json) | `registration` registers over UDP, TCP | Cheapnet, CheapVoIP |
| Ehiweb | VoIP (VivaVox) | [`ehiweb-voip`](../neopbx-server/providers/templates/it/ehiweb-voip.json) | `registration` registers over UDP | VivaVox |
| messagenet | VoIP account | [`messagenet-voip`](../neopbx-server/providers/templates/it/messagenet-voip.json) | `registration` registers over UDP, TCP |  |
| VoipTel Italia | SIP Trunk-VoipTel | [`voiptel-sip-trunk`](../neopbx-server/providers/templates/it/voiptel-sip-trunk.json) | `registration` registers over UDP | VoipTel |

### Luxembourg

1 products of 1 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| Mixvoip | SIP Trunk | [`mixvoip-sip-trunk`](../neopbx-server/providers/templates/lu/mixvoip-sip-trunk.json) | `registration` registers over UDP, TCP |  |

### Switzerland

8 products of 8 providers.

| Provider | Product | Template | How it connects | Also found as |
|---|---|---|---|---|
| Green | Talk | [`green-talk`](../neopbx-server/providers/templates/ch/green-talk.json) | `registration` registers over UDP | green.ch |
| iWay | SIP-Trunk (new infrastructure) | [`iway-sip-trunk`](../neopbx-server/providers/templates/ch/iway-sip-trunk.json) | `registration` registers over UDP | ispvoip, isp voip |
| peoplefone | SIP-Trunk | [`peoplefone-ch`](../neopbx-server/providers/templates/ch/peoplefone-ch.json) | `registration` registers over UDP, TCP, TLS |  |
| Quickline | Business direct SIP trunk | [`quickline-business-sip-trunk`](../neopbx-server/providers/templates/ch/quickline-business-sip-trunk.json) | `registration` registers over UDP |  |
| sipcall | sip trunk | [`sipcall-sip-trunk`](../neopbx-server/providers/templates/ch/sipcall-sip-trunk.json) | `registration` registers over UDP | sipcall.ch |
| SolNet | DIGITAL VOICE business | [`solnet-digital-voice-business`](../neopbx-server/providers/templates/ch/solnet-digital-voice-business.json) | `registration` registers over UDP |  |
| Sunrise | SIP-Trunk (Business voice direct) | [`sunrise-business-voice-direct`](../neopbx-server/providers/templates/ch/sunrise-business-voice-direct.json) | `fixed-address` by address over UDP |  |
| Swisscom | Smart Business Connect Trunk | [`swisscom-smart-business-connect`](../neopbx-server/providers/templates/ch/swisscom-smart-business-connect.json) | `registration` registers over UDP | Smart BCon |

<!-- catalogue: end -->

## Products without a template

| Provider or product | What the public material establishes |
|---|---|
| Plusnet IPfonie Extended on `sip.plusnet.de` | The compatibility list names `sip.plusnet.de` as the counterpart of `sip.qsc.de`. Neither it nor the installation guide says that IPfonie Extended accounts register there, so the template uses only `sip.ipfonie.de`. [Compatibility list](https://www.plusnet.de/go/ipfonieextended.tk.anlagenliste) |
| Plusnet's new SIP-Trunk and IPfonie Extended Link | The newer product page describes encryption but gives no public end-to-end SIP setup. The legacy Extended Link is a separate fixed-IP product. The compatibility list names peers but does not give a complete configuration profile. [SIP-Trunk](https://www.plusnet.de/telefonie/sip-trunk), [Compatibility list](https://www.plusnet.de/go/ipfonieextended.tk.anlagenliste) |
| Deutsche Telekom line-based anonymous authentication | The fixed-line help describes this option with an empty password on eligible Telekom access lines. The current trunk model requires a password to register. [SIP client setup](https://www.telekom.de/hilfe/internet-telefonie/telefonie/voice-over-ip-sip-client) |
| 1&1 Versatel TK-Anlagenanschlüsse | The Voice SIP setup guide covers the registration product. The broader TK-Anlagenanschlüsse page does not provide equivalent connection settings for its other products. [TK-Anlagenanschlüsse](https://www.1und1.net/internet-telefonie/tk-anlagen-anschluesse) |
| O2 Business All-IP Voice SIP | The product page describes the connection and scalable channels. It gives no registrar or peer setup, authentication mapping or codec profile for the business trunk. [Business Voice SIP](https://www.o2business.de/internet-vernetzung/festnetz-internet/all-ip/voice/voice-sip/) |
| peoplefone Germany | The German support guide describes the trunk, codecs, TLS and SRTP and that every SIP line has its own credentials, but the proxy comes from the customer account's SIP setup and is not published. [SIP-Trunk guide](https://support.peoplefone.com/deu/peoplefone-sip-trunk/), [Customer account](https://support.peoplefone.com/de/konto/peoplefone-kundenkonto/) |
| HFO / Gamma (NGN Connect) | The provider site published no connection guide in this review. The registrar.ngnetwork.de settings in circulation come from PBX makers' and integrators' pages, which are no source for a template. [Gamma](https://www.gammacommunications.de/) |
| reventix / sipbase | The SIP trunk help in the public wiki is a video with chapter marks; no text gives the endpoint, transport or codecs. [SIP-Trunk setup help](https://wiki.reventix.de/kundenakademie:sip-trunk-konfigurationshilfen:einrichtung_sip-trunk) |
| NetCologne and NetAachen | The residential interface description (one page) names SIP over IPv4 with parameters by DHCP or by hand, but no registrar, user format or codecs; the business material reviewed gives none either. [Interface description](https://www.netcologne.de/cms/api/fileadmin/user_upload/privatkunden/pdf/weitere-formulare/Schnittstellenbeschreibung.pdf) |
| M-net Static Mode and Teams | The provider gives fixed peers and describes separate redundancy and project setup for Static Mode. The Teams profile assumes a Microsoft SBC deployment. [Technical instructions](https://www.m-net.de/fileadmin/0_Allgemein/9_Hilfe_Service/Dokumente/Aktuell/SIP-Trunk_Technische_Hinweise.pdf) |
| Vodafone cable (GigaZuhause Kabel, former Unitymedia and Kabel Deutschland lines) | Vodafone's guide for an own cable router says every value (SIP user, password, registrar and proxy) comes from the welcome letter or MeinVodafone, one set per number. It names no registrar, transport or user name format. [Own cable router](https://www.vodafone.de/downloadarea/Eigener-Kabelrouter-Telefon-Anschluss-einrichten-05-2026.pdf) |
| O2 and Telefónica consumer lines (o2 my Home, DSL, cable, fibre) | Telefónica's SIP interface description gives the codecs (G.711 A-law, G.722 recommended), RFC 4733 DTMF, digest authentication and one registration per number, but no P-CSCF domain or user name format; the access data is only in the customer portal. The interface description also says softphones are not in scope. [SIP Interfaces v2.1](https://www.telefonica.de/file/public/1158/SIP-Interfaces-v2-1.pdf?attachment=1) |
| sipgate basic | The product's own configuration site app.sipgatebasic.de does not resolve (DNS, 2026-12-10); sipgate's help centre covers the team product (template `sipgate-cloud-phone`) and trunking. |
| NFON Nconnect Voice | The spec sheet on mynfon.com now redirects to NFON's hardware overview; NFON's SIP Trunk Flexx manual (template `nfon-sip-trunk`) does not say whether it covers Nconnect Voice. |
| toplink SIP Business | toplink's help pages cover Xpress only (template `toplink-xpress`); the toplink-voice.de settings come from a PBX maker's guide. |
| easybell SIP-Trunk International | easybell's help names no separate international trunk; its expert settings list voip.easybell.de for every trunk (template `easybell-sip-trunk`). |
| ecotel voice.basic, voice.smart, voice.best and the TLS registrars | ecotel's installation guide 2.6 covers sipTrunk 2.0 and sipAccount 2.0 (templates `ecotel-siptrunk`, `ecotel-sipaccount`); it does not name these products or the trunkf-tls and accountf-tls hosts. [Installation guide](https://www.ecotel.de/fileadmin/Contentpages/Service_Hilfe/Downloads/Anleitungen_Handbuecher/Installations_und_Konfigurationshilfe_SIP2.0_v2.6.pdf) |
| M-net home lines (Surf & Fon, Premium IP MGA and TK) | M-net's public material covers the business SIP trunk only (templates `mnet-sip-trunk-basic`, `mnet-sip-trunk-premium`); the phone.mnet-voip.de settings in circulation come from forum posts. |
| HL komm | No connection guide of its own was found; the sipaccount.hlkomm.net settings come from a PBX maker's list. |
| BITel | The interface description under § 74 TKG names SIP, SIPconnect 2.0 and 1 TR 118, but no registrar, login or codecs. [Interface description](https://www.bitel.de/fileadmin/content/documents/schnittstellen/BITel_Schnittstellenbeschreibung_11_22.pdf) |
| DOKOM21 | DOKOM21 publishes the interface description of its internet access, not of its SIP products. |
| Avacon Connect | The SIP trunk interface description link now returns a web page instead of the document (2026-12-10). |
| wilhelm.tel home lines (voip3.wtnet.de) | The interface description covers wtSIPfon and wtSIPfon2 only (templates `wilhelmtel-wtsipfon`, `wilhelmtel-wtsipfon2`). |
| inexio BusinessConnect and SIPTone (sip.inexio.net, sip3.inexio.net) | The current interface description of Deutsche Glasfaser Business and inexio names business.voip.inexio.net and tel.voip.inexio.net only (templates `inexio-sip-trunk`, `inexio-mehrgeraete`); the older hosts appear only in PBX makers' lists. |
| VSE NET NGN-Protect (Class 4) | Fixed-address trunks need planning with VSE NET; the interface description gives no peer (template `vsenet-sip` covers the registered Class 5 lines). |
| R-KOM SIP (single numbers) | R-KOM's technical notes cover R-FON VoIP-Trunk only (template `rkom-rfon-voip-trunk`). |
| htp Business FleX Fon and Pure (single numbers) | htp's FRITZ!Box guides for these products show the values only in screenshots; htp's specifications cover the SIP trunks (templates `htp-business-flex-smart`, `htp-business-flex-pure`, `htp-sip-trunk`). |
| LEW TelNet | The business voice pages describe the products without any SIP settings. |
| goetel | No connection guide of goetel's own was found; the registrars in circulation come from PBX makers and a forum. |
| Vodafone DSL (former Arcor lines, GigaZuhause DSL) | The settings appear only in a Vodafone community post, which now redirects to an unrelated page. |
| Purtel | The purtel platform's settings come only from PBX makers' guides; Deutsche GigaNetz's guide (template `deutsche-giganetz-pronet`) describes one carrier on it. |
| AGFEOtel | No connection guide of AGFEOtel's own was found. |
| WOBCOM | No interface description or guide of WOBCOM's own was found; the settings in circulation come from PBX makers. |
| 1&1 Versatel Glasfaser and VT ngn trunks | The registrar these products use (versatel.sip) is no DNS name, and 1&1 Versatel's public material covers 1&1 Voice SIP only (template `1und1-versatel-voice-sip`). |
| fonial accounts on sip.solucon.com | fonial's help covers the platform on sip.plusnet.de (templates `fonial-trunking`, `fonial-sip-account`). |
| TelemaxX | The product sheets describe SIP-Trunk Basic and NGN Protect without SIP settings. |
| Telefónica o2 Business All-IP SIP trunk | Telefónica's trunk description is offered only as a download on a PBX maker's site; Telefónica's own pages publish no host or login mapping. |
| T-M-Net, MDCC, KEVAG Telekom, komro, SWU TeleNet | Their interface descriptions under § 74 TKG name SIP and its standards but no registrar or login mapping; the hosts in circulation come from PBX makers. |
| NetCom BW (also the former TK Lindau lines) | The SIP trunk specification and the guides for an own router on netcom-bw.de refuse automated reading (HTTP 403, also in a browser); not reviewed. |
| LEONET own network (outside LEO REGIO) | LEONET's guide takes the registrar from the customer letter and names no transport. LEO REGIO lines have template `leonet-leo-regio`. [FRITZ!Box guide](https://leonet.de/wp-content/uploads/2024/04/LEONET_Installationsanleitung_AVM_FritzBox.pdf) |
| GVG Glasfaser (nordischnet, teranet), Netcom Kassel | Their guides register the number without its area code, such as 12345678, with a separate user name (on sip.2prov.net and netcomcity.de). The template format cannot write a number without its area code yet. [GVG FRITZ!Box guide](https://www.nordischnet.de/service/downloads/ia), [Netcom Kassel guide](https://www.netcom-kassel.de/dokumente/Allgemeine_Informationen/Einrichtung_Telefondienst_Netcom.pdf) |
| Stadtwerke Freudenstadt | The guide names registrar.inf.komdsl.de and the proxy proxy.inf.dsl.de, which does not resolve in public DNS (DNS, 2026-12-10). [Router guide](https://www.stadtwerke-freudenstadt.de/media/site/e9021ca4ce-1639664227/routerinstallation-fritzbox7490.pdf) |
| SachsenEnergie (SachsenNet DSL), Stadtwerke Lünen, Stadtwerke Buxtehude, TKRZ | Their guides for an own router take the registrar and proxy from the customer's letter. |
| Stadtwerke Bamberg (baMbit, BürgerNet), Stadtwerke Kaltenkirchen (KakiConnect) | Their guides cover routers they provision themselves; no SIP settings are published. |
| Stadtwerke Konstanz, Stadtwerke Schorndorf, Stadtwerke Velbert, GGEW net, YplaY, MUENET, süc dacor | No connection guide of their own was found; Stadtwerke Velbert's router guide link returns 404. |
| KurpfalzTEL, RelAix Networks | Only PBX makers' guides (IPTAM, Swyx) describe these lines. |
| Stadtwerke Neumünster (SWN) | The router guide circulates only as a copy on a document site. |
| Stadtwerke Saarlouis, Stadtwerke Schweinfurt (RegioNet), TELTA | Their interface descriptions under § 74 TKG name SIP but no registrar or login. |
| empera and K-NET | The interface description for SIP and SIP-TRUNK takes the domain from the access data and names port 5060 but no transport; Class 4 trunks are planned with K-NET. [Interface description](https://bad-kreuznach.empera.de/wp-content/uploads/2024/12/Anleitung_SIP-SIPTrunk-1.pdf) |
| E.ON Highspeed | The guide for an own router on eon-highspeed.com refuses automated reading (HTTP 403 behind a bot check); not reviewed yet. |
| Buchholz Digital | The starter handbook gives the user name (11 and the customer number) and the SIP domain per number, but no password or whether one is needed. [Starter handbook](https://buchholz-digital.de/files/buchholz-files/digital/pdf/buchholz-digital-starter-handbuch.pdf) |
| Stadtwerke Hammelburg (HABNET) | The FRITZ!Box sheet takes the registrar from the contract confirmation. |
| Vereinigte Stadtwerke Media | The guide for an own router returns HTTP 502 (2026-12-10); not reviewed yet. |
| energis, MK Netzdienste, Omnidat, SternKom, BIN Ottertel, Chiemgau-DSL, SchlossMedia (Stadtwerke Ahrensburg), Stadtwerke Forchheim (foOne), Wunconnect | No connection guide of their own was found; the settings in circulation come from PBX makers or customers. SternKom's access data form now returns 404. |
| Vodafone Business Virtual Voice Port (former Unitymedia, also sold as bluvo.phone and Voiceworks Voice Connect) | The handbook's host iptelefonie.unitymediabusiness.de no longer answers (2026-12-10). |
| foncloud (Outbox) | The trunk hints name E.164 and P-Preferred-Identity but the registrar is per customer and no transport is named. [Technical hints](https://faq.outbox.de/geschaeftskunden/foncloud/technische-fragen/technische-hinweise-zur-konfiguration-eines-foncloud-sip-trunks/) |
| Telematica (Germany) | Telematica's own help names only sip.telematica.at; the Austrian lines come with the Austrian templates. |
| Deutsche Glasfaser Business lines sold until 2020 (sipconnect.ipfonie.de) | The current interface description of Deutsche Glasfaser Business covers business.voip.inexio.net and tel.voip.inexio.net (templates `inexio-sip-trunk`, `inexio-mehrgeraete`). |
| HegauData (Stadtwerke Engen) | The FRITZ!Box guide dates from 2013 and shows its values only as images for an old FRITZ!OS. |
| Firstcom Europe Universe, SKYTRON, Steffel Voice Connect | Only PBX makers' guides give the SIP settings. |
| Callamar, e.discom, EDNT acall, RSM, e.NET, WiTCOM, Teleport, AZISTA, Tele AG, SGA IT Systems, Online NetCom, Onpoint, eins energie in sachsen | No connection guide of their own was found; the settings in circulation come from AGFEO's list or other PBX makers. |
| UPC Business Voice IP PBX (Switzerland, now Sunrise) | Only a PBX maker's guide gives the settings. |
| Swisscom Smart Business Connect Internet Trunk | Only PBX makers' guides describe the TLS trunk without Swisscom's session border controller. |
| Small German carriers and city utilities without own material | Wemacom, SOCO.net, gnTel, Pfalzkom, DNS:NET, Helinet, ENTEGA Medianet, Xitylight, blueSIP, epcan, nexxtra, equada, the Stadtwerke Lübeck, Geesthacht, Nortorf and Eutin: no connection guide of their own was found; the settings in circulation come from PBX makers' lists. Stadtwerke Flensburg's SIP trunk guide link now returns a web page. |

## Accounts with one login per number

Consumer and small-office lines (MagentaZuhause, 1&1 DSL, the city carriers'
single-number accounts) sign every number in by itself: each number is its own
SIP user, often with its own password. A NeoPBX line is one registration, so
such an account becomes one line per number. A template marks this with
`login_per_number`, and **Add provider** then takes the numbers one per row,
each with the values the provider gives per number (`per_number`, such as
1&1's telephony password per number), the values for the whole account once
(Telekom's login e-mail and its password), and adds one line per number,
named after it. When one of them fails, the lines added so far stay, the sheet
says which number failed and why, and keeps the rest for another try.

Incoming calls reach each number's line. An outgoing call goes first over the
line of its outgoing rule that owns the extension's own caller ID, and shows
that number; an extension without one of the lines' numbers takes the lines in
the rule's order and shows the first one's number. So one rule that names all
the lines is enough: each extension calls out with its own number (#1076).

## Accounts with one login per block

Plusnet gives IPfonie Extended one SIP login per block of 10, 100 or 1000 numbers, and each login
registers by itself. A template marks this with `login_per_block`: **Add provider** takes the first
and the last number and the login of each block, the account's password once, and adds one line per
block, named after its first number. All the lines register at the same address; a call belongs to
the line whose registration it names. Outgoing calls work as above: one rule that names all the
lines is enough.

A provider that registers every block with one single REGISTER is the other case: see
`registration.method` `rfc6140` and the generic line's `bulk_registration`.
A line whose template registers that way has the same switch in its inputs,
`bulk_registration`: on for a new line, off for one saved before Asterisk could
send it, until an admin turns on **Register all numbers at once** on the line's
page.

## Setting up a provider that has no template

A provider without a template, or a variant the public material does not describe (such as
Plusnet's trunk that registers at `sip.plusnet.de` through a `proxyNN.sip.plusnet.de` host), is
set up as a generic trunk. What the provider hands out:

| Value | Generic setting | Note |
|---|---|---|
| Registrar | `mode: "register"`, `host` | A SIP domain or a host; `port` only when the provider names one |
| Outbound proxy | `outbound_proxy`, `outbound_proxy_port` | Every request goes there, and calls that come from it are the trunk's; the registrar can then be a domain that resolves to no server |
| User | `username` | The user of the registration and of From |
| Auth user | `auth_username` | Only when it differs from the user |
| Password | `--password-stdin` | Never on the command line; the settings, which hold the login, come with `--settings-stdin` |
| The DIDs | `--numbers`, `--main-number` | In E.164 |
| Registration for the whole block | `bulk_registration` | Only when the provider asks for RFC 6140 (`bnc`, `gin`): one REGISTER for all numbers, and the Request-URI of a call names the number called |
| From domain | `from_domain` | Usually the registrar's domain |
| How the caller ID goes out | `caller_id_mode` (`from`, `pai`, `ppi`), `number_format` | Found by test 3 |
| Where the dialled number arrives | `inbound_source` (`request_uri`, `to`, `header`), `inbound_header` | Found by test 2 |

Then run these tests in order. Each needs the one before it.

1. **Register.** `neopbx trunks status ID` says `registered: true`. If not: the login, the
   password, the proxy and the registrar's domain; Asterisk's log names the provider's answer
   (401 or 403 is the login, a timeout the address or the proxy).
2. **An inbound call shows where the dialled number arrives.** Call one of the trunk's numbers
   with the DID sent to an extension and the trunk's default destination set to the same
   extension. The call journal's inbound record (`neopbx calls list`, field `did`) shows the number
   the trunk read. A call to the registered contact (`s`) is read from `P-Called-Party-ID` when the
   provider sends it, else from To, without a setting. When it is still not the DID, set
   `inbound_source` to `to`, then to `header` with `inbound_header` `P-Called-Party-ID`, and call
   again. The line's page lists what the request, To and `P-Called-Party-ID` carried on its last
   calls, so the place with the full number shows without a probe.
3. **An outbound call to an own number shows which caller ID form the provider accepts.** From an
   extension that presents one of the trunk's numbers other than its main number, call another
   of its numbers. The caller ID that arrives back on the DID is the presented number when the
   provider took the form, its main number when it replaced it, and nothing when it refused the
   call (a 403 in the journal's cause). Try `caller_id_mode` `pai`, `ppi` and `from`, each with
   `number_format` `national`, `e164`, `e164_no_plus` and `international_00`.

`neopbx-server realnet probe` runs tests 2 and 3 by itself against the trunk's own numbers only,
within the daily cap, and prints the settings that worked without any login
([real-network-test.md](real-network-test.md)). Settings that worked are what a new template
variant needs, with the provider's public documentation as its source.

## Conversion to an Asterisk trunk

Supply an account-specific `Inputs.ID` that meets `astconf`'s ID rules, the
fields requested by the variant, and the incoming numbers in E.164 form with a
leading `+`. The converter removes spaces, hyphens and parentheses from those
numbers. An empty variant selects the first entry. An empty transport uses the
published recommendation or the only offered transport. A variant with
several transports and no published recommendation needs an explicit choice.

`ToTrunk` fills `astconf.Trunk`; `Profile` gives the call engine what is not
Asterisk configuration (docs/calling.md). Together they cover the settings of
the format:

| Setting | Where it goes |
|---|---|
| Registrar, peer, DNS | Host and port. A port is left unset for SRV and NAPTR then SRV; an address-only service gets the transport's port, so PJSIP looks up no SRV records. |
| Outbound proxy | `OutboundProxy`, on the endpoint, the AoR and the registration, as a loose-routing URI. Its port is left to DNS for SRV and NAPTR. |
| Registration identity | `ClientDomain` and `ClientPort` (the address of record), `ServerUser` (the Request-URI user), `Realm` (the digest realm). |
| Registration interval | `RegistrationSeconds`, kept within the published minimum and maximum. |
| Caller ID | `Profile.NetworkHeader` (P-Asserted-Identity, P-Preferred-Identity or From) and its format; `SendPAI` for P-Asserted-Identity. |
| CLIR | `Profile.PrivacyID` and `AnonymousFrom` give the line's way to hide a number (`engine.Trunk.HideMode`): an anonymous From where the provider takes one, else the real number with `Privacy: id`, else none, and a hidden call does not use the line. `Profile.HidesOnPrivacy` is set only when the template's CLIR says `privacy: id`; only then does a hidden call on a P-Preferred-Identity line carry the real number in that header. A template without CLIR says nothing about how its provider hides a number, so such lines send an anonymous From alone; a template gains its CLIR when its provider's documents are read. calling.md has the details. |
| Dialled numbers | `Profile.DialFormat`, the first format of the list the engine can write. |
| Inbound number | `Profile.InboundSource`, `InboundHeader` and `InboundFormat`. |
| Emergency, limits | `Profile.EmergencyNumbers` and `CallLimit`. |
| Hints | `Profile.Hints`; the API answers them as the profile's `notes`, in the reader's language. |
| Media | `Codecs`, `T38` (UDPTL with redundancy), `DTMF`, `SRTP` (required) or `SRTPOptional`, both SDES over TLS. |
| Keep-alive | `QualifySeconds` for OPTIONS; `KeepAliveSeconds` for CRLF on TCP and TLS, with OPTIONS off. |
| Session timers | `SessionTimers`, `SessionMinSeconds`, `SessionExpiresSeconds`. |
| NAT | `NATOff` when the provider wants forced rport, contact rewriting or symmetric RTP off. |

What is left, reported as unsupported:

| Setting | Why |
|---|---|
| `/media/codecs` | AMR, AMR-WB, EVS, clear channel, G.726 AAL2 and G.728 are not in the Asterisk build. |
| `/transports/<n>/srtp` | SRTP without SDES, or over another transport than TLS. |
| `/transports/<n>/scheme` | The `sips` URI scheme. |
| `/keep_alive` stun | STUN keep-alives. |

Every Plusnet and Telekom variant converts with nothing left over
(`TestPlusnetAndTelekomTemplatesHaveNoGaps`).

For the corresponding PJSIP options, see Asterisk 24's
[endpoint and AoR settings](https://docs.asterisk.org/Asterisk_24_Documentation/API_Documentation/Module_Configuration/res_pjsip/)
and [outbound registration settings](https://docs.asterisk.org/Asterisk_24_Documentation/API_Documentation/Module_Configuration/res_pjsip_outbound_registration/).
