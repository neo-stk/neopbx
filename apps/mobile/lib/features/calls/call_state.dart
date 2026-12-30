import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';

import 'call_quality.dart';

/// Who is on the other end of a call, as the call screens show it.
@immutable
class CallParty {
  const CallParty({required this.name, this.number = '', this.detail});

  /// "Nordlicht Bäckerei", or the number when nobody is known.
  final String name;

  /// "+49 30 23125 417" or an extension "202", formatted for people.
  final String number;

  /// A second line such as the contact person ("Greta Hansen").
  final String? detail;
}

/// The fax of a call that became a fax (docs/fax.md, "A fax call in the
/// call data"): which box, which way, how far. Such a call has no controls
/// but ending it.
@immutable
class CallFax {
  const CallFax({
    required this.incoming,
    this.boxId = '',
    this.boxName = '',
    this.stage = '',
    this.page = 0,
    this.pagesDone = 0,
    this.pageCount = 0,
  });

  final bool incoming;
  final String boxId;

  /// The box's name where the app knows it; empty otherwise.
  final String boxName;

  /// dialling, connected, transferring or ended.
  final String stage;

  /// The page going over now, 1 for the first; 0 when none does.
  final int page;
  final int pagesDone;

  /// A sent fax's page count; 0 for a received one.
  final int pageCount;

  @override
  bool operator ==(Object other) =>
      other is CallFax &&
      other.incoming == incoming &&
      other.boxId == boxId &&
      other.boxName == boxName &&
      other.stage == stage &&
      other.page == page &&
      other.pagesDone == pagesDone &&
      other.pageCount == pageCount;

  @override
  int get hashCode => Object.hash(incoming, boxId, boxName, stage, page, pagesDone, pageCount);
}

/// An emergency call that has not gone out: it waits for the connection.
@immutable
class EmergencyWait {
  const EmergencyWait({required this.number, required this.left});

  final String number;

  /// After this time the app gives it up.
  final Duration left;
}

/// Where a call is.
enum CallPhase {
  /// Ringing here, not answered yet.
  incoming,

  /// Placed from here, ringing there.
  outgoing,

  /// Talking.
  active,

  /// On hold from this side.
  held,

  /// The network dropped; the call is trying to come back. Hang up stays.
  reconnecting,

  /// Moved to another of the person's devices.
  moved,
}

/// The call quality the bars show. Amber appears only for [weak].
enum CallQuality { good, weak }

/// A device a call can move to.
@immutable
class CallDevice {
  const CallDevice({
    required this.id,
    required this.name,
    required this.detail,
    required this.kind,
    this.current = false,
  });

  final String id;

  /// "Desktop app".
  final String name;

  /// "NeoPBX on your computer".
  final String detail;
  final CallDeviceKind kind;

  /// The call is on this device now.
  final bool current;
}

enum CallDeviceKind { deskPhone, mobile, desktop, web }

/// Kind of audio output route reported by the phone's telecom layer.
enum CallAudioRouteKind { earpiece, speaker, bluetooth, wired, car }

/// One audio output route in the in-call Audio sheet.
@immutable
class CallAudioRouteItem {
  const CallAudioRouteItem({required this.id, required this.name, required this.kind, required this.active});

  final String id;

  /// Hardware device name (for example "AirPods Pro"), or empty to use the
  /// localized label for [kind].
  final String name;
  final CallAudioRouteKind kind;
  final bool active;
}

/// An answered call on another of the person's devices that can be taken here.
@immutable
class ElsewhereCall {
  const ElsewhereCall({
    required this.id,
    required this.systemId,
    required this.deviceName,
    required this.remoteName,
    this.remoteNumber = '',
    this.taking = false,
  });

  final String id;
  final String systemId;
  final String deviceName;
  final String remoteName;
  final String remoteNumber;
  final bool taking;
}

/// Reason a transient notice is shown outside or during a call.
enum CallNoticeKind {
  emergencyHandedToDialer,

  /// The device has no dialer of its own, so the emergency call goes
  /// through the phone system (P158c (1), P158d (1)).
  emergencyThroughPhoneSystem,

