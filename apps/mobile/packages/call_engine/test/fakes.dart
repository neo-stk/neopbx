import 'dart:async';

import 'package:call_engine/call_engine.dart';

/// Builds a realistic DTLS-SRTP WebRTC SDP for offline tests.
String buildTestSdp({
  SdpDirection direction = SdpDirection.sendrecv,
  int iceUfrag = 1,
  List<String> codecs = const <String>['opus', 'G722', 'PCMA', 'PCMU', 'telephone-event'],
  bool includeDtls = true,
  String connectionIp = '192.0.2.10',
}) {
  final ptByCodec = <String, String>{
    'opus': '111',
    'G722': '9',
    'PCMA': '8',
    'PCMU': '0',
    'telephone-event': '126',
  };
  final rtpmapByCodec = <String, String>{
    'opus': 'a=rtpmap:111 opus/48000/2\r\na=fmtp:111 minptime=10;useinbandfec=1',
    'G722': 'a=rtpmap:9 G722/8000',
    'PCMA': 'a=rtpmap:8 PCMA/8000',
    'PCMU': 'a=rtpmap:0 PCMU/8000',
    'telephone-event': 'a=rtpmap:126 telephone-event/8000',
  };
  final pts = <String>[for (final c in codecs) ptByCodec[c]!];
  final lines = <String>[
    'v=0',
    'o=- 123456 $iceUfrag IN IP4 $connectionIp',
    's=-',
    't=0 0',
    'm=audio 9 UDP/TLS/RTP/SAVPF ${pts.join(' ')}',
    'c=IN IP4 $connectionIp',
    'a=rtcp:9 IN IP4 0.0.0.0',
    'a=ice-ufrag:ufrag$iceUfrag',
    'a=ice-pwd:passwordsecret1234567890$iceUfrag',
    if (includeDtls)
      'a=fingerprint:sha-256 00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF',
    if (includeDtls) 'a=setup:actpass',
    'a=mid:0',
    'a=${direction.name}',
    'a=rtcp-mux',
    for (final c in codecs) rtpmapByCodec[c]!,
    'a=candidate:1 1 udp 2122260223 $connectionIp 50000 typ host',
  ];
  return '${lines.join('\r\n')}\r\n';
}

/// In-memory [SipSocket] for deterministic offline tests.
class FakeSipSocket implements SipSocket {
  FakeSipSocket({
    required this.uri,
    required this.headers,
    required void Function(FakeSipSocket socket, String payload) onClientSend,
    void Function(FakeSipSocket socket, int code, String reason)? onClientClose,
  })  : _onClientSend = onClientSend,
        _onClientClose = onClientClose;

  final Uri uri;
  final Map<String, String> headers;
  final void Function(FakeSipSocket socket, String payload) _onClientSend;
  final void Function(FakeSipSocket socket, int code, String reason)?
      _onClientClose;

  final StreamController<String> _incoming =
      StreamController<String>.broadcast();
  final Completer<SipSocketCloseEvent> _done =
      Completer<SipSocketCloseEvent>();

  bool _open = true;

  /// How long the client's close takes: a socket whose peer is gone waits
  /// for a close frame that never comes (dart:io gives up after 5 seconds).
  Duration closeDelay = Duration.zero;

  final List<String> sentFrames = <String>[];

  /// The code the client closed the socket with, if it did.
  int? clientCloseCode;

  @override
  bool get isOpen => _open;

  @override
  Stream<String> get messages => _incoming.stream;

  @override
  Future<SipSocketCloseEvent> get done => _done.future;

  @override
  void send(String message) {
    if (!_open) {
      throw StateError('FakeSipSocket is closed');
    }
    sentFrames.add(message);
    _onClientSend(this, message);
  }

  /// Delivers a SIP frame from the fake server to the client.
  void deliverFromServer(String frame) {
    if (_open && !_incoming.isClosed) {
      _incoming.add(frame);
    }
  }

  /// Closes the socket from the server side with [code] and [reason].
  void closeFromServer(int code, [String reason = '']) {
    if (!_open) {
      return;
    }
    _open = false;
    if (!_done.isCompleted) {
      _done.complete(SipSocketCloseEvent(code: code, reason: reason));
    }
    unawaited(_incoming.close());
  }

  @override
  Future<void> close([int code = 1000, String reason = '']) async {
    if (!_open) {
      return;
    }
    if (closeDelay > Duration.zero) {
      await Future<void>.delayed(closeDelay);
      if (!_open) {
        return;
      }
    }
    _open = false;
    clientCloseCode = code;
    _onClientClose?.call(this, code, reason);
    if (!_done.isCompleted) {
      _done.complete(SipSocketCloseEvent(code: code, reason: reason));
    }
    await _incoming.close();
  }
}

/// Captured client-sent SIP INFO DTMF event.
class RecordedDtmfInfo {
  const RecordedDtmfInfo({
    required this.callId,
    required this.signal,
    required this.durationMs,
  });

  final String callId;
  final String signal;
  final int durationMs;
}

/// Captured client-sent SIP REFER request.
class RecordedRefer {
  const RecordedRefer({
    required this.callId,
    required this.referTo,
    required this.referredBy,
  });

  final String callId;
  final String referTo;
  final String? referredBy;
}

/// Captured client-sent in-dialog re-INVITE.
class RecordedReInvite {
  const RecordedReInvite({
    required this.callId,
    required this.sdp,
    required this.direction,
    required this.iceUfrag,
  });

  final String callId;
  final String sdp;
  final SdpDirection direction;
  final String? iceUfrag;
}

/// Scriptable SIP/WebSocket server matching NeoPBX `/ws/sip` + Asterisk 24 rules.
///
/// Validates every outgoing client frame against NeoPBX's `sipws` proxy check
/// (`neopbx-server/console/sipws/sip.go`): strict CRLF, no folded headers,
/// single From/To, allowed methods, and username binding.
class FakeSipServer {
  FakeSipServer({
    this.expectedUsername = 'dev-web-1',
    this.password = 'secret-1',
    this.domain = 'pbx.example.com',
    this.digestAlgorithm = 'MD5',
  });

  String expectedUsername;
  String password;
  String domain;
  String digestAlgorithm;

  /// If non-null, the next [connect] call fails with this exception.
  Exception? nextConnectError;

  /// If > 0, the next N [connect] calls fail with [SipSocketConnectException].
  int failNextConnects = 0;

  /// While true, [connect] waits until the test calls [releaseConnect]: the
  /// WebSocket handshake is in flight.
  bool holdConnects = false;
  final List<Completer<void>> _heldConnects = <Completer<void>>[];

  /// Handshakes [holdConnects] keeps waiting.
  int get heldConnectCount =>
      _heldConnects.where((c) => !c.isCompleted).length;

  /// Lets the [index]th held handshake (in the order the client asked) finish.
  void releaseConnect(int index) => _heldConnects[index].complete();

