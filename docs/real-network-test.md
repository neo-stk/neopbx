# The real-network smoke test

The call tests prove every call feature against the carrier simulator ([call-tests.md](call-tests.md)).
The real-network smoke test checks the one thing they cannot: that a NeoPBX instance on the
internet still makes calls through a real provider's trunk. It runs on the test server, nightly
or by hand, and is a command of the server binary: `neopbx-server realnet`. The code is in
`neopbx-server/realnet`.

## What a run does

`neopbx-server realnet run`:

1. Reads the settings file and refuses to go on if the number it is to call is not exactly one of
   the listed numbers.
2. Checks the API token and its permissions, the trunk (on, both directions, the own numbers are
   its DIDs) and that the trunk is registered.
3. Makes two test extensions with one device each, sends the called DID to the second one, adds an
   outbound rule for the first one that names the trunk, and applies Asterisk's configuration.
4. Asks the emergency dry run where 110 and 112 would go from the first extension. It never dials
   them.
5. Asks the outbound dry run where the test call would go, and dials only when it goes out on the
   trunk under test, to the listed number, presenting the number the settings name.
6. Counts the call against the daily cap, before it dials.
7. Registers a phone of the phone farm on each device, calls one of the trunk's own numbers from
   the first, so that the call goes out to the provider and comes back in on that DID to the
   second phone. It answers there and checks the audio by frequency both ways, the caller ID that
   arrived and both calls in the journal.
8. Removes the extensions, the devices and the rule, and gives the DID its destination back.
9. Writes the result file, prints a summary, and with a GitHub repository in the settings opens,
   updates or closes an issue.

The exit status is 0 when every check passed, 1 when one failed, 2 for settings it cannot use, and
3 when a rule refused the run (the daily cap, a number off the list).

## What it never does

- It never dials an emergency number. The guard lets through only a string that is exactly one of
  the listed numbers, and the list refuses emergency numbers, short numbers, numbers of another
  country and the ranges the country refuses by default (premium rate, mass traffic, directory
  enquiry). Emergency routing is checked with the dry run only.
- It calls only the trunk's own numbers and the numbers the owner allowed, and at most the daily
  cap of calls a day.
- It never takes the trunk's login as input. The login goes into the trunk through the command
  line's standard input (below). The run reads the trunk through the API to hide its login and to
  put it back as it was, keeps the login in memory only, and the result never holds it.
- A run stopped by a signal (`systemctl stop`, Ctrl-C) still removes what it
  made and gives the DID and the trunk their settings back.
- Its output and its result file hold no login, no host of the provider, no token, and no number
  beyond its last three digits (`...010`). A last filter masks every run of five digits or more.

## The settings file

The setup job writes it on the server, readable by the server's user only (mode 0600). The default
place is `realnet/settings.json` in the data folder: `/var/lib/neopbx/realnet/settings.json` in
the server container and in the native install (`/opt/neopbx/data/neopbx/realnet/` on the Docker
host). The run refuses a file that others may read or write, or that another user owns.

```json
{
  "url": "http://127.0.0.1:3376",
  "token_file": "/var/lib/neopbx/realnet/token",
  "trunk_id": "3",
  "own_numbers": ["+49...", "+49..."],
  "allowed_numbers": [],
  "call_number": "+49...",
  "present_number": "+49...",
  "daily_call_cap": 4,
  "github": {"repo": "neo-stk/neopbx", "token_file": "/var/lib/neopbx/realnet/github-token"}
}
```

