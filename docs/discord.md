# Discord voice channels

Someone with an ordinary phone dials a number and talks with the people in a Discord voice
channel. The phone system's Discord bot joins the channel when the first caller is through and
leaves when the last one hangs up. Several callers share one channel; inside callers, callers
from outside and a key menu all reach it the same way.

Nothing runs until an admin saves a bot's token: without one the server opens no connection to
Discord.

## What Discord requires

Checked against Discord's public developer documentation and change log, and against Discord
itself with a real bot on 2026-12-08. Messages and buttons were checked against the documentation on
2026-12-27 and run against the fake Discord only.

- A **bot** of the organisation's own Discord application. A person's account token is refused
  (Discord's terms allow automation only with bot tokens): the console refuses tokens of the old
  `mfa.` form, and a token whose user is not a bot.
- **Gateway intents** `GUILDS` and `GUILD_VOICE_STATES`, both non-privileged. No message content,
  no member list.
- **Permissions** in the voice channel: View Channel, Connect, Speak, Send Messages, and Change Nickname on the
  server (70257664 in the invitation link). The bot shows "Phone connected" (or the caller's name,
  if the channel allows it) as its nickname while a phone is in the channel, so nobody talks to
  a phone without seeing it. A bot that may not change its nickname does not join. One that may not
  send messages joins all the same, and calls come [without a message](#the-message-about-a-call): a bot
  added before NeoPBX wrote messages lacks that permission until somebody opens the invitation link again.
- **Messages and buttons.** A voice channel has a chat of its own under the channel's id. A press on a button
  comes over the gateway as `INTERACTION_CREATE`, needs no intent and no address Discord can reach, and is
  answered over REST within three seconds. Discord sends it over the gateway only while the
  application has no "Interactions Endpoint URL" in the developer portal: leave that field empty. A message
  notifies a role only when the role allows anyone to mention it; the bot does not ask for the
  permission to mention every role.
- **Voice gateway version 8** with UDP, one of the `_rtpsize` AEAD modes
  (`aead_aes256_gcm_rtpsize`, `aead_xchacha20_poly1305_rtpsize`) and **DAVE**, Discord's
  end-to-end encryption (MLS, protocol version 1). Discord chose `aead_aes256_gcm_rtpsize` and
  DAVE 1 in the live check. The bot sends audio only once DAVE is ready.
- **Hidden channels.** Since 2026-11-16 Discord sends a channel the bot may not view with the
  name `___hidden___`, the flag `CHANNEL_OBFUSCATED` (1 << 17) and made-up permission overwrites.
  The console lists such a channel as "Hidden channel …1234: the bot may not view it", refuses it
  as a channel to dial, and the Test says View Channel is missing. Once the bot gets View
  Channel, Discord sends the full channel and the console shows its name.
- One voice connection per bot and server: a second channel of the same server waits until the
  first is free ("in use in another channel"), unless the bot is there [for a sound only](#sounds-in-discord). A second bot in the same server can serve another
  channel at the same time.

## How it works

Everything runs in the server's Go, with no extra program or library in C.

```
phone ── Asterisk mixing bridge ── externalMedia (AudioSocket, 16 kHz) ── NeoPBX server ── Discord voice (Opus, DAVE)
```

- The engine puts every caller of a channel into one Asterisk mixing bridge with one media
  channel, an ARI externalMedia channel with AudioSocket over TCP to the server (`slin16`).
  Asterisk's mix-minus means a caller does not hear their own voice back.
- Phone to Discord: the server encodes the bridge's mix as Opus (16 kHz, VOIP, 32 kbit/s, FEC),
  encrypts it with DAVE and the transport cipher and sends it to the voice server. A speech
  gate stops sending during silence, as Discord's clients do. When the server falls behind (a
  busy machine), the oldest audio gives way: the callers reach Discord at most 200 ms late
  instead of later and later.
- Discord to phone: each speaker gets a jitter buffer (with packet loss concealment and FEC),
  the speakers are mixed and sent to Asterisk at 16 kHz. A frame that comes after its time is
  waited for and the speaker's delay grows by 20 ms (at most 200 ms), so a speaker whose packets
  come a little behind stays audible; a frame that is lost while later ones came is filled in.
  Added delay goes again while the speaker keeps talking: what the buffer held beyond a fresh
  start's 40 ms in all of the last three seconds is skipped, 20 ms at a time and at quiet moments
  first. While nobody speaks the callers get silence every 20 ms, because a provider may end a
  call that brings it no audio.
- On every transition of the DAVE group the bot switches to the new key at once, as the
  protocol says: someone who left the channel cannot read the callers' voice after their
  removal. The DAVE library (dave-go) keeps the old key for ten seconds by default, so the server
  carries it with an option to switch at once (`neopbx-server/third_party/dave-go`, see its
  NOTICE.md).
- A channel with callers is one room: the first caller starts the bot's join, later callers wait
  for it and attach to it. The room opens in two steps, the bot joining the voice channel and
  Asterisk connecting the room's audio to it (the media channel enters the application after the
  bot took its connection); callers hear music until both are done. When the last caller of a
  room hangs up while the bot is still joining or leaving, the next caller's join waits until
  that join or leave has ended, so the channel is not busy for the next caller and the old leave
  cannot take the bot out of the new call or reset its nickname. When every caller hangs up
  before the bot starts to join, it does not join.
- When the room cannot open (the bot is refused, the channel is busy or full, the audio does not
  connect within 10 seconds, the bot is removed while callers wait) or the bot leaves while callers
  are in the room, nothing retries. Each caller [goes on](#where-a-call-goes-on), or hears why and
  the call ends. The server logs one line with the channel and the reason, and the call log keeps the
  reason as the result of the call's Discord stretch (not_allowed, wrong_pin, busy, full,
  unavailable, removed, lost, no_answer, over when the people in Discord left, time_up, ended by an
  administrator, or left when the caller hung up).
- End-to-end encryption that falls out of step with Discord's voice server is brought back by
  the server itself. It starts a fresh DAVE session whenever Discord re-creates the group (the
  replaced one still decrypts, for ten seconds, what people send with the old group's keys), drops
  a commit or welcome that comes twice, and applies a transition whose execution came before its
  commit once the commit is there. When a transition it was ready for is not executed within 3
  seconds, when the session stays not ready for 3 seconds, or when no frame from the channel can
  be decrypted for a second, it resyncs as Discord's DAVE protocol describes ("Recovery from
  Invalid Commit or Welcome"): it tells the voice server the last commit was invalid, resets and
  sends a new key package, and Discord removes the bot from the group and adds it again, which
  takes well under a second. When two resyncs do not help, the bot leaves the voice channel and
  joins it again, at most once in two minutes; callers who heard nothing from the channel for
  three seconds meanwhile hear "One moment, please. The connection to the Discord channel is
  being restored." It stops as soon as the bot is back. When joining again fails, the callers
  hear that the connection to Discord
  was lost and their calls end. Frames that cannot be decrypted are the
  exception: one member with a broken client looks the same, so after two resyncs the bot waits
  for a frame it can decrypt instead of resyncing again or leaving.
- A caller who is alone in the channel stays and waits, for as long as the channel or the flow's
  step says. Discord's voice server makes no DAVE group for
  one member, so the encryption starts once somebody joins (#2704); until then the bot sends nothing,
  and none of the limits above count. The channel's Test in the console passes in an empty channel too.
- The server logs one warning per room in which the encryption fell out of step: how often, what
  happened each time (the transition, the resyncs, a rejoin) and whether it came back, with the
  counts of commits and welcomes that failed and frames that could not be decrypted. The room's
  last line counts, per person in the channel, what came from them and what happened to it (not
  decrypted, dropped as late, made up, played). It holds no
  key, no group secret and no audio, also with `NEOPBX_LOG_LEVEL=debug`: the DAVE library's debug
  lines, which show parts of keys and whole MLS messages, never reach the log.
- The bot is connected to the gateway as long as its token is saved. It joins a voice channel
  only for calls, follows Discord when the voice server moves, resumes dropped gateway and voice
  connections, and ends the calls when it is removed from the server or the channel.
  Until a dropped voice connection is resumed the bot says nothing on the new one but its resume;
  DAVE's messages wait and "speaking" goes out again before the next frame.
- The server listens for Asterisk's audio on 127.0.0.1 on a port of the system's choosing; the
  installs put server and Asterisk on one host (Compose's host network, one pod in Helm), so
  nothing needs setting.

Traffic leaves the server only to Discord: HTTPS to `discord.com/api/v10`, the gateway's
WebSocket, the voice servers' WebSocket and UDP. No port has to be opened inbound.

### Where a call goes on

A caller's time with a channel ends in one of these ways:

| End | When |
|---|---|
| `unavailable` | The bot is busy or offline, the channel is full, or the connection breaks, also in the middle of the call |
| `not_allowed` | The channel's rules or its PIN keep the caller out |
| `no_answer` | Nobody from Discord was in the channel within the time a caller waits alone |
| `ended` | People were in the channel, and all of them left for that same time |
| `time_up` | The longest call is over |
| `declined` | The call rang in Discord first, and somebody pressed **Decline** |
| `sent_on` | Somebody in Discord pressed **Send on** |

A call flow has a step for a channel ([call-flows.md](call-flows.md#components)) with a way for each.
Without a flow (the channel's number, a line, a menu key, a transfer) the channel's own fallback takes the call for
`unavailable`, `no_answer` and `sent_on`. A caller who is not let in does not get the fallback: they hear why and
the call ends. In a flow whose step has no way for `not_allowed` they take the one for `unavailable`, and a declined call without a way for `declined` takes the one for `no_answer`. Somebody who presses **Hang up** ends the call, or in a flow sends it to the way for `ended`. So does a call for which there is no way on, as an
administrator's **End** always does.

- Only people in Discord count as somebody there. Other callers and other bots in the channel do not.
- A channel with a waiting time that is empty has not answered the call: the call log and the missed
  calls see it that way until somebody comes.
- The room closes before its callers go on, so a flow may send a call to the same channel again. A
  call may enter 20 channels, so channels that are each other's fallback do not send it round for good.
- A caller who had muted themselves is heard again where the call goes on, and the live board shows the call as on
  its way until somebody takes it.
- At a server restart a call in a channel ends, also one that came through a flow.

### The message about a call

With **Write a message about each call** the bot writes one message per call into the voice channel's
own chat and edits it as the call goes on: it rings, the caller waits or talks since when, who answered, how it ended
and who ended it. It can notify one role, once, when it is written.

- It says "A caller" unless the channel shows names, and holds the number only with **Show the caller's number in the
  message** (off by default). A withheld number stays withheld. A name is the person's, or the one the company phonebook
  of the channel's department has for the number, as in the bot's nickname. The name the line sent, which is often the number,
  never goes to Discord. Names are plain text: they cannot mention, link or format anything.
- Somebody who may not enter the channel is never written about.
- The buttons are **Answer** and **Decline** while a call rings, then **Mute**, **Send on** and **Hang up**. Send on is
  there only when the call has somewhere to go: the step's way for it, or the channel's fallback. They are
  there only when the channel names a role that may press them.
- The server checks every press: that it is this bot's message about this call in this channel, that the person has the
  role now, by the roles Discord sends with the press, and that the call is still in the state the button was for. A second press, or
  two people at once, do one thing. Whoever may not press or comes too late is told so in a message only they
  see. The audit log has each press that counted, with the person's Discord id.
- When the last person leaves the voice channel, the message says that the caller waits, and when somebody is back, that they talk again since then.
- A mute belongs to who set it: a caller muted in Discord stays muted until **Unmute** there, and hears the mute tone when
  they press 1; a caller who muted themselves stays muted when Discord takes back its own mute.
- A message changes at most once a second. What comes in between is left out, the last state is always written.
- A message that cannot be written (no permission, Discord down) holds up no call. A call that rings goes on
  as `unavailable` with the reason `no_message`, because nobody could answer it.
- A call that rings also goes on as `unavailable` at once when nobody can answer it any more: the voice channel or the answering role was
  deleted, or the bot was removed from the server or refused by Discord. A server Discord calls unavailable for a while changes nothing.
- When a call ends in any way, its message ends and its buttons go. The server remembers the open messages: after a
  restart in the middle of a call it ends them as soon as it is back.

### Ring first

A call flow's step lets a call join at once (the default) or **ring first**: the message comes with Answer and Decline, the
caller hears ringing (or what the step says), and the bot joins once somebody answers. Nobody within the step's
time (30 seconds by default) is `no_answer`. That time starts when the message is there: Discord may take a few seconds for it, and a call
whose message does not come within them is `unavailable`. **End** in the console ends a ringing call too. The channel's rules and its PIN come before the ringing. It needs
a role that may answer and a bot that may write. The designer warns when nobody may answer, when the role is gone from the server and when the
bot may not write there, by what Discord last told the bot; such a call goes on as `unavailable`.

### Sounds in Discord

The people in the voice channel hear a short soft sound when a caller joins and when one leaves, and with
**Sound when a call rings** also every six seconds while a call rings first. Each is the standard sound, none, or the first five seconds of
an [announcement](prompts.md) of your own; callers do not hear them. For the ringing sound the bot is in the channel while the call
rings; when it cannot join, the call rings on without the sound. A bot that is in a channel only for a sound leaves it at once when a
call needs it in another channel of that server. With nobody in the channel nothing plays.

### Never recorded

A call is never recorded while it is in a Discord channel, whatever the recording rules of the caller's
extension or line or a flow's answer say: the people in Discord did not agree to it. When the call goes
on to a person or a queue, the recording rules count for that part as for any call. The call log keeps who called
which channel and for how long; the audit log has "discord_channel.called" for each caller.

## Setting it up

### The bot (Settings > Integrations and API > Discord)

1. In Discord's developer portal, make an application and add a bot to it.
2. Copy the bot's token and paste it here with **Connect a bot**. The console checks it with
   Discord and keeps it sealed with the server secret; no answer shows it again.
3. Copy the invitation link from the bot's menu and open it to add the bot to your Discord
   server. The link asks for exactly the permissions above.

The bot's line shows its connection (connected, connecting, refused, offline) and its servers.
**Test** lets the bot join a voice channel for a moment and says in words what failed: token
refused, bot not in the server, the channel missing, a permission missing (named as Discord names
it), channel full, the voice connection not coming up. It also says when the bot joins but may not write
messages there. Replacing a token or removing a bot ends
its calls.

Needs integration.edit with a fresh sign-in (step-up), like the other integrations.

### The channels (Messaging > Discord)

A channel of the phone system is a Discord voice channel with:

- an **internal number** (from the department's number range, like every other number);
- **From inside**: who may dial it. People need the permission discord.use (in the built-in roles
  User and up), and belong to the channel's department (the default), to a list of departments,
  or to any department ("Everyone"; not in multi-company mode, where a channel stays in its
  company);
- **From outside**: who may call it on a line's number. Nobody, until the admin allows one of:
  people's own mobile numbers (the number a person set for forwarding, if that person may use the
  channel from inside), a list of numbers, or anyone who calls ("Anyone who calls": every caller
  whose number is shown). A withheld number never gets in. An optional PIN
  (4 to 12 digits, not all the same and not a run like 1234) is asked after the number matched;
  five wrong PINs from one number within 15 minutes end that number's calls until the window has
  passed, twenty from all numbers hold the channel's PIN prompt for everyone;
- **If nobody takes the call**: where the call goes when the channel cannot be reached, nobody is there or the
  connection breaks (nowhere by default: the caller hears why and the call ends), and how many seconds a caller waits with
  nobody in the channel (0 by default, without end; at most an hour);
- **What the caller hears** (folded): the welcome, which is the standard sentences, nothing, or an
  [announcement](prompts.md) of your own, which plays to its end before the caller enters; what plays while the caller waits
  for the bot (music of a class, ringing or nothing); and whether callers hear how to mute themselves (the key works either way);
- **What happens in Discord** (folded): whether the bot's nickname ("Phone: Alice Example") and the message name a caller the phone
  system knows; the [message](#the-message-about-a-call), whether it shows the number, and the role it notifies; the role that may answer, mute,
  hang up and send on (nobody by default, or everyone in the server); and the [sounds](#sounds-in-discord). A new channel
  writes messages and has the sounds for joining and leaving; a channel set up before these settings stays silent until you turn them on;
- **In the call**: the longest call in minutes (180 by default, 0 for none).

A caller's number can be forged. The PIN is what keeps strangers out; the console says so next to
the outside settings.

To reach a channel from a line, pick **Discord channel** as the destination of an incoming
number, or as a key in an IVR menu. In a call flow, add the step **Connect to Discord**.

Needs discord.view to see the channels of a department and discord.edit to change them. In
multi-company mode a Discord server belongs to the companies it was set up for: the first channel
of a company in it takes integration.edit too, and after that the company's own admins see its
voice channels and roles and add more. The page
shows who is in each channel by phone; **End** ends every call in it and the bot leaves.

A person without discord.view lists the channels they may dial from their own extension with
`GET /api/me/discord-channels` (`neopbx discord mine`): the channels whose inside rules let the
extension's department in, when the person has discord.use there, with the number and the name
only. The phone app and the car offer these.

### Command line

```sh
neopbx discord connect --name "Fernhill bot" --bot-token-stdin < token.txt
neopbx discord bots                      # the bot's id, servers and invitation link
neopbx discord voice-channels BOT SERVER # the server's voice channels as the bot sees them
neopbx discord test BOT --server SERVER --voice-channel CHANNEL
neopbx discord add --bot BOT --server SERVER --voice-channel CHANNEL --number 850 --name Support --inside-everyone --outside-people=false
neopbx discord change CHANNEL --outside-anyone --pin-stdin < pin.txt   # anyone from outside, with a PIN
neopbx discord change CHANNEL --alone-seconds 60 --fallback '{"kind":"queue","id":"1"}'   # where a call goes on
neopbx discord change CHANNEL --welcome announcement.3 --waiting ringing --mute-hint=false     # what callers hear
neopbx discord roles BOT SERVER          # the server's roles, for the two below
neopbx discord change CHANNEL --message --ping-role ROLE --control-role ROLE --sound-join announcement.4
neopbx discord calls CHANNEL
```

All commands: [neopbx discord](https://docs.neopbx.org/command-line/reference/discord).

## For the caller

1. Dial the channel's number (or the line's number, or the IVR key).
2. From outside, enter the PIN and the hash key when asked.
3. "One moment, please", or the channel's own welcome, then "You are now in the Discord channel. To mute or unmute yourself,
   press 1." If nobody is there yet: "Nobody else is in the channel right now." After the time a
   caller waits alone the call goes on.
4. **1** mutes and unmutes, with a short tone. Somebody in Discord may mute a caller too; then only they unmute them.
5. Hang up to leave. The bot leaves with the last caller.

A call that goes on somewhere does so without a word from the channel. One that does not ends with a sentence when the time is up, an admin ended it, the bot was removed from the
channel or the connection to Discord was lost. When the bot has to join the channel again to
repair the connection and that takes more than three seconds, the callers hear that the
connection is being restored. A caller who waits for the bot hears a sentence too
when it cannot join or the audio does not connect, instead of waiting in silence.

## Tests

- `discord/discordfake`: a fake Discord with the REST API, the gateway, the voice gateway with
  both AEAD modes, DAVE as Discord runs it (the fake is the MLS external sender, real dave-go
  sessions for its speakers), hidden channels, permission changes, kicks, voice server moves and
  dropped connections. The speakers send tones and check what they hear by frequency. Its voice
  gateway runs one transition at a time, always executes a transition it announced (when every
  member is ready or after two seconds), removes a member who left or flagged an invalid commit
  after that and adds it again with its next key package, and revokes proposals nobody committed.
  A test can bend its messages to the bot (`BendBot`: late, twice or dropped, by opcode), have it
  ignore the bot's messages (`IgnoreFromBot`), re-create the group while audio flows
  (`RecreateGroup`, or `RecreateGroupLate` when the speakers hear of it after the bot), send the
  next epoch's proposals while a transition is in flight (`ProposeEarly`), keep sending the bot's
  frames to someone who left (`LeaveButListen`) and confirm the bot's leaves late
  (`DelayLeaveConfirmations`).
  `Options.Log` takes its account of the group; the tests put it into the same log as the
  bridge's, which a failed test prints.
  Two things the fake does are not in Discord's documentation, and the bridge relies on both: a
  voice connection that closes takes only its own session out of the channel, not a newer one of
  the bot, and voice state requests are answered in the order they were sent. If Discord did the
  second differently, a leave confirmed after the next join would end that call as "removed".
- `discord` tests: audio both ways through DAVE in both modes, silence, a moved voice server, a
  resumed gateway, a removed bot, and every refusal (token, View Channel on a hidden channel,
  Connect, Change Nickname, a busy server). `TestDAVEFallsBackIntoStep` bends the voice gateway in
  ten ways, measures that the audio comes back both ways and that the faults the bridge can take
  in place cost no resync; a speaker can send frames nobody
  can decrypt (`SendUndecryptable`); other tests cover the rejoin when resyncs do not help, the
  end as lost when the rejoin fails, quick rejoins, people coming and going, a late leave
  confirmation, someone who left and still gets the frames, a slow uplink and late frames in the
  jitter buffer. The audio tests run at most half as many at once as there are CPUs, and their
  windows count the 20 ms frames the bridge passed on instead of wall-clock time: on a machine too
  busy to keep up the bridge drops audio to keep its delay down, which is no silence.
- `engine` tests: admission, prompts, mute, the time limit, an admin's end and the bot's removal
  on the fake Asterisk, the prompt while the bot rejoins, an audio channel Asterisk makes late
  (`MakeExternalLate`) or after a failed request (`LoseAnswers`), and that nothing is recorded.
  `discord_ends_test.go` has each way on: the fallback, a flow's step, and that a call is recorded again
  after the channel. `callflows/discord_test.go` has the step with the flow's variables and the reason.
  `discord_press_test.go` has a call that rings first, every button, presses that come twice or too late, and the sounds.
- `discordcalls/messages_test.go`: the message of a call from ringing to its end against the fake Discord, names and numbers in it,
  presses without the role or for another bot, server, channel or message, a slow Discord, one that refuses the message, and a
  server that starts again in the middle of a call.
- `console` tests: the token never comes back, channels stay in their departments and companies,
  every refusal has a text.
- `calls/discord_test.go` (CI, job "call tests"): two inside phones and one from outside through
  the real Asterisk, the phone farm and the carrier simulator talk with two speakers of the fake;
  an extension of nobody, a number not on the list and wrong PINs are refused; mute works; the
  bot joins once and leaves after the last caller. `TestQuickRedialsKeepTheAudio` has the next
  caller dial the moment the last one hung up and checks every 300 ms of each room that audio
  flows both ways; `NEOPBX_DISCORD_REJOIN_MINUTES` (a test setting, read by no server) runs it for
  that many minutes instead of three rooms. `TestACallerAloneInADiscordChannelGoesOnToAPerson` leaves a
  muted caller in an empty channel until the fallback rings: the two hear each other, and the recording
  holds the talk alone. `TestACallIsRecordedAroundADiscordChannelNotInIt` talks before, in and after a channel and
  finds the people in Discord in neither recording. `TestACallRingsInDiscordAndIsSentOn` answers a ringing call by its button,
  mutes the caller and sends them on to a phone.
- `web-ui/e2e/discord` (browser): connect, test and remove a bot, add, change and delete a channel,
  against the fake Discord of the [test stack](test-stack.md#the-fake-discord).
- The contract suite and its goldens hold the routes to openapi.json for every role.

### Checking with a real bot

`TestALiveDiscordChannel` in `discord/live_test.go` runs the bridge against Discord itself. It
skips unless a bot's token, server and voice channel are in the environment:

```sh
cd neopbx-server
NEOPBX_DISCORD_LIVE_TOKEN=... NEOPBX_DISCORD_LIVE_GUILD=... NEOPBX_DISCORD_LIVE_CHANNEL=... \
  go test ./discord/ -run TestALiveDiscordChannel -count=1 -v
```

The test needs nobody in the channel and presses no button. By hand, for the message: let a call ring first with a role to notify, answer, mute
and send on with two accounts, one without the role. By hand, for the voice: call an empty channel, stay a minute, then have somebody
join and talk both ways, leave and join again.

Put the token into the environment from a password manager, not on the command line. The test
runs the console's Test, then plays a phone over AudioSocket: two seconds of a quiet 440 Hz tone,
five seconds muted, hang up. It checks the nickname during and after the call, that no connection
dropped, that DAVE was chosen and that frames went to Discord. The bot is in the channel for
about ten seconds; use a channel where that disturbs nobody. The call tests cannot do this: their
network has no way out by design.
