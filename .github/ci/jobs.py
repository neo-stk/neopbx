#!/usr/bin/env python3
"""Which jobs of ci.yml a run has, and why.

A pull request runs what its changes can break, and no more:

- PLANNED: three jobs whose content .github/ci/plan.py picks for the changed
  files (Go packages, calls through Asterisk, the console with its API), and
  the web unit tests.
- OWN: the jobs that install, package or build for another system, and the
  app's. They run in a pull request when a file of their own changes.
- FULL: the whole suites. The three planned jobs stand for them in a pull
  request; one runs there only when its own block of ci.yml changes.

A merge to main, the nightly run and a run by hand run every job of OWN and
FULL, whatever changed, but a merge leaves out the jobs of NIGHTLY and
NOT_ON_MERGE; a merge of nothing but documents runs as a pull request does. A
release waits for a run by hand (docs/updates.md). A change of a file no rule knows
(EVERYTHING) runs the planned jobs with every package, every spec and every
contract case. "CI passed" fails when a job this script names did not succeed
(.github/ci/passed.py), and prints for every other job why it did not run.

A pattern is a path; "/**" at its end takes everything under it, and "*"
stands for any part of a path.

  jobs.py [--event <name>] [--base-rev <rev>] < changed-files
                                               the outputs of the job changes
  jobs.py --table                              the table in ci.yml's head
"""

import argparse
import fnmatch
import functools
import glob
import json
import os
import re
import sys
import textwrap

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

SERVER = "neopbx-server/**"
WEB = "web-ui/**"
DOCS = "docs/**"
INSTALL = "install/**"
OPENAPI = "neopbx-server/openapi/openapi.json"
LANG = "neopbx-server/console/static/files/lang/"
APP_KEYS = "apps/mobile/l10n/keys.json"
# The server's number plans and every emergency form of every plan: the apps'
# and the web caller's tests build each form from them and fail when a client
# refuses or misses one, so a change to a plan runs them in its own pull
# request, never first on main
PLANS = "neopbx-server/numbering/countries/**"
FORMS = "neopbx-server/numbering/testdata/emergency_*.json"

# What every part is built with. A change here, or of a file no rule names,
# runs the planned jobs with everything in them.
EVERYTHING = ["neopbx-server/go.mod", "neopbx-server/go.sum", ".node-version", ".gitattributes", ".gitignore"]

# The jobs whose content .github/ci/plan.py picks, and what each one stands for
PLANNED = {
    "go-changed": "the Go tests of the packages the change is built into, and of the tests that read a changed file",
    "calls-changed": "calls through Asterisk: a core set of 38, and the tests of the areas that changed",
    "screens-changed": "the console in a browser and its API: sign-in, one call, and the areas that changed",
}
# The whole suites and the planned job that stands for each in a pull request
FULL = {
    "go": "go-changed",
    "go-foundation": "go-changed",
    "calls": "calls-changed",
    "browser-calls": "screens-changed",
    "e2e": "screens-changed",
    "contract": "screens-changed",
}

