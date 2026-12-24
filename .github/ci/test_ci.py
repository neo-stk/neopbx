"""Tests of the path rules (jobs.py) and the verdict of "CI passed"
(passed.py). Run from the repository's root:
python3 -I -m unittest discover -s .github/ci -t .github/ci
"""

import json
import os
import re
import subprocess
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, "..", ".."))
sys.path.insert(0, HERE)

import jobs  # noqa: E402
import main_issues  # noqa: E402
import passed  # noqa: E402

ALL = set(jobs.JOBS)
# The jobs that run for their own paths and the workflow alone
OWN = {j for j in jobs.JOBS if jobs.own_paths_only(j)}
APPLE = {"mobile-ios", "desktop-app-macos", "apps-macos", "mobile-car-ios", "mobile-telecom-ios"}
# Every change to the app runs its calls on a phone and on the desktop.
MOBILE_CALLS = {"mobile-calling-android", "mobile-car-e2e-android", "mobile-push-android", "desktop-app"}
# Every change to the app also builds and tries the desktop packages.
APP_ONLY = {"desktop-packages"}


def run(*files, event="pull_request", workflow=None, keys=None):
    return set(jobs.jobs_for(list(files), event, workflow, keys, root=ROOT))


class Rules(unittest.TestCase):
    def test_a_readme_runs_the_repo_checks_alone(self):
        self.assertEqual(run("README.md"), {"checks"})
        self.assertEqual(run("CHANGELOG.md", "THIRD_PARTY_NOTICES.md"), {"checks"})

    def test_the_emergency_forms_file_runs_every_client_that_reads_it(self):
        for f in ("neopbx-server/numbering/testdata/emergency_forms.json",
                  "neopbx-server/numbering/testdata/emergency_readings.json"):
            got = run(f)
            for job in ("go", "web", "apps", "mobile", "mobile-call-engine"):
                with self.subTest(f=f, job=job):
                    self.assertIn(job, got)

    def test_a_number_plan_runs_every_client_that_reads_the_plans(self):
        got = run("neopbx-server/numbering/countries/fr.json")
        for job in ("go", "web", "apps", "mobile", "mobile-call-engine"):
            self.assertIn(job, got)

    def test_docs_run_the_go_tests_that_read_them(self):
        self.assertEqual(run("docs/webhooks.md"), {"checks", "go", "go-foundation"})

    def test_the_console_alone_needs_no_phone_and_no_install_on_other_systems(self):
        got = run("web-ui/src/routes/people/+page.svelte")
        self.assertEqual(
            got,
            {"checks", "go", "go-foundation", "web", "browser-calls", "e2e", "install",
             "native-install", "helm", "meetings", "apps"},
        )
        for job in ("mobile", "mobile-calling-android", "mobile-push-android", "mobile-car-android",
                    "mobile-telecom-android", "mobile-telecom-ios", "calls", "contract", "vm-image"):
            self.assertNotIn(job, got)

    def test_the_web_caller_s_fax_sender_runs_the_desktop_app_s_fax_test(self):
        # The desktop app opens a printout in the web caller's fax sender, in
        # the caller's sheet: a change there runs the fax test (#1909)
        for path in ("web-ui/src/lib/caller/Sheet.svelte", "web-ui/src/lib/caller/FaxSendSheet.svelte",
                     "web-ui/src/lib/fax/printouts.svelte.ts", "web-ui/src/lib/api/fax.ts",
                     "web-ui/src/routes/(caller)/phone/fax/+page.svelte"):
            self.assertIn("desktop-fax", run(path), path)
        # The rest of the console does not
        self.assertNotIn("desktop-fax", run("web-ui/src/routes/(console)/admin/people/+page.svelte"))

    def test_the_printers_protocol_runs_the_fax_printer_s_jobs(self):
        # The program and the server speak IPP from one package
        self.assertTrue({"desktop-fax", "desktop-app", "desktop-packages", "desktop-app-macos"} <= run("neopbx-server/ipp/client.go"))

    def test_the_phone_app_alone_needs_no_browser_and_no_asterisk_for_browsers(self):
        got = run("apps/mobile/lib/features/calls/call_service.dart")
        self.assertEqual(got, {"checks", "mobile"} | MOBILE_CALLS | APP_ONLY)

    def test_a_mobile_package_runs_its_own_jobs_and_the_app_s(self):
        self.assertEqual(
            run("apps/mobile/packages/car/lib/car.dart"),
            {"checks", "mobile", "mobile-car-android", "mobile-car-ios"} | MOBILE_CALLS | APP_ONLY,
        )
        self.assertEqual(
            run("apps/mobile/packages/telecom/android/src/main/kotlin/A.kt"),
            {"checks", "mobile", "mobile-telecom-android", "mobile-telecom-ios"} | MOBILE_CALLS | APP_ONLY,
        )
        self.assertIn("mobile-call-engine", run("apps/mobile/packages/call_engine/lib/a.dart"))

    def test_the_native_sip_engine_runs_on_every_system(self):
        sip = {"sip-core-linux", "sip-core-macos", "sip-core-windows", "sip-core-android", "sip-core-ios"}
        got = run("apps/mobile/packages/sip_core/native/src/sipcore.c")
        self.assertTrue(sip <= got, got)
        self.assertNotIn("calls", got)
        # Its calls through Asterisk use the server's call test harness.
        got = run("neopbx-server/calls/pbx.go")
        self.assertIn("sip-core-linux", got)
        self.assertNotIn("sip-core-ios", got)
        self.assertNotIn("sip-core-linux", run("apps/mobile/packages/car/lib/car.dart"))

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
            "design/quiet/tokens.json",
            "docker/asterisk/versions.env",
            "neopbx-server/go.mod",
            "VERSION",
        ):
            with self.subTest(f=f):
                self.assertEqual(run("README.md", f), ALL - OWN - set(jobs.NIGHTLY))

    def test_without_its_base_a_workflow_change_runs_every_job_but_the_vm_image(self):
        self.assertEqual(run(".github/workflows/ci.yml"), ALL - {"vm-image"} - set(jobs.NIGHTLY))

    def test_openapi_json_runs_the_jobs_that_read_it(self):
        got = run("neopbx-server/openapi/openapi.json")
        self.assertEqual(got, {"checks", "go", "go-foundation", "contract", "web", "mobile"})
        # The server serves it as it is: installs, calls, browsers and the
        # app's call tests cannot tell
        for job in ("install", "native-install", "helm", "sbc", "calls", "e2e", "browser-calls",
                    "mobile-calling-android", "mobile-push-android", "desktop-app", "asterisk"):
            self.assertNotIn(job, got)

    def test_commands_json_runs_the_go_tests_and_the_checks(self):
        self.assertEqual(run("neopbx-server/pbxcli/commands.json"), {"checks", "go", "go-foundation"})

    def test_texts_the_apps_do_not_take_run_no_app_job(self):
        de = "neopbx-server/console/static/files/lang/de.json"
        web_only = run(de, "neopbx-server/console/static/files/lang/en.json", keys={"people.add.title"})
        self.assertEqual(web_only, set(jobs.LANG_JOBS) - set(jobs.NIGHTLY))
        for job in ("mobile", "mobile-calling-android", "desktop-app", "install", "calls", "helm"):
            self.assertNotIn(job, web_only)

    def test_texts_the_apps_show_run_their_jobs(self):
        de = "neopbx-server/console/static/files/lang/de.json"
        for keys in ({"webcaller.incoming.answer"}, {"mobile.add.address"}, {"api_errors.not_found"},
                     {"server.down"}, None):
            with self.subTest(keys=keys):
                self.assertEqual(run(de, keys=keys), (set(jobs.LANG_JOBS) | set(jobs.APP_JOBS)) - set(jobs.NIGHTLY))

    def test_changed_keys_are_read_from_both_versions_of_a_file(self):
        base = {"meta": {"language": "de"}, "a": {"b": "1", "c": "2"}, "d": "3"}
        head = {"meta": {"language": "xx"}, "a": {"b": "1", "c": "two"}, "e": "4"}
        self.assertEqual(jobs.changed_keys(base, head), {"a.c", "d", "e"})
        self.assertEqual(jobs.changed_keys({}, {"x": {"y": "z"}}), {"x.y"})

    def test_a_pull_request_that_adds_a_route_with_its_texts(self):
        got = run(
            "neopbx-server/console/routes/people/notes.go",
            "neopbx-server/openapi/openapi.json",
            "neopbx-server/pbxcli/commands.json",
            "neopbx-server/console/static/files/lang/en.json",
            "neopbx-server/console/static/files/lang/de.json",
            "web-ui/src/routes/(console)/admin/people/Notes.svelte",
            keys={"people.notes.title", "people.notes.saved"},
        )
        for job in ("go", "go-foundation", "web", "contract", "e2e", "mobile"):
            self.assertIn(job, got)
        for job in ("mobile-calling-android", "mobile-push-android", "mobile-car-e2e-android",
                    "desktop-app", "mobile-call-engine") + tuple(OWN):
            self.assertNotIn(job, got)

    def test_a_github_file_runs_the_jobs_that_name_it(self):
        self.assertEqual(run(".github/gitleaks.toml"), {"checks"})
        self.assertEqual(run(".github/merge/jsonmerge.py"), {"checks"})
        stack = run(".github/test-stack/up.sh")
        self.assertTrue({"calls", "contract", "e2e", "mobile-calling-android"} <= stack, stack)
        self.assertEqual(stack & {"go", "web", "install", "native-install", "helm"}, set())
        apt = run(".github/actions/apt/action.yml")
        # Through the Playwright action, which installs its packages with apt;
        # desktop-calls runs at night only
        self.assertTrue({"e2e", "meetings"} <= apt, apt)
        self.assertNotIn("desktop-calls", apt)
        self.assertNotIn("go", apt)
        # Named by no job: the checks and the Go tests, which read workflows
        self.assertEqual(run(".github/workflows/release.yml"), {"checks"})
        self.assertEqual(run(".github/javascript-allowlist.txt"), {"checks"})

    def test_a_change_inside_one_job_of_the_workflow_runs_that_job(self):
        base = ci_yml()
        wf = ".github/workflows/ci.yml"
        e2e = base.replace("    name: browser tests against a seeded server (${{ matrix.part }} of 3)\n",
                           "    name: browser tests against a seeded server (${{ matrix.part }} of 3)\n    timeout-minutes: 26\n", 1)
        self.assertNotEqual(e2e, base)
        self.assertEqual(run(wf, workflow=(base, e2e)), {"checks", "e2e"})
        passed = base.replace("    name: CI passed\n", "    name: CI passed\n    timeout-minutes: 6\n", 1)
        self.assertNotEqual(passed, base)
        self.assertEqual(run(wf, workflow=(base, passed)), {"checks"})
        changes = base.replace("    name: jobs for these changes\n", "    name: jobs for these changes\n    timeout-minutes: 6\n", 1)
        self.assertNotEqual(changes, base)
        self.assertEqual(run(wf, workflow=(base, changes)), ALL - {"vm-image"} - set(jobs.NIGHTLY))

    def test_a_change_to_static_checks_exercises_all_their_parts(self):
        base = ci_yml()
        workflow = ".github/workflows/static.yml"
        self.assertIn(workflow, base)
        for selected in (run(workflow), run(jobs.WORKFLOW, workflow=(base, base.replace(workflow, workflow + "x")))):
            self.assertTrue({"checks", "go", "web", "mobile"} <= selected, selected)

    def test_a_nightly_job_runs_in_no_pull_request_and_every_night(self):
        for f in ("apps/desktop/src/main.ts", "web-ui/src/app.html", ".github/workflows/ci.yml", "Makefile"):
            with self.subTest(f=f):
                self.assertNotIn("desktop-calls", run(f))
        self.assertNotIn("desktop-calls", jobs.jobs_for(["apps/desktop/src/main.ts"], "push"))
        self.assertIn("desktop-calls", jobs.jobs_for(["apps/desktop/src/main.ts"], "schedule"))
        self.assertIn("desktop-calls", jobs.jobs_for([], "workflow_dispatch"))

    def test_a_path_no_rule_names_runs_everything(self):
        self.assertEqual(run("docs/a.md", "tools/new.sh"), ALL - OWN - set(jobs.NIGHTLY))
        self.assertEqual(run("Makefile"), ALL - OWN - set(jobs.NIGHTLY))

    def test_no_changed_files_and_other_events_run_everything(self):
        self.assertEqual(run(), ALL)
        for event in ("schedule", "workflow_dispatch"):
            self.assertEqual(run("README.md", event=event), ALL)

    def test_a_merge_to_main_runs_the_jobs_of_meeting_pull_requests(self):
        main = {"checks", "go", "web", "contract"}
        self.assertEqual(set(jobs.ON_MAIN), main)
        # and the native install on every system, which a pull request of the
        # server or the console runs on one, and the calls, the PostgreSQL
        # tests and the browser tests, which a pull request merges without
        # waiting for
        server = {"native-install", "calls", "go-foundation", "e2e"}
        self.assertEqual(run("neopbx-server/console/routes/people/people.go", event="push"), main | server)
        self.assertEqual(run("neopbx-server/astconf/dialplan.go", event="push"), main | server)
        # A change of the console alone runs no calls and no PostgreSQL tests
        self.assertEqual(run("web-ui/src/lib/api/people.ts", event="push"),
                         main | {"native-install", "e2e", "apps-macos"})
        self.assertEqual(run(".github/workflows/ci.yml", event="push"), main)
        self.assertTrue(set(jobs.ON_MAIN) <= ALL and set(jobs.ON_MAIN_IF) <= ALL)

    def test_a_merge_that_touches_the_app_builds_it_for_ios_and_macos(self):
        main = set(jobs.ON_MAIN)
        for f in ("apps/mobile/lib/features/calls/call_service.dart",
                  "neopbx-server/openapi/openapi.json",
                  "neopbx-server/console/static/files/lang/de.json",
                  "design/quiet/tokens.json"):
            with self.subTest(f=f):
                want = main | {"mobile", "mobile-ios", "desktop-app-macos"}
                if f.startswith("neopbx-server/"):
                    want |= {"native-install", "calls", "go-foundation", "e2e"}
                self.assertEqual(run(f, event="push"), want)
        self.assertEqual(run("apps/desktop/src/main.ts", event="push"), main | {"apps-macos"})
        # Without the list of merged files, every one of them
        self.assertEqual(run(event="push"), main | set(jobs.ON_MAIN_IF))

    def test_a_merge_of_the_telecom_package_runs_its_ios_tests(self):
        self.assertIn("mobile-telecom-ios",
                      run("apps/mobile/packages/telecom/ios/telecom/Sources/telecom/TelecomCallManager.swift",
                          event="push"))
        self.assertIn("mobile-telecom-ios", run("apps/mobile/packages/telecom/lib/src/platform_telecom.dart",
                                                event="push"))
        self.assertNotIn("mobile-telecom-ios", run("apps/mobile/lib/features/calls/call_service.dart",
                                                   event="push"))

    def test_a_merge_runs_the_phone_app_s_checks_for_what_its_tests_read(self):
        # Two pull requests that were each green met in a test of the app
        # (#1239 and #1265): a merge of anything the app's pull request rule
        # names runs its checks on main
        for f in ("apps/mobile/test/features/calls/emergency_forms_test.dart",
                  "neopbx-server/console/routes/appsignin/routes.go",
                  "neopbx-server/console/contract/testdata/golden/cases/people/list.json"):
            with self.subTest(f=f):
                self.assertIn("mobile", run(f, event="push"))
        for p in jobs.patterns("mobile"):
            probe = p[:-2] + "x" if p.endswith("/**") else p.replace("*", "x")
            with self.subTest(p=p):
                self.assertIn("mobile", run(probe, event="push"))
        self.assertNotIn("mobile", run("neopbx-server/console/routes/people/people.go", event="push"))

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
        self.assertEqual(run(wf, workflow=(base, top)), ALL - {"vm-image"} - set(jobs.NIGHTLY))
        # Without the base, every one of them
        self.assertEqual(run(wf) & OWN, OWN - {"vm-image"})

    def test_an_action_runs_the_apple_jobs_that_use_it(self):
        head = ci_yml()
        flutter = run(".github/actions/flutter/action.yml", workflow=(head, head))
        self.assertTrue({"mobile-ios", "desktop-app-macos", "mobile-car-ios", "mobile-telecom-ios"} <= flutter)
        self.assertNotIn("apps-macos", flutter)
        gradle = run(".github/actions/gradle/mirror.gradle", workflow=(head, head)) & OWN
        self.assertEqual(gradle, {"mobile-car-android", "mobile-telecom-android", "sip-core-android"})
        self.assertEqual(run(".github/actions/apt/action.yml", workflow=(head, head)) & APPLE, set())
        # One action through another: playwright installs its packages with apt
        self.assertIn("apt", jobs.actions_used("uses: ./.github/actions/playwright", root=ROOT))

    def test_a_star_stands_for_one_or_more_folders(self):
        self.assertTrue(jobs.matches("apps/mobile/packages/car/ios/x.swift", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/packages/car/lib/ios.dart", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/ios/x", "apps/mobile/packages/*/ios/**"))

    def test_every_app_job_writes_the_api_client_before_it_builds(self):
        # The client is not in git; flutter build compiles while the build hook
        # runs, and the analyzer runs no hook
        text = ci_yml()
        for job in ("mobile", "mobile-ios"):
            with self.subTest(job=job):
                body = text[text.index("\n  %s:\n" % job) + 1:]
                nxt = re.search(r"^  [a-z0-9-]+:\n", body[1:], re.M)
                body = body[: nxt.start() + 1] if nxt else body
                body = "\n".join(l for l in body.split("\n") if not l.lstrip().startswith("#"))
                gen = body.find("run: dart run tool/gen_api.dart")
                first = re.search(r"flutter (analyze|build|drive|test)\b", body)
                self.assertTrue(0 <= gen < first.start(), "write the API client before the first flutter step")

    def test_every_app_script_writes_the_api_client_before_it_builds(self):
        # flutter build, run and drive compile while the build hook runs, so a
        # script that builds the app must write the client first
        tool = os.path.join(ROOT, "apps", "mobile", "tool")
        scripts = sorted(f for f in os.listdir(tool) if f.startswith("ci_") and f.endswith(".sh"))
        self.assertGreaterEqual(len(scripts), 5)
        for name in scripts:
            with self.subTest(script=name):
                with open(os.path.join(tool, name), encoding="utf-8") as f:
                    text = f.read()
                build = re.search(r"^\s*[^#\n]*\bflutter (build|test|drive|run)\b", text, re.M)
                self.assertIsNotNone(build)
                gen = text.find("\ndart run tool/gen_api.dart\n")
                self.assertTrue(0 <= gen < build.start(), "write the API client before the first flutter build")

    def test_only_the_ci_workflow_gives_the_fax_printer_a_test_release_key(self):
        # A release build of the fax printer program checks desktop updates against the release key
        # alone: the CI's package job adds its own key for its signed test update, nothing else does.
        # The key is made and set in tool/ci_desktop_packages.sh, fax_printer.sh builds it in, and only
        # ci.yml runs that script.
        files = subprocess.run(["git", "ls-files"], cwd=ROOT, capture_output=True, text=True, check=True).stdout.split()
        sets = re.compile(r"\bNEOPBX_TEST_RELEASE_KEY\s*=")
        packages = "apps/mobile/tool/ci_desktop_packages.sh"
        for name in files:
            if name == ".github/ci/test_ci.py" or not name.endswith((".sh", ".yml", ".yaml", ".py", ".ts", ".dart", ".go", ".ps1", ".nsi", ".wxs")):
                continue
            with open(os.path.join(ROOT, name), encoding="utf-8", errors="replace") as f:
                text = f.read()
            with self.subTest(file=name):
                if sets.search(text):
                    self.assertEqual(name, packages, "only the CI's package script sets the test key")
                if "NEOPBX_TEST_RELEASE_KEY" in text:
                    self.assertIn(name, (packages, "apps/mobile/tool/fax_printer.sh"))
                runs = name.endswith((".sh", ".yml", ".yaml", ".ps1", ".py", ".ts"))
                # A comment that names the script runs nothing
                code = "\n".join(l for l in text.splitlines() if not l.lstrip().startswith(("#", "//")))
                if runs and "ci_desktop_packages.sh" in code and name != packages:
                    self.assertIn(name, (".github/workflows/ci.yml", ".github/ci/jobs.py"),
                                  "only ci.yml runs the script that builds with the test key")

    def test_the_vm_image_is_built_for_its_own_parts_only(self):
        self.assertNotIn("vm-image", run(".github/workflows/ci.yml"))
        self.assertNotIn("vm-image", run("neopbx-server/openapi/openapi.json"))
        self.assertNotIn("vm-image", run("neopbx-server/console/routes/people/people.go"))
        for f in ("appliance/build.sh", "install/neopbx.sh", "neopbx-server/updater/apply.go",
                  "neopbx-server/subcommands_update.go", ".github/workflows/vm-image.yml",
                  ".github/actions/vm-image/action.yml"):
            with self.subTest(f=f):
                self.assertIn("vm-image", run(f))
        for event in ("schedule", "workflow_dispatch"):
            self.assertIn("vm-image", run(event=event))
        self.assertNotIn("vm-image", run(event="push"))

    def test_a_bump_of_the_ui_kit_runs_what_a_console_change_runs(self):
        # web-ui/kit is the submodule of neo-stk/ui: a bump changes that one path
        self.assertEqual(run("web-ui/kit"), run("web-ui/src/routes/people/+page.svelte"))

    def test_a_phone_model_runs_what_reads_provisioning_and_installs_after_the_merge(self):
        later = {"install", "native-install", "helm", "meetings", "apps", "browser-calls"}
        for f in ("neopbx-server/provisioning/yealink.go",
                  "neopbx-server/provisioning/vendors/yealink/cp920.json",
                  "neopbx-server/provisioning/snom_c520_calls_test.go"):
            with self.subTest(f=f):
                got = run(f, "docs/provisioning/yealink.md")
                # the calls suite provisions its phone farm, the gateway serves provisioning
                self.assertEqual(got, {"checks", "go", "go-foundation", "contract", "e2e", "calls", "sbc"})
                self.assertEqual(run(f, event="push") & later, later)
        # the phone catalog is read by the web unit tests too
        self.assertIn("web", run("neopbx-server/provisioning/catalog.go"))
        # with any other server file in the same change, everything runs as before
        self.assertTrue(later <= run("neopbx-server/provisioning/yealink.go", "neopbx-server/calling/trunks.go"))

    def test_a_provider_template_runs_what_reads_templates_and_installs_after_the_merge(self):
        later = {"install", "native-install", "helm", "meetings", "apps", "browser-calls", "sbc"}
        f = "neopbx-server/providers/templates/it/eolo.json"
        # the calls suite makes a trunk from the generic template
        self.assertEqual(run(f, "docs/provider-templates.md"),
                         {"checks", "go", "go-foundation", "contract", "e2e", "calls", "web"})
        self.assertEqual(run(f, event="push") & later, later)
        # the template code itself is server code like any other
        self.assertTrue(later <= run("neopbx-server/providers/load.go"))

    def test_the_native_install_runs_on_one_system_for_the_server_and_on_all_for_the_rest(self):
        one, every = ["debian:13"], jobs.NATIVE_SYSTEMS
        self.assertEqual(len(every), 4)
        for files in (["neopbx-server/calling/trunks.go"], ["web-ui/src/routes/people/+page.svelte"],
                      ["neopbx-server/engine/astconf/trunk.go", "docs/webhooks.md"]):
            with self.subTest(files=files):
                self.assertEqual(jobs.native_systems(files), one)
        for files in (["neopbx-server/calling/trunks.go", "install/native/postinst.sh"],
                      ["docker/asterisk/versions.env"], ["neopbx-server/go.mod"], [".github/workflows/ci.yml"],
                      ["deploy/helm/neopbx/values.yaml"], ["a/path/no/rule/names.txt"]):
            with self.subTest(files=files):
                self.assertEqual(jobs.native_systems(files), every)
        for event in ("push", "schedule", "workflow_dispatch"):
            self.assertEqual(jobs.native_systems(["neopbx-server/calling/trunks.go"], event), every)
        self.assertEqual(jobs.native_systems([]), every)

    def test_a_prefix_is_not_a_folder(self):
        # web-ui-kit/ is not web-ui/: unknown, so everything
        self.assertEqual(run("web-ui-kit/a.ts"), ALL - OWN - set(jobs.NIGHTLY))


