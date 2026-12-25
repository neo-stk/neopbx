#!/usr/bin/env python3
"""What a pull request tests: the Go packages, call tests, browser specs and
contract cases its changed files can break, split into parts that run side by
side. jobs.py picks the jobs, this picks what is in them, and both say why.

  plan.py --base-rev <rev> < changed-files     the plan as JSON
  plan.py farm <i>/<n>                         part i of n of every test that needs
                                               an Asterisk (.github/test-stack/run.sh)

Go: the packages of the changed files and every package that imports them,
directly or through others, read from the import lines of every file whatever
its build tag. A test that reads a file outside its package (docs, the web
app's sources, a neighbour's data) runs when that file changes. The race
detector is on for the changed packages, but for the few that take minutes
with it (seconds.json); PostgreSQL is on for the packages whose SQL changed,
and for everything on a database when a migration or the store changed.

Calls, browser and contract: the core sets and the areas of .github/ci/areas.py.
"""

import argparse
import collections
import fnmatch
import functools
import glob
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import again  # noqa: E402
import areas  # noqa: E402

SERVER = "neopbx-server/"
WEB = "web-ui/src/"
E2E = "web-ui/e2e/"
LANG = "neopbx-server/console/static/files/lang/"
GOLDEN = "neopbx-server/console/contract/testdata/golden/cases/"

# Go tests that only make sense with a tool of their own or run in another job
GO_ELSEWHERE = {"calls/browsercalls", "cmd/repotool"}
# The packages the full run tests on PostgreSQL too; a changed migration or
# store runs them so in the pull request
ON_POSTGRES = ["", "backup", "backup/copies", "backup/found", "backup/target", "console", "console/housekeeping",
               "console/store", "console/store/storetest"]
# Seconds of tests in one part, each counted alone. About five call tests
# (eight are let in, they mostly wait), two browser specs and three to four Go
# packages run at once on a runner, so a part takes about five minutes with its
# set-up.
GO_PART, CALLS_PART, BROWSER_PART = 700, 1000, 420
# A changed package that needs longer than this with the race detector runs
# without it in a pull request, and with it on main
RACE_LIMIT = 240
SQL = re.compile(r"\b(SELECT|INSERT|UPDATE|DELETE|WHERE|JOIN|ORDER BY|GROUP BY|LIMIT|VALUES|RETURNING|ON CONFLICT"
                 r"|CREATE TABLE|ALTER TABLE|CREATE INDEX|FOR UPDATE)\b")

# The tests that start an Asterisk outside the calls package, as run.sh runs
# them: when the folder changes, these run beside the core set
CALL_PACKAGES = [
    ("carriersim", {"packages": ["carriersim/..."], "tags": "calls"}),
    ("provisioning", {"packages": ["provisioning/..."], "tags": "calls"}),
    ("phonefarm", {"packages": ["phonefarm"], "tags": "calls", "run": "^TestAsterisk"}),
    ("sites", {"packages": ["sites"], "tags": "calls", "run": "^TestCallsThroughTheGateway"}),
    ("sbc", {"packages": ["sites"], "tags": "calls", "run": "^TestCallsThroughTheGateway"}),
    ("asterisk", {"packages": ["asterisk/..."], "tags": "asterisk"}),
    ("certs", {"packages": ["certs/certtest"], "tags": "asterisk"}),
    ("pbx", {"packages": ["pbx"], "tags": "asterisk", "run": "^TestRealAsterisk"}),
]


# What else the full run has beside them: the harness's own packages, and the
# slow provider once more on a stock Asterisk, which the server must still bring
# back (P159)
STOCK = "ghcr.io/neo-stk/neopbx-asterisk:24.0.0-c934711dd5b0"
FARM_ELSE = [
    {"packages": ["calls/docker", "calls/sandbox", "calls/sipcore"], "tags": "calls"},
    {"packages": ["calls"], "tags": "calls", "run": "^TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider$",
     "env": {"NEOPBX_ASTERISK_IMAGE": STOCK, "NEOPBX_ASTERISK_LEVEL": "0"}},
]


def under(path, entry):
    """Whether path is the file or in the folder entry; "x/*" is the files of
    x without its folders, and "*" those at the top."""
    if entry.endswith("*"):
        return os.path.dirname(path) == entry[:-1].rstrip("/")
    return path == entry or path.startswith(entry + "/")


