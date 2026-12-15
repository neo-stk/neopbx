// An output that comes and goes, for tool/ci_desktop_sound_macos.sh: an aggregate device over one
// output, made at start and removed on SIGTERM.
//   macos_sound_aggregate create <sub-device UID>
import CoreAudio
import Foundation

let args = CommandLine.arguments
guard args.count == 3, args[1] == "create" else {
  FileHandle.standardError.write("usage: macos_sound_aggregate create <sub-device UID>\n".data(using: .utf8)!)
  exit(2)
}
let uid = "neopbx-test-output"
let description: [String: Any] = [
  kAudioAggregateDeviceNameKey: "NeoPBX test output",
  kAudioAggregateDeviceUIDKey: uid,
  kAudioAggregateDeviceSubDeviceListKey: [[kAudioSubDeviceUIDKey: args[2]]],
  kAudioAggregateDeviceMasterSubDeviceKey: args[2],
]
var device = AudioObjectID(0)
let status = AudioHardwareCreateAggregateDevice(description as CFDictionary, &device)
guard status == noErr else {
  print("create failed: \(status)")
  exit(1)
}
print("created \(uid) as \(device)")
setvbuf(stdout, nil, _IONBF, 0)
signal(SIGTERM, SIG_IGN)
let source = DispatchSource.makeSignalSource(signal: SIGTERM, queue: .main)
source.setEventHandler {
  let removed = AudioHardwareDestroyAggregateDevice(device)
  print("destroyed: \(removed)")
  exit(0)
}
source.resume()
dispatchMain()
