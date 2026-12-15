// Sends the app with process id <pid> the quit event, with loginwindow's
// reason when "logout" is given, and says how it answered: "cancelled"
// when AppKit's answer was userCanceledErr (the app holds the quit),
// "quit" otherwise. Used by tool/ci_desktop_packages.sh on macOS:
//
//   swift tool/quit_event.swift <pid> [logout]
import CoreServices
import Foundation

let args = CommandLine.arguments
guard args.count >= 2, let pid = pid_t(args[1]) else {
  FileHandle.standardError.write("usage: quit_event.swift <pid> [logout]\n".data(using: .utf8)!)
  exit(2)
}
let event = NSAppleEventDescriptor(
  eventClass: AEEventClass(kCoreEventClass), eventID: AEEventID(kAEQuitApplication),
  targetDescriptor: NSAppleEventDescriptor(processIdentifier: pid),
  returnID: AEReturnID(kAutoGenerateReturnID), transactionID: AETransactionID(kAnyTransactionID))
if args.count > 2 && args[2] == "logout" {
  event.setAttribute(NSAppleEventDescriptor(enumCode: OSType(kAEReallyLogOut)), forKeyword: AEKeyword(kAEQuitReason))
}
var code = 0
do {
  let reply = try event.sendEvent(options: [.waitForReply], timeout: 15)
  code = Int(reply.paramDescriptor(forKeyword: AEKeyword(keyErrorNumber))?.int32Value ?? 0)
} catch {
  code = (error as NSError).code
}
print(code == userCanceledErr ? "cancelled" : "quit (\(code))")