def ci_yml():
    with open(os.path.join(ROOT, ".github", "workflows", "ci.yml"), encoding="utf-8") as f:
        return f.read()


class MainIssues(unittest.TestCase):
    """The issues of failing checks on main (.github/ci/main_issues.py)."""

    def plan(self, results, open_issues=None, passes=None):
        passes = passes or {}
        return main_issues.plan(results, open_issues or {}, lambda c: passes.get(c),
                                "neo-stk/neopbx", "bad1", "https://run/9")

    def test_a_failing_check_opens_its_issue_with_the_first_bad_commit_s_range(self):
        acts = self.plan({"phone app (checks)": "failure", "repo checks": "success"},
                         passes={"phone app (checks)": "good0"})
        self.assertEqual([(a[0], a[1]) for a in acts], [("create", "CI on main: phone app (checks) fails")])
        self.assertIn("https://github.com/neo-stk/neopbx/compare/good0...bad1", acts[0][2])
        self.assertIn("https://run/9", acts[0][2])

    def test_the_issue_names_the_pull_requests_merged_in_the_range(self):
        subjects = {("good0", "bad1"): [
            "feat: let a server be in France, Italy or Luxembourg (#1265)",
            "chore: bump version to 0.0.211 [version-bump]",
            "fix: place emergency calls from the desktop app with the microphone off (#1239)",
        ]}
        acts = main_issues.plan({"phone app (checks)": "failure"}, {}, lambda c: "good0",
                                "neo-stk/neopbx", "bad1", "https://run/9", lambda a, b: subjects[(a, b)])
        body = acts[0][2]
        self.assertIn("- #1265 feat: let a server be in France, Italy or Luxembourg", body)
        self.assertIn("- #1239 fix: place emergency calls from the desktop app with the microphone off", body)
        self.assertNotIn("bump version", body)
        self.assertLess(body.index("#1265"), body.index("#1239"))

    def test_each_failing_check_has_its_own_issue(self):
        acts = self.plan({"go vet and test (rest-1)": "failure", "contract on sqlite": "timed_out"})
        self.assertEqual(sorted(a[1] for a in acts),
                         ["CI on main: contract on sqlite fails", "CI on main: go vet and test (rest-1) fails"])

    def test_a_check_that_fails_again_comments_on_its_open_issue(self):
        acts = self.plan({"web unit tests": "failure"}, {"CI on main: web unit tests fails": 77})
        self.assertEqual(acts, [("comment", 77, "Still failing at bad1: https://run/9")])

    def test_a_check_that_passes_again_closes_its_issue_and_a_skipped_one_leaves_it(self):
        open_issues = {"CI on main: web unit tests fails": 77, "CI on main: phone app (checks) fails": 78}
        acts = self.plan({"web unit tests": "success", "phone app (checks)": "skipped", "CI passed": "success"},
                         open_issues)
        self.assertEqual(acts, [("close", 77, "Green again at bad1: https://run/9")])

    def test_without_an_earlier_pass_the_issue_says_so(self):
        acts = self.plan({"repo checks": "failure"})
        self.assertIn("No earlier run of a merge passed it", acts[0][2])

    def test_a_failing_nightly_check_opens_an_issue_named_after_it_with_its_step_and_job(self):
        details = {"sip core on iOS": {"steps": ["The example app's call in the simulator"],
                                       "url": "https://github.com/neo-stk/neopbx/actions/runs/9/job/5"}}
        acts = main_issues.plan({"sip core on iOS": "failure", "repo checks": "success"}, {},
                                lambda c: "good0", "neo-stk/neopbx", "bad1", "https://run/9",
                                mode="schedule", details=details)
        self.assertEqual([(a[0], a[1]) for a in acts], [("create", "Nightly CI: sip core on iOS fails")])
        body = acts[0][2]
        self.assertIn("failed in the nightly run of CI on main at bad1", body)
        self.assertIn('Failed step: "The example app\'s call in the simulator"', body)
        self.assertIn("[job log](https://github.com/neo-stk/neopbx/actions/runs/9/job/5)", body)
        self.assertIn("the last nightly run where it passed was at good0", body)

    def test_nightly_and_merge_issues_are_kept_apart(self):
        open_issues = {"CI on main: web unit tests fails": 77, "Nightly CI: web unit tests fails": 88}
        nightly = main_issues.plan({"web unit tests": "success"}, open_issues, lambda c: None,
                                   "neo-stk/neopbx", "bad1", "https://run/9", mode="schedule")
        self.assertEqual(nightly, [("close", 88, "Green again at bad1: https://run/9")])
        self.assertEqual(main_issues.check_of("Nightly CI: web unit tests fails", "schedule"), "web unit tests")
        self.assertIsNone(main_issues.check_of("Nightly CI: web unit tests fails"))
        self.assertIsNone(main_issues.check_of("CI on main: web unit tests fails", "schedule"))

    def test_a_check_that_fails_again_names_its_failed_step_in_the_comment(self):
        acts = main_issues.plan({"web unit tests": "timed_out"}, {"Nightly CI: web unit tests fails": 88},
                                lambda c: None, "neo-stk/neopbx", "bad1", "https://run/9", mode="schedule",
                                details={"web unit tests": {"steps": [], "url": "https://job/1"}})
        self.assertEqual(acts[0][:2], ("comment", 88))
        self.assertIn("No step failed (a time limit or a cancel), [job log](https://job/1).", acts[0][2])

    def test_the_nightly_run_reports_through_the_script(self):
        report = ci_yml()[ci_yml().index("\n  report:\n"):]
        self.assertNotIn("Nightly CI failed", ci_yml())
        self.assertIn("if: (github.event_name == 'push' || github.event_name == 'schedule') && !cancelled()", report)
        self.assertIn("EVENT: ${{ github.event_name }}", report)

    def known(self, workflow):
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, ".github", "workflows"))
            for name, text in workflow.items():
                with open(os.path.join(d, ".github", "workflows", name), "w") as f:
                    f.write(text)
            return main_issues.known_checks(os.path.join(d, ".github", "workflows", "ci.yml"))

    def test_an_issue_whose_check_the_workflow_no_longer_has_closes_and_says_so(self):
        # #2519: "calls through Asterisk (rest)" was split into rest-1 and rest-2
        known = self.known({"ci.yml": (
            "on: push\njobs:\n"
            "  calls:\n    name: calls through Asterisk (${{ matrix.part }})\n"
            "    strategy:\n      fail-fast: false\n      matrix:\n        part: [rest-1, rest-2, fax]\n"
            "  native:\n    name: native install on ${{ matrix.system }}\n"
            "    strategy:\n      matrix:\n        system: ${{ fromJSON(needs.changes.outputs.systems) }}\n"
            "  web:\n    name: web ${{ matrix.check.name }}\n    strategy:\n      matrix:\n        check:\n"
            "          - name: unit tests\n            run: npx vitest run\n"
            "  static:\n    uses: ./.github/workflows/static.yml\n"
            "  helm:\n    name: kubernetes chart and kind install\n"),
            "static.yml": "on: workflow_call\njobs:\n  repo:\n    name: repo checks\n"})
        open_issues = {"CI on main: calls through Asterisk (rest) fails": 2208,
                       "CI on main: calls through Asterisk (fax) fails": 2209,
                       "CI on main: native install on debian:12 fails": 2210,
                       "CI on main: web unit tests fails": 2211,
                       "CI on main: static / repo checks fails": 2212,
                       "CI on main: kubernetes chart and kind install fails": 2213,
                       "CI on main: helm install fails": 2214,
                       "Nightly CI: go test (rest) fails": 2215}
        acts = main_issues.plan({"calls through Asterisk (rest-1)": "success", "calls through Asterisk (rest-2)": "success",
                                 "kubernetes chart and kind install": "skipped"},
                                open_issues, lambda c: None, "neo-stk/neopbx", "bad1", "https://run/9", known=known)
        self.assertEqual([(a[0], a[1]) for a in acts], [("close", 2208), ("close", 2214)])
        self.assertIn('no longer has the check "calls through Asterisk (rest)" at bad1', acts[0][2])
        self.assertIn("https://run/9", acts[0][2])
        # Without the workflow, or without a job in the run, nothing closes for being gone
        self.assertEqual(main_issues.plan({"x": "success"}, open_issues, lambda c: None, "r", "s", "u"), [])
        self.assertEqual(main_issues.plan({}, open_issues, lambda c: None, "r", "s", "u", known=known), [])
        self.assertIsNone(main_issues.known_checks("/nonexistent/ci.yml"))

    def test_every_check_of_the_real_workflow_is_known(self):
        known = main_issues.known_checks(os.path.join(ROOT, ".github", "workflows", "ci.yml"))
        for check in ("calls through Asterisk (rest-1)", "static / repo checks", "vm-image / VM image",
                      "native install on debian:12", "web unit tests", "phone app (checks)", "gateway on arm64",
                      "browser tests against a seeded server (3 of 3)", "repo tests"):
            self.assertTrue(known(check), check)
        for check in ("calls through Asterisk (rest)", "go test (rest-9)", "browser tests against a seeded server (4 of 3)"):
            self.assertFalse(known(check), check)
        report = ci_yml()[ci_yml().index("\n  report:\n"):]
        self.assertIn("            .github/workflows\n", report, "the report job reads the workflows")

    def test_the_last_pass_is_the_newest_earlier_run_where_the_check_passed(self):
        jobs_by_run = {
            3: [{"name": "repo checks", "conclusion": "failure"}],
            2: [{"name": "repo checks", "conclusion": "cancelled"}],
            1: [{"name": "repo checks", "conclusion": "success"}],
            0: [{"name": "repo checks", "conclusion": "success"}],
        }
        runs = [{"id": i, "head_sha": "sha%d" % i} for i in (3, 2, 1, 0)]
        self.assertEqual(main_issues.last_pass("repo checks", runs, lambda i: jobs_by_run[i]), "sha1")
        self.assertIsNone(main_issues.last_pass("web unit tests", runs, lambda i: jobs_by_run[i]))


