# Speech

NeoPBX turns voicemail messages and call recordings into text, writes short summaries of them,
lets people search what was said, and can speak texts. All of it goes through one interface with
three roles, and each role has an engine an admin picks in **Settings › Speech**:

| Role | Engines | Default |
|---|---|---|
| Speech to text (transcripts) | off, local (whisper.cpp on this server), OpenAI-compatible service | local |
| Text generation (summaries) | off, OpenAI-compatible service | off |
| Text to speech | off, OpenAI-compatible service | off |

Audio and text never leave the server unless an admin sets a role to the service. The console
says what goes where wherever a role is set to it, and the switch writes an audit entry
(`speech.service_enabled`, `speech.service_disabled`).

## The packages

| Package | What it does |
|---|---|
| `speech` | The interface: `Transcriber`, `Generator`, `Speaker`, the registry of engines, the settings, WAV preparation (mono 16 kHz, one channel per party), word error rate for tests. |
| `speech/whisper` | The local engine: runs `whisper-cli` as a helper process, installs the helper and the models. |
| `speech/openai` | The engine for any service that speaks the OpenAI API, for all three roles. |
| `speech/speechtest` | Speech samples for tests, made from the sound packs' own voices. |
| `transcripts` | The features: the job queue, voicemail and recording transcripts, summaries, search. It fills the seams `voicemail.Transcriber` and `recording.Transcriber`. |
| `console/routes/speech` | The API. |

The registry makes an engine only for a role set to it (`speech.Registry.Engine`). With a role
off, no factory runs, so nothing can be sent. `TestNothingLeavesTheServerWithTheServiceOff`
proves it: with every role off or local, a full run of transcripts, summaries and speech makes no
outbound connection.

## The local engine

The local engine is whisper.cpp's command line program, `whisper-cli`, run as a separate process
for each job. It is not linked into the server, so a crash or a runaway model cannot take calls
down. The server starts it through itself (`neopbx-server` re-executes with a marker) to set the
limits first: a nice level, a CPU time limit from the time budget, a file size limit, and no core
files.

The helper and the models are optional downloads; the server image ships neither.

- **The helper.** `docker/whisper/Dockerfile` builds `whisper-cli` from the whisper.cpp commit
  `docker/whisper/source.env` pins, statically on Alpine, without CPU-specific tuning beyond
  x86-64-v3 (AVX2, FMA, F16C, BMI2; arm64 needs nothing). `docker/whisper/build.sh` packs it with
  whisper.cpp's MIT licence and a notice into `speech-whisper-<tag>-<arch>.tar.gz`. The workflow
  "Speech engine" (`.github/workflows/speech-engine.yml`) builds amd64 and arm64, tests each build
  on real speech, and on main publishes new builds into the server's package
  (`ghcr.io/neo-stk/neopbx:speech-whisper-<tag>-<arch>`) and pins their SHA-256 in
  `neopbx-server/speech/whisper/engines.json`. The server installs only a pinned build.
- **The models.** OpenAI's Whisper weights (MIT licence) in whisper.cpp's ggml format, from
  whisper.cpp's model repository at a fixed revision, each pinned by size and SHA-256
  (`speech/models.go`). Only multilingual models are offered; the larger two are quantised.

| Model | Download | Memory while it runs | CPU time |
|---|---|---|---|
| tiny | 78 MB | about 400 MB | fast, least accurate |
| base (default) | 148 MB | about 500 MB | fast |
| small | 488 MB | about 1 GB | about as long as the audio, more on a small server |
| medium-q5_0 | 539 MB | about 1.5 GB | several times the audio |
| large-v3-turbo-q5_0 | 574 MB | about 1.7 GB | many times the audio without a GPU |

The settings page shows what the server measured over its last jobs. As a reference, the tiny
model took about 2 seconds for 16 seconds of speech on a GitHub amd64 runner and about 5 seconds
on an arm64 runner.

