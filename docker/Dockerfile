# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e
#
# The NeoPBX server image: the web app built and embedded, the Go binary,
# and a small runtime that runs it as the unprivileged user neopbx. Asterisk
# runs next to it in its own container (docker/asterisk); install/compose.yml
# puts the two together. docs/install.md describes both.
#
# Build from the repository's root, for one platform or both:
#
#   docker build -f docker/Dockerfile -t neopbx:dev .
#   docker buildx build -f docker/Dockerfile --platform linux/amd64,linux/arm64 .
#
# The web app and the Go binary are built on the build machine's platform
# and cross-compiled, so a multi-arch build runs only the last stage under
# emulation.

# The Node.js of .node-version, which CI tests the console with. CI fails
# when the two differ; move the digest with the version.
ARG NODE_VERSION=22.23.5
ARG NODE_IMAGE=node:${NODE_VERSION}-alpine3.24@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a
ARG GO_IMAGE=golang:1.26.12-alpine3.24@sha256:f473c015711368d851c672cbbffac9492ca04923772cac4ca142e41a1c18f183
ARG RUN_BASE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

# ---- The web app ----
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web
WORKDIR /src/web-ui
# npm 10 (bundled with Node 22) fails to resolve this dependency tree
COPY web-ui/package.json web-ui/package-lock.json ./
RUN npx -y npm@11.6.2 ci --no-audit --no-fund
COPY web-ui/ ./
RUN npx -y npm@11.6.2 run build

# ---- The Go binary ----
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS server
ARG TARGETOS
ARG TARGETARCH
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src/neopbx-server
COPY neopbx-server/go.mod neopbx-server/go.sum ./
COPY relay/go.mod /src/relay/go.mod
COPY neopbx-server/third_party/dave-go/go.mod ./third_party/dave-go/go.mod
COPY neopbx-server/third_party/go-smb2/go.mod ./third_party/go-smb2/go.mod
COPY relay/protocol/ /src/relay/protocol/
# proxy.golang.org breaks a download stream now and then (#773): up to three
# tries. A missing module or one that does not match go.sum fails all three.
RUN for try in 1 2 3; do \
		go mod download && exit 0; \
		echo "go mod download failed, try $try of 3"; \
		[ "$try" = 3 ] || sleep $((try * 15)); \
	done; \
	exit 1
COPY neopbx-server/ ./
COPY --from=web /src/web-ui/build /src/web-ui/build
# The version is the one in internal/productversion/VERSION. COMMIT and
# BUILD_DATE name the build; the publish workflows set both, BUILD_DATE to
# the commit's time. It is also the time of every embedded file, so a build
# of the same commit gives the same binary, byte for byte.
ARG COMMIT=
ARG BUILD_DATE=
# Go's build cache outlives the step: a build of nearly the same sources, as
# CI makes for its updates, compiles only what differs. The cache goes by
# content, so the binary is the same with or without it.
RUN --mount=type=cache,target=/root/.cache/go-build \
	go run ./cmd/embed-webui -from /src/web-ui/build -date "$BUILD_DATE"
RUN --mount=type=cache,target=/root/.cache/go-build \
	built="${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%S.000Z)}" \
	&& GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath \
		-ldflags "-s -w -X main.Commit=${COMMIT} -X main.BuildDate=${built}" \
		-o /out/neopbx-server .

# ---- The binary alone, for the native install ----
# docker buildx build -f docker/Dockerfile --target binary --output type=local,dest=dist .
FROM scratch AS binary
COPY --from=server /out/neopbx-server /neopbx-server

