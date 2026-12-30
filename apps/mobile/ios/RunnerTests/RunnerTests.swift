import Flutter
import Foundation
import Testing

@testable import Runner

/// What the app says to Dart, instead of an engine.
private final class Dart: NSObject, FlutterBinaryMessenger {
  var heard: [String] = []

  func send(onChannel channel: String, message: Data?) {
    send(onChannel: channel, message: message, binaryReply: nil)
  }

  func send(onChannel channel: String, message: Data?, binaryReply callback: FlutterBinaryReply?) {
    guard let message else { return }
    heard.append(FlutterStandardMethodCodec.sharedInstance().decodeMethodCall(message).method)
  }

  func setMessageHandlerOnChannel(
    _ channel: String, binaryMessageHandler handler: FlutterBinaryMessageHandler? = nil
  ) -> FlutterBinaryMessengerConnection { 0 }

  func cleanUpConnection(_ connection: FlutterBinaryMessengerConnection) {}
}

/// The app after a reply or a tap in a notification, with a clock of its own.
@MainActor
private final class App {
  let file: URL
  var woken = 0
  var keptWhenWoken: [Int] = []
  var released = 0
  var told = 0
  var said: [String] = []
  var timers: [(TimeInterval, () -> Void)] = []
  private(set) var responses: NotificationResponses!

  init(file: URL? = nil, writable: Bool = true) {
    self.file = file ?? FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString).json")
    let place = writable ? self.file : nil
    let replies = KeptReplies(file: place)
    responses = NotificationResponses(
      replies: replies,
      wake: { [unowned self] in
        self.woken += 1
        self.keptWhenWoken.append(replies.all().count)
      },
      hold: { [unowned self] _ in { self.released += 1 } },
      later: { [unowned self] delay, what in self.timers.append((delay, what)) },
      say: { [unowned self] _, _, sentence in self.said.append(sentence) }
    )
  }

  func reply(_ text: String, system: String = "fernhill") {
    responses.reply(systemId: system, conversationId: "1", text: text, failed: "Not sent.") { self.told += 1 }
  }

  var texts: [String] { responses.replies.all().compactMap { $0["replyText"] } }
}

@MainActor
struct RunnerTests {
  @Test func repliesAreHandedOverInOrderAndGoOnceTheyAreDone() {
    let file = FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString).json")
    let kept = KeptReplies(file: file)
    let later = kept.keep(systemId: "a", conversationId: "1", text: "second", at: Date(timeIntervalSince1970: 1_800_000_001))
    _ = kept.keep(systemId: "b", conversationId: "2", text: "first", at: Date(timeIntervalSince1970: 1_800_000_000))
    #expect(kept.all().map { $0["replyText"] } == ["first", "second"])
    #expect(kept.ids(ofSystem: "a") == [later])
    kept.done(later)
    // As the next start of the app reads them
    #expect(KeptReplies(file: file).all().map { $0["replyText"] } == ["first"])
  }

  @Test func noBackupTakesTheReplies() throws {
    let folder = try #require(KeptReplies.file).deletingLastPathComponent()
    #expect(try folder.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup == true)
  }

  @Test func aReplyIsKeptBeforeDartStartsAndItsEndIsToldOnce() throws {
    let app = App()
    app.reply("On my way")
    #expect(app.keptWhenWoken == [1])
    #expect(app.told == 0)
    let id = try #require(app.responses.replies.all().first?["id"])
    app.responses.done(id)
    app.timers.forEach { $0.1() }
    #expect((app.told, app.released) == (1, 1))
    #expect(app.texts.isEmpty && app.said.isEmpty)
  }

  @Test func outOfTimeTheReplyStaysForTheNextStart() {
    let app = App()
    app.reply("On my way")
    #expect(app.timers.map(\.0) == [25])
    app.timers.forEach { $0.1() }
    #expect((app.told, app.released) == (1, 1))
    #expect(app.said.isEmpty)
    #expect(App(file: app.file).texts == ["On my way"])
  }

  @Test func aReplyThatCouldNotBeWrittenIsSaidToBeNotSent() {
    let app = App(writable: false)
    app.reply("On my way")
    // Dart may still send it while the app runs
    #expect(app.texts == ["On my way"])
    app.timers.forEach { $0.1() }
    #expect(app.said == ["Not sent."])
    #expect(app.told == 1)
    // The person types it again: only that one may go out
    #expect(app.texts.isEmpty)
  }

  @Test func aFolderThatComesLaterTakesTheRepliesThatWaited() {
    let file = FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString).json")
    var there: URL?
    let kept = KeptReplies(file: there)
    let first = kept.keep(systemId: "a", conversationId: "1", text: "first", at: Date(timeIntervalSince1970: 1_800_000_000))
    #expect(kept.isUnwritten(first))
    there = file
    _ = kept.keep(systemId: "a", conversationId: "1", text: "second", at: Date(timeIntervalSince1970: 1_800_000_001))
    #expect(!kept.isUnwritten(first))
    #expect(KeptReplies(file: file).all().map { $0["replyText"] } == ["first", "second"])
  }

  @Test func anEmptyReplyIsDropped() {
    let app = App()
    app.reply("  \n")
    #expect((app.told, app.woken) == (1, 0))
    #expect(app.texts.isEmpty)
  }

  @Test func theTapThatStartsTheAppWaitsUntilDartListens() {
    let app = App()
    let dart = Dart()
    let channel = FlutterMethodChannel(name: "test", binaryMessenger: dart)
    app.responses.open(systemId: "fernhill", conversationId: "1")
    #expect(dart.heard.isEmpty)
    app.responses.listens(channel)
    app.responses.listens(channel)
    #expect(dart.heard == ["onNotificationOpen"])
  }

  @Test func aReplyGoesToTheDartThatListensAndWakesOneOnceThatIsGone() {
    let app = App()
    let dart = Dart()
    let channel = FlutterMethodChannel(name: "test", binaryMessenger: dart)
    app.responses.listens(channel)
    app.reply("One")
    #expect((dart.heard, app.woken) == (["onActionKept"], 0))
    app.responses.left(channel)
    app.reply("Two")
    #expect((dart.heard.count, app.woken) == (1, 1))
  }

  @Test func signingOutDropsTheRepliesOfThatPhoneSystem() {
    let app = App()
    app.reply("One")
    app.reply("Two", system: "branch")
    app.responses.cancelSystem("fernhill")
    #expect(app.texts == ["Two"])
    #expect(app.told == 1)
  }
}
