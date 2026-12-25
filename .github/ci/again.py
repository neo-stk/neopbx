#!/usr/bin/env python3
"""Runs tests and repeats the ones that failed, once, at once.

  again.py go test [go test flags] <packages>    in the place of "go": any other
                                                 go command goes to go as it is
  again.py shard <file>                          the Go tests of one part of a pull
                                                 request's plan (.github/ci/plan.py)
  again.py flutter [flutter test arguments]      flutter test
  again.py browser [--reset <command>] -- <playwright test arguments>
                                                 the browser specs of web-ui
  again.py command <name> -- <command ...>       a test that is one command

A test that fails and then passes failed by chance: the run goes on, and the
test is written to a file in $CHANCE_DIR (else $RUNNER_TEMP/chance), which the
action .github/actions/chance keeps and .github/workflows/chance.yml puts on
the list "Tests that fail by chance" (docs/flaky-tests.md). A test that fails
twice fails the run. What cannot be chance is never repeated: code that does
not compile, and a run in which no test matched.

In CI the first try of the Go tests keeps its temporary files in memory
(memory_folder): SQLite waits for the disk at every commit, which was most of
what many packages took. The second try uses the disk.

A test that guards emergency calls, permissions, hidden numbers, the consent to
a recording or whose certificates are trusted is repeated like the others, but
its first failure is listed with its log.
"""

import atexit
import collections
import functools
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import uuid

MODULE = "github.com/neodeskapp/neopbx/neopbx-server"
# The names and packages of the tests whose first failure is always listed
# with its log
GUARDS = re.compile(
    r"Emergenc|Failsafe|112|911|"
    r"Permission|Access|Role|Scope|Forbidden|Refus|MaySee|NotAllowed|"
    r"Hid(e|es|den|ing)|Anonym|Withh|Privacy|"
    r"Consent|Notice|Agree|Announcement.*Record|Record.*(Pause|Stop|Consent|Notice|Kept|Cut)",
)
BROWSER_GUARDS = re.compile(
    r"emergency|112|permission|not allowed|no access|role|hidden|withh|anonym|consent|recording notice", re.I)
# The names of commands. "authority" is the native engine's test that a
# certificate of an authority the system does not know is refused
COMMAND_GUARDS = re.compile(r"emergency|authority", re.I)
GUARD_PACKAGES = ("console/access", "auth", "engine/hiddencases")
LOG_LIMIT = 6000
# A package or a job that used this share of its time limit is reported
CLOSE = 0.8
# The memory the temporary files of the Go tests may take, and what has to be
# free for it. All packages together need well under 100 MB
MEMORY_MB, FREE_MB = 2048, 6144
# What Go and SQLite say when a disk is full
FULL = re.compile(r"no space left on device|database or disk is full")
# One argument of a command can hold 128 KiB (MAX_ARG_STRLEN)
ARG_LIMIT = 120000

# go test's flags that take a value in the next argument
VALUED = {"-run", "-skip", "-timeout", "-count", "-tags", "-p", "-parallel", "-cpu", "-bench", "-list",
          "-shuffle", "-gcflags", "-exec", "-overlay", "-o", "-coverprofile", "-ldflags", "-mod"}


def is_guard(package, test):
    short = package[len(MODULE) + 1:] if package.startswith(MODULE + "/") else package
    return bool(GUARDS.search(test)) or short in GUARD_PACKAGES


def excerpt(log):
    """The part of a log worth keeping: what the test itself said, then the
    end. A call test prints pages of Asterisk's log behind its reason."""
    if len(log) <= LOG_LIMIT:
        return log
    said = "".join(l for l in log.splitlines(True) if re.match(r"\s*\w+_test\.go:\d+: ", l))[:LOG_LIMIT // 2]
    return said + ("[...]\n" if said else "") + log[-(LOG_LIMIT - len(said) - 6):]


def record(kind, test, passed, log="", guard=False):
    """One test that had to be repeated, for the list."""
    folder = os.environ.get("CHANCE_DIR") or os.path.join(os.environ.get("RUNNER_TEMP") or "/tmp", "chance")
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, uuid.uuid4().hex + ".json"), "w", encoding="utf-8") as f:
        json.dump({"kind": kind, "test": test, "second": "passed" if passed else "failed",
                   "guard": guard, "log": excerpt(log)}, f)
    note("%s failed, and %s on the second try" % (test, "passed" if passed else "failed"), passed)


