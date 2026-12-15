#!/usr/bin/env python3
"""The verdict of "CI passed": fails when a job failed or was cancelled, and
when a job the changes job named (.github/ci/jobs.py) did not succeed, so a
job skipped by mistake cannot pass the run.

  NEEDS='${{ toJSON(needs) }}' passed.py
"""

import json
import os
import sys


def verdict(needs):
    """Returns the problems with the run, an empty list when it passed."""
    problems = []
    changes = needs.get("changes")
    if changes and changes.get("result") == "skipped":
        # Its one condition: the pause of pull request runs (ci.yml)
        return ["pull request runs are paused (repository variable PR_RUNS_PAUSED) while another "
                "repository's release gate runs; nothing ran, and the run starts again when the pause ends"]
    if not changes or changes.get("result") != "success":
        return ["the changes job did not succeed, so nobody knows which jobs had to run"]
    try:
        expected = json.loads(changes.get("outputs", {}).get("jobs", ""))
    except ValueError:
        return ["the changes job named no jobs"]
    if not isinstance(expected, list) or not expected:
        return ["the changes job named no jobs"]
    expected.append("static")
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
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
