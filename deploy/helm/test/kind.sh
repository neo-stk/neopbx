#!/usr/bin/env bash
# Run the chart on a dedicated kind node with images made from the checkout.
set -euo pipefail

server=${1:?usage: kind.sh SERVER_IMAGE ASTERISK_IMAGE}
asterisk=${2:?usage: kind.sh SERVER_IMAGE ASTERISK_IMAGE}
node_image=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
cluster="neopbx-helm-$$"
release=neopbx
namespace=neopbx
pod=$release-0
chart=deploy/helm/neopbx
server_next="neopbx-helm-server:restart-$$"
scratch=$(mktemp -d)
export KUBECONFIG="$scratch/kubeconfig"
node_downloaded=false

k() { kubectl -n "$namespace" "$@"; }

cleanup() {
    local rc=$?
    if [[ $rc != 0 && -s $KUBECONFIG ]]; then
        k get pods,pvc -o wide || true
        k describe pod "$pod" || true
        k logs "$pod" -c server --tail=80 || true
        k logs "$pod" -c asterisk --tail=80 || true
    fi
    kind delete cluster --name "$cluster" || true
    docker image rm "$server_next" >/dev/null 2>&1 || true
    if "$node_downloaded"; then
        docker image rm "$node_image" >/dev/null 2>&1 || true
    fi
    rm -rf "$scratch"
}
trap cleanup EXIT

df -h /
if ! docker image inspect "$node_image" >/dev/null 2>&1; then
    node_downloaded=true
fi
kind create cluster --name "$cluster" --image "$node_image" --wait 120s
docker tag "$server" "$server_next"
# A registry index can also name variants that are absent from this Docker
# store. Export only the platform used by this test node.
docker image save --platform linux/amd64 -o "$scratch/images.tar" "$server" "$server_next" "$asterisk"
kind load image-archive --name "$cluster" "$scratch/images.tar"
kubectl create namespace "$namespace"

helm_values=(
    --set-string "nodeHostname=$cluster-control-plane"
    --set-string "serverImage.repository=${server%:*},serverImage.tag=${server##*:},serverImage.pullPolicy=Never"
    --set-string "asteriskImage.repository=${asterisk%:*},asteriskImage.tag=${asterisk##*:},asteriskImage.pullPolicy=Never"
)
# First without the owner Secret: the server runs and waits for its
# setup, which asks for the Secret's password as its code (#135), so a
# request without it is refused while the pod is not ready
helm install "$release" "$chart" -n "$namespace" "${helm_values[@]}"
deadline=$((SECONDS + 240))
until k exec "$pod" -c server -- wget -qO- http://127.0.0.1:3376/api/auth/state 2>/dev/null |
    jq -e '.data.setup_needed == true and .data.setup_code_required == true' >/dev/null; do
    if (( SECONDS >= deadline )); then
        echo "Timed out waiting for the server to ask for its setup code." >&2
        exit 1
    fi
    sleep 2
done
k port-forward "pod/$pod" 13376:3376 >"$scratch/forward.log" 2>&1 &
forward=$!
deadline=$((SECONDS + 30))
until curl -fsS -c "$scratch/jar" -b "$scratch/jar" -o "$scratch/state" http://127.0.0.1:13376/api/auth/state 2>/dev/null; do
    if (( SECONDS >= deadline )); then
        echo "The port-forward to the pod does not answer: $(cat "$scratch/forward.log")" >&2
        exit 1
    fi
    sleep 1
done
csrf=$(jq -r '.data.csrf_token' "$scratch/state")
intruder=$(openssl rand -hex 12)
for body in "{\"username\":\"intruder\",\"password\":\"$intruder\"}" \
    "{\"username\":\"intruder\",\"password\":\"$intruder\",\"setup_code\":\"ACDE-FGHJ\"}"; do
    code=$(curl -sS -o "$scratch/answer" -w '%{http_code}' -c "$scratch/jar" -b "$scratch/jar" \
        -H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" --data-binary "$body" \
        http://127.0.0.1:13376/api/setup)
    if [ "$code" != 403 ] || ! jq -e '.code == "setup_code_wrong"' "$scratch/answer" >/dev/null; then
        echo "A setup without the owner Secret's password answered $code: $(cat "$scratch/answer")" >&2
        exit 1
    fi
done
kill "$forward" 2>/dev/null || true
wait "$forward" 2>/dev/null || true
echo "A setup without the code, and with a wrong one, is refused while the pod waits."

openssl rand -hex 12 | k create secret generic neopbx-owner --from-file=password=/dev/stdin
# The kubelet hands the optional Secret to the running pod within a
# minute or two; the startup probe then makes the owner
k wait --for=condition=Ready "pod/$pod" --timeout=240s

wait_for_connection() {
    local deadline=$((SECONDS + 120))
    until k exec "$pod" -c server -- wget -qO- http://127.0.0.1:3376/api/health |
        jq -e '.data.asterisk == "connected"' >/dev/null; do
        if (( SECONDS >= deadline )); then
            echo "Timed out waiting for the server to connect to Asterisk." >&2
            return 1
        fi
        sleep 2
    done
}
wait_for_connection
k exec "$pod" -c server -- wget -qO- http://127.0.0.1:3376/api/auth/state |
    jq -e '.data.setup_needed == false'
before=$(k get pod "$pod" -o json)
jq -e '.status.initContainerStatuses[0].restartCount == 0 and
       .status.containerStatuses[0].restartCount == 0' <<<"$before"

# OnDelete stages the new template, then the live image edit restarts
# only the server. Use the same build with another tag to test the edit.
helm upgrade "$release" "$chart" -n "$namespace" "${helm_values[@]}" \
    --set-string "serverImage.repository=${server_next%:*},serverImage.tag=${server_next##*:}"
k set image "pod/$pod" "server=$server_next"
deadline=$((SECONDS + 120))
server_id=$(jq -r '.status.initContainerStatuses[0].containerID' <<<"$before")
until after=$(k get pod "$pod" -o json) &&
    jq -e --arg image "$server_next" --arg server_id "$server_id" '
        .spec.initContainers[0].image == $image and
        (.status.initContainerStatuses[0] | .containerID != $server_id and .ready)
    ' <<<"$after" >/dev/null; do
    if (( SECONDS >= deadline )); then
        echo "Timed out waiting for the updated server container." >&2
        exit 1
    fi
    sleep 2
done
wait_for_connection
after=$(k get pod "$pod" -o json)
jq -e --argjson before "$before" '
    .metadata.uid == $before.metadata.uid and
    .status.containerStatuses[0].containerID == $before.status.containerStatuses[0].containerID and
    .status.containerStatuses[0].state.running.startedAt == $before.status.containerStatuses[0].state.running.startedAt
' <<<"$after"
echo "Asterisk start time stayed at $(jq -r '.status.containerStatuses[0].state.running.startedAt' <<<"$after")."

helm uninstall "$release" -n "$namespace" --wait --timeout 2m
k get pvc "data-$pod"
k delete pvc "data-$pod" --timeout=60s