def keep_times(r, flags, whole):
    """What each package and test took, for the next split into parts of the
    same length (seconds.py), and a record when a package used CLOSE of its
    time limit: the next test someone adds would end the run."""
    limit = next((seconds_of(f.split("=", 1)[1]) for f in flags if f.startswith("-timeout=")), 600)
    tags = next((f.split("=", 1)[1] for f in flags if f.startswith("-tags=")), "")
    folder = os.path.join(os.environ.get("RUNNER_TEMP") or "/tmp", "times")
    for (package, test), took in r.took.items():
        if test:
            continue
        short = package.replace(MODULE, "").strip("/")
        if os.environ.get("CI"):
            os.makedirs(folder, exist_ok=True)
            with open(os.path.join(folder, uuid.uuid4().hex + ".json"), "w", encoding="utf-8") as f:
                json.dump({"package": short, "tags": tags, "race": "-race" in flags, "whole": whole, "took": took,
                           "postgres": bool(os.environ.get("NEOPBX_TEST_POSTGRES_DSN")),
                           "tests": {t: s for (p, t), s in r.took.items() if p == package and t}}, f)
        if took >= CLOSE * limit:
            near_limit("go test of %s" % (short or "the main package"), took, limit)


def near_limit(what, took, limit):
    folder = os.environ.get("CHANCE_DIR") or os.path.join(os.environ.get("RUNNER_TEMP") or "/tmp", "chance")
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, uuid.uuid4().hex + ".json"), "w", encoding="utf-8") as f:
        json.dump({"kind": "limit", "test": what, "took": round(took), "limit": round(limit)}, f)
    note("%s took %.0f of its %.0f seconds" % (what, took, limit), True)


def seconds_of(text):
    """A Go duration such as 1h5m30s in seconds."""
    return sum(float(n) * {"h": 3600, "m": 60, "s": 1}[u] for n, u in re.findall(r"([0-9.]+)([hms])", text))


def note(text, passed):
    print("::%s::%s" % ("warning" if passed else "error", text), flush=True)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as f:
            f.write("- %s\n" % text)


def split_args(args):
    """go test's arguments as (flags, run, skip, packages, rest); a value is
    kept with its flag. rest is what the test program takes, not go: its own
    flags (-calls.grep) and what stands after -args. It goes behind the
    packages, since go hands everything from the first flag it does not know
    to the program."""
    flags, packages, rest, run, skip = [], [], [], None, None
    i = 0
    while i < len(args):
        a = args[i]
        if a in ("-args", "--args"):
            rest += args[i:]
            break
        name, eq, value = a.partition("=")
        name = "-" + name.lstrip("-") if a.startswith("-") else name
        if a.startswith("-"):
            if not eq and name in VALUED or name.startswith("-calls."):
                if not eq:
                    i += 1
                    value = args[i] if i < len(args) else ""
                eq = "="
            if name == "-run":
                run = value
            elif name == "-skip":
                skip = value
            elif name.startswith("-calls."):
                rest.append(name + "=" + value)
            elif name not in ("-json",):
                flags.append(name + eq + value if eq else name)
        else:
            packages.append(a)
        i += 1
    return flags, run, skip, packages, rest


class GoRun:
    """What one go test -json run said."""

    def __init__(self):
        self.result = {}  # (package, test) -> pass, fail, skip; test "" is the package
        self.output = collections.defaultdict(list)
        self.build = collections.defaultdict(list)
        self.started = collections.defaultdict(set)
        self.took = {}  # (package, top-level test or "") -> seconds
        self.code = 0

    def top(self, package, action):
        return {t for (p, t), a in self.result.items() if p == package and t and "/" not in t and a == action}

    def packages(self, action):
        return [p for (p, t), a in self.result.items() if not t and a == action]


def flaky_specs(lines):
    """The browser specs Playwright calls flaky in the output of a Go test
    that runs it (calls/browsercalls): repeated by Playwright itself."""
    out, on = [], False
    for line in lines:
        line = re.sub(r"\x1b\[[0-9;]*m", "", re.sub(r"^\s*\S+_test\.go:\d+: ", "", line)).rstrip()
        if re.match(r"^\s*\d+ flaky$", line):
            on = True
        elif on and "›" in line:
            out.append(re.sub(r"\s*─*$", "", line.strip()))
        elif on and line.strip():
            on = False
    return out


def free_mb():
    with open("/proc/meminfo", encoding="ascii") as f:
        return int(re.search(r"^MemAvailable:\s+(\d+) kB", f.read(), re.M)[1]) // 1024


