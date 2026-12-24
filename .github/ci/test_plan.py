"""Tests of what a pull request tests (plan.py) and of the table of areas
(areas.py), against the repository itself."""

import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, "..", ".."))
sys.path.insert(0, HERE)

import again  # noqa: E402
import areas  # noqa: E402
import plan  # noqa: E402

SOURCE = plan.source_of(ROOT)
SECONDS = plan.load_seconds()


def go(*files, **kw):
    """{package: (race, postgres, run)} of the Go tests for changed files."""
    out = {}
    for part in plan.go_plan(list(files), SOURCE, SECONDS, **kw)[0]:
        for r in part["shard"]["runs"]:
            for p in r["packages"]:
                out[p] = (r["race"], r["postgres"], r.get("run"))
    return out


def calls(*files, **kw):
    """The names of the tests that place calls, and the packages beside them."""
    names, packages = set(), set()
    for part in plan.calls_plan(list(files), ROOT, SECONDS, **kw)[0]:
        for r in part["shard"]["runs"]:
            if r["packages"][0].startswith("calls"):
                names |= set(re.findall(r"Test\w+", r["run"]))
            else:
                packages |= set(r["packages"])
    return names, packages


def screens(*files, **kw):
    parts, contract, _ = plan.screens_plan(list(files), ROOT, SECONDS, **kw)
    return {s[len("e2e/"):] for p in parts for s in p["specs"].split()}, contract


class Go(unittest.TestCase):
    def test_a_package_runs_with_what_is_built_from_it(self):
        got = go("neopbx-server/forwarding/store.go")
        for p in ("forwarding", "callflows", "console", "", "cmd/devseed"):
            self.assertIn(p, got)
        for p in ("provisioning", "backup", "numbering", "fax"):
            self.assertNotIn(p, got)
        self.assertTrue(got["forwarding"][0], "the changed package runs with the race detector")
        self.assertFalse(got["console"][0])

    def test_the_changed_package_runs_first(self):
        for f, package in (("neopbx-server/forwarding/ring.go", "forwarding"), ("neopbx-server/engine/transfer.go", "engine")):
            firsts = [p["shard"]["runs"][0]["packages"] for p in plan.go_plan([f], SOURCE, SECONDS)[0]]
            self.assertIn([package], firsts)

    def test_a_test_file_runs_its_package_alone(self):
        self.assertEqual({p for p in go("neopbx-server/forwarding/store_test.go") if p != "console/config"}, {"forwarding"})

    def test_an_import_only_a_test_has_counts(self):
        # storetest is imported by tests alone
        self.assertIn("chat", go("neopbx-server/console/store/storetest/storetest.go"))

    def test_a_file_outside_the_package_runs_the_tests_that_read_it(self):
        got = go("docs/webhooks.md")
        self.assertEqual(set(got), {"webhooks"})
        self.assertRegex(got["webhooks"][2], r"^\^\(Test\w+(\|Test\w+)*\)\$$")
        self.assertIn("pbx", go("docker/asterisk/modules.txt"))
        self.assertIn("updater", go("appliance/rootfs/etc/x") or {"updater": 1})
        self.assertEqual(go("docs/people.md"), {})

    def test_sql_a_migration_and_the_store_run_on_postgresql(self):
        diff = "--- a/neopbx-server/calling/journal.go\n+++ b/neopbx-server/calling/journal.go\n@@ -1 +1 @@\n-  x\n+  WHERE id = ?\n"
        self.assertEqual(plan.sql_files(diff), {"neopbx-server/calling/journal.go"})
        self.assertEqual(plan.sql_files(diff.replace("journal.go", "journal_test.go")), set())
        self.assertEqual(plan.sql_files(diff.replace("WHERE id = ?", "where := 1")), set())
        got = go("neopbx-server/calling/journal.go", sql={"neopbx-server/calling/journal.go"})
        self.assertTrue(got["calling"][1])
        self.assertFalse(got["console"][1])
        self.assertFalse(go("neopbx-server/calling/journal.go")["calling"][1])
        got = go("neopbx-server/console/store/migrations/postgres/0999_x.sql")
        for p in ("", "backup", "console", "console/store"):
            self.assertTrue(got[p][1], p)

    def test_a_split_package_loses_no_test(self):
        everything = again.every_nth(os.path.join(ROOT, "neopbx-server", "console"), 0, 1)
        self.assertGreater(len(everything), 900)
        parts = [again.every_nth(os.path.join(ROOT, "neopbx-server", "console"), i, 3) for i in range(3)]
        self.assertEqual(sorted(sum(parts, [])), everything)

    def test_a_module_of_its_own_wakes_what_imports_it_and_is_not_tested_from_here(self):
        # go test from the server's module fails with "main module does not
        # contain package" for a package of third_party/dave-go
        self.assertIn("third_party/dave-go", SOURCE.modules)
        got = go("neopbx-server/third_party/dave-go/session/session.go")
        self.assertIn("discord", got)
        for picked in (got, go("Makefile", everything=True)):
            self.assertEqual([p for p in picked if p.startswith("third_party/")], [])

    def test_everything_is_every_package_with_tests(self):
        got = go("Makefile", everything=True)
        self.assertEqual(set(got), {p for p in SOURCE.tested if p not in plan.GO_ELSEWHERE})


