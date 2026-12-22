#!/usr/bin/env python3
"""Which jobs of ci.yml a pull request runs, from the files it changes.

A job runs when a changed file matches one of its patterns, or when a
changed file is shared (SHARED) or known to no rule at all: then every job
runs, but for the jobs marked "!", which run for their own paths alone.
Three files most pull requests change have rules of their own instead of
the patterns: openapi.json (OPENAPI_JOBS), commands.json (COMMANDS_JOBS)
and the language files (LANG_JOBS, and APP_JOBS for the texts the apps
take). A file under .github runs the jobs whose block in ci.yml, or an
action they use, names it (github_jobs). A push to main (a merge) runs
ON_MAIN, and the jobs of ON_MAIN_IF whose paths the merged commits touch;
the nightly run and a run by hand run every job. "CI passed" fails when a
job this script names did not succeed (.github/ci/passed.py), so a skipped
job can only be one no rule asked for.

A pattern is a path; "/**" at its end takes everything under it, and "*"
stands for any part of a path.

  jobs.py [--event <name>] [--base-rev <rev>] < changed-files
                                               one job id per line; with the
                                               base, a change of ci.yml or of
                                               the texts is read in detail
  jobs.py --table                              the table in ci.yml's head
"""

import argparse
import fnmatch
import glob
import os
import re
import sys

# Every job runs when one of these changes: the images, the design tokens,
# the server's modules and the files every part is built with.
SHARED = [
    "docker/**",
    "design/**",
    "neopbx-server/go.mod",
    "neopbx-server/go.sum",
    "VERSION",
    ".node-version",
    ".gitattributes",
    ".gitignore",
]

SERVER = "neopbx-server/**"
WEB = "web-ui/**"
DOCS = "docs/**"
INSTALL = "install/**"
APP = "apps/mobile/**"
OPENAPI = "neopbx-server/openapi/openapi.json"
COMMANDS = "neopbx-server/pbxcli/commands.json"
LANG = "neopbx-server/console/static/files/lang/"
APP_KEYS = "apps/mobile/l10n/keys.json"
# The server's number plans: the apps' and the web caller's tests build
# every emergency form from them and fail when a client refuses or misses
# one, so a change to a plan runs them in its own pull request.
PLANS = "neopbx-server/numbering/countries/**"
# Every emergency form of every plan and how the server reads dialled
# strings (emergency_forms.json, emergency_readings.json): the clients' tests
# read both
FORMS = "neopbx-server/numbering/testdata/emergency_*.json"
# Server parts a pull request tests where they are read. The jobs that
# install, package or start the whole server (the docker and native
# installs, the chart, the meetings, the Electron app and extension, the web
# caller, the gateway) prove nothing about them that the jobs left do not,
# so for these paths they run after the merge (ON_MAIN_IF) and at night.
# - The phone provisioning: the Go tests, the contract, the browser tests of
#   the phones pages, the calls suite (its phone farm is provisioned) and the
#   gateway (it serves provisioning and builds the package) still run.
# - The provider templates: the Go tests, the contract, the web unit tests,
#   the browser tests and the calls suite (it makes a trunk from the generic
#   template) still run; the gateway does not read them.
LEAVES = {
    "neopbx-server/provisioning/**": ["install", "native-install", "helm", "meetings", "apps", "browser-calls"],
    "neopbx-server/providers/templates/**": [
        "install", "native-install", "helm", "meetings", "apps", "browser-calls", "sbc",
    ],
}
# The native install runs on one system for a change of the server or the
# web app: the binary and the console are the same on every system, and what
# differs between them (the packages, the service, Asterisk's build) has its
# own paths (NATIVE_ALL, the shared files, ci.yml). A merge, the nightly run
# and a run by hand install on every system.
NATIVE_SYSTEMS = ["debian:12", "debian:13", "ubuntu:22.04", "ubuntu:24.04"]
NATIVE_ONE = ["debian:13"]
NATIVE_ALL = ["install/**", "appliance/**", "deploy/**", ".github/**"]