  /// The next N handshakes get no answer: the client gives up after 15
  /// seconds. The server may still open them ([openGivenUp]).
  int stallNextConnects = 0;

  /// Opens a handshake the client gave up: the line stood still, and what it
  /// held arrives now. Nobody reads that socket.
  void openGivenUp() {
    final uri = Uri.parse('wss://pbx.example.com/ws/sip');
    halfOpen.add(_open(uri, const <String, String>{}));
  }

  /// Most sockets of the device open at once, as the server saw them.
  int maxOpenSockets = 0;

  /// Sockets whose frames from the client get lost (a NAT that dropped the
  /// flow): the client still sees them open.
  final Set<FakeSipSocket> halfOpen = <FakeSipSocket>{};

  /// The next N sockets open but nothing the client sends on them arrives:
  /// a socket the server took and never answered on (#2311).
  int silentNextSockets = 0;

  /// Whether outgoing INVITEs auto-respond with 180 + 200 (or custom status).
  bool autoAnswerOutgoing = true;

  /// Drop outgoing INVITEs completely without even 100 Trying (for timeout tests).
  bool dropOutgoingInvites = false;

  /// Status code used for outgoing INVITE responses (`200` by default).
  int outgoingInviteStatus = 200;
  String outgoingInviteReason = 'OK';
  String? outgoingInviteReasonHeader;
  bool sendEarlyMedia183 = false;
  bool challengeInviteWith407 = false;

  /// How long the challenge of an INVITE takes.
  Duration challengeDelay = Duration.zero;
  String? outgoingAnswerPai;

  /// Optional status code to reject the next client re-INVITE (for example 481 or 503).
  final List<int> nextReInviteErrorStatuses = <int>[];

  /// How long the server takes to answer a client re-INVITE.
  Duration reInviteDelay = Duration.zero;

  /// Reject REGISTER with this status code even when password matches.
  int? forceRegisterErrorStatus;

  /// How long the registrar takes to answer a REGISTER that carries the
  /// digest (a slow network's second round trip); the challenge goes out at
  /// once.
  Duration authedRegisterDelay = Duration.zero;

  final List<FakeSipSocket> sockets = <FakeSipSocket>[];
  final List<SipMessage> receivedMessages = <SipMessage>[];
  final List<String> sipwsViolations = <String>[];
  final List<RecordedDtmfInfo> dtmfInfos = <RecordedDtmfInfo>[];
  final List<RecordedRefer> refers = <RecordedRefer>[];
  final List<RecordedReInvite> clientReInvites = <RecordedReInvite>[];
  final List<SipRequest> clientUpdates = <SipRequest>[];

  int connectCount = 0;
  int keepAliveCount = 0;
  int registerSuccessCount = 0;
  int unregisterCount = 0;
  int cancelCount = 0;

  /// Leaves a CANCEL unanswered: the call's own answer can still come.
  bool ignoreCancel = false;
  int byeCount = 0;
  int optionsOkCount = 0;

  final Map<String, _ServerDialog> _dialogs = <String, _ServerDialog>{};
  final Map<String, Completer<SipResponse>> _pendingServerTx =
      <String, Completer<SipResponse>>{};

  int _nonceCounter = 1;
  int _serverCSeq = 100;
  int _tagCounter = 1;

  FakeSipSocket? get activeSocket {
    for (var i = sockets.length - 1; i >= 0; i--) {
      if (sockets[i].isOpen) {
        return sockets[i];
      }
    }
    return null;
  }

  /// [SipSocketConnector] function to pass into [CallEngineConfig.socketConnector].
  Future<SipSocket> connect(
    Uri uri, {
    Map<String, String> headers = const <String, String>{},
  }) async {
    connectCount++;
    if (nextConnectError != null) {
      final err = nextConnectError!;
      nextConnectError = null;
      throw err;
    }
    if (failNextConnects > 0) {
      failNextConnects--;
      throw const SipSocketConnectException('simulated connect failure');
    }
    if (stallNextConnects > 0) {
      stallNextConnects--;
      await Future<void>.delayed(const Duration(seconds: 15));
      throw const SipSocketConnectException('simulated timeout', timedOut: true);
    }
    if (holdConnects) {
      final held = Completer<void>();
      _heldConnects.add(held);
      await held.future;
    }
    return _open(uri, headers);
  }

  FakeSipSocket _open(Uri uri, Map<String, String> headers) {
    final socket = FakeSipSocket(
      uri: uri,
      headers: Map<String, String>.from(headers),
      onClientSend: _handleClientFrame,
    );
    final open = sockets.where((s) => s.isOpen).length + 1;
    if (open > maxOpenSockets) maxOpenSockets = open;
    // Like the server's /ws/sip: one socket per device, the newest wins and
    // the one before it closes as replaced (4000).
    for (final older in sockets.where((s) => s.isOpen).toList()) {
      older.closeFromServer(4000, 'replaced');
    }
    sockets.add(socket);
    if (silentNextSockets > 0) {
      silentNextSockets--;
      halfOpen.add(socket);
    }
    return socket;
  }

