# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e
#
# NeoPBX's Asterisk: one build, three outputs.
#
#   docker buildx build --target tarball --output type=local,dest=dist docker/asterisk
#     writes neopbx-asterisk-<version>-linux-<arch>.tar.gz, the tree under
#     /opt/neopbx/asterisk that the native install unpacks.
#   docker buildx build --target image -t neopbx-asterisk:dev docker/asterisk
#     builds the container image from that same tarball.
#   docker buildx build --target sources --output type=local,dest=dist docker/asterisk
#     writes neopbx-asterisk-<ref>-source.tar, the complete corresponding
#     source of the tarball and the image (source-bundle.sh).
#
# docs/asterisk-build.md explains the recipe. ref.sh prints the image tag for
# this recipe; get.sh pulls that image or builds it here.

# Ubuntu 22.04 has the oldest glibc (2.35) of the systems NeoPBX supports, so
# what is built here runs on all of them.
ARG BUILD_BASE=ubuntu:22.04@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb
ARG RUN_BASE=debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
# The server's Go (docker/Dockerfile)
ARG GO_IMAGE=golang:1.26.12-alpine3.24@sha256:f473c015711368d851c672cbbffac9492ca04923772cac4ca142e41a1c18f183

# The launcher's log filter (logfilter/, decision P154a): Go without cgo,
# so one static program runs on every system the tree goes to.
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS logfilter
ARG TARGETARCH
COPY logfilter/ /src/
RUN cd /src && CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH GOTOOLCHAIN=local \
	go build -trimpath -ldflags=-s -o /out/neopbx-asterisk-log . && \
	cp "$(go env GOROOT)/LICENSE" /out/go-LICENSE

FROM ${BUILD_BASE} AS build
COPY packages.sh /recipe/
RUN /recipe/packages.sh
COPY versions.env /recipe/
COPY keys/ /recipe/keys/
COPY fetch.sh /recipe/
RUN /recipe/fetch.sh /recipe
# The recipe's tag goes into Asterisk's build user (build.sh), which the
# server reads
ARG RECIPE_REF=unknown
COPY modules.txt build.sh asterisk-launcher.sh openssl.cnf sort-xml-docs.patch lgpl-notices.patch defer-register.patch bulk-registration.patch refer-replaces-channel.patch refuse-replaces.patch message-limits.patch end-subscriptions.patch hidden-caller.patch rtp-timeout-any-stream.patch silent-line.patch pjproject-order.patch pjproject-object-dirs.patch res_pjsip_neopbx_limits.c res_neopbx_names.c recorder-time.patch line-check.patch signed-source.patch /recipe/
COPY --from=logfilter /out/ /recipe/logfilter-build/
RUN /recipe/build.sh /recipe
COPY bundle.sh manifest.sh manifest.txt /recipe/
RUN /recipe/bundle.sh /recipe && /recipe/manifest.sh /recipe

# The Ubuntu source packages of the libraries in lib/deps.
FROM build AS ubuntu-sources
RUN --mount=type=bind,source=fetch-sources.sh,target=/mnt/fetch-sources.sh \
	/mnt/fetch-sources.sh ubuntu /build/ubuntu-sources.txt /bundle

# The image's Debian base: the base image and ca-certificates, from the
# Debian snapshot the base image was made from.
FROM ${RUN_BASE} AS base
# Asterisk runs as this user. Folders mounted for data must be writable by it.
ARG UID=5060
ARG GID=5060
RUN --mount=type=bind,source=image-packages.sh,target=/mnt/recipe/image-packages.sh \
	--mount=type=bind,source=debian-sources.txt,target=/mnt/recipe/debian-sources.txt \
	/mnt/recipe/image-packages.sh /mnt/recipe
RUN groupadd --system --gid "$GID" asterisk \
	&& useradd --system --uid "$UID" --gid asterisk --home-dir /var/lib/asterisk \
		--no-create-home --shell /usr/sbin/nologin asterisk \
	&& mkdir -p /etc/asterisk /var/lib/asterisk /var/spool/asterisk /var/log/asterisk \
		/run/asterisk /var/cache/asterisk \
	&& chown asterisk:asterisk /var/lib/asterisk /var/spool/asterisk /var/log/asterisk \
		/run/asterisk /var/cache/asterisk \
	&& chmod 0750 /var/lib/asterisk /var/spool/asterisk /var/log/asterisk \
		/run/asterisk /var/cache/asterisk