class CrossTreeReads(unittest.TestCase):
    """A test in one tree that reads a file of another must run when that
    file changes: the phone app's tests read the server's country plans,
    the web unit tests the server's Go sources."""

    def test_the_files_the_phone_app_s_tests_read_run_them(self):
        for f in ("neopbx-server/numbering/countries/de.json", "web-ui/tests/fixtures/smart-paste.json",
                  "neopbx-server/console/contract/testdata/golden/cases/people/list.json",
                  "neopbx-server/console/appsession/testdata/dpop_vectors.json"):
            with self.subTest(f=f):
                self.assertIn("mobile", run(f))

    def test_the_files_the_web_unit_tests_read_run_them(self):
        for f in ("neopbx-server/console/routes/people/people.go", "neopbx-server/auth/permissions.go",
                  "neopbx-server/console/access/nav.go", "neopbx-server/providers/templates/sipgate.json",
                  "neopbx-server/provisioning/catalog.go", "neopbx-server/widget/assets/widget.js",
                  "neopbx-server/console/branding/testdata/contrast-cases.json",
                  "apps/desktop/src/main.ts", "apps/browser-extension/build.ts", "apps/mobile/l10n/keys.json"):
            with self.subTest(f=f):
                self.assertIn("web", run(f))

    def test_every_path_a_test_names_in_another_tree_runs_its_job(self):
        # Paths written as '../../<tree>/...' in the tests of the phone app
        # and of the web app; a bare tree name ('../../neopbx-server' joined
        # later) is named by the tests above instead
        top = r"(neopbx-server|web-ui|apps|docs|design|install|appliance|deploy|docker|relay)"
        literal = re.compile(r"['\"`](?:\.\./)+" + top + r"(/[A-Za-z0-9_./-]+)['\"`]")
        trees = {
            "mobile": ["apps/mobile/test", "apps/mobile/tool", "apps/mobile/integration_test"],
            "web": ["web-ui/tests"],
        }
        missing = []
        for job, dirs in trees.items():
            for d in dirs:
                for base, _, names in os.walk(os.path.join(ROOT, d)):
                    for n in names:
                        if not n.endswith((".dart", ".ts", ".js")):
                            continue
                        with open(os.path.join(base, n), encoding="utf-8", errors="replace") as f:
                            text = f.read()
                        for m in literal.finditer(text):
                            p = (m.group(1) + m.group(2)).rstrip("/")
                            probe = p if os.path.isfile(os.path.join(ROOT, p)) else p + "/x"
                            if job not in run(probe):
                                missing.append("%s reads %s, which does not run %s" % (n, p, job))
        self.assertEqual(missing, [])


