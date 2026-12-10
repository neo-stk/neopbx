"""Tests of the path rules (jobs.py) and the verdict of "CI passed"
(passed.py). Run from the repository's root:
python3 -I -m unittest discover -s .github/ci -t .github/ci
"""

import json
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, "..", ".."))
sys.path.insert(0, HERE)

import jobs  # noqa: E402
import passed  # noqa: E402

ALL = set(jobs.JOBS)
# The jobs that run for their own paths and the workflow alone
OWN = {j for j in jobs.JOBS if jobs.own_paths_only(j)}
APPLE = {"mobile-ios", "desktop-app-macos", "apps-macos", "mobile-car-ios", "mobile-telecom-ios"}
# Every change to the app runs its calls on a phone and on the desktop.
MOBILE_CALLS = {"mobile-calling-android", "mobile-car-e2e-android", "mobile-push-android", "desktop-app"}


def run(*files, event="pull_request", workflow=None):
    return set(jobs.jobs_for(list(files), event, workflow))


class Rules(unittest.TestCase):
    def test_a_readme_runs_the_repo_checks_alone(self):
        self.assertEqual(run("README.md"), {"checks"})
        self.assertEqual(run("CHANGELOG.md", "THIRD_PARTY_NOTICES.md"), {"checks"})

    def test_docs_run_the_go_tests_that_read_them(self):
        self.assertEqual(run("docs/webhooks.md"), {"checks", "go", "go-foundation"})

    def test_the_console_alone_needs_no_phone_and_no_install_on_other_systems(self):
        got = run("web-ui/src/routes/people/+page.svelte")
        self.assertEqual(
            got,
            {"checks", "go", "go-foundation", "web", "browser-calls", "e2e", "install",
             "native-install", "helm", "meetings", "apps", "desktop-calls"},
        )
        for job in ("mobile", "mobile-calling-android", "mobile-push-android", "mobile-car-android",
                    "mobile-telecom-android", "mobile-telecom-ios", "calls", "contract", "vm-image"):
            self.assertNotIn(job, got)

    def test_the_phone_app_alone_needs_no_browser_and_no_asterisk_for_browsers(self):
        got = run("apps/mobile/lib/features/calls/call_service.dart")
        self.assertEqual(got, {"checks", "mobile"} | MOBILE_CALLS)

    def test_a_mobile_package_runs_its_own_jobs_and_the_app_s(self):
        self.assertEqual(
            run("apps/mobile/packages/car/lib/car.dart"),
            {"checks", "mobile", "mobile-car-android", "mobile-car-ios"} | MOBILE_CALLS,
        )
        self.assertEqual(
            run("apps/mobile/packages/telecom/android/src/main/kotlin/A.kt"),
            {"checks", "mobile", "mobile-telecom-android", "mobile-telecom-ios"} | MOBILE_CALLS,
        )
        self.assertIn("mobile-call-engine", run("apps/mobile/packages/call_engine/lib/a.dart"))

    def test_the_desktop_packages_run_for_the_packaging_runners_and_dependencies(self):
        self.assertIn("desktop-packages", run("apps/mobile/packaging/linux/package.sh"))
        self.assertIn("desktop-packages", run("apps/mobile/windows/runner/desktop_tray.cpp"))
        self.assertIn("desktop-packages", run("apps/mobile/pubspec.lock"))
        self.assertNotIn("desktop-packages", run("apps/mobile/lib/main.dart"))
        self.assertNotIn("desktop-packages", run("neopbx-server/go.mod"))

    def test_the_desktop_app_runs_for_the_app_and_the_calling_stack(self):
        self.assertIn("desktop-app", run("apps/mobile/lib/main.dart"))
        self.assertIn("desktop-app", run("apps/mobile/windows/runner/install_key.cpp"))
        self.assertIn("desktop-app", run("neopbx-server/console/sipws/sipws.go"))
        self.assertNotIn("desktop-app", run("web-ui/src/app.html"))

    def test_the_server_s_call_engine_runs_the_phone_app_s_call_tests(self):
        got = run("neopbx-server/engine/pending.go")
        self.assertTrue(MOBILE_CALLS <= got, got)
        self.assertIn("mobile-call-engine", got)
        self.assertNotIn("mobile", got)
        self.assertNotIn("mobile-car-android", got)

    def test_the_server_s_sign_in_runs_the_phone_app_s_sign_in(self):
        for f in (
            "neopbx-server/auth/totp.go",
            "neopbx-server/console/authn/app.go",
            "neopbx-server/console/appsession/store.go",
            "neopbx-server/console/session/session.go",
            "neopbx-server/console/passkeys/passkeys.go",
            "neopbx-server/console/passwordlinks/links.go",
            "neopbx-server/console/routes/appsignin/routes.go",
            "neopbx-server/console/routes/signin/signin.go",
            "neopbx-server/console/routes/identity/signin.go",
        ):
            with self.subTest(f=f):
                got = run(f)
                self.assertIn("mobile", got)
                self.assertNotIn("mobile-calling-android", got)
        self.assertNotIn("mobile", run("neopbx-server/console/routes/tokens/tokens.go"))

    def test_other_server_code_runs_the_server_s_jobs_but_not_the_phone_s(self):
        got = run("neopbx-server/console/routes/people/people.go")
        self.assertIn("contract", got)
        self.assertIn("e2e", got)
        self.assertNotIn("mobile-calling-android", got)
        self.assertNotIn("mobile-telecom-android", got)
        self.assertNotIn("mobile", got)

    def test_shared_files_run_every_job_but_the_ones_for_their_own_paths(self):
        for f in (
            ".github/test-stack/up.sh",
            "neopbx-server/openapi/openapi.json",
            "neopbx-server/pbxcli/commands.json",
            "neopbx-server/console/static/files/lang/de.json",
            "design/quiet/tokens.json",
            "docker/asterisk/versions.env",
            "neopbx-server/go.mod",
            "VERSION",
        ):
            with self.subTest(f=f):
                self.assertEqual(run("README.md", f), ALL - OWN)

    def test_the_workflow_and_its_actions_run_every_job_but_the_vm_image(self):
        for f in (".github/workflows/ci.yml", ".github/actions/apt/action.yml", ".github/actions/flutter/action.yml"):
            with self.subTest(f=f):
                self.assertEqual(run(f), ALL - {"vm-image"})

    def test_a_path_no_rule_names_runs_everything(self):
        self.assertEqual(run("docs/a.md", "tools/new.sh"), ALL - OWN)
        self.assertEqual(run("Makefile"), ALL - OWN)

    def test_no_changed_files_and_other_events_run_everything(self):
        self.assertEqual(run(), ALL)
        for event in ("schedule", "workflow_dispatch"):
            self.assertEqual(run("README.md", event=event), ALL)

    def test_a_merge_to_main_runs_the_jobs_of_meeting_pull_requests(self):
        main = {"checks", "go", "web", "contract"}
        self.assertEqual(set(jobs.ON_MAIN), main)
        self.assertEqual(run("neopbx-server/console/routes/people/people.go", event="push"), main)
        self.assertEqual(run(".github/workflows/ci.yml", event="push"), main)
        self.assertTrue(set(jobs.ON_MAIN) <= ALL and set(jobs.ON_MAIN_IF) <= ALL)

    def test_a_merge_that_touches_the_app_builds_it_for_ios_and_macos(self):
        main = set(jobs.ON_MAIN)
        for f in ("apps/mobile/lib/features/calls/call_service.dart",
                  "neopbx-server/openapi/openapi.json",
                  "neopbx-server/console/static/files/lang/de.json",
                  "design/quiet/tokens.json"):
            with self.subTest(f=f):
                self.assertEqual(run(f, event="push"), main | {"mobile-ios", "desktop-app-macos"})
        self.assertEqual(run("apps/desktop/src/main.ts", event="push"), main | {"apps-macos"})
        # Without the list of merged files, every one of them
        self.assertEqual(run(event="push"), main | set(jobs.ON_MAIN_IF))

    def test_the_app_s_dart_code_runs_no_apple_job_in_a_pull_request(self):
        got = run("apps/mobile/lib/features/calls/call_service.dart")
        self.assertIn("mobile", got)
        self.assertIn("desktop-app", got)
        self.assertEqual(got & APPLE, set())
        for f in ("neopbx-server/openapi/openapi.json", "neopbx-server/console/static/files/lang/de.json",
                  "design/quiet/tokens.json", "web-ui/src/app.html"):
            with self.subTest(f=f):
                self.assertEqual(run(f) & APPLE, set())

    def test_native_code_and_plugins_run_their_apple_jobs(self):
        cases = {
            "apps/mobile/ios/Runner/Info.plist": {"mobile-ios"},
            "apps/mobile/ios/Podfile": {"mobile-ios"},
            "apps/mobile/macos/Runner/AppDelegate.swift": {"desktop-app-macos"},
            "apps/mobile/lib/core/platform/desktop_platform.dart": {"desktop-app-macos"},
            "apps/mobile/pubspec.lock": {"mobile-ios", "desktop-app-macos"},
            "apps/mobile/pubspec.yaml": {"mobile-ios", "desktop-app-macos"},
            "apps/mobile/packages/telecom/ios/Classes/A.swift": {"mobile-ios", "mobile-telecom-ios"},
            "apps/mobile/packages/car/ios/neopbx_car/Sources/B.swift": {"mobile-ios", "mobile-car-ios"},
            "apps/mobile/packages/car/lib/car.dart": {"mobile-car-ios"},
            "apps/desktop/electron-builder.yml": {"apps-macos"},
            "web-ui/static/fonts/a.woff2": {"apps-macos"},
        }
        for f, want in cases.items():
            with self.subTest(f=f):
                self.assertEqual(run(f) & APPLE, want)

    def test_a_workflow_change_runs_an_apple_job_only_when_its_own_part_changed(self):
        base = ci_yml()
        wf = ".github/workflows/ci.yml"

        def changed(head):
            return run(wf, workflow=(base, head)) & OWN

        # Another job's block, or the table in the head comment
        other = base.replace("    name: contract on ${{ matrix.db }}", "    name: contract on ${{ matrix.db }} (x)")
        self.assertNotEqual(other, base)
        self.assertEqual(changed(other), set())
        comment = base.replace("# path-table-start\n", "# path-table-start\n# a new line\n")
        self.assertEqual(changed(comment), set())
        # Its own block
        ios = base.replace("    name: phone app (ios)\n", "    name: phone app (ios)\n    timeout-minutes: 41\n", 1)
        self.assertNotEqual(ios, base)
        self.assertEqual(changed(ios), {"mobile-ios"})
        # The part before jobs:
        top = base.replace("\npermissions:\n", "\nenv:\n  X: '1'\n\npermissions:\n", 1)
        self.assertNotEqual(top, base)
        self.assertEqual(changed(top), OWN - {"vm-image"})
        # Without the base, every one of them
        self.assertEqual(run(wf) & OWN, OWN - {"vm-image"})

    def test_an_action_runs_the_apple_jobs_that_use_it(self):
        head = ci_yml()
        flutter = run(".github/actions/flutter/action.yml", workflow=(head, head))
        self.assertTrue({"mobile-ios", "desktop-app-macos", "mobile-car-ios", "mobile-telecom-ios"} <= flutter)
        self.assertNotIn("apps-macos", flutter)
        gradle = run(".github/actions/gradle/mirror.gradle", workflow=(head, head)) & OWN
        self.assertEqual(gradle, {"mobile-car-android", "mobile-telecom-android"})
        self.assertEqual(run(".github/actions/apt/action.yml", workflow=(head, head)) & APPLE, set())
        # One action through another: playwright installs its packages with apt
        self.assertIn("apt", jobs.actions_used("uses: ./.github/actions/playwright", root=ROOT))

    def test_a_star_stands_for_one_or_more_folders(self):
        self.assertTrue(jobs.matches("apps/mobile/packages/car/ios/x.swift", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/packages/car/lib/ios.dart", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/ios/x", "apps/mobile/packages/*/ios/**"))

    def test_the_vm_image_is_built_for_its_own_parts_only(self):
        self.assertNotIn("vm-image", run(".github/workflows/ci.yml"))
        self.assertNotIn("vm-image", run("neopbx-server/openapi/openapi.json"))
        self.assertNotIn("vm-image", run("neopbx-server/console/routes/people/people.go"))
        for f in ("appliance/build.sh", "install/neopbx.sh", "neopbx-server/updater/apply.go",
                  "neopbx-server/subcommands_update.go", ".github/workflows/vm-image.yml"):
            with self.subTest(f=f):
                self.assertIn("vm-image", run(f))
        for event in ("schedule", "workflow_dispatch"):
            self.assertIn("vm-image", run(event=event))
        self.assertNotIn("vm-image", run(event="push"))

    def test_a_bump_of_the_ui_kit_runs_what_a_console_change_runs(self):
        # web-ui/kit is the submodule of neodeskapp/ui: a bump changes that one path
        self.assertEqual(run("web-ui/kit"), run("web-ui/src/routes/people/+page.svelte"))

    def test_a_prefix_is_not_a_folder(self):
        # web-ui-kit/ is not web-ui/: unknown, so everything
        self.assertEqual(run("web-ui-kit/a.ts"), ALL - OWN)


