import 'dart:async';
import 'dart:typed_data';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/api/http_api_caller.dart';
import '../../core/events/live_events.dart';
import '../../core/phone_systems/connection.dart';
import '../dialpad/number_format.dart';
import 'voicemail_models.dart';
import 'wav_encoder.dart';

/// Everything the voicemail feature reads from and writes to NeoPBX.
abstract interface class VoicemailRepository {
  Future<VoicemailAccess> loadAccess();
  Future<List<VoicemailBox>> listMyBoxes();
  Future<VoicemailMessageList> listMessages(
    String boxId, {
    VoicemailFilter filter = VoicemailFilter.all,
    int limit = 50,
    int offset = 0,
  });
  Future<VoicemailEntry> markHeard(String messageId, {required bool heard});
  Future<void> deleteMessage(String messageId);
  Future<void> forwardMessage(String messageId, String targetBoxId);
  Future<List<VoicemailForwardTarget>> listForwardTargets(String excludeBoxId, List<VoicemailBox> myBoxes);

  /// Downloads private message WAV bytes with the app session into memory.
  /// Never writes the recording to disk.
  Future<Uint8List> downloadMessageAudio(String messageId);

  Future<VoicemailTranscript?> getTranscript(String messageId);
  Future<VoicemailTranscript> requestTranscript(String messageId);

  /// Finds or creates a direct chat conversation with the colleague who left
  /// [message], returning its conversation id or null when not reachable.
  Future<String?> openColleagueChat(VoicemailEntry message);

  Future<List<VoicemailGreetingItem>> listGreetings(String boxId);
  Future<Uint8List> downloadGreetingAudio(String boxId, VoicemailGreetingKind kind);
  Future<VoicemailGreetingItem> uploadGreeting(String boxId, VoicemailGreetingKind kind, Uint8List wavBytes);
  Future<void> deleteGreeting(String boxId, VoicemailGreetingKind kind);

  /// Saves [patch] on the box's settings as they were at [version] (their
  /// `updated_at` when loaded). When someone saved them since, the server
  /// refuses it with 412 `changed_meanwhile`.
  Future<VoicemailBox> updateBox(String boxId, VoicemailBoxPatch patch, {String? version});
  Future<VoicemailBox> setPin(String boxId, String pin);
  Future<VoicemailBox> unlockBox(String boxId);

  /// Emits when live events from the server signal that voicemail counts or
  /// messages may have changed.
  Stream<void> liveChanges();

  Future<void> dispose();
}

/// Real repository backed by [ServerConnection] (the active phone system).
class ServerVoicemailRepository implements VoicemailRepository {
  ServerVoicemailRepository(this._connection, {this.onSignedOut});

  final ServerConnection _connection;
  final void Function()? onSignedOut;
  LiveEventLease? _liveLease;
  StreamSubscription<LiveMessage>? _liveSub;
  StreamSubscription<LiveConnection>? _liveStateSub;
  final _liveChanges = StreamController<void>.broadcast();
  bool _disposed = false;

  api.NeoPbxApi get _api => _connection.api;

  @override
  Future<VoicemailAccess> loadAccess() async {
    try {
      final boot = await _api.getBootstrap();
      return VoicemailAccess(
        canViewAllBoxes: boot.isOwner || boot.permissions.contains('voicemail.view'),
        canEditBoxes: boot.isOwner || boot.permissions.contains('voicemail.edit'),
      );
    } on ApiException catch (e) {
      if (e.status == 403 || e.status == 404) return const VoicemailAccess();
      rethrow;
    }
  }

  @override
  Future<List<VoicemailBox>> listMyBoxes() async {
    final page = await _api.listMyVoicemailBoxes(limit: 200, offset: 0);
    final boxes = [for (final item in page.items) VoicemailBox.fromMyBox(item)];
    // Own mailbox first, then shared boxes by number.
    boxes.sort((a, b) {
      if (a.own != b.own) return a.own ? -1 : 1;
      return a.number.compareTo(b.number);
    });
    return boxes;
  }

