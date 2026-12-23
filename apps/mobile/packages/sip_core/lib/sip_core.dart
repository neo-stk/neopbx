/// The native SIP engine of the NeoPBX apps: baresip and libre behind a
/// small C interface (native/include/sipcore.h), built and bundled by this
/// package's build hook.
///
/// One engine runs per process. Its methods run on the engine's own thread,
/// called from a helper isolate, and complete when they are done there; what
/// happens later comes as [SipEvent]s on [SipCore.events], in order.
library;

import 'dart:async';
import 'dart:ffi';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

import 'src/bindings.dart' as b;

/// A call into the engine failed; [code] is the errno value.
class SipCoreException implements Exception {
  SipCoreException(this.operation, this.code);

  final String operation;
  final int code;

  @override
  String toString() => 'SipCoreException: $operation failed ($code)';
}

enum SipTransport { udp, tcp, tls, ws, wss }

enum SipMediaEncryption {
  /// RTP
  plain,

  /// SRTP offered, RTP taken
  sdesOptional,

  /// SRTP (RTP/SAVP with a=crypto) only
  sdes,

  /// DTLS-SRTP
  dtls,
}

enum SipMediaNat { none, stun, turn, ice }

enum SipAudioRole { input, output, ringer }

/// Why the engine refused a server's certificate (TLS and WSS). It checks
/// every certificate; nothing turns that off.
enum SipCertificateProblem {
  /// It is another server's.
  name,

  /// It has run out, or is not valid yet.
  expired,

  /// An authority the system (or [SipEngineConfig.caFile]) does not know
  /// issued it.
  authority,
  other,
}

class SipEngineConfig {
  const SipEngineConfig({
    this.userAgent,
    this.caFile,
    this.listen,
    this.loopback = false,
    this.extra,
  });

  final String? userAgent;

  /// A PEM file of the authorities to trust in place of the system's. Null
  /// trusts the system's.
  final String? caFile;

  /// "address:port" to bind; null: any.
  final String? listen;

  /// SIP on 127.0.0.1 too (tests).
  final bool loopback;

  /// More baresip configuration lines.
  final String? extra;
}

class SipAccountConfig {
  const SipAccountConfig({
    required this.aor,
    this.displayName,
    this.authUser,
    this.password,
    this.outbound,
    this.transport = SipTransport.udp,
    this.mediaEncryption = SipMediaEncryption.plain,
    this.mediaNat = SipMediaNat.none,
    this.stunServer,
    this.stunUser,
    this.stunPassword,
    this.codecs,
    this.registerSeconds = 600,
    this.messageWaiting = false,
    this.keepalive = false,
    this.audioSource,
    this.audioPlayer,
  });

  /// "sip:user@domain[:port]"
  final String aor;
  final String? displayName;
  final String? authUser;
  final String? password;

  /// "sip:proxy[:port];transport=…"; null: the domain.
  final String? outbound;
  final SipTransport transport;
  final SipMediaEncryption mediaEncryption;
  final SipMediaNat mediaNat;
  final String? stunServer;
  final String? stunUser;
  final String? stunPassword;

  /// "opus,G722,PCMU,PCMA"; null: every codec the engine has.
  final String? codecs;

  /// 0: no registration.
  final int registerSeconds;
  final bool messageWaiting;
  final bool keepalive;

  /// "driver,device"; null: the selected one.
  final String? audioSource;
  final String? audioPlayer;
}

enum SipEventType {
  registering(1),
  registered(2),
  registerFailed(3),
  unregistered(4),
  callIncoming(10),
  callOutgoing(11),
  callRinging(12),
  callEarlyMedia(13),
  callAnswered(14),
  callEstablished(15),
  callClosed(16),
  callHeldRemote(17),
  callResumedRemote(18),
  callDtmf(19),
  callSecure(20),
  callTransferring(21),
  callTransferFailed(22),
  callMediaUpdated(23),
  dtmfSent(24),
  messageWaiting(30),
  dialog(31),
  subscriptionEnded(32),
  audioError(40),
  overflow(50),
  unknown(0);

  const SipEventType(this.code);
  final int code;

  static SipEventType of(int code) => values.firstWhere((t) => t.code == code, orElse: () => unknown);
}

class SipEvent {
  const SipEvent({
    required this.type,
    this.status = 0,
    this.direction = 0,
    this.value = 0,
    this.value2 = 0,
    this.account = '',
    this.call = '',
    this.peerUri = '',
    this.peerName = '',
    this.text = '',
  });

  final SipEventType type;

  /// The SIP status code where one applies.
  final int status;

  /// 1 incoming, 2 outgoing.
  final int direction;

