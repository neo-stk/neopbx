#!/usr/bin/env python3
"""Keeps the issue "Tests that fail by chance": one line per test that failed
and passed when it was repeated in the same job, with how often and the last
run. .github/workflows/chance.yml runs it after every run of CI, on main's
own copy of this file.

  chance_list.py <folder> [--dry-run]     folder: the artifacts chance-* of
                                          one run, one folder each

The records come out of a pull request's run, so they are data and never
trusted: a record that does not have the form of again.py is dropped, names
lose what could be more than text on GitHub, and a run adds MOST at most.

The list also holds what used 80 % of its time limit (limits.py, again.py).

A test that guards emergency calls, permissions, hidden numbers, the consent to
a recording or whose certificates are trusted is also listed when its second
try failed, and its first failure's log goes into a comment. Not when more than
BROKEN tests of the run failed twice: then the branch is broken, such as by a
migration with a wrong number, and nothing of it is chance.

Environment: GH_REPO, RUN_URL, RUN_WHAT (the branch or "main"), GH_TOKEN with
issues: write, TODAY (for the tests).
"""

import datetime
import json
import os
import re
import subprocess
import sys

TITLE = "Tests that fail by chance"
MOST = 40
# More tests than this that failed twice in one run are a branch that is broken
BROKEN = 5
KEEP = 150
START, END = "<!-- chance:start", "chance:end -->"
INTRO = """A test is here because it failed and then passed when the same job repeated it, on the same commit. The run was green. Each line is a fault in the test or in the product: docs/flaky-tests.md says how to find it. Whoever fixed one takes its line out by ticking it.

A line that begins with "Time limit" is a job or a package that used 80 % of its limit or more: split it (.github/ci/seconds.py), shorten it or raise the limit before it is cut off.

Tests that guard emergency calls, permissions, hidden numbers, recording consent or whose certificates are trusted are marked, and the log of each first failure is in a comment.
"""


def clean(text, most=220):
    """A name as plain text in a table cell: no markup, no mention, no link."""
    text = re.sub(r"[\x00-\x1f\x7f`<>|\[\]\\@#*_~!]", lambda m: {"_": "_", "[": "(", "]": ")"}.get(m.group(0), " "), text)
    text = re.sub(r"https?://", "", text)
    return re.sub(r"\s+", " ", text).strip()[:most]


def clean_log(text, most=5000):
    """A log for a code block: nothing in it can close the block."""
    text = re.sub(r"[\x00-\x08\x0b-\x1f\x7f]", "", re.sub(r"\x1b\[[0-9;]*m", "", text))
    return text.replace("```", "'''")[-most:]


def read(folder):
    out = []
    for base, _, files in sorted(os.walk(folder)):
        for name in sorted(files):
            path = os.path.join(base, name)
            if not name.endswith(".json") or os.path.getsize(path) > 64000 or os.path.islink(path):
                continue
            try:
                with open(path, encoding="utf-8") as f:
                    r = json.load(f)
            except (ValueError, OSError):
                continue
            if isinstance(r, dict) and r.get("kind") == "limit" and isinstance(r.get("test"), str) and all(
                    isinstance(r.get(k), int) and 0 < r[k] < 10**6 for k in ("took", "limit")):
                out.append({"test": "Time limit: " + clean(r["test"]), "second": "passed", "guard": False, "log": "",
                            "note": "took %d of its %d seconds" % (r["took"], r["limit"])})
                continue
            if not (isinstance(r, dict) and isinstance(r.get("test"), str) and r.get("second") in ("passed", "failed")):
                continue
            test = clean(r["test"])
            if test:
                out.append({"test": test, "second": r["second"], "guard": r.get("guard") is True,
                            "log": clean_log(r["log"]) if isinstance(r.get("log"), str) else ""})
    if sum(r["second"] == "failed" for r in out) > BROKEN:
        out = [r for r in out if r["second"] != "failed"]
    return out[:MOST]


def state_of(body):
    """The list an issue's body holds, without the lines people ticked."""
    m = re.search(re.escape(START) + r"\n(.*?)\n" + re.escape(END), body or "", re.S)
    if not m:
        return {}
    try:
        tests = json.loads(m.group(1))
    except ValueError:
        return {}
    done = {t.strip() for t in re.findall(r"^- \[[xX]\] `([^`]+)`", body, re.M)}
    return {t: v for t, v in tests.items() if t not in done}


def merged(state, records, url, today):
    """The list with one run's records in it: a test counts once a run."""
    state = {t: dict(v) for t, v in state.items()}
    for r in records:
        if r["second"] == "failed" and not r["guard"]:
            continue  # it failed twice: the run is red and says so
        t = state.setdefault(r["test"], {"count": 0, "first": today, "guard": r["guard"]})
        if t.get("run") != url:
            t["count"] += 1
        t.update(run=url, last=today, guard=t.get("guard") or r["guard"])
        if r.get("note"):
            t["note"] = r["note"]
    newest = sorted(state.items(), key=lambda i: (i[1]["last"], i[1]["count"]), reverse=True)[:KEEP]
    return dict(newest)


def body_of(state):
    lines = [INTRO]
    for test, t in sorted(state.items(), key=lambda i: (-i[1]["count"], i[0])):
        times = "once" if t["count"] == 1 else "%d times" % t["count"]
        lines.append("- [ ] `%s`: %s since %s, last on %s in [this run](%s)%s" % (
            test, times, t["first"], t["last"], t["run"], ", **a guard**" if t.get("guard") else ", " + t["note"] if t.get("note") else ""))
    # "--" would end the comment early
    data = json.dumps(state, sort_keys=True).replace("--", "\\u002d\\u002d")
    return "\n".join(lines) + "\n\n%s\n%s\n%s\n" % (START, data, END)


def comments_of(records, url, what):
    return ["`%s` failed on %s and %s on the second try in [this run](%s). It guards emergency calls, permissions, "
            "hidden numbers, recording consent or whose certificates are trusted, so its first failure is kept here:\n\n```\n%s\n```" % (
                r["test"], clean(what, 80), r["second"], url, r["log"] or "(no log)")
            for r in records if r["guard"]]


def gh(*args, **kw):
    return subprocess.run(["gh", *args], check=True, capture_output=True, text=True, **kw).stdout


def main(argv):
    records = read(argv[0])
    url, what = os.environ["RUN_URL"], os.environ.get("RUN_WHAT", "")
    today = os.environ.get("TODAY") or datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")
    if not records:
        print("No test was repeated in this run.")
        return 0
    dry = "--dry-run" in argv
    found = [] if dry else [i for i in json.loads(gh(
        "issue", "list", "--state", "open", "--search", '"%s" in:title' % TITLE, "--limit", "20",
        "--json", "number,title,body,author")) if i["title"] == TITLE and i["author"].get("is_bot")]
    state = merged(state_of(found[0]["body"]) if found else {}, records, url, today)
    comments = comments_of(records, url, what)
    if dry:
        print(body_of(state) + "\n---\n" + "\n---\n".join(comments))
        return 0
    if not state:
        return 0
    if found:
        number = str(found[0]["number"])
        gh("issue", "edit", number, "--body-file", "-", input=body_of(state))
    else:
        number = gh("issue", "create", "--title", TITLE, "--body-file", "-", input=body_of(state)).strip().split("/")[-1]
    for c in comments:
        gh("issue", "comment", number, "--body-file", "-", input=c)
    print("%d tests in issue #%s" % (len(state), number))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
