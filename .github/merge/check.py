#!/usr/bin/env python3
"""Checks the JSON files the merge driver merges (jsonmerge.py), so a merge
by hand or by the driver that left one broken fails CI:

- every file is JSON, without a key twice in one object and without
  conflict markers;
- the language files are sorted by key and indented with two spaces, as
  the console writes them;
- in openapi.json the tags, and in commands.json the groups, the commands
  and the excluded routes, have no name twice (but for KNOWN_DUPLICATES).

Run from the repository's root: python3 -I .github/merge/check.py
"""

import glob
import json
import sys

LANG = "neopbx-server/console/static/files/lang/*.json"
OPENAPI = "neopbx-server/openapi/openapi.json"
COMMANDS = "neopbx-server/pbxcli/commands.json"


def load(path, problems):
    text = open(path, encoding="utf-8").read()
    for marker in ("<<<<<<< ", "\n=======\n", ">>>>>>> "):
        if marker in text:
            problems.append("%s: a conflict marker (%r)" % (path, marker.strip()))
            return None, text

    def pairs(items):
        seen = set()
        for k, _ in items:
            if k in seen:
                problems.append("%s: the key %r twice in one object" % (path, k))
            seen.add(k)
        return dict(items)

    try:
        return json.loads(text, object_pairs_hook=pairs), text
    except ValueError as e:
        problems.append("%s: not JSON: %s" % (path, e))
        return None, text


# Duplicates on main when this check came; each names its issue. Remove an
# entry with its fix.
KNOWN_DUPLICATES = {}


def unique(path, items, field, what, problems):
    names = [i.get(field) for i in items]
    for n in sorted({n for n in names if names.count(n) > 1}):
        if (path, n) in KNOWN_DUPLICATES and names.count(n) == 2:
            continue
        problems.append("%s: %s %r twice" % (path, what, n))


def check():
    problems = []
    langs = sorted(glob.glob(LANG))
    if not langs:
        problems.append("no language files at " + LANG)
    for path in langs:
        data, text = load(path, problems)
        if data is None:
            continue
        want = json.dumps(data, indent=2, ensure_ascii=False, sort_keys=True) + "\n"
        if text != want:
            problems.append("%s: not sorted by key with two spaces; write it with "
                            "json.dumps(data, indent=2, ensure_ascii=False, sort_keys=True)" % path)
    data, _ = load(OPENAPI, problems)
    if data is not None:
        unique(OPENAPI, data.get("tags", []), "name", "the tag", problems)
    data, _ = load(COMMANDS, problems)
    if data is not None:
        unique(COMMANDS, data.get("groups", []), "name", "the group", problems)
        unique(COMMANDS, data.get("commands", []), "name", "the command", problems)
        unique(COMMANDS, data.get("excluded", []), "route", "the excluded route", problems)
    return problems


if __name__ == "__main__":
    found = check()
    for p in found:
        print(p, file=sys.stderr)
    if not found:
        print("The language files, openapi.json and commands.json are whole and in order.")
    sys.exit(1 if found else 0)