# openapi.json describes the API; the server serves it as it is and checks
# nothing against it at run time. It is read by the repo checks (merge check),
# the Go tests (the API description tests of the console and the call flows),
# the contract suite (every answer against its schema), the web unit tests
# (their fixtures against the schemas) and the phone app (its API client,
# checked and built in "mobile"; the other app jobs build the same client
# and test the server's behaviour, which has its own paths).
OPENAPI_JOBS = ["checks", "go", "go-foundation", "contract", "web", "mobile"]
# commands.json is the command line's and MCP's table: the repo checks, the
# Go tests (pbxcli, the command reference in docs, the console's command and
# MCP tests) read it. No other job runs the command line.
COMMANDS_JOBS = ["checks", "go", "go-foundation"]
# The language files: every job that shows or asserts the console's texts
# (the web checks and unit tests, the browser tests, the web caller, the
# meetings, the Electron app and extension, the desktop calls), the Go tests
# (mails, the i18n check) and the contract suite (error messages).
LANG_JOBS = [
    "checks", "go", "go-foundation", "web", "browser-calls", "e2e", "contract",
    "meetings", "apps", "desktop-calls",
]
# The phone app's jobs, which take only the keys of apps/mobile/l10n/keys.json
# and show the server's error messages (api_errors, server): a change of other
# texts cannot reach them.
APP_JOBS = [
    "mobile", "mobile-calling-android", "mobile-car-e2e-android", "mobile-push-android", "desktop-app",
    "desktop-packages",
]
SERVER_TEXTS = ("api_errors.", "server.")
# A .github file no job's block names (another workflow, the JavaScript
# allow list): the repo checks, which run the repository tool's tests that
# read the workflows and the allow list
GITHUB_FALLBACK = ["checks"]
# What an app's build for iOS or macOS takes beyond the Dart code: Flutter's
# version and the plugins (pubspec), the plugins' native code
APPLE = [
    "apps/mobile/pubspec.yaml",
    "apps/mobile/pubspec.lock",
    "apps/mobile/packages/*/pubspec.yaml",
    "apps/mobile/packages/*/darwin/**",
]

# A merge to main runs these: what breaks when two pull requests that passed
# alone meet (a route or a setting next to another one, a name both use, a
# generated file), in a few runners. ON_MAIN_IF adds the jobs for what the
# merged commits touch; the nightly run runs the rest.
ON_MAIN = ["checks", "go", "web", "contract"]

# The jobs on Apple's runners, of which GitHub gives a pull request far fewer
# than of Linux ones, build only what their Linux, Android and Windows twins
# cannot prove: the native code and settings of iOS and macOS. A pull request
# runs them for that alone ("!" in JOBS); a change to the app's Dart code, to
# the files it is generated from or to the server runs them on main after the
# merge (here) and in the nightly run, whose failures open an issue.
ON_MAIN_IF = {
    "mobile-ios": [APP, "design/**", "neopbx-server/openapi/openapi.json",
                   "neopbx-server/console/static/files/lang/**"],
    "desktop-app-macos": [APP, "design/**", "neopbx-server/openapi/openapi.json",
                          "neopbx-server/console/static/files/lang/**"],
    "apps-macos": ["apps/desktop/**", WEB],
    # The telecom package's Swift tests (RunnerTests) run only here and in
    # its pull request; a merge that skipped its pull request's run (#2070)
    # still runs them
    "mobile-telecom-ios": ["apps/mobile/packages/telecom/**"],
    # The phone app's checks (format, analyzer, unit and golden tests, its
    # checks part alone on main) for what its pull request rule names and the
    # files its client and texts are made from: two pull requests that were
    # each green can meet in a test of the app (#1239 and #1265)
    "mobile": ["@job:mobile", OPENAPI, LANG + "**", "design/**"],
    # The jobs a pull request leaves out for the server parts of LEAVES, and
    # the native install on every system (a pull request installs on one)
    "install": list(LEAVES),
    "native-install": [SERVER, WEB],
    "helm": list(LEAVES),
    "meetings": list(LEAVES),
    "apps": list(LEAVES),
    "browser-calls": list(LEAVES),
    "sbc": ["neopbx-server/providers/templates/**"],
    # The call farm, the Go tests on PostgreSQL and the browser tests with
    # seeded data: pull requests merge without waiting for their checks, and
    # two of them can meet in a call path, a query or a page
    "calls": [SERVER],
    "go-foundation": [SERVER],
    "e2e": [SERVER, WEB],
}

