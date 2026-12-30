// Writes what is played on a virtual sound device (tool/mac_sound_devices.sh) to stdout, as 48 kHz mono s16le,
// until it is stopped:
//
//   mac_listen "BlackHole 16ch"
//
// Every buffer is read in its own format. ffmpeg's avfoundation input goes by the first one, and in some runs
// the others have their channels in another order: a tone is then no tone any more.
import AVFoundation
import Foundation

func fail(_ what: String) -> Never {
  FileHandle.standardError.write(Data("mac_listen: \(what)\n".utf8))
  exit(1)
}

final class Listener: NSObject, AVCaptureAudioDataOutputSampleBufferDelegate {
  func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
    guard let description = CMSampleBufferGetFormatDescription(sampleBuffer),
          let format = CMAudioFormatDescriptionGetStreamBasicDescription(description)?.pointee
    else { return }
    guard format.mSampleRate == 48000 else { fail("the device gives \(format.mSampleRate) Hz") }
    let float = format.mFormatFlags & kAudioFormatFlagIsFloat != 0
    guard format.mBitsPerChannel == (float ? 32 : 16) else { fail("samples of \(format.mBitsPerChannel) bits") }
    try? sampleBuffer.withAudioBufferList { buffers, _ in
      // All channels together: a sound with one channel is played on the device's centre, not on its first
      let width = float ? 4 : 2
      guard let first = buffers.first, first.mNumberChannels > 0 else { return }
      let frames = Int(first.mDataByteSize) / width / Int(first.mNumberChannels)
      var sum = [Float32](repeating: 0, count: frames)
      for buffer in buffers {
        guard let data = buffer.mData else { continue }
        let step = Int(buffer.mNumberChannels)
        for i in 0..<min(frames * step, Int(buffer.mDataByteSize) / width) {
          sum[i / step] += float
            ? data.assumingMemoryBound(to: Float32.self)[i]
            : Float32(data.assumingMemoryBound(to: Int16.self)[i]) / 32768
        }
      }
      let out = sum.map { Int16(max(-1, min(1, $0 / 2)) * 32767) }
      out.withUnsafeBytes { bytes in
        var from = 0
        while from < bytes.count {
          let n = write(1, bytes.baseAddress! + from, bytes.count - from)
          if n <= 0 { exit(0) }  // nobody listens any more
          from += n
        }
      }
    }
  }
}

guard CommandLine.arguments.count == 2 else { fail("usage: mac_listen <the device's name>") }
let found = AVCaptureDevice.DiscoverySession(deviceTypes: [.microphone, .external], mediaType: .audio, position: .unspecified)
guard let device = found.devices.first(where: { $0.localizedName == CommandLine.arguments[1] }) else {
  fail("no device \(CommandLine.arguments[1])")
}
let session = AVCaptureSession(), output = AVCaptureAudioDataOutput(), listener = Listener()
do { session.addInput(try AVCaptureDeviceInput(device: device)) } catch { fail("\(error)") }
output.setSampleBufferDelegate(listener, queue: DispatchQueue(label: "listen"))
session.addOutput(output)
session.startRunning()
guard session.isRunning else { fail("the device does not start") }
dispatchMain()