# The Debian source packages of the image's base, for both architectures.
FROM base AS debian-sources
RUN --mount=type=bind,source=fetch-sources.sh,target=/mnt/fetch-sources.sh \
	--mount=type=bind,source=debian-sources.txt,target=/mnt/debian-sources.txt \
	/mnt/fetch-sources.sh debian /mnt/debian-sources.txt /bundle

# The source bundle, then the tarball, which names the bundle's SHA-256.
# The bundle holds the whole build context (.dockerignore leaves out test/
# and the notes), so every file of the recipe is part of it.
FROM build AS pack
ARG RECIPE_REF=unknown
RUN --mount=type=bind,target=/mnt/recipe \
	--mount=type=bind,from=ubuntu-sources,source=/bundle,target=/mnt/ubuntu \
	--mount=type=bind,from=debian-sources,source=/bundle,target=/mnt/debian \
	/mnt/recipe/source-bundle.sh /mnt/recipe /mnt/ubuntu /mnt/debian "$RECIPE_REF"
# The commit only lands in buildinfo.txt and SOURCE.txt, so a new commit
# does not rebuild.
ARG RECIPE_COMMIT=unknown
RUN --mount=type=bind,target=/mnt/recipe \
	/mnt/recipe/pack.sh /mnt/recipe "$RECIPE_COMMIT"

FROM scratch AS tarball
COPY --from=pack /out/ /

FROM scratch AS sources
COPY --from=pack /source/ /

FROM base AS image
ARG ASTERISK_VERSION=unknown
# The workflow passes what it publishes; the build stops when the tarball
# names something else. A local build leaves them "unknown".
ARG RECIPE_REF=unknown
ARG RECIPE_COMMIT=unknown
ARG SOURCE_REF=unknown
ARG SOURCE_DIGEST=unknown
RUN --mount=type=bind,from=pack,source=/out,target=/out \
	tar -xzf /out/neopbx-asterisk-*-linux-*.tar.gz -C / \
	&& ln -s /opt/neopbx/asterisk/sbin/asterisk /usr/local/bin/asterisk \
	&& ln -s /opt/neopbx/asterisk/share/neopbx/SOURCE.txt /usr/share/doc/neopbx-asterisk/SOURCE.txt \
	&& for kv in "recipe_ref=$RECIPE_REF" "recipe_commit=$RECIPE_COMMIT" \
		"source_ref=$SOURCE_REF" "source_digest=$SOURCE_DIGEST"; do \
		[ "${kv#*=}" = unknown ] && continue; \
		grep -qxF "$kv" /opt/neopbx/asterisk/share/neopbx/buildinfo.txt || { \
			echo "image: buildinfo.txt does not say $kv:" >&2; \
			cat /opt/neopbx/asterisk/share/neopbx/buildinfo.txt >&2; \
			exit 1; \
		}; \
	done
COPY --chmod=0755 entrypoint.sh /usr/local/bin/neopbx-asterisk
COPY --chmod=0755 healthcheck.sh /usr/local/bin/neopbx-asterisk-health

LABEL org.opencontainers.image.title="neopbx-asterisk" \
	org.opencontainers.image.description="Asterisk as NeoPBX builds it, configured by NeoPBX" \
	org.opencontainers.image.source="https://github.com/neo-stk/neopbx" \
	org.opencontainers.image.revision="${RECIPE_COMMIT}" \
	org.opencontainers.image.licenses="GPL-2.0-only" \
	org.opencontainers.image.version="${ASTERISK_VERSION}" \
	io.neopbx.recipe-ref="${RECIPE_REF}" \
	io.neopbx.source="${SOURCE_REF}" \
	io.neopbx.source-digest="${SOURCE_DIGEST}"

USER asterisk
WORKDIR /var/lib/asterisk
# SIP over UDP and TCP, SIP over TLS, RTP. NeoPBX writes the real ports into
# the configuration. Asterisk's HTTP server (ARI and SIP over WebSocket) is
# not exposed: it has no TLS and listens on the loopback address only.
EXPOSE 5060/udp 5060/tcp 5061/tcp 10000-10999/udp
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=3 \
	CMD ["/usr/local/bin/neopbx-asterisk-health"]
ENTRYPOINT ["/usr/local/bin/neopbx-asterisk"]