# Jobs that only the nightly run and a run by hand run, never a pull request
# or a merge, each with the reason. A failed nightly run opens an issue.
NIGHTLY = {
    # The callee in the Electron app hears the caller quietly with its own
    # tone mixed in, one run in ten (#785); the app is being replaced by the
    # Flutter desktop app (job desktop-app). Until it is gone, a pull request
    # does not wait for this check.
    "desktop-calls": "#785",
}

# The paths of files no test reads: they run the repo checks alone.
DOCS_ONLY = [
    "README.md",
    "CHANGELOG.md",
    "CONTRIBUTING.md",
    "TRADEMARKS.md",
    "NOTICE.md",
    "LICENSE",
    "THIRD_PARTY_NOTICES.md",
]

# A name that starts with "@" stands for a group of patterns
GROUPS = {
    # Where the phone app's sign-in is served and checked: its own routes
    # (/api/app/sign-in, app sessions) and the browser's it shares
    # (/api/auth). The emulator test in "mobile" signs in through them.
    "@sign-in": [
        "neopbx-server/auth/**",
        "neopbx-server/console/authn/**",
        "neopbx-server/console/appsession/**",
        "neopbx-server/console/session/**",
        "neopbx-server/console/identity/**",
        "neopbx-server/console/passkeys/**",
        "neopbx-server/console/passwordlinks/**",
        "neopbx-server/console/allowfrom/**",
        "neopbx-server/console/routes/appsignin/**",
        "neopbx-server/console/routes/signin/**",
        "neopbx-server/console/routes/identity/**",
    ],
    "@vm-image": [
        "neopbx-server/updater/**",
        "neopbx-server/cmd/releasesign/**",
        "neopbx-server/subcommands_appliance.go",
        "neopbx-server/subcommands_update.go",
        "neopbx-server/console/routes/sysadmin/updates.go",
    ],
    "@ios": ["apps/mobile/ios/**", "apps/mobile/packages/*/ios/**"] + APPLE,
    "@macos": [
        "apps/mobile/macos/**",
        "apps/mobile/packages/*/macos/**",
        "apps/mobile/lib/core/platform/**",
        "apps/mobile/lib/features/desktop/**",
        "apps/mobile/integration_test/desktop_smoke_test.dart",
        "apps/mobile/integration_test/desktop_fax_printer_test.dart",
        "apps/mobile/tool/ci_desktop_smoke.sh",
        "apps/mobile/tool/fake_server.dart",
        "apps/mobile/tool/ci_desktop_packages.sh",
        "apps/mobile/tool/fax_printer.sh",
        "apps/mobile/tool/check_fax_printer.sh",
        "apps/mobile/tool/fax_printer_icon_48.png",
        "neopbx-server/faxprinter/**",
        "neopbx-server/cmd/neopbx-fax-printer/**",
        "apps/mobile/tool/package_macos.sh",
    ]
    + APPLE,
    "@calls": [
        "neopbx-server/calling/**",
        "neopbx-server/engine/**",
        "neopbx-server/console/sipws/**",
        "neopbx-server/console/handlers/**",
        "neopbx-server/asterisk/astconf/**",
        "neopbx-server/phonefarm/**",
    ],
}

