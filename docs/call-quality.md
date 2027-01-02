# Call quality

The web caller (and with it the desktop app) measures every call it is in and shows how good it
is while the call runs. When the call ends it sends a summary to the server, which keeps it on the
device's leg of the call; the call log's detail shows it. The phone apps will send the same
summary to the same route. This page says what is measured, how the score is made, and what is
stored.

## What the device measures

Every second the softphone reads `RTCPeerConnection.getStats()` of each answered call
(`web-ui/src/lib/softphone/quality.ts`). Every two seconds it turns the last two readings into the
numbers of that stretch of the call, not of the whole call so far:

| Number | From | Meaning |
|---|---|---|
| `packets_lost_percent` | `inbound-rtp` `packetsLost`, `packetsReceived` | Audio packets of the stretch that did not arrive |
| `concealed_percent` | `inbound-rtp` `concealedSamples`, `totalSamplesReceived` | Audio the browser had to make up because a packet was missing or late |
| `jitter_ms` | `inbound-rtp` `jitter` | How unevenly the packets arrive |
| `rtt_ms` | the selected candidate pair's `currentRoundTripTime`, else `remote-inbound-rtp` | Round trip to Asterisk |
| `bitrate_kbps` | `inbound-rtp` `bytesReceived` | Bitrate of the audio we receive |
| `codec` | the `codec` report of the inbound audio | `opus`, `pcma`, `pcmu`, `g722` |
| `relayed` | the selected pair's candidates | The audio runs through a TURN relay |

All of it is about the audio this device receives, so it says how the call sounds to the person
at this device. A stretch without a single audio packet is poor with the reason `no_audio`. On
hold the device does not measure; the stretch after a resume starts fresh.

Missing audio packets alone do not start a call recovery: a muted or held far side, silence
suppression or a voicemail recording can pause inbound audio on a healthy call. The softphone
treats a call as stalled only when the transport itself is in trouble: ICE changes to
`disconnected` or `failed`, or the selected candidate pair receives neither STUN consent responses
nor any bytes (RTP and RTCP together) for ten seconds ([web-caller.md](web-caller.md#a-call-across-the-network)).

## The score

The score is on the MOS scale (1 to 4.5) and comes from a simple form of the ITU-T G.107
E-model, the one most VoIP monitoring tools use:

```
one-way delay  d  = rtt / 2 + 2 × jitter + 10 ms     (jitter buffer, codec)
delay cost     Id = d / 40              when d < 160 ms
                  = (d − 120) / 10      from 160 ms on
loss cost      Ie = 2.5 × loss          (loss in percent: lost packets or concealed audio, the larger)
R   = 93.2 − Id − Ie, held between 0 and 100
MOS = 1 + 0.035 R + 0.000007 R (R − 60) (100 − R)
```

| Level | MOS | |
|---|---|---|
| good | 4.0 and above | Nothing to notice |
| fair | 3.6 to 4.0 | Noticeable, still easy to talk |
| poor | below 3.6 | Hard to talk |

Some numbers to get a feel for it: 40 ms round trip, 5 ms jitter and no loss give 4.39; the same
with 5 % loss gives 4.01, with 10 % loss 3.46. A round trip of 600 ms alone gives 3.74.

The main reason of a fair or poor stretch is the largest of the three costs: the loss (`packet_loss`,
"high packet loss"), the part of the delay cost the round trip makes (`latency`, "long delay") or
the part jitter makes (`jitter`, "uneven delay"). Concealment counts as loss because a browser
conceals both lost and late packets, and the person hears both the same way.

Why this formula: it needs only what every browser and the phone apps' WebRTC report, it is the
same everywhere, and its numbers are known to people who read other tools' reports. It ignores
the codec's own impairment, which is small for Opus and G.711, and echo, which the device cannot
measure. It is an estimate, not a listening test.

## What the person sees

The call screen of the web caller shows nothing about the connection while it is good. When the
call turns weak, amber bars appear next to the timer with the reason in words under it ("Weak
connection: your network is losing audio"), and they go again when the call recovers. While a
call recovers after a network change, the screen says how long it has been trying instead. The state
module is `SoftphoneState`; every `CallSnapshot` carries `quality` (the last stretch) and
`recovering_since`.

## The summary

When an answered call ends, the device sends `POST /api/webcaller/quality` with its device id, the
call's direction and:

| Member | Meaning |
|---|---|
| `duration_ms` | How long the call was answered on the device |
| `samples` | How many two-second stretches were measured |
| `codec` | The codec at the end of the call |
| `mos`, `level`, `reason` | The mean score of the call, its level and the most frequent reason of the stretches that were not good |
| `average` | Means of loss, jitter, round trip, bitrate and concealment |
| `worst` | The ten seconds with the lowest mean score: where they start (`offset_ms`), how long, the score, the reason and the means |
| `levels_percent` | Share of the stretches at each level |
| `recoveries` | How often the transport stalled or ICE dropped and the device restarted ICE |
| `relayed` | Whether the audio ran through a TURN relay at some point |

There is no audio, no address and no phone number in it.

The server finds the leg the summary belongs to without trusting the device's clock: among the
answered legs of that device that started in the last hour and have no summary yet, the one whose
talk time is closest to `duration_ms`, within five seconds and a tenth of the duration. A leg the
call journal still has open counts until now. A leg that ended before the reported call can have
begun (`duration_ms` and two seconds before the summary arrived) belongs to an earlier call that
sent no summary and is left out. An app installation sends summaries only for its
own device. A browser session or full API token can report for the person's own web device or
an older app device without an app session. A scoped token, any other device and a summary that
fits no leg get 404 `call_quality_no_call`. The journal writes a call a moment after it ended, so the
web caller tries again three times, two seconds apart. Numbers out of their range answer 400
`call_quality_invalid`.

The summary is stored in the table `call_quality` (one row per leg, the summary as JSON) and goes
with its call when the journal deletes the call. It writes no audit entry: it is call data like
the journal's. `GET /api/calls/{id}` answers it as `quality` on the leg (null on other legs), and
the call log's detail sheet shows it per leg: the level with its reason, the score, the means, the
worst ten seconds and the share of each level.

A call still up when its page goes away (the tab or the browser closes, a reload) sends its
summary as far as it got from the page's `pagehide`, as one request with `keepalive` that outlives
the page; the server's leg is still open then and counts until now. The call sends no second one
([#651](https://github.com/neo-stk/neopbx/issues/651)).

The reports **Call quality** and **Worst calls by quality** read the summaries over many calls
([reports.md](reports.md#the-reports)).

## Tests

- `web-ui/tests/unit/softphone/quality.test.ts`: the formula with fixed inputs, the readings of a
  report, the stretch between two readings, the summary.
- `web-ui/tests/unit/softphone/network.test.ts`: the summary a call sends when it ends, with the
  silence of a stall in it.
- `web-ui/tests/unit/webcaller/components.test.ts`: the indicator.
- `web-ui/tests/unit/calls/quality.test.ts`, `call-sheet.test.ts`: the call log's detail.
- `neopbx-server/console/callquality_routes_test.go`: finding the leg, ownership, the checks.
- The browser call tests: a call with loss Chromium adds to the audio it receives is stored as
  poor ([web-caller.md](web-caller.md)).
