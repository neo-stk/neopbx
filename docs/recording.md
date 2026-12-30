# Call recording

NeoPBX records calls by rules: per extension, queue, trunk, department or for the whole server,
by direction, always, on demand or never, with a notice before the recording where the law asks
for one. Parties pause and stop a recording with dial codes during the call, or through the call
control API. Each recorded span of a call is one WAV file in the media folder, stereo with one
party per channel for a call of two, mixed for more. Files can be encrypted with the server secret,
are deleted by retention, archived to a backup target, and listed, played, downloaded and deleted
in the console with an audit entry for each. This page is for people who work on NeoPBX.

| Part | Where |
|---|---|
| Rules, the decision, the recorder in the engine, files, storage, jobs | `neopbx-server/recording` |
| Companions (what runs next to an answered call) | `neopbx-server/engine/companion.go` |
| Muting a live recording, fetching and deleting its file | `asterisk.Recordings` (`asterisk/types.go`, `asterisk/ari/recordings.go`, the fake) |
| Archive targets for files other than backups | `backup/target.OpenFiles` |
| The routes | `neopbx-server/console/routes/recordings` |
| The tables | migration `0019_recording.sql` (`recording_rules`, `recordings`, `recording_parties`, `call_segments.recording_id`) |
| Console pages | `/supervisor/calls/recordings`, `/phone/recordings`, Settings › Recording and speech (`/admin/settings/recording`; `web-ui/src/routes/(console)/supervisor/calls/recordings`, `admin/settings/recording/RecordingRulesPart.svelte`, `src/lib/settings/tabs/RecordingsTab.svelte`) |

## How a call is recorded

Recording is a companion of the call engine (`engine.Companion`): something that runs next to the
call's application from the answer to the end. `recording.Service.Companions` gives every answered
call a recorder. The engine tells it when the call was answered and whenever its parties change (a
transfer, a merge, a party that left), hands it every event of the call's legs (DTMF too), and the
events of the recordings and snoop channels it started. `Call.RecordFor`, `Call.SnoopFor`,
`Call.PlayFor` and `Call.AddSpan` are its tools; the application of the call never notices it.

When the call is answered the recorder applies the rules (below). When they say "always":