| Field | What it is |
|---|---|
| `url` | The instance's API. On the server itself `http://127.0.0.1:3376`; plain http elsewhere needs `allow_http` |
| `token_file` | The API token (mode 0600), made with `neopbx-server api-token create` |
| `ca_cert` | A CA certificate for an https `url` the system does not trust |
| `trunk_id` | The trunk under test |
| `own_numbers` | The trunk's own numbers in E.164; each must be a DID of the trunk |
| `allowed_numbers` | Other numbers the owner allows test calls to (`realnet run --call`); the run checks only that such a call is answered |
| `call_number` | The own number a run calls; default the first |
| `present_number` | The own number the calling extension presents; default the last. Pick one that is not the trunk's main number, so a caller ID the provider replaces with its main number shows |
| `daily_call_cap` | Test calls a day, 1 to 20; default 4 |
| `country` | The country of the numbers; default `DE` |
| `sip_address` | Where the test phones reach Asterisk; default `127.0.0.1:5060` |
| `phone_ip` | The address the test phones use; default `127.0.0.1` |
| `github` | A repository and a token file; a run that does not pass opens or comments on the issue "Real-network smoke test fails", a run that passes closes it |

Numbers are written in E.164 with their plus and nothing else. A number in another form is refused
when the settings are read, and so is a number of another country, an emergency number and one in
a range refused by default. An allowed number may also not be a shared-cost or personal number
(0180, 0700 in Germany: they cost per minute and a personal number can end abroad); the country
file names these ranges as classes (`classes`, `numbering.Plan.Class`). Freephone (0800) and
national subscriber numbers (032) are allowed (#411).

The token needs these permissions: `call.view`, `device.edit`, `extension.delete`,
`extension.edit`, `extension.view`, `number.edit`, `number.view`, `route.edit`, `route.view`,
`server.config` and `trunk.view`, and for the probe `trunk.edit` too.

## The daily cap

`realnet-calls.json` next to the settings counts the calls of the day (UTC). A run counts a call
before it dials, under a file lock, so two runs at once share the cap. When the day's calls are
used up the run dials nothing, says so in the result and ends with status 3. A counter that does
not read, or that others may write, also stops every call; remove it to start the count again.
The code refuses a cap above 20, whatever the settings say.

## Setting it up from a machine that holds the login

The login is in a secret manager that only one machine can reach. A job on that machine runs
commands over ssh on the test server and pipes the secret values into their standard input. The
values never appear on a command line, in an environment variable of a long-lived process, in a
log or in this repository.

The lines below are for the Docker install. `secret-get` stands for the secret manager's command,
`pbx-test` for the ssh host of the test server, and `+49...` for the trunk's own numbers. For the
native install, replace `sudo docker exec -i -u neopbx neopbx-server` with `sudo -u neopbx env
NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env`, and `neopbx-server` with `/opt/neopbx/bin/neopbx-server`.

```sh
host=pbx-test
run="sudo docker exec -i -u neopbx neopbx-server"

# 1. A folder for the test and a token for the setup, ending in an hour
ssh "$host" "$run mkdir -p -m 0700 /var/lib/neopbx/realnet"
ssh "$host" "$run neopbx-server api-token create owner --name realnet-setup \
  --permission trunk.view,trunk.edit,number.view,number.edit,server.config --expires-in 1h \
  --out /var/lib/neopbx/realnet/setup-token"

# 2. The trunk: its settings (with the login) as one JSON line, then the
#    password, both on standard input. The numbers are not needed yet:
#    the registration can be checked before they are known.
login=$(secret-get plusnet login)
password=$(secret-get plusnet password)
proxy=$(secret-get plusnet proxy)        # proxyNN.sip.plusnet.de
{
  jq -cn --arg login "$login" --arg proxy "$proxy" \
    '{mode: "register", host: "sip.plusnet.de", outbound_proxy: $proxy, username: $login,
      auth_username: $login, from_domain: "sip.plusnet.de", caller_id_mode: "pai", number_format: "national"}'
  printf '%s\n' "$password"
} | ssh "$host" "$run neopbx --url http://127.0.0.1:3376 --token-file /var/lib/neopbx/realnet/setup-token \
  trunks create --name 'Plusnet test' --template generic --transport udp \
  --settings-stdin --password-stdin --value id"
unset login password proxy
# prints the trunk's id, 3 below

# 3. Does it register? "registration" says Registered once the provider
#    took the login. "reachable" is unknown (null) for a trunk Asterisk
#    does not qualify with OPTIONS; it does not mean the provider is down.
ssh "$host" "$run neopbx --url http://127.0.0.1:3376 --token-file /var/lib/neopbx/realnet/setup-token \
  trunks status 3"

# 4. The trunk's own numbers, once they are known: each becomes a DID,
#    and the first is the trunk's main number
for n in +49... +49...; do
  ssh "$host" "$run neopbx --url http://127.0.0.1:3376 --token-file /var/lib/neopbx/realnet/setup-token \
    dids create --number $n --trunk 3"
done
ssh "$host" "$run neopbx --url http://127.0.0.1:3376 --token-file /var/lib/neopbx/realnet/setup-token \
  trunks update 3 --main-number +49..."

# 5. The token of the nightly run, for 90 days
ssh "$host" "$run neopbx-server api-token create owner --name realnet \
  --permission call.view,device.edit,extension.delete,extension.edit,extension.view,number.edit,number.view,route.edit,route.view,server.config,trunk.view,trunk.edit \
  --expires-in 90d --out /var/lib/neopbx/realnet/token"

# 6. The settings file
jq -n --arg trunk 3 \
  '{url: "http://127.0.0.1:3376", token_file: "/var/lib/neopbx/realnet/token", trunk_id: $trunk,
    own_numbers: ["+49...", "+49..."], daily_call_cap: 15}' |
  ssh "$host" "$run sh -c 'umask 077 && cat > /var/lib/neopbx/realnet/settings.json'"

# 7. Check everything but the call, find the settings the provider takes,
#    then the first real run
ssh "$host" "$run neopbx-server realnet run --dry-run"
ssh "$host" "$run neopbx-server realnet probe --apply"
ssh "$host" "$run neopbx-server realnet run"

# 8. Back to the nightly cap, and the timer on
jq -n --arg trunk 3 \
  '{url: "http://127.0.0.1:3376", token_file: "/var/lib/neopbx/realnet/token", trunk_id: $trunk,
    own_numbers: ["+49...", "+49..."], daily_call_cap: 4}' |
  ssh "$host" "$run sh -c 'umask 077 && cat > /var/lib/neopbx/realnet/settings.json'"
ssh "$host" "sudo bash /opt/neopbx/neopbx-docker.sh realnet-timer on"
```

A new password later goes the same way: `printf '%s\n' "$password" | ssh "$host" "$run neopbx ...
trunks update 3 --password-stdin"`. The token of the nightly run is renewed before it ends with
`api-token create ... --replace`. `neopbx-server api-token revoke ID` revokes a token at once.

## The probe

`neopbx-server realnet probe` runs the checklist of [provider-templates.md](provider-templates.md)
against a generic trunk, without anyone reading SIP traces. It does what a run does up to the call,
and also sends the trunk's unknown numbers to the second test extension, so every call reaches it.
Then it tries the caller ID modes a generic trunk has, one call each, in this order: P-Asserted-
Identity, P-Preferred-Identity and From, each first in the national form, then E.164, then E.164
without the plus, then with 00. For each call it notes:

- `accepted`: the presented number arrived at the second phone;
- `replaced`: another number arrived (the provider put in its main number);
- `refused`: the provider refused the call, with the SIP code;
- `no_call`: nothing reached the second phone.

It also notes whether the dialled number arrived where the trunk reads it. When it did not, the
next call reads the next place: the Request-URI, then To, then the header `P-Called-Party-ID`.

It stops at the first mode that works (taken caller ID, the number where it was read, audio both
ways), or with `--all` after every mode. Every call counts against the daily cap, so raise it for
the day of the probe. Then the trunk gets its own settings back, or with `--apply` keeps the ones
that worked. The result names them, without any login, so they can become a template variant:

```
Settings that worked: {"caller_id_mode":"pai","number_format":"national","inbound_source":"header","inbound_header":"P-Called-Party-ID","applied":true}
```

## The timer

The nightly run is off until someone switches it on:

```sh
sudo bash /opt/neopbx/neopbx-docker.sh realnet-timer on       # Docker
sudo bash /opt/neopbx/neopbx.sh realnet-timer on              # native
... realnet-timer status                                      # the next run and the last result
... realnet-timer off
systemctl start neopbx-realnet.service                        # one run now
journalctl -u neopbx-realnet.service                          # what the runs printed
```

`realnet-timer on` checks that the settings file reads, then writes `neopbx-realnet.service` and
`neopbx-realnet.timer` into `/etc/systemd/system` and starts the timer. The timer runs the service
every night at a moment between 03:40 and 04:00. In the Docker install the service runs `docker
exec -u neopbx neopbx-server neopbx-server realnet run`; natively it runs the server binary as
`neopbx` with the server's settings file, may write only `/var/lib/neopbx/realnet` and holds no
capability. `realnet-timer off` and `uninstall` remove both units; the settings and the results
stay.

## Reading the result

`realnet-result.json` next to the settings holds the last run (mode 0600):

```json
{
  "mode": "smoke",
  "started_at": "2026-12-06T03:47:12.481Z",
  "ended_at": "2026-12-06T03:47:31.020Z",
  "outcome": "passed",
  "checks": [
    {"name": "registration", "outcome": "passed", "detail": "registered"},
    {"name": "emergency route for 112", "outcome": "passed", "detail": "would go out on trunk 3; nothing was dialled"},
    {"name": "route of the test call", "outcome": "passed", "detail": "out on trunk 3 to ...010, presenting ...011"},
    {"name": "daily cap", "outcome": "passed", "detail": "call 1 of 4 today"},
    {"name": "audio to the called phone", "outcome": "passed", "detail": "its tone and nothing else"},
    {"name": "caller ID", "outcome": "passed", "detail": "...011 arrived as presented"}
  ],
  "calls_today": 1,
  "daily_call_cap": 4
}
```

`outcome` is `passed`, `failed` or `refused`. Each check names what was checked; a failed one says
what was seen instead. The checks in order: number on the list, token, trunk, registration, test
extensions, the emergency routes, route of the test call, test phones, daily cap, call, audio to
each phone, caller ID, journal, clean up. A probe adds `attempts` and, when one worked, `found`.
`neopbx-server realnet status` prints the last result with today's count.

Where to look when it fails:

| Check | Likely cause |
|---|---|
| registration | The login, the proxy or the provider; `neopbx trunks status ID` and Asterisk's log |
| route of the test call | Another outbound rule comes first, or the presented number is no DID of the trunk |
| call, `refused with 403` | The provider does not take the caller ID form: run the probe |
| call, did not reach the other phone | Where the dialled number arrives: run the probe |
| caller ID | The provider replaced the presented number: run the probe |
| audio | NAT: the external address and the local networks in the settings |
| clean up | Remove the extensions named "Real-network test" and the rule of that name by hand |

## Tests

`calls/realnet_test.go` (tag `calls`) proves all of it against the carrier simulator playing a
provider without a template: a registrar that is a SIP domain reached only through an outbound
proxy, that takes the caller's number only in P-Asserted-Identity in the national form, and that
puts the dialled number into P-Called-Party-ID. The command line makes the trunk with its settings
and password on standard input; the probe finds the caller ID mode and where the number arrives;
the smoke run passes; a run with the cap reached and a run asked to dial a number off the list
refuse and dial nothing; and the password is in no log, no audit entry and no file the runs wrote.
The guard, the settings, the counter, the result and the GitHub issue have unit tests in
`neopbx-server/realnet`, the commands in `subcommands_realnet_test.go`, the units in
`install/test`.