# The job ids of ci.yml and what runs them. "checks" runs for every change.
# A job whose list starts with "!" runs for its own paths alone, not for
# shared files: the VM image (15 minutes with KVM) is built by a pull
# request that changes what it is made of, and every night.
JOBS = {
    "checks": ["**"],
    "go": [SERVER, WEB, DOCS, INSTALL],
    "go-foundation": [SERVER, WEB, DOCS],
    "asterisk": [],
    # The web unit tests read the server's sources and data beside their own:
    # the audit actions of the console's Go code, the permissions, the
    # provider templates, the phone catalog, the chat widget, the formats
    # and currencies the console is held to, and the texts the desktop app,
    # the extension and the phone app take
    "web": [
        WEB,
        "neopbx-server/console/**",
        "neopbx-server/auth/permissions.go",
        "neopbx-server/humanize/**",
        "neopbx-server/money/iso4217.go",
        "neopbx-server/providers/templates/**",
        "neopbx-server/provisioning/catalog.go",
        "neopbx-server/widget/assets/**",
        "apps/desktop/src/**",
        "apps/browser-extension/**",
        "apps/mobile/l10n/keys.json",
        PLANS,
        FORMS,
        # The countries the phone makers have tones for (phones.test.ts)
        "neopbx-server/provisioning/vendors/**",
    ],
    "calls": [SERVER],
    "browser-calls": [SERVER, WEB],
    "e2e": [SERVER, WEB],
    "install": [SERVER, WEB, INSTALL],
    "contract": [SERVER],
    "native-install": [SERVER, WEB, INSTALL],
    "vm-image": ["!", "appliance/**", INSTALL, "@vm-image", ".github/workflows/vm-image.yml", ".github/actions/vm-image/**"],
    "helm": [SERVER, WEB, "deploy/**"],
    "meetings": [SERVER, WEB],
    "apps": [SERVER, WEB, "apps/desktop/**", "apps/browser-extension/**"],
    "apps-macos": ["!", "apps/desktop/**", "web-ui/static/fonts/**"],
    "sbc": [SERVER, INSTALL],
    "mobile-call-engine": ["apps/mobile/packages/call_engine/**", "@calls", PLANS, FORMS],
    "mobile-car-android": ["!", "apps/mobile/packages/car/**"],
    "mobile-car-ios": ["!", "apps/mobile/packages/car/**"],
    "desktop-calls": [SERVER, WEB, "apps/desktop/**"],
    # The fax printer on Windows and macOS: the desktop app, its printer
    # program, the server's fax code and routes it sends through, and the
    # web caller's fax sender the app opens a printout in, with the sheet it
    # sits in (the apps job runs its Linux part, #1909)
    "desktop-fax": [
        "!",
        "apps/desktop/**",
        "neopbx-server/faxprinter/**",
        "neopbx-server/cmd/neopbx-fax-printer/**",
        "neopbx-server/fax/**",
        "neopbx-server/console/routes/fax/**",
        "web-ui/src/lib/caller/**",
        "web-ui/src/lib/fax/**",
        "web-ui/src/lib/api/fax*",
        "web-ui/src/routes/(caller)/phone/fax/**",
    ],
    "mobile-telecom-android": ["!", "apps/mobile/packages/telecom/**"],
    "mobile-telecom-ios": ["!", "apps/mobile/packages/telecom/**"],
    # The app's tests read the server's country plans (emergency forms) and
    # the console's number fixtures (smart paste) beside the golden cases,
    # and the desktop app's update check holds the server's release key
    "mobile": [
        APP,
        "neopbx-server/console/contract/testdata/golden/cases/**",
        PLANS,
        FORMS,
        "web-ui/tests/fixtures/smart-paste.json",
        "@sign-in",
        "neopbx-server/updater/release-key.pub",
    ],
    "mobile-ios": ["!", "@ios"],
    "mobile-calling-android": [APP, "@calls"],
    # The desktop app is the phone app on Windows, macOS and Linux: its calls
    # on Linux go through the server's calling stack like the emulator's.
    "desktop-app": [APP, "@calls", "neopbx-server/faxprinter/**", "neopbx-server/cmd/neopbx-fax-printer/**"],
    "desktop-app-macos": ["!", "@macos"],
    # The desktop app's packages for Linux: built, installed, started and
    # removed for every change of the app.
    "desktop-packages": [APP, "neopbx-server/faxprinter/**", "neopbx-server/cmd/neopbx-fax-printer/**"],
    "mobile-car-e2e-android": [APP, "@calls"],
    "sip-core-linux": ["apps/mobile/packages/sip_core/**", "neopbx-server/calls/**", "neopbx-server/phonefarm/**"],
    "sip-core-macos": ["!", "apps/mobile/packages/sip_core/**"],
    "sip-core-windows": ["!", "apps/mobile/packages/sip_core/**"],
    "sip-core-android": ["!", "apps/mobile/packages/sip_core/**"],
    "sip-core-ios": ["!", "apps/mobile/packages/sip_core/**"],
    "mobile-push-android": [
        APP,
        "relay/**",
        "neopbx-server/mobilepush/**",
        "neopbx-server/notifications/**",
        "neopbx-server/console/routes/mobilepush/**",
        "@calls",
    ],
}