  @override
  Future<VoicemailMessageList> listMessages(
    String boxId, {
    VoicemailFilter filter = VoicemailFilter.all,
    int limit = 50,
    int offset = 0,
  }) async {
    final page = await _api.listVoicemailMessages(
      id: boxId,
      heard: filter == VoicemailFilter.all ? null : filter.queryValue,
      limit: limit,
      offset: offset,
    );
    return VoicemailMessageList(
      items: [for (final item in page.items) VoicemailEntry.fromApi(item)],
      total: page.total,
      limit: page.limit,
      offset: page.offset,
    );
  }

  @override
  Future<VoicemailEntry> markHeard(String messageId, {required bool heard}) async {
    final updated = await _api.updateVoicemailMessage(
      id: messageId,
      body: api.UpdateVoicemailMessageBody(heard: heard),
    );
    return VoicemailEntry.fromApi(updated);
  }

  @override
  Future<void> deleteMessage(String messageId) => _api.deleteVoicemailMessage(id: messageId);

  @override
  Future<void> forwardMessage(String messageId, String targetBoxId) async {
    await _api.forwardVoicemailMessage(
      id: messageId,
      body: api.ForwardVoicemailMessageBody(boxId: targetBoxId),
    );
  }

  /// The mailboxes a message of [excludeBoxId] may go to: the server's
  /// forwarding directory for that mailbox (GET /api/voicemail/forward-targets
  /// with source_box_id), the same list the console offers. It needs no
  /// extension and no voicemail.view, so a person who kept their mailbox
  /// after giving up their extension can forward too (#1625). [myBoxes]
  /// come first when the directory lists them, as before.
  @override
  Future<List<VoicemailForwardTarget>> listForwardTargets(String excludeBoxId, List<VoicemailBox> myBoxes) async {
    final directory = <api.VoicemailForwardTarget>[];
    while (true) {
      final page = await _api.listVoicemailForwardTargets(
        sourceBoxId: excludeBoxId,
        limit: 500,
        offset: directory.length,
      );
      directory.addAll(page.items);
      if (page.items.isEmpty || directory.length >= page.total) break;
    }
    final listed = {for (final t in directory) t.id: t};
    final seen = <String>{excludeBoxId};
    final targets = <VoicemailForwardTarget>[];
    void add(api.VoicemailForwardTarget t) {
      if (!seen.add(t.id)) return;
      targets.add(VoicemailForwardTarget(id: t.id, number: t.number, name: t.name, kind: t.kind));
    }

    for (final box in myBoxes) {
      final t = listed[box.id];
      if (t != null) add(t);
    }
    directory.forEach(add);
    return targets;
  }

  @override
  Future<Uint8List> downloadMessageAudio(String messageId) async {
    final response = await _api.getVoicemailMessageAudio(id: messageId);
    return _requireAudioBytes(response);
  }

  @override
  Future<VoicemailTranscript?> getTranscript(String messageId) async {
    try {
      final result = await _api.getVoicemailTranscript(id: messageId);
      return VoicemailTranscript.fromApi(result);
    } on ApiException catch (e) {
      if (e.status == 404) return null;
      rethrow;
    }
  }

  @override
  Future<VoicemailTranscript> requestTranscript(String messageId) async {
    final result = await _api.transcribeVoicemail(id: messageId, body: const {});
    return VoicemailTranscript.fromApi(result);
  }

  @override
  Future<String?> openColleagueChat(VoicemailEntry message) async {
    if (!message.isColleague) return null;
    final query = message.callerNumber.trim().isNotEmpty ? message.callerNumber.trim() : message.callerName.trim();
    if (query.isEmpty) return null;
    final page = await _api.listChatPeople(search: query, limit: 25, offset: 0);
    api.ChatPersonResult? match;
    if (message.callerNumber.trim().isNotEmpty) {
      final targetDigits = dialDigits(message.callerNumber);
      for (final person in page.items) {
        if (person.extension.isNotEmpty && dialDigits(person.extension) == targetDigits) {
          match = person;
          break;
        }
      }
    }
    match ??= page.items.where((p) => p.name.toLowerCase() == message.callerName.trim().toLowerCase()).firstOrNull;
    if (match == null) return null;
    final conv = await _api.createChatConversation(
      body: api.CreateChatConversationBody(kind: 'direct', accountId: match.id),
    );
    return conv.id;
  }

