"""Tests of the JSON merge driver and the check. Run from the repository's
root: python3 -I -m unittest discover -s .github/merge -t .github/merge
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import jsonmerge  # noqa: E402


def lang(d):
    return json.dumps(d, indent=2, ensure_ascii=False, sort_keys=True) + "\n"


class MergeText(unittest.TestCase):
    def test_both_add_strings_to_a_sorted_language_file(self):
        base = lang({"a": {"one": "1", "two": "2"}, "c": {"x": "X"}})
        ours = lang({"a": {"one": "1", "three": "3", "two": "2"}, "c": {"x": "X"}})
        theirs = lang({"a": {"four": "4", "one": "1", "two": "2"}, "b": {"y": "Y"}, "c": {"x": "X"}})
        out = jsonmerge.merge_text(base, ours, theirs)
        want = lang({"a": {"four": "4", "one": "1", "three": "3", "two": "2"}, "b": {"y": "Y"}, "c": {"x": "X"}})
        self.assertEqual(out, want)

    def test_both_add_tags_and_keep_the_one_line_layout(self):
        base = '{\n  "tags": [\n    {"name": "a", "d": "A"},\n    {"name": "z", "d": "Z"}\n  ]\n}\n'
        ours = '{\n  "tags": [\n    {"name": "a", "d": "A"},\n    {"name": "m", "d": "M"},\n    {"name": "z", "d": "Z"}\n  ]\n}\n'
        theirs = '{\n  "tags": [\n    {"name": "a", "d": "A"},\n    {"name": "z", "d": "Z"},\n    {"name": "q", "d": "Q"}\n  ]\n}\n'
        out = jsonmerge.merge_text(base, ours, theirs)
        self.assertEqual(out, '{\n  "tags": [\n    {"name": "a", "d": "A"},\n    {"name": "m", "d": "M"},\n'
                              '    {"name": "z", "d": "Z"},\n    {"name": "q", "d": "Q"}\n  ]\n}\n')

    def test_a_list_only_one_side_names_throughout_is_a_conflict(self):
        base = '{"p": [{"name": "id"}]}'
        ours = '{"p": [{"$ref": "#/x"}, {"name": "id"}]}'
        theirs = '{"p": [{"name": "id"}, {"name": "q"}]}'
        for o, t in ((ours, theirs), (theirs, ours)):
            with self.assertRaises(jsonmerge.Conflict):
                jsonmerge.merge_text(base, o, t)

    def test_additions_at_the_same_place_put_ours_first(self):
        base = '{\n  "commands": [\n    {"name": "x list"},\n    {"name": "y list"}\n  ]\n}\n'
        ours = '{\n  "commands": [\n    {"name": "x list"},\n    {"name": "x answer"},\n    {"name": "y list"}\n  ]\n}\n'
        theirs = '{\n  "commands": [\n    {"name": "x list"},\n    {"name": "x reply"},\n    {"name": "y list"}\n  ]\n}\n'
        names = [c["name"] for c in json.loads(jsonmerge.merge_text(base, ours, theirs))["commands"]]
        self.assertEqual(names, ["x list", "x answer", "x reply", "y list"])

    def test_a_name_twice_still_merges(self):
        base = '{"tags": [{"name": "s", "d": 1}, {"name": "s", "d": 2}]}\n'
        ours = '{"tags": [{"name": "s", "d": 1}, {"name": "s", "d": 2}, {"name": "o"}]}\n'
        theirs = '{"tags": [{"name": "t"}, {"name": "s", "d": 1}, {"name": "s", "d": 2}]}\n'
        tags = json.loads(jsonmerge.merge_text(base, ours, theirs))["tags"]
        self.assertEqual(tags, [{"name": "t"}, {"name": "s", "d": 1}, {"name": "s", "d": 2}, {"name": "o"}])

    def test_paths_added_by_both_sides(self):
        base = '{\n  "paths": {\n    "/a": {"get": {}}\n  }\n}\n'
        ours = '{\n  "paths": {\n    "/a": {"get": {}},\n    "/b": {\n      "get": {"x": 1}\n    }\n  }\n}\n'
        theirs = '{\n  "paths": {\n    "/a": {"get": {}},\n    "/c": {"post": {}}\n  }\n}\n'
        out = jsonmerge.merge_text(base, ours, theirs)
        self.assertEqual(list(json.loads(out)["paths"]), ["/a", "/b", "/c"])
        self.assertIn('    "/b": {\n      "get": {"x": 1}\n    },\n    "/c": {"post": {}}\n', out)

    def test_string_lists_are_sets(self):
        base = '{"tags": ["a", "b"]}\n'
        ours = '{"tags": ["a", "b", "c"]}\n'
        theirs = '{"tags": ["b", "d"]}\n'
        self.assertEqual(json.loads(jsonmerge.merge_text(base, ours, theirs))["tags"], ["b", "c", "d"])

    def strings(self, base, ours, theirs):
        texts = [json.dumps({"enum": v}) + "\n" for v in (base, ours, theirs)]
        return json.loads(jsonmerge.merge_text(*texts))["enum"]

    def test_a_string_one_side_added_stays_behind_the_one_it_followed(self):
        base = ["a", "b", "c"]
        self.assertEqual(self.strings(base, ["a", "b", "c", "o"], ["a", "t", "u", "b", "c"]),
                         ["a", "t", "u", "b", "c", "o"])
        self.assertEqual(self.strings(base, ["a", "o", "b", "c"], ["a", "b", "c", "t"]),
                         ["a", "o", "b", "c", "t"])
        self.assertEqual(self.strings(base, ["a", "b", "c", "o"], ["t", "a", "b", "c"]),
                         ["t", "a", "b", "c", "o"])

    def test_strings_both_sides_added_at_the_same_place_put_ours_first(self):
        self.assertEqual(self.strings(["a", "b"], ["a", "o", "p", "b"], ["a", "t", "u", "b"]),
                         ["a", "o", "p", "t", "u", "b"])

    def test_a_string_added_behind_one_the_other_side_removed(self):
        base = ["a", "b", "c"]
        for ours, theirs in ((["a", "c"], ["a", "b", "n", "c"]), (["a", "b", "n", "c"], ["a", "c"])):
            self.assertEqual(self.strings(base, ours, theirs), ["a", "n", "c"])

    def test_a_string_list_keeps_its_one_line_layout(self):
        base = '{\n  "s": { "enum": ["a", "c"] }\n}\n'
        ours = '{\n  "s": { "enum": ["a", "c", "o"] }\n}\n'
        theirs = '{\n  "s": { "enum": ["a", "b", "c"] }\n}\n'
        self.assertEqual(jsonmerge.merge_text(base, ours, theirs),
                         '{\n  "s": { "enum": ["a", "b", "c", "o"] }\n}\n')

    def test_one_side_only_reformatted_a_value(self):
        base = '{\n  "l": { "n": "x" },\n  "a": 1\n}\n'
        ours = '{\n  "l": {\n    "n": "x"\n  },\n  "a": 1\n}\n'
        theirs = '{\n  "l": { "n": "x" },\n  "a": 2\n}\n'
        self.assertEqual(jsonmerge.merge_text(base, ours, theirs), '{\n  "l": {\n    "n": "x"\n  },\n  "a": 2\n}\n')

    def test_the_same_value_changed_differently_is_a_conflict(self):
        base = lang({"a": {"one": "1"}})
        with self.assertRaises(jsonmerge.Conflict):
            jsonmerge.merge_text(base, lang({"a": {"one": "eins"}}), lang({"a": {"one": "uno"}}))

    def test_changed_on_one_side_and_removed_on_the_other_is_a_conflict(self):
        base = lang({"a": "1", "b": "2"})
        with self.assertRaises(jsonmerge.Conflict):
            jsonmerge.merge_text(base, lang({"a": "1", "b": "3"}), lang({"a": "1"}))

    def test_a_removal_on_one_side_is_kept(self):
        base = lang({"a": "1", "b": "2"})
        out = jsonmerge.merge_text(base, lang({"a": "1", "b": "2", "c": "3"}), lang({"a": "1"}))
        self.assertEqual(out, lang({"a": "1", "c": "3"}))


def git(cwd, *args, check=True):
    return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.org", *args],
                          cwd=cwd, check=check, capture_output=True, text=True)


class ThroughGit(unittest.TestCase):
    """A plain git merge with the driver set up as setup.sh does."""

    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="jsonmerge-")
        self.addCleanup(shutil.rmtree, self.dir)
        d = self.dir
        git(d, "init", "-q", "-b", "main")
        os.makedirs(os.path.join(d, ".github", "merge"))
        shutil.copy(os.path.join(HERE, "jsonmerge.py"), os.path.join(d, ".github", "merge"))
        shutil.copy(os.path.join(HERE, "setup.sh"), os.path.join(d, ".github", "merge"))
        with open(os.path.join(HERE, "..", "..", ".gitattributes")) as f:
            attrs = f.read()
        with open(os.path.join(d, ".gitattributes"), "w") as f:
            f.write(attrs)
        os.makedirs(os.path.join(d, "neopbx-server/console/static/files/lang"))
        self.lang = os.path.join(d, "neopbx-server/console/static/files/lang/de.json")
        self.write({"a": {"one": "eins"}, "c": {"x": "X"}})
        git(d, "add", "-A")
        git(d, "commit", "-q", "-m", "base")

    def write(self, data):
        with open(self.lang, "w") as f:
            f.write(lang(data))

    def branches(self):
        d = self.dir
        git(d, "switch", "-q", "-c", "theirs")
        self.write({"a": {"one": "eins", "two": "zwei"}, "c": {"x": "X"}})
        git(d, "commit", "-q", "-am", "theirs")
        git(d, "switch", "-q", "main")
        self.write({"a": {"one": "eins", "three": "drei"}, "c": {"x": "X"}})
        git(d, "commit", "-q", "-am", "ours")

    def test_without_the_driver_git_conflicts(self):
        self.branches()
        self.assertNotEqual(git(self.dir, "merge", "-q", "--no-edit", "theirs", check=False).returncode, 0)

    def test_with_the_driver_git_merges_by_name(self):
        subprocess.run(["sh", ".github/merge/setup.sh"], cwd=self.dir, check=True, capture_output=True)
        self.branches()
        r = git(self.dir, "merge", "-q", "--no-edit", "theirs", check=False)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        with open(self.lang) as f:
            self.assertEqual(json.load(f), {"a": {"one": "eins", "three": "drei", "two": "zwei"}, "c": {"x": "X"}})

    def test_a_real_conflict_still_gets_markers(self):
        subprocess.run(["sh", ".github/merge/setup.sh"], cwd=self.dir, check=True, capture_output=True)
        d = self.dir
        git(d, "switch", "-q", "-c", "theirs")
        self.write({"a": {"one": "uno"}, "c": {"x": "X"}})
        git(d, "commit", "-q", "-am", "theirs")
        git(d, "switch", "-q", "main")
        self.write({"a": {"one": "un"}, "c": {"x": "X"}})
        git(d, "commit", "-q", "-am", "ours")
        self.assertNotEqual(git(d, "merge", "-q", "--no-edit", "theirs", check=False).returncode, 0)
        with open(self.lang) as f:
            self.assertIn("<<<<<<<", f.read())


class Check(unittest.TestCase):
    def test_the_repository_passes(self):
        cwd = os.getcwd()
        os.chdir(os.path.join(HERE, "..", ".."))
        try:
            import check
            self.assertEqual(check.check(), [])
        finally:
            os.chdir(cwd)

    def test_problems_are_found(self):
        import check
        problems = []
        d = tempfile.mkdtemp(prefix="jsoncheck-")
        self.addCleanup(shutil.rmtree, d)
        p = os.path.join(d, "x.json")
        with open(p, "w") as f:
            f.write('{"a": 1, "a": 2}\n')
        check.load(p, problems)
        with open(p, "w") as f:
            f.write('{\n<<<<<<< ours\n"a": 1\n=======\n"a": 2\n>>>>>>> theirs\n}\n')
        check.load(p, problems)
        check.unique(p, [{"name": "n"}, {"name": "n"}], "name", "the tag", problems)
        check.unique(check.OPENAPI, [{"name": "system"}] * 3, "name", "the tag", problems)
        self.assertEqual(len(problems), 4, problems)


if __name__ == "__main__":
    unittest.main()