  /// Sends a server-initiated SIP OPTIONS ping to test 200 OK handling.
  Future<SipResponse> sendOptions() {
    final socket = activeSocket;
    if (socket == null) {
      throw StateError('No active socket');
    }
    final branch = 'z9hG4bKsrv-opt-${_serverCSeq++}';
    final req = SipRequest(
      method: 'OPTIONS',
      requestUri: 'sip:$expectedUsername@client.invalid;transport=ws',
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', '<sip:asterisk@$domain>;tag=opt$_serverCSeq'),
        SipHeader('To', '<sip:$expectedUsername@$domain>'),
        SipHeader('Call-ID', 'opt-$_serverCSeq@$domain'),
        SipHeader('CSeq', '$_serverCSeq OPTIONS'),
      ],
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Delivers an incoming SIP INVITE to the client and returns the server dialog ID.
  String sendIncomingInvite({
    String callId = 'in-call-1',
    String fromNumber = '201',
    String fromName = 'Jonas Weber',
    String? paiNumber,
    String? paiName,
    String? sdp,
    List<SipHeader> extraHeaders = const <SipHeader>[],
  }) {
    final socket = activeSocket;
    if (socket == null) {
      throw StateError('No active socket');
    }
    final remoteTag = 'srvtag${_tagCounter++}';
    final branch = 'z9hG4bKsrv-inv-${_serverCSeq++}';
    final fromHeader = fromName.isEmpty
        ? '<sip:$fromNumber@$domain>;tag=$remoteTag'
        : '"$fromName" <sip:$fromNumber@$domain>;tag=$remoteTag';
    final offerSdp = sdp ?? buildTestSdp();
    final req = SipRequest(
      method: 'INVITE',
      requestUri: 'sip:$expectedUsername@client.invalid;transport=ws',
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', fromHeader),
        SipHeader('To', '<sip:$expectedUsername@$domain>'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq INVITE'),
        SipHeader('Contact', '<sip:asterisk@$domain;transport=ws>'),
        if (paiNumber != null)
          SipHeader(
            'P-Asserted-Identity',
            paiName != null && paiName.isNotEmpty
                ? '"$paiName" <sip:$paiNumber@$domain>'
                : '<sip:$paiNumber@$domain>',
          ),
        ...extraHeaders,
        const SipHeader('Content-Type', 'application/sdp'),
      ],
      body: offerSdp,
    );
    _dialogs[callId] = _ServerDialog(
      callId: callId,
      serverTag: remoteTag,
      remotePartyUri: 'sip:$fromNumber@$domain',
      remoteFromHeader: fromHeader,
      inviteViaBranch: branch,
      inviteCSeq: _serverCSeq,
      clientUri: 'sip:$expectedUsername@$domain',
    );
    socket.deliverFromServer(req.serialize());
    return callId;
  }

  /// Sends ACK to confirm an answered incoming call.
  void sendAckForIncoming(String callId) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-ack-${_serverCSeq++}';
    final ack = SipRequest(
      method: 'ACK',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader(
          'To',
          dialog.clientTag != null
              ? '<${dialog.clientUri}>;tag=${dialog.clientTag}'
              : '<${dialog.clientUri}>',
        ),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '${dialog.inviteCSeq} ACK'),
      ],
    );
    socket.deliverFromServer(ack.serialize());
  }

  /// Sends CANCEL for a ringing incoming call (with optional Reason header).
  void sendCancelForIncoming(String callId, {String? reasonHeader}) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final cancel = SipRequest(
      method: 'CANCEL',
      requestUri: 'sip:$expectedUsername@client.invalid;transport=ws',
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=${dialog.inviteViaBranch}'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '${dialog.inviteCSeq} CANCEL'),
        if (reasonHeader != null) SipHeader('Reason', reasonHeader),
      ],
    );
    socket.deliverFromServer(cancel.serialize());
  }

  /// Sends an in-dialog re-INVITE from the server (e.g. remote hold / unhold).
  Future<SipResponse> sendRemoteReInvite(
    String callId, {
    required SdpDirection direction,
    String? paiNumber,
    String? paiName,
    String? customSdp,
  }) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-reinv-${_serverCSeq++}';
    final sdp = customSdp ?? buildTestSdp(direction: direction);
    final req = SipRequest(
      method: 'INVITE',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq INVITE'),
        SipHeader('Contact', '<sip:asterisk@$domain;transport=ws>'),
        if (paiNumber != null)
          SipHeader(
            'P-Asserted-Identity',
            paiName != null && paiName.isNotEmpty
                ? '"$paiName" <sip:$paiNumber@$domain>'
                : '<sip:$paiNumber@$domain>',
          ),
        const SipHeader('Content-Type', 'application/sdp'),
      ],
      body: sdp,
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Sends an offerless in-dialog re-INVITE from the server.
  Future<SipResponse> sendOfferlessRemoteReInvite(String callId) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-olreinv-${_serverCSeq++}';
    final req = SipRequest(
      method: 'INVITE',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq INVITE'),
        SipHeader('Contact', '<sip:asterisk@$domain;transport=ws>'),
      ],
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Sends an in-dialog ACK carrying an SDP answer (for offerless re-INVITEs).
  void sendAckWithSdp(
    String callId, {
    required int cseq,
    required String sdp,
  }) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-acksdp-${_serverCSeq++}';
    final ack = SipRequest(
      method: 'ACK',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$cseq ACK'),
        const SipHeader('Content-Type', 'application/sdp'),
      ],
      body: sdp,
    );
    socket.deliverFromServer(ack.serialize());
  }

  /// Sends an in-dialog UPDATE with optional `P-Asserted-Identity`.
  Future<SipResponse> sendRemoteUpdate(
    String callId, {
    String? paiNumber,
    String? paiName,
  }) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-upd-${_serverCSeq++}';
    final req = SipRequest(
      method: 'UPDATE',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq UPDATE'),
        if (paiNumber != null)
          SipHeader(
            'P-Asserted-Identity',
            paiName != null && paiName.isNotEmpty
                ? '"$paiName" <sip:$paiNumber@$domain>'
                : '<sip:$paiNumber@$domain>',
          ),
      ],
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Sends a `NOTIFY` (`Event: refer`) for a pending REFER transfer.
  Future<SipResponse> sendReferNotify(String callId, int sipFragStatus,
      [String reason = 'OK']) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-not-${_serverCSeq++}';
    final req = SipRequest(
      method: 'NOTIFY',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq NOTIFY'),
        const SipHeader('Event', 'refer'),
        SipHeader(
          'Subscription-State',
          sipFragStatus >= 200 ? 'terminated;reason=noresource' : 'active',
        ),
        const SipHeader('Content-Type', 'message/sipfrag;version=2.0'),
      ],
      body: 'SIP/2.0 $sipFragStatus $reason\r\n',
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Sends an in-dialog BYE from the remote side.
  Future<SipResponse> sendRemoteBye(String callId, {String? reasonHeader}) {
    final socket = activeSocket;
    final dialog = _dialogs[callId];
    if (socket == null || dialog == null) {
      throw StateError('Unknown dialog $callId');
    }
    final branch = 'z9hG4bKsrv-bye-${_serverCSeq++}';
    final req = SipRequest(
      method: 'BYE',
      requestUri: dialog.clientContact ?? dialog.clientUri,
      headers: <SipHeader>[
        SipHeader('Via', 'SIP/2.0/WSS $domain;branch=$branch'),
        const SipHeader('Max-Forwards', '70'),
        SipHeader('From', dialog.remoteFromHeader),
        SipHeader('To', '<${dialog.clientUri}>;tag=${dialog.clientTag}'),
        SipHeader('Call-ID', callId),
        SipHeader('CSeq', '$_serverCSeq BYE'),
        if (reasonHeader != null) SipHeader('Reason', reasonHeader),
      ],
    );
    return _sendServerRequest(socket, branch, req);
  }

  /// Manually delivers a provisional or final response for a pending outgoing INVITE.
  void respondToOutgoingInvite(
    String callId, {
    required int statusCode,
    String reasonPhrase = 'OK',
    String? sdp,
    String? reasonHeader,
    String? paiHeader,
  }) {
    final dialog = _dialogs[callId];
    final socket = activeSocket;
    if (dialog == null || socket == null || dialog.lastClientInvite == null) {
      throw StateError('No pending outgoing INVITE for $callId');
    }
    _sendResponse(
      socket,
      dialog.lastClientInvite!,
      statusCode,
      reasonPhrase,
      toTag: dialog.serverTag,
      includeContact: statusCode >= 180 && statusCode < 300,
      contentType: sdp != null ? 'application/sdp' : null,
      body: sdp ?? '',
      extraHeaders: <SipHeader>[
        if (reasonHeader != null) SipHeader('Reason', reasonHeader),
        if (paiHeader != null) SipHeader('P-Asserted-Identity', paiHeader),
      ],
    );
  }

  Future<SipResponse> _sendServerRequest(
    FakeSipSocket socket,
    String branch,
    SipRequest request,
  ) {
    final completer = Completer<SipResponse>();
    _pendingServerTx[branch] = completer;
    socket.deliverFromServer(request.serialize());
    return completer.future;
  }

  void _handleClientFrame(FakeSipSocket socket, String payload) {
    // A half-open socket: what the client sends reaches nobody
    if (halfOpen.contains(socket)) {
      return;
    }
    // RFC 5626 CRLF keep-alive.
    if (payload.trim().isEmpty && payload.length <= 4) {
      keepAliveCount++;
      socket.deliverFromServer('\r\n');
      return;
    }

    _validateSipWsFrame(payload);

    final message = SipMessage.tryParse(payload);
    if (message == null) {
      sipwsViolations.add('Unparseable SIP frame: $payload');
      return;
    }
    receivedMessages.add(message);

    switch (message) {
      case SipResponse():
        _handleClientResponse(message);
      case SipRequest():
        _handleClientRequest(socket, message);
    }
  }

  /// Mirrors `neopbx-server/console/sipws/sip.go` (`checkFromBrowser`).
  void _validateSipWsFrame(String raw) {
    final sep = raw.indexOf('\r\n\r\n');
    if (sep < 0) {
      sipwsViolations.add('Missing CRLFCRLF header terminator');
      return;
    }
    final head = raw.substring(0, sep);
    for (var i = 0; i < head.length; i++) {
      if (head.codeUnitAt(i) == 0x0A &&
          (i == 0 || head.codeUnitAt(i - 1) != 0x0D)) {
        sipwsViolations.add('Bare LF in SIP headers');
        return;
      }
    }
    final lines = head.split('\r\n');
    for (var i = 1; i < lines.length; i++) {
      if (lines[i].startsWith(' ') || lines[i].startsWith('\t')) {
        sipwsViolations.add('Folded header line not allowed: ${lines[i]}');
      }
    }
    final msg = SipMessage.tryParse(raw);
    if (msg is SipRequest) {
      const allowed = <String>{
        'REGISTER',
        'INVITE',
        'ACK',
        'BYE',
        'CANCEL',
        'OPTIONS',
        'INFO',
        'UPDATE',
        'REFER',
        'NOTIFY',
        'SUBSCRIBE',
        'MESSAGE',
        'PRACK',
      };
      if (!allowed.contains(msg.method)) {
        sipwsViolations.add('Disallowed method: ${msg.method}');
      }
      if (msg.allHeaders('From').length != 1 ||
          msg.allHeaders('To').length != 1) {
        sipwsViolations.add('Expected single From and single To header');
      }
      final toTag = msg.to?.tag;
      final outOfDialog = toTag == null || toTag.isEmpty;
      if (outOfDialog && msg.from?.uri.user != expectedUsername) {
        sipwsViolations.add(
          'Out-of-dialog From user ${msg.from?.uri.user} != $expectedUsername',
        );
      }
      for (final hName in const <String>[
        'Authorization',
        'Proxy-Authorization',
      ]) {
        final auth = msg.header(hName);
        if (auth != null) {
          final match = RegExp(r'username="([^"]*)"').firstMatch(auth);
          if (match == null || match.group(1) != expectedUsername) {
            sipwsViolations.add(
              '$hName username ${match?.group(1)} != $expectedUsername',
            );
          }
        }
      }
    }
  }

  void _handleClientResponse(SipResponse response) {
    final callId = response.callId;
    if (callId != null && _dialogs.containsKey(callId)) {
      final dialog = _dialogs[callId]!;
      final toTag = response.to?.tag;
      if (toTag != null && toTag.isNotEmpty) {
        dialog.clientTag = toTag;
      }
      final contact = response.contact?.uri.toUriString();
      if (contact != null && contact.isNotEmpty) {
        dialog.clientContact = contact;
      }
    }
    if (response.cseq?.method == 'OPTIONS' && response.statusCode == 200) {
      optionsOkCount++;
    }
    final branch = response.topViaBranch;
    if (branch != null && !response.isProvisional) {
      final pending = _pendingServerTx.remove(branch);
      if (pending != null && !pending.isCompleted) {
        pending.complete(response);
      }
    }
  }

  void _handleClientRequest(FakeSipSocket socket, SipRequest req) {
    switch (req.method) {
      case 'REGISTER':
        _handleRegister(socket, req);
      case 'INVITE':
        _handleClientInvite(socket, req);
      case 'CANCEL':
        cancelCount++;
        // As a server whose answer to the call crossed the CANCEL
        if (ignoreCancel) return;
        _sendResponse(socket, req, 200, 'OK');
        final callId = req.callId;
        final dialog = callId == null ? null : _dialogs[callId];
        if (dialog?.lastClientInvite != null) {
          _sendResponse(
            socket,
            dialog!.lastClientInvite!,
            487,
            'Request Terminated',
            toTag: dialog.serverTag,
          );
        }
      case 'ACK':
        if (_answeredReInvites[req.callId] == req.cseq?.sequence) {
          _answeredReInvites.remove(req.callId);
        }
        return;
      case 'BYE':
        byeCount++;
        _sendResponse(socket, req, 200, 'OK');
      case 'INFO':
        _handleClientInfo(socket, req);
      case 'REFER':
        _handleClientRefer(socket, req);
      case 'UPDATE':
        clientUpdates.add(req);
        _sendResponse(socket, req, 200, 'OK');
      default:
        _sendResponse(socket, req, 405, 'Method Not Allowed');
    }
  }

  void _handleRegister(FakeSipSocket socket, SipRequest req) {
    final auth = req.header('Authorization');
    if (auth == null) {
      _sendAuthChallenge(socket, req, 401, 'Unauthorized', 'WWW-Authenticate');
      return;
    }
    if (authedRegisterDelay > Duration.zero) {
      final delay = authedRegisterDelay;
      authedRegisterDelay = Duration.zero;
      Timer(delay, () {
        if (socket.isOpen) _handleRegister(socket, req);
      });
      return;
    }
    if (forceRegisterErrorStatus != null) {
      _sendResponse(socket, req, forceRegisterErrorStatus!, 'Forbidden');
      return;
    }
    if (!_verifyDigest(auth, method: 'REGISTER', uri: req.requestUri)) {
      _sendResponse(socket, req, 401, 'Unauthorized');
      return;
    }
    final expires = int.tryParse(req.header('Expires') ?? '') ?? 300;
    if (expires == 0) {
      unregisterCount++;
    } else {
      registerSuccessCount++;
    }
    _sendResponse(
      socket,
      req,
      200,
      'OK',
      extraHeaders: <SipHeader>[SipHeader('Expires', '$expires')],
    );
  }

  /// Answers a re-INVITE, late or once more, on the socket the device has now.
  void answerReInvite(SipRequest req) => _sendResponse(
        activeSocket!,
        req,
        200,
        'OK',
        includeContact: true,
        contentType: 'application/sdp',
        body: buildTestSdp(),
      );

  /// Every re-INVITE has to come again with the password.
  bool challengeReInvites = false;

  /// The CSeq of a call's re-INVITE whose answer has no ACK yet: like
  /// Asterisk, the server takes no other one until then.
  final Map<String?, int> _answeredReInvites = <String?, int>{};

  void _handleClientInvite(
    FakeSipSocket socket,
    SipRequest req, {
    bool late = false,
  }) {
    final callId = req.callId ?? '';
    final isReInvite = req.to?.tag != null && req.to!.tag!.isNotEmpty;

    if (isReInvite) {
      if (challengeReInvites && req.header('Authorization') == null) {
        _sendAuthChallenge(
            socket, req, 401, 'Unauthorized', 'WWW-Authenticate');
        return;
      }
      final dir = readAudioDirection(req.body);
      final ufragMatch = RegExp(r'^a=ice-ufrag:(\S+)', multiLine: true)
          .firstMatch(req.body);
      if (!late) {
        clientReInvites.add(
          RecordedReInvite(
            callId: callId,
            sdp: req.body,
            direction: dir,
            iceUfrag: ufragMatch?.group(1),
          ),
        );
        if (reInviteDelay > Duration.zero) {
          Timer(
            reInviteDelay,
            () => _handleClientInvite(socket, req, late: true),
          );
          return;
        }
      }
      if (_answeredReInvites.containsKey(callId)) {
        _sendResponse(socket, req, 500, 'Another INVITE transaction');
        return;
      }
      if (nextReInviteErrorStatuses.isNotEmpty) {
        final code = nextReInviteErrorStatuses.removeAt(0);
        _sendResponse(socket, req, code, 'Re-INVITE Error');
        return;
      }
      _answeredReInvites[callId] = req.cseq!.sequence;
      final answerDir = switch (dir) {
        SdpDirection.sendonly => SdpDirection.recvonly,
        SdpDirection.recvonly => SdpDirection.sendonly,
        SdpDirection.inactive => SdpDirection.inactive,
        SdpDirection.sendrecv => SdpDirection.sendrecv,
      };
      _sendResponse(
        socket,
        req,
        200,
        'OK',
        includeContact: true,
        contentType: 'application/sdp',
        body: buildTestSdp(direction: answerDir),
      );
      return;
    }

    if (challengeInviteWith407 && req.header('Proxy-Authorization') == null) {
      void challenge() => _sendAuthChallenge(
            socket,
            req,
            407,
            'Proxy Authentication Required',
            'Proxy-Authenticate',
          );
      if (challengeDelay > Duration.zero) {
        Timer(challengeDelay, challenge);
      } else {
        challenge();
      }
      return;
    }
    if (req.header('Proxy-Authorization') != null &&
        !_verifyDigest(
          req.header('Proxy-Authorization')!,
          method: 'INVITE',
          uri: req.requestUri,
        )) {
      _sendResponse(socket, req, 403, 'Forbidden');
      return;
    }

    final serverTag = 'srvout${_tagCounter++}';
    final targetUser = req.to?.uri.user ?? '201';
    final dialog = _ServerDialog(
      callId: callId,
      serverTag: serverTag,
      remotePartyUri: 'sip:$targetUser@$domain',
      remoteFromHeader: '<sip:$targetUser@$domain>;tag=$serverTag',
      inviteViaBranch: req.topViaBranch ?? '',
      inviteCSeq: req.cseq?.sequence ?? 1,
      clientUri: 'sip:$expectedUsername@$domain',
      clientTag: req.from?.tag,
      clientContact: req.contact?.uri.toUriString(),
      lastClientInvite: req,
    );
    _dialogs[callId] = dialog;

    if (dropOutgoingInvites) {
      return;
    }

    _sendResponse(socket, req, 100, 'Trying');

    if (!autoAnswerOutgoing) {
      return;
    }

    if (sendEarlyMedia183) {
      _sendResponse(
        socket,
        req,
        183,
        'Session Progress',
        toTag: serverTag,
        includeContact: true,
        contentType: 'application/sdp',
        body: buildTestSdp(),
      );
    } else {
      _sendResponse(socket, req, 180, 'Ringing', toTag: serverTag);
    }

    if (outgoingInviteStatus >= 200 && outgoingInviteStatus < 300) {
      _sendResponse(
        socket,
        req,
        outgoingInviteStatus,
        outgoingInviteReason,
        toTag: serverTag,
        includeContact: true,
        contentType: 'application/sdp',
        body: buildTestSdp(),
        extraHeaders: <SipHeader>[
          if (outgoingAnswerPai != null)
            SipHeader('P-Asserted-Identity', outgoingAnswerPai!),
        ],
      );
    } else {
      _sendResponse(
        socket,
        req,
        outgoingInviteStatus,
        outgoingInviteReason,
        toTag: serverTag,
        extraHeaders: <SipHeader>[
          if (outgoingInviteReasonHeader != null)
            SipHeader('Reason', outgoingInviteReasonHeader!),
        ],
      );
    }
  }

  void _handleClientInfo(FakeSipSocket socket, SipRequest req) {
    final sig = RegExp(r'Signal=([^\r\n]+)').firstMatch(req.body)?.group(1) ?? '';
    final dur = int.tryParse(
          RegExp(r'Duration=(\d+)').firstMatch(req.body)?.group(1) ?? '',
        ) ??
        0;
    dtmfInfos.add(
      RecordedDtmfInfo(
        callId: req.callId ?? '',
        signal: sig,
        durationMs: dur,
      ),
    );
    _sendResponse(socket, req, 200, 'OK');
  }

  void _handleClientRefer(FakeSipSocket socket, SipRequest req) {
    refers.add(
      RecordedRefer(
        callId: req.callId ?? '',
        referTo: req.header('Refer-To') ?? '',
        referredBy: req.header('Referred-By'),
      ),
    );
    _sendResponse(socket, req, 202, 'Accepted');
  }

  void _sendAuthChallenge(
    FakeSipSocket socket,
    SipRequest req,
    int statusCode,
    String reasonPhrase,
    String headerName,
  ) {
    final nonce = 'nonce${_nonceCounter++}';
    _sendResponse(
      socket,
      req,
      statusCode,
      reasonPhrase,
      extraHeaders: <SipHeader>[
        SipHeader(
          headerName,
          'Digest realm="$domain", nonce="$nonce", qop="auth", '
          'algorithm=$digestAlgorithm',
        ),
      ],
    );
  }

  bool _verifyDigest(
    String header, {
    required String method,
    required String uri,
  }) {
    final challenge = DigestChallenge(
      realm: _extractParam(header, 'realm') ?? domain,
      nonce: _extractParam(header, 'nonce') ?? '',
      algorithm: _extractParam(header, 'algorithm') ?? digestAlgorithm,
      qop: _extractParam(header, 'qop'),
      opaque: _extractParam(header, 'opaque'),
    );
    final cnonce = _extractParam(header, 'cnonce') ?? '';
    final nc = _extractParam(header, 'nc') ?? '00000001';
    final expectedHeader = DigestAuth().buildAuthorization(
      challenge: challenge,
      username: expectedUsername,
      password: password,
      method: method,
      uri: uri,
      cnonceOverride: cnonce,
      ncOverride: nc,
    );
    final gotResp = _extractParam(header, 'response');
    final expectedResp = _extractParam(expectedHeader, 'response');
    return gotResp != null && gotResp == expectedResp;
  }

  String? _extractParam(String header, String name) {
    final quoted = RegExp('$name="([^"]*)"').firstMatch(header);
    if (quoted != null) {
      return quoted.group(1);
    }
    final bare = RegExp('$name=([^,\\s]+)').firstMatch(header);
    return bare?.group(1);
  }

  void _sendResponse(
    FakeSipSocket socket,
    SipRequest request,
    int statusCode,
    String reasonPhrase, {
    String? toTag,
    bool includeContact = false,
    String? contentType,
    String body = '',
    List<SipHeader> extraHeaders = const <SipHeader>[],
  }) {
    var toVal = request.header('To') ?? '';
    if (toTag != null && statusCode > 100) {
      final parsed = SipNameAddr.tryParse(toVal);
      if (parsed != null && (parsed.tag == null || parsed.tag!.isEmpty)) {
        toVal = parsed.withTag(toTag).format();
      }
    }
    final resp = SipResponse(
      statusCode: statusCode,
      reasonPhrase: reasonPhrase,
      headers: <SipHeader>[
        for (final via in request.allHeaders('Via')) SipHeader('Via', via),
        if (request.header('From') != null)
          SipHeader('From', request.header('From')!),
        SipHeader('To', toVal),
        if (request.header('Call-ID') != null)
          SipHeader('Call-ID', request.header('Call-ID')!),
        if (request.header('CSeq') != null)
          SipHeader('CSeq', request.header('CSeq')!),
        if (includeContact)
          SipHeader('Contact', '<sip:asterisk@$domain;transport=ws>'),
        ...extraHeaders,
        if (contentType != null) SipHeader('Content-Type', contentType),
      ],
      body: body,
    );
    socket.deliverFromServer(resp.serialize());
  }
}