# The jobs that run in a pull request for their own files alone
OWN = {
    # The phone farm's self-tests five times in a row, the install scripts'
    # tests, the push relay
    "checks": ["neopbx-server/phonefarm/**", INSTALL, "appliance/**", "relay/**", "@image"],
    "asterisk": ["docker/asterisk/**", ".github/workflows/asterisk-build.yml"],
    # The web unit tests; also for the server's files they read (plan.py)
    "web": [WEB, PLANS, FORMS, "design/**"],
    "install": [INSTALL, "@image"],
    "native-install": [INSTALL, "docker/Dockerfile", "docker/fetch-sounds.sh", "@update"],
    "native-walk": [INSTALL, "@update"],
    "vm-image": ["appliance/**", INSTALL, "@update", ".github/workflows/vm-image.yml", ".github/actions/vm-image/**"],
    "helm": ["deploy/**", "@image"],
    "meetings": ["neopbx-server/meetings/**", "neopbx-server/meetingsfence/**", "neopbx-server/console/routes/meetings/**",
                 "web-ui/src/lib/meetings/**", "web-ui/src/routes/(meeting)/**", "web-ui/e2e/meetings/**"],
    # The desktop app in Electron and the browser extension
    "apps": ["apps/desktop/**", "apps/browser-extension/**", PLANS, FORMS],
    "apps-macos": ["apps/desktop/**", "web-ui/static/fonts/**"],
    # The fax printer on Windows and macOS: the desktop app, its printer
    # program, the fax routes it sends through and the sender it opens (#1909)
    "desktop-fax": ["apps/desktop/**", "@helper",
                    "neopbx-server/console/routes/fax/**", "web-ui/src/lib/caller/FaxSendSheet.svelte",
                    "web-ui/src/lib/caller/Sheet.svelte", "web-ui/src/lib/fax/printouts.svelte.ts",
                    "web-ui/src/lib/api/fax.ts", "web-ui/src/routes/(caller)/phone/fax/**"],
    "sbc": ["neopbx-server/sbc/**", "neopbx-server/sites/**", "neopbx-server/cmd/neopbx-sbc/**", "install/sbc/**"],
    "desktop-calls": ["apps/desktop/**"],
    # The phone app's unit, widget and golden tests: they read the server's
    # country plans, the contract's cases, the smart paste numbers, the
    # sign-in's vectors, the release key, and are built with the API client
    # and texts made from the server's files
    "mobile": ["apps/mobile/**", "neopbx-server/console/contract/testdata/golden/cases/**", PLANS, FORMS,
               "web-ui/tests/fixtures/smart-paste.json", "neopbx-server/console/appsession/testdata/**",
               "neopbx-server/updater/release-key.pub",
               "neopbx-server/cmd/releasesign/android-certificate.txt", OPENAPI, "design/**"],
    "mobile-call-engine": ["apps/mobile/packages/call_engine/**", PLANS, FORMS],
    "mobile-ios": ["@ios"],
    "mobile-calling-android": ["@android", "apps/mobile/integration_test/calling_test.dart",
                               "apps/mobile/tool/ci_android_calling.sh"],
    "mobile-car-android": ["apps/mobile/packages/car/**"],
    "mobile-car-ios": ["apps/mobile/packages/car/**"],
    "mobile-car-e2e-android": ["apps/mobile/packages/car/**", "apps/mobile/integration_test/car_test.dart",
                               "apps/mobile/tool/ci_android_car.sh"],
    "mobile-push-android": ["relay/**", "neopbx-server/mobilepush/**", "apps/mobile/integration_test/push_test.dart",
                            "apps/mobile/tool/ci_android_push.sh", "apps/mobile/tool/ci_android_fcm.py"],
    "mobile-telecom-android": ["apps/mobile/packages/telecom/**"],
    "mobile-telecom-ios": ["apps/mobile/packages/telecom/**"],
    # The phone app on a desktop. Its Linux part places calls and sends a fax
    # through Asterisk, so every change of the app runs it.
    "desktop-app": ["apps/mobile/**", "@helper"],
    "desktop-app-macos": ["@macos", "apps/mobile/lib/core/platform/network_route.dart",
                          "apps/mobile/lib/core/platform/desktop_connectivity.dart",
                          "apps/mobile/test/core/platform/desktop_connectivity_test.dart"],
    "desktop-packages": ["apps/mobile/linux/**", "apps/mobile/windows/**", "apps/mobile/tool/package_*",
                         "apps/mobile/tool/ci_desktop_packages.sh", "apps/mobile/tool/*fax_printer*",
                         "apps/mobile/tool/windows_*", "apps/mobile/tool/ci_desktop_smoke.sh",
                         "apps/mobile/tool/ci_desktop_standin_calls.sh", "apps/mobile/integration_test/desktop_standin_calls_test.dart",
                         "apps/mobile/packages/call_engine/tool/asterisk_test/standin*",
                         "@helper"],
    "sip-core-linux": ["apps/mobile/packages/sip_core/**", "neopbx-server/calls/sipcore/**"],
    "sip-core-macos": ["apps/mobile/packages/sip_core/**"],
    "sip-core-windows": ["apps/mobile/packages/sip_core/**"],
    "sip-core-windows-arm64": ["apps/mobile/packages/sip_core/**"],
    "sip-core-android": ["apps/mobile/packages/sip_core/**"],
    "sip-core-ios": ["apps/mobile/packages/sip_core/**"],
}
JOBS = list(PLANNED) + list(FULL) + list(OWN)

