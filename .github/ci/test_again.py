"""Tests of the repeated tests (again.py) and of their list (chance_list.py)."""

import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import again  # noqa: E402
import chance_list  # noqa: E402

PKG = again.MODULE + "/x"


def events(*items):
    """go test -json lines: (action, test, output)."""
    out = []
    for action, test, text in items:
        e = {"Action": action, "Package": PKG}
        if test:
            e["Test"] = test
        if text:
            e["Output"] = text
        out.append(json.dumps(e))
    return "\n".join(out)


class Go(unittest.TestCase):
    """again.py go test with a go that says what the case scripts."""

    def go(self, *tries, args=("test", "./x"), names=("go",)):
        """The exit code, the records and the commands of a run whose go
        prints and returns one of tries after the other."""
        with tempfile.TemporaryDirectory() as d:
            for i, (code, text) in enumerate(tries, 1):
                with open(os.path.join(d, "out%d" % i), "w") as f:
                    f.write(text + "\n")
                with open(os.path.join(d, "code%d" % i), "w") as f:
                    f.write(str(code))
            fake = os.path.join(d, "go")
            with open(fake, "w") as f:
                f.write('#!/bin/sh\ncd "$(dirname "$0")"\nn=$(($(cat n 2>/dev/null || echo 0) + 1))\necho $n >n\n'
                        'echo "$*" >>calls\ncat out$n\nexit $(cat code$n)\n')
            os.chmod(fake, 0o755)
            chance = os.path.join(d, "chance")
            env = dict(os.environ, REAL_GO=fake, CHANCE_DIR=chance)
            env.pop("GITHUB_STEP_SUMMARY", None)
            r = subprocess.run([sys.executable, "-I", os.path.join(HERE, "again.py"), *names, *args], env=env,
                               capture_output=True, text=True)
            records = []
            for name in sorted(os.listdir(chance)) if os.path.isdir(chance) else []:
                with open(os.path.join(chance, name)) as f:
                    records.append(json.load(f))
            with open(os.path.join(d, "calls")) as f:
                calls = f.read().splitlines()
        return r.returncode, records, calls, r.stdout

    GOOD = (0, events(("run", "TestA", ""), ("pass", "TestA", ""), ("output", "", "PASS\n"), ("pass", "", "")))
    BAD = (1, events(("run", "TestA", ""), ("pass", "TestA", ""), ("run", "TestHiddenB", ""),
                     ("output", "TestHiddenB", "b.go:1: no\n"), ("fail", "TestHiddenB", ""), ("output", "", "FAIL\n"), ("fail", "", "")))
    B_PASSES = (0, events(("run", "TestHiddenB", ""), ("pass", "TestHiddenB", ""), ("output", "", "PASS\n"), ("pass", "", "")))
    B_FAILS = (1, events(("run", "TestHiddenB", ""), ("fail", "TestHiddenB", ""), ("output", "", "FAIL\n"), ("fail", "", "")))

    def test_a_green_run_is_not_repeated(self):
        code, records, calls, _ = self.go(self.GOOD)
        self.assertEqual((code, records, len(calls)), (0, [], 1))

    def test_a_test_that_passes_on_the_second_try_is_green_and_listed_with_its_log(self):
        code, records, calls, _ = self.go(self.BAD, self.B_PASSES)
        self.assertEqual(code, 0)
        self.assertEqual(len(records), 1)
        self.assertEqual((records[0]["test"], records[0]["second"], records[0]["guard"]),
                         ("neopbx-server/x.TestHiddenB", "passed", True))
        self.assertIn("b.go:1: no", records[0]["log"])
        self.assertIn("-run=^(TestHiddenB)$", calls[1])
        self.assertNotIn("TestA", calls[1])

    def test_a_long_log_keeps_what_the_test_itself_said(self):
        log = "    x_test.go:93: Asterisk keeps [a]\n" + "        [22:37] VERBOSE asterisk.c\n" * 1000 + "--- FAIL: TestX\n"
        kept = again.excerpt(log)
        self.assertTrue(kept.startswith("    x_test.go:93: Asterisk keeps [a]\n[...]\n"))
        self.assertTrue(kept.endswith("--- FAIL: TestX\n"))
        self.assertLessEqual(len(kept), again.LOG_LIMIT)
        self.assertEqual(again.excerpt("short"), "short")

    def test_a_test_that_fails_twice_is_red(self):
        code, records, _, _ = self.go(self.BAD, self.B_FAILS)
        self.assertEqual((code, records[0]["second"]), (1, "failed"))

    def test_a_second_try_that_runs_nothing_is_red(self):
        code, _, _, _ = self.go(self.BAD, (0, events(("output", "", "PASS\n"), ("pass", "", ""))))
        self.assertEqual(code, 1)

    def test_a_binary_that_died_runs_every_test_without_a_result(self):
        died = (2, events(("run", "TestA", ""), ("pass", "TestA", ""), ("run", "TestB", ""),
                          ("output", "TestB", "panic: boom\n"), ("fail", "TestB", ""), ("fail", "", "")))
        c_fails = (1, events(("run", "TestB", ""), ("pass", "TestB", ""), ("run", "TestC", ""), ("fail", "TestC", ""),
                             ("output", "", "FAIL\n"), ("fail", "", "")))
        code, _, calls, out = self.go(died, c_fails)
        self.assertEqual(code, 1)
        self.assertIn("-skip=^(TestA)$", calls[1])
        self.assertNotIn("-run=", calls[1])
        self.assertIn("TestC failed: the first run ended before it", out)

    def test_the_second_try_leaves_memory_for_the_disk(self):
        full = events(("run", "TestA", ""), ("output", "TestA", "write x: no space left on device\n"), ("fail", "TestA", ""),
                      ("output", "", "FAIL\n"), ("fail", "", ""))
        good = events(("run", "TestA", ""), ("pass", "TestA", ""), ("output", "", "PASS\n"), ("pass", "", ""))
        with tempfile.TemporaryDirectory() as d:
            for name, text in (("1", full), ("2", good)):
                with open(os.path.join(d, name), "w") as f:
                    f.write(text + "\n")
            fake = os.path.join(d, "go")
            with open(fake, "w") as f:
                f.write('#!/bin/sh\ncd "$(dirname "$0")"\necho "$TMPDIR" >>dirs\nn=$(wc -l <dirs)\ncat $((n))\n[ $((n)) = 2 ]\n')
            os.chmod(fake, 0o755)
            env = {"TMPDIR": "/disk", "CHANCE_DIR": os.path.join(d, "chance")}
            said = io.StringIO()
            with mock.patch.object(again, "memory_folder", lambda: "/memory"), mock.patch.dict(os.environ, env), \
                    contextlib.redirect_stdout(said):
                os.environ.pop("GITHUB_STEP_SUMMARY", None)
                code = again.run_go(["./x"], go=fake)
            with open(os.path.join(d, "dirs")) as f:
                self.assertEqual(f.read().split(), ["/memory", "/disk"])
            self.assertEqual(code, 0)
            self.assertIn("filled the 2048 MB of memory", said.getvalue())
            self.assertFalse(os.path.exists(os.path.join(d, "chance")), "a full folder is not chance")

    def test_code_that_does_not_compile_is_red_at_once(self):
        code, records, calls, _ = self.go((1, events(("output", "", "FAIL\t%s [build failed]\n" % PKG), ("fail", "", ""))))
        self.assertEqual((code, records, len(calls)), (1, [], 1))

    def test_flags_keep_their_values_and_other_commands_go_to_go(self):
        _, _, calls, _ = self.go(self.GOOD, args=("test", "-race", "-timeout", "20m", "-run", "^TestA$", "./x", "-calls.grep", "a b"))
        self.assertEqual(calls[0], "test -json -race -timeout=20m -count=1 -run=^TestA$ ./x -calls.grep=a b")
        _, _, calls, _ = self.go((0, "x"), args=("list", "./..."))
        self.assertEqual(calls, ["list ./..."])

    def test_a_browser_spec_playwright_repeated_inside_a_go_test_is_listed(self):
        said = "    stack_test.go:771:   1 flaky\n    stack_test.go:771:     [chromium] › e2e/calls/calls.spec.ts:57:1 › a call ───\n" \
               "    stack_test.go:771:   51 passed\n"
        code, records, _, _ = self.go((0, events(("run", "TestW", ""), ("output", "TestW", said.split("\n")[0] + "\n"),
                                                 ("output", "TestW", said.split("\n")[1] + "\n"), ("output", "TestW", said.split("\n")[2] + "\n"),
                                                 ("pass", "TestW", ""), ("output", "", "PASS\n"), ("pass", "", ""))))
        self.assertEqual(code, 0)
        self.assertEqual([r["test"] for r in records], ["[chromium] › e2e/calls/calls.spec.ts:57:1 › a call"])

    def test_the_guards_are_named(self):
        for name in ("TestFailsafeEmergencyCallReachesTheEmergencyTrunk", "TestACallerWhoHidesTheirNumberIsSeenByNobody",
                     "TestWhoeverKeepsMissingTheNoticeIsInNoFile", "TestAnAgentMaySeeOnlyTheirRole"):
            self.assertTrue(again.is_guard(again.MODULE + "/calls", name), name)
        self.assertTrue(again.is_guard(again.MODULE + "/console/access", "TestX"))
        self.assertFalse(again.is_guard(again.MODULE + "/money", "TestRounding"))

    def test_a_command_is_repeated_once(self):
        with tempfile.TemporaryDirectory() as d:
            env = dict(os.environ, CHANCE_DIR=os.path.join(d, "chance"))
            env.pop("GITHUB_STEP_SUMMARY", None)

            def run(script):
                return subprocess.run([sys.executable, "-I", os.path.join(HERE, "again.py"), "command", "contract x", "--",
                                       "sh", "-c", script], env=env, cwd=d, capture_output=True).returncode

            self.assertEqual(run("test -e seen || { touch seen; exit 3; }"), 0)
            self.assertEqual(len(os.listdir(env["CHANCE_DIR"])), 1)
            self.assertEqual(run("echo x >>n; exit 3"), 3)
            with open(os.path.join(d, "n")) as f:
                self.assertEqual(len(f.readlines()), 2)

    def test_an_authority_wrongly_trusted_is_a_guard_with_the_log_of_the_first_failure(self):
        for name, guard, script, code in (
                ("an unknown authority on iOS", True, "test -e seen || { touch seen; echo connected >&2; exit 1; }; echo fine", 0),
                ("an unknown authority on iOS", True, "test -e seen && exit 1; touch seen; echo connected; exit 1", 1),
                ("the native engine on iOS", False, "test -e seen || { touch seen; echo connected; exit 1; }", 0)):
            with self.subTest(name=name, code=code), tempfile.TemporaryDirectory() as d:
                env = dict(os.environ, CHANCE_DIR=os.path.join(d, "chance"))
                env.pop("GITHUB_STEP_SUMMARY", None)
                p = subprocess.run([sys.executable, "-I", os.path.join(HERE, "again.py"), "command", *name.split(), "--",
                                    "sh", "-c", script], env=env, cwd=d, capture_output=True, text=True)
                self.assertEqual(p.returncode, code)
                self.assertIn("connected", p.stdout)
                file, = os.listdir(env["CHANCE_DIR"])
                with open(os.path.join(env["CHANCE_DIR"], file)) as f:
                    r = json.load(f)
                self.assertEqual((r["test"], r["guard"], r["log"], r["second"]),
                                 (name, guard, "connected\n", "failed" if code else "passed"))


