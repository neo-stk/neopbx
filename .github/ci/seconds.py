#!/usr/bin/env python3
"""Writes seconds.json, the times by which tests are split into parts of the
same length, from what the tests of a run of CI took (artifacts times-*).

  seconds.py <run id>            downloads them with gh; best a run by hand or
                                 of main, which runs every test
  seconds.py --folder <folder>   artifacts that are already there

Run it when the parts of a job have grown apart, and commit the file. A test
the run did not have keeps its time, and one that is gone from the repository
leaves the table.
"""

import collections
import json
import os
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import plan  # noqa: E402

FILE = os.path.join(HERE, "seconds.json")


def read(folder):
    for base, _, files in os.walk(folder):
        for name in files:
            if name.endswith(".json"):
                with open(os.path.join(base, name), encoding="utf-8") as f:
                    yield json.load(f)


def updated(old, records, root):
    """seconds.json with the records of a run in it."""
    new = json.loads(json.dumps(old))
    go, parts = collections.defaultdict(lambda: collections.defaultdict(float)), collections.defaultdict(float)
    ends = []
    beside = {}
    for r in records:
        if "spec" in r:
            new["browser"][r["spec"]] = max(1, round(r["took"]))
            continue
        kind = "race" if r["race"] else "plain"
        if r["tags"] == "calls" and r["package"].startswith("calls") and r["tests"]:
            for t, took in r["tests"].items():
                new["calls"][t] = max(1, round(took))
            if len(r["tests"]) > 30:
                ends.append(sum(r["tests"].values()) / max(1, r["took"]))
        elif r["tags"]:
            beside[(r["tags"], r["package"])] = r["took"]
        elif r["whole"]:
            go[r["package"]][kind] = max(go[r["package"]][kind], r["took"] / (2 if r["postgres"] else 1))
        elif r["took"] > 60:
            # A part of a split package
            parts[(r["package"], kind)] += r["took"]
    for (package, kind), took in parts.items():
        go[package].setdefault(kind, took)
    for package, kinds in go.items():
        if max(kinds.values()) >= 5:
            new["go"].setdefault(package, {}).update({k: max(1, round(s)) for k, s in kinds.items()})
    if ends:
        new["calls_at_once"] = round(sum(ends) / len(ends), 1)
    for run in [r for _, r in plan.CALL_PACKAGES] + plan.FARM_ELSE:
        took = sum(s for (tags, package), s in beside.items() if tags == run["tags"] and any(
            plan.under(package, p[:-4]) if p.endswith("/...") else package == p for p in run["packages"]))
        if took and not run.get("env"):
            new["beside"][plan.beside_name(run)] = max(1, round(took))
    farm = {t for tests in plan.farm_tests(root).values() for t in tests}
    new["calls"] = {t: s for t, s in sorted(new["calls"].items()) if t in farm}
    new["go"] = {p: s for p, s in sorted(new["go"].items()) if p in plan.source_of(root).tested}
    new["browser"] = {p: s for p, s in sorted(new["browser"].items()) if p in plan.all_specs(root)}
    return new


def main(argv):
    if len(argv) == 2 and argv[0] == "--folder":
        folder = argv[1]
    elif len(argv) == 1 and argv[0].isdigit():
        folder = tempfile.mkdtemp()
        subprocess.run(["gh", "run", "download", argv[0], "--dir", folder, "--pattern", "times-*"], check=True)
    else:
        print(__doc__)
        return 2
    with open(FILE, encoding="utf-8") as f:
        old = json.load(f)
    new = updated(old, list(read(folder)), os.path.normpath(os.path.join(HERE, "..", "..")))
    with open(FILE, "w", encoding="utf-8") as f:
        json.dump(new, f, indent=1)
        f.write("\n")
    print("%d calls, %d packages, %d browser specs" % (len(new["calls"]), len(new["go"]), len(new["browser"])))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