class _ServerDialog {
  _ServerDialog({
    required this.callId,
    required this.serverTag,
    required this.remotePartyUri,
    required this.remoteFromHeader,
    required this.inviteViaBranch,
    required this.inviteCSeq,
    required this.clientUri,
    this.clientTag,
    this.clientContact,
    this.lastClientInvite,
  });

  final String callId;
  final String serverTag;
  final String remotePartyUri;
  final String remoteFromHeader;
  final String inviteViaBranch;
  final int inviteCSeq;
  final String clientUri;
  String? clientTag;
  String? clientContact;
  SipRequest? lastClientInvite;
}

/// Fake microphone track recording mute state and disposal.
class FakeLocalAudioTrack implements LocalAudioTrack {
  FakeLocalAudioTrack(this.id, this.captureConfig, {String? deviceId, this.devices}) : _deviceId = deviceId;

  @override
  final String id;

  final String? _deviceId;
  final CallDevices? devices;

  @override
  String? get deviceId => devices?.microphoneInUse ?? _deviceId;

  final AudioCaptureConfig captureConfig;

  @override
  bool enabled = true;

  bool disposed = false;

  @override
  Future<void> dispose() async {
    disposed = true;
  }
}

/// Fake [CallPeerConnection] recording every media and SDP operation.
class FakePeerConnection implements CallPeerConnection {
  FakePeerConnection({
    required this.iceServers,
    required this.iceGatheringTimeout,
    this.canSendRtpDtmf = true,
  });