# A job with parts: the part, the runner it takes, and the files a pull
# request runs it for (None: whenever the job runs)
PARTS = {
    "mobile": [("checks", "ubuntu-latest", None), ("android", "ubuntu-latest", ["@android"])],
    # Built where the release is built (desktop-release.yml)
    "desktop-app": [("linux", "ubuntu-22.04", None),
                    ("windows", "windows-latest", ["@windows", "@helper"])],
}
# The native install: one system in a pull request, every one elsewhere
NATIVE_SYSTEMS = ["debian:12", "debian:13", "ubuntu:22.04", "ubuntu:24.04"]
NATIVE_ONE = ["debian:13"]

# The texts' files: the web unit tests read them, the plan finds the pages
# that show a changed text, and the phone app takes the keys of
# apps/mobile/l10n/keys.json and the server's error messages
SERVER_TEXTS = ("api_errors.", "server.")
# A .github file no job's block names (another workflow, the JavaScript
# allow list): the static checks, which every run has, read it
APPLE = [
    "apps/mobile/pubspec.yaml",
    "apps/mobile/pubspec.lock",
    "apps/mobile/packages/*/pubspec.yaml",
    "apps/mobile/packages/*/darwin/**",
]

# Jobs that only the nightly run and a run by hand run, never a pull request
# or a merge, each with the reason. A failed nightly run opens an issue.
NIGHTLY = {
    # The callee in the Electron app hears the caller quietly with its own
    # tone mixed in, one run in ten (#785); the app is being replaced by the
    # Flutter desktop app (job desktop-app).
    "desktop-calls": "#785",
}

# Jobs a merge to main leaves out: the pull request that touched them ran them,
# and they build nothing but the example app of the one package they belong to,
# so no other change breaks them. What comes from outside, a new Mac image or a
# downloaded package, shows in the nightly run, which opens an issue. All are
# macOS jobs: the organisation has 5 such runners, and these four took two
# thirds of the time a merge held them.
NOT_ON_MERGE = ["sip-core-macos", "sip-core-ios", "mobile-car-ios", "mobile-telecom-ios"]
AT_NIGHT = "a pull request that changes its package runs it, else the night and a run by hand"

# Files that decide nothing but what the static checks read
DOCS_ONLY = ["README.md", "CHANGELOG.md", "CONTRIBUTING.md", "TRADEMARKS.md", "NOTICE.md", "LICENSE",
             "THIRD_PARTY_NOTICES.md", "VERSION"]

# Files that name the version of something built elsewhere: a change of those
# lines alone wakes no job of their folder. The tag follows the Asterisk recipe
# (docker/asterisk), whose own job runs it on four systems while the static
# checks compare the tag; main installs it.
FOLLOWS = {
    "install/compose.yml": r"\$\{ASTERISK_TAG:-",
    "deploy/helm/neopbx/values.yaml": r"^\s*tag: \"[0-9.]+-[0-9a-f]{12}\"$",
    "apps/mobile/pubspec.yaml": r"^version: ",
}


def followers(diff):
    """The files of FOLLOWS of which a git diff changes no other line."""
    lines, current = {}, None
    for line in diff.split("\n"):
        if line.startswith("+++ b/"):
            current = lines.setdefault(line[6:], [])
        elif line.startswith(("+", "-")) and not line.startswith(("+++", "---")) and current is not None:
            current.append(line[1:])
    return {f for f, changed in lines.items() if f in FOLLOWS and changed and all(re.search(FOLLOWS[f], c) for c in changed)}


