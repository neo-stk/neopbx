<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo/logo-on-dark.svg">
    <img src="docs/assets/logo/logo-on-light.svg" alt="NeoPBX" height="64">
  </picture>
</p>

NeoPBX is a phone system you run yourself: a Go server with a web console, a web caller and apps,
on top of Asterisk. Everything it does can be done through the API, the command line and the web
console.

It is being built and has no release yet. Don't run it for real calls.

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

NeoPBX runs on Linux with Docker Compose. There is no release yet, so build the images from a
checkout and install them on a Debian 12/13 or Ubuntu 22.04/24.04 machine whose SIP, RTP and
console ports are free:

```sh
docker build -f docker/Dockerfile -t ghcr.io/neodeskapp/neopbx:$(cat VERSION) .
mkdir -p images
docker save -o images/server.tar ghcr.io/neodeskapp/neopbx:$(cat VERSION)
docker save -o images/asterisk.tar "$(docker/asterisk/get.sh)"
sudo install/install.sh --images-from images --load-unchecked-images
```

Without Docker, the native install runs the server and Asterisk as two systemd units:
`sudo install/install.sh --native --download` installs the build of main the installer pins, and
`--native --from DIR` installs a server binary and an Asterisk tarball you built.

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
