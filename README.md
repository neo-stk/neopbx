<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo/logo-on-dark.svg">
    <img src="docs/assets/logo/logo-on-light.svg" alt="NeoPBX" height="64">
  </picture>
</p>

NeoPBX is a phone system you run yourself: a Go server with a web console, a web caller and apps,
on top of Asterisk. Everything it does can be done through the API, the command line and the web
console.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/web-caller-dark.png">
  <img src="docs/assets/readme/web-caller-light.png" alt="The web caller: a running call at the top, the team with who is free, and a person's page with buttons to call, transfer and chat" width="100%">
</picture>

There are apps for Windows, Linux and Android, and desk phones work over SIP. The
[website](https://neopbx.org) shows what it can do, and the [docs](https://docs.neopbx.org) say how to
set it up and run it.

## Install

On Debian 12 or 13 or Ubuntu 22.04 or 24.04:

```sh
curl -fsSL https://neopbx.org/install | sudo bash
```

This installs the newest release with Docker Compose. The installer checks the release's signature
and every file it uses, and says at the end where the console is and where the owner's first
password is. Free up the [ports NeoPBX uses](https://docs.neopbx.org/development/ports/) first.

The [download page](https://neopbx.org/download/) has the other ways: without Docker, as a virtual
machine, and the apps. To run a build of main or your own, see [docs/install.md](docs/install.md).

## What is in this repository

| Folder | What it is |
|---|---|
| `neopbx-server/` | The server: call engine, API, command line and console in one Go binary |
| `relay/` | The [mobile push relay](docs/push-relay.md) and its local Apple and Google fakes |
| `web-ui/` | The web console: SvelteKit app, components, shell and their tests ([web-ui/README.md](web-ui/README.md)) |
| `apps/` | The desktop app (`apps/desktop`), the phone app (`apps/mobile`) and the click to call browser extension (`apps/browser-extension`) ([docs](docs/apps.md)) |
| `docker/` | Container builds: the server's image, and `docker/asterisk/`, NeoPBX's own Asterisk build ([docs](docs/asterisk-build.md)) |
| `install/` | The installer, the Docker Compose install (manager script, compose file) and the native install with systemd units ([docs](docs/install.md)) |
| `deploy/helm/` | The Helm chart and its checks for Kubernetes ([docs](docs/kubernetes.md)) |
| `docs/` | Notes for people who work on NeoPBX |
| `.github/` | The checks every pull request runs |

## Working on it

```sh
cd neopbx-server
go vet ./...
go test ./...
go run ./cmd/repotool help
```

Every change is a pull request against `main`. "CI passed" is the check a merge waits for.

## Licence

AGPL-3.0, see [LICENSE](LICENSE) and [NOTICE.md](NOTICE.md). Enterprise features that need a licence key are in this repository under the same licence; the name and logo are covered by the [trademark policy](TRADEMARKS.md). Contributors sign a [Contributor License Agreement](CONTRIBUTING.md#contributor-license-agreement).