# A name that starts with "@" stands for a group of patterns
GROUPS = {
    # The server's image
    "@image": ["docker/Dockerfile", "docker/Dockerfile.dockerignore", "docker/entrypoint.sh", "docker/healthcheck.sh",
               "docker/fetch-sounds.sh", "docker/whisper/**"],
    # The server's own update, which the installs and the VM image run
    "@update": [
        "neopbx-server/updater/**",
        "neopbx-server/dbupdate/**",
        "neopbx-server/serve_update.go",
        "neopbx-server/cmd/releasesign/**",
        "neopbx-server/subcommands_appliance*.go",
        "neopbx-server/subcommands_update*.go",
        "neopbx-server/console/routes/sysadmin/updates.go",
    ],
    # The desktop apps' helper program and what it is built from: the fax
    # printer, and on Windows the folders and files only the account may read
    "@helper": [
        "neopbx-server/cmd/neopbx-fax-printer/**",
        "neopbx-server/faxprinter/**",
        "neopbx-server/ipp/**",
        "neopbx-server/winfiles/**",
        "neopbx-server/fax/ccitt/**",
        "neopbx-server/fax/document/**",
    ],
    # What is different on Windows in the phone app, and the tests its job runs there
    "@windows": [
        "apps/mobile/windows/**",
        "apps/mobile/packages/*/windows/**",
        "apps/mobile/pubspec.yaml",
        "apps/mobile/pubspec.lock",
        "apps/mobile/lib/core/api/app_session.dart",
        "apps/mobile/lib/core/logging/**",
        "apps/mobile/lib/core/platform/**",
        "apps/mobile/lib/features/desktop/**",
        "apps/mobile/integration_test/desktop_smoke_test.dart",
        "apps/mobile/test/core/api/app_session_test.dart",
        "apps/mobile/test/core/platform/desktop_connectivity_test.dart",
        "apps/mobile/test/core/platform/windows_registry_test.dart",
        "apps/mobile/test/features/desktop/update*",
        "apps/mobile/test/features/desktop/windows*",
        "apps/mobile/tool/ci_desktop_smoke.sh",
        "apps/mobile/tool/fake_server.dart",
        "apps/mobile/tool/fax_printer.sh",
        "apps/mobile/tool/src/**",
    ],
    "@ios": ["apps/mobile/ios/**", "apps/mobile/packages/*/ios/**"] + APPLE,
    "@macos": [
        "apps/mobile/macos/**",
        "apps/mobile/packages/*/macos/**",
        "apps/mobile/integration_test/desktop_smoke_test.dart",
        "apps/mobile/test/core/api/app_session_test.dart",
        "apps/mobile/test/features/desktop/update*",
        "apps/mobile/tool/ci_desktop_packages.sh",
        "apps/mobile/tool/ci_desktop_smoke.sh",
        "apps/mobile/tool/package_macos.sh",
        "apps/mobile/tool/ci_desktop_sound_macos.sh",
        "apps/mobile/tool/ci_sound_heard.py",
        "apps/mobile/integration_test/desktop_sound_test.dart",
        "apps/mobile/tool/ci_desktop_standin_calls.sh",
        "apps/mobile/integration_test/desktop_standin_calls_test.dart",
        "apps/mobile/packages/call_engine/tool/asterisk_test/standin*",
        "apps/mobile/tool/mac_*",
    ]
    + APPLE,
    "@android": [
        "apps/mobile/android/**",
        "apps/mobile/packages/*/android/**",
        "apps/mobile/pubspec.yaml",
        "apps/mobile/pubspec.lock",
        "apps/mobile/integration_test/sign_in_test.dart",
        "apps/mobile/test_driver/**",
        "apps/mobile/tool/ci_android_fcm.py",
        "apps/mobile/tool/check_android_direct.sh",
    ],
}


def expand(ps):
    out = []
    for p in ps:
        out += GROUPS.get(p, [p])
    return out


def patterns(job):
    return expand(OWN.get(job, []))


