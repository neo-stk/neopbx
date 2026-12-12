<!-- written by `go run ./cmd/phonedocs` from provisioning/vendors, do not edit -->
# Snom models

Firmware is the firmware line the files are written for. Tested is the firmware a real phone of the
model ran when NeoPBX set it up; a model without it is built from the vendor's documents alone. How
NeoPBX provisions these phones: [provisioning.md](../provisioning.md).

| Model | Family | Firmware | Lines | Keys | Expansion modules | Codecs | TLS | SRTP | Tested |
|---|---|---|---|---|---|---|---|---|---|
| D120 | D1 | 10.1 | 2 | 2 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D140 | D1 | 10.1 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D150 | D1 | 10.1 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D305 | D3 | 10.1 | 4 | 5 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D315 | D3 | 10.1 | 4 | 5 | 3 D3 USB expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D335 | D3 | 10.1 | 12 | 32 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D345 | D3 | 10.1 | 12 | 48 | 3 D3 USB expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D375 | D3 | 10.1 | 12 | 12 | 3 D3 USB expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D385 | D3 | 10.1 | 12 | 48 | 3 D3 USB expansion module (UXM), 18 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D712 | D7 | 10.1 | 4 | 5 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D713 | D7 | 10.1 | 6 | 4 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D715 | D7 | 10.1 | 4 | 5 | 3 D7 expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D717 | D7 | 10.1 | 6 | 3 | 3 D7 expansion module (UXM), 18 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D725 | D7 | 10.1 | 12 | 18 | 3 D7 expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D735 | D7 | 10.1 | 12 | 32 | 3 D7 expansion module (UXM), 18 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D745 | D7 | 10.1 | 12 | 32 | 3 D7 expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D765 | D7 | 10.1 | 12 | 16 | 3 D7 expansion module (UXM), 18 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D785 | D7 | 10.1 | 12 | 24 | 3 D7 expansion module (UXM), 18 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D810W | D8 | 10.1 (D8xx) | 12 | 4 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D812 | D8 | 10.1 (D8xx) | 12 | 8 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D815W | D8 | 10.1 (D8xx) | 12 | 10 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| D815WB | D8 | 10.1 (D8xx) | 12 | 40 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| D862 | D8 | 10.1 (D8xx) | 8 | 32 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| D865 | D8 | 10.1 (D8xx) | 12 | 40 | 3 D8C color expansion module (UXMC), 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| D892M | D8 | 10.1 (D8xx) | 12 | 10 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| D895M | D8 | 10.1 (D8xx) | 16 | 56 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| PA1+ | PA | 10.1 | 1 | 1 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| SP800 | SP | 10.1 (D8xx) | 8 | 0 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| M300 | M | 4.50 (M300, M400, M700, M900) | 20 | 0 | 20 DECT handsets | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| M400 | M | 4.50 (M300, M400, M700, M900) | 20 | 0 | 20 DECT handsets | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| M700 | M | 4.50 (M300, M400, M700, M900) | 1000 | 0 | 1000 DECT handsets | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| M900 | M | 4.50 (M300, M400, M700, M900) | 1000 | 0 | 1000 DECT handsets | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| C620 | C | C620 | 3 | 0 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| C520 | C | C520 | 3 | 0 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
