import 'dart:async';

import 'package:meta/meta.dart';

import '../models/call_snapshot.dart';
import '../models/call_state.dart';

/// Configuration for a [SipUserAgent] instance.
@immutable
class SipUaConfig {
  SipUaConfig({
    required this.socketUri,
    required this.username,
    required this.password,
    required this.domain,
    this.displayName = '',
    Map<String, String> socketHeaders = const <String, String>{},
    this.registerExpires = const Duration(seconds: 300),
    this.keepAliveInterval = const Duration(seconds: 25),
    this.reconnectMin = const Duration(seconds: 1),
    this.reconnectMax = const Duration(seconds: 30),
    this.transactionTimeout = const Duration(seconds: 32),
    this.userAgent = 'NeoPBX mobile',
    this.registerAnswerTimeout = const Duration(seconds: 6),
    this.restartRetry = const Duration(milliseconds: 500),
    this.restartRetries = 60,
  }) : socketHeaders = Map<String, String>.unmodifiable(socketHeaders);

  final Uri socketUri;
  final String username;
  final String password;
  final String domain;
  final String displayName;
  final Map<String, String> socketHeaders;
  final Duration registerExpires;
  final Duration keepAliveInterval;
  final Duration reconnectMin;
  final Duration reconnectMax;
  final Duration transactionTimeout;
  final String userAgent;

  /// How long a new socket waits for the first answer to its REGISTER
  /// before a fresh socket takes over: a socket that opened but answered
  /// nothing held the phone back for 19 s (#2311).
  final Duration registerAnswerTimeout;

  /// After the server said it restarts with the keeper holding the device
  /// ([sipCloseRestartHeld], a restart or an update), the
  /// socket opens again every [restartRetry], at most [restartRetries]
  /// times, instead of backing off as after a network error.
  final Duration restartRetry;
  final int restartRetries;
}

/// The close a server sends when it restarts while the SIP keeper holds the
/// client's connection to the phone system (4012, docs/web-caller.md): the
/// registration and the calls wait in the keeper, so the client reconnects
/// at once and keeps the phone ready (#2311). Every other close, going away
/// (1001) included, is a lost connection.
const int sipCloseRestartHeld = 4012;

/// The close a server sends when it moves an idle device to a newer SIP
/// keeper (4013, docs/web-caller.md, #2319): taken as [sipCloseRestartHeld],
/// with the new socket at once, since the server is up.
const int sipCloseMoved = 4013;

/// Whether a close leaves the device's registration and calls with the SIP
/// keeper: a restart (4012) or a move to a newer keeper (4013).
bool sipCloseKeepsDevice(int? code) => code == sipCloseRestartHeld || code == sipCloseMoved;

/// The close a client sends when it gives up a socket that stalled and opens
/// a new one at once (4010): the server leaves the connection to the phone
/// system to the keeper for the new socket instead of ending it (#2311).
const int sipCloseComingBack = 4010;

/// A step of a socket's start, for the log: where a connect or a
/// registration stalled (#2311).
enum SipStep {
  /// The WebSocket opened; ms since the connect began.
  socketOpen,

  /// The socket's first REGISTER went out; ms since the socket opened.
  registerSent,

  /// The first answer to it came; ms since it went out, with its status.
  registerAnswer,

  /// No answer within the registration's timeout: a fresh socket follows.
  registerStalled,

  /// The server restarts and the SIP keeper holds the connection (4012).
  serverRestart,

  /// The open socket ended otherwise, with the close code as its status; ms
  /// since the step before.
  socketLost,
}

/// Dialog identifiers needed for an RFC 3891 `Replaces` header.
@immutable
class SipReplacesTarget {
  const SipReplacesTarget({
    required this.callId,
    required this.remoteTag,
    required this.localTag,
  });

  final String callId;
  final String remoteTag;
  final String localTag;

  /// Formats `call-id;to-tag=<remoteTag>;from-tag=<localTag>` per RFC 3891.
  String toHeaderValue() => '$callId;to-tag=$remoteTag;from-tag=$localTag';
}

/// Who initiated session termination.
enum SipEndOriginator {
  local,
  remote,
  system,
}

/// Reason a [SipCallSession] ended at the SIP signalling layer.
@immutable
class SipSessionEnd {
  const SipSessionEnd({
    required this.originator,
    this.statusCode = 0,
    this.reasonPhrase = '',
    this.cause = '',
    this.answeredElsewhere = false,
  });