# The areas every path of the repository falls in; a path in none of them
# is unknown and runs everything.
def patterns(job):
    out = []
    for p in JOBS[job]:
        if p != "!":
            out += GROUPS.get(p, [p])
    return out


WORKFLOW = ".github/workflows/ci.yml"
STATIC_PARTS = ["checks", "go", "web", "mobile"]


def blocks(text):
    """The workflow's part before jobs: without its comments, and each job's
    block under jobs:, by job id."""
    head, _, body = text.partition("\njobs:\n")
    head = "\n".join(l for l in head.split("\n") if l.strip() and not l.lstrip().startswith("#"))
    out, job = {}, None
    for line in body.split("\n"):
        m = re.match(r"^  ([A-Za-z0-9_-]+):\s*$", line)
        if m:
            job = m.group(1)
            out[job] = []
        elif job and (line.startswith("   ") or not line.strip()):
            out[job].append(line)
        elif line.startswith("  #"):
            continue
    return head, {j: "\n".join(ls).strip() for j, ls in out.items()}


def actions_used(text, root="."):
    """The local actions a text uses, and the ones those use in turn."""
    seen, todo = set(), set(re.findall(r"\./\.github/actions/([A-Za-z0-9_-]+)", text))
    while todo:
        name = todo.pop()
        if name in seen:
            continue
        seen.add(name)
        for f in glob.glob(os.path.join(root, ".github", "actions", name, "action.y*ml")):
            todo |= set(re.findall(r"\./\.github/actions/([A-Za-z0-9_-]+)", open(f, encoding="utf-8").read()))
    return seen


def references(block, root="."):
    """What a job's block names, with the texts of the actions it uses."""
    texts = [block]
    for name in actions_used(block, root):
        texts += [name and "./.github/actions/" + name]
        for f in glob.glob(os.path.join(root, ".github", "actions", name, "*")):
            if os.path.isfile(f):
                texts.append(open(f, encoding="utf-8", errors="replace").read())
    return "\n".join(texts)


def github_jobs(path, workflow, root="."):
    """The jobs a change of the file path under .github concerns. workflow is
    the pair (base text, head text) of ci.yml, or None: then the head is read
    from root, and a change of ci.yml itself runs every job but the VM image."""
    if path == ".github/workflows/static.yml":
        return STATIC_PARTS
    if workflow is None:
        try:
            with open(os.path.join(root, WORKFLOW), encoding="utf-8") as f:
                workflow = (None, f.read())
        except OSError:
            workflow = (None, None)
    if workflow[1] is None or (path == WORKFLOW and workflow[0] is None):
        return [j for j in JOBS if j != "vm-image"]
    head_head, head_jobs = blocks(workflow[1])
    if path == WORKFLOW:
        base_head, base_jobs = blocks(workflow[0])
        # The part before jobs: (triggers, permissions, concurrency) and the
        # job that picks the jobs concern every job
        if base_head != head_head or base_jobs.get("changes") != head_jobs.get("changes"):
            return [j for j in JOBS if j != "vm-image"]
        out = [j for j in JOBS if base_jobs.get(j) != head_jobs.get(j)]
        if base_jobs.get("static") != head_jobs.get("static"):
            out.extend(STATIC_PARTS)
        return out or ["checks"]
    name = path.split("/")[-1]
    parts = path.split("/")
    # The file, or a folder it is in (.github/test-stack names every
    # script in it: they call each other)
    names = {path} | {"/".join(parts[:i]) for i in range(2, len(parts))}
    names -= {".github/workflows", ".github/actions"}
    out = []
    for j in JOBS:
        refs = references(head_jobs.get(j, ""), root)
        if path.startswith(".github/actions/"):
            if parts[2] in actions_used(head_jobs.get(j, ""), root) or path in refs:
                out.append(j)
        elif any(n in refs for n in names) or (len(parts) == 2 and "/" + name in refs):
            out.append(j)
    return out or list(GITHUB_FALLBACK)