class Calls(unittest.TestCase):
    def test_the_core_set_is_there_and_covers_what_a_call_must_do(self):
        farm = {t for tests in plan.farm_tests(ROOT).values() for t in tests}
        core = set(areas.CORE_CALLS + areas.CORE_FAX) & farm
        self.assertGreater(len(core), 30)
        for word in ("DID", "Outbound", "Hold", "Transfer", "Queue", "Tone", "Recording", "Fax", "Emergency", "Failsafe",
                     "Restart|Adopt", "Hide", "Anonymous", "Agree", "Sandbox"):
            self.assertTrue([t for t in core if re.search(word, t)], word)
        for f in ("neopbx-server/engine/engine.go", "neopbx-server/voicemail/store.go", "docker/asterisk/versions.env"):
            self.assertLessEqual(core, calls(f)[0])

    def test_the_area_of_a_change_joins_the_core_set(self):
        transfer = calls("neopbx-server/engine/transfer.go")[0]
        self.assertIn("TestMergeMakesAConferenceOfThree", transfer)
        self.assertIn("TestAnEmergencyCallBeforeTheStoreWasReadIsJournalledAsOneOnceItIs", transfer)
        self.assertNotIn("TestAQueueSpeaksWithTheDefaultPromptSet", transfer)
        self.assertIn("TestAQueueSpeaksWithTheDefaultPromptSet", calls("neopbx-server/queues/queue.go")[0])
        self.assertIn("TestAFaxKeepsToTheTopSpeed", calls("neopbx-server/fax/send.go")[0])
        self.assertLess(len(transfer), 250)

    def test_a_changed_call_test_runs(self):
        self.assertIn("TestASilentLineKeepsItsCallsUntilItIsGone", calls("neopbx-server/calls/silent_line_test.go")[0])
        self.assertIn("TestAFaxKeepsToTheTopSpeed", calls("neopbx-server/calls/faxcalls/progress_test.go")[0])

    def test_the_asterisk_tests_beside_the_calls_run_for_their_folder(self):
        self.assertIn("asterisk/...", calls("neopbx-server/asterisk/astconf/dialplan.go")[1])
        self.assertIn("certs/certtest", calls("neopbx-server/certs/manager.go")[1])

    def test_a_route_a_page_and_a_document_place_no_call(self):
        for f in ("neopbx-server/console/routes/people/people.go", "web-ui/src/lib/people/a.ts", "docs/calls.md",
                  "neopbx-server/chat/store.go"):
            self.assertEqual(calls(f), (set(), set()), f)


class NoArea(unittest.TestCase):
    """A test nobody put into an area runs whenever its kind of test does."""

    def test_it_runs_with_its_kind(self):
        from unittest import mock
        with mock.patch.dict(areas.AREAS["restarts"], {"calls": ["adopt"]}):
            names = calls("neopbx-server/voicemail/store.go")[0]
            self.assertIn("TestNobodyStaysInACallAfterAsteriskStoodStillAtARestart", names)
        with mock.patch.dict(areas.AREAS["chat"], {"browser": [], "contract": []}):
            specs, groups = screens("neopbx-server/console/routes/fax/fax.go")
            self.assertIn("chat/chat.spec.ts", specs)
            self.assertIn("chat", groups)
        with mock.patch.object(areas, "CORE_CALLS", areas.CORE_CALLS + ["TestThatWasRenamed"]):
            self.assertNotIn("TestThatWasRenamed", calls("neopbx-server/voicemail/store.go")[0])