@functools.lru_cache(maxsize=None)
def memory_folder():
    """A folder in memory for the tests' temporary files, of a fixed size so
    that a test that writes too much gets "no space left on device" and not
    the runner killed; None outside CI, when little memory is free and where
    it cannot be mounted: the tests use the disk then."""
    if not os.environ.get("CI") or not sys.platform.startswith("linux"):
        return None
    free = free_mb()
    if free < FREE_MB:
        print("The tests' temporary files go to the disk: %d MB of memory are free, %d are needed" % (free, FREE_MB))
        return None
    # A short path: a Unix socket's may have 108 characters
    folder = tempfile.mkdtemp(prefix="gm", dir="/tmp")
    options = "size=%dm,mode=0700,uid=%d,gid=%d" % (MEMORY_MB, os.getuid(), os.getgid())
    p = subprocess.run(["sudo", "-n", "mount", "-t", "tmpfs", "-o", options, "tmpfs", folder],
                       capture_output=True, text=True)
    if p.returncode:
        print("The tests' temporary files go to the disk: %s" % p.stderr.strip())
        os.rmdir(folder)
        return None
    atexit.register(subprocess.call, ["sudo", "-n", "umount", "-l", folder])
    return folder


def in_memory(folder):
    """The environment of a go test whose tests keep their files in folder.
    What go builds stays on the disk."""
    if not folder:
        return None
    return dict(os.environ, TMPDIR=folder, GOTMPDIR=os.environ.get("GOTMPDIR") or tempfile.gettempdir())


def go_test(go, flags, run, skip, packages, rest, verbose, env=None):
    cmd = [go, "test", "-json"] + flags
    if run is not None:
        cmd.append("-run=" + run)
    if skip is not None:
        cmd.append("-skip=" + skip)
    cmd += packages + rest
    r = GoRun()
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, text=True, encoding="utf-8", errors="replace", env=env)
    for line in p.stdout:
        try:
            e = json.loads(line)
        except ValueError:
            print(line, end="", flush=True)
            continue
        action, package, test = e.get("Action"), e.get("Package", ""), e.get("Test", "")
        if action == "build-output":
            r.build[e.get("ImportPath", "")].append(e.get("Output", ""))
            print(e.get("Output", ""), end="", flush=True)
        elif action == "output":
            text = e.get("Output", "")
            r.output[(package, test)].append(text)
            top = test.split("/")[0]
            if test and top != test:
                r.output[(package, top)].append(text)
            if verbose or not test and not text.startswith(("PASS", "FAIL\n")):
                print(text, end="", flush=True)
        elif action == "run":
            r.started[package].add(test.split("/")[0])
        elif action in ("pass", "fail", "skip"):
            r.result[(package, test)] = action
            if "/" not in test and action != "skip":
                r.took[(package, test)] = e.get("Elapsed", 0)
            if action == "fail" and test and "/" not in test and not verbose:
                print("".join(r.output[(package, test)]), end="", flush=True)
    r.code = p.wait()
    return r


def compiled(r, package):
    """False when the package's tests did not compile or could not be set up."""
    text = "".join(r.output[(package, "")])
    return "[build failed]" not in text and "[setup failed]" not in text and "[no test files]" not in text


def tests_in(path):
    """The names of the tests a Go file defines."""
    with open(path, encoding="utf-8", errors="replace") as f:
        return [t for t in re.findall(r"^func (Test\w+)\(\w+ \*testing\.T\)", f.read(), re.M)]


def every_nth(folder, i, n):
    """Every n-th test of the package in folder, from the i-th on: the tests
    of the files without a build tag, by name."""
    found = []
    for name in sorted(os.listdir(folder)):
        if name.endswith("_test.go"):
            path = os.path.join(folder, name)
            with open(path, encoding="utf-8", errors="replace") as f:
                if not re.search(r"^//go:build ", f.read(), re.M):
                    found += tests_in(path)
    return sorted(found)[i::n]


def names(tests):
    return "^(%s)$" % "|".join(sorted(tests))


