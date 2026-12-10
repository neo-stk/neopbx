#!/usr/bin/env python3
"""Which jobs of ci.yml a pull request runs, from the files it changes.

A job runs when a changed file matches one of its patterns, or when a
changed file is shared (SHARED) or known to no rule at all: then every job
runs, but for the jobs marked "!", which run for their own paths alone. A
push to main (a merge) runs ON_MAIN, and the jobs of ON_MAIN_IF whose paths
the merged commits touch; the nightly run and a run by hand run every job. "CI passed" fails when a job this script names did not
succeed (.github/ci/passed.py), so a skipped job can only be one no rule
asked for.

A pattern is a path; "/**" at its end takes everything under it, and "*"
stands for any part of a path.

  jobs.py [--event <name>] < changed-files     one job id per line
  jobs.py --table                              the table in ci.yml's head
"""

import argparse
import fnmatch
import glob
import os
import re
import sys

# Every job runs when one of these changes: the workflows and their tools,
# the test stack, the images and the files every part is made from.
SHARED = [
    ".github/**",
    "docker/**",
    "design/**",
    "neopbx-server/openapi/openapi.json",
    "neopbx-server/pbxcli/commands.json",
    "neopbx-server/console/static/files/lang/**",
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
# A job marked "!" runs for a change of the workflow when its own part
# changed (its block under jobs:, or what comes before jobs:), and for a
# change of an action it uses ("@own-ci" in its list, see own_ci_change)
OWN_CI = "@own-ci"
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
# generated file), in a few runners. The nightly run runs the rest.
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
        "apps/mobile/tool/ci_desktop_smoke.sh",
        "apps/mobile/tool/fake_server.dart",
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
    "web": [WEB],
    "calls": [SERVER],
    "browser-calls": [SERVER, WEB],
    "e2e": [SERVER, WEB],
    "install": [SERVER, WEB, INSTALL],
    "contract": [SERVER],
    "native-install": [SERVER, WEB, INSTALL],
    "vm-image": ["!", "appliance/**", INSTALL, "@vm-image", ".github/workflows/vm-image.yml"],
    "helm": [SERVER, WEB, "deploy/**"],
    "meetings": [SERVER, WEB],
    "apps": [SERVER, WEB, "apps/desktop/**", "apps/browser-extension/**"],
    "apps-macos": ["!", "apps/desktop/**", "web-ui/static/fonts/**", OWN_CI],
    "sbc": [SERVER, INSTALL],
    "mobile-call-engine": ["apps/mobile/packages/call_engine/**", "@calls"],
    "mobile-car-android": ["!", "apps/mobile/packages/car/**", ".github/emulator/**", OWN_CI],
    "mobile-car-ios": ["!", "apps/mobile/packages/car/**", OWN_CI],
    "desktop-calls": [SERVER, WEB, "apps/desktop/**"],
    "mobile-telecom-android": ["!", "apps/mobile/packages/telecom/**", ".github/emulator/**", OWN_CI],
    "mobile-telecom-ios": ["!", "apps/mobile/packages/telecom/**", OWN_CI],
    "mobile": [APP, "neopbx-server/console/contract/testdata/golden/cases/**", "@sign-in"],
    "mobile-ios": ["!", "@ios", OWN_CI],
    "mobile-calling-android": [APP, "@calls"],
    # The desktop app is the phone app on Windows, macOS and Linux: its calls
    # on Linux go through the server's calling stack like the emulator's.
    "desktop-app": [APP, "@calls"],
    "desktop-app-macos": ["!", "@macos", OWN_CI],
    # Its packages: when the packaging, a runner or the dependencies change;
    # every night with the rest.
    "desktop-packages": [
        "!",
        "apps/mobile/packaging/**",
        "apps/mobile/linux/**",
        "apps/mobile/windows/**",
        "apps/mobile/macos/**",
        "apps/mobile/pubspec.yaml",
        "apps/mobile/pubspec.lock",
        OWN_CI,
    ],
    "mobile-car-e2e-android": [APP, "@calls"],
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
        if p not in ("!", OWN_CI):
            out += GROUPS.get(p, [p])
    return out


WORKFLOW = ".github/workflows/ci.yml"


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


def own_ci_change(job, files, workflow):
    """Whether a change of the workflow or its actions concerns job: its block
    or the workflow's head changed, or an action it uses. workflow is the pair
    (base text, head text) of ci.yml, or None when unknown (then any change of
    the workflow concerns it)."""
    if WORKFLOW in files:
        if workflow is None:
            return True
        base_head, base_jobs = blocks(workflow[0])
        head_head, head_jobs = blocks(workflow[1])
        if base_head != head_head or base_jobs.get(job) != head_jobs.get(job):
            return True
    if workflow is None:
        used = None
    else:
        used = actions_used(blocks(workflow[1])[1].get(job, ""))
    for f in files:
        if f.startswith(".github/actions/"):
            name = f.split("/")[2]
            if used is None or name in used:
                return True
    return False


def own_paths_only(job):
    return JOBS[job][:1] == ["!"]


KNOWN = sorted({p for j in JOBS for p in patterns(j) if p != "**"} | set(SHARED) | set(DOCS_ONLY))


def matches(path, pattern):
    if pattern.endswith("/**"):
        pattern = pattern[:-2]
        if "*" not in pattern:
            return path.startswith(pattern)
        return fnmatch.fnmatchcase(path, pattern + "*")
    return fnmatch.fnmatchcase(path, pattern)


def jobs_for(files, event="pull_request", workflow=None):
    files = [f.strip() for f in files if f.strip()]
    if event == "push":
        # No list of the merged files: every job of ON_MAIN_IF
        return list(ON_MAIN) + [
            j for j, ps in ON_MAIN_IF.items() if not files or any(matches(f, p) for f in files for p in ps)
        ]
    if event != "pull_request" or not files:
        return list(JOBS)
    everything = any(
        any(matches(f, p) for p in SHARED) or not any(matches(f, p) for p in KNOWN) for f in files
    )
    return [
        j
        for j in JOBS
        if (everything and not own_paths_only(j))
        or any(matches(f, p) for f in files for p in patterns(j))
        or (OWN_CI in JOBS[j] and own_ci_change(j, files, workflow))
    ]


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
    out += _rows(OWN_CI, width, ["its own job in ci.yml", "the part before jobs:", "the actions it uses"])
    out.append("#")
    out.append("#   These run every job but the ones marked, and so does any path no")
    out.append("#   rule names:")
    out += _rows("", width, _names(SHARED))
    out.append("#   These run the repo checks alone:")
    out += _rows("", width, DOCS_ONLY)
    out.append("#   A merge to main runs:")
    out += _rows("", width, ON_MAIN)
    out.append("#   and, when the merged commits touch their paths:")
    for job, ps in ON_MAIN_IF.items():
        out += _rows(job, width, _names(ps))
    return out


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("--event", default="pull_request")
    ap.add_argument("--table", action="store_true")
    ap.add_argument("--base-workflow", help="ci.yml as the base of the change has it")
    args = ap.parse_args(argv)
    if args.table:
        print("\n".join(table()))
        return 0
    workflow = None
    if args.base_workflow:
        with open(args.base_workflow, encoding="utf-8") as f:
            base = f.read()
        with open(WORKFLOW, encoding="utf-8") as f:
            workflow = (base, f.read())
    for job in jobs_for(sys.stdin.read().splitlines(), args.event, workflow):
        print(job)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