class Workflow(unittest.TestCase):
    def test_main_s_run_is_never_cancelled_by_a_newer_merge(self):
        text = ci_yml()
        self.assertIn("  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n", text)

    def test_main_runs_the_phone_app_s_checks_part_alone(self):
        text = ci_yml()
        job = text[text.index("\n  mobile:\n"):]
        include = re.search(r"^        include: (.*)$", job, re.M).group(1)
        on_push, otherwise = re.search(r"github\.event_name == 'push' && '([^']*)' \|\| (\S+)\) \}\}$", include).groups()
        self.assertEqual([p["part"] for p in json.loads(on_push)], ["checks"])
        self.assertEqual(otherwise, "needs.changes.outputs.mobile_parts")
        self.assertIn("      mobile_parts: ${{ steps.jobs.outputs.mobile_parts }}\n", text)

    def test_a_change_of_the_release_key_alone_runs_the_app_s_checks_part_alone(self):
        text = ci_yml()
        start = text.index("          # The server's release key alone")
        snippet = text[start:text.index("          fi\n", start) + len("          fi\n")]
        import subprocess
        import tempfile

        def parts(changed):
            with tempfile.TemporaryDirectory() as tmp:
                with open(os.path.join(tmp, "changed.txt"), "w") as f:
                    f.write("".join(c + "\n" for c in changed))
                out = os.path.join(tmp, "out")
                env = dict(os.environ, RUNNER_TEMP=tmp, GITHUB_OUTPUT=out)
                subprocess.run(["bash", "-euc", snippet], env=env, check=True)
                line = open(out).read().strip()
                return [p["part"] for p in json.loads(line.split("=", 1)[1])]

        self.assertEqual(parts(["neopbx-server/updater/release-key.pub"]), ["checks"])
        self.assertEqual(parts(["neopbx-server/updater/release-key.pub", "apps/mobile/lib/main.dart"]), ["checks", "android"])
        self.assertEqual(parts(["apps/mobile/lib/main.dart"]), ["checks", "android"])
        self.assertEqual(parts([]), ["checks", "android"])

    def test_both_paths_of_a_rename_choose_the_jobs(self):
        text = ci_yml()
        self.assertIn('git diff --name-only --no-renames HEAD^1 HEAD >"$RUNNER_TEMP/changed.txt"', text)
        self.assertIn("--jq '.files[] | .filename, (.previous_filename // empty)'", text)

    def test_the_native_install_takes_its_systems_from_the_changes_job(self):
        text = ci_yml()
        job = text[text.index("\n  native-install:\n"):]
        self.assertIn("        system: ${{ fromJSON(needs.changes.outputs.native_systems) }}\n", job)
        self.assertIn("      native_systems: ${{ steps.jobs.outputs.native_systems }}\n", text)
        self.assertIn('echo "native_systems=$(python3 -I .github/ci/jobs.py --native-systems --event "$GITHUB_EVENT_NAME"', text)

    def test_a_pause_stops_pull_request_runs_only_and_the_verdict_still_runs(self):
        text = ci_yml()
        job = text[text.index("\n  changes:\n"):text.index("\n  checks:\n")]
        self.assertIn("    if: github.event_name != 'pull_request' || vars.PR_RUNS_PAUSED != 'true'\n", job)
        # a skipped "CI passed" would count as passed for a required check
        verdict = text[text.index("\n  passed:\n"):]
        self.assertIn("    if: always()\n", verdict[:verdict.index("    steps:")])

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
        self.assertEqual(set(ids) - {"changes", "static", "passed", "report"}, ALL)
        for job in jobs.JOBS:
            with self.subTest(job=job):
                heavy = job.startswith(("apps", "desktop-", "mobile", "sip-core-")) or job in {
                    "asterisk", "calls", "browser-calls", "e2e", "meetings",
                    "install", "native-install", "vm-image", "helm", "contract", "sbc",
                }
                needs = "[changes, static]" if heavy else "changes"
                want = "  %s:\n    needs: %s\n    if: contains(fromJSON(needs.changes.outputs.jobs), '%s')\n" % (job, needs, job)
                self.assertIn(want, text)
        needs = re.search(r"^  passed:\n    needs: \[([^\]]*)\]", text, re.M).group(1)
        self.assertEqual({n.strip() for n in needs.split(",")}, set(ids) - {"passed", "report"})

    def test_only_static_checks_gate_the_heavy_jobs(self):
        _, workflow = jobs.blocks(ci_yml())
        self.assertIn("needs: changes\n", workflow["static"])
        self.assertIn("jobs: ${{ needs.changes.outputs.jobs }}", workflow["static"])
        with open(os.path.join(ROOT, ".github", "workflows", "static.yml"), encoding="utf-8") as source:
            text = source.read()
        _, parts = jobs.blocks(text)
        self.assertNotIn("    if:", parts["repo"].split("steps:")[0])
        for part in ("go", "web", "mobile"):
            self.assertIn("if: contains(fromJSON(inputs.jobs), '%s')" % part, parts[part])
        for command in ("gofmt -l .", "go vet ./...", "npm run lint", "flutter analyze", "shellcheck:"):
            self.assertIn(command, text)
        for command in ("go test ", "npx vitest", "flutter test", "unittest discover", "install/test/unit.sh"):
            self.assertNotIn(command, text)
            self.assertIn(command, ci_yml())

    def test_only_main_reports_issues_after_the_verdict(self):
        _, workflow = jobs.blocks(ci_yml())
        self.assertNotIn("write", workflow["passed"])
        self.assertIn("needs: passed", workflow["report"])
        self.assertIn("if: always() && github.ref == 'refs/heads/main'", workflow["report"])
        # Each check's issue opens or closes on its own result, in both kinds of run
        self.assertIn("run: python3 -I .github/ci/main_issues.py", workflow["report"])


