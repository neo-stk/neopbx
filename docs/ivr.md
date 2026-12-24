# The digital receptionist (IVR menus)

An IVR menu greets callers and sends them on by the key they press. It has a number of the number
space, so extensions dial it and DIDs, inbound rules, trunks and other menus send calls to it as the
destination kind `ivr_menu`.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/ivr` | The model, the store, the recordings of greetings, the speaker and the engine application |
| `neopbx-server/console/routes/ivrmenus` | The API |
| `web-ui/src/routes/(console)/admin/incoming-calls/menus` | The console page |

## A menu

| Member | What it holds |
|---|---|
| `number`, `name`, `department_id` | The number is reserved in the number space (`calling.Reserve`, kind `ivr_menu`) |
| `language` | The language for callers no rule and no key gave one; empty takes the department's |
| `prompt_set_id` | The prompt set whose recordings the menu speaks with; empty takes its department's ([prompts.md](prompts.md)) |
| `greetings` | One per language (`""` for every other language): `prompt`, and `has_recording` once a recording was uploaded |
| `options` | One per key `1`-`9`, `0`, `*`, `#`: `action`, `destination`, `language`, `prompt` |
| `language_rules` | `caller_pattern` and `language`: callers whose number matches hear that language; the pattern reads in any form a block takes (`0043*` and `+43*` are the same) |
| `direct_dial` | Callers may dial an extension during the menu |
| `timeout_seconds`, `repeats`, `max_invalid` | How long the menu waits for a key (1 to 60), how often it plays again without one (0 to 5), how many wrong keys it takes (1 to 10) |
| `timeout_destination`, `invalid_destination` | Where the call goes after the last repeat or the last wrong key; null says goodbye and hangs up |
| `schedule_id` and the destinations of office hours | As for DIDs ([office-hours.md](office-hours.md)) |