def run_go(args, go=None, must_run=False, no_skips=False):
    """go test with its failed tests repeated once; the exit code."""
    go = go or os.environ.get("REAL_GO", "go")
    flags, run, skip, packages, rest = split_args(args)
    verbose = "-v" in flags
    if not any(f.startswith("-count") for f in flags):
        flags.append("-count=1")
    # Tests with a tag run against containers, whose files are in memory anyway
    memory = None if any(f.startswith("-tags") for f in flags) else memory_folder()
    first = go_test(go, flags, run, skip, packages, rest, verbose, in_memory(memory))
    keep_times(first, flags, run in (None, ".") and skip is None)
    ran = [k for k, a in first.result.items() if k[1] and a in ("pass", "fail")]
    for (package, test), action in first.result.items():
        if action == "pass" and test and "/" not in test:
            for spec in flaky_specs(first.output[(package, test)]):
                record("browser call", spec, True, guard=bool(GUARDS.search(spec) or "emergency" in spec))
    if no_skips:
        skipped = sorted("%s %s" % k for k, a in first.result.items() if k[1] and a == "skip")
        if skipped:
            print("::error::Skipped although their server runs: %s" % ", ".join(skipped))
            return 1
    failed = first.packages("fail")
    if first.code == 0 and not failed:
        if must_run and not ran:
            print("::error::No test ran: %s" % " ".join(args))
            return 1
        return 0
    if not failed:
        return first.code or 1
    code = 0
    for package in failed:
        if not compiled(first, package):
            print("::error::%s does not compile; that is not chance, so nothing is repeated" % package)
            code = 1
            continue
        tests = first.top(package, "fail")
        passed = first.top(package, "pass") | first.top(package, "skip")
        broken = first.started[package] - passed - tests
        # A binary that ran to its end closes with a line PASS or FAIL
        ended = any(line in ("PASS\n", "FAIL\n") for line in first.output[(package, "")])
        if broken or not tests or not ended:
            # The binary ended before every test had a result: the rest runs
            # too, or a test that never ran would count as passed
            again = (run, "|".join(x for x in (skip, names(passed) if passed else "") if x) or None)
            if len(again[1] or "") > ARG_LIMIT:
                again = (run, skip)
        else:
            again = (names(tests), None)
        full = memory and any(FULL.search(text) for (p, _), out in first.output.items() if p == package for text in out)
        if full:
            note("%s filled the %d MB of memory for the tests' temporary files; the second try uses the disk"
                 % (package, MEMORY_MB), True)
        print("::group::%s: the second try of %s" % (
            package, ", ".join(sorted(tests | broken)) or "the package"), flush=True)
        second = go_test(go, flags, again[0], again[1], [package], rest, verbose)
        print("::endgroup::", flush=True)
        seen = second.top(package, "pass") | second.top(package, "fail") | second.top(package, "skip")
        ok = second.code == 0 and tests | broken <= seen
        for test in sorted(second.top(package, "fail") - tests - broken):
            print("::error::%s.%s failed: the first run ended before it" % (package, test))
        for test in sorted(tests | broken) or ["(the package)"]:
            result = second.result.get((package, test))
            log = "".join(first.output[(package, test)] or first.output[(package, "")])
            good = result == "pass" if test != "(the package)" else ok
            short = package.replace(MODULE, "neopbx-server")
            if full and good:
                continue  # not chance: said above
            record("go", "%s.%s" % (short, test) if test != "(the package)" else short, good, log,
                   is_guard(package, test))
        if not ok:
            code = 1
    return code


def run_shard(path):
    """The Go tests of one part of the plan: a list of {packages, run or
    split, race, tags, postgres}, each one go test. All of them run, also after a failure."""
    with open(path, encoding="utf-8") as f:
        shard = json.load(f)
    code, started = 0, time.time()
    for item in shard["runs"]:
        args = ["-count=1", "-timeout=15m"]
        if item.get("race"):
            # The SQLite driver without it (.github/actions/go says why)
            args += ["-race", "-gcflags=modernc.org/...=-race=false"]
        if item.get("tags"):
            args.append("-tags=" + item["tags"])
        if item.get("tags") == "calls":
            # A call test waits for most of its time, on ringing, audio and
            # Asterisk's timers, so eight run at once: Go's own limit is one
            # per core, four on a runner, and left it idle
            args.append("-parallel=8")
        if item.get("run"):
            args.append("-run=" + item["run"])
        packages = ["./" + p if p else "." for p in item["packages"]]
        if item.get("split"):
            i, n = item["split"]
            args.append("-run=" + names(every_nth(item["packages"][0] or ".", i, n)))
        what = "%d packages" % len(packages) if len(packages) > 1 else packages[0]
        print("== %s%s%s" % (what, " with the race detector" if item.get("race") else "",
                             ", on SQLite and PostgreSQL" if item.get("postgres") else ""), flush=True)
        saved = os.environ.get("NEOPBX_TEST_POSTGRES_DSN")
        if not item.get("postgres"):
            os.environ.pop("NEOPBX_TEST_POSTGRES_DSN", None)
        before = {k: os.environ.get(k) for k in item.get("env", {})}
        os.environ.update(item.get("env", {}))
        code |= run_go(args + packages, must_run=bool(item.get("run") or item.get("split")), no_skips=bool(item.get("no_skips")))
        for k, v in before.items():
            os.environ.pop(k) if v is None else os.environ.update({k: v})
        if saved is not None:
            os.environ["NEOPBX_TEST_POSTGRES_DSN"] = saved
    print("== %.0f s" % (time.time() - started))
    return code