Installing: `POST /api/speech/models/{name}/install` (or `neopbx speech install <name>`, or the
button on the settings page) downloads the helper if it is missing and then the model, checks each
against its pin and swaps it in whole. The status route shows the progress. A server without
internet access can be given the files by hand: put the archive's four files into
`<data>/speech/engine/` and the model file into `<data>/speech/models/`. `DELETE
/api/speech/models/{name}` removes a model.

### Settings that keep calls first

| Setting | Default | What it does |
|---|---|---|
| `local.threads` | 0 (half the cores, 1 to 8) | Threads per job. |
| `local.nice` | 10 | The job's nice level, 0 to 19. |
| `local.max_jobs` | 1 | Jobs at a time, 1 to 4. |
| `local.time_budget_seconds` | 600 | A job that runs longer is stopped and fails with `time_budget`. |
| `local.max_audio_seconds` | 3600 | Longer audio is not transcribed (`too_long`). |

The queue holds at most 500 jobs and runs voicemail before recordings, so a caller's message is
not stuck behind a long recording. What was asked for stays pending in the database until it is made
(`transcripts/pickup.go`): after a start, and every ten minutes, the server queues the pending jobs that
are in no queue, such as those that waited when it stopped. They fill half of the queue at most, so a
new message still finds room, and the next ones follow as it gets shorter. When the database does not
answer, it tries again within a minute.

### Language

`language` is empty by default: each voicemail box's prompt language, and the server's language
for recordings. `auto` lets the engine detect it, which takes longer. A two-letter code fixes it.
The transcript keeps the language the engine heard.

### Word times

The local engine asks whisper.cpp for token times and keeps a time for every word
(`segments[].words`). They cost nothing extra and the console uses the segment times.

## The OpenAI-compatible service

Any service that offers `/audio/transcriptions`, `/chat/completions` and `/audio/speech` the way
OpenAI does: OpenAI itself, another cloud, or a model server in the admin's own network (for
example a local text model for summaries; NeoPBX ships none).

| Setting | Default | What it does |
|---|---|---|
| `service.base_url` | empty | The API's base address, `https://...`; `http` only with private addresses allowed. |
| `api_key` | empty | Write-only. Sealed with the server secret; answers say only `api_key_set`. Changing the address needs the key again, so a stored key never goes to a new host. |
| `service.speech_to_text_model`, `text_model`, `text_to_speech_model`, `voice` | empty | The service's names. |
| `service.allow_private` | false | Lets the address be a private, loopback or VPN address, for a server of one's own. Link-local addresses and cloud metadata services stay closed. |
| `service.timeout_seconds` | 120 | Per request, 5 to 1800. |
| `service.max_upload_bytes` | 25 MiB | Larger audio is not sent (`too_large`). |
| `service.retries` | 2 | Retries after a passing failure (connection, 429, 5xx), with backoff. |

Every connection goes through the server's SSRF guard (`console/ssrfguard`), which checks the
address after DNS resolution and on every redirect. Answers have size limits too.
`POST /api/speech/check` asks the service for its models, to check the address and the key.

## Features

### Voicemail transcripts

With `transcribe_voicemail` on and an engine ready, a new message is queued at once. The mail
about it waits for the transcript and then carries it under "What the caller said". If the
transcript fails, or the engine is gone, the mail goes without it. The console shows the
transcript and the summary in the message's sheet.

#### Per extension and mailbox

A voicemail box has a setting of its own (`transcripts`): `server` follows `transcribe_voicemail`
and is the default, `on` and `off` override it. An extension's is also on the extension
(`voicemail_transcripts`, **Voicemail transcripts** in its sheet, next to the one for recordings,
and in the change of several extensions). A shared mailbox, such as one a queue or a department
sends its callers to, follows its own. The server decides in this order:

1. A message of an emergency call, of a call that may be the emergency service calling back
   ([engine.md](engine.md)), or of a help line never gets a transcript, also not on demand (409
   `speech_call_protected`). Which calls may be a call back is known only while they run, so the
   message keeps it (`no_transcript`), and so does a copy of it in another mailbox. For an hour after
   an emergency call that holds for every caller from outside to that department.