  /// An emergency call through the phone system could not go out on any
  /// phone system: the person must use another phone (P158d (3)).
  emergencyNotPlaced,
  microphoneDenied,
  noExtension,
  deviceDisabled,
  deviceLimit,
  signedOut,
  registrationRefused,
  network,

  /// The door did not open; the detail says why.
  doorNotOpened,
  moveRinging,
  moveFailed,
  moveBusy,
  moveDeclined,
  moveNoAnswer,
  moveNotConfirmed,
  moveUnavailable,
  takeFailed,
  transferSent,
  transferDone,
  recordingRefused,
  callEnded,

  /// A hang-up could not reach the server: the call has ended here, the
  /// other side may still be connected until it does (#2324).
  hangupNotSent,

  /// An answer, hold or resume could not reach the server; the call shows
  /// what it was before (#2324).
  actionNotSent,

  /// The keypad entry was refused or its delivery could not be confirmed.
  keyUnconfirmed,

  /// The message a caller was declined with did not go out.
  replyNotSent,

  /// A hang-up told as waiting reached the server (#2324).
  hangupSent,

  /// A waiting hang-up was given up: the app stopped before the server was
  /// back, and the other side may still be connected (#2324).
  hangupDropped,

  /// An emergency call rings while its server restarts and the socket has
  /// been down a few seconds: it may not have gone out (#2324).
  emergencyMayNotBeOut,

  /// The socket of that emergency call is back: its notice goes (#2324).
  emergencyBack,

  /// The call went to the person's fax box ("Take as fax").
  faxTaken,

  /// The server refused to take the call as a fax; [CallNotice.detail] says why.
  faxTakeFailed,

  /// The phone system rings [CallNotice.targetName] to join the call, and
  /// why they did not join.
  addRinging,
  addNoAnswer,
  addBusy,
  addDeclined,
  addFailed,
}

/// One transient notice emitted by the call service for the UI to display.
@immutable
class CallNotice {
  const CallNotice({required this.kind, this.number, this.deviceName, this.targetName, this.detail});

  final CallNoticeKind kind;
  final String? number;
  final String? deviceName;
  final String? targetName;
  final String? detail;
}

/// Whether the door's code is on its way or went out a moment ago.
enum CallDoorState { shut, opening, opened }

/// The door station on a call, for a person who may open it (docs/doors.md
/// of the repository). It is set while the call rings too, for the camera.
@immutable
class CallDoor {
  const CallDoor({
    required this.callId,
    required this.name,
    this.canOpen = false,
    this.camera = false,
    this.state = CallDoorState.shut,
  });

  /// The server's id of the call.
  final String callId;
  final String name;

  /// The call is answered and the door has a code.
  final bool canOpen;
  final bool camera;
  final CallDoorState state;
}

/// Everything the call screens show, as one plain object. The call engine
/// (apps/mobile/packages/call_engine) makes a new one on every change and
/// hands it to the shell through [CallStateSource]; the screens never ask
/// the engine anything. Times are durations the engine counts, so a screen
/// is the same picture for the same object (the golden tests rely on it).
@immutable
class CallViewState {
  const CallViewState({
    required this.party,
    required this.phase,
    this.id = '',
    this.line,
    this.elapsed = Duration.zero,
    this.heldFor = Duration.zero,
    this.reconnectingFor = Duration.zero,
    this.muted = false,
    this.recording = false,
    this.recordingFor = Duration.zero,
    this.video = false,
    this.videoAllowed = false,
    this.recordAllowed = true,
    this.noiseSuppression = true,
    this.quality = CallQuality.good,
    this.qualityLevel,
    this.qualityReason,
    this.remoteHeld = false,
    this.ringingOut = false,
    this.joinAllowed = true,
    this.transferAllowed = true,
    this.moveAllowed = true,
    this.onHoldCall,
    this.onHoldFor = Duration.zero,
    this.otherTalks = false,
    this.otherMuted = false,
    this.emergency = false,
    this.asksBesideEmergency = false,
    this.waiting,
    this.waitingLine,
    this.consulting = false,
    this.movedTo,
    this.outgoing = false,
    this.devices = const [],
    this.audioRoutes = const [],
    this.audioRoute,
    this.audioRouteItems = const [],
    this.notice,
    this.microphoneMissing = false,
    this.microphoneChangedTo,
    this.signInAfterCall = false,
    this.others = const [],
    this.fax,
    this.takeFaxAllowed = false,
    this.mayBeCallBack = false,
    this.door,
    this.emergencyWait,
  });