def need(result, **outputs):
    return {"result": result, "outputs": outputs}


def needs_for(expected, results=None):
    n = {"changes": need("success", jobs=json.dumps(expected)), "static": need("success")}
    for job in jobs.JOBS:
        n[job] = need("success" if job in expected else "skipped")
    for job, r in (results or {}).items():
        n[job] = r if isinstance(r, dict) else need(r)
    return n


def _workflow_jobs(text):
    """The jobs of a workflow file by name, each as its text (two-space job keys under jobs:)."""
    jobs, current = {}, None
    for line in text.split("\njobs:\n", 1)[1].split("\n"):
        m = re.match(r"^  ([A-Za-z0-9_-]+):\s*$", line)
        if m:
            current = m.group(1)
            jobs[current] = []
        elif current:
            jobs[current].append(line)
    return {name: "\n".join(lines) for name, lines in jobs.items()}


def _steps(job):
    """A job's steps, each as its text."""
    return [part for part in re.split(r"\n(?=      - )", job) if part.startswith("      - ")]


class DesktopRelease(unittest.TestCase):
    """The desktop release workflow (#1519): the key only where it signs, on a tag; no secret in a build
    job; each system's packages compared with its own build job's sums before anything is signed."""

    WORKFLOW = ".github/workflows/desktop-release.yml"
    BUILD = ".github/workflows/desktop-release-build.yml"

    def read(self, name):
        with open(os.path.join(ROOT, name), encoding="utf-8") as f:
            return f.read()

    def rules(self, text, build):
        """What breaks in the workflow text and the build workflow text, as a list of reasons."""
        broken = []
        jobs = _workflow_jobs(text)
        on = text.split("\npermissions:", 1)[0]
        if "pull_request" in on or "workflow_run" in on:
            broken.append("a trigger other than a tag push or a dry run by hand")
        publish = ("if: steps.v.outputs.publish == 'true'", "if: needs.check.outputs.publish == 'true'")
        keyed = [(job, step) for job, body in jobs.items() for step in _steps(body) if "secrets.RELEASE_SIGNING_KEY" in step]
        if sorted(job for job, _ in keyed) != ["check", "sign"]:
            broken.append("the key outside the key test and the signing step")
        for _, step in keyed:
            if not any(cond in step for cond in publish):
                broken.append("the key in a step that runs without a tag push")
        if "secrets" in build:
            broken.append("a secret in the build workflow")
        for part in ("linux", "windows", "macos"):
            call = jobs.get(part, "")
            if "uses: ./.github/workflows/desktop-release-build.yml" not in call or f"part: {part}" not in call:
                broken.append(f"no build job of its own for {part}")
            if "secrets" in call:
                broken.append(f"a secret handed to the {part} build")
        sign = _steps(jobs.get("sign", ""))
        if "pattern:" in jobs.get("sign", "") or "merge-multiple" in jobs.get("sign", ""):
            broken.append("artifacts merged by a pattern")
        for part in ("linux", "windows", "macos"):
            if not any(f"name: desktop-release-{part}\n" in step and f"path: parts/{part}" in step for step in sign):
                broken.append(f"the {part} artifact not taken by its name into its own folder")

        def first(pred):
            return next((i for i, step in enumerate(sign) if pred(step)), None)

        check = first(lambda step: "desktop_release_check.sh" in step
                      and all(f"needs.{p}.outputs.sums" in step for p in ("linux", "windows", "macos")))
        signs = [i for i, step in enumerate(sign) if re.search(r"releasesign\"? desktop -dir", step)]
        if check is None or not signs or min(signs) < check:
            broken.append("no compare with the build jobs' sums before the sign")
        if re.search(r"go run \./cmd/releasesign (desktop|keygen)", jobs.get("sign", "")):
            broken.append("releasesign compiled in a signing step")
        built = first(lambda step: "go mod verify" in step and "go build -o \"$RUNNER_TEMP/releasesign\"" in step)
        if built is None or "secrets." in sign[built] or (signs and built > min(signs)):
            broken.append("releasesign not built before the key, in a step of its own")
        pub = first(lambda step: "gh release create" in step)
        verify = [i for i, step in enumerate(sign) if "desktop-verify" in step]
        if pub is None or not verify or pub < max(verify) or "needs.check.outputs.commit" not in sign[pub]:
            broken.append("publish not after the check, or without the tag check")
        if pub is not None and "--latest=false" not in sign[pub]:
            broken.append("the desktop release made the repo's latest")
        if "git merge-base --is-ancestor" not in jobs.get("check", "") or "fetch-depth: 0" not in jobs.get("check", ""):
            broken.append("a tag not checked against main")
        # What ships: Windows and Linux; macOS is built and checked, not signed or published
        moved = " ".join(re.findall(r"^\s*mv (parts/.*) dist/\s*$", jobs.get("sign", ""), re.M))
        if "parts/macos" in moved or "parts/linux" not in moved or "parts/windows" not in moved:
            broken.append("macOS in what is signed, or Windows or Linux missing")
        return broken

    def test_the_workflow_keeps_its_rules(self):
        self.assertEqual(self.rules(self.read(self.WORKFLOW), self.read(self.BUILD)), [])

    def test_each_rule_fails_with_its_mutation(self):
        text, build = self.read(self.WORKFLOW), self.read(self.BUILD)
        mutations = {
            "the key outside the key test and the signing step": lambda t, b: (
                t.replace("      - uses: ./.github/actions/go\n\n      # Built",
                          "      - uses: ./.github/actions/go\n        env:\n          K: ${{ secrets.RELEASE_SIGNING_KEY }}\n\n      # Built", 1), b),
            "the key in a step that runs without a tag push": lambda t, b: (
                t.replace("        if: needs.check.outputs.publish == 'true'\n        working-directory: neopbx-server",
                          "        working-directory: neopbx-server", 1), b),
            "a secret in the build workflow": lambda t, b: (t, b.replace("        env:\n          VERSION: ${{ inputs.version }}\n        run: bash",
                                                                       "        env:\n          VERSION: ${{ inputs.version }}\n          T: ${{ secrets.GITHUB_TOKEN }}\n        run: bash", 1)),
            "a secret handed to the windows build": lambda t, b: (
                t.replace("      part: windows\n", "      part: windows\n    secrets: inherit\n", 1), b),
            "artifacts merged by a pattern": lambda t, b: (
                t.replace("          name: desktop-release-linux\n", "          pattern: desktop-release-*\n          merge-multiple: true\n          name: desktop-release-linux\n", 1), b),
            "no compare with the build jobs' sums before the sign": lambda t, b: (
                t.replace("bash apps/mobile/tool/desktop_release_check.sh", "true", 1), b),
            "releasesign compiled in a signing step": lambda t, b: (
                t.replace('"$RUNNER_TEMP/releasesign" desktop -dir ../dist -version "$VERSION" -commit "$COMMIT" "${flags[@]}"\n          "$RUNNER_TEMP/releasesign" desktop-verify -dir ../dist -key updater',
                          'go run ./cmd/releasesign desktop -dir ../dist -version "$VERSION" -commit "$COMMIT" "${flags[@]}"\n          "$RUNNER_TEMP/releasesign" desktop-verify -dir ../dist -key updater', 1), b),
            "the desktop release made the repo's latest": lambda t, b: (t.replace(" --latest=false", "", 1), b),
            "a tag not checked against main": lambda t, b: (t.replace("git merge-base --is-ancestor", "true", 1), b),
            "macOS in what is signed, or Windows or Linux missing": lambda t, b: (
                t.replace("mv parts/linux/* parts/windows/* dist/", "mv parts/linux/* parts/windows/* parts/macos/* dist/", 1), b),
            "a trigger other than a tag push or a dry run by hand": lambda t, b: (t.replace("on:\n", "on:\n  pull_request:\n", 1), b),
        }
        for reason, mutate in mutations.items():
            with self.subTest(reason):
                mt, mb = mutate(text, build)
                self.assertNotEqual((mt, mb), (text, build), "the mutation changed nothing")
                self.assertIn(reason, self.rules(mt, mb))

    def test_the_check_takes_only_the_build_job_s_own_packages(self):
        import tempfile
        sums_script = os.path.join(ROOT, "apps/mobile/tool/desktop_release_sums.sh")
        check_script = os.path.join(ROOT, "apps/mobile/tool/desktop_release_check.sh")
        names = "neopbx-desktop-1.2.0-windows-x64.exe\nneopbx-desktop-1.2.0-windows-x64.msi"
        with tempfile.TemporaryDirectory() as work:
            part = os.path.join(work, "windows")
            os.mkdir(part)
            for name in names.split("\n"):
                with open(os.path.join(part, name), "w") as f:
                    f.write(name)
            sums = subprocess.run(["bash", sums_script, part], capture_output=True, text=True, check=True).stdout.strip()

            def check():
                env = dict(os.environ, SUMS=sums, NAMES=names)
                return subprocess.run(["bash", check_script, part, "windows"], env=env, capture_output=True, text=True).returncode

            self.assertEqual(check(), 0)
            other = os.path.join(part, "neopbx-desktop-1.2.0-linux-amd64.deb")
            with open(other, "w") as f:
                f.write("from the Windows job")
            self.assertEqual(check(), 1, "another system's package in the Windows folder")
            os.remove(other)
            msi = os.path.join(part, "neopbx-desktop-1.2.0-windows-x64.msi")
            with open(msi, "a") as f:
                f.write(" changed")
            self.assertEqual(check(), 1, "a package that is not the one its job made")
            os.remove(msi)
            os.symlink(os.path.join(part, "neopbx-desktop-1.2.0-windows-x64.exe"), msi)
            self.assertEqual(check(), 1, "a link in place of a package")
            os.remove(msi)
            with open(msi, "w") as f:
                f.write("neopbx-desktop-1.2.0-windows-x64.msi")
            self.assertEqual(check(), 0)
            sums, saved = "", sums
            self.assertEqual(check(), 1, "no sums from the build job")
            sums = saved


