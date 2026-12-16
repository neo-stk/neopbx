"""Tests of the Gradle check. Run from the repository's root:
python3 -I -m unittest discover -s .github/actions/gradle -t .github/actions/gradle
"""

import glob
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import check  # noqa: E402

HEAD = """name: CI
on: pull_request
jobs:
"""


def workflow(*jobs):
    return HEAD + "".join(jobs)


SETUP = """      - uses: ./.github/actions/gradle
        with:
          project: apps/mobile
"""


def job(name, *steps):
    return "  %s:\n    runs-on: ubuntu-latest\n    steps:\n%s" % (name, "".join(steps))


def run(command):
    return "      - run: %s\n" % command


class Check(unittest.TestCase):
    def problems(self, text):
        return check.problems_of("ci.yml", text)

    def test_a_job_without_gradle_needs_nothing(self):
        self.assertEqual(self.problems(workflow(job("go", run("go test ./...")))), [])

    def test_gradlew_after_the_action_passes(self):
        text = workflow(job("car", SETUP, run("./gradlew :neopbx_car:testDebugUnitTest")))
        self.assertEqual(self.problems(text), [])

    def test_each_way_of_running_gradle_needs_the_action(self):
        for command in (
            "./gradlew :telecom:testDebugUnitTest --no-daemon",
            "flutter build apk --debug",
            "flutter build appbundle",
            "flutter drive --target=integration_test/sign_in_test.dart",
            ".github/emulator/bounded.sh 1920 bash apps/mobile/tool/ci_android_calling.sh",
        ):
            with self.subTest(command=command):
                problems = self.problems(workflow(job("mobile", run(command))))
                self.assertEqual(len(problems), 1, problems)
                self.assertIn("job mobile runs Gradle", problems[0])

    def test_checking_the_emulator_script_is_not_running_it(self):
        shellcheck = run("docker run --rm mirror.gcr.io/koalaman/shellcheck:v0.12.0@sha256:58f379f5dc85dd049c9795f66706745f7cf9c8638f5149f4a5b87c0d42de4149 -x apps/mobile/tool/ci_android_calling.sh")
        text = workflow(job("calling", shellcheck, SETUP, run("bash apps/mobile/tool/ci_android_calling.sh")))
        self.assertEqual(self.problems(text), [])

    def test_the_action_after_gradle_is_too_late(self):
        text = workflow(job("car", run("flutter build apk --debug"), SETUP))
        self.assertEqual(len(self.problems(text)), 1)

    def test_one_job_with_the_action_does_not_cover_another(self):
        text = workflow(
            job("mobile", SETUP, run("flutter build apk --debug")),
            job("car", run("./gradlew help")),
        )
        problems = self.problems(text)
        self.assertEqual(len(problems), 1, problems)
        self.assertIn("job car", problems[0])

    def test_builds_without_gradle_need_nothing(self):
        for command in ("flutter build linux --release", "flutter build ios --simulator", "flutter test"):
            with self.subTest(command=command):
                self.assertEqual(self.problems(workflow(job("app", run(command)))), [])

    def test_a_comment_that_names_gradlew_is_not_a_step(self):
        text = workflow(job("app", "      # the build runs ./gradlew later\n", run("flutter test")))
        self.assertEqual(self.problems(text), [])

    def test_another_way_of_setting_gradle_up_fails(self):
        setup_gradle = "      - uses: gradle/actions/setup-gradle@8da46b539cd8fe6ab27ca75128919a18d757604c # v6.4.1\n"
        setup_java = (
            "      - uses: actions/setup-java@d1374f8ac74474200d16ef8ecee22c7ae7a51880 # v6.3.0\n"
            "        with:\n"
            "          java-version: '17'\n"
            "          cache: gradle\n"
        )
        for step in (setup_gradle, setup_java):
            with self.subTest(step=step):
                problems = self.problems(workflow(job("car", step, SETUP, run("./gradlew help"))))
                self.assertEqual(len(problems), 1, problems)
                self.assertIn("sets Gradle up without", problems[0])

    def test_the_repository_s_workflows_pass(self):
        root = os.path.normpath(os.path.join(HERE, "..", "..", ".."))
        paths = sorted(glob.glob(os.path.join(root, ".github", "workflows", "*.yml")))
        self.assertTrue(paths)
        for path in paths:
            with open(path, encoding="utf-8") as f:
                self.assertEqual(check.problems_of(path, f.read()), [], path)


if __name__ == "__main__":
    unittest.main()