  @override
  Future<List<VoicemailGreetingItem>> listGreetings(String boxId) async {
    final page = await _api.listVoicemailGreetings(id: boxId);
    return [for (final item in page.items) VoicemailGreetingItem.fromApi(item)];
  }

  @override
  Future<Uint8List> downloadGreetingAudio(String boxId, VoicemailGreetingKind kind) async {
    final response = await _api.getVoicemailGreetingAudio(id: boxId, kind: kind.wire);
    return _requireAudioBytes(response);
  }

  @override
  Future<VoicemailGreetingItem> uploadGreeting(String boxId, VoicemailGreetingKind kind, Uint8List wavBytes) async {
    final body = buildMultipartFileBody(
      fieldName: 'file',
      filename: 'greeting.wav',
      contentType: 'audio/wav',
      bytes: wavBytes,
    );
    final uploaded = await _api.uploadVoicemailGreeting(id: boxId, kind: kind.wire, recorded: true, body: body);
    return VoicemailGreetingItem.fromApi(uploaded);
  }

  @override
  Future<void> deleteGreeting(String boxId, VoicemailGreetingKind kind) =>
      _api.deleteVoicemailGreeting(id: boxId, kind: kind.wire);

  @override
  Future<VoicemailBox> updateBox(String boxId, VoicemailBoxPatch patch, {String? version}) async {
    final updated = await _api.updateVoicemailBox(
      id: boxId,
      ifMatch: version == null || version.isEmpty ? null : '"$version"',
      body: patch.toApiBody(),
    );
    return VoicemailBox(
      id: updated.id,
      kind: updated.kind,
      departmentId: updated.departmentId,
      extensionId: updated.extensionId,
      number: updated.number,
      name: updated.name,
      own: false,
      enabled: updated.enabled,
      takeUnanswered: updated.takeUnanswered,
      pinSet: updated.pinSet,
      lockedUntil: updated.lockedUntil == null ? null : DateTime.tryParse(updated.lockedUntil!),
      skipPinOwnDevice: updated.skipPinOwnDevice,
      playCallerId: updated.playCallerId,
      playReceivedAt: updated.playReceivedAt,
      language: updated.language,
      temporaryGreeting: updated.temporaryGreeting,
      temporaryUntil: updated.temporaryUntil == null ? null : DateTime.tryParse(updated.temporaryUntil!),
      delivery: VoicemailDelivery.parse(updated.delivery),
      mailAddress: updated.mailAddress,
      newMessages: updated.newMessages,
      totalMessages: updated.totalMessages,
      sizeBytes: updated.sizeBytes,
      greetings: [for (final g in updated.greetings) ?VoicemailGreetingKind.tryParse(g)],
      updatedAt: updated.updatedAt,
    );
  }

  @override
  Future<VoicemailBox> setPin(String boxId, String pin) async {
    final updated = await _api.setVoicemailPIN(
      id: boxId,
      body: api.SetVoicemailPINBody(pin: pin),
    );
    return VoicemailBox(
      id: updated.id,
      kind: updated.kind,
      departmentId: updated.departmentId,
      extensionId: updated.extensionId,
      number: updated.number,
      name: updated.name,
      own: false,
      enabled: updated.enabled,
      takeUnanswered: updated.takeUnanswered,
      pinSet: updated.pinSet,
      lockedUntil: updated.lockedUntil == null ? null : DateTime.tryParse(updated.lockedUntil!),
      skipPinOwnDevice: updated.skipPinOwnDevice,
      playCallerId: updated.playCallerId,
      playReceivedAt: updated.playReceivedAt,
      language: updated.language,
      temporaryGreeting: updated.temporaryGreeting,
      temporaryUntil: updated.temporaryUntil == null ? null : DateTime.tryParse(updated.temporaryUntil!),
      delivery: VoicemailDelivery.parse(updated.delivery),
      mailAddress: updated.mailAddress,
      newMessages: updated.newMessages,
      totalMessages: updated.totalMessages,
      sizeBytes: updated.sizeBytes,
      greetings: [for (final g in updated.greetings) ?VoicemailGreetingKind.tryParse(g)],
      updatedAt: updated.updatedAt,
    );
  }

