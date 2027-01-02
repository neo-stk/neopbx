#!/usr/bin/env python3
"""Pins a version of Flutter: the SHA-256 of what our builds download of it.

    python3 -I .github/actions/flutter/update_sums.py 3.50.2

writes, from Flutter's own servers as they are now:

- sums.json beside this file: the SDK's archive for each system, with the sum Flutter's release list names
  and the engine of that version. sdk.sh compares every download with it. Also Dart for Windows on ARM, which no
  SDK of Flutter's contains; action.yml compares it. Flutter publishes no sum for that one, so it is today's.
- apps/mobile/android/gradle/verification-metadata.xml: Android's engine (io.flutter), which Gradle downloads
  and compares itself. Flutter publishes no sums for it, so they are those of the files of today.

It refuses an SDK whose provenance, the statement of Flutter's build service beside each archive, names another
sum. It does not verify that statement's signature.

Run it when Flutter's version changes. It prints what changed; compare that from another network too, since this
script believes the one it runs in. A test in .github/ci/test_ci.py keeps
the version the same everywhere."""

import base64
import hashlib
import json
import os
import re
import sys
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))
STORAGE = "https://storage.googleapis.com"
ARCHIVE_PAGE = "https://docs.flutter.dev/install/archive"
RELEASES = STORAGE + "/flutter_infra_release/releases"
SYSTEMS = {"linux": ["x64"], "macos": ["arm64", "x64"], "windows": ["x64"]}
METADATA = os.path.join(ROOT, "apps/mobile/android/gradle/verification-metadata.xml")
MODES = ["debug", "profile", "release"]
MODULES = [part + "_" + mode for part in ("arm64_v8a", "armeabi_v7a", "flutter_embedding", "x86_64") for mode in MODES]


def get(url):
    with urllib.request.urlopen(url, timeout=120) as r:
        return r.read()


def built(archive):
    """The sums the provenance of an archive names."""
    out = set()
    for line in get("%s/%s.intoto.jsonl" % (RELEASES, archive)).decode().splitlines():
        if line.strip():
            envelope = json.loads(line)
            statement = json.loads(base64.b64decode(envelope.get("dsseEnvelope", envelope)["payload"]))
            out |= {s["digest"]["sha256"] for s in statement["subject"]}
    return out


def pinned():
    """What the two files hold now: {what: sum}."""
    out = {}
    try:
        with open(os.path.join(HERE, "sums.json"), encoding="utf-8") as f:
            sums = json.load(f)
        out.update({"version": sums["version"], "engine": sums["engine"]})
        out.update({"SDK " + system: a["sha256"] for system, a in sums["archives"].items()})
        out.update({"Dart " + system: a["sha256"] for system, a in sums.get("dart", {}).items()})
        with open(METADATA, encoding="utf-8") as f:
            for name, sum in re.findall(r'<artifact name="([^"]+)">\s*<sha256 value="([^"]*)"', f.read()):
                out["Android " + re.sub("-1[.]0[.]0-[0-9a-f]+", "", name)] = sum
    except FileNotFoundError:
        pass
    return out


def main():
    version = sys.argv[1]
    before = pinned()
    sums = {"version": version, "engine": "", "archives": {}}
    for system, archs in SYSTEMS.items():
        releases = json.loads(get("%s/releases_%s.json" % (RELEASES, system)))["releases"]
        for arch in archs:
            one, = [r for r in releases if r["version"] == version and r["channel"] == "stable" and r["dart_sdk_arch"] == arch]
            if built(one["archive"]) != {one["sha256"]}:
                sys.exit("%s: the release list and the provenance name different sums" % one["archive"])
            sums["archives"]["%s-%s" % (system, arch)] = {"archive": one["archive"], "sha256": one["sha256"]}
            revision = one["hash"]
    sums["engine"] = get("https://raw.githubusercontent.com/flutter/flutter/%s/bin/internal/engine.version" % revision).decode().strip()
    dart = "flutter/%s/dart-sdk-windows-arm64.zip" % sums["engine"]
    sums["dart"] = {"windows-arm64": {"archive": dart, "sha256": hashlib.sha256(get("%s/flutter_infra_release/%s" % (STORAGE, dart))).hexdigest()}}
    with open(os.path.join(HERE, "sums.json"), "w", encoding="utf-8") as f:
        f.write(json.dumps(sums, indent=2) + "\n")

    maven = "1.0.0-" + sums["engine"]
    lines = ['<?xml version="1.0" encoding="UTF-8"?>',
             "<!-- Android's engine, by its sums: .github/actions/flutter/update_sums.py writes this file. Everything",
             "     else Gradle downloads is not compared. -->",
             '<verification-metadata xmlns="https://schema.gradle.org/dependency-verification">',
             "   <configuration>",
             "      <verify-metadata>true</verify-metadata>",
             "      <verify-signatures>false</verify-signatures>",
             "      <trusted-artifacts>",
             '         <trust group="^(?!io[.]flutter$).*$" regex="true"/>',
             "      </trusted-artifacts>",
             "   </configuration>",
             "   <components>"]
    for module in MODULES:
        lines.append('      <component group="io.flutter" name="%s" version="%s">' % (module, maven))
        for kind in ("jar", "pom"):
            name = "%s-%s.%s" % (module, maven, kind)
            data = get("%s/download.flutter.io/io/flutter/%s/%s/%s" % (STORAGE, module, maven, name))
            lines += ['         <artifact name="%s">' % name,
                      '            <sha256 value="%s"/>' % hashlib.sha256(data).hexdigest(),
                      "         </artifact>"]
        lines.append("      </component>")
    lines += ["   </components>", "</verification-metadata>"]
    with open(METADATA, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")

    after = pinned()
    changed = [what for what in sorted(before.keys() | after.keys()) if before.get(what) != after.get(what)]
    for what in changed:
        print("%s\n  was %s\n  is  %s" % (what, before.get(what, "not there"), after.get(what, "not there")))
    if not changed:
        print("Nothing changed: these are the sums of Flutter %s" % version)
        return
    if before.get("version") == version:
        print("\nThe version is the same and its sums are not: a published release does not change. Don't take them "
              "before you know why.")
    print("\nRun this in another network too and compare the lines. The SDK's sums also stand in the files behind "
          "\"Provenance\" on %s. Flutter publishes none for Android's engine and Dart for Windows on ARM." % ARCHIVE_PAGE)


if __name__ == "__main__":
    main()