class ReleaseKey(unittest.TestCase):
    """The release signing key (#2414): a secret of the environment release, which takes only tags. Only a
    job that names that environment reads it, in a workflow no pull request, schedule or other workflow
    starts, and no workflow hands secrets on as a whole."""

    KEY = re.compile(r"secrets\s*\.\s*release_signing_key\b", re.I)
    # The environment on a tag push; a desktop dry run by hand names none and does not read the key
    ON_A_TAG = "${{ github.event_name == 'push' && 'release' || '' }}"

    def workflows(self):
        folder = os.path.join(ROOT, ".github", "workflows")
        out = {}
        for name in sorted(os.listdir(folder)):
            if name.endswith((".yml", ".yaml")):
                with open(os.path.join(folder, name), encoding="utf-8") as f:
                    out[name] = f.read()
        return out

    def rules(self, workflows):
        broken = []
        for name, text in workflows.items():
            # Expressions take names and functions in any case: secrets.release_signing_key, toJson(secrets)
            if re.search(r"secrets\s*:\s*inherit|tojson\(\s*secrets\s*\)|secrets\s*\[", text, re.I):
                broken.append("%s hands on every secret" % name)
            total = len(self.KEY.findall(text))
            if "\njobs:\n" not in text:
                if total:
                    broken.append("%s reads the key outside a job" % name)
                continue
            on, rest = text.split("\njobs:\n", 1)
            # The jobs end at the next top-level key
            end = re.search(r"^[A-Za-z]", rest, re.M)
            jobs = _workflow_jobs("\njobs:\n" + (rest[:end.start()] if end else rest))
            if total > sum(len(self.KEY.findall(body)) for body in jobs.values()):
                broken.append("%s reads the key outside a job" % name)
            keyed = False
            for job, body in jobs.items():
                env = re.search(r"^    environment: (.+)$", body, re.M)
                env = env.group(1).strip() if env else ""
                if env not in ("release", self.ON_A_TAG):
                    if self.KEY.search(body):
                        broken.append("%s: %s reads the key outside the environment release" % (name, job))
                    continue
                keyed = True
                if env == self.ON_A_TAG:
                    steps = _steps(body)
                    for step in steps:
                        if self.KEY.search(step) and "publish == 'true'" not in step:
                            broken.append("%s: %s reads the key in a step that runs without a tag push" % (name, job))
                    # A job-level env: reaches every step, a dry run's too
                    if len(self.KEY.findall(body)) > sum(len(self.KEY.findall(step)) for step in steps):
                        broken.append("%s: %s reads the key outside its steps" % (name, job))
            if keyed and re.search(r"pull_request|schedule|workflow_run|workflow_call", on):
                broken.append("%s: the environment release in a workflow that runs without a tag" % name)
        return broken

    def test_only_the_release_environment_s_jobs_read_the_key(self):
        workflows = self.workflows()
        self.assertEqual(self.rules(workflows), [])
        # Both release workflows read it, in the environment
        for name, jobs_with_key in (("release.yml", ["check", "publish"]), ("desktop-release.yml", ["check", "sign"])):
            jobs = _workflow_jobs(workflows[name])
            self.assertEqual(sorted(j for j, b in jobs.items() if self.KEY.search(b)), jobs_with_key, name)

    def test_each_rule_fails_with_its_mutation(self):
        workflows = self.workflows()
        rel, desk = workflows["release.yml"], workflows["desktop-release.yml"]
        # (reason, workflow, mutated text): one reason may have several mutations
        mutations = [
            ("release.yml: publish reads the key outside the environment release",
             "release.yml", rel.replace("    timeout-minutes: 60\n    environment: release\n", "    timeout-minutes: 60\n", 1)),
            ("desktop-release.yml: sign reads the key outside the environment release",
             "desktop-release.yml", desk.replace("    timeout-minutes: 15\n    environment: " + self.ON_A_TAG + "\n",
                                                  "    timeout-minutes: 15\n", 1)),
            ("ci.yml: changes reads the key outside the environment release",
             "ci.yml", workflows["ci.yml"].replace("    name: jobs for these changes\n",
                                                    "    name: jobs for these changes\n    env:\n      K: ${{ secrets.RELEASE_SIGNING_KEY }}\n", 1)),
            ("desktop-release.yml: sign reads the key in a step that runs without a tag push",
             "desktop-release.yml", desk.replace("        if: needs.check.outputs.publish == 'true'\n        working-directory: neopbx-server",
                                                  "        working-directory: neopbx-server", 1)),
            ("release.yml: the environment release in a workflow that runs without a tag",
             "release.yml", rel.replace("on:\n", "on:\n  pull_request:\n", 1)),
            ("vm-image.yml hands on every secret",
             "vm-image.yml", workflows["vm-image.yml"] + "\n    secrets: inherit\n"),
            ("ci.yml hands on every secret",
             "ci.yml", workflows["ci.yml"].replace("    name: jobs for these changes\n",
                                                    "    name: jobs for these changes\n    env:\n      K: ${{ toJson(secrets) }}\n", 1)),
            ("ci.yml reads the key outside a job",
             "ci.yml", workflows["ci.yml"].replace("\njobs:\n", "\nenv:\n  K: ${{ secrets.RELEASE_SIGNING_KEY }}\n\njobs:\n", 1)),
            ("release.yml reads the key outside a job",
             "release.yml", rel + "\nenv:\n  K: ${{ secrets.RELEASE_SIGNING_KEY }}\n"),
            ("ci.yml: changes reads the key outside the environment release",
             "ci.yml", workflows["ci.yml"].replace("    name: jobs for these changes\n",
                                                    "    name: jobs for these changes\n    env:\n      K: ${{ secrets.Release_Signing_Key }}\n", 1)),
            ("desktop-release.yml: check reads the key outside its steps",
             "desktop-release.yml", desk.replace("    name: the version and the keys\n",
                                                  "    name: the version and the keys\n    env:\n      K: ${{ secrets.RELEASE_SIGNING_KEY }}\n", 1)),
        ]
        for reason, name, text in mutations:
            with self.subTest(reason):
                self.assertNotEqual(text, workflows[name], "the mutation changed nothing")
                self.assertIn(reason, self.rules(dict(workflows, **{name: text})))