  @override
  Future<VoicemailBox> unlockBox(String boxId) async {
    final updated = await _api.unlockVoicemailBox(id: boxId);
    return VoicemailBox(
      id: updated.id,
      kind: updated.kind,
      departmentId: updated.departmentId,
      extensionId: updated.extensionId,
      number: updated.number,
      name: updated.name,
      own: false,
      enabled: updated.enabled,
      takeUnanswered: updated.takeUnanswered,
      pinSet: updated.pinSet,
      lockedUntil: updated.lockedUntil == null ? null : DateTime.tryParse(updated.lockedUntil!),
      skipPinOwnDevice: updated.skipPinOwnDevice,
      playCallerId: updated.playCallerId,
      playReceivedAt: updated.playReceivedAt,
      language: updated.language,
      temporaryGreeting: updated.temporaryGreeting,
      temporaryUntil: updated.temporaryUntil == null ? null : DateTime.tryParse(updated.temporaryUntil!),
      delivery: VoicemailDelivery.parse(updated.delivery),
      mailAddress: updated.mailAddress,
      newMessages: updated.newMessages,
      totalMessages: updated.totalMessages,
      sizeBytes: updated.sizeBytes,
      greetings: [for (final g in updated.greetings) ?VoicemailGreetingKind.tryParse(g)],
      updatedAt: updated.updatedAt,
    );
  }

  @override
  Stream<void> liveChanges() {
    if (_liveLease == null && !_disposed) {
      final socket = _connection.liveEvents();
      _liveSub = socket.messages.listen((msg) {
        if (isVoicemailLiveEvent(msg) && !_liveChanges.isClosed) {
          _liveChanges.add(null);
        }
      });
      _liveStateSub = socket.states.listen(_onLiveState);
      _liveLease = _connection.acquireLiveEvents();
      _onLiveState(socket.state);
    }
    return _liveChanges.stream;
  }

  void _onLiveState(LiveConnection state) {
    if (_disposed || state.status != LiveStatus.signedOut) return;
    onSignedOut?.call();
  }

  Uint8List _requireAudioBytes(ApiResponse response) {
    if (response.ok) return response.body;
    final error = readEnvelope(response);
    if (error != null) throw error;
    throw ApiException(ApiFailure.refused, status: response.status);
  }

  @override
  Future<void> dispose() async {
    _disposed = true;
    final subCancel = _liveSub?.cancel();
    _liveSub = null;
    final stateCancel = _liveStateSub?.cancel();
    _liveStateSub = null;
    final leaseRelease = _liveLease?.release();
    _liveLease = null;
    await subCancel;
    await stateCancel;
    await leaseRelease;
    await _liveChanges.close();
  }
}

/// True when a `/ws/console-events` frame signals that voicemail data may have
/// changed: a future `voicemail.*` event, a call that ended with outcome
/// `voicemail`, or a `resync` frame.
bool isVoicemailLiveEvent(LiveMessage message) {
  if (message.type == LiveMessage.resync) return true;
  if (message.type.startsWith('voicemail.')) return true;
  if (message.type == 'call.ended') {
    final call = message.member('call');
    return call?['outcome'] == 'voicemail';
  }
  return false;
}