# ---- The sound packs ----
# The prompts and the music on hold, fetched from the registry by the
# SHA-256 that neopbx-server/prompts/packs.json pins (docs/prompts.md).
# The server installs them into its media folder at the start. This stage
# reads only the lock, so its layer stays cached until the lock changes.
FROM --platform=$BUILDPLATFORM ${RUN_BASE} AS sounds
RUN apk add --no-cache curl jq
COPY neopbx-server/prompts/packs.json /tmp/packs.json
COPY --chmod=0755 docker/fetch-sounds.sh /usr/local/bin/fetch-sounds
RUN mkdir -p /out/sounds && fetch-sounds /tmp/packs.json /out/sounds

# ---- The runtime ----
FROM ${RUN_BASE} AS image
# The server's own user, and Asterisk's group, which it must be a member of:
# Asterisk reads the configuration the server writes through its group, and
# the server reaches Asterisk's control socket through it (docs/pbx-link.md).
# ASTERISK_GID must match the Asterisk image's (5060).
ARG UID=5061
ARG GID=5061
ARG ASTERISK_GID=5060
# postgresql18-client: pg_dump and psql for backups of a PostgreSQL
# database (docs/backup.md). They work with servers up to version 18.
# poppler-utils: pdfinfo and pdftoppm draw PDF files people send as faxes;
# the server runs them under resource limits and never on a fax it
# received (docs/fax.md). nftables: the server drops blocked addresses' SIP
# packets in the firewall, only where compose.yml grants it NET_ADMIN
# (docs/security.md).
RUN apk add --no-cache ca-certificates tzdata su-exec setpriv postgresql18-client poppler-utils nftables \
	&& addgroup -S -g "$ASTERISK_GID" asterisk \
	&& addgroup -S -g "$GID" neopbx \
	&& adduser -S -D -H -u "$UID" -G neopbx -h /var/lib/neopbx -s /sbin/nologin neopbx \
	&& addgroup neopbx asterisk \
	&& mkdir -p /var/lib/neopbx /etc/asterisk /var/spool/asterisk /var/lib/asterisk /run/asterisk \
	&& chown neopbx:neopbx /var/lib/neopbx && chmod 0700 /var/lib/neopbx \
	&& chown neopbx:asterisk /etc/asterisk && chmod 2750 /etc/asterisk \
	&& chown "$ASTERISK_GID:$ASTERISK_GID" /var/spool/asterisk /var/lib/asterisk /run/asterisk \
	&& chmod 0750 /var/spool/asterisk /var/lib/asterisk /run/asterisk

COPY --from=server /out/neopbx-server /usr/local/bin/neopbx-server
COPY --from=sounds /out/sounds/ /usr/share/neopbx/sounds/
# The same binary started as "neopbx" is the command line
RUN ln -s neopbx-server /usr/local/bin/neopbx
COPY --chmod=0755 docker/entrypoint.sh /usr/local/bin/neopbx-entrypoint
COPY --chmod=0755 docker/healthcheck.sh /usr/local/bin/neopbx-health

LABEL org.opencontainers.image.title="neopbx" \
	org.opencontainers.image.description="The NeoPBX server: call engine, API, command line and web console" \
	org.opencontainers.image.source="https://github.com/neo-stk/neopbx" \
	org.opencontainers.image.licenses="AGPL-3.0-or-later" \
	org.opencontainers.image.version="1.4.1-dev.56"

# In a container the server listens on every address of its network; with
# the compose file that is the host's network. The data folder is a volume.
ENV NEOPBX_HOST=0.0.0.0 \
	NEOPBX_INSTALL_KIND=docker \
	NEOPBX_DATA_DIR=/var/lib/neopbx
WORKDIR /var/lib/neopbx
EXPOSE 3376/tcp 443/tcp 80/tcp
HEALTHCHECK --interval=10s --timeout=5s --start-period=60s --start-interval=2s --retries=3 \
	CMD ["/usr/local/bin/neopbx-health"]
# The entrypoint starts as root, gives the data folder and Asterisk's
# shared folders their owner and mode, and runs the server as neopbx.
ENTRYPOINT ["/usr/local/bin/neopbx-entrypoint"]
CMD ["neopbx-server"]