class Verdict(unittest.TestCase):
    def test_a_missing_or_skipped_static_gate_fails_the_run(self):
        needs = needs_for(["checks"], {"static": "skipped"})
        self.assertTrue(passed.verdict(needs))
        del needs["static"]
        self.assertTrue(passed.verdict(needs))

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

    def test_a_paused_run_fails_and_says_why(self):
        n = {"changes": need("skipped")}
        for job in jobs.JOBS:
            n[job] = need("skipped")
        problems = passed.verdict(n)
        self.assertEqual(len(problems), 1, problems)
        self.assertIn("PR_RUNS_PAUSED", problems[0])

    def test_a_named_job_ci_passed_does_not_wait_for_fails(self):
        n = needs_for(["checks", "mobile"])
        del n["mobile"]
        self.assertTrue(passed.verdict(n))

    def test_the_vm_image_must_succeed_when_its_parts_changed(self):
        n = needs_for(["checks", "vm-image"], {"vm-image": "skipped"})
        self.assertTrue(passed.verdict(n))
        n["vm-image"] = need("success")
        self.assertEqual(passed.verdict(n), [])


class ReleaseCommitTest(unittest.TestCase):
    """.github/release-commit.sh: Version bump starts Docker publish for a
    commit only when it is a release commit whose image is not published."""

    def run_check(self, subject, version="1.0.0-rc.1", tag_code="404", changelog=None):
        import tempfile

        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, "VERSION"), "w") as f:
                f.write(version + "\n")
            if changelog is None:
                changelog = "## [Unreleased]\n\n---\n\n## [%s] — 2026-12-18\n\n### Added\n- A thing.\n\n---\n" % version
            with open(os.path.join(d, "CHANGELOG.md"), "w") as f:
                f.write(changelog)
            shims = os.path.join(d, "bin")
            os.mkdir(shims)
            # The registry: a token, and the tag's manifest answering tag_code
            with open(os.path.join(shims, "curl"), "w") as f:
                f.write('#!/bin/sh\ncase "$*" in *token*) echo \'{"token":"t"}\' ;; *manifests*) printf %%s "%s" ;; esac\n' % tag_code)
            os.chmod(os.path.join(shims, "curl"), 0o755)
            env = dict(os.environ, PATH=shims + os.pathsep + os.environ["PATH"])
            return subprocess.run(
                [os.path.join(ROOT, ".github", "release-commit.sh"), subject],
                cwd=d, env=env, capture_output=True, text=True,
            )

    def test_a_release_commit_goes_on(self):
        r = self.run_check("chore: release 1.0.0-rc.1")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.run_check("chore: release 1.0.0", version="1.0.0").returncode, 0)

    def test_a_subject_that_does_not_name_this_version_is_refused(self):
        for subject in ("chore: release notes for 1.0.0-rc.1", "chore: release 1.0.0-rc.2", "chore: release 1.0.0-rc.1 "):
            r = self.run_check(subject)
            self.assertEqual(r.returncode, 1, subject)
            self.assertIn("not \"chore: release 1.0.0-rc.1\"", r.stderr)

    def test_a_build_or_another_pre_release_is_refused(self):
        for version in ("1.0.0-rc.1.dev.3", "1.0.1-dev.2", "1.0.0-beta.1"):
            r = self.run_check("chore: release " + version, version=version)
            self.assertEqual(r.returncode, 1, version)
            self.assertIn("is not a release", r.stderr)

    def test_a_published_version_is_not_built_again(self):
        for code in ("200", "500", "000"):
            r = self.run_check("chore: release 1.0.0-rc.1", tag_code=code)
            self.assertEqual(r.returncode, 1, code)
            self.assertIn("are not built again", r.stderr)

    def test_an_empty_changelog_section_is_refused(self):
        r = self.run_check("chore: release 1.0.0-rc.1", changelog="## [1.0.0-rc.1] — 2026-12-18\n\n---\n")
        self.assertEqual(r.returncode, 1)
        self.assertIn("no section for 1.0.0-rc.1 with text", r.stderr)