  final List<IceServer> iceServers;
  final Duration? iceGatheringTimeout;
  bool canSendRtpDtmf;

  final StreamController<PeerIceState> _iceChanges =
      StreamController<PeerIceState>.broadcast();

  PeerIceState _iceState = PeerIceState.newState;
  String signalingState = 'stable';
  int _ufragCounter = 1;

  bool transceiverAdded = false;
  bool remoteAudioEnabled = false;
  bool closed = false;

  /// Closed while its microphone track was still on. A connection that never
  /// sent keeps the system recording then.
  bool closedWithSound = false;
  LocalAudioTrack? attachedTrack;
  final List<LocalAudioTrack?> attachedHistory = <LocalAudioTrack?>[];
  final List<String> remoteOffers = <String>[];
  final List<String> remoteAnswers = <String>[];
  final List<String> remoteAnswerTypes = <String>[];
  final List<({SdpDirection direction, bool iceRestart})> reInviteOffers =
      <({SdpDirection direction, bool iceRestart})>[];
  final List<SdpDirection?> answerDirections = <SdpDirection?>[];
  final List<String> rtpDtmfSent = <String>[];

  List<RtcStatEntry> nextStats = const <RtcStatEntry>[];
  Completer<void>? answerGate;
  Completer<void>? reInviteGate;