class Browser(unittest.TestCase):
    """again.py browser with a Playwright that reports what the case scripts."""

    def play(self, *tries, args=("--project=chromium", "--shard=2/3"), reset=True):
        """The exit code, the records, Playwright's arguments and whether the
        servers were reset. A try is {title: status} of tests in fax/fax.spec.ts
        and chat/chat.spec.ts (titles that begin with "chat")."""
        with tempfile.TemporaryDirectory() as d:
            for i, tests in enumerate(tries, 1):
                files = {}
                for title, status in (tests or {}).items():
                    file = "chat/chat.spec.ts" if title.startswith("chat") else "fax/fax.spec.ts"
                    files.setdefault(file, []).append({"title": title, "file": file, "tests": [{
                        "projectName": "chromium", "status": status,
                        "results": [{"errors": [{"message": "why"}] if status == "unexpected" else []}]}]})
                report = {"suites": [{"title": f, "file": f, "specs": [], "suites": [{"title": "as the owner", "specs": s}]}
                                     for f, s in files.items()]}
                with open(os.path.join(d, "report%d" % i), "w") as f:
                    f.write(json.dumps(report) if tests is not None else "")
                with open(os.path.join(d, "code%d" % i), "w") as f:
                    f.write("1" if tests is None or "unexpected" in tests.values() else "0")
            with open(os.path.join(d, "npx"), "w") as f:
                f.write('#!/bin/sh\necho "$*" >>calls\nn=$(wc -l <calls)\nmkdir -p test-results\n'
                        'cp report$((n)) test-results/e2e.json\nexit $(cat code$((n)))\n')
            os.chmod(os.path.join(d, "npx"), 0o755)
            env = dict(os.environ, PATH=d + ":" + os.environ["PATH"], CHANCE_DIR=os.path.join(d, "chance"))
            env.pop("GITHUB_STEP_SUMMARY", None)
            how = ["--reset", "echo reset >>calls.reset"] if reset else []
            code = subprocess.run([sys.executable, "-I", os.path.join(HERE, "again.py"), "browser", *how, "--", *args],
                                  env=env, cwd=d, capture_output=True).returncode
            records = chance_list.read(env["CHANCE_DIR"]) if os.path.isdir(env["CHANCE_DIR"]) else []
            with open(os.path.join(d, "calls")) as f:
                calls = f.read().splitlines()
            return code, {r["test"]: r["second"] for r in records}, calls, os.path.exists(os.path.join(d, "calls.reset"))

    def test_a_green_run_is_not_repeated(self):
        self.assertEqual(self.play({"a": "expected", "b": "skipped"})[::2], (0, ["playwright test --project=chromium --shard=2/3"]))

    def test_the_whole_file_runs_again_on_servers_as_seeded(self):
        code, records, calls, reset = self.play({"a": "expected", "b": "unexpected", "chat": "expected"},
                                                {"a": "expected", "b": "expected"})
        self.assertEqual((code, reset), (0, True))
        self.assertEqual(calls[1], "playwright test e2e/fax/fax.spec.ts --project=chromium")
        self.assertEqual(records, {"(chromium) e2e/fax/fax.spec.ts › as the owner › b": "passed"})
        # --project takes every word behind it, so no file may follow it
        _, _, calls, _ = self.play({"b": "unexpected"}, {"b": "expected"}, args=("--project", "chromium", "--shard=2/3"))
        self.assertEqual(calls[1], "playwright test e2e/fax/fax.spec.ts --project chromium")
        _, _, calls, _ = self.play({"b": "unexpected"}, {"b": "expected"},
                                   args=("e2e/fax/fax.spec.ts", "e2e/chat", "--project", "firefox", "--workers=1"))
        self.assertEqual(calls[1], "playwright test e2e/fax/fax.spec.ts --project firefox --workers=1")

    def test_what_fails_twice_or_is_not_reached_again_is_red(self):
        self.assertEqual(self.play({"b": "unexpected"}, {"b": "unexpected"})[0], 1)
        # A chain that broke earlier skips the test, or never names it
        self.assertEqual(self.play({"b": "unexpected"}, {"a": "expected", "b": "skipped"})[0], 1)
        self.assertEqual(self.play({"b": "unexpected"}, {"a": "expected"})[0], 1)

    def test_a_test_that_passed_at_first_and_fails_now_is_listed(self):
        code, records, _, _ = self.play({"a": "expected", "b": "unexpected"}, {"a": "unexpected", "b": "expected"})
        self.assertEqual((code, len(records)), (0, 2))

    def test_a_broken_start_and_many_failures_are_red_at_once(self):
        self.assertEqual((self.play(None)[0], len(self.play(None)[2])), (1, 1))
        many = {"t%d" % i: "unexpected" for i in range(again.MOST_SPECS + 1)}
        self.assertEqual(len(self.play(many)[2]), 1)


