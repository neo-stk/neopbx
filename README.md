<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo/logo-on-dark.svg">
    <img src="docs/assets/logo/logo-on-light.svg" alt="NeoPBX" height="64">
  </picture>
</p>

NeoPBX is a phone system you run yourself: a Go server with a web console, a web caller and apps,
on top of Asterisk. Everything it does can be done through the API, the command line and the web
console.

Its first release candidates are out for testing before 1.0: the server's 1.0.0-rc.1 and the
desktop app's desktop-v1.0.0-rc.1 for Windows and Linux.

## What is in this repository

| Folder | What it is |
|---|---|
| `neopbx-server/` | The server: call engine, API, command line and console in one Go binary |
| `relay/` | The [mobile push relay](docs/push-relay.md) and its local Apple and Google fakes |
| `web-ui/` | The web console: SvelteKit app, components, shell and their tests ([web-ui/README.md](web-ui/README.md)) |
| `apps/` | The desktop app (`apps/desktop`) and the click to call browser extension (`apps/browser-extension`) ([docs](docs/apps.md)) |
| `docker/` | Container builds: the server's image, and `docker/asterisk/`, NeoPBX's own Asterisk build ([docs](docs/asterisk-build.md)) |
| `install/` | The installer, the Docker Compose install (manager script, compose file) and the native install with systemd units ([docs](docs/install.md)) |
| `deploy/helm/` | The Helm chart and its checks for Kubernetes ([docs](docs/kubernetes.md)) |
| `docs/` | Notes for people who work on NeoPBX |
| `.github/` | The checks every pull request runs |

## Trying it

NeoPBX runs on Debian 12 and 13 and Ubuntu 22.04 and 24.04, with Docker Compose or natively as
two systemd units. Install a release on a machine whose SIP, RTP and console ports are free:

```sh
curl -fsSLO https://github.com/neodeskapp/neopbx/releases/download/v1.0.0-rc.1/install.sh
sudo bash install.sh --release 1.0.0-rc.1            # Docker Compose
sudo bash install.sh --native --release 1.0.0-rc.1   # systemd units, without Docker
```

The installer checks the release's signature and every file it uses. A Docker install updates to a
newer release with `sudo /opt/neopbx/neopbx-docker.sh update --release X.Y.Z`, which the Updates
page shows; a native install takes it from the Updates page. The [releases](https://github.com/neodeskapp/neopbx/releases) also
have VM images for Proxmox VE, VMware, Hyper-V and VirtualBox ([docs/vm-image.md](docs/vm-image.md)).
To run a build of main or your own instead, see [docs/install.md](docs/install.md).

The installer says where the console is and where the owner's first password is.
[docs/install.md](docs/install.md) has the ports, the settings, HTTPS behind a reverse proxy,
updates and what is not there yet.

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