  final CallParty party;
  final CallPhase phase;

  /// Which call this is, the same as long as it lasts; empty in the gallery's
  /// samples and once it has moved to another device.
  final String id;

  /// The line it came in on, such as "the Support line"; null for a call to
  /// the person's own extension.
  final String? line;

  /// Talking time.
  final Duration elapsed;

  /// Time on hold from this side ([CallPhase.held]).
  final Duration heldFor;

  /// Time since the network dropped ([CallPhase.reconnecting]).
  final Duration reconnectingFor;
  final bool muted;
  final bool recording;
  final Duration recordingFor;
  final bool video;

  /// Video only between people of the phone system.
  final bool videoAllowed;

  /// The server can record this person's calls; the key works once the
  /// call is answered.
  final bool recordAllowed;
  final bool noiseSuppression;
  final CallQuality quality;

  /// Fine-grained quality level (`good`, `fair`, `poor`) when computed by the
  /// call service; null in static samples.
  final QualityLevel? qualityLevel;

  /// Primary impairment reason (`packetLoss`, `latency`, `jitter`, `noAudio`)
  /// when quality is fair or poor; null when good or in static samples.
  final QualityReason? qualityReason;

  /// True when the other side placed the call on hold.
  final bool remoteHeld;

  /// True when an outgoing call has received `180 Ringing` or early media.
  final bool ringingOut;

  /// Three-way conference merge allowed by the server.
  final bool joinAllowed;

  /// Call transfer allowed.
  final bool transferAllowed;

  /// Moving calls between own devices allowed by the server; the key works
  /// once the call is answered.
  final bool moveAllowed;

  /// A second call that waits on hold while this one is up (two calls).
  final CallParty? onHoldCall;
  final Duration onHoldFor;

  /// [onHoldCall] is not on hold: the person took it beside the emergency call
  /// ([onHoldFor] is then how long it lasts).
  final bool otherTalks;

  /// ... and the phone's call screen, a headset or a car muted it
  /// ([CallActions.unmuteOther]). The emergency call still hears the person.
  final bool otherMuted;

  /// An emergency call: it is put on hold for no other.
  final bool emergency;

  /// The person turned to another call beside an emergency call: the call
  /// screen asks whether they take it ([CallActions.answerBesideEmergency]).
  final bool asksBesideEmergency;

  /// A second call ringing during this one.
  final CallParty? waiting;
  final String? waitingLine;

  /// The held call is a consultation for a transfer (Ask first): the pair
  /// bar offers Transfer.
  final bool consulting;

  /// The device the call moved to ([CallPhase.moved]).
  final String? movedTo;

  /// Placed from here ("You called ..."), rather than taken.
  final bool outgoing;

  /// The person's devices the call can move to (own-devices on the server).
  final List<CallDevice> devices;

  /// Where the sound goes: "Phone", "Speaker", "Bluetooth headset".
  final List<String> audioRoutes;
  final String? audioRoute;

  /// Structured routes from `telecom`; when non-empty, [showAudioSheet] uses
  /// these ids and localized labels.
  final List<CallAudioRouteItem> audioRouteItems;

  /// Transient status text shown inside the call screen (for example move state
  /// or recording refusal).
  final String? notice;

  /// An emergency call runs without the microphone (off or not allowed):
  /// the other side hears nothing until it is turned on.
  final bool microphoneMissing;

  /// The microphone the call took when its own went away ('' without a
  /// name); null while it has its first.
  final String? microphoneChangedTo;

  /// The session of the call's phone system ended while the call is up: the
  /// call goes on, and the person signs in again after it (#1189).
  final bool signInAfterCall;

  /// Everyone else in a call of three or more, after Join: the call screen
  /// names them all instead of [party]. Empty for a call of two.
  final List<String> others;

  /// The call is a fax: the screen shows it as one, with only Hang up.
  final CallFax? fax;

  /// "Take as fax" can work: an answered call of two with someone from
  /// outside, on a NeoPBX account (docs/fax.md, "Take as fax").
  final bool takeFaxAllowed;

