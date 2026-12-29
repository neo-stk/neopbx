# Running NeoPBX on Kubernetes

The chart's `appVersion` is the server's release; for a build of main, use a checkout and its
matching images. The chart
installs one phone system on one Linux node. It needs Kubernetes 1.33 or later, Helm 3 or 4,
kubectl, and one filesystem volume. CI checks the chart against the Kubernetes 1.37 API and
installs it on kind.

## Node and network

Reserve one amd64 or arm64 Linux node with a stable address. Set `nodeHostname` to that node's
`kubernetes.io/hostname` label. The StatefulSet runs one Pod on that node with `hostNetwork: true`
and `ClusterFirstWithHostNet` DNS. Both containers share the node's network. Phones and trunks
send SIP and media directly to the node. Kubernetes Services list individual ports. A range of
a thousand UDP ports would require a thousand entries, and service forwarding does not set the
addresses Asterisk sends in SIP and SDP.
[Kubernetes Service ports](https://kubernetes.io/docs/concepts/services-networking/service/#multi-port-services)
and [DNS for Pods](https://kubernetes.io/docs/concepts/services-networking/dns-pod-service/#pod-s-dns-policy).

- By default Asterisk advertises the node IP to phones outside its local networks. If the node
  is behind NAT or its primary IP is unreachable to providers, set `sip.externalAddress` to the
  reachable IPv4 address or DNS name. Forward SIP and RTP to the node on the same ports. Set
  `sip.localNetworks` to the IPv4 CIDRs that reach the node without NAT.
- Reserve and open UDP and TCP 5060, TCP 5061 for SIP over TLS, and the whole UDP RTP range
  (10082 through 10999 by default). The range must not hold 10080, which browsers never send
  to: a new install refuses such a range, an upgrade keeps one set before and warns in its
  notes, and the old default 10000 through 10999 moves above it by itself. Open UDP 4000
  through 4999 if you use T.38 fax. Set the
  firewall and any upstream NAT to match changes to `sip.port`, `sip.tlsPort`,
  `sip.rtpStart` and `sip.rtpEnd`. Saved Network settings in the console take precedence
  over the Helm values. SIP transports require an Asterisk restart to pick up changes.
- Keep TCP 8088 free and blocked at the node firewall. Asterisk binds ARI to 127.0.0.1 and the
  chart creates no Service or Ingress for it. Host processes and other host-network Pods on
  this node share its loopback, so keep unrelated workloads off the node.
- The console Service carries HTTP on TCP 3376. Keep that node port closed to the internet.
  Allow only the clients you need, such as the Ingress controller. For NeoPBX's own HTTPS, open
  TCP 443 and TCP 80 for HTTP-01 and redirects, or use the ports you configure.
- Desk phones fetch their files on TCP 3377 (`provisioning.port`), HTTPS with the server's
  certificate that asks each phone for its device certificate. Open it to the phones' networks.
  `provisioning.httpPort` adds plain HTTP for the vendors that fetch a first file that way; it
  stays off by default. Set either to 0 to turn it off. See docs/provisioning.md.

`networkPolicy.enabled` adds an ingress allowlist for the console, the phones' ports, SIP, RTP and fax.
It omits TCP 8088. Kubernetes leaves NetworkPolicy behavior for host-network Pods up to the CNI.
The plugin must also support `endPort` for the UDP ranges. The node firewall and loopback bind
are the ARI boundary even when the policy is enabled.
[Kubernetes NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/#networkpolicy-and-hostnetwork-pods).

## Pod and storage

The server runs first as a restartable init container. Its startup probe uses the image's
health check to wait for HTTP and `asterisk.conf` and sets up the first owner if needed.
Kubernetes then starts the Asterisk container. This avoids Asterisk's exit code 78 on an
empty configuration folder. The server continues running alongside Asterisk. The kubelet
restarts either container independently. While the server is away, Asterisk keeps established
calls and uses its failsafe dialplan for new calls.
[Kubernetes sidecar containers](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/).

The StatefulSet makes one ReadWriteOnce claim and retains it on uninstall. The default is
10 GiB using the cluster's default StorageClass. Set `persistence.storageClassName` and
`persistence.size` at install, or supply `persistence.existingClaim`. Use storage that permits
POSIX ownership changes and file locks, and can attach to the chosen node. Root-squashed
storage cannot provision the shared directories with the image entrypoint. To expand a volume,
resize the claim itself if the storage class allows it. The StatefulSet's claim template has
an immutable size after install.
[Kubernetes PersistentVolumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes/).

| Claim directory | Container path | Owner and mode |
|---|---|---|
| `neopbx` | `/var/lib/neopbx` in the server | 5061:5061, 0700 |
| `neopbx/media` | `/var/lib/neopbx/media` in both | 5061:5060, 2750 |
| `asterisk/etc` | `/etc/asterisk` in both | 5061:5060, 2750 |
| `asterisk/spool` | `/var/spool/asterisk` in both | 5060:5060, 0750 |
| `asterisk/lib` | `/var/lib/asterisk` in both | 5060:5060, 0750 |

The claim holds the database, keys, sound packs, uploaded media, generated and custom Asterisk
configuration, recordings, faxes and Asterisk's database. Both containers mount
`/run/asterisk` from a memory-backed `emptyDir` for the control socket. The server entrypoint
sets its owner and mode to 5060:5060 and 0750.

The server entrypoint starts as root and gives each mount its owner and mode. It then
runs NeoPBX as 5061:5061 with supplemental group 5060. The setgid directories let Asterisk
read the generated configuration and media through that group. Asterisk mounts both
directories read-only and runs as 5060:5060 with no capabilities. Its root filesystem is
writable for the image's logs and cache. The server's root filesystem is read-only and
the entrypoint retains only the capabilities needed to set ownership, change user, and,
when needed, bind low-numbered web ports. Both containers disable privilege escalation
and use the runtime's default seccomp profile. Group ownership is set per mount instead
of applying one `fsGroup` to the claim. The Pod does not use a Kubernetes service account token.

The chart needs a namespace that permits host networking and the server entrypoint's
security context. Kubernetes Pod Security Admission's Baseline and Restricted profiles
both reject this Pod. Use a dedicated namespace where your cluster policy permits it.
[Kubernetes Pod Security Standards](https://kubernetes.io/docs/concepts/security/pod-security-standards/).

SQLite is the default. For PostgreSQL, set `database.secretName` and, if needed,
`database.secretKey` to an existing Secret with the database URL. The server reads it as
`NEOPBX_DATABASE_URL`. Run and back up PostgreSQL separately so its credentials, maintenance
and storage can be managed independently. It still needs the same claim for the other data.
Its lock table has to hold a restore: `max_locks_per_transaction = 256` leaves room on a server that
also runs other databases ([backup.md](backup.md#postgresql)).
See [Server configuration](server.md).

## Install

Build and tag the images from the checkout, or load the same images from a build of that
checkout. If the node cannot pull from GHCR, push the images to a registry it can reach
and set the two image repositories and tags in the values. Set `imagePullSecrets` if
the registry needs credentials. Loading images into a node's container runtime also works
with `pullPolicy: Never`.

```sh
version=$(cat VERSION)
docker build -f docker/Dockerfile -t "ghcr.io/neo-stk/neopbx:$version" .
docker/asterisk/get.sh
kubectl get nodes -L kubernetes.io/hostname
```

Create a namespace that permits the Pod and give the install an owner password Secret. Limit
who can read that Secret. Keep direct access to the console ports blocked on the node until
the owner is set up. The ClusterIP Service and Ingress do not route to the Pod until it is ready,
but host-network connections can reach the console before then.

```sh
kubectl create namespace neopbx
openssl rand -hex 12 |
  kubectl -n neopbx create secret generic neopbx-owner --from-file=password=/dev/stdin
```

Save values for the target node and its networks. Omit `externalAddress` if phones and trunks
can reach the node IP. Use the actual node label and CIDRs at your site.

```yaml
nodeHostname: pbx-node
sip:
  externalAddress: 203.0.113.42
  localNetworks: [192.0.2.0/24]
  rtpStart: 10082
  rtpEnd: 10999
```

```sh
helm upgrade --install neopbx ./deploy/helm/neopbx -n neopbx -f pbx-values.yaml --wait --timeout 6m
kubectl -n neopbx port-forward svc/neopbx 3376:console
```

Open `http://127.0.0.1:3376`. The output from Helm gives the command to read the first
password. The startup probe reads the Secret from its mount and submits setup over loopback.
The first-run setup asks for the same password as its setup code (`NEOPBX_SETUP_CODE_FILE`), so
nobody who reaches the Pod before the probe can make the owner; the server's account reads the
Secret for that, so it is mounted readable (0444) into the server's container only. The password
stays out of Helm values and logs. Sign in as `owner`, change the password, then delete the
Secret. An existing account is left alone at the next start.

### HTTPS

For Ingress, set `ingress.enabled`, `ingress.className`, `ingress.host`, and
`ingress.tlsSecretName`. Set `console.trustProxy` to the controller's actual source addresses
or CIDRs as seen by NeoPBX. Use a controller that passes WebSocket upgrades. To use the same
certificate for SIP TLS, set `certificate.source: files` and point `certificate.secretName`
at a TLS Secret with that certificate and key. The server mounts the whole Secret so
kubelet can refresh the files when it changes. Kubernetes Ingress carries web traffic.
[Kubernetes Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/).

For direct HTTPS, set `console.https: true` and `console.publicHost: pbx.example.com` and
point DNS at the node. Set `certificate.source: acme`. Try `certificate.acmeDirectory:
letsencrypt-staging` before using `letsencrypt`. The server renews the certificate and
hands it to Asterisk for SIP TLS. Host ports 80 and 443 must be available unless you change
the listener and ACME settings. See [Certificates](certificates.md) for all certificate sources.

## Update

Take an encrypted backup first. The StatefulSet uses `OnDelete`: Helm records the new Pod
template and the current Pod stays in place. If only the server image changed and it is
compatible with the running Asterisk, update just the server in the live Pod. Use the same
server image in both commands. This example assumes the same values and chart apart from
the image tag.

```sh
tag=$(cat VERSION) # from the new checkout
helm upgrade neopbx ./deploy/helm/neopbx -n neopbx -f pbx-values.yaml --set-string "serverImage.tag=$tag"
kubectl -n neopbx set image pod/neopbx-0 "server=ghcr.io/neo-stk/neopbx:$tag"
kubectl -n neopbx get pod neopbx-0 -w
```

The kubelet restarts the server container in place. The console is briefly unavailable and
the server reconnects to Asterisk after it starts. The chart runs no SIP keeper, so the web
caller's calls end at a server restart ([web-caller.md](web-caller.md#across-a-server-restart-the-sip-keeper)). Check `GET /api/health` for
`"asterisk":"connected"` and check the Asterisk start time in the console. The live Pod
can change its container image. Environment, mounts and other Pod settings take effect
only when the Pod is replaced. A server release that changes the Asterisk startup
configuration can still require an Asterisk restart. Use a distinct image tag for each build.
[Kubernetes StatefulSet updates](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#update-strategies).

For a new Asterisk image or changes to the Pod settings, run the Helm upgrade first. When
you can interrupt calls, delete `pod/neopbx-0` and wait for the StatefulSet to replace it.
A Pod replacement stops both containers and drops calls. The chart omits a
PodDisruptionBudget. A budget of one available Pod would block a normal drain and could
not preserve calls when the node fails. Schedule node maintenance around calls and account
for the Pod being pinned to that node.
[Kubernetes Pod disruptions](https://kubernetes.io/docs/concepts/workloads/pods/disruptions/).

## Backup and uninstall

Make an encrypted backup from Admin › Settings › Backup and updates and copy it off the volume. Configure a
remote target for scheduled backups. The console restore restarts the server so it can swap
the restored files in. It uses the same server-container restart path. Keep a separate copy
of your Helm values and the referenced database and TLS Secrets. Include a storage snapshot
or another copy of the full volume if you need files outside the application's backup groups.
See [Backup and restore](backup.md) for what gets restored and database compatibility.

```sh
helm uninstall neopbx -n neopbx --wait
kubectl -n neopbx get pvc
```

The volume is retained. A reinstall with the same release name in the same namespace can use
it again. Delete the PVC or the namespace only when you intend to remove the data.

## Unsupported layouts

- Multiple replicas, failover between nodes, and moving calls to another Pod.
- SIP and RTP through a Kubernetes Service or a load balancer that does not support direct
  server return. The chart uses direct node connectivity and does not configure a DSR design.
- Zero-downtime Asterisk updates, node drains or rescheduling.
- Video meetings ([meetings.md](meetings.md)). They need the SFU as a third process next to the
  server and Asterisk, which the chart does not run, so it leaves `NEOPBX_MEETINGS` off and the
  console shows no meetings.