  /// The DTMF key (as a character code), the new messages, the
  /// [certificateProblem].
  final int value;

  /// The old messages.
  final int value2;
  final String account;

  /// The call's handle, `account:Call-ID`.
  final String call;
  final String peerUri;
  final String peerName;

  /// Why a call ended or a registration failed, a message-summary or
  /// dialog-info body.
  final String text;

  /// Why the server's certificate was refused, when that is what made the
  /// registration or call fail.
  SipCertificateProblem? get certificateProblem {
    if (type != SipEventType.registerFailed && type != SipEventType.callClosed) return null;
    if (value < 1) return null;
    return value <= SipCertificateProblem.values.length
        ? SipCertificateProblem.values[value - 1]
        : SipCertificateProblem.other;
  }

  /// The DTMF key of a [SipEventType.callDtmf] event.
  String get key => String.fromCharCode(value);

  @override
  String toString() => 'SipEvent(${type.name} $account $call $status $text)';
}

class SipCallInfo {
  const SipCallInfo({
    required this.call,
    required this.account,
    required this.peerUri,
    required this.peerName,
    required this.codec,
    required this.state,
    required this.outgoing,
    required this.onHold,
    required this.muted,
    required this.secure,
    required this.sampleRate,
    required this.duration,
  });

  final String call;
  final String account;
  final String peerUri;
  final String peerName;
  final String codec;

  /// 1 incoming, 2 outgoing, 3 ringing, 4 early, 5 established, 6 ended.
  final int state;
  final bool outgoing;
  final bool onHold;
  final bool muted;

  /// SRTP keys were agreed.
  final bool secure;
  final int sampleRate;
  final Duration duration;
}

class SipAudioDevice {
  const SipAudioDevice(this.driver, this.name, {this.isDefault = false});

  final String driver;
  final String name;
  final bool isDefault;

  @override
  String toString() => '$driver, $name${isDefault ? ' (default)' : ''}';
}

/// The engine of this process.
///
/// Every call that waits for the engine's thread runs on a helper isolate,
/// one after the other in the order they were made, so a stuck engine never
/// freezes the isolate that called (the UI's). Events come to the isolate
/// that started or took over the engine, through a native port: when that
/// isolate ends (a hot restart, a background isolate that is done), the
/// engine runs on and the next [start] takes it over.
class SipCore {
  SipCore._();

  static final SipCore instance = SipCore._();

  final _events = StreamController<SipEvent>.broadcast();
  ReceivePort? _port;
  bool _running = false;
  Future<void>? _starting;
  Future<void> _last = Future<void>.value();

  /// Every event of the engine, in order.
  Stream<SipEvent> get events => _events.stream;

  /// Whether this isolate has started or taken over the engine.
  bool get running => _running;

  /// The versions: `sipcore 0.2.0 baresip 4.14.0 libre 4.14.0`.
  String get version => b.sipcoreVersion().toDartString();

  /// Starts the engine, or takes over the one another isolate of this
  /// process started (its accounts and calls go on; [config] is not applied
  /// then). Starts made while one is under way wait for it.
  Future<void> start([SipEngineConfig config = const SipEngineConfig()]) {
    if (_running) return Future<void>.value();
    return _starting ??= _start0(config).whenComplete(() => _starting = null);
  }

  Future<void> _start0(SipEngineConfig config) async {
    _listen();
    if (b.sipcoreRunning() == 0) {
      try {
        await _off(() => _start(config));
      } on SipCoreException {
        _unlisten();
        rethrow;
      }
    }
    _running = true;
    _drain();
  }

  /// Hangs up, unregisters and ends the engine thread.
  Future<void> stop() async {
    if (!_running) return;
    await _off(b.sipcoreStop);
    _running = false;
    _drain();
    _unlisten();
  }

  Future<void> addAccount(String id, SipAccountConfig a) => _off(() => _addAccount(id, a));

  Future<void> removeAccount(String id) => _off(() => _withId('remove account', id, b.sipcoreAccountRemove));

  Future<void> register(String id, {bool on = true}) =>
      _off(() => _withArena((arena) => _check('register', b.sipcoreAccountRegister(_str(arena, id), on ? 1 : 0))));

  /// Places a call; returns its handle.
  Future<String> dial(String account, String uri) => _off(() => _dial(account, uri));

  Future<void> answer(String call) => _off(() => _withId('answer', call, b.sipcoreCallAnswer));

  /// status 0 ends the call; 486 busy and 603 decline refuse a ringing one.
  Future<void> hangup(String call, {int status = 0}) =>
      _off(() => _withArena((arena) => _check('hangup', b.sipcoreCallHangup(_str(arena, call), status))));

