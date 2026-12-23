<!-- written by `go run ./cmd/phonedocs` from provisioning/vendors, do not edit -->
# Yealink models

Firmware is the firmware line the files are written for. Tested is the firmware a real phone of the
model ran when NeoPBX set it up; a model without it is built from the vendor's documents alone. How
NeoPBX provisions these phones: [provisioning.md](../provisioning.md).

| Model | Family | Firmware | Lines | Keys | Expansion modules | Codecs | TLS | SRTP | Tested |
|---|---|---|---|---|---|---|---|---|---|
| T57W | T5 | 86 | 16 | 29 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T54W | T5 | 86 | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T53W | T5 | 86 | 12 | 21 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T48U | T4 | 86 | 16 | 29 | 3 EXP43, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T46U | T4 | 86 | 16 | 27 | 3 EXP43, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T43U | T4 | 86 | 12 | 21 | 3 EXP43, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T42U | T4 | 86 | 12 | 15 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T33G | T3 | 86 | 4 | 12 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T31G | T3 | 86 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T31P | T3 | 86 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| CP920 | CP | 86 | 1 | 0 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| CP925 | CP | 86 | 1 | 30 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| CP935W | CP | 86 | 1 | 30 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T53 | T5 | 86 | 12 | 21 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T54S | T5 | 86 | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T52S | T5 | 86 | 12 | 21 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T48S | T4 | 86 | 16 | 29 | 6 EXP40, 40 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T46S | T4 | 86 | 16 | 27 | 6 EXP40, 40 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T42S | T4 | 86 | 12 | 15 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T41S | T4 | 86 | 6 | 15 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T48G | T4 | 83 | 16 | 29 | 6 EXP40, 40 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T46G | T4 | 83 | 16 | 27 | 6 EXP40, 40 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T42G | T4 | 83 | 12 | 15 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T41P | T4 | 83 | 6 | 15 |  | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T40P | T4 | 84 | 3 | 3 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T40G | T4 | 84 | 3 | 3 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T33P | T3 | 86 | 4 | 12 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T31 | T3 | 86 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T30P | T3 | 86 | 1 | 0 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T30 | T3 | 86 | 1 | 0 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T29G | T2 | 83 | 16 | 27 | 6 EXP20, 20 keys each | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T27G | T2 | 86 | 6 | 21 | 6 EXP20, 20 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T23P | T2 | 84 | 3 | 3 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T23G | T2 | 84 | 3 | 3 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T21P E2 | T2 | 84 | 2 | 2 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T19P E2 | T2 | 84 | 1 | 0 |  | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T53C | T5 | 86 | 12 | 21 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T44U | T4 | 86 | 12 | 21 | 3 EXP43, 60 keys each | g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T44W | T4 | 86 | 12 | 21 | 3 EXP43, 60 keys each | g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T34W | T3 | 86 | 4 | 12 |  | g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T58W | T5 | 86 (Android) | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T58A | T5 | 86 (Android) | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| T58V | T5 | 83 (Android) | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| T56A | T5 | 83 (Android) | 16 | 27 | 3 EXP50, 60 keys each | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| CP965 | CP | 86 (Android) | 1 | 30 |  | opus, g722, pcma, pcmu, g729 | 1.2, 1.3 | yes | no |
| W70B | W7 | 85 (DECT) | 10 | 0 | 10 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W73P | W7 | 85 (DECT) | 10 | 0 | 10 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W76P | W7 | 85 (DECT) | 10 | 0 | 10 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W79P | W7 | 85 (DECT) | 10 | 0 | 10 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W75DM | W7 | 83 and 85 (DECT multi-cell) | 20 | 0 | 20 DECT handsets | g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W80DM | W8 | 83 and 85 (DECT multi-cell) | 100 | 0 | 100 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
| W90DM | W9 | 83 and 85 (DECT multi-cell) | 250 | 0 | 250 DECT handsets | opus, g722, pcma, pcmu, g729 | 1.2 | yes | no |