/// Sample Fernhill IT repository for tests, the gallery, and offline states.
class FakeVoicemailRepository implements VoicemailRepository {
  FakeVoicemailRepository({
    List<VoicemailBox>? boxes,
    Map<String, List<VoicemailEntry>>? messagesByBox,
    Map<String, List<VoicemailGreetingItem>>? greetingsByBox,
    List<VoicemailForwardTarget>? extraForwardTargets,
    this.access = const VoicemailAccess(canViewAllBoxes: true, canEditBoxes: false),
    this.loadBoxesError,
    this.loadMessagesError,
    this.writeError,
    this.pinError,
    this.uploadError,
    this.deleteError,
  }) : _boxes = List<VoicemailBox>.from(boxes ?? const []),
       _messages = {
         for (final e in (messagesByBox ?? const <String, List<VoicemailEntry>>{}).entries)
           e.key: List<VoicemailEntry>.from(e.value),
       },
       _greetings = {
         for (final e in (greetingsByBox ?? const <String, List<VoicemailGreetingItem>>{}).entries)
           e.key: List<VoicemailGreetingItem>.from(e.value),
       },
       _extraForwardTargets = List<VoicemailForwardTarget>.from(extraForwardTargets ?? const []);

  /// An empty repository with no mailboxes; matches the foundation empty state.
  factory FakeVoicemailRepository.empty() => FakeVoicemailRepository();

  /// Populated Fernhill IT sample data (own box + shared Support mailbox).
  factory FakeVoicemailRepository.fernhill({
    DateTime? now,
    bool singleBox = false,
    VoicemailAccess access = const VoicemailAccess(canViewAllBoxes: true, canEditBoxes: false),
  }) {
    final reference = (now ?? DateTime(2026, 12, 7, 10, 0)).toLocal();
    final today = DateTime(reference.year, reference.month, reference.day);
    final yesterday = today.subtract(const Duration(days: 1));
    final ownBox = VoicemailBox(
      id: 'box-200',
      kind: 'extension',
      departmentId: '1',
      extensionId: '1',
      number: '200',
      name: 'Clara Fernhill',
      own: true,
      enabled: true,
      takeUnanswered: true,
      pinSet: true,
      skipPinOwnDevice: true,
      playCallerId: true,
      playReceivedAt: true,
      language: '',
      temporaryGreeting: false,
      delivery: VoicemailDelivery.notify,
      mailAddress: '',
      newMessages: 2,
      totalMessages: 3,
      sizeBytes: 1180000,
      greetings: const [VoicemailGreetingKind.unavailable, VoicemailGreetingKind.name],
      updatedAt: '2026-12-07T08:00:00.000Z',
    );
    final supportBox = VoicemailBox(
      id: 'box-700',
      kind: 'shared',
      departmentId: '2',
      number: '700',
      name: 'Support mailbox',
      own: false,
      enabled: true,
      takeUnanswered: true,
      pinSet: true,
      skipPinOwnDevice: false,
      playCallerId: true,
      playReceivedAt: true,
      language: 'en',
      temporaryGreeting: false,
      delivery: VoicemailDelivery.attach,
      mailAddress: 'support@fernhill.example',
      newMessages: 1,
      totalMessages: 1,
      sizeBytes: 340000,
      greetings: const [VoicemailGreetingKind.unavailable],
      updatedAt: '2026-12-07T08:00:00.000Z',
    );
    final ownMessages = <VoicemailEntry>[
      VoicemailEntry(
        id: 'v1',
        boxId: 'box-200',
        callId: 'c1',
        callerNumber: '03023125234',
        callerName: 'Praxis Dr. Albrecht',
        receivedAt: DateTime(today.year, today.month, today.day, 9, 19),
        duration: const Duration(seconds: 24),
        sizeBytes: 384044,
        heard: false,
        transcript: 'Hello Clara, this is Praxis Dr. Albrecht. Could you call us back about the phone at reception? We will be here until four. Thank you.',
        transcriptStatus: 'done',
      ),
      VoicemailEntry(
        id: 'v2',
        boxId: 'box-200',
        callId: 'c2',
        callerNumber: '201',
        callerName: 'Jonas Weber',
        callerExtensionId: '2',
        receivedAt: DateTime(yesterday.year, yesterday.month, yesterday.day, 16, 27),
        duration: const Duration(seconds: 18),
        sizeBytes: 288044,
        heard: false,
        transcript: 'Hi Clara, Jonas here. Can we go over the forwarding rules for the Support line before nine?',
        transcriptStatus: 'done',
      ),
      VoicemailEntry(
        id: 'v3',
        boxId: 'box-200',
        callId: 'c3',
        callerNumber: '+493023125417',
        callerName: 'Nordlicht Bäckerei',
        receivedAt: DateTime(yesterday.year, yesterday.month, yesterday.day, 13, 32),
        duration: const Duration(seconds: 31),
        sizeBytes: 496044,
        heard: true,
        heardAt: DateTime(yesterday.year, yesterday.month, yesterday.day, 14, 0),
        transcript:
            'Hello, this is Greta Hansen at Nordlicht Bäckerei. The desk phone is working again. Thanks for your help.',
        transcriptStatus: 'done',
      ),
    ];
    final supportMessages = <VoicemailEntry>[
      VoicemailEntry(
        id: 'v4',
        boxId: 'box-700',
        callId: 'c4',
        callerNumber: '+493023125682',
        callerName: '',
        receivedAt: DateTime(today.year, today.month, today.day, 8, 45),
        duration: const Duration(seconds: 21),
        sizeBytes: 336044,
        heard: false,
        transcript: 'Hello Support, Henrik Voss from Kanzlei Voss & Partner. Please call us back.',
        transcriptStatus: 'done',
      ),
    ];
    final ownGreetings = <VoicemailGreetingItem>[
      VoicemailGreetingItem(
        boxId: 'box-200',
        kind: VoicemailGreetingKind.unavailable,
        source: 'upload',
        duration: const Duration(seconds: 11),
        createdAt: yesterday,
      ),
      VoicemailGreetingItem(
        boxId: 'box-200',
        kind: VoicemailGreetingKind.name,
        source: 'phone',
        duration: const Duration(seconds: 3),
        createdAt: yesterday,
      ),
    ];
    final supportGreetings = <VoicemailGreetingItem>[
      VoicemailGreetingItem(
        boxId: 'box-700',
        kind: VoicemailGreetingKind.unavailable,
        source: 'upload',
        duration: const Duration(seconds: 14),
        createdAt: yesterday,
      ),
    ];
    return FakeVoicemailRepository(
      boxes: singleBox ? [ownBox] : [ownBox, supportBox],
      messagesByBox: {'box-200': ownMessages, if (!singleBox) 'box-700': supportMessages},
      greetingsByBox: {'box-200': ownGreetings, if (!singleBox) 'box-700': supportGreetings},
      extraForwardTargets: const [
        VoicemailForwardTarget(id: 'box-201', number: '201', name: 'Jonas Weber', kind: 'extension'),
        VoicemailForwardTarget(id: 'box-202', number: '202', name: 'Lea Brandt', kind: 'extension'),
      ],
      access: access,
    );
  }