def flutter_once(args):
    """(exit code, failed {(file, name): error}, passed count, files that did not load)"""
    # Flutter's own choice is half the cores
    p = subprocess.Popen(["flutter", "test", "--machine", "--concurrency=%d" % (os.cpu_count() or 2)] + args, stdout=subprocess.PIPE, text=True,
                         encoding="utf-8", errors="replace")
    suites, tests, errors, failed, load, passed = {}, {}, collections.defaultdict(list), {}, [], 0
    for line in p.stdout:
        try:
            events = json.loads(line)
        except ValueError:
            print(line, end="", flush=True)
            continue
        for e in events if isinstance(events, list) else [events]:
            kind = e.get("type")
            if kind == "suite":
                suites[e["suite"]["id"]] = os.path.relpath(e["suite"].get("path") or "?")
            elif kind == "testStart":
                t = e["test"]
                tests[t["id"]] = (suites.get(t.get("suiteID"), "?"), t["name"])
            elif kind in ("error", "print"):
                text = e.get("message") or "%s\n%s" % (e.get("error", ""), e.get("stackTrace", ""))
                errors[e.get("testID")].append(text)
            elif kind == "testDone" and not e.get("skipped"):
                file, name = tests.get(e["testID"], ("?", "?"))
                if e.get("result") == "success":
                    passed += 0 if e.get("hidden") else 1
                elif name.startswith("loading "):
                    load.append(name)
                    print("❌ %s\n%s" % (name, "\n".join(errors[e["testID"]])), flush=True)
                else:
                    failed[(file, name)] = "\n".join(errors[e["testID"]])
                    print("❌ %s: %s (failed)\n%s" % (os.path.abspath(file), name, failed[(file, name)]), flush=True)
    code = p.wait()
    print("%d passed, %d failed" % (passed, len(failed)), flush=True)
    return code, failed, passed, load


def run_flutter(args):
    code, failed, passed, load = flutter_once(args)
    if code == 0 and not failed and not load:
        if not passed:
            print("::error::No test ran")
            return 1
        return 0
    if load or not failed:
        return code or 1
    files = collections.defaultdict(list)
    for (file, name) in failed:
        files[file].append(name)
    options = [a for a in args if a.startswith("-") and not a.startswith(("--name", "--plain-name"))]
    bad = 0
    for file, cases in sorted(files.items()):
        print("::group::%s: the second try" % file, flush=True)
        pattern = "|".join("^%s$" % re.sub(r"([\\^$.|?*+()\[\]{}/])", r"\\\1", c) for c in sorted(cases))
        c, again, ok, lost = flutter_once(options + ["--name", pattern, file])
        print("::endgroup::", flush=True)
        for name in cases:
            good = c == 0 and not lost and ok >= len(cases) and (file, name) not in again
            bad |= 0 if good else 1
            record("app", "apps/mobile/%s: %s" % (file, name), good, failed[(file, name)],
                   "emergency" in (file + name).lower())
    return bad


# More failed browser tests than this are no chance: the second try would only
# keep the red result waiting
MOST_SPECS = 20
PLAYWRIGHT = ("npx", "playwright", "test")


def browser_results(folder):
    """{(project, file, title): (status, error)} of Playwright's report
    test-results/e2e.json (web-ui/playwright.config.ts)."""
    out = {}

    def walk(suite, titles):
        for s in suite.get("suites", []):
            walk(s, titles + [s["title"]])
        for spec in suite.get("specs", []):
            for t in spec["tests"]:
                errors = [e.get("message", "") for r in t["results"] for e in r.get("errors", [])]
                out[(t["projectName"], spec["file"], " › ".join(titles + [spec["title"]]))] = (
                    t["status"], re.sub(r"\x1b\[[0-9;]*m", "", "\n".join(errors)))

    try:
        with open(os.path.join(folder, "e2e.json"), encoding="utf-8") as f:
            report = json.load(f)
    except (OSError, ValueError):
        return out
    for file in report.get("suites", []):
        walk(file, [])
    return out


