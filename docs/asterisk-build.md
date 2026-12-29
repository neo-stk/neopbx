# NeoPBX's Asterisk build

NeoPBX runs its own build of Asterisk, never a distribution's package. One recipe in
`docker/asterisk/` builds it once per architecture (amd64 and arm64). The result is a tarball with
everything under `/opt/neopbx/asterisk`. The native install unpacks that tarball, and the container
image is built from the same tarball.

## What is pinned

| Input | Pin | Checked by |
|---|---|---|
| Asterisk 24.0.0 | `versions.env`: URL and SHA-256 of the release tarball | SHA-256, and the release signature against the Asterisk Development Team key in `keys/asterisk-release-key.asc` (fingerprint `F2FC93DB7587BD1FB49E045A5D984BE337191CE7`) |
| pjproject 2.17 | the version the release names in `third-party/versions.mak`; URL and SHA-256 in `versions.env` | SHA-256 (Asterisk's own check is MD5 only) |
| libsrtp 2.8.1 | URL and SHA-256 in `versions.env` | SHA-256 |
| libtiff | Ubuntu 22.04 source version and SHA-256 of each file in `versions.env` | SHA-256 |
| Opus codec module | commit of traud/asterisk-opus and the SHA-256 of both files | SHA-256 |
| Build system | `ubuntu:22.04` by digest in the `Dockerfile` | Docker |
| Build packages | Ubuntu archive snapshot `20261201T000000Z` in `packages.sh` | apt's signature check |
| Image base | `debian:13-slim` by digest in the `Dockerfile` | Docker |
| Image packages | the Debian archive snapshot the base image names (`20261123T000000Z`), read by `image-packages.sh` | apt's signature check |
| Sources of the bundled libraries | the same two snapshots; `manifest.txt` names each library's Ubuntu source package, `debian-sources.txt` every Debian source package of the image | apt's signature check, then SHA-256 against the signed index and each `.dsc` |

`fetch.sh` downloads and checks all sources before anything is built. A wrong checksum, a bad
signature or a signature by another key stops the build.

The build writes fixed values into Asterisk's build information (host `neopbx-build`, user
`neopbx`, date of the 24.0.0 release) and packs the tarball with sorted names, fixed times and
owners. `share/neopbx/buildinfo.txt` in the tarball records every pin, the recipe ref, the git
commit and where the source is (see [Getting the source](#getting-the-source)).

## Building

```sh
docker/asterisk/ref.sh          # the tag of this recipe, e.g. 24.0.0-69a13acf4564
docker/asterisk/get.sh          # pull that image, or build it here; tags neopbx-asterisk:dev
docker/asterisk/get.sh --build  # always build here

# the tarball for the host's architecture into dist/
docker build docker/asterisk --target tarball --build-arg RECIPE_REF="$(docker/asterisk/ref.sh)" --output type=local,dest=dist
# the source bundle of tarball and image into dist/src/
docker build docker/asterisk --target sources --build-arg RECIPE_REF="$(docker/asterisk/ref.sh)" --output type=local,dest=dist/src
```

The recipe ref is the Asterisk version and the first 12 hex digits of a hash over every file in
`docker/asterisk/` except `test/` and `*.md`. Any change to the recipe gives a new ref, and only
such a change does. `.dockerignore` keeps the same files out of the build context, so the source
bundle holds exactly the files the ref covers, and `ref.sh --dir <folder>` computes the ref of a
plain folder, such as the bundle's `recipe/`. Other jobs call `get.sh` (after
`docker login ghcr.io`) to get exactly the image their checkout describes.

A local build without the workflow's build arguments writes `recipe_commit=unknown` into
`buildinfo.txt` and leaves the image's source labels at `unknown`; the tarball still names its
source bundle by ref and SHA-256.

Build times of a cold build (no layer cache), tarball and image:

| Where | Time |
|---|---|
| A build machine with 12 cores | 6 min 40 s (apt 1.5 min, compile 4 min) |
| GitHub runner `ubuntu-24.04` (amd64) | 3 min 40 s |
| GitHub runner `ubuntu-24.04-arm` (arm64) | 3 min |

With the layer cache a change to the module list rebuilds only the compile step. A change to a
test or to the docs rebuilds nothing.

## Checking reproducibility

Run `docker/asterisk/test/repro.sh` to build the native-architecture tarball twice with the
layer cache disabled and compare the compressed files byte for byte. It takes about 14 minutes
on a 12-core amd64 build machine. On a difference the script reports both SHA-256 values,
changed files in the extracted trees and changes to the archive entries. This is a manual check.

The build uses fixed source paths, a fixed build time and sorted tar entries. Asterisk's XML
generator also sorts its C, C++ and XML inputs. The local and GitHub builds had different orders
in both copies of `core-en_US.xml` when the generator used the filesystem's directory order.

## Which build the server talks to

The build user that Asterisk reports (`core show version`, `GET /asterisk/info`) is
`neopbx level <level> <recipe ref>`, for example `neopbx level 15 24.0.0-b8bd3c992d89`. The level is
`NEOPBX_LEVEL` in `versions.env`: it goes up with a patch whose behaviour the server relies on and
never goes down. The server reads it at every connect, turns on what needs a level only when the
running Asterisk has it, and says on Admin Home when the Asterisk it talks to is not the build it
expects (P159, [lines.md](lines.md)). A stock Asterisk, or one of ours from before the level,
reports another user and counts as level 0, as does a version that names no build.

| Level | What the server relies on |
|---|---|
| 1 | A scheduled sign-in waits for the unregister's final answer (`defer-register.patch`, A2) |
| 2 | A registration can stand for a whole block of numbers, RFC 6140 (`bulk-registration.patch`, #211); on an older build such a line signs in for its one number |
| 3 | A subscription ends when its endpoint may not subscribe any more (`end-subscriptions.patch`, #2859) |
| 4 | SIP requests are limited per address and per phone (`res_pjsip_neopbx_limits.c`, #409); on an older build nothing is limited |
| 5 | A subscription ends when its endpoint subscribes in another context now, and the phone subscribes again there (the same patch, #2871); on an older build a phone keeps the lamps it had when its extension moves to another department |
| 6 | A fifth of an address's limit of SIP requests is set aside for its phones that register again (`res_pjsip_neopbx_limits.c`, #2887); on level 4 and 5 the limits work without it, and such a phone waits until the address has room |
| 7 | A caller who withholds their number stays hidden until the call ends, whatever the provider sends about them during it (`hidden-caller.patch`, #2933, [calling.md](calling.md)); an older build hides them as before |
| 8 | A person here who hides their number for a call stays hidden until the call ends (the same patch, #2936), and a line's request for a call on a new connection is refused, so the call goes on over the one it has (`refuse-replaces.patch`, #2940, [transfers.md](transfers.md)); an older build does both as before |
| 9 | A provider keeps the caller ID a call went out with until the call ends (the same patch, #2950, [transfers.md](transfers.md)), the refreshes of a hidden call are marked private like its other messages (#2958). The build also has the part that ends a call over a line whose other side is gone (`silent-line.patch`, #2959), which no line uses for now ([engine.md](engine.md#a-line-that-is-gone)) |
| 10 | That part also ends a call whose line refuses the connection, over TCP or TLS (the same patch, #2975), and the dial plan has the function GLOBAL (`func_global`, #2976); on an older build the failsafe knows its own emergency call only once that has ended |
| 11 | A line's host names lead to the addresses the server looked up and checked, written in `neopbx_names.conf` and answered by `res_neopbx_names` without a name server, so calls on a line by name keep working while DNS is away and a line never follows its provider's NAPTR records (#2991, #2998, [asterisk-config.md](asterisk-config.md)); on an older build Asterisk resolves a line's names itself |
| 12 | The file of a mixed recording keeps its time while somebody presses a key: it holds silence meanwhile (`recorder-time.patch`, #2996, [recording.md](recording.md#the-time-of-a-mixed-file)); on an older build the file is shorter by the length of each key, and the server cuts it earlier |
| 13 | A call of the web caller goes on while media arrives on any of its streams (`rtp-timeout-any-stream.patch`, #3016, [web-caller.md](web-caller.md)); on an older build it ends after 45 seconds without a picture on its video line, also while both sides hear each other |
| 14 | An emergency call can carry the caller's address, floor and room to the provider (`res_geolocation`, `res_pjsip_geolocation`), and the server sees whether the provider answered anything at all (`func_hangupcause`, #2696); on an older build emergency calls go out without the place |
| 15 | A line that gave no answer to its check is asked again after seconds (`line-check.patch`, #3224, [lines.md](lines.md)); on an older build the server has it checked again, less often. A phone at a blocked address can call emergency numbers and nothing else, once the server writes the section `[blocked]` into `neopbx_limits.conf` (`res_pjsip_neopbx_limits.c`, #3205, [security.md](security.md#the-limit-of-sip-requests)); on an older build a block stops these calls too |

## The steps of the build

1. `packages.sh` installs the build packages from the archive snapshot.
2. `fetch.sh` downloads and checks the sources.
3. `build.sh` builds libsrtp against OpenSSL and rebuilds Ubuntu's patched libtiff with JBIG
   disabled, both with the flags Ubuntu hardens its own packages with (`dpkg-buildflags` with
   `hardening=+all`, without LTO), so they get full RELRO with BIND_NOW. When `make` fails it
   prints the lines with errors and the end of `make.log`. It applies `bulk-registration.patch` after `defer-register.patch`, which changes the same file and adds the option `bulk_number_contact` to an outbound registration. It applies `refer-replaces-channel.patch`, which keeps a reference to the channel a transfer with Replaces names while the transfer reports its progress. It applies `refuse-replaces.patch` after it, which refuses an INVITE with Replaces from an endpoint with `allow_transfer = no`. It applies `message-limits.patch`, which limits how many SIP MESSAGE requests an endpoint hands to the applications, those inside a call counted apart, and how long one may be. It applies `end-subscriptions.patch`, which ends the subscriptions of an endpoint with a last NOTIFY when the endpoints are loaded again and it may not subscribe any more (`allow_subscribe = no`) or is gone, and those of an endpoint that subscribes in another context now, once the dial plan has that context. It applies `hidden-caller.patch`, which leaves the caller on the channel of a call the dial plan marked (`NPBX_CALLER_HIDDEN`) as they are, whatever a later request or answer of the call says about them, and leaves the identity headers out of every message after the first INVITE on a leg the engine marked (`NPBX_NUMBER_HIDDEN`). On any other call of an endpoint with `NPBX_NUMBER_KEPT` each later message repeats the P-Asserted-Identity of the first INVITE. It applies `rtp-timeout-any-stream.patch`, a backport of an Asterisk commit: the RTP timeout of an endpoint looks at all streams of a call, and ends it only when none of them got anything. It applies `silent-line.patch` after it, which extends the same check and asks the other side of a line whether an answered call is still there once no media came for `NPBX_LINE_SILENCE_SECONDS`. It applies `recorder-time.patch`: the channel ARI makes to record a bridge reads silence while a key is pressed in the bridge, where Asterisk throws its audio away, so the file keeps its time. No other channel has that flag. It applies `line-check.patch`, which asks a line that gave no answer to its check (OPTIONS) again 5 seconds after the check failed, and 30 seconds after it once the line is down for 10 minutes, not only after its `qualify_frequency` ([lines.md](lines.md)). It applies `signed-source.patch`: on a call with ICE and DTLS-SRTP, strict RTP follows the other side to its new address once a packet from there passed its signature check, however long the call was silent ([web-caller.md](web-caller.md#what-keeps-a-call-up-across-the-network)). A packet counts once on every encrypted call. Calls without DTLS-SRTP keep strict RTP as it is. It adds `res_pjsip_neopbx_limits.c`, NeoPBX's own module that limits SIP requests ([security.md](security.md#the-limit-of-sip-requests)). It configures Asterisk with bundled pjproject, with `pjproject-order.patch` on Asterisk's pjproject makefile and `pjproject-object-dirs.patch` on pjproject's own build rules (both so `make -j` can't race, #1864 and #1927; Asterisk applies the second with its own pjproject patches and the build checks it is in), turns every module off in menuselect and then turns on exactly the ones in `modules.txt`. It turns
   `BUILD_NATIVE` off so the code runs on every CPU of the architecture. It stops when menuselect
   cannot build a listed module (a missing dependency) and when the installed modules differ from
   the list in either direction.
4. `bundle.sh` copies every shared library the tree needs, except glibc's own, into `lib/deps`,
   sets an `$ORIGIN`-relative RPATH on every binary, strips debug information and checks that every
   library resolves inside the tree or to glibc. It checks that the rebuilt libtiff is present and
   defines the `LIBTIFF_4.0` symbol versions Ubuntu's libspandsp asks for, and that no libjbig is
   bundled. It collects each library's licence file and the licence texts in
   `/usr/share/common-licenses` that those files refer to.
5. `manifest.sh` maps every ELF file of the tree to its sources and licence with the rules in
   `manifest.txt` and writes `share/neopbx/sources.txt`. It stops when a file has no rule, when a
   library comes from another Ubuntu source package than its rule names, or when a rule matches
   nothing.
6. `fetch-sources.sh` downloads the Ubuntu source packages of the bundled libraries from the
   build packages' snapshot. For the image, `image-packages.sh` installs `ca-certificates` from the
   base image's Debian snapshot, records every installed package and stops when a source package
   is missing from `debian-sources.txt`; `fetch-sources.sh` then downloads every line of that
   list. apt checks each file against the snapshot's signed index, and the script checks the
   SHA-256 again on disk.
7. `source-bundle.sh` packs the source bundle (see [The source bundle](#the-source-bundle)). It
   stops when the recipe does not hash to the ref the workflow passes, and runs `check-sources.sh`,
   which stops when a file of the tree maps to a source the bundle lacks or a file of the bundle
   fails its SHA-256 or its `.dsc`.
8. `pack.sh` writes `buildinfo.txt` and `SOURCE.txt`, which name the bundle's SHA-256, and packs
   the tarball.

## The tarball

```
/opt/neopbx/asterisk/
  sbin/asterisk                     launcher used on the host and in the image
  sbin/asterisk.bin, rasterisk, astgenkey
  lib/libasteriskssl.so.1, libasteriskpj.so.2
  lib/asterisk/modules/*.so          exactly the modules in modules.txt
  lib/deps/*.so*                     the libraries Asterisk needs, except glibc
  share/asterisk/                    documentation, static-http, rest-api (read-only)
  share/neopbx/openssl.cnf            OpenSSL configuration for Asterisk
  share/neopbx/modules.txt           the module list
  share/neopbx/buildinfo.txt         pins, recipe ref and commit, source reference, architecture
  share/neopbx/SOURCE.txt            where the source bundle is and how to download it
  share/neopbx/sources.txt           each ELF file with its SHA-256, sources and licence
  share/neopbx/libraries.txt         each bundled library with its package and version
  share/licenses/                    licences of Asterisk, pjproject and each library
  share/licenses/common-licenses/    the licence texts the Debian copyright files refer to
```

It is built on Ubuntu 22.04, which has the oldest glibc (2.35) of the supported systems, and needs
nothing from the system but glibc. `docker/asterisk/test/distro-check.sh <tarball>` unpacks it in
plain Debian 12, Debian 13, Ubuntu 22.04 and Ubuntu 24.04 containers, starts Asterisk with
`TZ=Europe/Berlin` and runs `test/check.sh` in each, which checks among other things that Asterisk
runs with `TZ=UTC`. Before that it checks with `readelf` that libtiff and libsrtp are linked with
BIND_NOW and RELRO.

The RPATHs are relative, so the tree can move. The compiled-in paths below are only defaults;
NeoPBX sets each of them in `asterisk.conf` under `[directories]`:

| Setting | Default |
|---|---|
| `astetcdir` | `/etc/asterisk` |
| `astmoddir` | `/opt/neopbx/asterisk/lib/asterisk/modules` |
| `astdatadir` | `/opt/neopbx/asterisk/share/asterisk` |
| `astvarlibdir`, `astdbdir`, `astkeydir` | `/var/lib/asterisk` |
| `astspooldir` | `/var/spool/asterisk` |
| `astlogdir` | `/var/log/asterisk` |
| `astrundir` | `/run/asterisk` |
| `astcachedir` | `/var/cache/asterisk` |

The tarball holds no sounds and no music on hold. NeoPBX renders its own prompts and keeps them in
its data folder; ARI plays a file by absolute path, so `astdatadir` can stay at its default.

The tarball carries its own OpenSSL (Ubuntu 22.04's 3.0.2 with Ubuntu's fixes up to the snapshot
date) and the other libraries listed in `libraries.txt`. `sbin/asterisk` is a launcher: it
resolves its own path, sets `OPENSSL_CONF` and `OPENSSL_MODULES` inside the unpacked tree, so the
settings follow the tarball if it moves, sets `TZ=UTC` (NeoPBX's `logger.conf` writes times with a
trailing `Z`), and starts `sbin/asterisk.bin`. The image's entrypoint
and health check use it, `rasterisk` links to it, and the native install's service unit must
start Asterisk through it too; `asterisk.bin` started directly reads the host's `openssl.cnf`.
The config enables the built-in default provider and sets TLS 1.2 as the lowest TLS version
(`MinProtocol`). The modules directory is empty. A PJSIP transport with `method = sslv23` takes
TLS 1.2 and 1.3 and refuses 1.0 and 1.1. A transport without `method` still speaks only TLS 1.0
(#58). For TLS to trunks NeoPBX still names the system CA file explicitly
(`ca_list_file=/etc/ssl/certs/ca-certificates.crt`).

## The image

`ghcr.io/neo-stk/neopbx-asterisk:<ref>`, locally `neopbx-asterisk:dev`.

- Base `debian:13-slim` with `ca-certificates` from the base image's Debian snapshot, and the
  tarball unpacked to `/opt/neopbx/asterisk`. `/usr/share/doc/neopbx-asterisk/debian-packages.txt`
  lists every Debian package with its version and source package, and `SOURCE.txt` there is the
  tarball's.
- Labels name the source: `io.neopbx.source` (the registry reference), `io.neopbx.source-digest`
  (the bundle's SHA-256), `io.neopbx.recipe-ref` and `org.opencontainers.image.revision` (the
  commit). The build stops when they differ from the tarball's `buildinfo.txt`.
- Runs as user `asterisk`, uid and gid 5060 (build arguments `UID` and `GID`).
- No configuration inside. Mount the folder NeoPBX writes at `/etc/asterisk`; read-only is fine.
  Without `/etc/asterisk/asterisk.conf` the container stops at once with status 78.
- Data folders, owned by uid 5060: `/var/lib/asterisk` (astdb, keys), `/var/spool/asterisk`
  (recordings, fax), `/var/log/asterisk`. Mount volumes there. A bind mount must be writable by uid
  5060. `/run/asterisk` holds the control socket.
- Asterisk runs in the foreground (`asterisk -f -n`) and logs to the container output without
  colours. What it logs there is the `console` line of `logger.conf` and the `verbose` level of
  `asterisk.conf`. Keep `verbose` below 3, or the health check's console connections show up every
  ten seconds.
- Health check: `core waitfullybooted` over the control socket.
- Exposed ports: 5060 UDP and TCP, 5061 TCP, 10000 to 10999 UDP. NeoPBX sets the real ones in the
  configuration (its RTP range is 10082 to 10999 by default). Asterisk's HTTP server (ARI) is not exposed: the config writer binds it to the
  loopback address, and the server reaches it from the same network namespace (P8, P20).

`docker/asterisk/test/smoke.sh [image]` checks the image: it refuses to start without
configuration, becomes healthy with the test configuration, runs as a user other than root, passes
`check.sh`, answers ARI on a published port, and logs to the container output without colours.

## What the checks prove

`test/check.sh` runs inside the container (only bash and coreutils needed) with the configuration
in `test/etc` and a `modules.conf` that loads exactly the listed modules (`autoload = no`):

- `core show version` names the pinned version.
- The startup and remote console banners name every LGPL library in the tarball manifest and
  point to the licence texts.
- Every module of the list is running, and no other module is loaded.
- The module loader reported no declined or failed module, and Asterisk logged no error.
- SpanDSP registers T.38 and G.711 fax capabilities.
- ulaw, alaw, g722, gsm and opus translate to and from signed linear audio.
- ARI answers `GET /ari/asterisk/info` for its user with the pinned version, and refuses a wrong
  password.
- The PJSIP transports for UDP, TCP, TLS and WebSocket exist. UDP and TCP port 5060 and TCP
  port 5061 are bound.

The distro check installs a host `/usr/lib/ssl/openssl.cnf` with diagnostics enabled, a TLS option
the bundled OpenSSL does not recognise and only the null provider active. The distro and image
checks use the host's `openssl s_client` against the test transport (`method = sslv23`): TLS 1.2
and 1.3 handshakes complete and verify a freshly generated test certificate, and TLS 1.0 and 1.1
get the server's protocol version alert. Install the `openssl` command on the machine that runs
the checks.

The files in `test/etc` are also the list of configuration files NeoPBX has to write so that every
module loads without errors: `asterisk.conf`, `modules.conf`, `logger.conf`, `http.conf`,
`ari.conf`, `pjsip.conf`, `pjsip_notify.conf`, `rtp.conf`, `extensions.conf`, `manager.conf`,
`cdr.conf`, `cel.conf`, `musiconhold.conf`, `res_stun_monitor.conf`, `acl.conf`, `features.conf`,
`udptl.conf`, `pjproject.conf`, `stasis.conf`, `websocket_client.conf` and `chan_websocket.conf`.
`res_stun_monitor` and `res_pjsip_notify` refuse to load without their files. `indications.conf`
(the country's tones) and `ccss.conf` only cause warnings, but NeoPBX should write
`indications.conf` for German tones.

## Publishing

`.github/workflows/asterisk-build.yml` runs on pushes to main that change `docker/asterisk/**` and
by hand (`gh workflow run asterisk-build.yml --ref <branch>`). For amd64 (`ubuntu-24.04`) and arm64
(`ubuntu-24.04-arm`) it builds the source bundle and the tarball, checks the tarball against the
bundle (`test/source-check.sh`), runs the distribution check, builds and smoke-tests the image and
checks the image against the bundle. Each architecture uploads its source bundle before its
tarball as workflow artifacts with the same retention. The publish job checks that both tarballs
name the same bundle, this commit and the reference it publishes the bundle under.

Runs on main also push the images by digest, then push the bundle as the OCI artifact
`ghcr.io/neo-stk/neopbx-asterisk:<ref>-source` and check that its blob digest is the one the
tarballs name, and only then tag the multi-arch image with the ref and check that each
platform's labels name that source. They write the layer cache in the same package under
`buildcache-amd64` and `buildcache-arm64`. Runs on other refs can read those caches and write
nothing to the registry. Nothing is tagged `latest`.

The `asterisk` job in `ci.yml` runs on pull requests that change the recipe, and on every nightly
and manual run: it builds amd64 with the registry layer cache, runs the distribution check and
the image smoke test. On other pull requests it ends after the path check.

A new GHCR package is private. Workflows of this repository can still pull it with their own
`GITHUB_TOKEN` (`packages: read`), because the package is created by this repository's workflow
and linked to it through the `org.opencontainers.image.source` label. To let anyone pull it, an
organisation owner opens the package settings
(github.com/orgs/neo-stk/packages/container/neopbx-asterisk/settings) and changes the
visibility to public. The visibility covers the whole package, so the `-source` artifacts become
public together with the images.

Do not delete a `<ref>-source` version from the package while the `<ref>` image or a tarball of
that ref is still offered anywhere.

## Getting the source

Each tarball and image names its source in `share/neopbx/buildinfo.txt` (in the image:
`/opt/neopbx/asterisk/share/neopbx/buildinfo.txt`):

```
recipe_ref=24.0.0-<hash>
recipe_commit=<git commit>
recipe_url=https://github.com/neo-stk/neopbx/tree/<git commit>/docker/asterisk
source_ref=ghcr.io/neo-stk/neopbx-asterisk:24.0.0-<hash>-source
source_digest=sha256:<SHA-256 of the bundle>
source_file=neopbx-asterisk-24.0.0-<hash>-source.tar
```

`share/neopbx/SOURCE.txt` next to it says the same in words, with the commands below filled in.
The image carries the same values in its labels:

```sh
docker image inspect ghcr.io/neo-stk/neopbx-asterisk:<ref> --format '{{json .Config.Labels}}'
```

Download the bundle with [oras](https://oras.land), by tag:

```sh
oras pull ghcr.io/neo-stk/neopbx-asterisk:<ref>-source
sha256sum neopbx-asterisk-<ref>-source.tar    # must equal source_digest
```

or with curl, by the digest in `buildinfo.txt` (the package must be public, or use a token with
`read:packages`):

```sh
token=$(curl -fsS "https://ghcr.io/token?scope=repository:neo-stk/neopbx-asterisk:pull" | jq -r .token)
curl -fL -H "Authorization: Bearer $token" -o neopbx-asterisk-<ref>-source.tar \
  https://ghcr.io/v2/neo-stk/neopbx-asterisk/blobs/sha256:<SHA-256 of the bundle>
```

A tarball from a workflow run has the bundle next to it, as the artifact
`neopbx-asterisk-<ref>-source-<arch>` of the same run. To check that a tarball, a bundle and an image
belong together, and that every ELF file maps to a source in the bundle:

```sh
docker/asterisk/test/source-check.sh [--image <image>] <tarball> neopbx-asterisk-<ref>-source.tar
```

To rebuild, unpack the bundle and build from its `recipe/` folder; `README.txt` in the bundle
gives the commands. The build downloads the sources again from the same addresses and checks
them against the same pins, so it makes the same bundle.

### The source bundle

`neopbx-asterisk-<ref>-source.tar` is one file per recipe ref for both architectures. It depends
only on the recipe and the sources it names, not on the commit or the build machine; amd64 and
arm64 builds of one ref make the same file, which the publish job checks.

| Folder | Content |
|---|---|
| `recipe/` | `docker/asterisk/` as the build saw it: Dockerfile, scripts, patches, pins, keys, module list, manifest and configs. It hashes to the ref. |
| `upstream/` | The Asterisk 24.0.0 release tarball and its signature, pjproject 2.17, libsrtp 2.8.1, the two files of the Opus module, unchanged. |
| `ubuntu/` | The Ubuntu 22.04 source packages (`.dsc`, original and Debian tarballs) of every library in `lib/deps`, at the versions the build used, and Ubuntu's libtiff source the build patches and rebuilds. |
| `debian/` | The Debian 13 source packages of every package in the image's Debian base, for amd64 and arm64, including the sources named in the packages' Built-Using and Static-Built-Using fields (the Rust crates and compiler behind `sqv`). |
| `SOURCES` | One line per file: source and version, path, SHA-256 and where it was downloaded. |
| `README.txt` | What the bundle is and how to rebuild. |

The bundle holds the sources of the permissive libraries too (OpenSSL, ICU, libxml2 and the
others): every bundled binary has its source in one place, and nobody has to sort out which
licence asks for what.

The tarball's `share/neopbx/sources.txt` maps each ELF file to its sources and licence, for
example:

```
lib/deps/libspandsp.so.2 <sha256> ubuntu:spandsp=0.0.6+dfsg-2 LGPL-2.1-only
lib/libasteriskpj.so.2 <sha256> asterisk=24.0.0,pjproject=2.17 GPL-2.0-only AND GPL-2.0-or-later
```

`manifest.txt` in the recipe holds the rules. A new library or program file stops the build
until it has a rule with its source and licence.

### Which licence terms the arrangement uses

NeoPBX distributes the tarballs and images by offering them for download from a designated place
(the registry package, a workflow run's artifacts, and release assets once releases exist) and
offers the source bundle from the same place, under the same name, for as long as the binaries.
It makes no written offer.

| Licence | Parts | The option used |
|---|---|---|
| GPL-2.0 | Asterisk, pjproject (GPL-2.0-or-later), the Opus module; GPL-2.0 packages of the image's Debian base | Section 3, last paragraph: equivalent access to copy the source from the same place counts as distributing it. The source is the complete source of all modules, the interface definition files (the libraries' headers are in their source packages) and the scripts that control compilation and installation (`recipe/`). The bundle does not lean on the section's exception for operating system components: it holds the source of every library that ships with the executables, glibc in the image included. |
| LGPL-2.1 | spandsp, libxcrypt; LGPL packages of the image's Debian base | Section 4 for the libraries themselves: equivalent access to the source from the same place. Section 6(d) for Asterisk, which links them: the materials of 6(a) (the libraries' complete source and Asterisk's complete source with the recipe, so a user can change a library and rebuild, or replace the shared library in `lib/deps`) from the same place. Section 6 also asks for a notice that the library is used and under the LGPL, and a copy of the licence: `share/neopbx/sources.txt` and the library's copyright file in `share/licenses/` give the notice, `share/licenses/common-licenses/LGPL-2.1` is the text. Asterisk also names spandsp and libxcrypt with their copyright notices and points to `share/licenses/` in its startup banner, remote console welcome and command-line help. |
| GPL-3.0-or-later with the GCC Runtime Library Exception 3.1 | libgcc_s, libstdc++ (from Ubuntu's gcc-12); GPL-3.0 packages of the image's Debian base, such as bash and coreutils | The exception (section 1) lets Asterisk's code that GCC combined with these libraries be conveyed under Asterisk's terms. The two library files are object code of GPL-3.0 works themselves; section 6(d): the Corresponding Source (Ubuntu's gcc-12 source package) is offered through the same place at no further charge. Neither the tarball nor the image is a User Product, so section 6 asks for no Installation Information. |
| LGPL-3.0 | Libraries of the image's Debian base, such as GMP and Nettle (both also under GPL-2.0-or-later) | LGPL-3.0 adds permissions to GPL-3.0, so the libraries' object code follows GPL-3.0 section 6(d) as above. The Debian programs that link them are Combined Works under section 4(d)(0): the Minimal Corresponding Source and the programs' source are in the bundle, offered the way GPL-3.0 section 6(d) describes. The image has both licence texts in `/usr/share/common-licenses`. |

The licence texts travel with the binaries in `share/licenses/`, and the Debian copyright files'
references to `/usr/share/common-licenses` resolve in `share/licenses/common-licenses/`.

The base image `debian:13-slim` carries no source itself. Its apt sources name the Debian
archive snapshot it was made from (the comment `# http://snapshot.debian.org/archive/debian/20261123T000000Z`
in `/etc/apt/sources.list.d/debian.sources`), and snapshot.debian.org keeps every source package
of that snapshot. That is Debian's arrangement for the base image. NeoPBX's image redistributes
the base image's layers, so the bundle carries those sources instead of pointing to a server
NeoPBX does not run.

### Redistributing the tarball or the image

Whoever passes the tarball or the image on, changed or not, takes on the same duties:

- Keep the licence files and source notes in it: `share/licenses/`, `share/neopbx/SOURCE.txt`,
  `buildinfo.txt` and `sources.txt`, and in the image `/usr/share/doc/` and the labels.
- Pass on the source bundle of the same ref: ship it with the binary (GPL-2.0 section 3(a),
  LGPL-2.1 sections 4 and 6(a); GPL-3.0 section 6(a) on a physical medium, 6(d) for a download
  that holds both), or, when offering the binary for download,
  offer the bundle from the same place (GPL-2.0 section 3, last paragraph, LGPL-2.1 sections 4 and
  6(d), GPL-3.0 section 6(d)). For an image copied to another registry, copy the source artifact
  along: `oras copy ghcr.io/neo-stk/neopbx-asterisk:<ref>-source <registry>/<name>:<ref>-source`.
- A link to NeoPBX's registry alone is not enough for the GPL-2.0 parts: GPL-2.0 has no option for
  a third party's server, and section 3(c) needs a written offer, which NeoPBX does not make.
- A modified build is a new recipe with its own ref; its build makes its own bundle with
  `--target sources`, which is the one to pass on. An image built on top of this one adds its own
  layers, whose sources are the redistributor's to provide.

## The module list

`docker/asterisk/modules.txt` is the list. It holds 120 modules, checked against what the 24.0.0
source tree contains. NeoPBX drives every call through ARI and Stasis from Go, so Asterisk needs
SIP, media, ARI and a small dialplan, and nothing that NeoPBX builds itself.

### SIP

| Modules | Why |
|---|---|
| `res_pjproject`, `res_pjsip`, `res_pjsip_session`, `chan_pjsip`, `res_pjsip_sdp_rtp` | The SIP stack and calls. Session timers are part of `res_pjsip_session`. |
| `res_pjsip_authenticator_digest`, `res_pjsip_outbound_authenticator_digest` | Digest authentication of phones, and towards providers. |
| `res_pjsip_endpoint_identifier_user`, `res_pjsip_endpoint_identifier_ip` | Find the endpoint by user name (devices) or by source address (trunks). |
| `res_pjsip_registrar`, `res_pjsip_outbound_registration`, `res_pjsip_path` | Phones register with NeoPBX; NeoPBX registers with providers; Path for proxies and the SBC. |
| `res_pjsip_nat`, `res_pjsip_acl` | Phones and trunks behind NAT; address rules per endpoint. |
| `res_pjsip_transport_websocket` | SIP over WebSocket for the web caller and the apps. |
| `res_pjsip_caller_id`, `res_pjsip_diversion`, `res_pjsip_rfc3326` | Caller ID headers (P-Asserted-Identity, Remote-Party-ID), Diversion and History-Info for forwarded calls, Reason headers. |
| `res_pjsip_header_funcs` | `PJSIP_HEADER` for custom headers, from dialplan and through ARI channel variables. |
| `res_pjsip_refer` | Transfers phones start themselves (REFER). |
| `res_pjsip_notify` | NOTIFY to phones, for example check-sync to make them fetch provisioning again. |
| `res_pjsip_dtmf_info`, `res_pjsip_empty_info` | DTMF as SIP INFO; answering empty INFO keep-alives some phones send. |
| `res_pjsip_dlg_options` | Answering OPTIONS inside a call. |
| `res_pjsip_messaging` | SIP MESSAGE, for chat to phones and apps that speak it. |
| `res_pjsip_t38` | T.38 fax. |
| `res_pjsip_sips_contact` | Correct contacts for SIP over TLS. |
| `res_pjsip_rfc3329` | Security agreement headers (RFC 3329) on calls of endpoints with `security_negotiation = mediasec`, which Deutsche Telekom's SIP trunks ask for. |
| `res_pjsip_logger` | `pjsip set logger` for troubleshooting. |

### Subscriptions: BLF, presence, message waiting

| Modules | Why |
|---|---|
| `res_pjsip_pubsub`, `res_pjsip_exten_state` | SUBSCRIBE and NOTIFY for extension state. `res_pjsip_exten_state` requires `res_pjsip_outbound_publish`, so that is in the list too. |
| `res_pjsip_dialog_info_body_generator`, `res_pjsip_pidf_body_generator`, `res_pjsip_xpidf_body_generator`, `res_pjsip_pidf_digium_body_supplement`, `res_pjsip_pidf_eyebeam_body_supplement` | The BLF and presence formats desk phones ask for (dialog-info, PIDF, XPIDF). |
| `res_pjsip_mwi`, `res_pjsip_mwi_body_generator`, `res_mwi_external` | Message waiting lamps. NeoPBX's voicemail sets the counts through ARI mailboxes, which need `res_mwi_external`. |

### The caller's place

| Modules | Why |
|---|---|
| `res_geolocation`, `res_pjsip_geolocation` | The caller's address with an emergency call. They load only while a line sends it ([asterisk-config.md](asterisk-config.md#a-line-that-sends-the-callers-place)). |

### Media

| Modules | Why |
|---|---|
| `res_rtp_asterisk` | RTP with ICE and DTLS (pjproject's ICE, OpenSSL's DTLS) for WebRTC. |
| `res_srtp` | SRTP, built against libsrtp 2.8.1 with OpenSSL, AES-GCM included. |
| `res_rtp_multicast`, `chan_rtp` | Multicast paging to phones; `chan_rtp` also carries ARI external media over RTP. |
| `res_stun_monitor` | Follows the public address through STUN when NeoPBX sets a STUN server. |
| `res_timing_timerfd` | Timing for mixing and playback (Linux timerfd). |
| `res_crypto` | Keys for TLS helpers and signed data. |

### ARI and Stasis

| Modules | Why |
|---|---|
| `res_http_websocket`, `res_websocket_client` | Asterisk's WebSocket server (ARI events, SIP over WebSocket) and client (`chan_websocket` can connect out). |
| `res_stasis`, `app_stasis`, `res_stasis_answer`, `res_stasis_playback`, `res_stasis_recording`, `res_stasis_snoop`, `res_stasis_device_state`, `res_stasis_mailbox` | The Stasis core: answer, playback, recording, snoop (listen and whisper), device states for BLF, mailboxes for message waiting. |
| `res_ari`, `res_ari_model`, `res_ari_applications`, `res_ari_asterisk`, `res_ari_bridges`, `res_ari_channels`, `res_ari_device_states`, `res_ari_endpoints`, `res_ari_events`, `res_ari_mailboxes`, `res_ari_playbacks`, `res_ari_recordings`, `res_ari_sounds` | Every ARI resource, including asterisk/modules and reload. |
| `chan_bridge_media` | The announcer and recorder channels ARI uses to play into and record a bridge. |
| `chan_audiosocket`, `res_audiosocket`, `chan_websocket` | External media for speech: AudioSocket over TCP and media over WebSocket. |

### Bridging

`bridge_simple` (two parties), `bridge_softmix` (conferences, three-way calls, whisper),
`bridge_native_rtp` (media flows directly between endpoints when nothing needs to touch it),
`bridge_holding` (holding bridges for queues and parking with music on hold).

### Codecs and formats

| Modules | Why |
|---|---|
| `codec_ulaw`, `codec_alaw`, `codec_a_mu` | G.711, both laws and between them. |
| `codec_g722` | G.722 wideband, the common HD codec of desk phones. |
| `codec_gsm` | GSM, for old prompts and some trunks. |
| `codec_resample` | Changing sample rates (8, 16, 48 kHz). |
| `codec_opus_open_source` | Opus transcoding, see below. |
| `res_format_attr_opus`, `res_format_attr_g729`, `res_format_attr_h263`, `res_format_attr_h264`, `res_format_attr_vp8` | SDP attributes for Opus, for G.729 passed through, and for video passed through between users. |
| `format_wav`, `format_wav_gsm`, `format_sln`, `format_pcm`, `format_gsm`, `format_ogg_vorbis` | Sound files: WAV, raw signed linear, raw G.711 and G.722 (`format_pcm`), GSM, Ogg Vorbis. |

Opus: Asterisk ships only the Opus SDP attributes. Its `codec_opus` is a closed binary downloaded
from Sangoma, which NeoPBX does not ship. The build uses the open-source module from
traud/asterisk-opus (GPL-2.0, by Lorenzo Miniero, based on libopus) instead. It compiles unchanged
against Asterisk 24 and the check proves both translation directions. The project has had no commit
since 2021, so it is pinned by commit and checksum. If it breaks with a later Asterisk, Opus falls
back to pass-through only: NeoPBX must then not offer Opus on endpoints whose calls it records or
bridges to G.711 or G.722.

G.729 passes through only. The open-source bcg729 is GPL-3.0, which cannot be combined with
Asterisk's GPL-2.0.

### Music on hold, fax, storage, dialplan, logging

| Modules | Why |
|---|---|
| `res_musiconhold` | Music on hold from files NeoPBX manages. |
| `res_fax`, `res_fax_spandsp` | T.38 and G.711 fax with spandsp (LGPL-2.1). |
| `res_sorcery_config`, `res_sorcery_memory`, `res_sorcery_memory_cache`, `res_sorcery_astdb` | Where PJSIP keeps its objects: config files, memory, the contact cache and astdb for registrations. Realtime is not needed. |
| `pbx_config` | Reads the generated `extensions.conf`. |
| `app_dial`, `app_playback`, `app_stack`, `app_verbose` | The failsafe: dial the emergency trunk or the fallback, play a notice, Gosub for pre-dial handlers that set headers, log that the failsafe ran. Hangup, NoOp, Goto, GotoIf, Set, Answer, Busy and Congestion are built into the core. |
| `func_callerid`, `func_channel`, `func_strings`, `func_logic` | CALLERID, CHANNEL, string functions, IF. |
| `func_global` | GLOBAL, with which the failsafe notes when an emergency call went out ([engine.md](engine.md#a-line-that-is-gone)). |
| `func_hangupcause` | HANGUPCAUSE_KEYS, with which the server sees whether anything came back from a line that got an emergency call with a place. |
| `func_pjsip_aor`, `func_pjsip_contact`, `func_pjsip_endpoint` | PJSIP_AOR, PJSIP_CONTACT, PJSIP_ENDPOINT. `PJSIP_DIAL_CONTACTS` comes with `chan_pjsip`, `PJSIP_HEADER` with `res_pjsip_header_funcs`. |
| `func_devstate`, `func_presencestate` | Custom device and presence states as hint sources for BLF and presence. |
| `func_talkdetect`, `func_volume` | Talk detection events through ARI; volume for listen and whisper. |
| `res_security_log` | Security events (failed authentication and the like) in the log, for NeoPBX's attack protection. |

The logger, the manager (AMI), CDR and CEL are part of the core and cannot be left out. NeoPBX
turns AMI off (`manager.conf`: `enabled = no`) because nothing needs it, and turns CDR and CEL off
(`cdr.conf`, `cel.conf`) because it writes its own call journal.

### Left out

| What | Why |
|---|---|
| `app_voicemail`, `app_queue`, `app_confbridge`, `app_meetme`, `res_parking`, `app_page`, `app_directed_pickup`, `app_followme`, `app_mixmonitor`, `app_chanspy` | NeoPBX builds voicemail, queues, conferences, parking, paging, pickup, forwarding, recording and listening in Go on ARI. |
| CDR and CEL backends (`cdr_*`, `cel_*`, `res_cdrel_custom`) | NeoPBX writes its own call journal. |
| `chan_iax2`, `chan_dahdi`, `chan_unistim`, `chan_motif`, `chan_console`, the addons `chan_mobile` and `chan_ooh323` | Old or hardware channel drivers. |
| `res_odbc`, `res_config_*`, `res_realtime`, `res_sorcery_realtime`, `pbx_realtime` | No realtime; NeoPBX writes configuration files. |
| `res_snmp`, `res_xmpp`, `res_calendar*`, `res_corosync`, `res_hep*`, `res_statsd`, `res_prometheus` | Not used. NeoPBX has its own metrics. |
| `res_phoneprov`, `res_pjsip_phoneprov_provider`, `res_pjsip_config_wizard` | NeoPBX provisions phones and writes full PJSIP objects itself. |
| `res_stir_shaken`, `res_pjsip_stir_shaken` | US caller authentication; needs libjwt. |
| `res_pjsip_geolocation`, `res_pjsip_aoc`, `res_pjsip_one_touch_record_info`, `res_pjsip_send_to_voicemail`, `res_pjsip_publish_asterisk`, `res_pjsip_history` | Not used by NeoPBX. |
| `res_pjsip_endpoint_identifier_anonymous` | Would let unauthenticated calls in. |
| `res_pjsip_maintenance` | Controlled only through AMI and the CLI. |
| `res_agi`, `res_manager_*`, `res_mwi_external_ami`, `res_clioriginate` | AGI and AMI helpers; NeoPBX uses ARI. |
| `res_http_media_cache`, `res_curl`, `func_curl` | Playback from URLs; NeoPBX serves its files locally. Would add libcurl. |
| `res_speech*`, `res_aeap*`, `app_speech_utils` | Speech goes through external media. |
| `app_stasis_broadcast`, `res_stasis_broadcast`, `res_stasis_test` | One ARI application; test-only module. |
| `pbx_ael`, `pbx_lua`, `pbx_dundi`, `pbx_spool`, `pbx_loopback` | Other dialplan sources; call files. |
| `res_timing_pthread` and the DAHDI timing module | `res_timing_timerfd` is the better timer on Linux. |
| `codec_speex`, `codec_ilbc`, `codec_g726`, `codec_adpcm`, `codec_lpc10`, `codec_codec2` | Not used by phones or providers NeoPBX supports. |
| `format_mp3` | An addon with a licence problem. |
| The Asterisk sound and music packages | NeoPBX renders its own prompts; the packages would be downloaded at install time. |

## Licences of the bundled libraries

The tarball and image carry the notices for Asterisk and its bundled components under
`share/licenses/`. The full shared library inventory is in `share/neopbx/libraries.txt`, and
`share/neopbx/sources.txt` maps every ELF file to its sources and licence. The source of all of it,
and of the image's Debian base, is the source bundle of the same ref
([Getting the source](#getting-the-source)). NeoPBX runs Asterisk as a separate program and uses
its network interfaces.

The bundled libraries under the GPL or LGPL are spandsp and libxcrypt (LGPL-2.1), and libgcc_s
and libstdc++ (GPL-3.0-or-later with the GCC Runtime Library Exception, which allows linking
them into programs under other licences). Each of them still requires its own source to be
available to whoever receives the binary; [the source offer](#which-licence-terms-the-arrangement-uses)
says how. The licence notes in `share/licenses/` are Debian's copyright files for the whole source
package, so some name other licences for parts the tarball does not contain.

Asterisk is GPL-2.0-only. Its `LICENSE` says: "Specific permission is also granted to link
Asterisk with OpenSSL, OpenH323 UniMRCP, and/or the UW IMAP Toolkit and distribute the resulting
binary files." Sangoma grants it for Asterisk's own code. OpenSSL 3.0.2 is Apache-2.0. The FSF
lists Apache-2.0 as compatible with GPLv3 and incompatible with GPLv2 without an additional
permission. GPLv2 section 3 excludes certain system components from corresponding source unless
the component accompanies the executable. The tarball supplies its own OpenSSL, so this build
looks to the explicit linking grants. Sources: [Asterisk licence](https://github.com/asterisk/asterisk/blob/24.0.0/LICENSE),
[OpenSSL licence](https://github.com/openssl/openssl/blob/openssl-3.0.2/LICENSE.txt),
[FSF licence list](https://www.gnu.org/licenses/license-list.html#apache2),
[GPLv2 section 3](https://www.gnu.org/licenses/old-licenses/gpl-2.0.html#section3).

Teluu offers pjproject under GPL-2.0-or-later or a separately negotiated licence. The 2.17 source
has GPLv2 in `COPYING` and GPL-2.0-or-later in the OpenSSL backend's source header. Teluu's
licence page adds: "As a special exception to GPL, the author of the SOFTWARE gives permission to
link the SOFTWARE with Open Source Third Party Software in the following section, and distribute
the linked combinations." Its third-party list names OpenSSL and says the OpenSSL licence is
"deemed to be incompatible with GPL (hence we give explicit permission to link with it)". The
exception is published only on docs.pjsip.org: the 2.17 source tarball does not contain it, and
its `README.md` links to the licence page. The tarball therefore carries the exception's text and
both addresses in `share/licenses/pjproject/README`. Choosing GPLv3 for pjproject alone would
still leave Asterisk's GPL-2.0-only terms to satisfy. Whether the published grant covers this
repackaged combination is a judgement for the owner or counsel before public distribution.
Sources: [pjproject 2.17 source header](https://github.com/pjsip/pjproject/blob/2.17/pjlib/src/pj/ssl_sock_ossl.c),
[Teluu's special exception](https://docs.pjsip.org/en/latest/overview/license_pjsip.html#special-exception),
[Teluu's OpenSSL entry](https://docs.pjsip.org/en/latest/overview/license_3rd_party.html#openssl),
[Teluu's dual licence](https://www.pjsip.org/licensing.htm).

Asterisk 24's bundled build passes `--with-ssl` to pjproject when Asterisk finds OpenSSL and
links the pjproject objects into `libasteriskpj.so.2`. Sangoma's FreePBX 17
`asterisk22-core` binary package (22.12.0-1.sng12, amd64) also includes `libasteriskpj.so.2`
with `DT_NEEDED` entries for `libssl.so.3` and `libcrypto.so.3`. That package uses the system
copies. It shows how Sangoma builds its package. The licences and grants above govern this
bundle. Sources: [Asterisk configure logic](https://github.com/asterisk/asterisk/blob/24.0.0/third-party/pjproject/configure.m4),
[Asterisk link rule](https://github.com/asterisk/asterisk/blob/24.0.0/main/Makefile),
[Sangoma package inspected](https://deb.freepbx.org/freepbx17-prod/pool/main/a/asterisk22-core/asterisk22-core_22.12.0-1.sng12_amd64.deb).

### A GnuTLS build trial

The trial installed Ubuntu's `libgnutls28-dev` and passed
`PJPROJECT_CONFIGURE_OPTS=--with-gnutls=/usr` to Asterisk's configure. The stock link rule
failed with undefined GnuTLS symbols. Replacing `$(OPENSSL_LIB)` with `-lgnutls` in the Linux
`libasteriskpj` link rule produced a working build. The resulting `libasteriskpj.so.2`
required GnuTLS. Asterisk's HTTP, DTLS and SRTP code still used OpenSSL. The tarball gained
nine shared libraries. Sources: [pjproject 2.17 configure](https://github.com/pjsip/pjproject/blob/2.17/aconfigure.ac),
[Asterisk DTLS code](https://github.com/asterisk/asterisk/blob/24.0.0/res/res_rtp_asterisk.c).

The trial booted with all 120 modules and bound the SIP TLS port, but the TLS 1.2 client
received an unexpected EOF. A SIP INVITE over WebSocket returned 200 OK. The call's DTLS 1.2
handshake negotiated `SRTP_AES128_CM_SHA1_80`. Asterisk also rejected SHA-256 and SHA-512/256
SIP digest configuration. The same TLS, WebSocket, DTLS and digest checks passed with the
OpenSSL backend. pjproject 2.17 enables those two digest algorithms only with its OpenSSL
backend. [pjproject 2.17 digest implementation](https://github.com/pjsip/pjproject/blob/2.17/pjsip/src/pjsip/sip_auth_client.c)

The recipe keeps pjproject on OpenSSL. Switching to GnuTLS would need fixes for SIP TLS and
both SHA digest algorithms, plus the extra runtime libraries. Linking against the host's
OpenSSL would give up control of the library version and require checks against each supported
system version. Teluu also offers a negotiated licence if the owner needs terms beyond the
published grant. [Teluu alternative licence](https://docs.pjsip.org/en/latest/overview/license_pjsip.html#alternative-license)

### Fax and Opus

SpanDSP (LGPL-2.1-only) uses G3/G4 TIFF fax pages. The build recompiles Ubuntu's patched libtiff
with JBIG support disabled and Ubuntu's symbol version script, using the compiler's defaults
instead of Ubuntu's package build flags. This removes GPL-2.0-or-later libjbig from the tarball.
The build checks the library dependencies and the runtime check verifies that both fax modules
load and SpanDSP reports T.38 and G.711. libtiff uses the libtiff licence. libsrtp uses BSD-3-Clause.

The two files used from traud/asterisk-opus carry GPL notices. The codec (Copyright 2014 Lorenzo
Miniero) says it is "distributed under the terms of the GNU General Public License Version 2. See
the LICENSE file at the top of the source tree." That is Asterisk's standard module header. In
the traud/asterisk-opus tree, the file at the top is the plain GPLv2 text without an OpenSSL
grant. In Asterisk's own tree it would be Asterisk's `LICENSE` with the grant. Which tree the
author meant is a judgement call that the files do not settle. The module links libopus
(BSD-3-Clause) and runs inside the Asterisk process, which links OpenSSL. The owner or counsel
should confirm the distribution terms for that combination. Sources: [Codec source](https://github.com/traud/asterisk-opus/blob/a959f072d3f364be983dd27e6e250b038aaef747/codecs/codec_opus_open_source.c),
[Sample header](https://github.com/traud/asterisk-opus/blob/a959f072d3f364be983dd27e6e250b038aaef747/codecs/ex_opus.h),
[Opus module licence](https://github.com/traud/asterisk-opus/blob/a959f072d3f364be983dd27e6e250b038aaef747/LICENSE).

## Changing the recipe

- Another Asterisk release: change the three `ASTERISK_*` lines, the pjproject lines if the release
  names a new pjproject in `third-party/versions.mak`, and `SOURCE_DATE_EPOCH`.
- Another module: add it to `modules.txt` with its reason in the tables above. The build fails if
  menuselect cannot build it; the tests fail if it does not load with the test configuration. A
  module that pulls in a new library also needs a line in `manifest.txt` with the library's Ubuntu
  source package and licence; the build names the file that lacks one.
- Library security fixes: move `SNAPSHOT` in `packages.sh` forward. To update libtiff, also update
  its version and source checksums in `versions.env`.
- Another base image: change the `RUN_BASE` digest. Its packages come from the Debian snapshot the
  new base image names. The image build stops with the source packages missing from
  `debian-sources.txt`; `test/debian-sources.sh <image>` prints the full list for amd64 and arm64
  from an image built on the new base (it only reads the dpkg status file, so arm64 needs no
  emulation).

Each of these changes the recipe ref, so the build workflow publishes a new image on the next push
to main.