def flatten(tree, prefix=""):
    out = {}
    for k, v in (tree or {}).items():
        if not prefix and k == "meta":
            continue
        if isinstance(v, dict):
            out.update(flatten(v, prefix + k + "."))
        else:
            out[prefix + k] = v
    return out


def changed_keys(base, head):
    """The keys whose text differs between two language files (parsed)."""
    a, b = flatten(base), flatten(head)
    return {k for k in set(a) | set(b) if a.get(k) != b.get(k)}


def app_keys(root="."):
    import json
    with open(os.path.join(root, APP_KEYS), encoding="utf-8") as f:
        return set(json.load(f).values())


def lang_jobs(keys, root="."):
    """The jobs a change of the language files concerns. keys is the set of
    changed keys, or None when unknown."""
    out = list(LANG_JOBS)
    if keys is None or any(k.startswith(SERVER_TEXTS) for k in keys) or keys & app_keys(root):
        out += APP_JOBS
    return out


def on_main_patterns(job):
    """The paths of ON_MAIN_IF[job]; "@job:<id>" takes that job's patterns."""
    out = []
    for p in ON_MAIN_IF[job]:
        out += patterns(p[len("@job:"):]) if p.startswith("@job:") else [p]
    return out


def own_paths_only(job):
    return JOBS[job][:1] == ["!"]


KNOWN = sorted({p for j in JOBS for p in patterns(j) if p != "**"} | set(SHARED) | set(DOCS_ONLY))
# Read per file before the patterns (jobs_for)


def matches(path, pattern):
    if pattern.endswith("/**"):
        pattern = pattern[:-2]
        if "*" not in pattern:
            return path.startswith(pattern)
        return fnmatch.fnmatchcase(path, pattern + "*")
    return fnmatch.fnmatchcase(path, pattern)


def jobs_for(files, event="pull_request", workflow=None, keys=None, root="."):
    files = [f.strip() for f in files if f.strip()]
    if event == "push":
        # No list of the merged files: every job of ON_MAIN_IF
        return list(ON_MAIN) + [
            j for j in ON_MAIN_IF if not files or any(matches(f, p) for f in files for p in on_main_patterns(j))
        ]
    if event != "pull_request" or not files:
        return list(JOBS)
    picked = set()
    everything = False
    for f in files:
        if f.startswith(".github/"):
            picked.update(github_jobs(f, workflow, root))
            picked.update(j for j in JOBS if any(matches(f, p) for p in patterns(j)))
        elif f == OPENAPI:
            picked.update(OPENAPI_JOBS)
        elif f == COMMANDS:
            picked.update(COMMANDS_JOBS)
        elif f.startswith(LANG):
            picked.update(lang_jobs(keys, root))
        elif any(matches(f, p) for p in SHARED) or not any(matches(f, p) for p in KNOWN):
            everything = True
        else:
            later = next((js for leaf, js in LEAVES.items() if matches(f, leaf)), [])
            picked.update(
                j for j in JOBS if any(matches(f, p) for p in patterns(j) if not (p == SERVER and j in later))
            )
    return [
        j
        for j in JOBS
        if j not in NIGHTLY and (j in picked or j == "checks" or (everything and not own_paths_only(j)))
    ]


def native_systems(files, event="pull_request"):
    """The systems the native install runs on (NATIVE_SYSTEMS)."""
    files = [f.strip() for f in files if f.strip()]
    if event != "pull_request" or not files:
        return list(NATIVE_SYSTEMS)
    for f in files:
        if any(matches(f, p) for p in NATIVE_ALL + SHARED) or not any(matches(f, p) for p in KNOWN):
            return list(NATIVE_SYSTEMS)
    return list(NATIVE_ONE)


def _names(ps):
    return [p[:-3] if p.endswith("/**") else p for p in ps]