def run_browser(args, reset=None):
    """playwright test; the files with a failed test run once more, whole, on
    servers put back to their seed by the command reset. A test leaves things
    behind, a flow with its name or a fax that went out, and the tests of a file
    can lean on each other: neither a single test nor the same server could
    show whether the failure was chance."""
    folder = "test-results"
    shutil.rmtree(folder, ignore_errors=True)
    code = subprocess.call([*PLAYWRIGHT, *args])
    first = browser_results(folder)
    failed = {k: error for k, (status, error) in first.items() if status == "unexpected"}
    if code == 0:
        return 0
    if not failed or len(failed) > MOST_SPECS:
        print("::error::%s" % ("%d browser tests failed: too many for chance, nothing is repeated" % len(failed) if failed
                               else "Playwright failed before a test did; nothing is repeated"))
        return code
    # The first try's pictures stay beside the second's
    shutil.rmtree(folder + "-first", ignore_errors=True)
    shutil.move(folder, folder + "-first")
    if reset and subprocess.call(["sh", "-c", reset]) != 0:
        print("::error::The servers could not be put back to their seed")
        return code
    options, skip = [], False
    for i, a in enumerate(args):
        if skip or a.startswith("--shard"):
            skip = not skip and a == "--shard"
        elif a.startswith("-"):
            options.append(a)
            if "=" not in a and i + 1 < len(args) and a in ("--project", "--workers", "--config"):
                options.append(args[i + 1])
                skip = True
    files = sorted({"e2e/" + file for _, file, _ in failed})
    print("::group::The second try of %s" % ", ".join(files), flush=True)
    # The files first: --project takes every word behind it for a project
    subprocess.call([*PLAYWRIGHT, *files, *options])
    print("::endgroup::", flush=True)
    second, bad = browser_results(folder), 0
    for key, (status, error) in sorted(second.items()):
        if status == "unexpected" and key not in failed:
            # Passed at first and failed now: chance too, once of two
            failed[key] = error
            second[key] = ("expected", "")
    for key, error in sorted(failed.items()):
        good = second.get(key, ("missing", ""))[0] == "expected"
        bad |= 0 if good else 1
        project, file, title = key
        name = "[%s] e2e/%s › %s" % (project, file, title)
        record("browser", name, good, error, bool(BROWSER_GUARDS.search(name)))
    return bad


def run_command(name, command):
    code, log = shown(command)
    if code == 0:
        return 0
    print("::warning::%s failed with %d; the second try" % (name, code), flush=True)
    code = subprocess.call(command)
    record("command", name, code == 0, log, bool(COMMAND_GUARDS.search(name)))
    return code


def shown(command):
    """Runs a command, shows what it prints as it comes, and returns its exit
    code and the end of its output."""
    p = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    end = bytearray()

    def read():
        while data := p.stdout.read1(65536):
            sys.stdout.buffer.write(data)
            sys.stdout.buffer.flush()
            end.extend(data)
            del end[:-4 * LOG_LIMIT]

    sys.stdout.flush()
    reader = threading.Thread(target=read, daemon=True)
    reader.start()
    code = p.wait()
    # A process the command left behind can hold the pipe open
    reader.join(5)
    return code, bytes(end).decode("utf-8", "replace")


def main(argv):
    if not argv:
        print(__doc__)
        return 2
    if argv[0] == "shard" and len(argv) == 2:
        return run_shard(argv[1])
    if argv[0] == "flutter":
        return run_flutter(argv[1:])
    if argv[0] == "browser" and "--" in argv:
        i = argv.index("--")
        return run_browser(argv[i + 1:], argv[2] if argv[1:2] == ["--reset"] else None)
    if argv[0] == "command" and "--" in argv:
        i = argv.index("--")
        return run_command(" ".join(argv[1:i]), argv[i + 1:])
    if argv[:2] == ["go", "test"]:
        return run_go(argv[2:])
    if argv[0] == "go":
        return subprocess.call([os.environ.get("REAL_GO", "go")] + argv[1:])
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
