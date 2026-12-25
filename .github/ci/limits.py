#!/usr/bin/env python3
"""The jobs of a run that used 80 % of their time limit or more, as records
for the list of .github/ci/chance_list.py: a job that is cut off says nothing
about its tests, so a limit has to be seen before it is reached (#3053).

  limits.py <jobs.json> <folder>    jobs.json: the run's jobs as GitHub's API
                                    lists them; the limits are read from ci.yml
                                    and static.yml of this checkout
"""

import datetime
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import again  # noqa: E402
import jobs  # noqa: E402

WORKFLOWS = os.path.normpath(os.path.join(HERE, "..", "workflows"))


def limits(text, prefix=""):
    """[(pattern of a job's name, minutes)] of a workflow."""
    out = []
    for job, block in jobs.blocks(text)[1].items():
        name = re.search(r"^    name: (.+)$", "\n" + block, re.M)
        minutes = re.search(r"^    timeout-minutes: (\d+)$", block, re.M)
        if minutes:
            name = prefix + (name.group(1).strip() if name else job)
            out.append(("".join(".+" if p.startswith("${{") else re.escape(p) for p in re.split(r"(\$\{\{.*?\}\})", name)),
                        int(minutes.group(1))))
    return out


def close(found, known):
    """[(name, seconds, limit in seconds)] of the jobs near their limit."""
    def at(text):
        return datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))

    out = []
    for j in found:
        if not (j.get("started_at") and j.get("completed_at")) or j.get("conclusion") in ("skipped", "cancelled"):
            continue
        took = (at(j["completed_at"]) - at(j["started_at"])).total_seconds()
        limit = next((m * 60 for p, m in known if re.fullmatch(p, j["name"])), None)
        if limit and took >= again.CLOSE * limit:
            out.append((j["name"], took, limit))
    return out


def main(argv):
    known = []
    for name, prefix in (("ci.yml", ""), ("static.yml", "static / ")):
        with open(os.path.join(WORKFLOWS, name), encoding="utf-8") as f:
            known += limits(f.read(), prefix)
    with open(argv[0], encoding="utf-8") as f:
        found = close(json.load(f), known)
    os.environ["CHANCE_DIR"] = argv[1]
    for name, took, limit in found:
        again.near_limit("the job " + name, took, limit)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