  final SipEndOriginator originator;
  final int statusCode;
  final String reasonPhrase;
  final String cause;
  final bool answeredElsewhere;

  @override
  String toString() =>
      'SipSessionEnd(originator: $originator, statusCode: $statusCode, '
      'cause: $cause, answeredElsewhere: $answeredElsewhere)';
}

/// What became of a call's hang-up or answer that could not go out at once
/// (#2324), and of its INVITE.
enum SipDelivery {
  /// The first answer to the call's INVITE came: the server has the call
  /// (#3219).
  inviteAnswered,

  /// The call has ended here, its BYE waits for a socket with none expected
  /// soon: the other side may still be connected.
  hangupWaiting,

  /// A BYE reported as waiting went out.
  hangupSent,

  /// A BYE that waited was given up: the client stopped.
  hangupDropped,

  /// An answer had no ACK within 32 seconds: the call ended with a BYE.
  answerUnconfirmed,
}

/// Exception thrown when an in-dialog SIP transaction (such as re-INVITE) fails.
class SipTransactionException implements Exception {
  const SipTransactionException(
    this.message, {
    this.statusCode = 0,
    this.reasonPhrase = '',
    this.connectionLost = false,
  });

  final String message;
  final int statusCode;
  final String reasonPhrase;

  /// No answer came because the socket was not open or closed under the
  /// request: it may never have reached the server (#2324).
  final bool connectionLost;

  @override
  String toString() =>
      'SipTransactionException($statusCode $reasonPhrase): $message';
}

/// Replaceable abstraction for a single SIP call dialog.
abstract interface class SipCallSession {
  String get id;
  CallDirection get direction;
  CallParty get remote;

  /// Initial remote SDP offer for incoming calls, or null for outgoing calls.
  String? get initialRemoteSdp;

  /// Value of `X-NeoPBX-Take` on an incoming INVITE, or null when absent.
  String? get takeCallId;

  /// The server's id of the call an incoming INVITE belongs to, from
  /// `X-NeoPBX-Call` (or `X-NeoPBX-Take`), or null when the server sent
  /// neither (another SIP server, an outgoing call).
  String? get serverCallId;

  /// Dialog identifiers for RFC 3891 attended transfer once dialog is confirmed.
  SipReplacesTarget? get replacesTarget;

  /// Provisional response for an outgoing call (`180` or `183`).
  ///
  /// [remoteSdp] is non-null when `183` carried an early media SDP answer.
  set onProgress(void Function(int statusCode, String? remoteSdp)? handler);

  /// `200 OK` received on an outgoing INVITE with the remote SDP answer.
  set onAccepted(FutureOr<void> Function(String remoteSdp)? handler);

  /// Dialog confirmed (ACK sent for outgoing, or ACK received for incoming).
  set onConfirmed(void Function()? handler);

  /// Session ended or failed.
  set onEnded(void Function(SipSessionEnd end)? handler);

  /// Remote party sent an in-dialog re-INVITE (hold, unhold, or identity update).
  ///
  /// The handler processes [remoteSdp] (which may be null for an offerless
  /// re-INVITE) and returns the local SDP answer to place in `200 OK`.
  set onRemoteReInvite(
    Future<String> Function(String? remoteSdp, CallParty? updatedParty)?
        handler,
  );

  /// Remote party sent an SDP answer in the `ACK` following an offerless re-INVITE.
  set onRemoteAckAnswer(FutureOr<void> Function(String remoteSdp)? handler);

  /// Makes a new offer for a call placed here whose first one has no address
  /// ([hasAddress]): the network was gone when it was made.
  set onNewOffer(Future<String> Function()? handler);

  /// Remote party identity updated via `P-Asserted-Identity` (re-INVITE or UPDATE).
  set onRemoteIdentityUpdate(void Function(CallParty party)? handler);

  /// Transfer NOTIFY outcome for an outgoing REFER (`ok` true on 2xx sipfrag).
  set onTransferResult(void Function(bool ok, int? statusCode)? handler);

  /// Answers a ringing incoming call with [localSdpAnswer].
  Future<void> answer(String localSdpAnswer);

  /// Cancels an outgoing ringing call, declines an incoming ringing call, or sends BYE.
  Future<void> hangup({int rejectStatusCode = 603, String? rejectReason});