class Owner(unittest.TestCase):
    """The organisation was renamed from its first name to neo-stk on 20
    December 2026. GitHub redirects git and the API, the registry does not:
    an image, sound pack or download path of the old name answers 403. Every
    registry path and every address the installers, the server and the
    workflows fetch from names the repository's own organisation. The Go
    module path is a name and no address, so it keeps the first name."""

    OWNER = "neo-stk"
    # Made-up owners of the install scripts' tests
    FIXTURES = ("x",)
    PATTERNS = [
        re.compile(r"ghcr\.io/(?:v2/)?([\w.-]+)/neopbx"),
        re.compile(r"/v2/([\w.-]+)/neopbx[\w-]*/blobs/"),
        re.compile(r"repository:([\w.-]+)/neopbx"),
        re.compile(r"(?i)(?:\b|_)repo(?:sitory)?[\"']?\s*(?:=|:-|:)\s*[\"']?([\w.-]+)/neopbx"),
        re.compile(r"(?:https?://(?:www\.)?github\.com|raw\.githubusercontent\.com|api\.github\.com/repos)"
                   r"/([\w.-]+)/(?:neopbx|ui|branding|cla|\.github)\b"),
        re.compile(r"remote-organization-name:\s*([\w.-]+)"),
    ]

    def test_registry_paths_and_addresses_name_the_repository_s_organisation(self):
        lines = subprocess.run(["git", "grep", "-I", "-n", "-e", "neopbx", "-e", "remote-organization-name"],
                               cwd=ROOT, capture_output=True, text=True, check=True).stdout
        bad = []
        for entry in lines.splitlines():
            for pattern in self.PATTERNS:
                for m in pattern.finditer(entry.split(":", 2)[2]):
                    if m.group(1) not in (self.OWNER, *self.FIXTURES):
                        bad.append(entry.split(":", 2)[0] + ":" + entry.split(":", 2)[1] + ": " + m.group(0))
        self.assertEqual(bad, [], "these name another organisation than %s" % self.OWNER)

    def test_the_patterns_find_the_old_name(self):
        old = "neodesk" + "app"
        for text in ("image: ghcr.io/%s/neopbx-asterisk:24" % old, "SERVER_REPO=%s/neopbx" % old,
                     "https://raw.githubusercontent.com/%s/neopbx/main/x" % old,
                     "https://api.github.com/repos/%s/neopbx" % old, "scope=repository:%s/neopbx:pull" % old,
                     "remote-organization-name: %s" % old, "url = https://github.com/%s/ui" % old):
            with self.subTest(text=text):
                self.assertTrue(any(p.search(text) and p.search(text).group(1) == old for p in self.PATTERNS))
        # The Go module path is no address
        self.assertFalse(any(p.search("module github.com/%s/neopbx/relay" % old) for p in self.PATTERNS))


if __name__ == "__main__":
    unittest.main()
