"""Tests of the path rules (jobs.py) and the verdict of "CI passed"
(passed.py). Run from the repository's root:
python3 -I -m unittest discover -s .github/ci -t .github/ci
"""

import contextlib
import io
import json
import os
import re
import subprocess
import sys
import unittest
import unittest.mock

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, "..", ".."))
sys.path.insert(0, HERE)

import jobs  # noqa: E402
import main_issues  # noqa: E402
import passed  # noqa: E402

PLANNED, FULL, OWN = set(jobs.PLANNED), set(jobs.FULL), set(jobs.OWN)
ALL = PLANNED | FULL | OWN
WHOLE = ALL - PLANNED


def pick(*files, event="pull_request", workflow=None, keys=None):
    return jobs.pick(list(files), event, workflow, keys, root=ROOT)


def run(*files, **kw):
    return set(pick(*files, **kw)["jobs"])


class Rules(unittest.TestCase):
    def test_documents_run_the_static_checks_alone(self):
        self.assertEqual(run("README.md"), set())
        self.assertEqual(run("CHANGELOG.md", "docs/people.md"), set())
        # but a document a Go test reads runs that test
        self.assertEqual(run("docs/webhooks.md"), {"go-changed"})

    def test_an_emergency_plan_runs_every_client_that_reads_it(self):
        for f in ("neopbx-server/numbering/testdata/emergency_forms.json",
                  "neopbx-server/numbering/testdata/emergency_readings.json",
                  "neopbx-server/numbering/countries/fr.json"):
            with self.subTest(f=f):
                self.assertLessEqual({"go-changed", "web", "apps", "mobile", "mobile-call-engine"}, run(f))
        self.assertIn("calls-changed", run("neopbx-server/numbering/countries/fr.json"))

    def test_a_console_page_runs_its_pages_and_no_calls_install_or_app(self):
        self.assertEqual(run("web-ui/src/routes/(console)/admin/people/+page.svelte"), {"go-changed", "screens-changed", "web"})

    def test_a_server_route_runs_its_tests_its_pages_and_no_calls(self):
        self.assertEqual(run("neopbx-server/console/routes/people/people.go"), {"go-changed", "screens-changed", "web"})

    def test_the_call_engine_runs_calls(self):
        for f in ("neopbx-server/engine/transfer.go", "neopbx-server/asterisk/astconf/dialplan.go",
                  "neopbx-server/pbx/service.go", "neopbx-server/console/sipws/sipws.go", "docker/asterisk/versions.env"):
            with self.subTest(f=f):
                self.assertIn("calls-changed", run(f))

    def test_an_install_a_package_and_another_system_run_for_their_own_files_alone(self):
        cases = {
            "install/neopbx.sh": {"checks", "install", "native-install", "native-walk", "vm-image"},
            "docker/Dockerfile": {"checks", "install", "native-install", "helm"},
            "deploy/helm/neopbx/values.yaml": {"helm"},
            "appliance/build.sh": {"checks", "vm-image"},
            "docker/asterisk/versions.env": {"asterisk"},
            "neopbx-server/updater/apply.go": {"native-install", "native-walk", "vm-image"},
            "neopbx-server/dbupdate/decide.go": {"native-install", "native-walk", "vm-image"},
            "neopbx-server/subcommands_update.go": {"native-install", "native-walk", "vm-image"},
            "neopbx-server/meetings/store.go": {"meetings"},
            "neopbx-server/sites/sites.go": {"sbc"},
            "relay/relay.go": {"checks", "mobile-push-android"},
            "apps/desktop/src/main.ts": {"apps", "apps-macos", "desktop-fax", "web"},
            "apps/mobile/lib/features/calls/call_service.dart": {"mobile", "desktop-app"},
            "apps/mobile/ios/Runner/Info.plist": {"mobile", "desktop-app", "mobile-ios"},
            "apps/mobile/macos/Runner/AppDelegate.swift": {"mobile", "desktop-app", "desktop-app-macos"},
            "apps/mobile/android/app/build.gradle.kts": {"mobile", "desktop-app", "mobile-calling-android"},
            "apps/mobile/windows/runner/main.cpp": {"mobile", "desktop-app", "desktop-packages"},
            "apps/mobile/packages/telecom/lib/a.dart":
                {"mobile", "desktop-app", "mobile-telecom-android", "mobile-telecom-ios"},
            "apps/mobile/packages/sip_core/native/src/sipcore.c":
                {"mobile", "desktop-app"} | {j for j in OWN if j.startswith("sip-core-")},
            "neopbx-server/openapi/openapi.json": {"mobile"},
            "neopbx-server/updater/release-key.pub": {"mobile", "native-install", "native-walk", "vm-image"},
            "neopbx-server/cmd/releasesign/android-certificate.txt": {"mobile", "native-install", "native-walk", "vm-image"},
        }
        for f, want in cases.items():
            with self.subTest(f=f):
                self.assertEqual(run(f) & OWN, want | (run(f) & {"web"}))
        # The Asterisk recipe is no part of the server's image
        self.assertEqual(run("docker/asterisk/versions.env") & {"install", "helm", "native-install"}, set())

    def test_a_tag_that_follows_the_asterisk_recipe_wakes_no_install(self):
        def diff(f, *lines):
            return "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n%s\n" % (f, f, f, f, "\n".join(lines))

        old, new = "image: a:${ASTERISK_TAG:-24.0.0-9d43eb7f240d}", "image: a:${ASTERISK_TAG:-24.0.0-ac865952ee2f}"
        compose, values = "install/compose.yml", "deploy/helm/neopbx/values.yaml"
        both = diff(compose, "-    " + old, "+    " + new) + diff(values, '-  tag: "24.0.0-9d43eb7f240d"', '+  tag: "24.0.0-ac865952ee2f"')
        self.assertEqual(jobs.followers(both), {compose, values})
        self.assertEqual(jobs.followers(diff(compose, "-    " + old, "+    " + new, "+    user: root")), set())
        self.assertEqual(jobs.followers(diff("install/neopbx.sh", "-x", "+ASTERISK_TAG")), set())
        files = ["docker/asterisk/versions.env", compose, values]
        got = jobs.pick(files, root=ROOT, follow=jobs.followers(both))["jobs"]
        self.assertEqual(set(got) & OWN, {"asterisk"})
        self.assertIn("calls-changed", got)
        self.assertIn("install", jobs.pick(files, root=ROOT)["jobs"])

    def test_the_parts_of_a_job_run_for_their_own_files(self):
        def parts(job, *files, **kw):
            return [p["part"] for p in jobs.job_parts(job, pick(*files, **kw))]

        self.assertEqual(parts("mobile", "apps/mobile/lib/main.dart"), ["checks"])
        self.assertEqual(parts("mobile", "apps/mobile/android/app/build.gradle.kts"), ["checks", "android"])
        self.assertEqual(parts("desktop-app", "apps/mobile/lib/main.dart"), ["linux"])
        self.assertEqual(parts("desktop-app", "apps/mobile/windows/runner/main.cpp"), ["linux", "windows"])
        for event in ("push", "schedule", "workflow_dispatch"):
            self.assertEqual(parts("mobile", "apps/mobile/lib/main.dart", event=event), ["checks", "android"])
            self.assertEqual(parts("desktop-app", "apps/mobile/lib/main.dart", event=event), ["linux", "windows"])

    def test_what_differs_on_windows_runs_the_desktop_app_there(self):
        for f in ("apps/mobile/lib/core/logging/app_log.dart", "apps/mobile/lib/features/desktop/policy.dart",
                  "apps/mobile/tool/fax_printer.sh", "neopbx-server/cmd/neopbx-fax-printer/main.go",
                  "neopbx-server/winfiles/x.go", "neopbx-server/fax/document/x.go", "apps/mobile/pubspec.lock"):
            with self.subTest(f=f):
                self.assertIn("windows", [p["part"] for p in jobs.job_parts("desktop-app", pick(f))])
                self.assertIn("desktop-app", run(f))
        self.assertIn("desktop-fax", run("neopbx-server/winfiles/x.go"))
        # The program and the server speak IPP from one package
        self.assertTrue({"desktop-fax", "desktop-app", "desktop-packages"} <= run("neopbx-server/ipp/client.go"))

    def test_a_script_or_a_test_a_job_names_wakes_that_job(self):
        _, blocks = jobs.blocks(ci_yml())
        named = re.compile(r"(?<![\w/-])(?:apps/mobile/)?((?:tool|integration_test|test_driver|test)/[\w./-]+\.(?:sh|dart|py|ps1))\b")
        lost = []
        for job in OWN:
            for step in re.split(r"\n      - ", blocks[job]):
                part = re.search(r"matrix\.part == '(\w+)'", step)
                for path in sorted(set(named.findall(step))):
                    path = "apps/mobile/" + path
                    # The generator of the API client runs in the app's checks on Linux, too
                    if not os.path.isfile(os.path.join(ROOT, path)) or "ShellCheck" in step or path.endswith("/gen_api.dart"):
                        continue
                    got = pick(path)
                    if job not in got["jobs"] or part and job in jobs.PARTS and part.group(1) not in [
                            p["part"] for p in jobs.job_parts(job, got)]:
                        lost.append("%s%s: %s" % (job, " (%s)" % part.group(1) if part else "", path))
        self.assertEqual(lost, [])

    def test_the_native_install_runs_on_one_system_in_a_pull_request_and_on_all_elsewhere(self):
        def systems(event):
            out = dict(l.split("=", 1) for l in jobs.outputs(pick("install/neopbx.sh", event=event)).split("\n"))
            return json.loads(out["native_systems"])

        self.assertEqual(systems("pull_request"), ["debian:13"])
        for event in ("push", "schedule", "workflow_dispatch"):
            self.assertEqual(systems(event), ["debian:12", "debian:13", "ubuntu:22.04", "ubuntu:24.04"])

    def test_texts_the_app_shows_run_its_tests(self):
        de = "neopbx-server/console/static/files/lang/de.json"
        self.assertNotIn("mobile", run(de, keys={"people.add.title"}))
        for keys in ({"webcaller.incoming.answer"}, {"api_errors.not_found"}, {"server.down"}, None):
            with self.subTest(keys=keys):
                self.assertIn("mobile", run(de, keys=keys))

    def test_changed_keys_are_read_from_both_versions_of_a_file(self):
        base = {"meta": {"language": "de"}, "a": {"b": "1", "c": "2"}, "d": "3"}
        head = {"meta": {"language": "xx"}, "a": {"b": "1", "c": "two"}, "e": "4"}
        self.assertEqual(jobs.changed_keys(base, head), {"a.c", "d", "e"})
        self.assertEqual(jobs.changed_keys({}, {"x": {"y": "z"}}), {"x.y"})

    def test_a_file_no_rule_names_and_a_shared_one_run_every_planned_test(self):
        for f in ("Makefile", "web-ui-kit/a.ts", "neopbx-server/go.mod", ".node-version", ".github/ci/plan.py"):
            with self.subTest(f=f):
                got = pick("docs/a.md", f)
                self.assertLessEqual(PLANNED | {"web"}, set(got["jobs"]))
                self.assertEqual(got["plan"]["why"]["go-changed"], "every package")
                self.assertEqual(got["plan"]["screens"][0]["contract"], "all")

    def test_a_github_file_runs_the_jobs_that_use_it(self):
        self.assertEqual(run(".github/gitleaks.toml"), set())
        self.assertEqual(run(".github/workflows/version-bump.yml"), set())
        # a Go test of the updater reads this one
        self.assertEqual(run(".github/workflows/release.yml"), {"go-changed"})
        stack = run(".github/test-stack/contract.sh")
        self.assertIn("screens-changed", stack)
        self.assertEqual(stack & FULL, set(), "the planned jobs stand for the whole suites")
        apt = run(".github/actions/apt/action.yml")
        self.assertIn("screens-changed", apt)  # through the Playwright action

    def test_a_change_inside_one_job_of_the_workflow_runs_that_job(self):
        base, wf = ci_yml(), ".github/workflows/ci.yml"

        def changed(old, new):
            head = base.replace(old, new, 1)
            self.assertNotEqual(head, base)
            return run(wf, workflow=(base, head))

        self.assertEqual(changed("    name: contract on ${{ matrix.db }}\n", "    name: contract on ${{ matrix.db }} x\n"), {"contract"})
        self.assertEqual(changed("    name: phone app (ios)\n", "    name: phone app (ios) x\n"), {"mobile-ios"})
        self.assertEqual(changed("    name: CI passed\n", "    name: CI passed x\n"), set())
        self.assertEqual(changed("# path-table-start\n", "# path-table-start\n# more\n"), set())
        for old, new in (("    name: jobs for these changes\n", "    name: jobs for these changes x\n"),
                         ("\npermissions:\n", "\nenv:\n  X: '1'\n\npermissions:\n")):
            self.assertLessEqual(PLANNED, changed(old, new))

    def test_main_the_night_and_a_run_by_hand_run_everything(self):
        nightly = set(jobs.NIGHTLY) | set(jobs.NOT_ON_MERGE)
        for files in (("neopbx-server/engine/call.go",), ("web-ui/src/app.html",), ()):
            self.assertEqual(run(*files, event="push"), WHOLE - nightly)
            for event in ("schedule", "workflow_dispatch"):
                self.assertEqual(run(*files, event=event), WHOLE)
        self.assertEqual(run("README.md", event="workflow_dispatch"), WHOLE)
        # A merge of documents alone is tested as its pull request was
        self.assertEqual(run("README.md", "docs/people.md", event="push"), set())
        # Every whole suite has a planned job that stands for it
        self.assertEqual(set(jobs.FULL.values()), PLANNED)

    def test_the_macs_of_one_package_run_in_its_pull_request_and_at_night_but_not_on_a_merge(self):
        macs = {"sip-core-macos", "sip-core-ios", "mobile-car-ios", "mobile-telecom-ios"}
        self.assertEqual(set(jobs.NOT_ON_MERGE), macs)
        packages = {"sip_core": {"sip-core-macos", "sip-core-ios"}, "car": {"mobile-car-ios"}, "telecom": {"mobile-telecom-ios"}}
        _, blocks = jobs.blocks(ci_yml())
        for package, own in packages.items():
            f = "apps/mobile/packages/%s/lib/x.dart" % package
            self.assertEqual(run(f) & macs, own)
            self.assertEqual(run(f, event="push") & macs, set())
            self.assertLessEqual(macs, run(f, event="schedule") & run(f, event="workflow_dispatch"))
            self.assertIn("night", pick(f, event="push")["skipped"][min(own)])
            for job in own:
                # Nothing but its own package can break it
                self.assertEqual(jobs.OWN[job], ["apps/mobile/packages/%s/**" % package])
                self.assertIn("runs-on: macos", blocks[job])
                self.assertEqual(set(re.findall(r"apps/mobile/packages/(\w+)", blocks[job])) - {package}, set())
                self.assertNotRegex(blocks[job], r"working-directory: apps/mobile\n|neopbx-server/|web-ui/")

    def test_github_is_asked_again_when_it_fails(self):
        answers = [subprocess.CalledProcessError(1, "gh", stderr="HTTP 502"), '{"a": 1}\n']

        def gh(*_):
            a = answers.pop(0)
            if isinstance(a, Exception):
                raise a
            return a
        with unittest.mock.patch.object(main_issues, "gh", gh), contextlib.redirect_stderr(io.StringIO()) as said:
            self.assertEqual(main_issues.gh_json_lines("api", "x", wait=0), [{"a": 1}])
            self.assertIn("HTTP 502", said.getvalue())
            answers[:] = [subprocess.CalledProcessError(1, "gh")] * 4
            self.assertRaises(subprocess.CalledProcessError, main_issues.gh_json_lines, "api", "x", wait=0)

    def test_a_night_that_fails_a_mac_job_opens_its_issue_and_a_merge_does_not_close_it(self):
        name, repo = "sip core on iOS", "o/r"
        bad = main_issues.plan({name: "failure"}, {}, lambda c: "good0", repo, "bad1", "https://run/9", mode="schedule")
        self.assertEqual([a[:2] for a in bad], [("create", "Nightly CI: sip core on iOS fails")])
        opened = {bad[0][1]: 7}
        known = main_issues.known_checks(os.path.join(ROOT, ".github/workflows/ci.yml"))
        for result, mode, want in (("skipped", "push", []), ("success", "schedule", [("close", 7)])):
            got = main_issues.plan({name: result}, opened, lambda c: None, repo, "sha", "https://run/10", mode=mode, known=known)
            self.assertEqual([a[:2] for a in got], want)

    def test_every_job_that_does_not_run_says_why(self):
        for event in ("pull_request", "push", "schedule"):
            for f in ("README.md", "neopbx-server/engine/call.go", "Makefile"):
                got = pick(f, event=event)
                self.assertEqual(set(got["jobs"]) | set(got["skipped"]), ALL)
                self.assertFalse(set(got["jobs"]) & set(got["skipped"]))
                self.assertTrue(all(got["skipped"].values()) and all(got["jobs"].values()))

    def test_a_star_stands_for_one_or_more_folders(self):
        self.assertTrue(jobs.matches("apps/mobile/packages/car/ios/x.swift", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/packages/car/lib/ios.dart", "apps/mobile/packages/*/ios/**"))
        self.assertFalse(jobs.matches("apps/mobile/ios/x", "apps/mobile/packages/*/ios/**"))

    def test_a_full_run_leaves_runners_for_a_release(self):
        laned = [j for lane in jobs.LANES for j in lane]
        self.assertEqual(len(laned), len(set(laned)))
        text, whole, own = ci_yml(), jobs.lanes(True), jobs.lanes(False)
        _, blocks = jobs.blocks(text)
        for j in OWN - {"web"}:
            with self.subTest(job=j):
                if j in laned:
                    self.assertIn("fromJSON(needs.changes.outputs.lanes)['%s'] }}\n      queue: max" % j, blocks[j])
                    self.assertRegex(whole[j], "^lane-")
                    self.assertEqual(own[j], j)
                else:
                    self.assertRegex(blocks[j], r"max-parallel: \$\{\{ github.event_name == 'pull_request' && 10 \|\| [12] \}\}")
        # Two of the five macOS runners stay free of the jobs in lanes
        mac = {whole[j] for j in laned if "runs-on: macos" in blocks[j]}
        self.assertLessEqual(len(mac), 3)
        self.assertFalse([j for j in laned if whole[j] in mac and "runs-on: macos" not in blocks[j]])


class FlutterSums(unittest.TestCase):
    """What our builds download of Flutter is compared with sums in the repository
    (.github/actions/flutter/sums.json, apps/mobile/android/gradle/verification-metadata.xml), and they are
    those of the version we build with. update_sums.py beside the first writes both."""

    ACTION = os.path.join(ROOT, ".github", "actions", "flutter")

    def pins(self):
        with open(os.path.join(self.ACTION, "sums.json"), encoding="utf-8") as f:
            return json.load(f)

    def test_the_version_and_the_sums_go_together(self):
        pins = self.pins()
        with open(os.path.join(ROOT, "apps", "mobile", "pubspec.yaml"), encoding="utf-8") as f:
            named = {"pubspec.yaml": re.search(r"^  flutter: (\S+)$", f.read(), re.M).group(1)}
        folder = os.path.join(ROOT, ".github", "workflows")
        for name in sorted(os.listdir(folder)):
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                for i, version in enumerate(re.findall(r"^\s*flutter-version: '?([^'\s]+)'?$", f.read(), re.M)):
                    named["%s (%d)" % (name, i + 1)] = version
        for where, version in named.items():
            with self.subTest(where=where):
                self.assertEqual(version, pins["version"], "run .github/actions/flutter/update_sums.py %s" % version)
        self.assertEqual(set(pins["archives"]), {"linux-x64", "macos-arm64", "macos-x64", "windows-x64"})
        for system, archive in pins["archives"].items():
            with self.subTest(system=system):
                self.assertIn("_%s-stable." % pins["version"], archive["archive"])
                self.assertRegex(archive["sha256"], "^[0-9a-f]{64}$")
                self.assertRegex(archive["archive"], "^stable/%s/flutter_[A-Za-z0-9._-]+$" % system.split("-")[0])
        self.assertEqual(len({a["sha256"] for a in pins["archives"].values()}), len(pins["archives"]))

    def test_dart_for_windows_on_arm_is_the_engine_s_and_compared(self):
        pins = self.pins()
        dart, = pins["dart"].values()
        self.assertEqual(dart["archive"], "flutter/%s/dart-sdk-windows-arm64.zip" % pins["engine"])
        self.assertRegex(dart["sha256"], "^[0-9a-f]{64}$")
        with open(os.path.join(self.ACTION, "action.yml"), encoding="utf-8") as f:
            step, = [s for s in re.split(r"^    - ", f.read(), flags=re.M) if "dart-sdk-windows-arm64.zip\"" in s]
        self.assertTrue(0 < step.index("curl.exe") < step.index("$got -cne $dart.sha256") < step.index("7z x"),
                        "compared before anything is unpacked")

    def test_android_s_engine_is_the_sdk_s_and_compared(self):
        import xml.etree.ElementTree as ET
        ns = {"v": "https://schema.gradle.org/dependency-verification"}
        root = ET.parse(os.path.join(ROOT, "apps", "mobile", "android", "gradle", "verification-metadata.xml")).getroot()
        self.assertEqual(root.find("v:configuration/v:verify-metadata", ns).text, "true")
        for trust in root.findall("v:configuration/v:trusted-artifacts/v:trust", ns):
            self.assertIsNone(re.search(trust.get("group"), "io.flutter"), "the engine is not compared")
        engine = "1.0.0-" + self.pins()["engine"]
        seen = set()
        for c in root.findall("v:components/v:component", ns):
            self.assertEqual((c.get("group"), c.get("version")), ("io.flutter", engine))
            files = {a.get("name"): a.find("v:sha256", ns).get("value") for a in c.findall("v:artifact", ns)}
            self.assertEqual(set(files), {"%s-%s.%s" % (c.get("name"), engine, kind) for kind in ("jar", "pom")})
            for value in files.values():
                self.assertRegex(value, "^[0-9a-f]{64}$")
            seen.add(c.get("name"))
        for part in ("arm64_v8a", "armeabi_v7a", "x86_64", "flutter_embedding"):
            self.assertLessEqual({part + "_debug", part + "_profile", part + "_release"}, seen)

    def test_every_job_takes_flutter_through_the_action_that_compares(self):
        files = subprocess.run(["git", "ls-files", ".github"], cwd=ROOT, capture_output=True, text=True, check=True).stdout.split()
        for name in files:
            if name.endswith((".yml", ".yaml")) and name != ".github/actions/flutter/action.yml":
                with open(os.path.join(ROOT, name), encoding="utf-8") as f:
                    self.assertNotIn("subosito/flutter-action", f.read(), name)
        with open(os.path.join(self.ACTION, "action.yml"), encoding="utf-8") as f:
            text = f.read()
        steps = re.split(r"^    - ", text.split("  steps:\n", 1)[1], flags=re.M)
        compared = next(i for i, step in enumerate(steps) if 'sdk.sh" get' in step)
        installs = [i for i, step in enumerate(steps) if "uses: subosito/flutter-action" in step and "dry-run: 'true'" not in step]
        self.assertTrue(installs and compared < min(installs), "Flutter's SDK is compared before it is set up")
        last = steps[-1]
        self.assertTrue(len(steps) - 1 > max(installs) and '"$(command -v flutter)" -ef "$NEOPBX_FLUTTER_CACHE_PATH/flutter/bin/flutter"' in last,
                        "the flutter on the path is looked at last")
        caches = [step for step in steps if "NEOPBX_FLUTTER_CACHE_PATH }}" in step]
        self.assertEqual(len(caches), 2)
        for step in caches:
            self.assertRegex(step, r"key: .+-\$\{\{ runner\.arch \}\}-\$\{\{ steps\.pin\.outputs\.sum \}\}\n")

    def test_a_changed_sdk_is_refused_and_nothing_of_it_unpacked(self):
        import hashlib
        import shutil
        import tarfile
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            shutil.copy(os.path.join(self.ACTION, "sdk.sh"), d)
            sdk = os.path.join(d, "sdk", "flutter", "bin")
            os.makedirs(os.path.join(sdk, "internal"))
            for name, content in (("flutter", "#!/bin/sh\n"), ("internal/engine.version", "abc\n")):
                with open(os.path.join(sdk, name), "w", encoding="utf-8") as f:
                    f.write(content)
                os.chmod(os.path.join(sdk, name), 0o755)
            archive = os.path.join(d, "stable", "linux", "flutter_linux_1.2.3-stable.tar.xz")
            os.makedirs(os.path.dirname(archive))
            with tarfile.open(archive, "w:xz") as t:
                t.add(os.path.join(d, "sdk", "flutter"), "flutter")
            with open(archive, "rb") as f:
                good = f.read()

            def run(version="1.2.3", engine="abc", content=good, sha256=hashlib.sha256(good).hexdigest(),
                    named="stable/linux/flutter_linux_1.2.3-stable.tar.xz"):
                with open(os.path.join(d, "sums.json"), "w", encoding="utf-8") as f:
                    json.dump({"version": "1.2.3", "engine": engine, "archives": {"linux-x64": {
                        "archive": named, "sha256": sha256}}}, f)
                with open(archive, "wb") as f:
                    f.write(content)
                to = tempfile.mkdtemp(dir=d)
                p = subprocess.run(["bash", os.path.join(d, "sdk.sh"), "get", version, "linux-x64", to], capture_output=True,
                                   text=True, env=dict(os.environ, FLUTTER_SUMS_STORAGE="file://" + d))
                return p.returncode, os.listdir(to), p.stderr

            self.assertEqual(run()[:2], (0, ["flutter"]))
            code, there, said = run(content=good + b"x")
            self.assertNotEqual(code, 0)
            self.assertEqual(there, [])
            self.assertIn("Nothing of it was unpacked", said)
            self.assertNotEqual(run(version="1.2.4")[0], 0, "a version without sums")
            self.assertNotEqual(run(engine="abd")[0], 0, "another engine than Android's sums are for")
            for sha256 in ("", "null", "7a62", "Z" * 64):
                with self.subTest(sha256=sha256):
                    code, there, said = run(sha256=sha256)
                    self.assertEqual((code != 0, there), (True, []))
                    self.assertIn("has no SHA-256", said)
            for named in ("stable/linux/../../flutter_linux_1.2.3-stable.tar.xz", "../stable/linux/flutter_linux_1.2.3-stable.tar.xz",
                          "stable/macos/flutter_macos_1.2.3-stable.zip", "stable/linux/flutter_linux/../x.tar.xz", ""):
                with self.subTest(named=named):
                    code, there, said = run(named=named)
                    self.assertEqual((code != 0, there), (True, []))
                    self.assertIn("names no archive", said)

    def test_a_release_takes_flutter_from_no_cache(self):
        # What a cache holds is what a run on main left there after its builds
        for name in ("desktop-release.yml", "desktop-release-build.yml"):
            with open(os.path.join(ROOT, ".github", "workflows", name), encoding="utf-8") as f:
                steps = [step for step in re.split(r"^      - ", f.read(), flags=re.M) if "./.github/actions/flutter\n" in step]
            self.assertEqual(len(steps), 1, name)
            self.assertNotRegex(steps[0], r"(?m)^\s*(pub-)?cache:", name)

    def test_gradle_itself_is_compared(self):
        files = subprocess.run(["git", "ls-files", "*gradle-wrapper.properties"], cwd=ROOT, capture_output=True, text=True, check=True)
        sums = {}
        for name in files.stdout.split():
            with open(os.path.join(ROOT, name), encoding="utf-8") as f:
                text = f.read()
            with self.subTest(file=name):
                self.assertRegex(text, r"(?m)^distributionSha256Sum=[0-9a-f]{64}$")
                url = re.search(r"(?m)^distributionUrl=(.+)$", text).group(1)
                sums.setdefault(url, set()).add(re.search(r"(?m)^distributionSha256Sum=(.+)$", text).group(1))
        self.assertTrue(sums)
        for url, those in sums.items():
            self.assertEqual(len(those), 1, url)


class AppScripts(unittest.TestCase):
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
                first = re.search(r"flutter (analyze|build|drive|test)\b|again\.py flutter", body)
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
                    self.assertIn(name, (".github/workflows/ci.yml", ".github/ci/jobs.py", ".github/ci/test_ci.py"),
                                  "only ci.yml runs the script that builds with the test key")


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
        for check in ("calls through Asterisk (1 of 6)", "static / repo checks", "vm-image / VM image",
                      "native install on debian:12", "web unit tests", "phone app (checks)", "gateway on arm64",
                      "browser tests against a seeded server (3 of 3)", "repo tests"):
            self.assertTrue(known(check), check)
        for check in ("calls through Asterisk (rest-3)", "go test (rest-9)", "browser tests against a seeded server (4 of 3)"):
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

    def test_both_paths_of_a_rename_choose_the_jobs(self):
        text = ci_yml()
        self.assertIn('git diff --name-only --no-renames HEAD^1 HEAD >"$RUNNER_TEMP/changed.txt"', text)
        self.assertIn("--jq '.files[] | .filename, (.previous_filename // empty)'", text)

    def test_the_parts_come_from_the_changes_job(self):
        text = ci_yml()
        _, blocks = jobs.blocks(text)
        out = dict(l.split("=", 1) for l in jobs.outputs(pick("neopbx-server/engine/call.go")).split("\n"))
        for name in out:
            if name != "asterisk":  # read inside the job
                self.assertIn("      %s: ${{ steps.jobs.outputs.%s }}\n" % (name, name), text)
        for job, name in (("go-changed", "go"), ("calls-changed", "calls"), ("screens-changed", "screens"),
                          ("mobile", "mobile_parts"), ("desktop-app", "desktop_parts")):
            self.assertIn("include: ${{ fromJSON(needs.changes.outputs.%s) }}" % name, blocks[job])
        self.assertIn("system: ${{ fromJSON(needs.changes.outputs.native_systems) }}", blocks["native-install"])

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
                light = job in {"checks", "go-changed", "go", "go-foundation", "web"}
                needs = "changes" if light else "[changes, static]"
                want = "  %s:\n    needs: %s\n    if: contains(fromJSON(needs.changes.outputs.jobs), '%s')\n" % (job, needs, job)
                self.assertIn(want, text)
        needs = re.search(r"^  passed:\n    needs: \[([^\]]*)\]", text, re.M).group(1)
        self.assertEqual({n.strip() for n in needs.split(",")}, set(ids) - {"passed", "report"})

    def test_formatting_types_and_vet_stand_before_the_expensive_jobs(self):
        _, workflow = jobs.blocks(ci_yml())
        self.assertIn("needs: changes\n", workflow["static"])
        self.assertIn("parts: ${{ needs.changes.outputs.static }}", workflow["static"])
        with open(os.path.join(ROOT, ".github", "workflows", "static.yml"), encoding="utf-8") as source:
            text = source.read()
        _, parts = jobs.blocks(text)
        self.assertNotIn("    if:", parts["repo"].split("steps:")[0])
        for part in ("go", "web", "mobile", "build", "native"):
            self.assertIn("if: contains(fromJSON(inputs.parts), '%s')" % part, parts[part])
        for command in ("gofmt -l .", "go vet ./...", "go vet -tags calls", "npx eslint", "svelte-check", "prettier --check",
                        "flutter analyze", "shellcheck:", "unittest discover -s .github/ci", "repotool check-js"):
            self.assertIn(command, text)
        for command in ("npx vitest", "flutter test", "npx playwright"):
            self.assertNotIn(command, text)

    def test_the_server_and_the_asterisk_image_are_built_once(self):
        text = ci_yml()
        self.assertNotIn('go build -trimpath -o "$RUNNER_TEMP/bin', text)
        self.assertNotIn("target: image", text.replace(text[text.index("\n  asterisk:\n"):text.index("\n  web:\n")], ""))
        _, blocks = jobs.blocks(text)
        for job, block in blocks.items():
            with self.subTest(job=job):
                self.assertEqual("./.github/actions/built" in block, job in jobs.BUILT)
                if "./.github/actions/asterisk-image" in block:
                    self.assertIn(job, jobs.ASTERISK)

    def test_every_job_that_runs_tests_keeps_what_failed_by_chance(self):
        _, blocks = jobs.blocks(ci_yml())
        names = []
        for job, block in blocks.items():
            if re.search(r"again\.py|ci/go test|npx playwright test|again\.py|npx vitest|contract\.sh|CALLS_PART", block):
                with self.subTest(job=job):
                    m = re.search(r"uses: \./\.github/actions/chance\n        if: \$\{\{ !cancelled\(\) \}\}\n        with:\n          name: (.+)", block)
                    self.assertIsNotNone(m)
                    names.append(m.group(1))
        self.assertGreaterEqual(len(names), 12)
        self.assertEqual(len(names), len(set(names)))

    def test_only_main_reports_issues_after_the_verdict(self):
        _, workflow = jobs.blocks(ci_yml())
        self.assertNotIn("write", workflow["passed"])
        self.assertIn("needs: passed", workflow["report"])
        self.assertIn("if: always() && github.ref == 'refs/heads/main'", workflow["report"])
        # Each check's issue opens or closes on its own result, in both kinds of run
        self.assertIn("run: python3 -I .github/ci/main_issues.py", workflow["report"])


def need(result, **outputs):
    return {"result": result, "outputs": outputs}


def named(*run, **skipped):
    return need("success", jobs=json.dumps(list(run)), why=json.dumps({"run": {j: "x" for j in run}, "skipped": skipped}))


def needs_for(expected, results=None):
    n = {"changes": named(*expected, **{j: "a reason" for j in jobs.JOBS if j not in expected}), "static": need("success")}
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
            name = "macos-signed" if part == "macos" else part
            if not any(f"name: desktop-release-{name}\n" in step and f"path: parts/{part}" in step for step in sign):
                broken.append(f"the {part} artifact not taken by its name into its own folder")

        def first(pred):
            return next((i for i, step in enumerate(sign) if pred(step)), None)

        check = first(lambda step: "desktop_release_check.sh" in step
                      and all(f"needs.{p}.outputs.sums" in step for p in ("linux", "windows", "macos-sign")))
        signs = [i for i, step in enumerate(sign) if re.search(r"releasesign\"? desktop -dir", step)]
        if check is None or not signs or min(signs) < check:
            broken.append("no compare with the build jobs' sums before the sign")
        if re.search(r"go run \./cmd/releasesign (desktop|keygen)", jobs.get("sign", "")):
            broken.append("releasesign compiled in a signing step")
        built = first(lambda step: "go mod verify" in step and "go build -o \"$RUNNER_TEMP/releasesign\"" in step)
        if built is None or "secrets." in sign[built] or (signs and built > min(signs)):
            broken.append("releasesign not built before the key, in a step of its own")
        # Published in a job of its own, from the files the sign job checked last
        files = first(lambda step: "id: files" in step)
        verify = [i for i, step in enumerate(sign) if "desktop-verify" in step]
        publishes = jobs.get("publish", "")
        if [job for job, body in jobs.items() if "gh release create" in body] != ["publish"] or not verify \
                or files is None or files < max(verify) or "needs.sign.result == 'success'" not in publishes \
                or not 0 <= publishes.find('" = "$SUMS" ]') < publishes.find("gh release create") \
                or "needs.check.outputs.commit" not in publishes:
            broken.append("publish not after the check, or without the tag check")
        if "--latest=false" not in publishes:
            broken.append("the desktop release made the repo's latest")
        # The token that may write: on a tag alone, beside no code of the repository's
        if [job for job, body in jobs.items() if re.search(r": write\b|write-all", body)] != ["publish"] \
                or "write" in text.split("\npermissions:", 1)[1].split("\njobs:", 1)[0]:
            broken.append("a token that may write outside the publish job")
        if "needs.check.outputs.publish == 'true' && github.event_name == 'push'" not in publishes.split("steps:", 1)[0]:
            broken.append("a token that may write in a run by hand")
        if re.search(r"actions/checkout|uses: \./|secrets\.|neopbx-server|apps/mobile/", publishes):
            broken.append("code of the repository beside the token that may write")
        if "git merge-base --is-ancestor" not in jobs.get("check", "") or "fetch-depth: 0" not in jobs.get("check", ""):
            broken.append("a tag not checked against main")
        moved = " ".join(re.findall(r"^\s*mv (parts/.*) dist/\s*$", jobs.get("sign", ""), re.M))
        if any(f"parts/{part}/*" not in moved for part in ("linux", "windows", "macos")):
            broken.append("a system missing in what is signed")
        return broken

    def mac_rules(self, text):
        """What breaks about Apple's keys: one job reads them, in the environment of a tag, in steps of a tag
        alone, and after the disk image was compared with the one its build job made."""
        broken = []
        jobs = _workflow_jobs(text)
        if [job for job, body in jobs.items() if "secrets.MACOS_" in body] != ["macos-sign"]:
            broken.append("Apple's keys outside the job that signs with them")
        job = jobs.get("macos-sign", "")
        steps = _steps(job)
        if "environment: ${{ github.event_name == 'push' && 'release' || '' }}" not in job.split("steps:", 1)[0]:
            broken.append("Apple's keys outside the environment release")
        if "secrets." in job.split("steps:", 1)[0]:
            broken.append("Apple's keys outside the steps that need them")
        keyed = [i for i, step in enumerate(steps) if "secrets." in step]
        if any("if: needs.check.outputs.publish == 'true'" not in steps[i] for i in keyed):
            broken.append("Apple's keys in a step that runs without a tag push")
        check = next((i for i, step in enumerate(steps) if "desktop_release_check.sh unsigned macos" in step
                      and "needs.macos.outputs.sums" in step), None)
        if check is None or not keyed or min(keyed) < check:
            broken.append("no compare with the build job's image before Apple's keys")
        if "persist-credentials: false" not in job or "ref: ${{ needs.check.outputs.commit }}" not in job:
            broken.append("macos-sign runs something other than the tag's commit")
        if "mac_sign.sh verify" not in (steps[max(keyed)] if keyed else ""):
            broken.append("the signed image not checked")
        return broken

    def test_apples_keys_keep_their_rules(self):
        text = self.read(self.WORKFLOW)
        self.assertEqual(self.mac_rules(text), [])
        on_a_tag = "        if: needs.check.outputs.publish == 'true'\n        env:\n          MACOS_P12_BASE64"
        for reason, changed in {
            "Apple's keys outside the job that signs with them":
                text.replace("          COMMIT: ${{ needs", "          K: ${{ secrets.MACOS_P12_BASE64 }}\n          COMMIT: ${{ needs", 1),
            "Apple's keys outside the environment release":
                text.replace("    timeout-minutes: 150\n    environment: ${{ github.event_name == 'push' && 'release' || '' }}\n",
                             "    timeout-minutes: 150\n    environment: release\n", 1),
            "Apple's keys outside the steps that need them":
                text.replace("    timeout-minutes: 150\n", "    timeout-minutes: 150\n    env:\n      K: ${{ secrets.MACOS_P12_BASE64 }}\n", 1),
            "Apple's keys in a step that runs without a tag push": text.replace(on_a_tag, "        env:\n          MACOS_P12_BASE64", 1),
            "no compare with the build job's image before Apple's keys":
                text.replace("bash apps/mobile/tool/desktop_release_check.sh unsigned macos", "true", 1),
            "macos-sign runs something other than the tag's commit": text.replace("          persist-credentials: false\n", "", 1),
            "the signed image not checked": text.replace("          bash apps/mobile/tool/mac_sign.sh verify", "          true", 1),
        }.items():
            with self.subTest(reason):
                self.assertNotEqual(changed, text, "the mutation changed nothing")
                self.assertIn(reason, self.mac_rules(changed))

    def android_rules(self, text):
        """What breaks about the Android app's key in the workflow text: it is read by one job alone, on
        a tag, which runs nothing of the repository's, and its APK's certificate is compared twice."""
        broken = []
        jobs = _workflow_jobs(text)
        if [job for job, body in jobs.items() if "secrets.ANDROID_" in body] != ["android-sign"]:
            broken.append("the Android key outside the job that signs with it")
        key = jobs.get("android-sign", "")
        for line in key.splitlines():
            if "secrets." in line and "github.event_name == 'push' &&" not in line:
                broken.append("the Android key without a tag push")
        if re.search(r"actions/checkout|uses: \./|apps/mobile/|neopbx-server", key) or "permissions: {}" not in key:
            broken.append("code of the repository beside the Android key")
        if "secrets" in jobs.get("android", ""):
            broken.append("a secret in the Android build")
        sign = jobs.get("sign", "")
        for job, body in (("android-sign", key), ("sign", sign)):
            if 'apksigner" verify --print-certs' not in body or 'if [ "$got" != "$CERTIFICATE" ]' not in body:
                broken.append("%s does not compare the certificate" % job)
        compared, signed = sign.find('if [ "$got" != "$CERTIFICATE" ]'), sign.find('/releasesign" android -dir')
        if compared < 0 or signed < compared or sign.find("id: files") < signed:
            broken.append("the APK signed into the list, or published, before its certificate is compared")
        return broken

    def test_the_android_key_keeps_its_rules(self):
        text = self.read(self.WORKFLOW)
        self.assertEqual(self.android_rules(text), [])
        store = "          KEYSTORE: ${{ github.event_name == 'push' && secrets.ANDROID_SIGNING_KEYSTORE || '' }}\n"
        compare = 'if [ "$got" != "$CERTIFICATE" ]'
        for reason, changed in {
            "the Android key outside the job that signs with it":
                text.replace("          CODE: ${{ needs", "          K: ${{ secrets.ANDROID_SIGNING_KEYSTORE }}\n          CODE: ${{ needs", 1),
            "the Android key without a tag push": text.replace(store, "          KEYSTORE: ${{ secrets.ANDROID_SIGNING_KEYSTORE }}\n", 1),
            "code of the repository beside the Android key":
                text.replace("    permissions: {}\n", "", 1),
            "android-sign does not compare the certificate": text.replace(compare, "if false", 1),
            "sign does not compare the certificate": "if false".join(text.rsplit(compare, 1)),
        }.items():
            with self.subTest(reason):
                self.assertNotEqual(changed, text, "the mutation changed nothing")
                self.assertIn(reason, self.android_rules(changed))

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
                t.replace('bash apps/mobile/tool/desktop_release_check.sh "parts/', 'true "parts/', 1), b),
            "releasesign compiled in a signing step": lambda t, b: (
                t.replace('"$RUNNER_TEMP/releasesign" desktop -dir ../dist -version "$VERSION" -commit "$COMMIT" "${flags[@]}"\n          "$RUNNER_TEMP/releasesign" desktop-verify -dir ../dist -key updater',
                          'go run ./cmd/releasesign desktop -dir ../dist -version "$VERSION" -commit "$COMMIT" "${flags[@]}"\n          "$RUNNER_TEMP/releasesign" desktop-verify -dir ../dist -key updater', 1), b),
            "the desktop release made the repo's latest": lambda t, b: (t.replace(" --latest=false", "", 1), b),
            "publish not after the check, or without the tag check": lambda t, b: (
                t.replace('" = "$SUMS" ]', '" ]', 1), b),
            "a token that may write outside the publish job": lambda t, b: (
                t.replace("    name: sign and check\n", "    name: sign and check\n    permissions:\n      contents: write\n", 1), b),
            "a token that may write in a run by hand": lambda t, b: (
                t.replace(" && github.event_name == 'push' }}\n    name: publish", " }}\n    name: publish", 1), b),
            "code of the repository beside the token that may write": lambda t, b: (
                t.replace("  publish:\n", "  publish:\n    # neopbx-server\n", 1), b),
            "a tag not checked against main": lambda t, b: (t.replace("git merge-base --is-ancestor", "true", 1), b),
            "a system missing in what is signed": lambda t, b: (
                t.replace("mv parts/linux/* parts/windows/* parts/macos/* dist/", "mv parts/linux/* parts/windows/* dist/", 1), b),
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

    def test_documents_alone_pass_with_the_static_checks(self):
        self.assertEqual(passed.verdict(needs_for([])), [])
        self.assertTrue(passed.verdict(needs_for([], {"static": "failure"})))

    def test_a_job_left_out_without_a_reason_fails(self):
        n = needs_for(["checks"])
        n["changes"] = named("checks", **{j: "a reason" for j in jobs.JOBS if j not in ("checks", "e2e")})
        problems = passed.verdict(n)
        self.assertEqual(problems, ["e2e: neither named to run nor left out with a reason"])

    def test_the_summary_says_what_ran_and_why_the_rest_did_not(self):
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            out = os.path.join(d, "summary.md")
            env = dict(os.environ, NEEDS=json.dumps(needs_for(["checks"], {"checks": "failure"})), GITHUB_STEP_SUMMARY=out)
            code = subprocess.run([sys.executable, "-I", os.path.join(HERE, "passed.py")], env=env, capture_output=True).returncode
            text = open(out, encoding="utf-8").read()
        self.assertEqual(code, 1)
        self.assertIn("| checks | failure | x |", text)
        self.assertIn("| e2e | a reason |", text)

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


class MainPush(unittest.TestCase):
    """The commits workflows push to main: with the deploy key of the environment main-push, which takes
    only main, and without starting a workflow (.github/push-main.sh)."""

    KEY = re.compile(r"\bMAIN_PUSH_KEY\b", re.I)
    ENVIRONMENT = "    environment:\n      name: main-push\n      deployment: false\n"
    STEP = "        env:\n          MAIN_PUSH_KEY: ${{ secrets.MAIN_PUSH_KEY }}\n        run: .github/push-main.sh"
    # The jobs that push, and how their commits' subjects begin
    JOBS = {("version-bump.yml", "bump-patch"): "chore: bump version",
            ("native-pins.yml", "pin"): "chore: pin the native install to ",
            ("soundpacks.yml", "publish"): "chore: pin the sound packs of ",
            ("speech-engine.yml", "publish"): "chore: pin the speech engine of "}

    def workflows(self):
        folder = os.path.join(ROOT, ".github", "workflows")
        out = {}
        for name in sorted(os.listdir(folder)):
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                out[name] = f.read()
        return out

    def rules(self, workflows):
        broken = []
        for name, text in workflows.items():
            code = "\n".join(l for l in text.split("\n") if not l.lstrip().startswith("#"))
            on, _, rest = code.partition("\njobs:\n")
            jobs = _workflow_jobs("\njobs:\n" + rest)
            if "git push" in code:
                broken.append("%s pushes past .github/push-main.sh" % name)
            if self.KEY.search(on):
                broken.append("%s reads the key outside a job" % name)
            for job, body in jobs.items():
                pushes = (name, job) in self.JOBS
                if not pushes:
                    if self.KEY.search(body) or "main-push" in body or "push-main.sh" in body:
                        broken.append("%s: %s has the key, its environment or the push" % (name, job))
                    continue
                if self.ENVIRONMENT not in body + "\n":
                    broken.append("%s: %s does not name the environment main-push" % (name, job))
                steps = [s for s in _steps(body) if self.KEY.search(s) or "push-main.sh" in s]
                if len(steps) != 1 or not steps[0].rstrip().endswith(self.STEP) or \
                        len(self.KEY.findall(body)) != len(self.KEY.findall(self.STEP)):
                    broken.append("%s: %s reads the key outside the step that only pushes" % (name, job))
                only = re.search(r"^  push:\n    branches: \[main\]\n*$", on.split("\non:\n", 1)[1].split("\npermissions:")[0], re.M)
                triggers = re.findall(r"^  ([a-z_]+):", on.split("\non:\n", 1)[1].split("\npermissions:")[0], re.M)
                if not (only and triggers == ["push"]) and not re.search(r"^    if: github\.ref == 'refs/heads/main'", body, re.M):
                    broken.append("%s: %s runs off main" % (name, job))
                subject = self.JOBS[name, job]
                commits = re.findall(r"^ *git commit (.+)$", body, re.M)
                if len(commits) != 1 or not commits[0].startswith('-m "' + subject) or not commits[0].endswith(' -m "[skip ci]"'):
                    broken.append("%s: %s makes a commit whose push starts workflows" % (name, job))
                bump = _workflow_jobs(workflows["version-bump.yml"])["bump-patch"]
                if "!startsWith(github.event.head_commit.message, '%s')" % subject not in bump:
                    broken.append("Version Bump would bump for %r" % subject)
        return broken

    def test_only_the_step_that_pushes_reads_the_key(self):
        self.assertEqual(self.rules(self.workflows()), [])

    def test_each_rule_fails_with_its_mutation(self):
        workflows = self.workflows()
        bump, pins, ci = workflows["version-bump.yml"], workflows["native-pins.yml"], workflows["ci.yml"]
        named = "    name: jobs for these changes\n"
        mutations = [
            ("native-pins.yml pushes past .github/push-main.sh", "native-pins.yml",
             pins.replace("run: .github/push-main.sh", "run: git push origin HEAD:refs/heads/main")),
            ("ci.yml: changes has the key, its environment or the push", "ci.yml",
             ci.replace(named, named + "    env:\n      K: ${{ secrets.main_push_key }}\n", 1)),
            ("ci.yml: changes has the key, its environment or the push", "ci.yml",
             ci.replace(named, named + "    environment: main-push\n", 1)),
            ("ci.yml reads the key outside a job", "ci.yml",
             ci.replace("\njobs:\n", "\nenv:\n  K: ${{ secrets.MAIN_PUSH_KEY }}\n\njobs:\n", 1)),
            ("version-bump.yml: bump-patch does not name the environment main-push", "version-bump.yml",
             bump.replace(self.ENVIRONMENT, "")),
            ("version-bump.yml: bump-patch reads the key outside the step that only pushes", "version-bump.yml",
             bump.replace("          NEW_VERSION:", "          MAIN_PUSH_KEY: ${{ secrets.MAIN_PUSH_KEY }}\n          NEW_VERSION:")),
            ("version-bump.yml: bump-patch runs off main", "version-bump.yml",
             bump.replace("on:\n  push:\n", "on:\n  workflow_dispatch:\n  push:\n")),
            ("native-pins.yml: pin runs off main", "native-pins.yml",
             pins.replace("    if: github.ref == 'refs/heads/main'\n", "")),
            ("native-pins.yml: pin makes a commit whose push starts workflows", "native-pins.yml",
             pins.replace(' -m "[skip ci]"', "")),
            ("Version Bump would bump for 'chore: pin the native install to '", "version-bump.yml",
             bump.replace("      !startsWith(github.event.head_commit.message, 'chore: pin the native install to ') &&\n", "")),
        ]
        for reason, name, text in mutations:
            with self.subTest(reason):
                self.assertNotEqual(text, workflows[name], "the mutation changed nothing")
                self.assertIn(reason, self.rules(dict(workflows, **{name: text})))

    def push(self, message="chore: pin the native install to 1.0.0\n\n[skip ci]", key="", moved=None, refused=False):
        """Runs the script in a checkout of a main of its own, whose GitHub is a stand-in for ssh. Returns the
        run, main's subjects from the newest, what ssh was called with, and what is left of the key."""
        import tempfile

        with tempfile.TemporaryDirectory() as d:
            env = dict(os.environ, HOME=d, RUNNER_TEMP=os.path.join(d, "temp"), GIT_CONFIG_NOSYSTEM="1",
                       GITHUB_REPOSITORY="neo-stk/neopbx", MAIN_PUSH_KEY=key,
                       PATH=os.path.join(d, "bin") + os.pathsep + os.environ["PATH"])
            for who in ("AUTHOR", "COMMITTER"):
                env.update({"GIT_%s_NAME" % who: "t", "GIT_%s_EMAIL" % who: "t@example.org"})
            os.mkdir(env["RUNNER_TEMP"])
            os.mkdir(os.path.join(d, "bin"))
            ssh = os.path.join(d, "bin", "ssh")
            with open(ssh, "w") as f:
                f.write("""#!/bin/bash
[ "$1" != -G ] || exit 1
printf '%%s\\n' "$*" >>'%(d)s/ssh.log'
while [ "$1" != git@github.com ]; do [ "$1" != -i ] || key=$2; shift; done
%(refused)sstat -c %%a "$key" >>'%(d)s/ssh.log'; cat "$key" >'%(d)s/key.seen'
[ "$2" = "git-receive-pack 'neo-stk/neopbx.git'" ] && exec git-receive-pack '%(d)s/main.git'
""" % {"d": d, "refused": "echo 'git@github.com: Permission denied (publickey).' >&2; exit 255\n" if refused else ""})
            os.chmod(ssh, 0o755)

            def git(*args, cwd=d):
                return subprocess.run(["git"] + list(args), cwd=cwd, env=env, check=True, capture_output=True, text=True).stdout

            def commit(folder, name, text, subject):
                with open(os.path.join(d, folder, name), "w") as f:
                    f.write(text)
                git("add", name, cwd=os.path.join(d, folder))
                git("commit", "-qm", subject, cwd=os.path.join(d, folder))

            git("init", "-q", "--bare", "-b", "main", "main.git")
            git("clone", "-q", "main.git", "work")
            git("checkout", "-q", "-B", "main", cwd=os.path.join(d, "work"))
            commit("work", "a", "1", "first")
            git("push", "-q", "origin", "main", cwd=os.path.join(d, "work"))
            git("clone", "-q", "main.git", "other")
            commit("work", "a", "2", message)
            if moved:
                commit("other", moved, "3", "somebody else")
                git("push", "-q", "origin", "main", cwd=os.path.join(d, "other"))
            r = subprocess.run([os.path.join(ROOT, ".github", "push-main.sh")], cwd=os.path.join(d, "work"), env=env,
                               capture_output=True, text=True)

            def read(name):
                path = os.path.join(d, name)
                if not os.path.exists(path):
                    return ""
                with open(path) as f:
                    return f.read()

            return r, git("log", "--format=%s", "main", cwd=os.path.join(d, "main.git")).split("\n")[:-1], \
                read("ssh.log"), read("key.seen"), os.listdir(env["RUNNER_TEMP"])

    PIN = "chore: pin the native install to 1.0.0"

    def test_without_the_key_it_pushes_as_the_checkout_does(self):
        r, main, ssh, _, _ = self.push()
        self.assertEqual((r.returncode, main, ssh), (0, [self.PIN, "first"], ""), r.stderr)

    def test_with_the_key_it_pushes_with_that_key_alone_and_leaves_nothing_of_it(self):
        r, main, ssh, seen, left = self.push(key="-----BEGIN KEY-----\r\nabc\r\n-----END KEY-----")
        self.assertEqual((r.returncode, main), (0, [self.PIN, "first"]), r.stderr)
        self.assertEqual((seen, left), ("-----BEGIN KEY-----\nabc\n-----END KEY-----\n", []))
        self.assertIn("\n600\n", ssh)
        for option in ("StrictHostKeyChecking=yes", "IdentitiesOnly=yes", "BatchMode=yes"):
            self.assertIn(option, ssh)
        self.assertNotIn("abc", r.stdout + r.stderr + ssh)

    def test_a_key_that_github_refuses_fails_the_run_and_does_not_fall_back_to_the_token(self):
        r, main, ssh, _, left = self.push(key="k", refused=True)
        self.assertEqual((r.returncode, main, left), (1, ["first"], []))
        self.assertEqual(ssh.count("git-receive-pack"), 5)
        self.assertIn("Permission denied (publickey)", r.stderr)

    def test_a_main_that_moved_is_kept_and_a_conflict_ends_it(self):
        for key in ("", "k"):
            with self.subTest(key=key):
                r, main, _, _, _ = self.push(key=key, moved="b")
                self.assertEqual((r.returncode, main), (0, [self.PIN, "somebody else", "first"]), r.stderr)
                r, main, _, _, left = self.push(key=key, moved="a")
                self.assertEqual((r.returncode, main, left), (1, ["somebody else", "first"], []), r.stderr)

    def test_a_commit_whose_push_would_start_workflows_is_not_pushed(self):
        for key in ("", "k"):
            r, main, ssh, _, _ = self.push(message=self.PIN, key=key)
            self.assertEqual((r.returncode, main, ssh), (1, ["first"], ""))
            self.assertIn("would start workflows", r.stderr)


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
