"""The table of areas (areas.py) has a place for everything there is, and holds
nothing that is gone. A pull request that adds or renames something fails here
until the table says where it belongs. On main it runs in the job "repo tests",
which nothing waits for: a gap in the table is safe (areas.py) and must not keep
the tests of a merge from running.

  python3 -I .github/ci/table_test.py
"""

import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, "..", ".."))
sys.path.insert(0, HERE)

import areas  # noqa: E402
import plan  # noqa: E402

SOURCE = plan.source_of(ROOT)


class Areas(unittest.TestCase):
    def listing(self, *parts):
        return sorted(os.listdir(os.path.join(ROOT, *parts)))

    def test_every_core_test_exists(self):
        farm = {t for tests in plan.farm_tests(ROOT).values() for t in tests}
        core = areas.CORE_CALLS + areas.CORE_FAX
        self.assertEqual(set(core) - farm, set(), "a core test was renamed or removed")
        self.assertEqual(len(core), len(set(core)))

    def test_every_package_the_calls_are_made_with_is_sorted(self):
        # A new package calls import is part of a call (a "server" entry of an
        # area with calls, or CALL_SHARED), or in NOT_CALLS
        missing = []
        for p in sorted(SOURCE.imports["calls"] | SOURCE.test_imports["calls"] | SOURCE.test_imports["calls/faxcalls"]):
            placed = any(plan.under(p, s) for s in areas.CALL_SHARED + areas.NOT_CALLS) or any(
                t["calls"] and any(plan.under(p, s) for s in t["server"]) for t in areas.AREAS.values())
            if not placed:
                missing.append(p)
        self.assertEqual(missing, [])

    def test_every_call_test_file_is_in_an_area(self):
        import fnmatch
        lost = [f for f, tests in plan.farm_tests(ROOT).items() if tests and f not in areas.CALL_HARNESS and not any(
            fnmatch.fnmatch(f, p) for t in areas.AREAS.values() for p in t["calls"])]
        self.assertEqual(lost, [])

    def test_every_browser_spec_is_in_an_area(self):
        entries = [b for t in areas.AREAS.values() for b in t["browser"]] + areas.CORE_BROWSER + areas.SHARED_BROWSER
        self.assertEqual([s for s in plan.all_specs(ROOT) if not any(plan.under(s, b) for b in entries)], [])

    def test_every_contract_group_is_in_an_area(self):
        groups = {g for t in areas.AREAS.values() for g in t["contract"]}
        self.assertEqual(groups, set(self.listing("neopbx-server", "console", "contract", "testdata", "golden", "cases")))

    def test_every_route_package_and_folder_of_the_web_app_is_in_an_area(self):
        lost = ["neopbx-server/console/routes/" + p for p in self.listing("neopbx-server", "console", "routes")
                if not any(plan.under("console/routes/" + p, s) for s in areas.SERVER_SHARED)
                and not plan.areas_of("neopbx-server/console/routes/%s/x.go" % p)]
        for base in (("lib",), ("lib", "api"), ("routes", "(console)"), ("routes", "(caller)", "phone"),
                     ("routes", "(console)", "admin")):
            for name in self.listing("web-ui", "src", *base):
                rel = "/".join(base + (name,))
                inside = rel if os.path.isfile(os.path.join(ROOT, "web-ui", "src", rel)) else rel + "/x.svelte"
                if name in ("UPSTREAM.md", "api", "admin") or any(plan.under(inside, s) for s in areas.WEB_SHARED):
                    continue
                if not plan.areas_of("web-ui/src/" + inside):
                    lost.append("web-ui/src/" + rel)
        self.assertEqual(lost, [])

    def test_nothing_in_the_table_is_gone(self):
        gone = []
        specs = plan.all_specs(ROOT)
        farm = plan.farm_tests(ROOT)
        import fnmatch
        for a, t in areas.AREAS.items():
            gone += ["%s: server %s" % (a, s) for s in t["server"] if not os.path.exists(os.path.join(ROOT, "neopbx-server", s))]
            gone += ["%s: web %s" % (a, s) for s in t["web"] if not os.path.exists(os.path.join(ROOT, "web-ui/src", s))]
            gone += ["%s: browser %s" % (a, b) for b in t["browser"] if not any(plan.under(s, b) for s in specs)]
            gone += ["%s: calls %s" % (a, c) for c in t["calls"] if not any(fnmatch.fnmatch(f, c) for f in farm)]
        for s in areas.CALL_SHARED + areas.NOT_CALLS + areas.SERVER_SHARED:
            if not s.endswith("*") and not os.path.exists(os.path.join(ROOT, "neopbx-server", s)):
                gone.append("shared: " + s)
        for s in areas.WEB_SHARED:
            if not os.path.exists(os.path.join(ROOT, "web-ui/src", s)):
                gone.append("web shared: " + s)
        for b in areas.CORE_BROWSER + areas.SHARED_BROWSER:
            if not any(plan.under(s, b) for s in specs):
                gone.append("browser: " + b)
        self.assertEqual(gone, [])


class SharedServer(unittest.TestCase):
    """What two browser specs must not share: they run beside each other on
    one server, and a number both make is refused to the second."""

    def test_an_internal_number_belongs_to_one_spec_file(self):
        used = {}
        for spec in plan.all_specs(ROOT):
            with open(os.path.join(ROOT, plan.E2E, spec), encoding="utf-8") as f:
                for number in set(re.findall(r"['\"`](8\d\d)['\"`]", f.read())):
                    used.setdefault(number, []).append(spec)
        self.assertEqual({n: files for n, files in used.items() if len(files) > 1}, {})


if __name__ == "__main__":
    unittest.main()
