#!/usr/bin/env python3
"""One issue per check that fails on main, closed when it passes again.

The run of a merge to main calls this after "CI passed". For every check of
the run (a job, or one part of a matrix job) that failed, it opens the issue
"CI on main: <check> fails", naming the first bad commit's range: from the
last run of a merge in which that check passed to this run's commit. A
check that fails again comments on its open issue. A check that passed
closes its open issue. A check the run skipped leaves its issue as it is.

  GH_REPO=owner/repo RUN_ID=123 SHA=abc RUN_URL=https://... main_issues.py

It talks to GitHub through the gh command line (GH_TOKEN), with the
permissions actions: read and issues: write.
"""

import json
import os
import re
import subprocess
import sys

PREFIX = "CI on main: "
SUFFIX = " fails"
# The jobs that only sum the run up or pick its jobs
IGNORED = {"CI passed", "report CI issues on main"}
FAILED = {"failure", "timed_out"}
# How many earlier runs of a merge to look through for a check's last pass
LOOKBACK = 40


def title(check):
    return PREFIX + check + SUFFIX


def check_of(issue_title):
    if issue_title.startswith(PREFIX) and issue_title.endswith(SUFFIX):
        return issue_title[len(PREFIX):-len(SUFFIX)]
    return None


def results(jobs):
    """{check: conclusion} of a run's jobs, without the ignored ones."""
    return {j["name"]: j["conclusion"] for j in jobs if j["name"] not in IGNORED and j.get("conclusion")}


def last_pass(check, earlier_runs, jobs_of):
    """The commit of the newest earlier run in which check passed, or None.
    earlier_runs is newest first; jobs_of(run id) gives a run's jobs."""
    for run in earlier_runs:
        if results(jobs_of(run["id"])).get(check) == "success":
            return run["head_sha"]
    return None


def merged_prs(subjects):
    """The pull requests of squash-merge subjects ("feat: … (#123)"), as
    [(number, title)], oldest first."""
    out = []
    for subject in subjects:
        m = re.match(r"^(.*\S)\s+\(#(\d+)\)$", subject.strip())
        if m:
            out.append((int(m.group(2)), m.group(1)))
    return out


def plan(run_results, open_issues, find_last_pass, repo, sha, run_url, subjects_between=None):
    """What to do, as a list of ("create", title, body), ("comment", number,
    body) and ("close", number, body). open_issues is {title: number};
    subjects_between(good, sha) gives the subjects of the commits between."""
    actions = []
    for check in sorted(run_results):
        conclusion = run_results[check]
        number = open_issues.get(title(check))
        if conclusion in FAILED:
            if number:
                actions.append(("comment", number, "Still failing at %s: %s" % (sha, run_url)))
                continue
            good = find_last_pass(check)
            if good:
                where = ("The first bad commit is in https://github.com/%s/compare/%s...%s "
                         "(the last run of a merge where it passed was at %s)." % (repo, good, sha, good))
                prs = merged_prs(subjects_between(good, sha)) if subjects_between else []
                if prs:
                    where += "\n\nThe pull requests merged in that range:\n\n" + "\n".join(
                        "- #%d %s" % (n, t) for n, t in prs)
            else:
                where = "No earlier run of a merge passed it, so the first bad commit is %s or older." % sha
            body = "**%s** failed in the run of CI after a merge to main at %s: %s\n\n%s\n\n" \
                   "This issue closes itself when the check passes on main again." % (check, sha, run_url, where)
            actions.append(("create", title(check), body))
        elif conclusion == "success" and number:
            actions.append(("close", number, "Green again at %s: %s" % (sha, run_url)))
    return actions


def gh(*args):
    out = subprocess.run(["gh", *args], capture_output=True, text=True, check=True).stdout
    return out


def gh_json_lines(*args):
    return [json.loads(l) for l in gh(*args).splitlines() if l.strip()]


def list_open_issues(repo):
    """{title: number} of the open issues of failing checks. From the issues
    list, not the search: the search index lags behind, and a run right after
    another would not find the issue it opened."""
    issues = gh_json_lines("api", "--paginate",
                           "repos/%s/issues?state=open&creator=github-actions%%5Bbot%%5D&per_page=100" % repo,
                           "--jq", ".[] | select(.pull_request | not) | {number, title} | tojson")
    return {i["title"]: i["number"] for i in issues if check_of(i["title"])}


def main():
    repo, run_id, sha, run_url = (os.environ[k] for k in ("GH_REPO", "RUN_ID", "SHA", "RUN_URL"))

    cache = {}

    def jobs_of(rid):
        if rid not in cache:
            cache[rid] = fetch_jobs(rid)
        return cache[rid]

    def fetch_jobs(rid):
        return gh_json_lines("api", "--paginate", "repos/%s/actions/runs/%s/jobs?per_page=100" % (repo, rid),
                             "--jq", ".jobs[] | {name, conclusion} | tojson")

    run_results = results(jobs_of(run_id))
    open_issues = list_open_issues(repo)
    earlier = [r for r in gh_json_lines(
        "api", "repos/%s/actions/workflows/ci.yml/runs?branch=main&event=push&status=completed&per_page=%d"
        % (repo, LOOKBACK), "--jq", ".workflow_runs[] | {id, head_sha} | tojson") if str(r["id"]) != str(run_id)]

    def subjects_between(good, head):
        try:
            return gh("api", "repos/%s/compare/%s...%s" % (repo, good, head),
                      "--jq", '.commits[].commit.message | split("\\n")[0]').splitlines()
        except subprocess.CalledProcessError:
            return []

    for kind, what, body in plan(run_results, open_issues, lambda c: last_pass(c, earlier, jobs_of),
                                 repo, sha, run_url, subjects_between):
        print(kind, what)
        if kind == "create":
            gh("issue", "create", "--title", what, "--body", body)
        elif kind == "comment":
            gh("issue", "comment", str(what), "--body", body)
        else:
            gh("issue", "close", str(what), "--comment", body)
    return 0


if __name__ == "__main__":
    sys.exit(main())
