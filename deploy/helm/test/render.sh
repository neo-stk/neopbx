#!/usr/bin/env bash
# Lint and check rendered manifests against the pinned Kubernetes schemas.
set -euo pipefail

schemas=${1:?usage: render.sh SCHEMAS_DIR}
chart=deploy/helm/neopbx
test_dir=deploy/helm/test

check() {
    helm lint --strict "$chart" "$@"
    helm template neopbx "$chart" "$@" |
        kubeconform -strict -summary -kubernetes-version 1.37.3 \
            -schema-location "$schemas/{{ .ResourceKind }}{{ .KindSuffix }}.json"
}
check
check -f "$test_dir/ingress.yaml"
check -f "$test_dir/acme.yaml"

want=$(docker/asterisk/ref.sh --image)
got=$(helm template neopbx "$chart" --show-only templates/statefulset.yaml |
    sed -n 's/^ *image: "\(.*\/neopbx-asterisk:[^"]*\)"/\1/p')
if [[ $got != "$want" ]]; then
    echo "The chart uses Asterisk image $got. Set its default to $want." >&2
    exit 1
fi

# The server opens ports below 1024, those for phones too, only with the
# capability for it
low_ports() {
    helm template neopbx "$chart" --show-only templates/statefulset.yaml --set console.https=false "$@" |
        grep -c -- '- NET_BIND_SERVICE' || true
}
if [[ "$(low_ports) $(low_ports --set provisioning.httpPort=80) $(low_ports --set provisioning.port=443)" != "0 1 1" ]]; then
    echo "The server does not get NET_BIND_SERVICE exactly when a port below 1024 is set." >&2
    exit 1
fi

# The RTP range leaves out 10080, which browsers never send to (#1201): the
# old default moves above it, any other range that holds it is refused at
# an install
rtp_start() {
    helm template neopbx "$chart" --show-only templates/statefulset.yaml "$@" |
        grep -A1 'name: NEOPBX_RTP_PORT_START' | sed -n 's/^ *value: "\(.*\)"/\1/p'
}
if [[ $(rtp_start) != 10082 || $(rtp_start --set sip.rtpStart=10000 --set sip.rtpEnd=10999) != 10082 ]]; then
    echo "The default RTP range, or the old one, does not start at 10082." >&2
    exit 1
fi
if out=$(helm template neopbx "$chart" --set sip.rtpStart=10000 --set sip.rtpEnd=12000 2>&1) ||
    ! grep -q 'Browsers never send to port 10080' <<<"$out"; then
    echo "The chart takes an RTP range that holds 10080: $out" >&2
    exit 1
fi
# An upgrade keeps such a range, set before it was refused, and warns
if ! out=$(helm template neopbx "$chart" --is-upgrade --set sip.rtpStart=10000 --set sip.rtpEnd=12000 2>&1) ||
    ! grep -q 'name: NEOPBX_RTP_PORT_START' <<<"$out"; then
    echo "An upgrade refuses a kept RTP range that holds 10080: $out" >&2
    exit 1
fi
# The notes' warning, through a template that shows it
notes=$(mktemp -d)
cp -r "$chart" "$notes/neopbx"
echo 'warning: {{ include "neopbx.rtpWarning" . | quote }}' >"$notes/neopbx/templates/rtpwarning.yaml"
rtp_warning() {
    helm template neopbx "$notes/neopbx" --is-upgrade --show-only templates/rtpwarning.yaml "$@"
}
if ! rtp_warning --set sip.rtpStart=10000 --set sip.rtpEnd=12000 | grep -q 'hold port 10080' ||
    rtp_warning | grep -q 'hold port 10080'; then
    echo "The notes do not warn about a kept RTP range that holds 10080, or warn without one." >&2
    exit 1
fi
rm -rf "$notes"

go test "$test_dir/settings_test.go"