def _rows(label, width, words):
    """label, then the words joined by commas, wrapped at 78 columns."""
    rows, line = [], ""
    for i, w in enumerate(words):
        w += "," if i < len(words) - 1 else ""
        if line and len("#   %-*s  %s %s" % (width, "", line, w)) > 78:
            rows.append(line)
            line = w
        else:
            line = (line + " " + w).strip()
    rows.append(line)
    return ["#   %-*s  %s" % (width, label if i == 0 else "", r) for i, r in enumerate(rows)]


def table():
    """The lines of the table in ci.yml's head comment."""
    width = max(len(j) for j in JOBS)
    out = ["#   %-*s  %s" % (width, "job", "runs for changes under")]
    for job, ps in JOBS.items():
        words = ["every change"] if ps == ["**"] else (_names([p for p in ps if p != "!"]) or ["shared files only"])
        if ps[:1] == ["!"]:
            words.append("(not for shared files)")
        out += _rows(job, width, words)
    out.append("#")
    for name, ps in GROUPS.items():
        out += _rows(name, width, _names(ps))
    out.append("#")
    out += _rows("openapi.json", width, OPENAPI_JOBS)
    out += _rows("commands.json", width, COMMANDS_JOBS)
    out += _rows("lang/*.json", width, LANG_JOBS)
    pad = "#   %-*s  " % (width, "")
    out.append(pad + "and for a key of apps/mobile/l10n/keys.json, api_errors.*")
    out.append(pad + "or server.*:")
    out += _rows("", width, APP_JOBS)
    out.append("#   %-*s  %s" % (width, ".github", "the jobs whose block in ci.yml, or an action they"))
    out.append(pad + "use, names the file or its folder; for ci.yml the jobs")
    out.append(pad + "whose block changed, every job when the part before")
    out.append(pad + "jobs: or the job changes changed; the repo checks for")
    out.append(pad + "a file no job names")
    out.append("#")
    out.append("#   These run every job but the ones marked, and so does any path no")
    out.append("#   rule names:")
    out += _rows("", width, _names(SHARED))
    out.append("#   These run the repo checks alone:")
    out += _rows("", width, DOCS_ONLY)
    out.append("#   Only the nightly run and a run by hand run:")
    out += _rows("", width, ["%s (%s)" % (j, why) for j, why in NIGHTLY.items()])
    out.append("#   A merge to main runs:")
    out += _rows("", width, ON_MAIN)
    out.append("#   and, when the merged commits touch their paths:")
    for job, ps in ON_MAIN_IF.items():
        out += _rows(job, width, _names([("its pull request paths" if p.startswith("@job:") else p) for p in ps]))
    return out


def from_git(rev, files):
    """ci.yml at rev and now, and the keys of the language files that changed
    since rev; None for what git cannot tell."""
    import json
    import subprocess

    def at(path):
        r = subprocess.run(["git", "show", "%s:%s" % (rev, path)], capture_output=True, text=True)
        return r.stdout if r.returncode == 0 else None

    def now(path):
        try:
            with open(path, encoding="utf-8") as f:
                return f.read()
        except OSError:
            return None

    workflow = None
    base = at(WORKFLOW)
    if base is not None and now(WORKFLOW) is not None:
        workflow = (base, now(WORKFLOW))
    keys = set()
    try:
        for f in files:
            if f.startswith(LANG) and f.endswith(".json"):
                a, b = at(f), now(f)
                keys |= changed_keys(json.loads(a) if a else {}, json.loads(b) if b else {})
    except ValueError:
        keys = None
    return workflow, keys


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("--event", default="pull_request")
    ap.add_argument("--table", action="store_true")
    ap.add_argument("--native-systems", action="store_true", help="the systems of the native install, as JSON")
    ap.add_argument("--base-rev", help="the commit the change is made on (git), to read ci.yml and the texts as they were")
    args = ap.parse_args(argv)
    if args.table:
        print("\n".join(table()))
        return 0
    files = [f.strip() for f in sys.stdin.read().splitlines() if f.strip()]
    if args.native_systems:
        import json

        print(json.dumps(native_systems(files, args.event)))
        return 0
    workflow, keys = None, None
    if args.base_rev:
        workflow, keys = from_git(args.base_rev, files)
    for job in jobs_for(files, args.event, workflow, keys):
        print(job)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