  /// The emergency service may be on the call, calling back: the call can
  /// be handed to a colleague in do not disturb too (#2690).
  final bool mayBeCallBack;

  /// The other side is a door station this person may open.
  final CallDoor? door;

  /// An emergency call that waits for the connection. Without another call
  /// this state is that call ([waitsForConnection]); else it is a line on the
  /// other one's screen.
  final EmergencyWait? emergencyWait;

  bool get waitsForConnection => emergencyWait != null && id.isEmpty;
}

/// What the call screens can ask for. The call engine implements it; the
/// gallery and the tests use [CallActions.none] or their own.
abstract interface class CallActions {
  /// Does nothing: for the gallery and pictures of the screens.
  static const CallActions none = _NoActions();

  void answer();
  void decline();
  void sendToVoicemail();
  void reply(String message);
  void hangUp();
  void setMuted(bool muted);
  void setHeld(bool held);
  void sendTone(String key);
  void setRecording(bool recording);
  void setVideo(bool video);
  void setNoiseSuppression(bool on);
  void setAudioRoute(String route);

  /// Send now ([askFirst] false) or ask first.
  void transfer(String target, {required bool askFirst});
  void completeTransfer();

  /// Calls [target] to join the call. With [quiet], a colleague in do not
  /// disturb, the phone system rings them for the call itself; [name] is
  /// who the notices then speak of.
  void addPerson(String target, {String name = '', bool quiet = false});
  void moveTo(String deviceId);
  void moveBack();
  void swap();
  void join();
  void holdAndAnswer();

  /// The answer to [CallViewState.asksBesideEmergency].
  void answerBesideEmergency({required bool take});

  /// Takes back a mute of the other call ([CallViewState.otherMuted]).
  void unmuteOther();

  /// Takes the answered call as a fax into the person's own fax box
  /// (`POST /api/calls/{id}/fax`); the person's side of the call ends.
  void takeAsFax();

  /// Opens the door of [CallViewState.door]
  /// (`POST /api/calls/{id}/door/open`).
  void openDoor();

  /// The camera's picture of this second, null when there is none
  /// (`GET /api/calls/{id}/door/picture`).
  Future<Uint8List?> doorPicture(String callId);

  /// The phone's settings page of the app, for the microphone permission.
  void openMicrophoneSettings();
}

class _NoActions implements CallActions {
  const _NoActions();

  @override
  void answer() {}
  @override
  void decline() {}
  @override
  void sendToVoicemail() {}
  @override
  void reply(String message) {}
  @override
  void hangUp() {}
  @override
  void setMuted(bool muted) {}
  @override
  void setHeld(bool held) {}
  @override
  void sendTone(String key) {}
  @override
  void setRecording(bool recording) {}
  @override
  void setVideo(bool video) {}
  @override
  void setNoiseSuppression(bool on) {}
  @override
  void setAudioRoute(String route) {}
  @override
  void transfer(String target, {required bool askFirst}) {}
  @override
  void completeTransfer() {}
  @override
  void addPerson(String target, {String name = '', bool quiet = false}) {}
  @override
  void moveTo(String deviceId) {}
  @override
  void moveBack() {}
  @override
  void swap() {}
  @override
  void join() {}
  @override
  void holdAndAnswer() {}
  @override
  void answerBesideEmergency({required bool take}) {}
  @override
  void unmuteOther() {}
  @override
  void openDoor() {}
  @override
  Future<Uint8List?> doorPicture(String callId) async => null;
  @override
  void openMicrophoneSettings() {}
  @override
  void takeAsFax() {}
}

/// The one place the shell reads calls from. The call engine fills it; until
/// it is connected, [NoCallsSource] says there is no call.
abstract interface class CallStateSource {
  /// The call the screens show, null without one.
  CallViewState? get current;

  /// Every change of [current].
  Stream<CallViewState?> get changes;

  CallActions get actions;

  /// Whether the app may use the microphone; false shows "Allow the
  /// microphone" when a call is placed or taken.
  bool get microphoneAllowed;
}

/// [CallStateSource] without calls.
class NoCallsSource implements CallStateSource {
  const NoCallsSource();

  @override
  CallViewState? get current => null;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}