  @override
  PeerIceState get iceState => _iceState;

  @override
  Stream<PeerIceState> get iceStateChanges => _iceChanges.stream;

  void emitIceState(PeerIceState next) {
    _iceState = next;
    if (!_iceChanges.isClosed) {
      _iceChanges.add(next);
    }
  }

  /// No network: an offer has no address.
  bool offline = false;

  /// WebRTC makes no new offer.
  bool refusesOffers = false;

  /// The search for an address takes all its time.
  bool slowGathering = false;

  String _made(String sdp) => offline
      ? sdp.replaceAll(RegExp('a=candidate:.*\r\n'), '')
      : sdp;

  /// The sender refuses a new microphone track.
  bool refuseTrack = false;

  @override
  Future<void> addAudioTransceiver() async {
    transceiverAdded = true;
  }

  @override
  Future<void> attachLocalTrack(LocalAudioTrack? track) async {
    _throwIfClosed('attachLocalTrack');
    if (track != null && refuseTrack) {
      throw StateError('the sender does not take the track');
    }
    attachedTrack = track;
    attachedHistory.add(track);
  }

  @override
  Future<String> createOffer({
    bool iceRestart = false,
    Future<void>? until,
  }) async {
    if (signalingState != 'stable' && signalingState != 'have-local-offer') {
      throw StateError('createOffer called in wrong state: $signalingState');
    }
    signalingState = 'have-local-offer';
    _offered = SdpDirection.sendrecv;
    if (iceRestart) {
      _ufragCounter++;
    }
    if (iceRestart && refusesOffers) {
      throw StateError('WebRTC refused');
    }
    if (slowGathering) {
      await Future.any(<Future<void>>[
        Future<void>.delayed(iceGatheringTimeout!),
        ?until,
      ]);
    }
    return _made(prioritizeAudioCodecs(buildTestSdp(iceUfrag: _ufragCounter)));
  }