1. With an announcement, it plays `recording.notice` (or `recording.notice_key`) into the call's
   bridge. Both parties hear it first; the recording starts only when the playback finished. With
   `notice_key`, a party that presses the objection key during the notice ends it: nothing is
   recorded on this call, `recording.objected` plays, and the journal gets a `recording` segment with
   the result `objected`. With `notice_optin` (queue rules only, #416) it plays `recording.ask_key`
   followed by three seconds of silence, and the call is recorded only when the caller presses the
   key (`objection_key`, 1 when empty) during it. Only the person who came through the queue
   agrees: the caller, and on a queue callback the person called back, never the agent or a
   colleague the call is transferred to. The journal gets a `recording` segment with the result
   `agreed`, and the recording starts at once; without the key it gets `not_agreed` and nothing
   is recorded for the rest of the call, also after a transfer or a restart. When someone starts
   a recording by hand later, the caller is asked again, and only their key starts it. A restart
   while the question plays asks again. Among the rules of a call's parties `notice_optin` is
   the strictest announcement, before `notice_key` and `notice`.
2. It starts a span: a new recording id (16 hex digits) and a journal segment of kind `recording`
   that names it (`recording_id`).
3. Stereo (the setting, on by default) with two parties: a snoop channel per party that hears what
   that party says (`spy=in`), each recorded to its own file, `npr-<id>-1` and `npr-<id>-2`. Asterisk
   24's ARI records a bridge only mixed (`POST /bridges/{id}/record` "records the mixed audio"), and
   a channel in a bridge cannot be recorded by itself, so snooping each party is the way ARI offers
   to keep them apart. A call of three, or a snoop that fails, is recorded from the bridge, mixed:
   `npr-<id>-m`.
4. The recording ends before anyone else joins the call: a blind transfer (from a phone, through
   the API or the console), parking (on a park number or through the API), an attended transfer
   and a merge. The engine asks every companion that implements `engine.PartyGuard` before the
   bridge changes; the recorder asks Asterisk to stop its recording there. A transfer the engine
   refuses for another reason (a number out of reach, an outside call not allowed) leaves the
   recording as it is. When people talk again, the recorder decides afresh, the same way as at
   the start: the rules for the new parties; a caller's yes in a call flow, as long as the rules
   let it record them; a start on demand, while the person who started it may still control it.
   A manual stop and an objection keep the recording off for the rest of the call. A recording
   the parties paused stays paused through every change of parties: nothing is recorded until
   someone resumes it (`*2` or `resume`), and the resume records the people on the call then, as
   the rules, a caller's yes or the person who started it allow.
   While somebody asks a colleague with the [transfer code](transfers.md#attended-transfer-with-a-key-code),
   the recording goes on and holds silence, as while a door's code goes out (`engine.ToneGuard`).
5. The engine never waits for Asterisk to answer a stop: the request goes out next to the
   engine's loop (`engine.Call.StopRecordingLater`), and every other call goes on meanwhile.
   A stop Asterisk refuses is asked once more the same way. Either way the span ends in the
   journal at the moment the stop was asked for, and its file is cut there, measured from the
   moment Asterisk started the file, so nothing it writes after that is kept. Asterisk answers the stop
   of a recording it has not begun yet with success and records all the same, so the ARI client asks until the
   recording is over (`Client.StopRecording`, #2944). The cut goes
   into the recording's variable in Asterisk in the step that asks for the stop, before anything
   else runs (below, "Across a restart"), and into its row (`limit_ms`) beside it, so a server that
   stops right after, or restarts while Asterisk still writes, cuts the file there too, and no
   call waits for the database. A track that never reported its start has no place in the
   file and is left out. A recording that ended within five seconds before any track reported its start leaves
   nothing: its entry goes at once and its audio as soon as Asterisk lets it be removed, also by the next server
   (`heldNothing`, #2944). While the answer is out, and when the stop still fails:
   - A party who leaves: the others go on talking. No second recording starts next to the one
     Asterisk may still be writing; a new one starts only once the stop worked.
   - A stop someone asked for (dial code or API): both sides hear `recording.stopped` once
     Asterisk stopped it, or `recording.not_stopped`, and the API answers then, with
     `recording_stop_failed` for the second. `GET` says `recording: false` from the moment the
     stop was asked for. The next stop, by `*1` again or through the API, asks Asterisk again; no
     new recording starts while the old one runs (a `start` answers `recording_stop_failed`).
   - A transfer, park, join or merge waits for Asterisk's answer without holding up anything
     else, and asks once more for a recording whose stop failed before. The wait belongs to the
     request: an API request that ends or times out before the wait is over gets its error and
     nothing is carried out, and a phone that hangs up has its transfer refused. If the recording still
     runs, the change is refused (`recording_not_stopped` through the API, a declined transfer
     on a phone), both sides hear `recording.not_stopped`, and the call goes on with the parties
     it had, a consultation that still rings included; the rules then record them again in a
     file of their own. The call's record names no outside number it did not dial.
   - An emergency call, a transfer to an emergency number and a join or merge with an emergency
     call never wait and are never refused or ended because of a recording: the stop is asked
     for, the call goes on at once, and the file is cut at that moment. The server logs a
     recording that could not be stopped as an error. A call that reaches an emergency number
     by a transfer, a join or a merge is an emergency call while the emergency service is on
     it, as one dialled directly: recorded only by rules with the direction `emergency`, and its
     maximum duration and the other call limits stop. Their recording starts once the old one
     has stopped; with a stop that never works, it never starts. When the emergency service
     leaves a call that people stay on (a merge of three), it is an ordinary call again from
     then on: the ordinary rules record it, and the call limits and a maximum duration apply,
     counted from then.

Asterisk writes 16-bit PCM WAV files at 8 kHz (`format=wav`) into the spool folder's `recording/`.
When a span ended and every track finished, the service fetches the tracks over ARI
(`GET /recordings/stored/{name}/file`), joins them into one file with a channel per track, lined up
by the time each track started, writes it to `<media>/recordings/YYYY/MM/<id>.wav` (encrypted:
`.wav.enc`), stores size, SHA-256, length and pauses, and deletes Asterisk's copies. A track Asterisk
never reported done is fetched after 30 seconds anyway. Spans a stopped server left are finished at
the next start from what Asterisk kept, cut where their stop was asked for, or marked failed
(`server_stopped`); a span whose call the new server took over is not one of them, and neither is
one Asterisk still writes (`GET /recordings/live/{name}`), which is looked at again later.

Asterisk does not make its `recording/` folder; the installs do (`docker/entrypoint.sh`,
`install/neopbx.sh`, `install/neopbx-docker.sh`, the call test harness).

### The time of a mixed file

A cut is a time: where a recording was stopped, or where somebody came into a conference who had not heard the
notice. So a file has to run as the clock does. Asterisk throws a channel's audio away while the channel reads a
key, so a file written from it lacks the length of each key pressed on the call (about 0.1 s). It runs behind the
clock, and a cut made by the clock leaves that much too much in it. From build level 12 on
(`docker/asterisk/recorder-time.patch`, #2996) the channel that records a bridge reads silence meanwhile, so the
file is as long as the call, and still holds nothing of the keys, nor of what others say while one is pressed. Only a
phone or line that sends keys in the audio can leave a few milliseconds of each, from before Asterisk knows it for a key.
A stereo recording has a track per person, which no key shortens.

When a file that is cut is made, its length is compared with the time from its start to its end in Asterisk, on any
build and for stereo too. What it lacks comes off the cut (`cutAt` in `recording/filetime.go`): an Asterisk that stood
still for a while, as when its machine was paused, wrote nothing meanwhile.

An older build goes on after an update of the server until Asterisk restarts. There, and while the server does
not know which build runs, it cuts a mixed file earlier (`recording/filetime.go`):

- Each key takes its length off the cut, 100 ms at least, and 40 ms more: Asterisk drops whole pieces of 20 ms.
  That is counted as the keys come, so it is in the cut that is kept in Asterisk and in the row, and holds
  across a restart of the server.
- What the file lacks beyond the keys counted comes off by the comparison above: a key still held at the cut, or
  pressed while no server ran, or before an update to a server that counts them.

So the file may lack its last moments, about 40 ms for each key, and holds nothing from after the cut. The entry
says so: `duration_ms` is the length of the file, and `cut.from` of a conference is where the file ends. Pauses are
silent in Asterisk itself and need no cut, but their times in the entry run ahead of such a file by its keys. When
the server stops between the cut and the file, the next one makes the file with the cut that was kept, without the
comparison.

### Across a restart

A recording that runs when the server restarts or updates goes on (#2016). Asterisk keeps writing
the files, of the bridge or of the snoop channels, and the call's adoption snapshot holds what the
recorder needs: the span, its tracks and when each started, and whether it is paused, stopped or
was refused. The new server's recorder takes the span over (`engine.CompanionTakeover`): it plays
no second notice and starts no second recording, the journal's `recording` segment stays one
segment, and the one file covers the call before and after the restart, with the pauses in their
places. A recording someone stopped stays stopped. A notice that was playing at the restart is
played again, and the recording starts after it as usual. A stop that was out at the restart is
asked again, and no new recording starts until it is answered. The recording keeps the retention
of the rule that started it. What a caller said about recording in a call flow is in the call's
snapshot from the moment they said it, so a "no" holds after a restart in every state of the call.

A server that takes calls over reads nothing from the database in the engine's step, so no call waits for it
because of another one (#2922). Before the engine begins it reads once which recordings run (`Service.Preload`)
and what every open call did so far (`calling.Journal.OpenHistories`), and Asterisk's variables (below) say the
rest. When the database did not answer by then, or knows nothing of a recording, the recording goes on and the
question is asked beside the step (`recording/startrows.go`), again and again until it is answered: one that was
stopped or deleted meanwhile ends then, and its file where its entry says. One that Asterisk has no variable of ends
when the database does not answer within two seconds.

The snapshot goes to Asterisk after the recording's entry and the call's journal are saved, so it may be
older than they are. Then they count (#2878): a recording whose stop is saved is not taken over, Asterisk
is asked to stop it, and its file ends at the stop; a pause stays a pause; and after an objection nothing is
recorded and nobody is asked again. Before the call hears that its recording is paused, goes on, is stopped or
will not be made, Asterisk has it in a global variable of the call (`NPBX_REC_<call id>`, in a conference room
`NPBX_RECROOM_<call id>`; `recording/word.go`). That waits for no disk, so it holds too when the server stops
while its database stands still, and it counts before the snapshot and the journal where it is newer. A pause is
written there before the tracks are muted. Only when Asterisk does not take it the journal is saved first, for
two seconds at most. While a door's code goes out it says until when, and the next server stays silent as long.
A recording that began after the last snapshot is ended, as nobody could stop or
pause it, and the recording goes on in a new one after the announcement, as after a change of parties. When
the database does not say how a recording ended, it counts as stopped. A conference room's stop and an
objection in it hold the same way.

Each recording has a variable of its own too (`NPBX_RECSPAN_<recording id>`; `recording/spanword.go`, #2897):
what its entry says, from before Asterisk records anything, and where its file ends, before Asterisk is asked
to stop it. The database gets both beside the call's step, in order, so no call waits for its disk, however long
that takes. A server that finds a recording whose entry does not say that it ended, or that has none, reads the
variable: the entry gets the rule or person that started it, who talked, its pauses and its end. The variable goes
once the entry has the end. Only when Asterisk does not take it the step writes the entry itself and waits two
seconds at most. An emergency call never does, nor a transfer to an emergency number or a join with an emergency
call: the number is dialled at once, and the entry gets the recording's end beside it (#2927).

A track asked for in the few milliseconds before a restart, whose start (`RecordingStarted`) the
old server never heard of, starts when it was asked for: the snapshot keeps that time, and a span
paused at the restart mutes the track then. A snoop channel of a stereo track that entered the
application during the restart gets its recording from the new server.

### A start Asterisk does not confirm

When Asterisk does not answer in time as it is asked to record, nobody knows whether it does. The call or the
conference then says that it is not recorded, and it is not (`engine/unconfirmed.go`, #2963): the engine stops and
removes such a recording whenever it begins. It looks at once when Asterisk reports the start, and every five
seconds at the latest otherwise, until Asterisk had it and it is over, or its channel or bridge is gone. The same
goes for voicemail messages, greetings, spoken names and the steps of a call flow. A recording has no entry then,
and the journal says that it failed, with its end at its start.

`NPBX_RECASK_<name of the recording>` is set in Asterisk before each start and removed once the start is confirmed
or nothing of the recording can be left. The next server gives up whatever still has it. When Asterisk forgot it
too, the journal's segment has the audio removed. So a recording whose start was confirmed in the very moment the
server died is removed as well. When Asterisk does not even take the variable, it is not asked to record.

One side of a stereo recording that begins late is different: the call says that it is recorded, so the side is
taken from when it begins, unless the recording ended before. A side that never began holds nothing up: the file is
made of the other one.

The file holds silence where a side is missing, which sounds like a person who said nothing. So the recording says it
(`missing_sides`, #2984): which side, from when and until when, null for its end. A side counts as missing after a
second. That goes for one that began late or never, also after the party moved to another device, for one whose
recording broke off, and for one Asterisk has no file of. The row keeps it next to the pauses, in the same column. The
console shows it with the recording and in the lists, the apps under the player.

### A start the server does not hear of

Asterisk says yes to a recording, the people on the call or in the conference are told that they are recorded, and the
event of its start is lost, as when the connection for events breaks in that moment. The engine then asks Asterisk for
the recording's state (`GET /recordings/live/{name}`, `engine/unheard.go`, #2983): a quarter of a second after the
request, then every two seconds at the latest, at once after a reconnect, and at once when somebody pauses it or the
code of a door goes out. It asks beside the call, which goes on meanwhile, and at most 16 questions wait for an
answer at the same time. A recording that runs counts as begun, so it is kept.

A pause and the code of a door do not wait for that answer: the recording is silenced at once, as it may run already.
Asterisk refuses that for one it has not begun, which is silenced at its start then. When Asterisk does not answer,
the recording stops, as any other that cannot be silenced.

It counts from Asterisk's yes to the request. When it was waiting in Asterisk, or Asterisk never answered the request,
it counts from the answer to the question, so the file of a recording somebody stops may lack its last moments. One
that never ran, or that had not begun when it ended, leaves no audio. A recording that was given up is not asked for:
people were told that there is none.

A recording's file is made as soon as Asterisk reported its end or answered its stop, whichever comes first, and
has closed the file: it answers the stop a moment before that (#2951). On a slow disk the service waits up to five
minutes for that. When Asterisk says nothing of the end, it takes what is there after half a minute.

### An entry the database did not take

The entry of a recording that starts while the database does not answer waits in the server's memory
(#2803). A server that stops writes what waits first, for at most 6 seconds. When it cannot, the
audio is in Asterisk's folder without an entry, and the next server looks for it 15 seconds after its
start, and again until Asterisk and the database have answered (`recording/orphans.go`, #2836). While Asterisk
runs on, the recording's variable has the whole entry (above). When Asterisk stopped too:

- A recording whose call or conference room the journal names (its segment carries the recording's
  id) gets an entry with who talked, where the call came from and its department, so the same people
  may hear it as any other.
- One whose call is not known either gets an entry without them, from the time it was found. Only
  people who may hear every department's recordings see it, and Home says so until it is deleted.
- The file ends where the journal says the recording was stopped, however long Asterisk wrote on. Nothing of a
  conference room's is kept, as nobody can say who had heard the announcement (#2896).
- One that was deleted is not made again: its audio is removed. A deletion also removes what Asterisk
  still has of a recording.
- One without its call is not transcribed by itself.
- Both have the reason `recovered`, since the rule or person that started them is not known, and the
  retention of the settings. The log names each.
- A recording that is still written is left alone until it ends. A call that goes on over the restart
  keeps its recording, and the new server writes the missing entry. So does a conference room's (#2855),
  so its moderators see and stop it. One the journal says was stopped, or that was deleted, is not taken
  over: Asterisk is asked to stop it, and what was said after the stop is in no file.

### Pausing

A pause mutes every track of the span (`POST /recordings/live/{name}/mute`). Asterisk's recorder
then writes silence in place of each voice frame, so the file keeps its time line and the paused
span holds no audio of either party. The journal gets a `recording_paused` segment, and the
recording's row its pauses as milliseconds from its start.

A recording is paused once Asterisk has silenced it, never before (#2889). When Asterisk refuses or does not
answer, the recording stops: its file ends where the pause was asked for, the call hears `recording.stopped`
(`recording.not_stopped` when the stop fails too), and the API answers 409 `recording_pause_failed` with an
audit entry `recording.stopped`. The same happens when a track that starts during a pause is not silenced, and
when the code of a door goes out and the recording cannot be silenced for it, and when a server that takes a
paused recording over cannot silence it again. Nothing starts it again but a person.

A paused recording goes on once Asterisk lets it be heard, never before (#2899). When Asterisk refuses, does not
answer or has the recording no more, it stops the same way: its file ends at that moment, with the pause to its
end, the call hears `recording.stopped`, and the API answers 409 `recording_resume_failed`. So do a recording that
stays silent after the code of a door, one that a new server lets go on, and one held after a change of parties
that cannot begin.

### Dial codes and the API

During a call a party dials the toggle code (`*1`) to start or stop a recording and the pause code
(`*2`) to pause or resume it, as the recording settings name them. The call's bridge passes the
digits to the engine (`engine.Config.BridgeDTMF`, which keeps the call out of native RTP bridging,
where Asterisk would carry the digits past its core unseen). The same actions are
`POST /api/calls/{id}/recording` with `start`, `pause`, `resume` or `stop`; `GET` says how the call
is recorded. A start on demand plays the announcement the rules ask for first, or
`recording.started`; pause, resume and stop play `recording.paused`, `recording.resumed` and
`recording.stopped` to both sides, or `recording.not_stopped` when Asterisk refused the stop
(see above).

### Storage

Before a span starts, the recorder asks whether the storage is full: over the quota of the
settings, or less free space on the media folder's disk than they keep (500 MB by default). Then
the call goes on unrecorded, the journal gets a `recording` segment with the result `storage_full`,
and the owners and system admins get a mail (and again a day later while it stays full, and when it
has room again). The service measures every minute and after each file.

## Rules

A call to a help line is never recorded or transcribed, whatever the rules say: the engine gives it
no recording companion and refuses on-demand recording ([calling.md](calling.md#help-lines)).
Nor is a fax: when a call turns into one (its fax machine is detected, a person takes it as a fax,
or it reaches a fax box), a recording that runs stops at that moment, before the fax starts, and
what was recorded before is kept like any recording of the rule (decision P106); recording cannot
start again, and on-demand recording answers `call_is_fax`
([fax.md](fax.md#fax-calls-are-not-recorded)).

| Field | Values |
|---|---|
| `applies_to` | `extension`, `queue`, `trunk`, `department`, `server`, `conference_room` |
| `target_id` | the extension, trunk, queue or conference room; empty for department and server rules |
| `department_id` | the department of a department rule, the queue's for a queue rule, the room's for a conference room's, the extension's for an extension rule, empty for server and trunk rules |
| `direction` | `all`, `external` (inbound and outbound), `inbound`, `outbound`, `internal`, `emergency` |
| `mode` | `always`, `on_demand`, `never` |
| `announcement` | `none`, `notice`, `notice_key` with `objection_key` (5 when empty), and for queue rules `notice_optin` with the key the caller agrees with in `objection_key` (1 when empty) |
| `allow_control` | parties of an `always` rule may pause, stop and start it (on demand always may) |
| `protect` | extension rules: others may not record this extension's calls |
| `retention_days` | how long its recordings are kept; 0 for the setting |

`recording.Decide` is the decision, a pure function with table tests:

- For each party of the call (each extension that talks in it, or the call itself when none does)
  the first enabled rule that applies and matches the direction wins, in this order: the
  extension's, a queue's, the trunk's, the party's department's, the server's; inside one kind by
  position. A call went through a queue when its journal has a segment whose target is that queue
  (`QueuesInJournal`), as the queues part writes while the caller waits.
- The call is recorded from the start when a party's rule says `always`, unless another party's
  rule protects that party (`protect`) and the protected party's own rule does not say `always`.
- A party may control the recording (dial codes, the API for its own extension) when its rule says
  `on_demand`, or `always` with `allow_control`, and no other party is protected. Someone outside
  the call with `call.control` may control it unless a party is protected.
- The strictest announcement of the rules that do not say `never` plays.
- A call flow can ask the caller first (`record_call`, [call-flows.md](call-flows.md)): "no" records
  nothing on the call whatever the rules say, also on demand, and the no goes with the caller into
  the call an attended transfer joins them to; "yes" records it once someone answers, with the reason
  `call_flow` and the announcement the rules ask for. A caller's yes cannot override a protected
  extension, including one set to `never`. Protection is checked again when the parties change.
- A recording a yes started names whose yes it rests on: the numbers of the callers who said yes,
  set when it starts (`consent_numbers` in `GET /api/recordings/{id}`, "anonymous" for a caller
  without a number), so a joined call that rests on two yeses shows both (#1770).
- A yes covers the people who were on the call when it was given, and people of the phone system on
  their own devices, whom the rules cover. When an attended transfer or a merge brings in someone
  from another call, the yes records them only if they said yes in their own call
  (`engine.ValueRecordingAsked` carries that over); otherwise only a rule that records them without
  asking starts a recording, with the reason `rule`. The same holds when a call moves to a phone
  number ([own-devices.md](own-devices.md)): whoever answers there was not asked, also when the
  person who moved it gave the yes. The recording the yes started stops before they are bridged
  (`engine.MoveGuard`), the move waits for Asterisk's answer, and a stop that fails refuses the
  move: the person at the number hears `unavailable.try_later` and is hung up, the move ends
  `failed` (the record's move segment says `recording_not_stopped`), and the call stays where it
  was and hears `recording.not_stopped`. Hanging up the old device while the move waits leaves
  the call to the move. An emergency call's move never waits. A recording by a rule or on demand
  goes on across the move as one recording.
- A message a caller leaves at a call flow's `record` step is a recording with the reason
  `call_flow_message` ([call-flows.md](call-flows.md#messages-callers-leave)).
- A supervisor who barges in is recorded only if the rules record them, taken alone, without
  asking ([supervisor.md](supervisor.md)). A barge the recording refuses is told to the supervisor
  only.
- **Emergency calls are matched only by rules with the direction `emergency`.** No other rule
  records them, on demand neither, and without such a rule nobody may start a recording of one,
  not through the API with `call.control` either. Only the people on an emergency call pause, resume
  or stop its recording.

- A conference room is recorded only by a rule of its own (`conference_room`, direction `all`), which
  covers no call; [conferences.md](conferences.md#recording-a-room) says how the rules of the people
  in it count.

Rules of the whole server (`server`, `trunk`) change only with `recording.edit` from a system role;
department, queue and extension rules with `recording.edit` in their department.

## Recordings: who sees what

- Everyone sees the recordings of calls their own extension took part in (`recording_parties`),
  without a permission: list, play, download, and search their transcripts. Only those started
  since they got the extension count: the previous person's recordings of it are not the new
  person's, and a call of theirs shows no recording to the new person without `recording.view`.
  Each change of person starts the count again (see calling.md).
- `recording.view` adds the recordings of the departments it reaches (a recording belongs to its
  call's department). Managers and the owner hold it; system admins do not by default, as in 3CX.
- The recording of a conference room lists no parties: only `recording.view` in the room's department
  reaches it.
- `recording.delete` deletes them in those departments. Leaving a copy in the archive
  ([Deleting](#retention-archive-encryption-backups)) needs it from a system role, by default the
  owner's.
- A recording the person may not see answers 404.

A player that jumps around in the audio makes one play; from another address, or after an hour, it is
the next one. Every play, every download, every delete and every change of rules and settings writes
an audit entry: `recording.played`, `recording.downloaded`, `recording.deleted`,
`recording.started`, `recording.paused`, `recording.resumed`, `recording.stopped` (through the API),
`recording_rule.created`, `recording_rule.updated`, `recording_rule.deleted`,
`recording.settings_updated`, `recording.delete_failed`, `recording.archive_copy_left`, from the jobs
`recording.expired`, `recording.archived`, `recording.dated` ([below](#retention-archive-encryption-backups)) and
`recording.deleted` (a deletion that failed before), and
from the recorder of a conference room `recording.cut` and `recording.halted`
([conferences.md](conferences.md)).

## Mails about new recordings

With `recording_mail` on an extension (off by default; `PATCH /api/extensions/{id}`,
`neopbx extensions update --recording-mail true`, the extension's sheet) its person gets a mail
about each new recording of a call they took part in, once the file is ready
(`recording.Service.SetReady`, `console/routes/recordings/newmail.go`). The mail says who talked,
when and for how long, and links to `/phone/recordings?id=<id>`. It carries no audio and no
transcript, and the link plays nothing by itself: the console asks for the sign-in and then for the
right to see the recording. A recording from before the person got the extension is not mailed to
them. A call to a help line is never recorded; the mail checks it again and names nobody who
called one (decision P86). Without mail settings nothing goes out, without a console address the
mail has no link.

## Retention, archive, encryption, backups

- **Retention.** Fewer days for the setting or a rule take a signed-in person
  ([reports.md](reports.md#retention)). So does every change of the rules after which some call would be
  kept for less than before: a rule that takes calls from one that keeps them longer, by being more specific or
  by standing before it, also when it is only moved or switched on, and a rule that leaves its calls to one with
  fewer days (#2861, #2866). The server compares the rules before and after the change for every kind of call
  they cover (`recording/keepless.go`). What a call is kept for is what the rule in charge of it says, also while
  that rule records nothing, so a change in several steps is no way around. The audit entry has both numbers.
  Moving an extension, a queue or a number to another department counts the same way when the rules there keep
  its calls for less, or do not record calls that were recorded before (`recording.MoveKeepsLess`, #2891), one
  at a time or several at once. So does moving a number to another line, alone or with its department: the rule
  of a line keeps the calls of every number on it, whoever answers them (#2908). The audit entry of the move then
  has `retention_days` or `recorded` with the value before. The rule of an extension or a queue goes with it to
  its new department, so the people who may edit the recording rules there see and change it; rules of what moved
  before an update to this version follow right after it, each with an audit entry `recording_rule.updated` (#2898). Between companies an extension leaves its rules
  behind. A
  recording keeps `keep_until`: its start plus the rule's days, else the
  setting's (90 by default; 0 keeps it). Messages from call flows have a setting of their own, 30 days by
  default, and do not follow the recordings' one; a rule's own days hold for them too.
  The end is set when the recording starts: another setting or rule holds for new recordings only. One whose file
  could not be made (`failed`) goes at its end too, with what Asterisk still has of it. Recordings that an
  earlier version finished after a stop of the server had no end. The first hourly job after the update gives
  them one (`recording/undated.go`, #2860): what their rule or the setting said when they were made, counted
  from their start, and no earlier than a week after the update. What applied then is in the audit log. When
  the rule of one is not known any more, the longest of the rules there were counts. One that was made while
  recordings were kept for ever stays without an end, and so do a message from a call flow and one from a time
  the audit log, which keeps a year, does not tell of. The audit entry
  `recording.dated` has how many got one. The hourly job deletes expired recordings, their files on
  the server and in the archive, in batches of 200, and tries the deletions again that failed. One
  that cannot go stays and holds none of the others back.
- **Archive.** With an archive target (a backup target: folder, SFTP or S3) and days, the hourly
  job copies older recordings to the target's folder `recordings/<server id>/`, or moves them (the file leaves
  the server, and playing fetches it back). Servers that share a target keep apart that way (#2907). Copies an
  earlier version made stay in `recordings/` itself; which of them are this server's is written once into
  `copies-in-recordings.txt` in its own folder, from what its database names, with their size and SHA-256, and signed
  with the server's secret: a list somebody changed does not count. The server lists, takes back and
  deletes no other copy there. While another server with the same id uses the target, such as a copy of a whole
  install, it removes none ([backup.md](backup.md#two-servers-with-the-same-id)). The backup part's target interface is used through
  `target.OpenFiles`, which takes recordings' names and never touches the backups on the target. A target
  that is switched off gets no copies: the archive stops and Admin home says so, while recordings moved there
  still play and can be deleted, and it cannot be chosen anew. One
  that cannot be archived holds none of the others back and is tried again an hour later. The row names
  the copy before it is written, and a deletion ends the copy of its recording and waits for it, so the
  row stays until its copy is gone, whenever the server stops.
- **A copy counts only as the file that was archived** (`recording/copyname.go`, #2926), as others may write to the
  target. The server compares its size and SHA-256 with the ones in the database before it plays it: another file
  answers 409 `recording_copy_changed`. After a restore that does not know the recording, the name says it:
  `<id>-<code>.wav`, where the code is made of the server's id, the recording's id, the size and the SHA-256 with the
  server's secret. For copies from before the name had it, `copies-in-recordings.txt` has the size and the SHA-256;
  without them a copy can only be deleted. A file on the server that is not the one the server made is not
  archived, and Admin home counts it with those that cannot be archived.
  The archive's target cannot be deleted while the setting names it (409
  `backup_target_used_by_recordings_archive`) or while recordings moved there are kept only there
  (409 `backup_target_holds_recordings`); copied recordings do not keep it.
- **Deleting** (`recording/remove.go`) removes the copy first, then the file on the server, then the
  row. While the copy cannot go, because the target does not answer or refuses, nothing is deleted: the
  answer is 502 `recording_archive_copy_failed`, or `failed` when several are deleted, and the audit
  log has who asked (`recording.delete_failed`). The row keeps when it failed (`delete_failed_at`) and
  why, the list and its filter **Not deleted** (`state=not_deleted`) show it, Admin home counts them,
  and the hourly job tries again until it is gone, also for a recording that is kept for ever. In a
  delete by filters, those that failed come behind the ones no request tried yet.

  A signed-in person with `recording.delete` from a system role can delete the recording and leave the copy: the
  answer then is 502 `recording_archive_copy_stays`, which names the target and where the copy is, and
  `?leave_copy=<place>/<file>`, as `leave_copy` in the answer has it, deletes the recording all the same. The place is the one where the target's copies were last
  found, which is not where the target points once it was moved. An answer that names
  another copy leaves nothing, and an API token gets 403 `recording_leave_copy_token`. The copy stays on the target. The answer (`copy_left`) and the audit entry
  `recording.archive_copy_left`, written in the transaction that deletes the row, are all that still
  names it. A copy on a backup target that was deleted stays there too, as its other files do.
- **Recordings that cannot be archived** while others go through, such as ones whose file is gone from the
  server or that the target refuses, are counted at each run. Admin home says how many, how old the oldest is
  and why it stayed (`recordings_not_archived`), to who may see the backups (`backup.view`).
- **A drive with the recordings that is away.** Nothing is deleted while the folder `recordings` in the media
  folder does not hold the recordings the database names: not for its age and not by a person, whose
  deletion answers 409 `recording_files_away` and is done once the drive is back. The file `.neopbx-files` in
  the folder says that it is there. It is written, looked for and made by hand as for voicemail
  ([voicemail.md](voicemail.md#archive)); Admin home says **The files of call recordings are missing**.
- **Recordings made while the drive is away** (`recording/waiting.go`, #2873) go into `recordings-waiting` in the
  data folder, not below the mount point, where the drive would cover them. They play, are archived and can be
  deleted by hand from there; none goes for its age until the drive is back. Admin home says how many wait
  (`recordings_waiting`). The server looks every minute whether the drive is back and moves them. The file on
  the server's disk goes only after the copy on the drive was read back with the right size and SHA-256. One that
  cannot be moved stays, Admin home says why, and it holds none of the others back. While the drive is away, the
  free space to keep (**Storage**) counts for the disk with the data folder: below it no new call is recorded.
  A backup holds them with the other recordings, and a restore keeps those made since ([backup.md](backup.md)). A
  recording that waits by the word of a restored database and is on the drive already gets its place there.
- **A target without the copies the server expects** (`backup/copies/folder.go`). The server looks at the
  place before it copies or removes anything there. If it is not the one with the copies, that is a
  fault of the target: no copy counts as removed, none is written there, and Admin home names the target
  until the hourly job finds the copies again. Voicemail, faxes and the chat archive do the same.
  - A folder, on the server or on an SFTP server, gets the file `.neopbx-files` with its first copy. When a
    folder that had it lacks it and not every copy the server expects is there, its drive is away, also
    when the server expects no copy in it and when it goes away during a run. Where a first copy was tried
    and none ever arrived, nothing is missing: the target is not away, and the archive's own item on Admin
    home says why the copy failed (#2863).
  - In S3 storage a bucket that is missing, or a prefix with nothing below it while the server expects
    copies, is the same fault. No marker is written there.
  - The copies belong to the place they were made in: the server, account and folder of an SFTP target, the
    address, bucket and prefix of an S3 target, the path of a folder. After a target was pointed at another
    place, its copies have to be there, all of the oldest hundred the server looks for. Admin home says
    where they are and where the target points now. Copies that still had to be removed at the old place
    stay noted and are tried every hour: they go once the target points back or the copies were moved. The
    server does not reach for the old place by itself, as it no longer has its login. For a new
    place, add another backup target and choose it for the archive.
  - When the copies are lost or stay behind for good, create an empty file `.neopbx-files` in the folder
    or below the prefix. From then on a copy that is not there counts as removed. The server writes its own
    text into the file, so it counts once, and the audit entry `backup.target_starts_empty` with the place.
    Whoever may write to the folder can create the file, as they can delete the copies.
  - A recording whose copy is on the target still plays.
  - When the archive cannot run for another reason, such as a target that does not answer, a missing bucket
    or an access key that may not list it, Admin home says **Recordings are not being archived** with the
    reason.
- **Encryption.** With `encrypt` on, new files are encrypted with AES-256-GCM under a key made from
  the server secret, in chunks of 64 KiB, each chunk sealed with the file's header as additional
  data, so a player can jump into the middle (HTTP ranges) and a changed or cut file fails. Older
  files stay as they are. The transcript, its timed segments and the summary use a separate key
  made from the server secret, even if you later switch encryption off. The server protects
  existing text for encrypted files [in the background](speech.md) and finishes before copying
  the database to a new backup. Earlier backups stay as they are.
- **Backups.** `<media>/recordings` is the backup group `recordings`, which an admin may leave out.
  Encrypted recordings need the server secret, which is only in a backup with a passphrase.

## The transcript seam

Which recordings get a transcript, also per queue and per extension, is in
[speech.md](speech.md#per-queue-and-per-extension).

`recording.Service.SetTranscriber` takes the speech part's `Transcriber` ([speech.md](speech.md)).
Once a recording is ready, the service tells it; the speech part reads the audio (each party on its
own channel when the call was recorded in stereo) and stores the text and the state
(`transcript_state`: `none`, `pending`, `done`, `failed`). The recording's sheet shows the
transcript with the speakers and the summary, and offers to transcribe on demand.

## The API and the command line

| Route | Command | Permission |
|---|---|---|
| `GET /api/recording-rules`, `POST`, `GET /{id}`, `PATCH`, `DELETE` | `neopbx recording-rules list/create/get/update/delete` | recording.edit |
| `GET /api/recordings?extension_id=&direction=&state=&number=&call_id=&from=&to=` | `neopbx recordings list` | own, recording.view |
| `GET /api/recordings/{id}` | `neopbx recordings get` | own, recording.view |
| `GET /api/recordings/{id}/audio` (ranges) | `neopbx recordings play -o file.wav` | own, recording.view |
| `GET /api/recordings/{id}/download` | `neopbx recordings download -o file.wav` | own, recording.view |
| `GET /api/recordings/download?ids=` | `neopbx recordings download-many -o calls.zip` | own, recording.view |
| `POST /api/recordings/delete` | `neopbx recordings delete-many` | recording.delete |
| `DELETE /api/recordings/{id}` | `neopbx recordings delete` | recording.delete |
| `GET /api/recordings/settings`, `PATCH` | `neopbx recordings settings`, `update-settings` | server.config; a change from a browser session needs a step-up, an API token does not |
| `GET /api/calls/{id}/recording`, `POST` | `neopbx calls recording`, `calls record --action` | party, call.view, call.control |

**Several at once.** Each recording is held against the rights in its own department and writes its
own audit entry. A delete takes up to 200 ids, or the list's filters with `to`, and says for each what
became of it (`deleted`, `not_found`, `forbidden`, `not_ready`, `failed`, `pending`); while `remaining`
is more than 0, the same request goes on. `to` is the time the person looked: a recording that started
after it, or whose call ended after it, stays. `dry_run` deletes nothing and names every match as
`pending`. **Only a delete by these ids is exact.** The server does not keep when a recording was
finished, so the same filters without `dry_run` also take one that was still being saved at the dry run
and is `ready` or `failed` by now. The console asks with the number of matches and then deletes their
ids, 200 at a time. A download is all or nothing: one recording the person may not open,
or one that is not ready, stops it and is named. The ZIP file is built while it goes out and holds at
most 200 recordings and 2 GiB of audio.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `recording.stereo` | on | a party per channel in calls of two |
| `recording.retention_days` | 90 | days a recording is kept when its rule says nothing; 0 keeps it |
| `recording.message_retention_days` | 30 | the same for messages callers leave in call flows |
| `recording.quota_bytes` | 0 | what recordings may take; 0 is no limit |
| `recording.min_free_bytes` | 500 MB | free disk to keep; below it no new call is recorded |
| `recording.encrypt` | off | encrypt new recordings with the server secret |
| `recording.archive_target_id`, `recording.archive_after_days`, `recording.archive_mode` | none, 0, copy | the archive |
| `recording.toggle_code`, `recording.pause_code` | `*1`, `*2` | the dial codes during a call |

## Tests

```sh
cd neopbx-server
go test ./recording/ ./engine/ ./console/ -run 'Recording|Companion|Snoop'
go test -tags calls -run 'TestRecordingHoldsEachParty|TestPausedSpanOfARecording|TestAnnouncementPlaysBeforeTheRecordingStarts' ./calls/
cd ../web-ui && npx vitest run tests/unit/recordings && npx playwright test e2e/recordings
```

- `engine/companion_test.go`: a companion runs from the answer to the end, gets the legs' DTMF and
  its recordings' events; snoop channels reach their companion and never start a call of their
  own, and the orphan check leaves them alone.
- `recording`: the rules (`TestDecideFollowsTheRules`), stereo and mixed recordings, the notice
  before the recording, the objection key, a paused span that holds silence, a full storage that
  skips the recording and not the call, a protected extension, the controls through the engine's
  loop, encryption with ranges and a wrong secret, retention, the archive with move and play back.
- `console/recordings_routes_test.go`: rules per department, who sees which recording, ranges and
  the audit of play and download, deletion, settings.
- `calls/recording_test.go`, through the real Asterisk: two phones talk with their tones and the
  file holds each party in its own channel; a span paused with `*2` holds neither tone; the notice
  is heard by both phones and is not in the recording.
- The contract suite's group `recordings`, `web-ui/tests/unit/recordings`, `web-ui/e2e/recordings`.

## What is not there yet

- Asking callers of a queue to opt in (3CX's "ask to opt in"); the objection key is the opt-out.
- Archiving a selection of recordings.
- The notice is played into the bridge once both parties are in it, not to each party before it
  joins; the recording still starts only after it.