WORKFLOW = ".github/workflows/ci.yml"
STATIC = ".github/workflows/static.yml"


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
    """The jobs a change of the file path under .github concerns, as {job:
    why}, and whether it concerns every job. workflow is the pair (base text,
    head text) of ci.yml, or None: then the head is read from root."""
    if path.startswith(".github/ci/"):
        # What picks and runs the tests: tried with everything in the plan
        return {}, True
    if workflow is None:
        try:
            with open(os.path.join(root, WORKFLOW), encoding="utf-8") as f:
                workflow = (None, f.read())
        except OSError:
            workflow = (None, None)
    if workflow[1] is None or (path == WORKFLOW and workflow[0] is None):
        return {}, True
    head_head, head_jobs = blocks(workflow[1])
    if path == WORKFLOW:
        base_head, base_jobs = blocks(workflow[0])
        # The part before jobs: (triggers, permissions, concurrency) and the
        # job that picks the jobs concern every job
        everything = base_head != head_head or base_jobs.get("changes") != head_jobs.get("changes")
        return {j: "its block of ci.yml changed" for j in JOBS if base_jobs.get(j) != head_jobs.get(j)}, everything
    name = path.split("/")[-1]
    parts = path.split("/")
    # The file, or a folder it is in (.github/test-stack names every
    # script in it: they call each other)
    names = {path} | {"/".join(parts[:i]) for i in range(2, len(parts))}
    names -= {".github/workflows", ".github/actions"}
    out = {}
    for j in JOBS:
        refs = references(head_jobs.get(j, ""), root)
        if path.startswith(".github/actions/"):
            uses = parts[2] in actions_used(head_jobs.get(j, ""), root) or path in refs
        else:
            uses = any(n in refs for n in names) or (len(parts) == 2 and "/" + name in refs)
        if uses:
            # In a pull request the planned job tries it for a whole suite
            out[FULL.get(j, j)] = "it uses " + path
    return out, any(j in PLANNED for j in out)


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
    with open(os.path.join(root, APP_KEYS), encoding="utf-8") as f:
        return set(json.load(f).values())


def app_shows(keys, root="."):
    """Whether the phone app takes one of the changed texts. keys is the set
    of changed keys, or None when unknown."""
    return keys is None or any(k.startswith(SERVER_TEXTS) for k in keys) or bool(keys & app_keys(root))


@functools.lru_cache(maxsize=None)
def known():
    return sorted({p for j in OWN for p in patterns(j)} | {SERVER, WEB, DOCS} | set(EVERYTHING) | set(DOCS_ONLY))


def matches(path, pattern):
    if pattern.endswith("/**"):
        pattern = pattern[:-2]
        if "*" not in pattern:
            return path.startswith(pattern)
        return fnmatch.fnmatchcase(path, pattern + "*")
    return fnmatch.fnmatchcase(path, pattern)


def whole(event):
    """Whether a run takes every job whatever changed."""
    return event != "pull_request"


def documents(files):
    """Whether nothing but documents changed."""
    return bool(files) and all(f.endswith(".md") or f in DOCS_ONLY or matches(f, DOCS) for f in files)


def pick(files, event="pull_request", workflow=None, keys=None, root=".", diff="", follow=()):
    """What a run has: {jobs: {job: why}, skipped: {job: why}, plan, ...}."""
    files = [f.strip() for f in files if f.strip()]
    if event == "push" and documents(files):
        event = "pull_request"
    if whole(event) or not files:
        why = {"push": "every merge runs the whole suite", "schedule": "every night runs everything",
               "workflow_dispatch": "a run by hand runs everything"}.get(event, "nobody knows what changed")
        run = {j: why for j in JOBS if j not in PLANNED and not (event == "push" and (j in NIGHTLY or j in NOT_ON_MERGE))}
        skipped = {j: "the whole suites run instead: " + ", ".join(f for f, p in FULL.items() if p == j) for j in PLANNED}
        if event == "push":
            skipped.update({j: "only at night and by hand (%s)" % why for j, why in NIGHTLY.items()})
            skipped.update({j: AT_NIGHT for j in NOT_ON_MERGE})
        return {"jobs": run, "skipped": skipped, "plan": None, "files": files, "whole": True}
    import plan as planner

    run, everything = {}, None
    for f in files:
        if f.startswith(".github/"):
            mine, every = github_jobs(f, workflow, root)
            for j, why in mine.items():
                run.setdefault(j, why)
            everything = everything or (f if every else None)
        elif any(matches(f, p) for p in EVERYTHING) or not any(matches(f, p) for p in known()):
            everything = everything or f
        for j in OWN if f not in follow else ():
            if any(matches(f, p) for p in patterns(j)):
                run.setdefault(j, f)
        if f.startswith(LANG) and app_shows(keys, root):
            run.setdefault("mobile", "a text the app shows changed")
    plan = planner.make(files, root, keys or (), diff, everything=bool(everything))
    parts = {"go-changed": plan["go"], "calls-changed": plan["calls"], "screens-changed": plan["screens"]}
    for j, content in parts.items():
        if content:
            run[j] = plan["why"][j]
        else:
            run.pop(j, None)
    if everything:
        run.setdefault("web", "%s concerns everything" % everything)
        plan["web"] = "all"
    if plan["web"] and "web" not in run:
        run["web"] = "%d of its tests read these files" % len(plan["web"])
    if "web" in run and not plan["web"]:
        plan["web"] = "all"
    for j in NIGHTLY:
        run.pop(j, None)
    skipped = {}
    for j in JOBS:
        if j in run:
            continue
        if j in PLANNED:
            skipped[j] = plan["why"][j]
        elif j in FULL:
            skipped[j] = "%s stands for it here; the whole suite runs on main" % FULL[j]
        elif j in NIGHTLY:
            skipped[j] = "only at night and by hand (%s)" % NIGHTLY[j]
        else:
            skipped[j] = "none of its own files changed; it runs %s" % (
                "at night and by hand" if j in NOT_ON_MERGE else "on main")
    return {"jobs": {j: run[j] for j in JOBS if j in run}, "skipped": skipped, "plan": plan, "files": files, "whole": False}