  @override
  Future<void> setRemoteOffer(String sdp) async {
    if (signalingState != 'stable') {
      throw StateError('setRemoteOffer called in wrong state: $signalingState');
    }
    signalingState = 'have-remote-offer';
    remoteOffers.add(sdp);
  }

  /// An answer can't be used, as one to an offer without addresses.
  bool refusesAnswers = false;

  @override
  Future<void> setRemoteAnswer(String sdp, {bool provisional = false}) async {
    if (refusesAnswers) {
      throw StateError('the answer has no address');
    }
    if (signalingState != 'have-local-offer' &&
        signalingState != 'have-remote-pranswer') {
      throw StateError(
        'setRemoteAnswer(provisional: $provisional) called in wrong state: $signalingState',
      );
    }
    signalingState = provisional ? 'have-remote-pranswer' : 'stable';
    _agreed = _offered;
    remoteAnswers.add(sdp);
    remoteAnswerTypes.add(provisional ? 'pranswer' : 'answer');
  }

  @override
  Future<String> createAnswer({SdpDirection? direction}) async {
    if (answerGate != null) {
      await answerGate!.future;
    }
    _throwIfClosed('createAnswer');
    if (signalingState != 'have-remote-offer') {
      throw StateError('createAnswer called in wrong state: $signalingState');
    }
    signalingState = 'stable';
    _agreed = direction ?? SdpDirection.sendrecv;
    answerDirections.add(direction);
    return prioritizeAudioCodecs(
      buildTestSdp(
        direction: direction ?? SdpDirection.sendrecv,
        iceUfrag: _ufragCounter,
      ),
    );
  }

  @override
  Future<String> createReInviteOffer({
    required SdpDirection direction,
    bool iceRestart = false,
  }) async {
    if (signalingState != 'stable' && signalingState != 'have-local-offer') {
      throw StateError(
        'createReInviteOffer called in wrong state: $signalingState',
      );
    }
    signalingState = 'have-local-offer';
    if (iceRestart) {
      _ufragCounter++;
    }
    _offered = direction;
    reInviteOffers.add((direction: direction, iceRestart: iceRestart));
    if (reInviteGate != null) {
      await reInviteGate!.future;
    }
    return _made(
      prioritizeAudioCodecs(
        buildTestSdp(direction: direction, iceUfrag: _ufragCounter),
      ),
    );
  }

  SdpDirection _offered = SdpDirection.sendrecv;
  SdpDirection _agreed = SdpDirection.sendrecv;

  /// Whether sound of the far side comes in, as in WebRTC: an offer on its
  /// way decides already, taken or not.
  bool get receives => switch (
          signalingState == 'have-local-offer' ? _offered : _agreed) {
        SdpDirection.sendrecv || SdpDirection.recvonly => true,
        _ => false,
      };

  /// Offers taken back before the far side answered them.
  int withdrawn = 0;

  @override
  Future<void> withdrawOffer() async {
    if (signalingState == 'have-local-offer') {
      withdrawn++;
      signalingState = 'stable';
    }
  }

  @override
  Future<void> setRemoteAudioEnabled({required bool enabled}) async {
    remoteAudioEnabled = enabled;
  }

  @override
  Future<bool> sendDtmf(
    String tones, {
    int durationMs = 100,
    int interToneGapMs = 70,
  }) async {
    if (!canSendRtpDtmf) {
      return false;
    }
    rtpDtmfSent.add(tones);
    return true;
  }

  @override
  Future<List<RtcStatEntry>> getStats() async => nextStats;

  // A closed flutter_webrtc peer connection throws on every use.
  void _throwIfClosed(String what) {
    if (closed) {
      throw StateError(
          'Unable to RTCPeerConnection::$what: peerConnection is null');
    }
  }

  @override
  Future<void> close() async {
    closedWithSound = !closed && (attachedTrack?.enabled ?? false);
    closed = true;
    _iceState = PeerIceState.closed;
    if (!_iceChanges.isClosed) {
      await _iceChanges.close();
    }
  }
}

/// Fake [MediaEngine] creating [FakePeerConnection] and [FakeLocalAudioTrack].
class FakeMediaEngine implements MediaEngine {
  bool failMicrophone = false;

  /// When set, no peer connection can be made, and it takes that long.
  Duration? failPeerConnectionAfter;

  /// When set, opening the microphone waits for it (a system prompt).
  Completer<void>? microphoneGate;
  bool canSendRtpDtmf = true;
  Completer<void>? nextPeerAnswerGate;

  /// When set, every answer made from now on waits for it.
  Completer<void>? answerGate;

  /// The next peer connections find no network.
  bool offline = false;

  /// Their search for an address takes all its time.
  bool slowGathering = false;

  final List<FakeLocalAudioTrack> openedTracks = <FakeLocalAudioTrack>[];
  final List<FakePeerConnection> createdPeers = <FakePeerConnection>[];
  int _trackCounter = 1;

  /// Set to watch the microphones, as on a computer.
  FakeMicrophoneWatch? watch;

  /// Set instead of [watch] for the app's own choice of devices.
  CallDevices? devices;

  @override
  MicrophoneWatch? get microphoneWatch => devices ?? watch;

  @override
  Future<LocalAudioTrack> openMicrophone(AudioCaptureConfig config) async {
    final gate = microphoneGate;
    if (gate != null) {
      await gate.future;
    }
    if (failMicrophone) {
      throw const CallEngineException(
        CallEngineErrorCode.microphoneDenied,
        'Simulated microphone denial',
      );
    }
    if (devices case final devices?) {
      devices.microphoneInUse = await devices.wantedMicrophone();
      final track = FakeLocalAudioTrack('mic-${_trackCounter++}', config, devices: devices);
      openedTracks.add(track);
      return track;
    }
    final inputs = watch?.inputs;
    final track = FakeLocalAudioTrack(
      'mic-${_trackCounter++}',
      config,
      deviceId: inputs == null || inputs.isEmpty ? null : inputs.first,
    );
    openedTracks.add(track);
    return track;
  }

  @override
  Future<CallPeerConnection> createPeerConnection({
    required List<IceServer> iceServers,
    Duration? iceGatheringTimeout,
  }) async {
    final failAfter = failPeerConnectionAfter;
    if (failAfter != null) {
      await Future<void>.delayed(failAfter);
      throw StateError('no peer connection');
    }
    final pc = FakePeerConnection(
      iceServers: List<IceServer>.from(iceServers),
      iceGatheringTimeout: iceGatheringTimeout,
      canSendRtpDtmf: canSendRtpDtmf,
    )
      ..answerGate = nextPeerAnswerGate ?? answerGate
      ..slowGathering = slowGathering
      ..offline = offline;
    nextPeerAnswerGate = null;
    createdPeers.add(pc);
    return pc;
  }
}