def is_test(path):
    """Files that only a test reads or runs: they change no program."""
    return path.endswith("_test.go") or "/testdata/" in path


@functools.lru_cache(maxsize=None)
def source_of(root):
    return Source(root)


class Source:
    """The Go packages under root/neopbx-server: imports, tests, reads."""

    def __init__(self, root):
        self.root = root
        self.server = os.path.join(root, "neopbx-server")
        self.imports = collections.defaultdict(set)
        self.test_imports = collections.defaultdict(set)
        self.packages, self.tested = set(), set()
        self.reads = []  # (package, test names or None for all, path or folder)
        self.constants = {}  # name -> its text, for paths written with one
        waiting = []
        own = re.compile(r'"%s(/[^"]*)?"' % re.escape(again.MODULE))
        # Folders with a go.mod of their own (third_party/dave-go): go test from
        # the server's module does not know their packages. Each counts as one
        # package without tests, which wakes those that import its module.
        self.modules = {}
        for path in glob.glob(os.path.join(self.server, "**", "go.mod"), recursive=True):
            folder = os.path.relpath(os.path.dirname(path), self.server).replace(os.sep, "/")
            if folder != ".":
                with open(path, encoding="utf-8") as f:
                    self.modules[folder] = re.search(r"^module (\S+)", f.read(), re.M).group(1)
        for folder, subs, files in os.walk(self.server):
            subs[:] = [s for s in subs if s not in ("node_modules", "testdata") and not s.startswith(".")]
            package = os.path.relpath(folder, self.server)
            package = "" if package == "." else package.replace(os.sep, "/")
            if package in self.modules:
                subs[:] = []
                self.packages.add(package)
                continue
            texts = {}
            for name in files:
                if not name.endswith(".go"):
                    continue
                with open(os.path.join(folder, name), encoding="utf-8", errors="replace") as f:
                    text = f.read()
                texts[name] = text
                for m in re.finditer(r'^\s*(?:const )?([A-Z]\w*(?:Dir|Path|File))\s*=\s*"([^"]+)"', text, re.M):
                    self.constants[m.group(1)] = m.group(2)
                self.packages.add(package)
                head = text.split("\nfunc ", 1)[0]
                found = {m.strip("/") for m in own.findall(head)}
                found |= {f for f, module in self.modules.items() if '"%s' % module in head}
                if name.endswith("_test.go"):
                    self.test_imports[package] |= found
                    if not re.search(r"^//go:build .*\b(calls|asterisk|browsercalls|contract)\b", text, re.M):
                        self.tested.add(package)
                else:
                    self.imports[package] |= found
            waiting += [(package, name, text, texts) for name, text in texts.items() if name.endswith("_test.go")]
        for args in waiting:
            self._reads(*args)
        self.importers = collections.defaultdict(set)
        for package, found in self.imports.items():
            for other in found:
                self.importers[other].add(package)

    def _reads(self, package, name, text, texts):
        """The files outside the package that a test file names."""
        for m in re.finditer(r'Join\(("\.\."(?:\s*,\s*(?:"[^"]*"|[\w.]+(?:\([\w.]+\))?))*)|"((?:\.\./)+[^"\s]*)"', text):
            if m.group(1):
                parts = []
                for piece in m.group(1).split(","):
                    piece = piece.strip()
                    known = self.constants.get(re.sub(r".*[.(]", "", piece.rstrip(")")))
                    if known:
                        parts += known.split("/")
                        continue
                    if not re.fullmatch(r'"[^"]*"', piece) or "*" in piece:
                        break
                    parts.append(piece.strip('"'))
            else:
                parts = m.group(2).split("*")[0].split("/")
            if not parts or parts[0] != "..":
                continue
            target = os.path.normpath(os.path.join("neopbx-server", package, *parts)).replace(os.sep, "/")
            if target.startswith("..") or not os.path.exists(os.path.join(self.root, target)):
                continue  # a path that must not exist, in a test of escapes
            if target != "." and under(target, ("neopbx-server/" + package).rstrip("/")):
                continue
            self.reads.append((package, self._users(m.start(), text, texts), "" if target == "." else target))

    def _users(self, at, text, texts):
        """The tests that reach the function, or the package's variable, at a
        place in a test file, or None when it is in neither."""
        start = text.rfind("\nfunc ", 0, at)
        if start < 0 or re.search(r"\n}\n", text[start:at]):
            line = re.match(r"(?:var |const )?(\w+)\s*=", text[text.rfind("\n", 0, at) + 1:])
            if not line:
                return None
            names = {line.group(1)}
        else:
            names = {re.match(r"\nfunc (?:\([^)]*\) )?(\w+)", text[start:]).group(1)}
        seen = set()
        bodies = {}
        for name, t in texts.items():
            if name.endswith("_test.go"):
                for part in ("\n" + t).split("\nfunc ")[1:]:
                    m = re.match(r"(?:\([^)]*\) )?(\w+)", part)
                    if m:
                        bodies[m.group(1)] = part
        while names - seen:
            wanted = (names - seen).pop()
            seen.add(wanted)
            if wanted.startswith("Test"):
                continue
            for caller, body in bodies.items():
                if re.search(r"\b%s\b" % wanted, body) and caller != wanted:
                    names.add(caller)
        tests = {n for n in names if n.startswith("Test")}
        return tests or None

    def owner(self, path):
        """The package a file under neopbx-server belongs to: the nearest
        folder above it with Go code."""
        folder = os.path.dirname(path[len(SERVER):])
        while folder not in self.packages and folder:
            folder = os.path.dirname(folder)
        return folder

    def dependents(self, changed):
        """The packages whose programs or tests are built from changed ones."""
        seen, todo = set(changed), list(changed)
        while todo:
            for p in self.importers[todo.pop()]:
                if p not in seen:
                    seen.add(p)
                    todo.append(p)
        return seen | {p for p in self.packages if self.test_imports[p] & seen}