class Limits(unittest.TestCase):
    def test_a_package_near_its_limit_is_reported(self):
        for took, reported in ((590, True), (400, False)):
            with tempfile.TemporaryDirectory() as d:
                r = again.GoRun()
                r.took = {(again.MODULE + "/calls", ""): took, (again.MODULE + "/calls", "TestA"): 3}
                before = dict(os.environ)
                os.environ.update(RUNNER_TEMP=d, CI="1")
                os.environ.pop("CHANCE_DIR", None)
                os.environ.pop("GITHUB_STEP_SUMMARY", None)
                try:
                    again.keep_times(r, ["-race", "-timeout=12m", "-tags=calls"], False)
                finally:
                    os.environ.clear()
                    os.environ.update(before)
                times = [json.load(open(os.path.join(d, "times", n))) for n in os.listdir(os.path.join(d, "times"))]
                self.assertEqual((times[0]["package"], times[0]["tests"]), ("calls", {"TestA": 3}))
                self.assertEqual(os.path.isdir(os.path.join(d, "chance")), reported)
                if reported:
                    found = chance_list.read(os.path.join(d, "chance"))
                    body = chance_list.body_of(chance_list.merged({}, found, "https://run/1", "2026-12-24"))
                    self.assertIn("`Time limit: go test of calls`: once since 2026-12-24, last on 2026-12-24 in "
                                  "[this run](https://run/1), took 590 of its 720 seconds", body)

    def test_a_job_near_its_limit_is_found_by_its_name(self):
        import limits
        with open(os.path.join(limits.WORKFLOWS, "ci.yml"), encoding="utf-8") as f:
            known = limits.limits(f.read())

        def job(name, minutes, conclusion="success"):
            return {"name": name, "conclusion": conclusion, "started_at": "2026-12-24T10:00:00Z",
                    "completed_at": "2026-12-24T10:%02d:00Z" % minutes}

        found = limits.close([job("calls through Asterisk (3 of 6)", 44), job("calls through Asterisk (2 of 6)", 10),
                              job("web unit tests", 17), job("web unit tests", 17, "cancelled")], known)
        self.assertEqual([f[0] for f in found], ["calls through Asterisk (3 of 6)", "web unit tests"])


