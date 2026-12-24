# Prompts and sound packs

Everything the phone system says comes from one catalogue of prompts. The catalogue is text in
English and German; a build step speaks it with a local text-to-speech voice into sound packs,
and the server plays the packs through Asterisk. Admins can replace any prompt with their own
recording. This page is for people who work on NeoPBX.

| Part | Where |
|---|---|
| The catalogue: keys, texts, pronunciation | `neopbx-server/prompts` (`catalogue.json`, `lang/`, `lexicon/`) |
| Numbers, digits, dates, times, durations per language | `neopbx-server/prompts/say` |
| Sound pack archives: write, read, install | `neopbx-server/prompts/pack` |
| The resolver and the engine's player | `neopbx-server/prompts` (`library.go`, `play.go`) |
| Audio formats, loudness, MP3 and WAV, G.711 and G.722 | `neopbx-server/audio` |
| The media folder, prompt sets, uploads | `neopbx-server/console/media` |
| The routes | `neopbx-server/console/routes/prompts` |
| The build tool | `neopbx-server/cmd/soundpack` |
| The published packs | `neopbx-server/prompts/packs.json`, workflow `.github/workflows/soundpacks.yml` |

## The catalogue

`catalogue.json` lists every prompt with its key, its group, one line on when it plays, its
placeholders and the languages it exists in. `lang/en.json` and `lang/de.json` hold the texts. A
key is lower case words with dots, the first word is the group: `voicemail.new_messages`,
`queue.position`, `say.number.21`.

