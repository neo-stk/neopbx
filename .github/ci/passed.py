#!/usr/bin/env python3
"""The verdict of "CI passed": fails when a job failed or was cancelled, and
when a job the changes job named (.github/ci/jobs.py) did not succeed, so a
job skipped by mistake cannot pass the run. Its summary says for every job
what came out, or why it did not run.

  NEEDS='${{ toJSON(needs) }}' passed.py
"""

import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import jobs  # noqa: E402


def read(changes, name, kind):
    try:
        value = json.loads((changes.get("outputs") or {}).get(name, ""))
    except ValueError:
        return None
    return value if isinstance(value, kind) else None


def verdict(needs):
    """Returns the problems with the run, an empty list when it passed."""
    problems = []
    changes = needs.get("changes")
    if changes and changes.get("result") == "skipped":
        # Its one condition: the pause of pull request runs (ci.yml)
        return ["pull request runs are paused (repository variable PR_RUNS_PAUSED) while a release "
                "needs the runners; nothing ran, and the run starts again when the pause ends"]
    if not changes or changes.get("result") != "success":
        return ["the changes job did not succeed, so nobody knows which jobs had to run"]
    expected, why = read(changes, "jobs", list), read(changes, "why", dict)
    if expected is None:
        return ["the changes job named no jobs"]
    # Every job is named to run or left out with a reason, never just missing
    said = set(expected) | set((why or {}).get("skipped", {}))
    for job in sorted(set(needs) - {"changes", "static"} - said):
        problems.append("%s: neither named to run nor left out with a reason" % job)
    expected = expected + ["static"]
    for job in expected:
        if job not in needs:
            problems.append("%s: named by the changes job, but CI passed does not wait for it" % job)
    for job, need in sorted(needs.items()):
        result = need.get("result")
        if result in ("failure", "cancelled"):
            problems.append("%s: %s" % (job, result))
        elif job in expected and result != "success":
            problems.append("%s: had to run for these changes, but its result is %s" % (job, result))
    return problems


def main():
    needs = json.loads(os.environ.get("NEEDS") or "{}")
    for job, need in sorted(needs.items()):
        print("%-24s %s" % (job, need.get("result")))
    problems = verdict(needs)
    for p in problems:
        print("::error::%s" % p)
    why = read(needs.get("changes") or {}, "why", dict)
    if os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as f:
            f.write("".join("- %s\n" % p for p in problems) + "\n")
            if why:
                run = dict({"static": "formatting, types, vet and the repository's rules, for every change"}, **why["run"])
                f.write(jobs.summary(run, why["skipped"], {j: n.get("result") for j, n in needs.items()}))
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