2. `off` on the mailbox the message is in: no transcript, also not on demand (409
   `speech_mailbox_off`).
3. `on` there: a transcript, also while the server's setting is off.
4. Otherwise the server's setting. While that is off, a transcript can still be asked for.

The rule is read again when a queued job starts and before its result is kept. A message that waited
then goes out by mail without the text, and a transcript from before stays.

Who may change it:

- The person of a mailbox, without a further right, only turns it off (403
  `voicemail_transcripts_own_denied`). Following the server again could turn transcripts on, so that
  is for an admin too.
- `off` and `server` need `voicemail.edit` for the mailbox, or `extension.edit` on the extension.
- `on` needs that and `server.config`, with a step-up from a browser (403
  `voicemail_transcripts_on_denied`).

The change is in the audit entry `voicemail.box_updated` or `extension.updated`, with the value
before it. In multi-company mode an extension that moves to another company leaves its mailbox behind,
and its new one follows the server. The settings answer `voicemail_transcripts_differ` when any
mailbox overrides the server.

### Recording transcripts

With `transcribe_recordings` on (off by default), each ready recording is queued. A stereo
recording is split into its channels and each is transcribed on its own; the segments are merged
by time and keep their channel, and the console names the speaker of each channel from the
recording's parties. A mixed recording has channel 0.

Anyone who may listen to a message or a recording may ask for a transcript of it on demand
(`POST /api/speech/voicemail/{id}/transcribe`, `/api/speech/recordings/{id}/transcribe`).

### Per queue and per extension

A queue and an extension have a setting of their own for the transcripts of their recordings
(`recording_transcripts`, **Recording transcripts** in their sheets): `server` follows
`transcribe_recordings` and is the default, `on` and `off` override it. For each recording the
server decides in this order (`transcripts/allowed.go`):

1. A recording of an emergency call, of a call that may be the emergency service calling back
   ([engine.md](engine.md)) or of a call to a help line gets no transcript, whatever is set and whoever
   asks (409 `speech_call_protected`). A call back cannot be told from other calls, so for an hour after
   an emergency call this holds for every caller from outside to that department, for the recording of
   a conference room one of them was in, and for a message they leave in a call flow.
2. A call on which someone objected to being recorded gets none either, not even of a part recorded
   before (409 `speech_call_objected`).
3. A recording found again without its call (reason `recovered`) gets none, as nobody can say which of
   these rules hold for it (409 `speech_call_unknown`). One whose call is known follows them.
4. One `off` of any queue or extension of the call, before, during or after the recording: no
   transcript, also not on demand (409 `speech_transcripts_off`). The extensions of a call are its
   caller, everyone who was called or talked, a supervisor who barged in, and whoever a colleague
   picked it up from or who forwarded it. A phone that only rang along in a group or a queue is not
   one. A party an attended transfer brought in brings the queues of the call they came from. For the
   recording of a conference room the calls of everyone who was in it count.
5. One `on` among the queues the call went through before the recording started and the extensions
   that talk in it: the recording gets a transcript, also while the server's setting is off.
6. Otherwise the server's setting decides. While that is off, a transcript can still be asked for.

A message a caller leaves at a call flow's `record` step ([call-flows.md](call-flows.md)) is a recording and
follows the same order.

This only chooses among the recordings that exist: the recording rules, a caller's objection and a
protected extension decide first whether there is one. The queues before it are kept with the
recording (`recordings.queue_ids`), and so is that the call was an emergency call, a possible call back or a
help line call by the end of the recording (`no_transcript`). A recording found again after a crash
reads this from the call log, where an emergency call of any department within the hour counts. A transcript is made once the call is over, since a later
transfer may still bring in someone who has it off: until then the job waits. The rule is read again
when a queued job starts and before its result is kept, so switching off also stops the transcripts
that wait, also after a restart (`transcript_auto` tells those the server queued by itself from those
asked for). Transcripts made before stay as long as their recordings.