def ci_yml():
    with open(os.path.join(ROOT, ".github", "workflows", "ci.yml"), encoding="utf-8") as f:
        return f.read()


class Workflow(unittest.TestCase):
    def test_the_head_comment_holds_the_table_of_the_rules(self):
        text = ci_yml()
        a = text.index("# path-table-start\n") + len("# path-table-start\n")
        b = text.index("# path-table-end")
        self.assertEqual(
            text[a:b].rstrip("\n").split("\n"),
            jobs.table(),
            "run: python3 -I .github/ci/jobs.py --table, and put it between the markers in ci.yml",
        )

    def test_every_job_has_a_rule_and_asks_the_changes_job(self):
        text = ci_yml()
        body = text[text.index("\njobs:\n"):]
        ids = re.findall(r"^  ([a-z0-9-]+):\n", body, re.M)
        self.assertEqual(set(ids) - {"changes", "passed"}, ALL)
        for job in jobs.JOBS:
            with self.subTest(job=job):
                want = "  %s:\n    needs: changes\n    if: contains(fromJSON(needs.changes.outputs.jobs), '%s')\n" % (job, job)
                self.assertIn(want, text)
        needs = re.search(r"^  passed:\n    needs: \[([^\]]*)\]", text, re.M).group(1)
        self.assertEqual({n.strip() for n in needs.split(",")}, set(ids) - {"passed"})