/// The devices a computer lists and takes.
class FakeSystemDevices implements SystemDevices {
  FakeSystemDevices(this.microphones, [this.speakers = const <CallDevice>[]])
      : microphone = microphones.first.id,
        speaker = speakers.firstOrNull?.id;

  List<CallDevice> microphones;
  List<CallDevice> speakers;

  /// The system's default.
  String? microphone;
  String? speaker;

  /// Ones that cannot be taken.
  Set<String> refused = <String>{};

  /// When set, the system does not answer.
  bool hangs = false;

  /// What the calls were moved to, in order.
  final List<String> used = <String>[];
  final StreamController<void> _changes = StreamController<void>.broadcast();

  void changed() => _changes.add(null);

  @override
  Future<CallDeviceList> list() => hangs
      ? Completer<CallDeviceList>().future
      : Future<CallDeviceList>.value(CallDeviceList(microphones: microphones, speakers: speakers));

  @override
  Future<({String? microphone, String? speaker})> defaults() async => (microphone: microphone, speaker: speaker);

  /// The microphone behind the default the system follows by itself.
  String? followed;

  @override
  Future<String?> followedMicrophone() async => followed;

  /// When set, a change of microphone waits for it.
  Completer<void>? gate;

  @override
  Stream<void> get changes => _changes.stream;

  @override
  Future<void> useMicrophone(String id) => _use(id);

  @override
  Future<void> useSpeaker(String id) => _use(id);

  Future<void> _use(String id) async {
    if (refused.contains(id)) {
      throw StateError('Not found device id: $id');
    }
    await gate?.future;
    used.add(id);
  }
}

/// Controllable [MicrophoneWatch]: the microphones a computer lists.
class FakeMicrophoneWatch implements MicrophoneWatch {
  FakeMicrophoneWatch([List<String> inputs = const <String>['headset']])
      : inputs = List<String>.of(inputs);

  List<String> inputs;
  final StreamController<void> _changes = StreamController<void>.broadcast();

  @override
  Stream<void> get changes => _changes.stream;

  @override
  Future<List<String>> microphones() async => List<String>.of(inputs);

  /// The names the system gives the microphones, by device ID.
  Map<String, String> names = <String, String>{};

  @override
  Future<String?> nameOf(String deviceId) async => names[deviceId];

  @override
  Future<String?> wantedMicrophone() async => inputs.firstOrNull;

  @override
  Future<void> use(String deviceId) async {}

  @override
  void failed(String deviceId) {}

  @override
  void retry() {}

  /// Whether the engine listens to the device changes now.
  bool get listened => _changes.hasListener;

  /// The system lists [next] now and says so.
  void set(List<String> next) {
    inputs = List<String>.of(next);
    _changes.add(null);
  }
}

/// Controllable [ConnectivityMonitor] for network switch & offline tests.
class FakeConnectivityMonitor implements ConnectivityMonitor {
  FakeConnectivityMonitor([
    this._current = const NetworkStatus(
      connected: true,
      type: NetworkType.wifi,
    ),
  ]);

  NetworkStatus _current;
  final StreamController<NetworkStatus> _changes =
      StreamController<NetworkStatus>.broadcast();

  @override
  NetworkStatus get current => _current;

  @override
  Stream<NetworkStatus> get changes => _changes.stream;

  void setStatus(NetworkStatus next) {
    _current = next;
    _changes.add(next);
  }

  Future<void> dispose() => _changes.close();
}

/// Controllable [AudioRouteController] recording activation & route changes.
class FakeAudioRouteController implements AudioRouteController {
  AudioRoute _route = AudioRoute.earpiece;
  final StreamController<AudioRoute> _changes =
      StreamController<AudioRoute>.broadcast();

  int activatedCount = 0;
  int deactivatedCount = 0;
  final List<AudioRoute> requestedRoutes = <AudioRoute>[];

  @override
  AudioRoute get currentRoute => _route;

  @override
  Stream<AudioRoute> get routeChanges => _changes.stream;

  @override
  Future<List<AudioRoute>> availableRoutes() async =>
      const <AudioRoute>[
        AudioRoute.earpiece,
        AudioRoute.speaker,
        AudioRoute.bluetooth,
        AudioRoute.wired,
      ];

  @override
  Future<void> onCallAudioActivated() async {
    activatedCount++;
  }

  @override
  Future<void> onCallAudioDeactivated() async {
    deactivatedCount++;
  }

  @override
  Future<void> setRoute(AudioRoute route) async {
    requestedRoutes.add(route);
    _route = route;
  }

  void simulateExternalRouteChange(AudioRoute route) {
    _route = route;
    _changes.add(route);
  }

  Future<void> dispose() => _changes.close();
}

/// Recording [NoiseSuppressionController].
class FakeNoiseSuppressionController implements NoiseSuppressionController {
  FakeNoiseSuppressionController({bool initialEnabled = true})
      : _enabled = initialEnabled;

  bool _enabled;
  final List<bool> setEnabledCalls = <bool>[];
  int applyCount = 0;

  @override
  bool get isEnabled => _enabled;

  @override
  Future<void> setEnabled({required bool enabled}) async {
    _enabled = enabled;
    setEnabledCalls.add(enabled);
  }

  @override
  Future<LocalAudioTrack> applyToTrack(
    LocalAudioTrack track, {
    required bool enabled,
  }) async {
    applyCount++;
    return track;
  }
}

/// Scriptable [CredentialProvider].
class FakeCredentialProvider implements CredentialProvider {
  FakeCredentialProvider({
    required this.clock,
    this.deviceId = 'dev-web-1',
    this.username = 'dev-web-1',
    this.password = 'secret-1',
    this.domain = 'pbx.example.com',
    this.extension = '200',
    this.displayName = 'Clara Fernhill',
    this.ttl = const Duration(hours: 12),
  });

  final DateTime Function() clock;
  String deviceId;
  String username;
  String password;
  String domain;
  String extension;
  String displayName;
  Duration ttl;

  CallEngineException? nextError;
  int fetchCount = 0;

  @override
  Future<SipCredentials> fetchCredentials() async {
    fetchCount++;
    if (nextError != null) {
      final err = nextError!;
      nextError = null;
      throw err;
    }
    return SipCredentials(
      deviceId: deviceId,
      username: username,
      password: password,
      domain: domain,
      extension: extension,
      displayName: displayName,
      expiresAt: clock().add(ttl),
      socketHeaders: const <String, String>{'Cookie': 'neopbx_session=test'},
    );
  }
}

/// Recording [CallMergeDelegate].
class FakeCallMergeDelegate implements CallMergeDelegate {
  final List<({CallSnapshot first, CallSnapshot second, String deviceId})>
      calls = <({CallSnapshot first, CallSnapshot second, String deviceId})>[];

  @override
  Future<void> mergeCalls({
    required CallSnapshot first,
    required CallSnapshot second,
    required String deviceId,
  }) async {
    calls.add((first: first, second: second, deviceId: deviceId));
  }
}