Turning it on needs the right to edit the queue or the extension and also `server.config`, with a
step-up from a browser, as the server's own switch does; without it the answer is 403
`recording_transcripts_on_denied`. Turning it off or back to `server` needs only the right to edit.
The change is part of the audit entry `queue.updated` or `extension.updated`, with the value before
it. In multi-company mode a queue or an extension that moves to another company goes from `on` back
to `server`; `off` stays.
The settings answer `recording_transcripts_differ` when any queue or extension overrides the server.

### Summaries

Summaries are off by default. `text_generation` names the engine, `summarize_voicemail` and
`summarize_recordings` switch them on, and `summary_department_ids` lists the departments that
get them (a message's department is its box's, a recording's is its own). `summary_prompt`
replaces the built-in instructions, up to 8000 characters; empty takes the built-in ones. A
summary is kept up to 8000 characters.

Each account can request five transcripts or summaries by hand in five minutes. Its sessions
and API tokens share that limit across voicemail and recordings. Further requests return
429 `speech_rate_limited` with the seconds to wait in `Retry-After`. Only a request that queues
a new job counts: one the server refuses (no engine ready, the queue full, no transcript to
summarise) or that finds the same job already waiting or running costs nothing. Reading results
and automatic jobs do not count.

### Sentiment score

With `score_sentiment` on (off by default), text generation scores each recorded call after its
transcript is made: a whole number from 1 (very negative) to 5 (very positive), for the call as a
whole and not for a person. It uses the same engine and the same departments as the summaries
(`summary_department_ids`), so the transcript goes nowhere else, but it does go to that engine also
when `summarize_recordings` is off. The settings page says so where text generation is set to the
service. An answer that is not one digit from 1 to 5 is no score (`no_score`).

- `GET /api/speech/recordings/{id}` answers `sentiment_score`, `null` without one, and
  `sentiment_state`. Whoever may read the transcript sees the score next to it, nobody else.
- A call without a transcript has no score, so an emergency call, a possible call back of the
  emergency service and a call to a help line never have one. A transcript made again drops the score and gets a new one. Voicemail is not scored,
  and neither is a message a caller left in a call flow.
- The report `queue_sentiment` ([reports.md](reports.md)) shows the average per queue and day, from
  5 scored calls a day on that at least two agents took, and only once the day is over. Its days are the
  server's whatever `time_zone` is asked for, and a call counts on the day it began, so two answers never
  differ by a single call. No list or report shows scores per agent.
- A webhook and a lookup provider can get it with a call, off by default
  ([webhooks.md](webhooks.md#the-mood-score), [lookup.md](lookup.md#the-mood-score)). Of several
  recordings of a call that is the score of the longest one.
- The score is a column of `speech_results` and goes with its recording. It is a plain number, also
  for an encrypted recording, because the report adds it up in the database.

### Search

`GET /api/speech/search?q=&source=&limit=&offset=` searches the transcripts a person may listen
to: the voicemail boxes and recordings of their own extension, the shared boxes they are a member
of, and the departments their `voicemail.view` and `recording.view` grants reach. In multi-company
mode a department is a company, so a search never crosses companies. Each hit has a snippet around
the first match. The console page is **Transcripts** (`/supervisor/calls/transcripts` and `/phone/transcripts`).

When a search includes recordings, the server opens the transcript, timed segments and summary
of every encrypted recording with text that the person may hear. It skips unreadable recordings
and logs how many it skipped. A smaller page limits the results sent back, not the number
of recordings checked to count the matches. Searches share the account's
read limit (`NEOPBX_RATE_LIMIT_READ`, 600 reads per minute by default).

### Text to speech

The prompts of the phone system are spoken from the sound packs ([prompts.md](prompts.md)); they
need no engine. The text-to-speech role is for texts made while a call runs. Today only the
service fills it; `POST /api/speech/speak` speaks a text as a WAV file for the settings page's
"Listen".

### Call flows

`transcripts.FlowSpeech` is the call flow designer's speech engine (`callflows.Speech`,
[call-flows.md](call-flows.md)):

- Text items of play, menu, input and speech input are spoken by the text-to-speech engine,
  turned into 8 kHz WAV and kept in `<media>/speech-cache/`, named by a hash of the engine, the
  model, the voice, the language and the text, so a text is spoken once. Files not used for 30
  days are removed. Texts are cut at 1000 characters. With text to speech off a text item is left
  out.
- Speech input records the caller, and the speech-to-text engine turns the recording (at most two
  minutes, read only from Asterisk's recording folder) into free text in the flow's variable;
  conditions match it. Without a ready engine the component takes `error` before it listens.
- The designer's catalogue and check say whether each engine is ready.

## Privacy, rights and retention

- Transcripts and summaries live next to the message or recording they were made of
  (`speech_results`, deleted with its row), so they follow its rights, its retention and its
  deletion. A deleted message or recording takes its transcript with it.
- For an encrypted recording, the server encrypts the transcript, timed segments and summary
  with a key separate from the audio key. Both come from the server secret. Without the original
  server secret, the server cannot read their text or include it in search results. Text for
  voicemail and unencrypted recordings stays in plain text.
- On the first start after an update or a restore from an older backup, the server protects
  existing text for encrypted recordings in the background. It reads and rewrites up to 250
  recordings per transaction. Large collections take longer and add database and disk work.
  You can read and search transcripts during the conversion. If the server stops, it resumes
  from the last committed batch. A new backup finishes the conversion before copying the database,
  and shows how far it got: the backup's step says "Converting recording transcripts: 250 of 1,000"
  in the console (`speech` with `done` and `total` in `GET /api/backups/status`), and the local
  commands `neopbx-server backup` and `restore` print a line at the start, at most every 10 seconds,
  and at the end.
- Stop every server of an older release before the new one starts. The conversion runs once: a
  finished pass does not look again for plain text an older server writes afterwards. A server on
  the same data folder cannot start while another holds it, and says so; a server of the old
  release on another machine against the same PostgreSQL database must be stopped by hand.
- When the same recordings change during five tries in a row (something else keeps writing them),
  the conversion stops with the last committed checkpoint intact and tries again a minute later;
  the server's log names the cause. A backup that waits for it fails with
  `backup_speech_stalled` and copies nothing; one whose conversion fails or is stopped fails with
  `backup_speech_failed`. Both say why and to try again, and the next try goes on from the
  checkpoint.
- The conversion leaves unreadable protected fields unchanged and logs how many recordings it affected.
  A legacy transcript starting with the literal encryption marker is also unreadable. You can transcribe the audio again.
  A summary request for an unreadable result leaves the previous summary and the queue alone.
- Reading a transcript checks the same rights as playing the audio, and writes
  `speech.transcript_read`, as playing a recording does: once per person, session or token, address and transcript in
  10 minutes, so the console reading a result again while a summary is made adds no entries.
- Nothing is sent anywhere by default: transcription is local, the other roles are off.

## The API and the command line

| Route | Command | Permission |
|---|---|---|
| `GET /api/speech/settings` | `neopbx speech settings` | `server.config` |
| `PATCH /api/speech/settings` | `neopbx speech set` | `server.config`, step-up from a browser |
| `GET /api/speech/status` | `neopbx speech status` | `server.config` |
| `GET /api/speech/models` | `neopbx speech models` | `server.config` |
| `POST /api/speech/models/{name}/install` | `neopbx speech install` | `server.config`, step-up from a browser |
| `DELETE /api/speech/models/{name}` | `neopbx speech remove-model` | `server.config`, step-up from a browser |
| `POST /api/speech/check` | `neopbx speech check` | `server.config` |
| `POST /api/speech/speak` | `neopbx speech speak` | `server.config` |
| `GET /api/speech/search` | `neopbx speech search` | signed in; results by the rules above |
| `GET /api/speech/voicemail/{id}` | `neopbx speech voicemail` | who may hear the message |
| `POST /api/speech/voicemail/{id}/transcribe` | `neopbx speech transcribe-voicemail` | who may hear the message |
| `POST /api/speech/voicemail/{id}/summarize` | `neopbx speech summarize-voicemail` | who may hear it, in a department with summaries |
| `GET /api/speech/recordings/{id}` | `neopbx speech recording` | who may hear the recording |
| `POST /api/speech/recordings/{id}/transcribe` | `neopbx speech transcribe-recording` | who may hear the recording |
| `POST /api/speech/recordings/{id}/summarize` | `neopbx speech summarize-recording` | who may hear it, in a department with summaries |

Audit actions: `speech.settings_updated`, `speech.service_enabled`, `speech.service_disabled`,
`speech.model_installed`, `speech.model_removed`, `speech.transcript_requested`,
`speech.summary_requested`, `speech.transcript_read`.

## Tests

- `speech/speech_test.go`: the registry makes only the chosen engine, settings checks, channel
  splitting and merging, word error rate.
- `speech/openai/openai_test.go`: the service engine against a fake endpoint: segments and words,
  retries of passing failures only, size limits, private addresses only with the admin's allow,
  the three roles.
- `speech/whisper/whisper_test.go`: the helper's output, its limits and time budget with a fake
  helper, installs against their pins.
- `speech/whisper/real_test.go`: the real helper on speech the sound packs' voices say, in English
  and German, with a word error rate bound, language and word times, and a stereo recording whose
  channels stay apart. It runs in the workflow "Speech engine" with the tiny model; locally:

  ```sh
  docker/whisper/build.sh /tmp/speech-engine
  docker/fetch-sounds.sh neopbx-server/prompts/packs.json /tmp/packs
  cd neopbx-server
  NEOPBX_TEST_SPEECH_ARCHIVE=$(ls /tmp/speech-engine/*.tar.gz) NEOPBX_TEST_SOUND_PACKS=/tmp/packs \
    go test -count=1 -run TestLocalEngine ./speech/whisper/
  ```

- `transcripts/transcripts_test.go`: the queue (one job at a time, voicemail first, restart),
  stereo recordings, summaries per department, the sealed key, deletion with the source, search
  scoping, and no connection with the service off.
- `transcripts/allowed_test.go`: which recordings get a transcript, a switch that goes off while a
  recording waits, and the sentiment score. `console/recording_transcripts_routes_test.go`: who may
  switch it, the audit entry and the move to another company. `reports/sentiment_test.go`: the report.
- `transcripts/flowspeech_test.go` and `callflows`' `TestSpeechInputThatCannotListenTakesTheErrorPortAtOnce`:
  call flows speak through the settings' engine, cache the result, and listen only with a ready engine.
- `voicemail/transcript_test.go`: the mail waits for the transcript, and goes without it when it
  fails.
- `console/speech_routes_test.go`: the routes through the real handler: settings, step-up and
  audit, the key never shown, transcripts following the rights of their recording and box.
- The contract suite's group `speech`; `web-ui/tests/unit/speech`.

## What is not there yet

- A local text generation engine and a local text-to-speech engine at run time (#603). Summaries
  and speech need the service for now; a local model server works through it with private
  addresses allowed.
- A small grammar for speech input: it gives free text, which the flow's conditions match.
- Realtime voice agents (receptionist, personal assistant, customer service agent), knowledge
  sources, spam screening and the other rows of 3CX's AI agents (#600). They need a media worker
  on ARI External Media.
- Switching voicemail transcripts per extension (#2843), and sending a call's score to a CRM or a
  webhook (#2844).
- The web caller has no voicemail view yet, so it shows no transcripts (#604).
