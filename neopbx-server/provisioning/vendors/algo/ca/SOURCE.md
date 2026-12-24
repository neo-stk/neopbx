# Algo's certificate authority

Algo puts a device certificate into every IP endpoint at the factory since 2019, starting with
firmware 1.7.1. It is signed by Algo's own authority, its common name contains the unit's MAC address,
it is valid for 30 years and stays through a factory reset. NeoPBX checks a unit's certificate against
these files when the unit fetches its configuration over HTTPS
([docs/provisioning.md](../../../../../docs/provisioning.md)).

| File | Certificate | Downloaded from | SHA-256 of the certificate (DER) |
|---|---|---|---|
| `algo-root-ca.crt` | Algo Root Certificate Authority (valid until 2048-12-09) | https://firmware.algosolutions.com/pub/certs/algo_ca.crt | `8E:60:CC:0F:5E:76:D6:9B:6D:1A:A8:0B:F5:81:24:EB:6A:CF:4A:1E:8A:F2:ED:FE:DE:14:D7:87:5C:DC:E4:8A` |
| `algo-intermediate-ca.crt` | Algo Intermediate Certificate Authority (issued by the root, valid until 2038-12-12) | https://firmware.algosolutions.com/pub/certs/algo_intermediate.crt | `48:8B:4C:1E:C7:95:F7:34:11:38:6F:CF:14:F8:F3:DD:F6:7D:10:74:A6:97:DE:71:C7:D3:F7:19:69:13:0A:E3` |
| `algo-issuing-ca.crt` | Algo Issuing Certificate Authority (issued by the intermediate, valid until 2028-12-14) | https://firmware.algosolutions.com/pub/certs/algo_issuing.crt | `2A:C2:19:8C:BC:E0:EE:DD:CD:31:20:B2:7A:3D:03:35:62:E3:2C:2F:DA:77:A5:D7:A3:C8:BC:E0:EB:ED:0E:4E` |

The files were downloaded on 2026-12-24 over HTTPS, with a certificate valid for that host, and
written as PEM without the text part; `openssl verify` confirms the chain. Algo's guide "Securing Algo
IP Endpoints: TLS and Mutual Authentication" (2021-12-28, read on 2026-12-24,
https://www.algosolutions.com/wp-content/uploads/2022/02/TLS-and-Mutual-Authentication-Guide.pdf)
names the three files on page 8, for servers "to authenticate the Device Certificates on Algo SIP
Endpoints", and says on page 4 where the MAC address stands. It links them with `http://`, which the
host redirects to HTTPS, and its labels do not match the names in the certificates: it calls
`algo_issuing.crt` the root.

No document of Algo prints the fingerprints. The Internet Archive's copies of the three files from
2020-09-27 are the same, byte for byte.

Units made before 2019 have no certificate and are treated like a phone that sends none. The issuing
authority ends on 2028-12-14, long before the certificates it signed: Algo's next one has to be added
here before that day (#3009). From then on the units' certificates count as none, and Admin Home warns
from a year before. `algo-issuing-ca.crt` stays when the next one comes: without it the certificates it
signed count as a stranger's, and a unit that proved itself with one is refused.