  Future<void> hold(String call, {bool on = true}) =>
      _off(() => _withArena((arena) => _check('hold', b.sipcoreCallHold(_str(arena, call), on ? 1 : 0))));

  Future<void> mute(String call, {bool on = true}) =>
      _off(() => _withArena((arena) => _check('mute', b.sipcoreCallMute(_str(arena, call), on ? 1 : 0))));

  /// RFC 4733 keys, each held 100 ms; [SipEventType.dtmfSent] when done.
  Future<void> dtmf(String call, String keys) =>
      _off(() => _withArena((arena) => _check('dtmf', b.sipcoreCallDtmf(_str(arena, call), _str(arena, keys)))));

  Future<void> transfer(String call, String uri) =>
      _off(() => _withArena((arena) => _check('transfer', b.sipcoreCallTransfer(_str(arena, call), _str(arena, uri)))));

  /// REFER with Replaces: call's far side takes consult's place.
  Future<void> attendedTransfer(String call, String consult) => _off(
    () => _withArena(
      (arena) => _check('attended transfer', b.sipcoreCallAttended(_str(arena, call), _str(arena, consult))),
    ),
  );

  /// Every call in one local mix, or back to one call each.
  Future<void> conference({bool on = true}) => _off(() => _check('conference', b.sipcoreConference(on ? 1 : 0)));

  Future<SipCallInfo> callInfo(String call) => _off(() => _callInfo(call));

  Future<List<SipCallInfo>> calls() => _off(_calls);

  /// Busy lamp of uri: [SipEventType.dialog] events with dialog-info.
  Future<void> subscribeDialog(String account, String uri) => _off(
    () => _withArena((arena) => _check('subscribe', b.sipcoreSubscribeDialog(_str(arena, account), _str(arena, uri)))),
  );

  Future<void> unsubscribeDialog(String account, String uri) => _off(
    () => _withArena(
      (arena) => _check('unsubscribe', b.sipcoreUnsubscribeDialog(_str(arena, account), _str(arena, uri))),
    ),
  );

  /// The drivers compiled in and the devices they list.
  Future<List<SipAudioDevice>> audioDevices(SipAudioRole role) => _off(() => _audioDevices(role));

  /// For new calls and the running ones.
  Future<void> selectAudio(SipAudioRole role, String driver, [String device = '']) => _off(
    () => _withArena(
      (arena) => _check('select audio', b.sipcoreAudioSelect(role.index, _str(arena, driver), _str(arena, device))),
    ),
  );

  /// Echo cancellation and noise suppression on the desktops' drivers.
  Future<void> audioProcessing({required bool echoCancel, required bool noiseSuppress}) =>
      _off(() => _check('audio processing', b.sipcoreAudioProcessing(echoCancel ? 1 : 0, noiseSuppress ? 1 : 0)));

  /// For tests: the tone of the test audio driver, its measurements as
  /// JSON, a throwaway TLS certificate, the SIP trace on standard error, a
  /// stuck engine thread for [ms].
  Future<void> testTone(int hz) => _off(() => _check('tone', b.sipcoreTestTone(hz)));

  Future<String> testHears() => _off(_hears);

  Future<void> testSelfSigned() => _off(() => _check('self-signed certificate', b.sipcoreTestSelfsigned()));

  Future<void> testTrace({bool on = true}) => _off(() => _check('trace', b.sipcoreTestTrace(on ? 1 : 0)));

  Future<void> testStall(int ms) => _off(() => _check('stall', b.sipcoreTestStall(ms)));

  /// Runs [fn] on a helper isolate after every call made before it.
  Future<T> _off<T>(T Function() fn) {
    final result = _last.then((_) => Isolate.run(fn, debugName: 'sip_core'));
    _last = result.then<void>((_) {}, onError: (Object _) {});
    return result;
  }

  void _listen() {
    if (_port != null) return;
    _check('Dart API', b.sipcoreDartInit(NativeApi.initializeApiDLData));
    final port = ReceivePort('sip_core events')..listen((_) => _drain());
    _port = port;
    b.sipcoreSetNotifyPort(port.sendPort.nativePort);
  }

  void _unlisten() {
    b.sipcoreSetNotifyPort(0);
    _port?.close();
    _port = null;
  }

