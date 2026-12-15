#!/usr/bin/env python3
"""One issue per check that fails on main, closed when it passes again.

The run of a merge to main and the nightly run call this after "CI passed".
For every check of the run (a job, or one part of a matrix job) that failed,
it opens an issue named after the check: "CI on main: <check> fails" from the
run of a merge, "Nightly CI: <check> fails" from the nightly run. The issue
names the step that failed, links the job, and gives the range of commits
since the last run of the same kind in which that check passed, with the
pull requests merged in it. A check that fails again comments on its open
issue. A check that passed closes its open issue. A check the run skipped
leaves its issue as it is.

  GH_REPO=owner/repo RUN_ID=123 SHA=abc RUN_URL=https://... EVENT=push|schedule main_issues.py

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
# What each kind of run calls its issues, and its earlier runs
MODES = {
    "push": {"prefix": PREFIX, "run": "the run of CI after a merge to main", "earlier": "run of a merge"},
    "schedule": {"prefix": "Nightly CI: ", "run": "the nightly run of CI on main", "earlier": "nightly run"},
}
# The jobs that only sum the run up or pick its jobs
IGNORED = {"CI passed", "report CI issues on main"}
FAILED = {"failure", "timed_out"}
# How many earlier runs of the same kind to look through for a check's last pass
LOOKBACK = 40


def title(check, mode="push"):
    return MODES[mode]["prefix"] + check + SUFFIX


def check_of(issue_title, mode="push"):
    prefix = MODES[mode]["prefix"]
    if issue_title.startswith(prefix) and issue_title.endswith(SUFFIX):
        return issue_title[len(prefix):-len(SUFFIX)]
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


def failed_at(detail):
    """The line that says where a check failed: its failed steps and its job."""
    if not detail:
        return ""
    steps = detail.get("steps") or []
    where = ("Failed step: %s" % ", ".join('"%s"' % s for s in steps)) if steps else "No step failed (a time limit or a cancel)"
    if detail.get("url"):
        where += ", [job log](%s)" % detail["url"]
    return where + "."


def plan(run_results, open_issues, find_last_pass, repo, sha, run_url, subjects_between=None,
         mode="push", details=None):
    """What to do, as a list of ("create", title, body), ("comment", number,
    body) and ("close", number, body). open_issues is {title: number};
    subjects_between(good, sha) gives the subjects of the commits between;
    details is {check: {"steps": [failed step names], "url": job link}}."""
    m = MODES[mode]
    details = details or {}
    actions = []
    for check in sorted(run_results):
        conclusion = run_results[check]
        number = open_issues.get(title(check, mode))
        if conclusion in FAILED:
            if number:
                again = "Still failing at %s: %s" % (sha, run_url)
                if failed_at(details.get(check)):
                    again += "\n\n" + failed_at(details.get(check))
                actions.append(("comment", number, again))
                continue
            good = find_last_pass(check)
            if good:
                where = ("The first bad commit is in https://github.com/%s/compare/%s...%s "
                         "(the last %s where it passed was at %s)." % (repo, good, sha, m["earlier"], good))
                prs = merged_prs(subjects_between(good, sha)) if subjects_between else []
                if prs:
                    where += "\n\nThe pull requests merged in that range:\n\n" + "\n".join(
                        "- #%d %s" % (n, t) for n, t in prs)
            else:
                where = "No earlier %s passed it, so the first bad commit is %s or older." % (m["earlier"], sha)
            body = "**%s** failed in %s at %s: %s\n\n" % (check, m["run"], sha, run_url)
            if failed_at(details.get(check)):
                body += failed_at(details.get(check)) + "\n\n"
            body += where + "\n\nThis issue closes itself when the check passes on main again."
            actions.append(("create", title(check, mode), body))
        elif conclusion == "success" and number:
            actions.append(("close", number, "Green again at %s: %s" % (sha, run_url)))
    return actions


def gh(*args):
    out = subprocess.run(["gh", *args], capture_output=True, text=True, check=True).stdout
    return out


def gh_json_lines(*args):
    return [json.loads(l) for l in gh(*args).splitlines() if l.strip()]


def list_open_issues(repo, mode="push"):
    """{title: number} of the open issues of failing checks of this kind of
    run. From the issues list, not the search: the search index lags behind,
    and a run right after another would not find the issue it opened."""
    issues = gh_json_lines("api", "--paginate",
                           "repos/%s/issues?state=open&creator=github-actions%%5Bbot%%5D&per_page=100" % repo,
                           "--jq", ".[] | select(.pull_request | not) | {number, title} | tojson")
    return {i["title"]: i["number"] for i in issues if check_of(i["title"], mode)}


def main():
    repo, run_id, sha, run_url = (os.environ[k] for k in ("GH_REPO", "RUN_ID", "SHA", "RUN_URL"))
    mode = os.environ.get("EVENT", "push")
    if mode not in MODES:
        print("main_issues: no issues for a run of %s" % mode)
        return 0

    cache = {}

    def jobs_of(rid):
        if rid not in cache:
            cache[rid] = fetch_jobs(rid)
        return cache[rid]

    def fetch_jobs(rid):
        return gh_json_lines("api", "--paginate", "repos/%s/actions/runs/%s/jobs?per_page=100" % (repo, rid),
                             "--jq", ".jobs[] | {name, conclusion, url: .html_url, "
                             "steps: [.steps[]? | select(.conclusion == \"failure\") | .name]} | tojson")

    run_results = results(jobs_of(run_id))
    details = {j["name"]: j for j in jobs_of(run_id)}
    open_issues = list_open_issues(repo, mode)
    earlier = [r for r in gh_json_lines(
        "api", "repos/%s/actions/workflows/ci.yml/runs?branch=main&event=%s&status=completed&per_page=%d"
        % (repo, mode, LOOKBACK), "--jq", ".workflow_runs[] | {id, head_sha} | tojson") if str(r["id"]) != str(run_id)]

    def subjects_between(good, head):
        try:
            return gh("api", "repos/%s/compare/%s...%s" % (repo, good, head),
                      "--jq", '.commits[].commit.message | split("\\n")[0]').splitlines()
        except subprocess.CalledProcessError:
            return []

    for kind, what, body in plan(run_results, open_issues, lambda c: last_pass(c, earlier, jobs_of),
                                 repo, sha, run_url, subjects_between, mode, details):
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