def need(result, **outputs):
    return {"result": result, "outputs": outputs}


def needs_for(expected, results=None):
    n = {"changes": need("success", jobs=json.dumps(expected))}
    for job in jobs.JOBS:
        n[job] = need("success" if job in expected else "skipped")
    for job, r in (results or {}).items():
        n[job] = r if isinstance(r, dict) else need(r)
    return n


class Verdict(unittest.TestCase):
    def test_the_jobs_that_had_to_run_succeeded(self):
        self.assertEqual(passed.verdict(needs_for(["checks", "mobile"])), [])

    def test_a_job_that_had_to_run_but_was_skipped_fails(self):
        problems = passed.verdict(needs_for(["checks", "mobile"], {"mobile": "skipped"}))
        self.assertEqual(len(problems), 1, problems)
        self.assertIn("mobile", problems[0])

    def test_a_failed_or_cancelled_job_fails_even_when_not_asked_for(self):
        for result in ("failure", "cancelled"):
            with self.subTest(result=result):
                self.assertTrue(passed.verdict(needs_for(["checks"], {"e2e": result})))

    def test_without_the_changes_job_nothing_passes(self):
        n = needs_for(["checks"])
        n["changes"] = need("failure")
        self.assertTrue(passed.verdict(n))
        n["changes"] = need("success", jobs="")
        self.assertTrue(passed.verdict(n))
        n["changes"] = need("success", jobs="[]")
        self.assertTrue(passed.verdict(n))

    def test_a_named_job_ci_passed_does_not_wait_for_fails(self):
        n = needs_for(["checks", "mobile"])
        del n["mobile"]
        self.assertTrue(passed.verdict(n))

    def test_the_vm_image_must_succeed_when_its_parts_changed(self):
        n = needs_for(["checks", "vm-image"], {"vm-image": "skipped"})
        self.assertTrue(passed.verdict(n))
        n["vm-image"] = need("success")
        self.assertEqual(passed.verdict(n), [])


if __name__ == "__main__":
    unittest.main()