class FarmParts(unittest.TestCase):
    """The parts of "calls through Asterisk" on main (#3053)."""

    def test_the_parts_have_every_test_once_and_the_same_length(self):
        shards = plan.farm_parts(ROOT, SECONDS, 6)
        names = [t for s in shards for r in s["runs"] if r["packages"][0].startswith("calls") and r.get("run") and not r.get("env")
                 for t in re.findall(r"Test\w+", r["run"])]
        farm = [t for tests in plan.farm_tests(ROOT).values() for t in tests]
        self.assertEqual(sorted(names), sorted(farm))
        beside = [plan.beside_name({k: v for k, v in r.items() if k != "race"}) for s in shards for r in s["runs"]]
        for _, run in plan.CALL_PACKAGES:
            self.assertEqual(beside.count(plan.beside_name(run)), 1, run)
        for run in plan.FARM_ELSE:
            self.assertEqual(beside.count(plan.beside_name(run)), 1, run)

        def length(shard):
            return sum(sum(SECONDS["calls"].get(t, 12) for t in re.findall(r"Test\w+", r["run"])) / SECONDS["calls_at_once"]
                       if r["packages"][0].startswith("calls") and r.get("run") and not r.get("env")
                       else SECONDS["beside"].get(plan.beside_name({k: v for k, v in r.items() if k != "race"}), 20)
                       for r in shard["runs"])

        lengths = [length(s) for s in shards]
        self.assertLess(max(lengths), 1.5 * sum(lengths) / len(lengths), lengths)

    def test_a_test_without_a_time_is_in_a_part(self):
        parts = plan.fill([(10, "a"), (10, "b"), (1000, "c"), (10, "d")], 3)
        self.assertEqual(sorted(sum(parts, [])), ["a", "b", "c", "d"])


class Screens(unittest.TestCase):
    def test_a_page_runs_its_specs_beside_sign_in_and_no_contract(self):
        specs, contract = screens("web-ui/src/routes/(console)/admin/people/+page.svelte")
        self.assertLessEqual({"signin.spec.ts", "shell/shell.spec.ts", "people/people.spec.ts"}, specs)
        self.assertNotIn("fax/fax.spec.ts", specs)
        self.assertIsNone(contract)

    def test_a_route_runs_the_cases_of_its_area(self):
        specs, contract = screens("neopbx-server/console/routes/fax/fax.go")
        self.assertEqual(contract, ["fax"])
        self.assertIn("fax/fax.spec.ts", specs)

    def test_what_every_page_or_route_is_made_of_runs_everything(self):
        every = set(plan.all_specs(ROOT))
        for f in ("web-ui/kit", "web-ui/src/lib/shell/a.ts", "web-ui/src/lib/api/client.ts", "web-ui/package.json",
                  "web-ui/src/lib/a-new-folder/x.ts", "web-ui/src/routes/+layout.svelte"):
            self.assertEqual(screens(f)[0], every, f)
        for f in ("neopbx-server/console/middleware/auth.go", "neopbx-server/console/server.go",
                  "neopbx-server/openapi/openapi.json", "neopbx-server/a_new_package/x.go"):
            self.assertEqual(screens(f)[1], "all", f)

    def test_a_changed_text_runs_the_pages_that_show_it(self):
        lang = "neopbx-server/console/static/files/lang/de.json"
        with open(os.path.join(ROOT, "web-ui/src/lib/fax/index.ts") if os.path.exists(
                os.path.join(ROOT, "web-ui/src/lib/fax/index.ts")) else os.path.join(
                ROOT, "web-ui/src/lib/settings/tabs/FaxTab.svelte"), encoding="utf-8") as f:
            key = re.search(r"t\('([a-z_]+(?:\.[a-z_]+)+)'", f.read()).group(1)
        self.assertIn("fax/fax.spec.ts", screens(lang, keys={key})[0])
        self.assertNotIn("chat/chat.spec.ts", screens(lang, keys={key})[0])

    def test_a_test_file_changes_no_page(self):
        self.assertEqual(screens("neopbx-server/people_test.go", "neopbx-server/fax/testdata/a.tif"), (set(), []))


if __name__ == "__main__":
    unittest.main()