  /// Sends an in-dialog re-INVITE with [localSdpOffer] and returns the remote SDP answer.
  Future<String> sendReInvite(String localSdpOffer);

  /// How long a key may wait for the socket and its answer: after that a menu
  /// has moved on.
  static const dtmfTimeout = Duration(seconds: 4);

  /// Sends an in-dialog SIP INFO DTMF tone (`application/dtmf-relay`). One that
  /// has not gone out after [dtmfTimeout] never does.
  Future<void> sendDtmfInfo(String tone, {int durationMs = 100});

  /// Sends an in-dialog REFER for blind transfer or attended transfer ([replaces]).
  Future<void> refer(String target, {SipReplacesTarget? replaces});
}

/// Replaceable abstraction for the SIP over WebSocket user agent.
///
/// The [CallEngine] depends only on this interface, so the underlying SIP stack
/// can be swapped without changing call state or media logic.
abstract interface class SipUserAgent {
  /// WebSocket connected and ready for SIP traffic.
  set onConnected(void Function()? handler);

  /// WebSocket closed with RFC 6455 close [code] and [reason].
  set onDisconnected(void Function(int code, String reason)? handler);

  /// SIP REGISTER succeeded (`200 OK`).
  set onRegistered(void Function()? handler);

  /// SIP registration ended or expired.
  set onUnregistered(void Function()? handler);

  /// SIP REGISTER failed with [statusCode] (`0` for timeout or transport error).
  set onRegistrationFailed(void Function(int statusCode)? handler);

  /// Incoming SIP INVITE arrived.
  set onIncomingCall(void Function(SipCallSession session)? handler);

  /// Each [SipStep] of a socket's start, with its milliseconds and, for an
  /// answer, its status.
  set onStep(void Function(SipStep step, int ms, int? status)? handler);

  /// Whether the socket to the server is open: during a server's restart the
  /// phone stays registered while it is not (#2311).
  bool get isConnected;

  /// Asterisk checked this phone (OPTIONS), as it does once a minute: the phone is
  /// awake for it.
  set onChecked(void Function()? handler);

  /// The app rests, connected only to ring: no keep-alive besides the socket's
  /// own pings.
  set resting(bool on);

  /// What became of a call's hang-up or answer that could not go out at
  /// once (#2324).
  set onDelivery(void Function(String callId, SipDelivery what)? handler);

  /// Hang-ups (BYE, CANCEL, the refusal of a ringing call) that wait for a
  /// socket.
  int get pendingHangups;

  /// Called with [pendingHangups] each time it changes.
  set onPendingHangups(void Function(int count)? handler);

  /// Waits at most [limit] for the waiting hang-ups to go out: true when
  /// none waits any more.
  Future<bool> sendPendingHangups(Duration limit);

  /// Starts connecting and registering.
  void start();

  /// Opens no new WebSocket from here on; the sessions go on until [stop].
  void detach();

  /// Unregisters cleanly, ends sessions and closes the WebSocket.
  Future<void> stop();

  /// Sends a REGISTER immediately (for example after credential refresh).
  void register();

  /// Updates the SIP password used on the next REGISTER and Digest challenges.
  void updateCredentials({
    required String password,
    Map<String, String>? socketHeaders,
  });

  /// Forces an immediate socket reconnect (for example after a network switch).
  void reconnectNow();

  /// Leaves a WebSocket handshake that is still open after a short wait and
  /// opens a new socket; a handshake that opens in time is kept. Does nothing
  /// while no handshake is in flight (#1294).
  void reconnectIfStuck();

  /// Asks the registrar again over the open socket and reports whether it
  /// answered within [timeout]. Without an answer the socket is taken for
  /// dead and a new one opens (#1296).
  Future<bool> checkAlive(Duration timeout);

  /// Places a new outgoing call with [localSdpOffer].
  ///
  /// When [onCreated] is provided, it runs synchronously after the session
  /// object is created and before the initial INVITE is written to the socket,
  /// so callers can wire session callbacks without racing fast responses.
  Future<SipCallSession> invite(
    String target,
    String localSdpOffer, {
    void Function(SipCallSession session)? onCreated,
  });
}

/// Factory creating a [SipUserAgent] from [SipUaConfig].
typedef SipUserAgentFactory = SipUserAgent Function(SipUaConfig config);