The actions of a key: `destination` (send the call on), `repeat` (play the menu again),
`end_call` (say goodbye and hang up), `back` (to the menu the caller came from), `language` (set
the caller's language and play the menu again in it, or send the call to the option's destination)
and `dial_by_name` ([below](#dial-by-name)).

A greeting's or a key's `prompt` is a prompt of the catalogue or an announcement of the admin's own
(`announcement.<id>`, [prompts.md](prompts.md#announcements)).

## What a call does

1. The menu counts itself on the call (`ivr.visits`). The 21st menu of one call ends it with the
   result `loop_limit`, so callers who press nothing never go round for ever. The store also
   refuses a menu from which a silent caller comes back to it through timeout destinations and the
   destinations of office hours (`ivr_loop`).
2. Office hours: outside them the call goes to the destination of the state without a greeting. On a
   holiday of the schedule's own that names a prompt or an announcement
   ([office-hours.md](office-hours.md)), the menu answers, plays it to its end and then sends the call
   there; without a destination for holidays the menu follows. Colleagues and a call that may be the
   emergency service calling back do not hear it: their call goes on at once.
3. The menu answers the call and chooses the languages: the call's (`engine.ValueLanguage`, set by
   a key or a rule of an earlier menu), a rule of this menu by the caller's number, the menu's, the
   department's, English.
4. It plays the greeting of the first language that has one: the recording when there is one,
   otherwise the greeting's prompt, then the prompt of each key with its key ("For sales, press
   1."), then `ivr.dial_extension` when callers may dial an extension.
5. A key stops the greeting. A key of an option is carried out at once, unless direct dialling is on
   and an extension number starts with the digits so far: then the menu waits three seconds for the
   next digit (`#` ends the number). A whole extension number sends the call to the extension. A
   caller who came over a bridge dials only the extensions the bridge reaches
   ([bridges.md](bridges.md)).
6. No key within `timeout_seconds` after the greeting: it plays again, `repeats` times, then the
   timeout destination takes the call, or `general.no_choice` plays and the call ends.
7. A wrong key: `general.invalid_choice`, then the menu again, until `max_invalid` wrong keys; then
   the invalid destination, or `general.too_many_attempts` and the end of the call.

Keys arrive as `ChannelDtmfReceived`, from RFC 4733 events or from tones in the audio on a trunk
whose provider template says `inband`. While the extension rings, the caller hears the ringing
tone Asterisk plays into the answered call; it stops when the call is connected
(`RingExtension.Leave`).

Each menu a call goes through is a journal segment: kind `ivr`, target `ivr_menu` and its id, the
result (`key`, `direct_dial`, `dial_by_name`, `timeout`, `invalid`, `language`, `back`, `end_call`,
`loop_limit`) and the keys in `detail`, separated by commas ("7,1" for a wrong 7, then 1).

### Dial by name

A key with the action `dial_by_name` lets the caller find a person (`ivr/byname.go`):

1. `directory.instructions` asks for the name. The caller presses the key each letter is on (ABC on 2),
   for a first or a last name. An umlaut counts as its letter and as two (`Müller` by MULLER and
   MUELLER), and a name of several words from any of them on. A name in a script the keypad has no
   letters for cannot be spelled.
2. From three keys on the menu looks. One person who fits is called at once. Nobody:
   `directory.no_match`, and the caller spells again, until `max_invalid` tries.
3. Several who fit are read out once the caller presses `#` or nothing for three seconds: the name they
   recorded for their voicemail, or "Extension 201." without one. 1 calls the person, 2 goes to the
   next. `*` leads back to the menu at any time.

Who can be found: the extensions direct dialling reaches (in multi-company mode the menu's company, over
a bridge what the bridge reaches), without the ones an admin hid in the phonebook. When who is hidden
cannot be read, nobody is found. The call goes to the extension by its id; what the caller spells is
never dialled as a number, so it reaches no emergency number and no outside number.

A caller looks for ten names in one call (`MaxNameSearches`), over every menu of it; the next one ends
like too many wrong keys. An outside caller looks for 30 names in 24 hours over every call and menu
(`dial_by_name_per_day`, [transfers.md](transfers.md#settings); 0 is no limit), counted by their number;
callers who hide it count as one caller per line. The names after that end the same way. The counts are in
memory: a restarted server counts anew. A menu with such a key tells whoever calls it that a name exists, and the
recorded name or the number of everyone who fits: hide people in the phonebook who should not be found.

### Across a restart

A caller in a menu stays in it when the server restarts or updates (#2016). The new engine gives the
call back to the same menu with how often nothing came, the wrong keys and the language. A caller
who heard the greeting, or heard that their key was wrong, hears the greeting again from its start;
one who waited for a key waits on, with the menu's timeout starting again. A holiday's announcement
starts again, and a caller who dials by name is asked for the name again. A caller who hears the
goodbye or that the tries are used up is ended as before. When the menus cannot be read from the
database at the start, the engine keeps the callers and tries again every two seconds, for up to 30
seconds.

## Prompts and recordings

The application speaks through `ivr.Speaker`. The server's speaker is `ivr.PromptSpeaker` on the
prompt library of the sound packs and prompt sets ([prompts](../neopbx-server/prompts)); a prompt no
language has is left out, so the menu still takes keys. Tests use `ivr.ToneSpeaker`, which plays
each prompt as a sound file of one tone, so a call test hears by frequency which prompt played.

An uploaded recording is a WAV or MP3 file, up to 50 MB and 10 minutes. The server reads it as it reads
the recordings of prompts (`media.Convert`: silence at the ends cut, the loudness of the sound packs),
writes it as 16-bit mono at 8 kHz (`ivr.Convert`) and keeps it as
`<NEOPBX_MEDIA_DIR>/menu-greetings/ivr-<menu>-<language or default>.wav`, which the server writes and Asterisk
reads at the same path. Every backup holds them (#2948). Earlier versions kept them in the folder `greetings` of
Asterisk's spool; the server moves those at its start. While the drive with the folder is away, an upload is refused
([media.md](media.md)). Other formats, and a file of silence,
are refused (`audio_invalid`).

## Turning a menu into a call flow

When a menu needs more than keys and destinations, **Turn into a call flow** on its page makes a
call flow that does the same on a new number and can move the menu's numbers to it
([call-flows.md](call-flows.md#from-a-voice-menu)). The menu stays.

## Deleting a menu

The number is freed and the recordings go. What sent calls to the menu lets go through
`calling.ReleaseDestination`: DIDs and trunks lose the destination, inbound rules to it are deleted,
the menu destinations of other menus are emptied, and keys of other menus that went to it are taken
out (`calling.RegisterDestinationRelease`).

## The API

| Route | Permission |
|---|---|
| `GET /api/ivr-menus`, `GET /api/ivr-menus/{id}` | ivr.view |
| `POST /api/ivr-menus`, `PATCH /api/ivr-menus/{id}`, `DELETE /api/ivr-menus/{id}` | ivr.edit |
| `GET /api/ivr-menus/{id}/greetings/{language}/recording` | ivr.view |
| `PUT`, `DELETE` `/api/ivr-menus/{id}/greetings/{language}/recording` | ivr.edit |

`{language}` is a language code or `default`. The upload is multipart/form-data with the field
`file`. The audit actions are `ivr_menu.created`, `ivr_menu.updated`, `ivr_menu.deleted`,
`ivr_menu.greeting_uploaded` and `ivr_menu.greeting_removed`. The command line has the group
`ivr-menus` (`neopbx ivr-menus upload-greeting 2 de --file begruessung.wav`).

## The console

Menus (`/admin/incoming-calls/menus`, under **Admin › Incoming calls**) lists the menus. A menu's page has the key table (key,
action, destination or language, what the menu says), the greetings per language with upload,
listen and remove, the behaviour, the languages by the caller's number and the office hours, saved
together.

## Tests

```sh
cd neopbx-server
go test ./ivr/
go test ./console/ -run IVRMenuRoutes
go test -tags calls -run 'TestIVR' ./calls/
cd ../web-ui && npx vitest run tests/unit/ivr && npx playwright test ivr --project chromium
```

The engine tests (`ivr/app_test.go`) play keys, direct dialling, timeouts, wrong keys, nested menus
and back, the loop limit, languages by number and by key, recordings and office hours on the fake
Asterisk. The call tests (`calls/ivr_test.go`) call a menu through the real Asterisk from the
carrier simulator's phone and press a key as RFC 4733 and as a tone on a trunk with in-band DTMF,
dial an extension from a phone, and send a caller past the menu while the office hours are closed,
with the audio checked by frequency both ways.
