#!/usr/bin/env python3
"""Pins a version of Flutter: the SHA-256 of what our builds download of it.

    python3 -I .github/actions/flutter/update_sums.py 3.50.2

writes, from Flutter's own servers as they are now:

- sums.json beside this file: the SDK's archive for each system, with the sum Flutter's release list names
  and the engine of that version. sdk.sh compares every download with it.
- apps/mobile/android/gradle/verification-metadata.xml: Android's engine (io.flutter), which Gradle downloads
  and compares itself. Flutter publishes no sums for it, so they are those of the files of today.

Run it when Flutter's version changes and look through the difference. A test in .github/ci/test_ci.py keeps
the version the same everywhere."""

import hashlib
import json
import os
import sys
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))
STORAGE = "https://storage.googleapis.com"
RELEASES = STORAGE + "/flutter_infra_release/releases"
SYSTEMS = {"linux": ["x64"], "macos": ["arm64", "x64"], "windows": ["x64"]}
MODES = ["debug", "profile", "release"]
MODULES = [part + "_" + mode for part in ("arm64_v8a", "armeabi_v7a", "flutter_embedding", "x86_64") for mode in MODES]


def get(url):
    with urllib.request.urlopen(url, timeout=120) as r:
        return r.read()


def main():
    version = sys.argv[1]
    sums = {"version": version, "engine": "", "archives": {}}
    for system, archs in SYSTEMS.items():
        releases = json.loads(get("%s/releases_%s.json" % (RELEASES, system)))["releases"]
        for arch in archs:
            one, = [r for r in releases if r["version"] == version and r["channel"] == "stable" and r["dart_sdk_arch"] == arch]
            sums["archives"]["%s-%s" % (system, arch)] = {"archive": one["archive"], "sha256": one["sha256"]}
            revision = one["hash"]
    sums["engine"] = get("https://raw.githubusercontent.com/flutter/flutter/%s/bin/internal/engine.version" % revision).decode().strip()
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
    with open(os.path.join(ROOT, "apps/mobile/android/gradle/verification-metadata.xml"), "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


if __name__ == "__main__":
    main()