  final List<VoicemailBox> _boxes;
  final Map<String, List<VoicemailEntry>> _messages;
  final Map<String, List<VoicemailGreetingItem>> _greetings;
  final List<VoicemailForwardTarget> _extraForwardTargets;
  final VoicemailAccess access;
  Object? loadBoxesError;
  Object? loadMessagesError;
  Object? writeError;
  Object? pinError;
  Object? uploadError;
  Object? deleteError;

  final List<String> deletedMessageIds = [];
  final List<(String, String)> forwardedMessages = [];
  final List<(String, VoicemailGreetingKind, int)> uploadedGreetings = [];
  final List<(String, String)> savedPins = [];
  final List<String> openedChats = [];

  final _liveChanges = StreamController<void>.broadcast();

  /// Adds a newly arrived message and pushes a live change notification.
  void receiveMessage(VoicemailEntry entry) {
    final list = _messages.putIfAbsent(entry.boxId, () => []);
    list.insert(0, entry);
    _recount(entry.boxId);
    if (!_liveChanges.isClosed) _liveChanges.add(null);
  }

  /// Triggers a live refresh event without modifying data directly.
  void emitLiveChange() {
    if (!_liveChanges.isClosed) _liveChanges.add(null);
  }

  void _recount(String boxId) {
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx < 0) return;
    final list = _messages[boxId] ?? const [];
    final newCount = list.where((m) => !m.heard).length;
    _boxes[idx] = _boxes[idx].copyWith(newMessages: newCount, totalMessages: list.length);
  }

  @override
  Future<VoicemailAccess> loadAccess() async => access;

  @override
  Future<List<VoicemailBox>> listMyBoxes() async {
    if (loadBoxesError != null) throw loadBoxesError!;
    return List.unmodifiable(_boxes);
  }

  @override
  Future<VoicemailMessageList> listMessages(
    String boxId, {
    VoicemailFilter filter = VoicemailFilter.all,
    int limit = 50,
    int offset = 0,
  }) async {
    if (loadMessagesError != null) throw loadMessagesError!;
    final all = _messages[boxId] ?? const <VoicemailEntry>[];
    final filtered = switch (filter) {
      VoicemailFilter.all => all,
      VoicemailFilter.newOnly => all.where((m) => !m.heard).toList(),
      VoicemailFilter.heard => all.where((m) => m.heard).toList(),
    };
    final end = (offset + limit).clamp(0, filtered.length);
    final start = offset.clamp(0, filtered.length);
    return VoicemailMessageList(
      items: List.unmodifiable(filtered.sublist(start, end)),
      total: filtered.length,
      limit: limit,
      offset: offset,
    );
  }

  /// Holds [markHeard] until it completes (tests).
  Completer<void>? heardHold;

  @override
  Future<VoicemailEntry> markHeard(String messageId, {required bool heard}) async {
    await heardHold?.future;
    if (writeError != null) throw writeError!;
    for (final entry in _messages.entries) {
      final i = entry.value.indexWhere((m) => m.id == messageId);
      if (i >= 0) {
        final updated = entry.value[i].copyWith(
          heard: heard,
          heardAt: heard ? DateTime.now().toUtc() : null,
          clearHeardAt: !heard,
        );
        entry.value[i] = updated;
        _recount(entry.key);
        return updated;
      }
    }
    throw const ApiException(ApiFailure.refused, status: 404, code: 'voicemail_message_not_found');
  }

  @override
  Future<void> deleteMessage(String messageId) async {
    if (deleteError != null) throw deleteError!;
    for (final entry in _messages.entries) {
      final i = entry.value.indexWhere((m) => m.id == messageId);
      if (i >= 0) {
        entry.value.removeAt(i);
        deletedMessageIds.add(messageId);
        _recount(entry.key);
        return;
      }
    }
  }

  @override
  Future<void> forwardMessage(String messageId, String targetBoxId) async {
    if (writeError != null) throw writeError!;
    forwardedMessages.add((messageId, targetBoxId));
  }

  @override
  Future<List<VoicemailForwardTarget>> listForwardTargets(String excludeBoxId, List<VoicemailBox> myBoxes) async {
    final seen = <String>{excludeBoxId};
    final out = <VoicemailForwardTarget>[];
    for (final box in myBoxes) {
      if (box.enabled && seen.add(box.id)) {
        out.add(VoicemailForwardTarget(id: box.id, number: box.number, name: box.name, kind: box.kind));
      }
    }
    if (access.canViewAllBoxes) {
      for (final target in _extraForwardTargets) {
        if (seen.add(target.id)) out.add(target);
      }
    }
    return out;
  }

  @override
  Future<Uint8List> downloadMessageAudio(String messageId) async {
    // 1 second of 16 kHz mono silence WAV for test playback.
    return encodePcm16Wav(Uint8List(32000));
  }

  @override
  Future<VoicemailTranscript?> getTranscript(String messageId) async {
    for (final list in _messages.values) {
      final found = list.where((m) => m.id == messageId).firstOrNull;
      if (found != null) {
        return VoicemailTranscript(state: found.transcriptStatus, text: found.transcript);
      }
    }
    return null;
  }

  @override
  Future<VoicemailTranscript> requestTranscript(String messageId) async {
    final existing = await getTranscript(messageId);
    return existing ?? const VoicemailTranscript(state: 'pending', text: '');
  }

  @override
  Future<String?> openColleagueChat(VoicemailEntry message) async {
    if (!message.isColleague) return null;
    final convId = 'chat-${message.callerNumber}';
    openedChats.add(convId);
    return convId;
  }

  @override
  Future<List<VoicemailGreetingItem>> listGreetings(String boxId) async =>
      List.unmodifiable(_greetings[boxId] ?? const []);

  @override
  Future<Uint8List> downloadGreetingAudio(String boxId, VoicemailGreetingKind kind) async =>
      encodePcm16Wav(Uint8List(32000));

  @override
  Future<VoicemailGreetingItem> uploadGreeting(String boxId, VoicemailGreetingKind kind, Uint8List wavBytes) async {
    if (uploadError != null) throw uploadError!;
    uploadedGreetings.add((boxId, kind, wavBytes.length));
    final item = VoicemailGreetingItem(
      boxId: boxId,
      kind: kind,
      source: 'microphone',
      duration: wavDuration(wavBytes),
      createdAt: DateTime.now().toUtc(),
    );
    final list = _greetings.putIfAbsent(boxId, () => []);
    list
      ..removeWhere((g) => g.kind == kind)
      ..add(item);
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx >= 0 && !_boxes[idx].greetings.contains(kind)) {
      _boxes[idx] = _boxes[idx].copyWith(greetings: [..._boxes[idx].greetings, kind]);
    }
    return item;
  }

  @override
  Future<void> deleteGreeting(String boxId, VoicemailGreetingKind kind) async {
    if (writeError != null) throw writeError!;
    _greetings[boxId]?.removeWhere((g) => g.kind == kind);
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx >= 0) {
      _boxes[idx] = _boxes[idx].copyWith(
        greetings: _boxes[idx].greetings.where((g) => g != kind).toList(),
        temporaryGreeting: kind == VoicemailGreetingKind.temporary ? false : null,
      );
    }
  }

  @override
  Future<VoicemailBox> updateBox(String boxId, VoicemailBoxPatch patch, {String? version}) async {
    if (writeError != null) throw writeError!;
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404, code: 'voicemail_box_not_found');
    if (version != null && version.isNotEmpty && version != _boxes[idx].updatedAt) {
      throw const ApiException(ApiFailure.refused, status: 412, code: 'changed_meanwhile');
    }
    final updated = _boxes[idx].copyWith(
      updatedAt: DateTime.now().toUtc().toIso8601String(),
      enabled: patch.enabled,
      takeUnanswered: patch.takeUnanswered,
      skipPinOwnDevice: patch.skipPinOwnDevice,
      playCallerId: patch.playCallerId,
      playReceivedAt: patch.playReceivedAt,
      language: patch.language,
      temporaryGreeting: patch.temporaryGreeting,
      clearTemporaryUntil: patch.clearTemporaryUntil ?? false,
      delivery: patch.delivery,
      mailAddress: patch.mailAddress,
    );
    _boxes[idx] = updated;
    return updated;
  }

  @override
  Future<VoicemailBox> setPin(String boxId, String pin) async {
    if (pinError != null) throw pinError!;
    savedPins.add((boxId, pin));
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404, code: 'voicemail_box_not_found');
    final updated = _boxes[idx].copyWith(pinSet: true);
    _boxes[idx] = updated;
    return updated;
  }

  @override
  Future<VoicemailBox> unlockBox(String boxId) async {
    if (writeError != null) throw writeError!;
    final idx = _boxes.indexWhere((b) => b.id == boxId);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404, code: 'voicemail_box_not_found');
    final updated = _boxes[idx].copyWith(clearLockedUntil: true);
    _boxes[idx] = updated;
    return updated;
  }

  @override
  Stream<void> liveChanges() => _liveChanges.stream;

  @override
  Future<void> dispose() => _liveChanges.close();
}
