# The parity ledger

NeoPBX aims to do everything 3CX does. The ledger tracks that, one row per 3CX feature:

- `features.json` in this folder is the data. Edit this file.
- [`../PARITY.md`](../PARITY.md) is generated from it. Don't edit it by hand.

The rows follow an inventory of 3CX V20 Update 10 with 507 features in 19 sections, plus 11 that
don't apply to a self-hosted open-source product (section `NA`). The ledger keeps only the ID, a
short name, the status, the build phase and the tests.

## A row

```json
{"id": "EXT-07", "section": "EXT", "feature": "Custom status message", "status": "done", "phase": 1, "tests": ["go:TestStatusMessage", "e2e:sets a status message"]}
```

| Field | What it holds |
|---|---|
| `id` | The section's code, a hyphen and two digits. Never renumber a row. |
| `section` | The code at the start of the ID. |
| `feature` | A short name, one line. |
| `status` | `planned`, `done`, `deferred by owner` or `not applicable`. |
| `phase` | The build phase that delivers the row, from the `phases` list (0 to 15). `null` for deferred and not applicable rows. |
| `tests` | The tests that prove the row works, as described below. |
| `note` | Optional, one line. Required for deferred and not applicable rows: why, and what generic part is built instead. |

The `sections` list gives each section's number of rows, so a row that goes missing is found.

## Mark a row done

A row is done when the feature meets the definition of done in the build plan: API with OpenAPI,
command line, console, tests, strings in every language, docs page, permissions and audit log.
Then, in the pull request that finishes it:

1. Set `status` to `done` and name the tests in `tests`. Name every kind that covers the row: the
   Go tests for the engine and API, the web tests for console logic, the Playwright tests for the
   console and the web caller.
2. Run the command below in `neopbx-server/`. It puts `features.json` into its canonical order and
   layout and writes `PARITY.md`.
3. Commit both files.

```sh
go run ./cmd/repotool parity --write   # format the data and generate PARITY.md
go run ./cmd/repotool parity --check   # what CI runs
```

A row can name tests before it is done, for example while a feature is half built. Those tests must
exist too.

## How a test is named

Each entry in `tests` is a kind, a colon and a name. The check looks the name up in the repository
and fails when it finds nothing.

| Kind | Written as | Found where |
|---|---|---|
| Go | `go:TestTrunkFailover` | A function `func TestTrunkFailover(t *testing.T)` in a `_test.go` file. |
| Web (vitest) | `web:shows the queue's agents` | The title of an `it(...)` or `test(...)` call in a `*.test.ts` or `*.test.js` file outside any `e2e` folder. |
| Playwright | `e2e:parks a call from the web caller` | The title of a `test(...)` call in a `*.spec.ts` or `*.spec.js` file inside a folder named `e2e`. |
| Flutter | `flutter:the preset server: the file's, else --server=, and which of them` | The title of a `test(...)` or `testWidgets(...)` call in a `*_test.dart` file, for the phone and desktop apps in `apps/`. |

Rules for the lookup:

- A title is the test's own title, without the titles of the `describe` or `group` blocks around
  it, exactly as written in the source.
- The title must be one string literal: `'...'`, `"..."` or a template literal without `${}`.
  Titles built from variables or with `+` are not found. In Dart, literals standing next to each
  other are joined, and a title with `$` interpolation is not found.
- Skipped tests (`.skip`, `.todo`, `.fixme`, and `skip:` in Dart) don't count. `.only`, `.concurrent` and `.sequential` do.
- Tests in comments or inside strings don't count. A Go test counts only as a function without a
  receiver whose one parameter is `*testing.T`, so `TestMain` is not one.
- Folders named `node_modules`, `vendor` and `testdata`, and hidden folders, are not searched. Web,
  Playwright and Flutter tests below a folder named `build`, `dist`, `test-results` or
  `playwright-report` are not searched either; Go packages there are, so a package may be called
  `build`.
- A name that tests in two files share is refused. Write the file in front of the name, with
  ` > ` between them: `go:neopbx-server/calls/transfer_test.go > TestHoldThroughTheAPI` or
  `web:queues.test.ts > shows the agents`. The file is its path in the repository or the end of
  it from a folder on, as much as makes it unique. A name that repeats inside one file counts as
  one test.

The check proves the tests exist. CI runs them, so a done row is only as good as its tests: each
must fail when the feature breaks.

## What the check refuses

- `PARITY.md` or `features.json` differing from what `--write` writes.
- A malformed ID, an ID listed twice, an ID outside its section's rows, a row whose `section` does
  not match its ID, and every missing ID.
- A status that is not one of the four, and a phase that is not in the `phases` list.
- A planned or done row without a phase, and a deferred or not applicable row with one.
- A done row without a test.
- A test name that is malformed, listed twice in a row, or not found.
- A deferred or not applicable row without a note.
- A feature name or note that is empty or longer than one line.
