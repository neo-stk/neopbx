// Makes an aggregate output over one device and removes it again:
//   swift aggregate.swift create <sub-device UID>   prints the aggregate's UID and waits for SIGTERM
import CoreAudio
import Foundation

let args = CommandLine.arguments
guard args.count == 3, args[1] == "create" else {
  FileHandle.standardError.write("usage: aggregate.swift create <sub-device UID>\n".data(using: .utf8)!)
  exit(2)
}
let uid = "neopbx-probe-aggregate"
let description: [String: Any] = [
  kAudioAggregateDeviceNameKey: "NeoPBX probe output",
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
