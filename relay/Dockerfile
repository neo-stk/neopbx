# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e
ARG GO_IMAGE=golang:1.26.12-alpine3.24@sha256:f473c015711368d851c672cbbffac9492ca04923772cac4ca142e41a1c18f183
ARG RUN_BASE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build
ARG TARGETOS
ARG TARGETARCH
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src/relay
COPY . .
RUN GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -ldflags '-s -w' -o /out/neopbx-relay ./cmd/neopbx-relay

FROM ${RUN_BASE}
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 5062 relay && adduser -S -D -H -u 5062 -G relay relay
COPY --from=build /out/neopbx-relay /usr/local/bin/neopbx-relay
LABEL org.opencontainers.image.title="neopbx-relay" \
    org.opencontainers.image.source="https://github.com/neo-stk/neopbx" \
    org.opencontainers.image.licenses="AGPL-3.0-or-later"
USER relay
ENV NEOPBX_RELAY_LISTEN=0.0.0.0:3379
EXPOSE 3379/tcp
HEALTHCHECK --interval=10s --timeout=3s CMD wget -q -O /dev/null http://127.0.0.1:3379/health || exit 1
ENTRYPOINT ["/usr/local/bin/neopbx-relay"]
