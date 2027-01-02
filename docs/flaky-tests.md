# Flaky tests

A test is flaky when it fails and passes on the same commit. It teaches everyone to rerun red
instead of reading it, so a flaky test is a bug and gets a fix like any other.

## What CI does with one

A job repeats only what failed, once, at once (`.github/ci/again.py`; vitest and the Electron app's
tests by their own setting). A Go test, a test of the phone app and a web unit test repeat alone. A
browser spec repeats as a whole file, on servers put back to their seed, and the contract on a
server of its own: a test leaves things behind, and the tests of a file lean on each other.

- Passed on the second try: the job stays green, and the test goes on the list in the issue "Tests
  that fail by chance", with how often, since when and the last run.
- Failed twice: the job is red.
- A test that guards emergency calls, permissions, hidden numbers, the consent to a recording or
  whose certificates are trusted is listed also when it fails twice, and the log of its first
  failure goes into a comment, unless more than five tests of the run failed twice: then the branch is
  broken. The names that count are in `GUARDS`, `BROWSER_GUARDS` and
  `COMMAND_GUARDS` in `.github/ci/again.py`.
- Code that does not compile and a run in which no test matched are red at once. When a test
  binary dies, every test it had not come to runs in the second try too.

The first try of the Go tests keeps its temporary files in 2 GB of memory, since SQLite waits for the
disk at every commit; the second try uses the disk. A test that fills the memory is named in the
job's summary and is not on the list. With less than 6 GB of memory free, the first try uses the
disk too.

A job or a Go package that used 80 % of its time limit is on the list too, as "Time limit".

`.github/workflows/chance.yml` writes the list after each run of CI, from main's own copy, since a
pull request's run holds no token that can write. Tick a line once its fault is fixed: the next run
takes it out.

## Finding them

The issue has every test that needed its second try. For jobs that failed as a whole and passed
in a later run:

```sh
.github/flaky.sh        # the last 7 days of the CI workflow
.github/flaky.sh 3      # the last 3 days
```

The script lists every test that failed in a run whose commit went green later, with how often
it failed and the address of a failed job. It reads the runs, the jobs of the attempts that
failed and those jobs' logs through `gh`, and keeps what it fetched in
`$TMPDIR/neopbx-flaky` (or `FLAKY_CACHE`), so a second run fetches only what is new. GitHub's
API quota is shared by everyone who works on the repository: run it for a few days at a time,
not in a loop.

A failed job without a test name in its log (a download, a runner that shut down) is listed by
the step that failed.

## Fixing them

1. File an issue first: the test, the error, the run and job, what you think the cause is.
2. Find the cause. A race in the product is a product bug and gets fixed in the product. A race
   in the test gets a wait for the condition the test needs: the answer of a request, the page
   seeing a window closed, a counter reaching its value.
3. Never a longer sleep, a longer timeout, a retry of your own around the test or a weaker
   assertion. They make the failure rarer and hide it. CI's second try is no fix either: it keeps
   others working while the test is on the list.
4. Prove it. Reproduce the failure first, under load or with the slow step made slower (a
   delayed answer, a busy port range, one CPU), then run the fixed test many times the same
   way. Name the counts in the commit or the pull request: "old: 2 of 100 failed, new: 300 of
   300 passed at load 40".
5. One commit per test, with the issue's number at the end of the subject.
6. A check that depends on a limit of GitHub's runners, or on a part that is about to be
   removed, may move to the nightly run instead: its job goes into NIGHTLY in
   `.github/ci/jobs.py` with the issue that says why. Neither a pull request nor a merge runs it
   then, and a failed nightly run opens an issue. A job that only its own package can break and
   that takes a scarce runner goes into NOT_ON_MERGE there: its pull request and the night run it.

## Patterns seen so far

- Two browser specs change the same thing on one server at the same time: a mailbox, a number,
  the lookup providers (#3108, #3127, #3129, #3116). Playwright runs the files side by side. Put
  the tests into one file with `mode: 'serial'`, or let them wait for each other with `alone`
  (`web-ui/e2e/alone.ts`), also when one of them only counts what the other adds.
- A click on a button that closes its own window can end the page before Playwright's click
  returns. Accept that error only when the page is closed (#734, #777).
- A reload right after a request was sent can cancel it. Wait for the answer (#772).
- A page learns that a window it opened was closed after the main process does. Wait until
  the page sees it closed before opening one of the same name (#776).
- A port from the kernel's ephemeral range can be taken by any socket between the check and
  the bind. The test stack takes ports below that range (#733).
- A fake clock read by goroutines the test does not wait for needs a lock (#758).
- A value made "different" by changing its random tail can come out the same (#735).
- A Swift Testing test runs off the main thread and in parallel with the others. Code that
  queues work on the main queue (CarPlay's coordinator) then races the test; such suites run
  on the main actor (#1080).
- A push wake and the app coming to the front both reconnected the SIP socket of a running
  app; the server keeps one socket per device, so the two replaced each other. The app opens
  one socket at a time (#1061).