def jobs_for(files, event="pull_request", workflow=None, keys=None, root="."):
    return list(pick(files, event, workflow, keys, root)["jobs"])


def job_parts(job, picked):
    """The parts of a job with parts (PARTS) that this run has."""
    own_block = picked["jobs"].get(job, "").startswith(("its block", "it uses"))
    return [{"part": part, "os": system} for part, system, ps in PARTS[job]
            if picked["whole"] or own_block or ps is None or any(matches(f, p) for f in picked["files"] for p in expand(ps))]


# The organisation has 60 runners at once for all its repositories, 5 of them
# macOS, and GitHub's queue knows no priority: a full run that takes them all
# keeps a release waiting behind its tests. So outside a pull request the jobs
# of OWN share these lanes, one job of a lane at a time and in turn (ci.yml,
# concurrency), and of a job with parts one or two run at once (max-parallel).
# With the whole suites a full run then holds about 40 runners at its start and
# half of that after a quarter of an hour. The jobs of a lane take 30 to 40
# minutes together.
LANES = [
    ["vm-image", "meetings", "checks"],
    ["mobile-push-android", "install", "helm"],
    ["mobile-calling-android", "mobile-car-e2e-android", "asterisk", "sip-core-linux"],
    ["sip-core-android", "mobile-car-android", "mobile-telecom-android", "mobile-call-engine"],
    ["desktop-calls", "sip-core-windows"],
    ["sip-core-windows-arm64"],
    # Two of the five macOS runners stay free for a release's packages
    ["mobile-ios", "mobile-car-ios", "mobile-telecom-ios"],
    ["desktop-app-macos", "sip-core-macos"],
    ["sip-core-ios", "apps-macos"],
]


def lanes(everything):
    """{job: its lane}; in a pull request each job has its own."""
    of = {j: "lane-%d" % i for i, jobs in enumerate(LANES, 1) for j in jobs}
    return {j: of.get(j, j) if everything else j for j in OWN}


# The jobs that take the server built by the static checks (build), and those
# that place calls, which need the Asterisk image of this commit's recipe
BUILT = ["screens-changed", "desktop-calls", "contract", "e2e", "browser-calls", "meetings", "apps", "mobile", "desktop-app",
         "mobile-call-engine", "mobile-calling-android", "mobile-car-e2e-android", "mobile-push-android"]
ASTERISK = ["calls-changed", "screens-changed", "calls", "browser-calls", "install", "native-install", "vm-image", "helm",
            "desktop-app", "mobile-call-engine", "mobile-calling-android", "mobile-car-e2e-android",
            "mobile-push-android", "sip-core-linux", "desktop-calls"]