The groups: general, unavailable, error, emergency, hours, ivr, directory, queue, voicemail,
status (with forwarding and the phone's own feature codes), park, conference, meeting, discord (calls into Discord voice channels), recording, flow (call flows), tone and
say. `GET /api/prompts/groups` lists them with their counts.

A text is written for the ear: short sentences, the words a German or British receptionist uses
on the phone, German in the polite form (Sie), as callers are addressed. The texts follow these
rules, which the catalogue's check enforces:

- No figures. A number is a word ("zwei") or a placeholder, because the voice reads figures its
  own way.
- A placeholder is `{name}` and has a type in `catalogue.json`: `number`, `digits`, `phone`,
  `key`, `date`, `time`, `duration`, `prompt` (another prompt, such as a status name) or `media`
  (a recording, such as a person's recorded name). A German number may name the gender of the word
  it counts: `{count:f}` says "eine" before "Nachricht", `{count:m}` "ein".
- A text that depends on a count has the forms `one` and `other`:
  `{"one": "Sie haben {count:f} neue Nachricht.", "other": "Sie haben {count} neue Nachrichten."}`,
  and the prompt names the count in `plural`.
- A prompt can be limited to some languages (`"languages": ["de"]`): "Für Deutsch drücken Sie die
  Taste {key}" is always German.
- A tone (`tone.beep`, `tone.error`, the conference join and leave tones) has no text; it is made
  from its frequencies and plays the same in every language.

The recording notices follow what German law expects (section 201 of the Criminal Code, the
GDPR): the caller hears that the call is recorded, why, and how to object, before the recording
starts. `recording.notice_key` lets them object with a key, `recording.objected` confirms it.
`recording.ask_key` asks a queue's caller to agree with a key instead; without it nothing is
recorded (`notice_optin`, #416).

`emergency.failsafe` and `emergency.no_route` are meant for the failsafe dialplan, which plays
while the server is down. The dialplan does not play them yet (see "What is not there yet").

### Pieces

A text with placeholders is cut at each one, and each piece of words is its own sound:
"Sie haben {count:f} neue Nachricht." becomes the sounds `voicemail.new_messages-one-1` ("Sie
haben") and `voicemail.new_messages-one-2` ("neue Nachricht."). A piece drops the punctuation it
starts with, so "drücken Sie die Taste {key}. Das Gespräch ..." ends with the piece "Das
Gespräch ...". A sound's id is the key, then the plural form, then the piece's number, joined by
hyphens; a text without placeholders and forms is one sound named by its key.

### Numbers, dates and times

Placeholders are spoken from the `say.*` prompts, joined by rules per language in package `say`:

| | English (British, to match the voice) | German |
|---|---|---|
| 21 | twenty-one | einundzwanzig |
| 1 before a word | one | ein, eine (by gender) |
| 2345 | two thousand three hundred and forty-five | zwei tausend dreihundert fünfundvierzig |
| 2 000 000 | two million | zwei Millionen; one is "eine Million" |
| Phone digits | two | zwo, as German telephony says; a key is "zwei" |
| Date | on Monday, the fifth of December | am Montag, dem fünften Dezember |
| Today, yesterday, last week | today, yesterday, on Monday | heute, gestern, am Montag |
| Other year | twenty twenty-five, two thousand and eight | zwei tausend fünfundzwanzig |
| Time | two thirty p.m., two p.m., noon, midnight | vierzehn Uhr dreißig, ein Uhr, null Uhr fünf |
| Duration | one minute and five seconds | eine Minute und fünf Sekunden |

The numbers 0 to 99, the hundreds, the days of the month (as ordinals; German in both the "-te"
and "-ten" form), the weekdays and the months are whole recordings, so "einundzwanzig" is one
sound and not three. Numbers go up to 999 999 999. The tables in `say/say_test.go` show every
rule; a rule that changes must change its table.

### Pronunciation

`lexicon/<language>.json` maps a word to how the voice should read it: "NeoPBX" is "Neo Pe Be Ix"
in German and "Neo P B X" in English. Only whole words are replaced, and only in what the voice
reads; the catalogue and the API keep the real spelling.

### Adding a prompt

1. Add it to `catalogue.json` in its group, with what it is for and its placeholders.
2. Add the text to `lang/en.json` and `lang/de.json`.
3. Run `go test ./prompts/...`. `prompts.Load` runs the check: a prompt without a text in one of
   its languages, a text no prompt asks for, a placeholder that differs between the text and the
   prompt, figures in a text, a missing plural form, or a `say.*` key a speaker uses that the
   catalogue lacks all fail it, and the server does not start with such a catalogue.
4. The pull request starts the Sound packs workflow, which speaks the new text and fails when a
   pack lacks a sound of the catalogue. Listen to the samples it keeps.

## The voices

Both voices come from the Piper voice collection (huggingface.co/rhasspy/piper-voices, MIT),
pinned to revision `0e65c26a78e9a841beb05f417d0240aca74d38cb` and by the SHA-256 of each file in
`cmd/soundpack/sources.json`.

| Language | Voice | Model and its licence | Trained on |
|---|---|---|---|
| German | Thorsten, medium (`de_DE-thorsten-medium`) | MIT; fine-tuned from the rdh base model, itself trained on a CC0 dataset | Thorsten-Voice by Thorsten Müller (github.com/thorstenMueller/Thorsten-Voice), CC0 |
| English | Cori, high (`en_GB-cori-high`) | Public domain, as its author Bryce Beattie states (brycebeattie.com/files/tts); trained from scratch | About 24 hours of LibriVox recordings read by Cori Samuel; LibriVox recordings are public domain |

CC0, public domain and MIT allow redistribution in an AGPL-3.0 project and commercial use by
hosters, without conditions beyond keeping the MIT notice, which every pack's `NOTICE.md` does.
Voices left out, from their model cards: Thorsten high and the lessac voices, which build on
the Blizzard 2013 Lessac data, whose terms do not clearly allow commercial redistribution; Kerstin, Ramona and Eva K,
fine-tuned from voices or trained on data (M-AILABS, Ryan) whose terms we did not confirm;
Amy and Jenny, whose dataset terms point to other sites; MLS and Southern English female, whose
CC BY and CC BY-SA terms would need attribution or share-alike for the audio. Each voice's model
card names its dataset and licence; a new voice needs the same check, and its row here.

The engine is Piper (`piper-tts` 1.8.0 from OHF-Voice/piper1-gpl, GPL-3.0-or-later) with
onnxruntime 1.32.0, installed from `cmd/soundpack/piper/requirements.txt` with every wheel
pinned by checksum. It runs at build time only and is never part of NeoPBX; its output is.

## The build

`cmd/soundpack` runs the steps; the Sound packs workflow runs them in CI:

```sh
cd neopbx-server
python3 -m venv /tmp/piper && /tmp/piper/bin/pip install --require-hashes --only-binary=:all: -r cmd/soundpack/piper/requirements.txt
go run ./cmd/soundpack fetch -dir /tmp/voices                     # voices and music, checked
go run ./cmd/soundpack render -lang de -dir /tmp/voices -out /tmp/raw-de -python /tmp/piper/bin/python
go run ./cmd/soundpack build -lang de -raw /tmp/raw-de -out /tmp/packs
go run ./cmd/soundpack music -dir /tmp/voices -out /tmp/packs
go run ./cmd/soundpack check /tmp/packs/*.tar.gz                  # every sound of the catalogue
go run ./cmd/soundpack samples -out /tmp/samples /tmp/packs/*.tar.gz
```

`render -only REGEX` speaks only some sounds, for trying a text.

- **Speaking.** `piper/render.py` speaks each sound in a new ONNX session seeded with the same
  number and limited to one thread, so a sound depends only on its text, the voice and the
  settings. A pack built twice on the same kind of CPU is the same byte for byte. Another CPU
  (other vector instructions in onnxruntime) can give slightly different samples; the pack's
  version does not change with that, and a published version is never built again.
- **Trimming.** Silence at both ends goes, keeping 25 ms before the first sound and 40 ms after
  the last, with 3 ms fades, so joined pieces follow each other without gaps or clicks.
- **Loudness.** Every sound is set to -20 LUFS integrated loudness, measured as EBU R128 and
  ITU-R BS.1770-4 define it (K-weighting, 400 ms blocks, the -70 LUFS and relative gates), with a
  limiter that keeps every sample at or below -3 dBFS. -20 LUFS is a little louder than broadcast's
  -23, so prompts stand clear of the line noise of a G.711 call; -3 dBFS leaves room for the
  resampling and the codecs. Music on hold is set to -24 LUFS, under the prompts.
- **Formats.** Each sound is written as `.ulaw` and `.alaw` (8 kHz G.711), `.g722` (G.722 of
  16 kHz audio) and `.sln16` (16 kHz signed linear). Asterisk plays the file whose format costs
  least to send: a G.711 or G.722 call gets its own format without transcoding (in the call test
  the received audio follows the file exactly), an Opus or GSM call gets `.sln16` translated. A 48 kHz file
  for Opus would triple the size for nothing: the voices stop at 11 kHz.

### The packs

A pack is one archive per language and voice (`de-thorsten`, `en-cori`) or of music
(`music-default`), named `<name>-<version>.tar.gz`. Its version is the first twelve hex digits of
the SHA-256 of everything that goes into it: the texts after the lexicon, the voice and engine
pins, the settings and the tool's pipeline number (`pipeline` in `cmd/soundpack/main.go`, raised
when the processing changes). `manifest.json` lists every sound with its key, its text, its
duration and the SHA-256 and size of each file; `NOTICE.md` names the voice, the dataset and their
licences. The archive is the same bytes for the same files: sorted entries, a fixed time, no
gzip name.

On main the workflow pushes a pack whose version the registry lacks as an OCI artifact into the
server's package, `ghcr.io/neo-stk/neopbx:sounds-<name>-<version>` (one blob, so the registry
digest is the file's SHA-256), and commits the new digests into `prompts/packs.json`. The image
build (`docker/Dockerfile`, stage `sounds`) fetches every pack the lock names by that digest with
`docker/fetch-sounds.sh` and checks it; an install without Docker can run the same script. Packs
are never in git. A pull request that changes the catalogue builds the packs to check them, and
keeps them with the samples as workflow artifacts; the image of main gets the new version after
the workflow has pinned it. The job that builds runs the branch's code with a token that can only
read; publishing and pinning are a second job that runs on main only, from the first job's
artifact.

### Music on hold

`music-default` holds Frédéric Chopin's Nocturne in E-flat major, Op. 9 No. 2, played by Frank
Levy, from Musopen through Wikimedia Commons
(commons.wikimedia.org/wiki/File:Nocturne_in_E_flat_major,_Op._9_no._2.mp3), dedicated to the
public domain under CC0 1.0. The composition is in the public domain too.

The server links `<media>/moh/default` to the music pack's folder, and Asterisk's default class
plays from there. Without a music pack the server writes a soft chime into the folder instead, so
Asterisk always has a class with a file (#79). Classes of uploaded music, the class per
department and the default class are in [media.md](media.md).

## The media folder

The server keeps what Asterisk plays in its media folder, `NEOPBX_MEDIA_DIR`, by default
`DATA_DIR/media` (`/var/lib/neopbx/media` in the image). Asterisk plays a file by its absolute
path, so both must see the folder under the same path: the Docker install mounts it into the
Asterisk container read-only. The folder has mode 2750 and Asterisk's group; files are 0640, so
Asterisk reads them through its group and the server writes them (#136, docs/install.md).

At every start the server gives every folder and file in the media folder that it owns the
folder's group, folders mode 2750 and files 0640. A pack unpacked by a server before #359 kept a
folder with the server's own group and mode 750, which Asterisk could not list, so callers on
hold heard nothing; the next start puts that right. When it put the music on hold right, Asterisk
loads its music again once the server is connected, unless Asterisk started after it. A folder or
file of the music that Asterisk still cannot read, such as one another user owns, shows on the
home page as **Callers on hold hear no music**, with its path; give it the server as owner (#1885).

```
<media>/sounds/<name>-<version>/   installed packs; the dots of an id are folders:
                                   sounds/say/number/21.ulaw
<media>/custom/<token>/            one uploaded recording: sound.<format> and original.wav or .mp3
<media>/moh/default                the default music on hold class
<media>/moh/class-<id>/            an uploaded class's files ([media.md](media.md))
```

At every start the server installs each archive of `NEOPBX_SOUND_PACKS_DIR` (default
`/usr/share/neopbx/sounds`, where the image keeps them) that is not installed yet, through a
temporary folder that is renamed when complete, removes older versions of the same packs, and
removes recording folders no row names, but for the 30 days after a restore ([backup.md](backup.md)). It logs a pack that lacks sounds of the catalogue. Admin Home names packs the start could not install (`sound_packs_missing`).

## Playing prompts

### The language

The resolver picks one language for everything a request plays, so a sentence never changes
language half way. The order (`prompts.Languages`):

1. the call's language: what the caller chose in a menu, or what the number or trunk says;
2. the extension's language, for what a user hears or what is about a user;
3. the department's language;
4. the server's default language;
5. English.

It takes the first language in which every sound of the request exists, as a recording of the
prompt set or in the language's pack. When German lacks one sound, the whole request plays in the
next language.

### Prompt sets and recordings

A prompt set holds recordings that take the place of the packs' sounds; it belongs to a
department, and in multi-company mode to that company. The migration makes the set "Standard" in the
default department. A recording replaces one sound in one language of one set; reverting removes it and
the pack's sound plays again.

Which set speaks (`prompts.Sets`), first match wins:

1. the one the menu or the queue names (`prompt_set_id`);
2. the extension's, for what its person hears (the voicemail menu, dial codes, a refused call) and for
   its voicemail box's callers;
3. the department's: the menu's, the queue's, the call flow's or the box's, else the call's;
4. the default set "Standard", in multi-company mode none: the sound packs.

The failsafe serves the whole server and speaks with "Standard".

In multi-company mode the resolver plays a set only for the department it belongs to, however it came to
be named, and "Standard" speaks for nobody who did not choose it. That holds from the moment the mode goes
on, also when reading the recordings again fails: Admin Home names such a failure and tries again each time
it opens. Switching the mode on also clears every choice of another department's set, and an extension that
moves to another company leaves its set behind. A record names only a set its editor may see
(`prompt.view` in the set's department), else 400 `prompt_set_invalid`. Deleting a set that is in use gives
the word to the next one in the list; `uses` in the API names what names it, without the names of records in
departments the account does not see.

An upload is WAV (PCM of 8 to 32 bits, float, mu-law or A-law, 8 to 192 kHz, any number of
channels) or MP3, up to 20 MiB and 10 minutes, recognised by its content and not by its name. The
server converts it in Go (package `audio`, with `github.com/hajimehoshi/go-mp3` for MP3): silence
at both ends trimmed, the same loudness as the packs, every format Asterisk plays. An upload above
16 kHz is brought down to 16 kHz first, the highest rate written, and one upload is converted at a
time (the longest holds about 300 MB while it is converted); an upload whose request is cancelled
while it waits for its turn is not converted. The original is kept next to the
converted files and can be downloaded. No outside tool such as ffmpeg or sox is
in the image: nothing to pin and patch, no process to start, and the same code the tests cover.

### Recording in the browser and by phone

The console records with the microphone (`RecordDialog`) and by phone (`PhoneRecordDialog`), for a prompt,
an announcement and a menu's greeting. Both end in the upload route of what is recorded, with its permission
check, conversion and audit entry.

By phone, `POST /api/prompts/phone-recording` (prompt.edit) rings the account's own extension. The person
speaks after the tone, up to 5 minutes, and presses # or hangs up. The server keeps the recording in memory
for 15 minutes, for that account alone, one per account and 20 in all (package `voicemail`, `takes.go`). It
changes no prompt: the page plays it and uploads it when the person saves it. No number or dial code leads
there, so nobody can record a prompt by calling in. **Cancel** in the dialog, or `DELETE` on the same path,
ends the call and drops the recording. A server that stops during a recording by phone leaves its file in
Asterisk's folder: the next one removes it once it is connected, and looks again a minute later and every
hour (`voicemail/leftovers.go`, greetings recorded by phone too).

### Announcements

An announcement is a recording of the admin's own with a name ("Stocktaking"), picked wherever a prompt
is picked: a queue's intro and comfort prompts, the greetings and keys of an IVR menu, the steps of a call
flow, and a holiday of office hours (package `announcements`). Records name it by its key,
`announcement.<id>`, where they name a prompt of the catalogue.

It has a recording per language; the one of the language `""` (`default` in a path) plays for every
language without one of its own. When neither fits, the caller hears one of the recordings there are
rather than nothing. Uploads are converted and kept like those of a prompt set (`custom/<token>`).

An announcement belongs to a department, and its department stays. In multi-company mode a record names
only announcements of its own company (`announcement_invalid`), and calls play no other
(`prompts.Request.Company`), also where a record named one from before the mode was switched on. One that
something plays cannot be deleted (`announcement_in_use`); `uses` in the API names what does, without
the names of records in departments the account does not see.

### In the engine

An application speaks through a `prompts.Player`:

```go
p := prompts.Player{Library: lib, Languages: prompts.Languages(callLang, extLang, depLang, serverLang), Set: set, Location: loc}
id, err := p.Play(c, c.Caller(),
	prompts.Say("queue.position", map[string]prompts.Value{"position": prompts.Number(3)}),
	prompts.Say("queue.wait_minutes", map[string]prompts.Value{"minutes": prompts.Number(5)}))
// then wait for asterisk.PlaybackFinished with that id
```

`Play` resolves the prompts to `sound:/<path>` references and plays them as one playback.
`p.Announce(items...)` is a whole application: it answers, plays and ends the call.
`p.Media(items...)` only resolves. `prompts.Refusals` is the engine's `Announcements`: a refused
call plays `error.call_failed`, `error.number_blocked`, `error.not_in_service` or
`emergency.no_route` as early media before it ends ([calling.md](calling.md), #276).

## The API and the command line

| Route | Command | Permission |
|---|---|---|
| `GET /api/prompts/languages` | `neopbx prompts languages` | prompt.view |
| `GET /api/prompts/packs` | `neopbx prompts packs` | prompt.view |
| `GET /api/prompts/groups` | `neopbx prompts groups` | prompt.view |
| `GET /api/prompts?language=&set_id=&group=&search=&source=` | `neopbx prompts list` | prompt.view |
| `GET /api/prompts/sounds/{sound}/audio?language=&set_id=` | `neopbx prompts listen` (16 kHz WAV) | prompt.view |
| `GET /api/prompts/sets`, `POST`, `GET /{id}`, `PATCH`, `DELETE` | `neopbx prompt-sets ...` | prompt.view, prompt.edit |
| `PUT /api/prompts/sets/{id}/sounds/{sound}?language=` (multipart field `file`) | `neopbx prompts upload` | prompt.edit |
| `DELETE /api/prompts/sets/{id}/sounds/{sound}?language=` | `neopbx prompts revert` | prompt.edit |
| `GET /api/prompts/sets/{id}/sounds/{sound}/original?language=` | `neopbx prompts original` | prompt.view |
| `GET /api/announcements`, `POST`, `GET /{id}`, `PATCH`, `DELETE` | `neopbx announcements ...` | prompt.view, prompt.edit |
| `GET`, `PUT` (multipart field `file`), `DELETE` `/api/announcements/{id}/recordings/{language}` | `neopbx announcements listen`, `upload`, `remove-recording` | prompt.view, prompt.edit |
| `POST`, `GET`, `DELETE /api/prompts/phone-recording` | `neopbx prompts record`, `recording`, `record-cancel` | prompt.edit, the account's own |
| `GET /api/prompts/phone-recording/audio` | `neopbx prompts recording-audio` | prompt.edit, the account's own |

A set prompt.view does not reach answers 404. Every change writes an audit entry:
`prompt_set.created`, `prompt_set.updated`, `prompt_set.deleted`, `prompt.recording_uploaded`,
`prompt.recording_reverted`, `prompt.phone_recording_requested`, `prompt.phone_recording_cancelled`,
`prompt_set.choice_cleared` (another company's set that a menu, queue, extension or department still named, cleared as
the server starts), `announcement.created`, `announcement.updated`, `announcement.deleted`,
`announcement.recording_uploaded`, `announcement.recording_deleted`.

## Tests

- `prompts/say`: the number, digit, key, date, time and duration rules of both languages, by
  table.
- `prompts`: the catalogue is complete, the check finds each kind of mistake, texts are cut into
  pieces, values are spoken, the resolver keeps one language and lets recordings win, and the
  announcement plays and ends a call on the fake Asterisk.
- `prompts/pack`: archives are the same for the same files, broken archives are refused,
  installing and replacing versions.
- `audio`: G.722 against spandsp's reference bytes in both directions, G.711, the resampler,
  loudness against the BS.1770 figures, the limiter, trimming, WAV and MP3 reading.
- `console`: the routes with their permissions and department scope, uploads of every kind,
  listening, reverting, the music on hold link.
- `cmd/soundpack`: pins, the lexicon, the pack version, the coverage check, the lock.
- `calls`, `TestPromptReachesThePhone`: a prompt plays through the engine and the real Asterisk
  to a G.711 phone and a G.722 phone of the phone farm; each hears audio that is no phone tone,
  and its loudness over time follows the file's.
- `calls`, `TestAHolidaysAnnouncementTheMenusPromptSetAndAnMP3Greeting`: announcements, a menu's prompt
  set and an MP3 greeting through the real Asterisk, by their tones.
- `calls`, `TestAMenuSpeaksWithItsDepartmentsPromptSet`: two companies' menus say one prompt, each in its own
  set's voice, by their tones.
- `calls`, `TestAPromptRecordedByPhoneIsWhatThePersonSaid`: a prompt and a greeting recorded by phone hold
  every second the phone sent.
- `e2e/announcements/prompt-sets.spec.ts`: the page, both ways to record, and a department's choice.
- The contract suite's groups `prompts` and `announcements`.

## What is not there yet

- The failsafe dialplan playing `emergency.failsafe`.
- The new console texts are English in the 24 languages besides English and German.