  void _drain() {
    final e = calloc<b.SipcoreEvent>();
    try {
      while (b.sipcoreNextEvent(e) == 1) {
        final r = e.ref;
        _events.add(
          SipEvent(
            type: SipEventType.of(r.type),
            status: r.status,
            direction: r.direction,
            value: r.value,
            value2: r.value2,
            account: b.cString(r.account, 64),
            call: b.cString(r.call, b.handleSize),
            peerUri: b.cString(r.peerUri, 256),
            peerName: b.cString(r.peerName, 128),
            text: b.cString(r.text, 4096),
          ),
        );
      }
    } finally {
      calloc.free(e);
    }
  }
}

// What the helper isolates run: plain functions, so the closures sent to
// them carry only their arguments.

void _start(SipEngineConfig config) => _withArena((arena) {
  final c = arena<b.SipcoreConfig>();
  c.ref
    ..userAgent = _str(arena, config.userAgent)
    ..caFile = _str(arena, config.caFile)
    ..listen = _str(arena, config.listen)
    ..loopback = config.loopback ? 1 : 0
    ..extra = _str(arena, config.extra);
  _check('start', b.sipcoreStart(c));
});

void _addAccount(String id, SipAccountConfig a) => _withArena((arena) {
  final s = arena<b.SipcoreAccount>();
  s.ref
    ..aor = _str(arena, a.aor)
    ..displayName = _str(arena, a.displayName)
    ..authUser = _str(arena, a.authUser)
    ..password = _str(arena, a.password)
    ..outbound = _str(arena, a.outbound)
    ..transport = a.transport.index
    ..mediaEncryption = a.mediaEncryption.index
    ..mediaNat = a.mediaNat.index
    ..stunServer = _str(arena, a.stunServer)
    ..stunUser = _str(arena, a.stunUser)
    ..stunPassword = _str(arena, a.stunPassword)
    ..codecs = _str(arena, a.codecs)
    ..registerSeconds = a.registerSeconds
    ..messageWaiting = a.messageWaiting ? 1 : 0
    ..keepalive = a.keepalive ? 1 : 0
    ..audioSource = _str(arena, a.audioSource)
    ..audioPlayer = _str(arena, a.audioPlayer);
  _check('add account', b.sipcoreAccountAdd(_str(arena, id), s));
});

String _dial(String account, String uri) => _withArena((arena) {
  final out = arena<Uint8>(b.handleSize).cast<Utf8>();
  _check('dial', b.sipcoreCallDial(_str(arena, account), _str(arena, uri), out, b.handleSize));
  return out.toDartString();
});

SipCallInfo _callInfo(String call) => _withArena((arena) {
  final out = arena<b.SipcoreCallInfo>();
  _check('call info', b.sipcoreCallInfoGet(_str(arena, call), out));
  return _info(out.ref);
});

List<SipCallInfo> _calls() => _withArena((arena) {
  const max = 32;
  final out = arena<b.SipcoreCallInfo>(max);
  final n = b.sipcoreCalls(out, max);
  if (n < 0) throw SipCoreException('calls', -n);
  return [for (var i = 0; i < n && i < max; i++) _info(out[i])];
});

List<SipAudioDevice> _audioDevices(SipAudioRole role) => _withArena((arena) {
  const max = 64;
  final out = arena<b.SipcoreAudioDevice>(max);
  final n = b.sipcoreAudioDevices(role.index, out, max);
  if (n < 0) throw SipCoreException('audio devices', -n);
  return [
    for (var i = 0; i < n && i < max; i++)
      SipAudioDevice(b.cString(out[i].driver, 32), b.cString(out[i].name, 192), isDefault: out[i].isDefault != 0),
  ];
});

String _hears() => _withArena((arena) {
  const size = 65536;
  final out = arena<Uint8>(size).cast<Utf8>();
  _check('hears', b.sipcoreTestHears(out, size));
  return out.toDartString();
});

void _withId(String op, String id, int Function(Pointer<Utf8>) fn) =>
    _withArena((arena) => _check(op, fn(_str(arena, id))));

SipCallInfo _info(b.SipcoreCallInfo c) => SipCallInfo(
  call: b.cString(c.call, b.handleSize),
  account: b.cString(c.account, 64),
  peerUri: b.cString(c.peerUri, 256),
  peerName: b.cString(c.peerName, 128),
  codec: b.cString(c.codec, 32),
  state: c.state,
  outgoing: c.direction == 2,
  onHold: c.onHold != 0,
  muted: c.muted != 0,
  secure: c.secure != 0,
  sampleRate: c.srate,
  duration: Duration(seconds: c.durationS),
);

T _withArena<T>(T Function(Arena arena) fn) => using(fn);

Pointer<Utf8> _str(Arena arena, String? s) => s == null ? nullptr : s.toNativeUtf8(allocator: arena);

void _check(String op, int err) {
  if (err != 0) throw SipCoreException(op, err);
}