def outputs(picked):
    """The job's outputs, one name=JSON a line."""
    run, plan = picked["jobs"], picked["plan"] or {"go": [], "calls": [], "screens": [], "web": "all"}
    static = ["repo"]
    files = picked["files"]
    if picked["whole"] or any(matches(f, SERVER) for f in files) or "go-changed" in run:
        static.append("go")
    if picked["whole"] or "web" in run and plan["web"] == "all":
        static.append("web")
    if picked["whole"] or "mobile" in run:
        static.append("mobile")
    if any(j in run for j in BUILT):
        static.append("build")
    if "native-install" in run:
        static.append("native")
    out = {
        "jobs": list(run),
        "why": {"run": run, "skipped": picked["skipped"]},
        "static": static,
        "asterisk": any(j in run for j in ASTERISK),
        "lanes": lanes(picked["whole"]),
        "native_systems": NATIVE_SYSTEMS if picked["whole"] else NATIVE_ONE,
        "mobile_parts": job_parts("mobile", picked),
        "desktop_parts": job_parts("desktop-app", picked),
        "go": plan["go"], "calls": plan["calls"], "screens": plan["screens"],
        "web": "" if plan["web"] == "all" else " ".join(plan["web"]),
    }
    return "\n".join("%s=%s" % (k, v if isinstance(v, str) else json.dumps(v)) for k, v in out.items())


def summary(run, skipped, results=None):
    """The table people read: what runs, what does not, and why."""
    def cell(text):
        return str(text).replace("|", "\\|").replace("\n", " ")

    lines = ["| Job | Result | Why |", "| --- | --- | --- |"] if results else ["| Job | Why it runs |", "| --- | --- |"]
    for j, why in run.items():
        lines.append("| %s | %s%s |" % (j, results.get(j, "?") + " | " if results else "", cell(why)))
    lines += ["", "<details><summary>%d jobs do not run here</summary>" % len(skipped), "",
              "| Job | Why not |", "| --- | --- |"]
    lines += ["| %s | %s |" % (j, cell(why)) for j, why in skipped.items()]
    return "\n".join(lines + ["", "</details>", ""])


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
    out = ["#   In a pull request, with what .github/ci/plan.py picks:"]
    for job, what in PLANNED.items():
        lines = textwrap.wrap(what, 78 - width - 6)
        out += ["#   %-*s  %s" % (width, job if i == 0 else "", l) for i, l in enumerate(lines)]
    out += ["#", "#   In a pull request for changes under, and always elsewhere:"]
    for job in OWN:
        out += _rows(job, width, _names(OWN[job]) + (["only at night and by hand (%s)" % NIGHTLY[job]] if job in NIGHTLY else
                                                     ["not on a merge to main"] if job in NOT_ON_MERGE else []))
    out.append("#")
    for name, ps in GROUPS.items():
        out += _rows(name, width, _names(ps))
    out += ["#", "#   On main, at night and by hand; in a pull request only when its block",
            "#   of this file changes, else the job behind it stands for it:"]
    for job, by in FULL.items():
        out += _rows(job, width, [by])
    out += ["#", "#   These, and any file no rule names, run the first three with every",
            "#   package, spec and contract case:"]
    out += _rows("", width, _names(EVERYTHING) + [".github/ci"])
    return out


def from_git(rev, files):
    """ci.yml at rev and now, and the keys of the language files that changed
    since rev; None for what git cannot tell."""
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
    ap.add_argument("--base-rev", help="the commit the change is made on (git), to read what changed in detail")
    args = ap.parse_args(argv)
    if args.table:
        print("\n".join(table()))
        return 0
    files = [f.strip() for f in sys.stdin.read().splitlines() if f.strip()]
    workflow, keys, diff, follow = None, None, "", ()
    if args.base_rev:
        import plan as planner

        workflow, keys = from_git(args.base_rev, files)
        diff = planner.git_diff(args.base_rev)
        follow = followers(planner.git_diff(args.base_rev, list(FOLLOWS), 0))
    picked = pick(files, args.event, workflow, keys, diff=diff, follow=follow)
    print(outputs(picked))
    if os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as f:
            f.write("%d changed files\n\n%s" % (len(files), summary(picked["jobs"], picked["skipped"])))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