class List(unittest.TestCase):
    def rec(self, test, second="passed", guard=False, log=""):
        return {"test": test, "second": second, "guard": guard, "log": log}

    def test_a_test_counts_once_a_run_and_keeps_its_first_day(self):
        s = chance_list.merged({}, [self.rec("a.TestX"), self.rec("a.TestX")], "https://run/1", "2026-12-24")
        self.assertEqual(s["a.TestX"]["count"], 1)
        s = chance_list.merged(chance_list.state_of(chance_list.body_of(s)), [self.rec("a.TestX")], "https://run/2", "2026-12-26")
        self.assertEqual((s["a.TestX"]["count"], s["a.TestX"]["first"], s["a.TestX"]["last"]), (2, "2026-12-24", "2026-12-26"))
        self.assertIn("- [ ] `a.TestX`: 2 times since 2026-12-24, last on 2026-12-26 in [this run](https://run/2)", chance_list.body_of(s))

    def test_a_ticked_line_leaves_the_list(self):
        s = chance_list.merged({}, [self.rec("a.TestX"), self.rec("a.TestY")], "https://run/1", "2026-12-24")
        body = chance_list.body_of(s).replace("- [ ] `a.TestX`", "- [x] `a.TestX`")
        self.assertEqual(list(chance_list.state_of(body)), ["a.TestY"])

    def test_a_failure_twice_is_listed_for_a_guard_alone_with_its_log(self):
        records = [self.rec("a.TestX", "failed"), self.rec("a.TestEmergency", "failed", True, "why")]
        self.assertEqual(list(chance_list.merged({}, records, "u", "d")), ["a.TestEmergency"])
        comments = chance_list.comments_of(records, "https://run/1", "main")
        self.assertEqual(len(comments), 1)
        self.assertIn("```\nwhy\n```", comments[0])

    def test_a_broken_branch_is_not_chance(self):
        for failed, listed in ((5, 6), (6, 1)):
            with tempfile.TemporaryDirectory() as d:
                for i in range(failed):
                    with open(os.path.join(d, "%d.json" % i), "w") as f:
                        json.dump(self.rec("a.TestEmergency%d" % i, "failed", True, "no table"), f)
                with open(os.path.join(d, "9.json"), "w") as f:
                    json.dump(self.rec("a.TestX"), f)
                self.assertEqual(len(chance_list.merged({}, chance_list.read(d), "u", "d")), listed)

    def test_what_a_run_left_cannot_write_markup_mentions_or_end_the_state(self):
        with tempfile.TemporaryDirectory() as d:
            bad = {"test": "x` @owner <img src=x> [a](https://evil) --> \n# h", "second": "passed", "guard": True,
                   "log": "```\n@owner\u001b[31m"}
            for i, r in enumerate((bad, {"test": 5, "second": "passed"}, ["x"], {"test": "a", "second": "maybe"})):
                with open(os.path.join(d, "%d.json" % i), "w") as f:
                    json.dump(r, f)
            with open(os.path.join(d, "9.json"), "w") as f:
                f.write("{")
            records = chance_list.read(d)
        self.assertEqual(len(records), 1)
        for c in "`@<>[]#\n":
            self.assertNotIn(c, records[0]["test"])
        self.assertNotIn("https://", records[0]["test"])
        self.assertNotIn("```", records[0]["log"])
        body = chance_list.body_of(chance_list.merged({}, records, "https://run/1", "2026-12-24"))
        self.assertEqual(body.count("-->"), 1)
        self.assertEqual(len(chance_list.state_of(body)), 1)


if __name__ == "__main__":
    unittest.main()