@functools.lru_cache(maxsize=None)
def load_seconds():
    with open(os.path.join(HERE, "seconds.json"), encoding="utf-8") as f:
        return json.load(f)


def split(items, limit, most=8):
    """items as (seconds, thing) in as few parts of about limit seconds as
    they need, the longest first into the emptiest part."""
    total = sum(s for s, _ in items)
    count = max(1, min(most, len(items), -(-int(total) // limit)))
    parts = [[0, []] for _ in range(count)]
    for seconds, thing in sorted(items, key=lambda i: (-i[0], str(i[1]))):
        part = min(parts, key=lambda p: p[0])
        part[0] += seconds
        part[1].append(thing)
    return [p[1] for p in parts if p[1]]


def fill(items, count):
    """items as (seconds, thing), in their order, in count parts of about the
    same length: things that stand together stay together."""
    total, before, parts = sum(s for s, _ in items) or 1, 0, [[] for _ in range(count)]
    for seconds, thing in items:
        parts[min(count - 1, int((before + seconds / 2) * count / total))].append(thing)
        before += seconds
    return parts


def farm_parts(root, seconds, count):
    """Every test that needs an Asterisk, in count parts of the same length by
    the time each took (seconds.json), as shards for again.py: the calls
    package's tests by name, and the packages beside it whole."""
    folders = {"faxcalls/": "calls/faxcalls", "attack/": "calls/attack"}
    items, slow, at_once = [], seconds["calls"], seconds["calls_at_once"]
    for stem, tests in farm_tests(root).items():
        package = next((p for k, p in folders.items() if stem.startswith(k)), "calls")
        items += [(slow.get(t, 12) / at_once, (package, t)) for t in tests]
    items.sort(key=lambda i: (i[1][0], -i[0], i[1][1]))
    beside = {json.dumps(run, sort_keys=True): run for _, run in CALL_PACKAGES}
    beside = list(beside.values()) + FARM_ELSE
    items += [(seconds["beside"].get(beside_name(run), 20), run) for run in beside]
    shards = []
    for things in fill(items, count):
        runs = []
        for package in dict.fromkeys(t[0] for t in things if isinstance(t, tuple)):
            runs.append({"packages": [package], "tags": "calls", "race": True,
                         "run": again.names([t[1] for t in things if isinstance(t, tuple) and t[0] == package])})
        runs += [dict(t, race=True) for t in things if isinstance(t, dict)]
        shards.append({"runs": runs})
    return shards


def beside_name(run):
    return " ".join([run["tags"]] + run["packages"] + ([run["run"]] if run.get("run") else []) + sorted(run.get("env", {})))


def sql_files(diff):
    """The Go files whose changed lines, with the lines around them, hold
    SQL; diff is git's output with a few lines of context."""
    out, current = set(), None
    for line in diff.split("\n"):
        if line.startswith("+++ ") or line.startswith("--- "):
            name = line[4:].strip()
            if name != "/dev/null":
                current = re.sub(r"^[ab]/", "", name)
        elif line.startswith(("diff ", "index ", "@@")):
            continue
        elif current and not current.endswith("_test.go") and SQL.search(line):
            out.add(current)
    return out


def go_plan(files, source, seconds, sql=(), everything=False):
    """(parts, reason) of the Go tests."""
    weight = seconds["go"]
    server = [f for f in files if f.startswith(SERVER) and not f.endswith(".md")]
    code = {source.owner(f) for f in server if not is_test(f)}
    tests = {source.owner(f) for f in server if is_test(f)}
    if everything:
        picked = set(source.packages)
    else:
        picked = source.dependents(code) | tests if code else set(tests)
    some = collections.defaultdict(set)
    for package, names, target in source.reads:
        if package in picked or not any(under(f, target) if target else True for f in files):
            continue
        if names is None:
            picked.add(package)
        else:
            some[package] |= names
    picked = {p for p in picked if p in source.tested and p not in GO_ELSEWHERE}
    if not picked and not {p for p in some if p in source.tested and p not in GO_ELSEWHERE}:
        return [], "no Go test reads these files"
    store = [f for f in server if under(f, "neopbx-server/console/store") and not f.endswith("_test.go")]
    sql_packages = {source.owner(f) for f in sql}
    on_postgres = set(ON_POSTGRES) if store or everything else set()
    on_postgres |= {p for p in sql_packages if p in seconds["postgres"]}
    if sql_packages - on_postgres:
        on_postgres.add("console")  # its routes reach the SQL of a package without such tests
    changed = code | tests
    items = []
    for p in sorted(picked):
        slow = weight.get(p, {})
        race = p in changed and slow.get("race", 30) <= RACE_LIMIT and not everything
        need = slow.get("race" if race else "plain", 4) * (2 if p in on_postgres else 1)
        n = max(1, -(-int(need) // (GO_PART // 2))) if p in seconds["split"] else 1
        for i in range(n):
            items.append((need / n, {"package": p, "race": race, "postgres": p in on_postgres,
                                     "split": [i, n] if n > 1 else None}))
    for p in sorted(set(some) - picked):
        if p in source.tested and p not in GO_ELSEWHERE:
            items.append((5, {"package": p, "race": False, "postgres": False, "split": None,
                              "run": again.names(some[p])}))
    parts = []
    for number, things in enumerate(split(items, GO_PART), 1):
        runs, grouped = [], collections.defaultdict(list)
        for t in things:
            if t["split"] or t.get("run"):
                run = {"packages": [t["package"]], "race": t["race"], "postgres": t["postgres"]}
                run.update({"split": t["split"]} if t["split"] else {"run": t["run"]})
                runs.append(run)
            else:
                grouped[(t["race"], t["postgres"])].append(t["package"])
        for (race, postgres), packages in sorted(grouped.items()):
            runs.append({"packages": packages, "race": race, "postgres": postgres})
        # What changed itself comes first: a fault there shows at once
        runs.sort(key=lambda r: not changed & set(r["packages"]))
        parts.append({"part": str(number), "postgres": any(r["postgres"] for r in runs), "shard": {"runs": runs}})
    def called(packages):
        return listed([p or "the main package" for p in sorted(packages)])

    built, readers = source.dependents(code) & picked if code else set(), (picked | set(some)) - tests
    readers = {p for p in readers - built if p in source.tested and p not in GO_ELSEWHERE}
    why = "; ".join(w for w in (
        "%d packages built from %s" % (len(built), called(code)) if built else "",
        "the tests of " + called((tests - built) & picked) if (tests - built) & picked else "",
        "the tests that read these files in " + called(readers) if readers else "") if w)
    if on_postgres & picked:
        why += "; on PostgreSQL too: " + listed([p or "the main package" for p in sorted(on_postgres & picked)])
    return parts, "every package" if everything else why


def listed(names, most=5):
    names = list(names)
    return ", ".join(names[:most]) + (" and %d more" % (len(names) - most) if len(names) > most else "")


def words_of(path):
    """The words of a file's name, as areas.py names them: outbound.go is
    outbound, faxlisten.go is faxlisten, pickup_request.go is all three."""
    name = os.path.basename(path)
    name = re.sub(r"(_test)?\.[a-z]+$", "", name)
    return {name} | set(name.split("_"))


def areas_of(path):
    """The areas a file belongs to, or None when it is in none."""
    if path.startswith(SERVER):
        rel = path[len(SERVER):]
        found = {a for a, t in areas.AREAS.items() if any(under(rel, s) for s in t["server"])}
        if any(under(rel, s) for s in areas.CALL_SHARED):
            words = words_of(path)
            found |= {a for a, t in areas.AREAS.items() if words & set(t["words"])}
        return found or None
    if path.startswith(WEB):
        rel = path[len(WEB):]
        # The longest entry wins: lib/settings/tabs/FaxTab.svelte is fax
        best = {}
        for a, t in areas.AREAS.items():
            for w in t["web"]:
                if under(rel, w):
                    best[a] = max(best.get(a, 0), len(w))
        return {a for a, n in best.items() if n == max(best.values())} or None
    return None


@functools.lru_cache(maxsize=None)
def farm_tests(root):
    """{file without _test.go: [tests]} of the call tests, with faxcalls/ and
    attack/ before the names of those packages' files."""
    out = {}
    for prefix, folder in (("", "calls"), ("faxcalls/", "calls/faxcalls"), ("attack/", "calls/attack")):
        folder = os.path.join(root, "neopbx-server", folder)
        for name in sorted(os.listdir(folder)):
            if name.endswith("_test.go"):
                out[prefix + name[:-len("_test.go")]] = again.tests_in(os.path.join(folder, name))
    return out


def calls_plan(files, root, seconds, everything=False):
    """(parts, reason) of the tests that place calls through Asterisk."""
    farm = farm_tests(root)
    shared, picked, own, extra, recipe = [], set(), set(), [], False
    for f in files:
        if f.startswith("docker/asterisk/"):
            recipe = True
            continue
        if not f.startswith(SERVER) or f.endswith(".md"):
            continue
        rel = f[len(SERVER):]
        for folder, run in CALL_PACKAGES:
            if under(rel, folder) and run not in extra:
                extra.append(run)
        if under(rel, "calls") and rel.endswith("_test.go"):
            own.add(re.sub(r"_test\.go$", "", rel[len("calls/"):]))
            continue
        if is_test(f) and not under(rel, "calls"):
            continue
        if any(under(rel, s) for s in areas.CALL_SHARED):
            shared.append(f)
        if not any(under(rel, s) for s in areas.CALL_SHARED) and any(under(rel, s) for s in areas.NOT_CALLS):
            continue
        for a in areas_of(f) or ():
            if areas.AREAS[a]["calls"]:
                picked.add(a)
    if shared or recipe or everything:
        picked |= set(areas.SHARED_CALL_AREAS)
    if not (picked or own or extra or shared):
        return [], "no file here takes part in placing a call"
    names = set()
    placed = [p for t in areas.AREAS.values() for p in t["calls"]] + areas.CALL_HARNESS
    for stem, tests in farm.items():
        if stem in own or any(fnmatch.fnmatch(stem, p) for a in picked for p in areas.AREAS[a]["calls"]) or not any(
                fnmatch.fnmatch(stem, p) for p in placed):
            names |= {(stem, t) for t in tests}
    where = {t: s for s, tests in farm.items() for t in tests}
    # A core test that was renamed is table_test.py's to report
    names |= {(where[t], t) for t in areas.CORE_CALLS + areas.CORE_FAX if t in where}
    items = []
    slow = seconds["calls"]
    by_folder = {"faxcalls/": "calls/faxcalls", "attack/": "calls/attack"}
    for stem, test in sorted(names):
        package = next((p for k, p in by_folder.items() if stem.startswith(k)), "calls")
        items.append((slow.get(test, 12), (package, test)))
    core = set(areas.CORE_CALLS + areas.CORE_FAX)
    parts = []
    for number, things in enumerate(split(items, CALLS_PART, 5), 1):
        runs = []
        for package in sorted({p for p, _ in things}):
            runs.append({"packages": [package], "tags": "calls", "race": True,
                         "run": again.names([t for p, t in things if p == package])})
        parts.append({"part": str(number), "shard": {"runs": runs}})
    for run in extra:
        parts[-1]["shard"]["runs"].append(dict(run, race=True))
    more = len({t for _, t in names} - core)
    why = "the %d core tests" % len(core)
    if more:
        why += " and %d of %s" % (more, listed(sorted(picked) + sorted(own - set(where.values()))) or "the changed files")
    if extra:
        why += "; with the Asterisk tests of " + listed(sorted({r["packages"][0].split("/")[0] for r in extra}))
    return parts, why


@functools.lru_cache(maxsize=None)
def all_specs(root):
    base, out = os.path.join(root, E2E), []
    for folder, _, files in os.walk(base):
        rel = os.path.relpath(folder, base).replace(os.sep, "/")
        if rel.split("/")[0] == "calls":
            continue  # with a real Asterisk, in calls/browsercalls
        out += [(rel + "/" if rel != "." else "") + f for f in files if f.endswith(".spec.ts")]
    return sorted(out)


@functools.lru_cache(maxsize=None)
def web_texts(root, folder):
    """((path from the root, text), ...) of the web app's sources in folder."""
    out = []
    for base, _, files in os.walk(os.path.join(root, folder)):
        for name in files:
            if name.endswith((".svelte", ".ts")):
                path = os.path.join(base, name)
                with open(path, encoding="utf-8", errors="replace") as f:
                    out.append((os.path.relpath(path, root).replace(os.sep, "/"), f.read()))
    return tuple(out)


def keys_in_web(root, keys):
    """The files of the web app that name one of the changed texts."""
    if not keys:
        return []
    return [path for path, text in web_texts(root, WEB) if any(k in text for k in keys)]


def screens_plan(files, root, seconds, keys=(), everything=False):
    """(parts, contract groups, reason) of the browser specs and the contract:
    groups is "all", a list, or [] for no contract run."""
    specs, groups, picked, shared, behind = set(), set(), set(), [], set()
    whole = "every file runs everything" if everything else ""
    all_groups = everything
    server = False
    every = all_specs(root)
    looked = list(files) + keys_in_web(root, keys)
    for f in looked:
        if f.endswith(".md"):
            continue
        if f.startswith(E2E):
            rel = f[len(E2E):]
            if rel in every:
                specs.add(rel)
            elif rel.startswith("calls/"):
                server = True
            else:
                folder = [s for s in every if s.startswith(os.path.dirname(rel) + "/")] if "/" in rel else []
                specs |= set(folder)
                whole = whole or ("" if folder else f)
        elif f.startswith("web-ui/tests/") or f.startswith(LANG):
            continue
        elif f.startswith(WEB):
            rel = f[len(WEB):]
            found = areas_of(f)
            if any(under(rel, s) for s in areas.WEB_SHARED) or not found:
                whole = whole or f
            else:
                picked |= found
        elif f.startswith("web-ui/"):
            whole = whole or f
        elif f.startswith(GOLDEN):
            groups.add(f[len(GOLDEN):].split("/")[0])
        elif f.startswith(SERVER):
            rel = f[len(SERVER):]
            if is_test(f) and not under(rel, "console/contract"):
                continue
            if under(rel, "faxprinter") or under(rel, "cmd") and not under(rel, "cmd/devseed"):
                continue  # programs of their own, no part of the server
            server = True
            found = areas_of(f)
            # A route's or a domain's package shows on its area's pages; a file
            # of the shared call packages only through the areas its words name
            behind |= found or set()
            if found and not any(under(rel, s) for s in areas.CALL_SHARED):
                picked |= found
            if not found or any(under(rel, s) for s in areas.SERVER_SHARED):
                shared.append(f)
                all_groups = True
    if not (whole or specs or picked or shared or groups or server):
        return [], [], "no file here shows in the console or the API"
    for a in behind:
        groups |= set(areas.AREAS[a]["contract"])
    for a in picked:
        for b in areas.AREAS[a]["browser"]:
            specs |= {s for s in every if under(s, b)}
    if whole:
        specs = set(every)
    known = areas.CORE_BROWSER + areas.SHARED_BROWSER + [b for t in areas.AREAS.values() for b in t["browser"]]
    specs |= {s for s in every if s in areas.CORE_BROWSER or not any(under(s, b) for b in known)}
    slow = seconds["browser"]
    parts = [{"part": str(i), "specs": " ".join(sorted("e2e/" + s for s in things))}
             for i, things in enumerate(split([(slow.get(s, 15), s) for s in sorted(specs)], BROWSER_PART, 4), 1)]
    if whole:
        why = "every spec: %s is part of every page" % whole if not everything else "every spec"
    else:
        why = "sign-in, the frame and one call"
        if picked or len(specs) > len(areas.CORE_BROWSER):
            why += "; %d specs of %s" % (len(specs - set(areas.CORE_BROWSER)), listed(sorted(picked)) or "the changed files")
    if server:
        cases = os.path.join(root, GOLDEN)
        groups |= set(os.listdir(cases)) - {g for t in areas.AREAS.values() for g in t["contract"]}
    if not server and not groups and not all_groups:
        return parts, None, why
    return parts, "all" if all_groups else sorted(groups), why


def contract_reason(groups):
    if groups is None:
        return "not run, the server did not change"
    if groups == "all":
        return "every route and role, every case: a part below all routes changed"
    if groups:
        return "every route and role; the cases of " + listed(groups, 12)
    return "every route and role (28 s); no group of cases belongs to these files"


@functools.lru_cache(maxsize=None)
def named_by(root, test):
    """The paths outside web-ui a web unit test names: a bare tree, or the
    start of a path that may go on in a variable."""
    text = dict(web_texts(root, "web-ui/tests"))[test]
    return {m.rstrip("/") for m in
            re.findall(r"['\"`](?:\.\./)*((?:neopbx-server|apps|docs|design)(?:/[^'\"`$*]*)?)['\"`$*]", text)}


def web_tests(files, root):
    """The web unit tests to run: "all", or the ones that read one of the
    changed files outside web-ui, or [] for none."""
    if any(f.startswith("web-ui/") for f in files):
        return "all"
    trees = {f.split("/")[0] for f in files}
    out = []
    for path, _ in web_texts(root, "web-ui/tests"):
        if path.endswith(".test.ts") and any(n in trees or any(f.startswith(n) for f in files) for n in named_by(root, path)):
            out.append(path[len("web-ui/"):])
    return sorted(out)


def make(files, root=".", keys=(), diff="", everything=False):
    files = [f for f in files if f]
    source, seconds = source_of(root), load_seconds()
    sql = sql_files(diff)
    go, go_why = go_plan(files, source, seconds, sql, everything)
    calls, calls_why = calls_plan(files, root, seconds, everything)
    screens, contract, screens_why = screens_plan(files, root, seconds, keys, everything)
    if screens:
        # "none": no run; "": every route and role without a group of cases
        screens[0]["contract"] = "none" if contract is None else contract if contract == "all" else " ".join(contract)
        screens[0]["first"] = True
        for s in screens[1:]:
            s["contract"], s["first"] = "none", False
    return {
        "go": go, "calls": calls, "screens": screens, "web": web_tests(files, root),
        "why": {"go-changed": go_why, "calls-changed": calls_why,
                "screens-changed": screens_why + ("; contract: " + contract_reason(contract) if screens else "")},
    }


def git_diff(base, paths=("neopbx-server/*.go",), around=6):
    r = subprocess.run(["git", "diff", "-U%d" % around, base, "HEAD", "--", *paths],
                       capture_output=True, text=True, encoding="utf-8", errors="replace")
    return r.stdout


def main(argv):
    if argv[:1] == ["farm"]:
        i, n = (int(x) for x in argv[1].split("/"))
        root = os.path.normpath(os.path.join(HERE, "..", ".."))
        print(json.dumps(farm_parts(root, load_seconds(), n)[i - 1]))
        return 0
    ap = argparse.ArgumentParser()
    ap.add_argument("--base-rev")
    args = ap.parse_args(argv)
    files = sys.stdin.read().split("\n")
    keys = ()
    if args.base_rev:
        import jobs
        keys = jobs.from_git(args.base_rev, [f for f in files if f])[1] or ()
    print(json.dumps(make(files, ".", keys, git_diff(args.base_rev) if args.base_rev else "")))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
