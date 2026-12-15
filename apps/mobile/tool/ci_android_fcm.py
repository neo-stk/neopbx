"""Build the optional push variant after CI has saved and tested the ordinary APK."""

import json
from pathlib import Path
import subprocess
import xml.etree.ElementTree as ET


ANDROID = "{http://schemas.android.com/apk/res/android}"
PLACEHOLDER = {
    "project_info": {"project_number": "000000000000", "project_id": "neopbx-ci-placeholder"},
    "client": [{
        "client_info": {
            "mobilesdk_app_id": "1:000000000000:android:0000000000000000",
            "android_client_info": {"package_name": "org.neopbx.app"},
        },
        "api_key": [{"current_key": "not-a-key"}],
    }],
    "configuration_version": "1",
}


def check_manifest(path, variant):
    root = ET.parse(path)
    name = ANDROID + "name"
    services = {service.get(name): service for service in root.findall("application/service")}
    messaging = services.get("org.neopbx.telecom.push.TelecomFirebaseMessagingService")
    if messaging is None or not any(action.get(name) == "com.google.firebase.MESSAGING_EVENT"
                                    for action in messaging.findall("intent-filter/action")):
        raise SystemExit(f"{path}: missing the Firebase messaging service or its intent filter")
    calls = services.get("org.neopbx.telecom.CallForegroundService")
    if calls is None or "microphone" not in calls.get(ANDROID + "foregroundServiceType", "").split("|"):
        raise SystemExit(f"{path}: the call service cannot use the microphone")
    debug = any(receiver.get(name, "").endswith(".DebugPushReceiver")
                for receiver in root.findall("application/receiver"))
    if debug != (variant == "debug"):
        raise SystemExit(f"{path}: DebugPushReceiver must be present in debug and absent in release")
    print(f"Checked the {variant} push manifest: {path}")


def main():
    mobile = Path(__file__).resolve().parents[1]
    android = mobile / "android"
    config = android / "app/google-services.json"
    with config.open("x", encoding="utf-8") as output:
        json.dump(PLACEHOLDER, output)
    try:
        subprocess.run([
            "./gradlew", ":app:processDebugGoogleServices", ":app:assembleDebug",
            ":app:processReleaseMainManifest", "--no-daemon",
        ], cwd=android, check=True)
        intermediates = mobile / "build/app/intermediates"
        for variant in ("debug", "release"):
            task = f"process{variant.capitalize()}MainManifest"
            manifests = list(intermediates.glob(f"*/{variant}/{task}/AndroidManifest.xml"))
            if len(manifests) != 1:
                raise SystemExit(f"Expected one merged {variant} manifest from {task}, found {manifests}")
            check_manifest(manifests[0], variant)
    finally:
        config.unlink()


if __name__ == "__main__":
    main()
