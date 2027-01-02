import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/api/http_api_caller.dart';
import '../../core/events/live_events.dart';
import '../../core/phone_systems/connection.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'photo_metadata.dart';

/// The account the extension [extensionId] belongs to, null when the person may chat with nobody
/// behind it. The list finds parts of names and numbers, so [search], the extension's number or its
/// person's name, only narrows it.
Future<String?> colleagueAccountId(NeoPbxApi client, {required String extensionId, required String search}) async {
  if (extensionId.isEmpty || search.isEmpty) return null;
  for (var offset = 0; ;) {
    final page = await client.listChatPeople(search: search, limit: 100, offset: offset);
    for (final person in page.items) {
      if (person.extensionId == extensionId) return person.id;
    }
    offset += page.items.length;
    if (page.items.isEmpty || offset >= page.total) return null;
  }
}

/// Everything chat reads from and writes to one phone system, plus its live
/// event stream (`/ws/console-events`).
abstract interface class ChatRepository {
  /// The app session this repository's connection is signed in with; null
  /// for a connection without one.
  String? get appSessionId;

  Future<ChatViewer> viewer();

  Future<ChatConversationPage> listConversations({
    ChatShowFilter show = ChatShowFilter.all,
    String? search,
    int limit = 200,
    int offset = 0,
  });

  Future<ChatConversation> getConversation(String id);
  Future<ChatConversation> startDirect(String accountId);
  Future<ChatConversation> startGroup({required String title, required List<String> accountIds});
  Future<ChatConversation> startSms({required String numberId, required String to, String? body});
  Future<ChatConversation> updateConversation(String id, {String? title, bool? muted});
  Future<void> deleteConversation(String id);

  Future<List<ChatMember>> listMembers(String id);
  Future<List<ChatMember>> addMember(String id, String accountId);
  Future<List<ChatMember>> setMemberRole(String id, String accountId, String role);
  Future<void> removeMember(String id, String accountId);

  Future<ChatMessagePage> listMessages(String id, {String? afterId, int limit = chatMessagePageSize, int offset = 0});

  Future<ChatMessage> sendMessage(
    String id, {
    required String body,
    String? replyToId,
    List<String>? fileIds,
    String? clientId,
  });

  Future<ChatMessage> editMessage(String messageId, String body);
  Future<ChatMessage> deleteMessage(String messageId);
  Future<String> markRead(String id, {String? lastReadId});
  Future<void> sendTyping(String id);

  Future<ChatConversation> takeConversation(String id);

  /// Hands a chat the queue offers the viewer on to the next agent.
  Future<ChatConversation> declineConversation(String id);
  Future<ChatConversation> transferConversation(String id, {String? accountId, Destination? destination});
  Future<ChatConversationClosed> closeConversation(String id, {String? transcriptTo});
  Future<ChatConversation> reopenConversation(String id);

  Future<ChatFile> uploadFile(ChatPickedFile file, {void Function(double progress)? onProgress});
  Future<Uint8List> downloadFile(ChatFile file);

  Future<ChatSearchResultPage> searchMessages(String query, {int limit = 20, int offset = 0});
  Future<List<ChatPersonResult>> listPeople({String? search, int limit = 100});
  Future<ChatUnread> getUnread();
  Future<ChatPreferences> getPreferences();
  Future<List<ChatQuickReply>> listQuickReplies();
  Future<List<ChatSMSNumber>> listSmsNumbers();
  Future<List<PresenceEntry>> listPresence();

  Stream<LiveMessage> get liveMessages;
  Stream<LiveConnection> get liveStates;
  void startLive();
  void reconnectLive();
  Future<void> stopLive();
  Future<void> dispose();
}

/// Real [ChatRepository] built on a signed-in [ServerConnection].
class ServerChatRepository implements ChatRepository {
  ServerChatRepository(this._connection, {HttpClient Function()? uploadClient})
    : _uploadClient = uploadClient ?? secureHttpClient;

  final ServerConnection _connection;
  final HttpClient Function() _uploadClient;
  final _random = Random.secure();
  final _liveStates = StreamController<LiveConnection>.broadcast();
  LiveEventLease? _liveLease;
  StreamSubscription<LiveConnection>? _liveStateSub;

  NeoPbxApi get _api => _connection.api;

  @override
  String? get appSessionId => _connection.appSessionId;

  @override
  Future<ChatViewer> viewer() async {
    final boot = await _api.getBootstrap();
    final canEdit = boot.isOwner || boot.permissions.contains('chat.edit');
    final canView = canEdit || boot.permissions.contains('chat.view');
    return ChatViewer(
      accountId: boot.user.id,
      username: boot.user.username,
      displayName: boot.user.displayName,
      canViewExternal: canView,
      canEditExternal: canEdit,
    );
  }

  @override
  Future<ChatConversationPage> listConversations({
    ChatShowFilter show = ChatShowFilter.all,
    String? search,
    int limit = 200,
    int offset = 0,
  }) => _api.listChatConversations(
    show: show.queryValue.isEmpty ? null : show.queryValue,
    search: (search == null || search.isEmpty) ? null : search,
    limit: limit,
    offset: offset,
  );

  @override
  Future<ChatConversation> getConversation(String id) => _api.getChatConversation(id: id);

  @override
  Future<ChatConversation> startDirect(String accountId) => _api.createChatConversation(
    body: CreateChatConversationBody(kind: 'direct', accountId: accountId),
  );

  @override
  Future<ChatConversation> startGroup({required String title, required List<String> accountIds}) =>
      _api.createChatConversation(
        body: CreateChatConversationBody(kind: 'group', title: title, accountIds: accountIds),
      );

  @override
  Future<ChatConversation> startSms({required String numberId, required String to, String? body}) =>
      _api.createChatConversation(
        body: CreateChatConversationBody(
          kind: 'external',
          channel: 'sms',
          numberId: numberId,
          to: to,
          body: (body == null || body.isEmpty) ? null : body,
        ),
      );

  @override
  Future<ChatConversation> updateConversation(String id, {String? title, bool? muted}) => _api.updateChatConversation(
    id: id,
    body: UpdateChatConversationBody(title: title, muted: muted),
  );

  @override
  Future<void> deleteConversation(String id) async {
    await _api.deleteChatConversation(id: id);
  }

  @override
  Future<List<ChatMember>> listMembers(String id) async => (await _api.listChatMembers(id: id)).items;

  @override
  Future<List<ChatMember>> addMember(String id, String accountId) async => (await _api.addChatMember(
    id: id,
    body: AddChatMemberBody(accountId: accountId),
  )).items;

  @override
  Future<List<ChatMember>> setMemberRole(String id, String accountId, String role) async =>
      (await _api.setChatMemberRole(
        id: id,
        accountId: accountId,
        body: SetChatMemberRoleBody(role: role),
      )).items;

  @override
  Future<void> removeMember(String id, String accountId) async {
    await _api.removeChatMember(id: id, accountId: accountId);
  }

  @override
  Future<ChatMessagePage> listMessages(String id, {String? afterId, int limit = chatMessagePageSize, int offset = 0}) =>
      _api.listChatMessages(id: id, afterId: afterId, limit: limit, offset: afterId == null ? offset : null);

  @override
  Future<ChatMessage> sendMessage(
    String id, {
    required String body,
    String? replyToId,
    List<String>? fileIds,
    String? clientId,
  }) => _api.sendChatMessage(
    id: id,
    body: SendChatMessageBody(
      body: body,
      replyToId: replyToId,
      fileIds: (fileIds == null || fileIds.isEmpty) ? null : fileIds,
      clientId: clientId,
    ),
  );

  @override
  Future<ChatMessage> editMessage(String messageId, String body) => _api.editChatMessage(
    id: messageId,
    body: EditChatMessageBody(body: body),
  );

  @override
  Future<ChatMessage> deleteMessage(String messageId) => _api.deleteChatMessage(id: messageId);

  @override
  Future<String> markRead(String id, {String? lastReadId}) async {
    final result = await _api.markChatRead(
      id: id,
      body: lastReadId == null ? null : MarkChatReadBody(lastReadId: lastReadId),
    );
    return result.lastReadId;
  }

  @override
  Future<void> sendTyping(String id) async {
    await _api.sendChatTyping(id: id);
  }

  @override
  Future<ChatConversation> takeConversation(String id) => _api.takeChatConversation(id: id);

  @override
  Future<ChatConversation> declineConversation(String id) => _api.declineChatConversation(id: id);

  @override
  Future<ChatConversation> transferConversation(String id, {String? accountId, Destination? destination}) =>
      _api.transferChatConversation(
        id: id,
        body: TransferChatConversationBody(accountId: accountId, destination: destination),
      );

  @override
  Future<ChatConversationClosed> closeConversation(String id, {String? transcriptTo}) => _api.closeChatConversation(
    id: id,
    body: (transcriptTo == null || transcriptTo.isEmpty) ? null : CloseChatConversationBody(transcriptTo: transcriptTo),
  );

  @override
  Future<ChatConversation> reopenConversation(String id) => _api.reopenChatConversation(id: id);

  @override
  Future<ChatFile> uploadFile(ChatPickedFile file, {void Function(double progress)? onProgress}) async {
    final rawBytes = await File(file.path).readAsBytes();
    final fileBytes = file.stripMetadata ? stripPhotoMetadata(rawBytes) : rawBytes;
    final boundary =
        'neopbx-${List<int>.generate(12, (_) => _random.nextInt(256)).map((b) => b.toRadixString(16).padLeft(2, '0')).join()}';
    final safeName = file.name.replaceAll(RegExp(r'["\r\n\\]'), '_');
    final head = utf8.encode(
      '--$boundary\r\n'
      'Content-Disposition: form-data; name="file"; filename="$safeName"\r\n'
      'Content-Type: ${file.mimeType}\r\n\r\n',
    );
    final tail = utf8.encode('\r\n--$boundary--\r\n');
    final bodyBuilder = BytesBuilder(copy: false)
      ..add(head)
      ..add(fileBytes)
      ..add(tail);
    final payload = bodyBuilder.takeBytes();
    final contentType = 'multipart/form-data; boundary=$boundary';

    final caller = _connection.caller;
    if (caller is HttpApiCaller) {
      return _uploadMultipartWithProgress(caller, payload, contentType, onProgress);
    }
    onProgress?.call(0.1);
    final uploaded = await _api.uploadChatFile(body: ApiBody(payload, contentType));
    onProgress?.call(1);
    return uploaded;
  }

  Future<ChatFile> _uploadMultipartWithProgress(
    HttpApiCaller caller,
    Uint8List payload,
    String contentType,
    void Function(double progress)? onProgress,
  ) async {
    if (caller.csrfToken == null) await caller.refreshCsrf();
    var response = await _sendChunked(caller, payload, contentType, onProgress);
    if (response.status == 403 && _errorCode(response) == 'csrf_invalid') {
      await caller.refreshCsrf();
      response = await _sendChunked(caller, payload, contentType, onProgress);
    }
    final error = readEnvelope(response);
    if (error != null) {
      if (error.signedOut) caller.onSignedOut?.call(error);
      throw error;
    }
    final decoded = jsonDecode(response.text) as Map<String, Object?>;
    return ChatFile.fromJson(decoded['data']! as Map<String, Object?>);
  }

  Future<ApiResponse> _sendChunked(
    HttpApiCaller caller,
    Uint8List payload,
    String contentType,
    void Function(double progress)? onProgress,
  ) async {
    final client = _uploadClient();
    final uri = _connection.address.resolve('/api/chat/files');
    try {
      final request = await client.openUrl('POST', uri).timeout(const Duration(seconds: 30));
      request
        ..followRedirects = false
        ..contentLength = payload.length;
      final headers = request.headers
        ..set(HttpHeaders.acceptHeader, 'application/json')
        ..set('Origin', _connection.address.origin)
        ..set(HttpHeaders.contentTypeHeader, contentType);
      if (caller.language != null) headers.set(HttpHeaders.acceptLanguageHeader, caller.language!);
      final cookie = _connection.cookies.header;
      if (cookie != null) headers.set(HttpHeaders.cookieHeader, cookie);
      if (caller.csrfToken != null) headers.set('X-CSRF-Token', caller.csrfToken!);

      const chunkSize = 32 * 1024;
      final total = payload.length;
      var sent = 0;
      while (sent < total) {
        final end = min(sent + chunkSize, total);
        request.add(Uint8List.sublistView(payload, sent, end));
        await request.flush();
        sent = end;
        onProgress?.call(total == 0 ? 1 : sent / total);
      }
      final response = await request.close().timeout(const Duration(minutes: 5));
      final bytes = BytesBuilder(copy: false);
      await response.forEach(bytes.add);
      final setCookies = response.headers[HttpHeaders.setCookieHeader] ?? const <String>[];
      if (setCookies.isNotEmpty && _connection.cookies.takeSetCookies(setCookies)) {
        caller.resetCsrf();
        caller.onCookiesChanged?.call();
      }
      final map = <String, String>{};
      response.headers.forEach((k, v) => map[k.toLowerCase()] = v.join(', '));
      return ApiResponse(status: response.statusCode, headers: map, body: bytes.takeBytes());
    } on TlsException catch (e) {
      throw certificateException(e, client, uri.host);
    } on TimeoutException {
      throw const ApiException(ApiFailure.network, message: 'timeout');
    } on SocketException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    } on HttpException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    } finally {
      client.close(force: true);
    }
  }

  static String _errorCode(ApiResponse response) {
    try {
      final decoded = jsonDecode(response.text);
      if (decoded is Map<String, Object?> && decoded['code'] is String) return decoded['code']! as String;
    } on FormatException {
      // Not JSON.
    }
    return '';
  }

  @override
  Future<Uint8List> downloadFile(ChatFile file) async {
    if (file.sizeBytes > maxDownloadFileBytes) {
      throw const ApiException(
        ApiFailure.refused,
        status: 413,
        code: 'file_too_large',
        message: 'Attachment exceeds maximum allowed size.',
      );
    }
    final caller = _connection.caller;
    if (caller is HttpApiCaller) {
      return _downloadStreamed(caller, file.id);
    }
    final response = await _api.getChatFile(id: file.id);
    if (!response.ok) {
      throw readEnvelope(response) ?? ApiException(ApiFailure.refused, status: response.status);
    }
    if (response.body.length > maxDownloadFileBytes) {
      throw const ApiException(
        ApiFailure.refused,
        status: 413,
        code: 'file_too_large',
        message: 'Attachment exceeds maximum allowed size.',
      );
    }
    return response.body;
  }

  Future<Uint8List> _downloadStreamed(HttpApiCaller caller, String fileId) async {
    final client = _uploadClient();
    final uri = _connection.address.resolve('/api/chat/files/${Uri.encodeComponent(fileId)}');
    try {
      final request = await client.openUrl('GET', uri).timeout(const Duration(seconds: 30));
      request.followRedirects = false;
      final headers = request.headers..set(HttpHeaders.acceptHeader, '*/*');
      if (caller.language != null) headers.set(HttpHeaders.acceptLanguageHeader, caller.language!);
      final cookie = _connection.cookies.header;
      if (cookie != null) headers.set(HttpHeaders.cookieHeader, cookie);

      final response = await request.close().timeout(const Duration(minutes: 2));
      if (response.contentLength > maxDownloadFileBytes) {
        throw const ApiException(
          ApiFailure.refused,
          status: 413,
          code: 'file_too_large',
          message: 'Attachment exceeds maximum allowed size.',
        );
      }

      final bytes = BytesBuilder(copy: false);
      var received = 0;
      await for (final chunk in response.timeout(const Duration(minutes: 2))) {
        received += chunk.length;
        if (received > maxDownloadFileBytes) {
          throw const ApiException(
            ApiFailure.refused,
            status: 413,
            code: 'file_too_large',
            message: 'Attachment exceeds maximum allowed size.',
          );
        }
        bytes.add(chunk);
      }

      final setCookies = response.headers[HttpHeaders.setCookieHeader] ?? const <String>[];
      if (setCookies.isNotEmpty && _connection.cookies.takeSetCookies(setCookies)) {
        caller.resetCsrf();
        caller.onCookiesChanged?.call();
      }
      final body = bytes.takeBytes();
      if (response.statusCode < 200 || response.statusCode >= 300) {
        final map = <String, String>{};
        response.headers.forEach((k, v) => map[k.toLowerCase()] = v.join(', '));
        final apiResp = ApiResponse(status: response.statusCode, headers: map, body: body);
        final err = readEnvelope(apiResp) ?? ApiException(ApiFailure.refused, status: response.statusCode);
        if (err.signedOut) caller.onSignedOut?.call(err);
        throw err;
      }
      return body;
    } on ApiException {
      rethrow;
    } on TlsException catch (e) {
      throw certificateException(e, client, uri.host);
    } on TimeoutException {
      throw const ApiException(ApiFailure.network, message: 'timeout');
    } on SocketException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    } on HttpException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    } finally {
      client.close(force: true);
    }
  }

  @override
  Future<ChatSearchResultPage> searchMessages(String query, {int limit = 20, int offset = 0}) =>
      _api.searchChat(q: query, limit: limit, offset: offset);

  @override
  Future<List<ChatPersonResult>> listPeople({String? search, int limit = 100}) async =>
      (await _api.listChatPeople(search: (search == null || search.isEmpty) ? null : search, limit: limit)).items;

  @override
  Future<ChatUnread> getUnread() => _api.getChatUnread();

  @override
  Future<ChatPreferences> getPreferences() => _api.getChatPreferences();

  @override
  Future<List<ChatQuickReply>> listQuickReplies() async => (await _api.listChatQuickReplies(limit: 500)).items;

  @override
  Future<List<ChatSMSNumber>> listSmsNumbers() async => (await _api.listChatSMSNumbers(limit: 500)).items;

  @override
  Future<List<PresenceEntry>> listPresence() async {
    try {
      return (await _api.listPresence(limit: 200)).items;
    } on ApiException catch (e) {
      if (e.status == 403) return const [];
      rethrow;
    }
  }

  @override
  Stream<LiveMessage> get liveMessages => _connection.liveEvents().messages;

  @override
  Stream<LiveConnection> get liveStates => _liveStates.stream;

  @override
  void startLive() {
    if (_liveStates.isClosed) return;
    final socket = _connection.liveEvents();
    final alreadyStarted = socket.state.status != LiveStatus.stopped;
    _liveStateSub ??= socket.states.listen((s) {
      if (!_liveStates.isClosed) _liveStates.add(s);
    });
    _liveLease ??= _connection.acquireLiveEvents();
    if (alreadyStarted) {
      scheduleMicrotask(() {
        if (!_liveStates.isClosed && _liveLease != null) {
          _liveStates.add(socket.state);
        }
      });
    }
  }

  @override
  void reconnectLive() => _connection.liveEvents().reconnectNow();

  @override
  Future<void> stopLive() async {
    final subCancel = _liveStateSub?.cancel();
    _liveStateSub = null;
    final leaseRelease = _liveLease?.release();
    _liveLease = null;
    await subCancel;
    await leaseRelease;
  }

  @override
  Future<void> dispose() async {
    await stopLive();
    await _liveStates.close();
  }
}

/// Stateful in-memory [ChatRepository] with Fernhill IT sample data for widget
/// tests, golden tests and offline development.
class FakeChatRepository implements ChatRepository {
  FakeChatRepository({
    ChatViewer? viewer,
    List<ChatConversation>? conversations,
    Map<String, List<ChatMessage>>? messages,
    Map<String, List<ChatMember>>? members,
    List<ChatPersonResult>? people,
    List<PresenceEntry>? presence,
    List<ChatQuickReply>? quickReplies,
    List<ChatSMSNumber>? smsNumbers,
    ChatPreferences? preferences,
    this.failList,
    this.failMessages,
    this.failSend,
    this.failUpload,
    this.delay = Duration.zero,
    this.appSessionId,
  }) : _viewer =
           viewer ??
           const ChatViewer(
             accountId: '1',
             username: 'e2e_owner',
             displayName: 'Clara Fernhill',
             canViewExternal: true,
             canEditExternal: true,
           ),
       _conversations = [...?conversations],
       _messages = {
         if (messages != null)
           for (final e in messages.entries) e.key: [...e.value],
       },
       _members = {
         if (members != null)
           for (final e in members.entries) e.key: [...e.value],
       },
       _people = [...?people],
       _presence = [...?presence],
       _quickReplies = [...?quickReplies],
       _smsNumbers = [...?smsNumbers],
       _preferences =
           preferences ??
           const ChatPreferences(
             digestMail: false,
             digestMinutes: 15,
             fileTypes: ['.pdf', '.txt', '.csv', '.png', '.jpg', '.jpeg', '.gif', '.webp'],
             maxFileBytes: 25 * 1024 * 1024,
             teamChatsArchived: false,
           );

  /// An empty phone system with no conversations yet.
  factory FakeChatRepository.empty({ChatViewer? viewer}) => FakeChatRepository(
    viewer: viewer ?? const ChatViewer(accountId: '1', username: 'e2e_owner', displayName: 'Clara Fernhill'),
    people: _samplePeople,
    presence: _samplePresence,
  );

  /// Sample Fernhill IT conversations: direct, group, department and SMS.
  /// With [offered] the support line's queue offers the waiting SMS to the
  /// viewer, who may take or decline it.
  factory FakeChatRepository.fernhill({bool canViewExternal = true, DateTime? referenceNow, bool offered = false}) {
    final now = (referenceNow ?? DateTime.utc(2026, 12, 7, 9, 45)).toUtc();
    String ago(Duration d) => now.subtract(d).toIso8601String();
    final yesterday = now.subtract(const Duration(days: 1)).toIso8601String();

    final jonasMsgs = [
      ChatMessage(
        id: '101',
        conversationId: '1',
        author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
        body: 'Morning Clara. Is the Support line open from nine today?',
        attachments: const [],
        mentions: const [],
        clientId: '',
        direction: '',
        delivery: '',
        deliveryError: '',
        createdAt: yesterday,
        deleted: false,
      ),
      ChatMessage(
        id: '102',
        conversationId: '1',
        author: const ChatParty(kind: 'account', id: '1', name: 'Clara Fernhill'),
        body: 'Yes, Mira is taking it from nine. Notes are at https://example.org/shift-plan.',
        attachments: const [],
        mentions: const [],
        clientId: '',
        direction: '',
        delivery: '',
        deliveryError: '',
        createdAt: ago(const Duration(minutes: 40)),
        deleted: false,
        editableUntil: now.add(const Duration(minutes: 50)).toIso8601String(),
      ),
      ChatMessage(
        id: '103',
        conversationId: '1',
        author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
        body: 'Great, I uploaded the handover sheet.',
        replyTo: const ChatReplyRef(
          id: '102',
          authorName: 'Clara Fernhill',
          preview: 'Yes, Mira is taking it from nine.',
          deleted: false,
        ),
        attachments: const [
          ChatFile(
            id: '501',
            name: 'handover.pdf',
            mediaType: 'application/pdf',
            sizeBytes: 184320,
            url: '/api/chat/files/501',
          ),
        ],
        mentions: const [],
        clientId: '',
        direction: '',
        delivery: '',
        deliveryError: '',
        createdAt: ago(const Duration(minutes: 12)),
        deleted: false,
      ),
    ];

    final groupMsgs = [
      ChatMessage(
        id: '201',
        conversationId: '2',
        author: const ChatParty(kind: 'account', id: '3', name: 'Mira Novak'),
        body: 'Hi @e2e_owner, Nordlicht asked about their new desk phone.',
        attachments: const [],
        mentions: const [ChatMention(accountId: '1', username: 'e2e_owner')],
        clientId: '',
        direction: '',
        delivery: '',
        deliveryError: '',
        createdAt: ago(const Duration(minutes: 25)),
        deleted: false,
      ),
    ];

    final deptMsgs = [
      ChatMessage(
        id: '301',
        conversationId: '3',
        author: const ChatParty(kind: 'account', id: '4', name: 'Lea Brandt'),
        body: 'Reception closes at 17:00 today.',
        attachments: const [],
        mentions: const [],
        clientId: '',
        direction: '',
        delivery: '',
        deliveryError: '',
        createdAt: ago(const Duration(hours: 2)),
        deleted: false,
      ),
    ];

    final smsMsgs = [
      ChatMessage(
        id: '401',
        conversationId: '4',
        author: const ChatParty(kind: 'contact', id: '', name: 'Nordlicht Bäckerei'),
        body: 'Hello, can we schedule the phone handover for tomorrow at 10:00?',
        attachments: const [],
        mentions: const [],
        clientId: '',
        direction: 'in',
        delivery: '',
        deliveryError: '',
        createdAt: ago(const Duration(minutes: 5)),
        deleted: false,
      ),
    ];

    final conversations = [
      ChatConversation(
        id: '4',
        kind: 'external',
        title: 'Nordlicht Bäckerei',
        departmentId: '2',
        state: 'waiting',
        channel: 'sms',
        channelAddress: '+493023125005',
        contact: ChatContact(
          id: '90',
          departmentId: '2',
          channel: 'sms',
          address: '+493023125417',
          name: 'Nordlicht Bäckerei',
          optedOut: false,
          createdAt: yesterday,
          updatedAt: ago(const Duration(minutes: 5)),
        ),
        destination: const Destination(kind: 'queue', id: '1'),
        destinationName: 'Support line',
        offeredToMe: offered,
        memberCount: 0,
        role: '',
        muted: false,
        lastMessage: ChatPreview(
          id: '401',
          authorName: 'Nordlicht Bäckerei',
          text: 'Hello, can we schedule the phone handover for tomorrow at 10:00?',
          files: 0,
          deleted: false,
          createdAt: ago(const Duration(minutes: 5)),
        ),
        lastMessageAt: ago(const Duration(minutes: 5)),
        unreadCount: 1,
        lastReadId: '0',
        can: ChatAbilities(
          write: false,
          manage: false,
          take: canViewExternal,
          decline: offered,
          transfer: canViewExternal,
          close: canViewExternal,
          reopen: false,
          delete: canViewExternal,
          leave: false,
        ),
        createdAt: ago(const Duration(minutes: 5)),
        updatedAt: ago(const Duration(minutes: 5)),
      ),
      ChatConversation(
        id: '1',
        kind: 'direct',
        title: 'Jonas Weber',
        state: 'open',
        channel: '',
        channelAddress: '',
        peer: const ChatPerson(id: '2', username: 'jonas', name: 'Jonas Weber'),
        destinationName: '',
        offeredToMe: false,
        memberCount: 2,
        role: '',
        muted: false,
        lastMessage: ChatPreview(
          id: '103',
          authorName: 'Jonas Weber',
          text: 'Great, I uploaded the handover sheet.',
          files: 1,
          deleted: false,
          createdAt: ago(const Duration(minutes: 12)),
        ),
        lastMessageAt: ago(const Duration(minutes: 12)),
        unreadCount: 2,
        lastReadId: '101',
        can: const ChatAbilities(
          write: true,
          manage: false,
          take: false,
          decline: false,
          transfer: false,
          close: false,
          reopen: false,
          delete: true,
          leave: false,
        ),
        createdAt: yesterday,
        updatedAt: ago(const Duration(minutes: 12)),
      ),
      ChatConversation(
        id: '2',
        kind: 'group',
        title: 'Support team',
        state: 'open',
        channel: '',
        channelAddress: '',
        destinationName: '',
        offeredToMe: false,
        memberCount: 3,
        role: 'owner',
        muted: false,
        lastMessage: ChatPreview(
          id: '201',
          authorName: 'Mira Novak',
          text: 'Hi @e2e_owner, Nordlicht asked about their new desk phone.',
          files: 0,
          deleted: false,
          createdAt: ago(const Duration(minutes: 25)),
        ),
        lastMessageAt: ago(const Duration(minutes: 25)),
        unreadCount: 1,
        lastReadId: '0',
        can: const ChatAbilities(
          write: true,
          manage: true,
          take: false,
          decline: false,
          transfer: false,
          close: false,
          reopen: false,
          delete: true,
          leave: true,
        ),
        createdAt: yesterday,
        updatedAt: ago(const Duration(minutes: 25)),
      ),
      ChatConversation(
        id: '3',
        kind: 'department',
        title: 'Fernhill IT',
        departmentId: '1',
        state: 'open',
        channel: '',
        channelAddress: '',
        destinationName: '',
        offeredToMe: false,
        memberCount: 5,
        role: '',
        muted: false,
        lastMessage: ChatPreview(
          id: '301',
          authorName: 'Lea Brandt',
          text: 'Reception closes at 17:00 today.',
          files: 0,
          deleted: false,
          createdAt: ago(const Duration(hours: 2)),
        ),
        lastMessageAt: ago(const Duration(hours: 2)),
        unreadCount: 0,
        lastReadId: '301',
        can: const ChatAbilities(
          write: true,
          manage: false,
          take: false,
          decline: false,
          transfer: false,
          close: false,
          reopen: false,
          delete: false,
          leave: false,
        ),
        createdAt: yesterday,
        updatedAt: ago(const Duration(hours: 2)),
      ),
    ];

    return FakeChatRepository(
      viewer: ChatViewer(
        accountId: '1',
        username: 'e2e_owner',
        displayName: 'Clara Fernhill',
        canViewExternal: canViewExternal,
        canEditExternal: canViewExternal,
      ),
      conversations: canViewExternal ? conversations : conversations.where((c) => c.kind != 'external').toList(),
      messages: {'1': jonasMsgs, '2': groupMsgs, '3': deptMsgs, '4': smsMsgs},
      members: {
        '1': const [
          ChatMember(
            id: '1',
            username: 'e2e_owner',
            name: 'Clara Fernhill',
            role: 'member',
            online: true,
            lastReadId: '101',
          ),
          ChatMember(id: '2', username: 'jonas', name: 'Jonas Weber', role: 'member', online: true, lastReadId: '102'),
        ],
        '2': const [
          ChatMember(
            id: '1',
            username: 'e2e_owner',
            name: 'Clara Fernhill',
            role: 'owner',
            online: true,
            lastReadId: '0',
          ),
          ChatMember(id: '3', username: 'mira', name: 'Mira Novak', role: 'admin', online: true, lastReadId: '201'),
          ChatMember(id: '5', username: 'ben', name: 'Ben Schulz', role: 'member', online: false, lastReadId: '201'),
        ],
        '3': const [
          ChatMember(
            id: '1',
            username: 'e2e_owner',
            name: 'Clara Fernhill',
            role: 'member',
            online: true,
            lastReadId: '301',
          ),
          ChatMember(id: '2', username: 'jonas', name: 'Jonas Weber', role: 'member', online: true, lastReadId: '301'),
          ChatMember(id: '4', username: 'lea', name: 'Lea Brandt', role: 'member', online: true, lastReadId: '301'),
        ],
      },
      people: _samplePeople,
      presence: _samplePresence,
      quickReplies: const [
        ChatQuickReply(
          id: '1',
          category: 'Support',
          language: 'en',
          title: 'Callback',
          body: 'We will call you back shortly.',
          canEdit: true,
          createdAt: '2026-12-06T08:00:00.000Z',
          updatedAt: '2026-12-06T08:00:00.000Z',
        ),
      ],
      smsNumbers: const [
        ChatSMSNumber(
          id: '1',
          didId: '1',
          number: '+493023125005',
          didName: 'Support SMS',
          departmentId: '2',
          destinationName: 'Support line',
          enabled: true,
          supervisorNoticeMinutes: 0,
          scheduleId: '',
          closedReply: '',
          createdAt: '2026-12-06T08:00:00.000Z',
          updatedAt: '2026-12-06T08:00:00.000Z',
        ),
      ],
    );
  }

  static const _samplePeople = [
    ChatPersonResult(
      id: '2',
      username: 'jonas',
      name: 'Jonas Weber',
      online: true,
      extension: '201',
      departments: 'Fernhill IT',
    ),
    ChatPersonResult(
      id: '3',
      username: 'mira',
      name: 'Mira Novak',
      online: true,
      extension: '300',
      departments: 'Support',
    ),
    ChatPersonResult(
      id: '4',
      username: 'lea',
      name: 'Lea Brandt',
      online: true,
      extension: '202',
      departments: 'Fernhill IT',
    ),
    ChatPersonResult(
      id: '5',
      username: 'ben',
      name: 'Ben Schulz',
      online: false,
      extension: '301',
      departments: 'Support',
    ),
  ];

  static const _samplePresence = [
    PresenceEntry(
      extensionId: '2',
      number: '201',
      name: 'Jonas Weber',
      departmentId: '1',
      departmentName: '',
      numbers: [],
      status: 'available',
      statusMessage: '',
      line: 'idle',
      ringing: false,
      devicesOnline: 1,
      changedAt: '2026-12-07T08:00:00.000Z',
    ),
    PresenceEntry(
      extensionId: '3',
      number: '300',
      name: 'Mira Novak',
      departmentId: '2',
      departmentName: '',
      numbers: [],
      status: 'available',
      statusMessage: '',
      line: 'idle',
      ringing: false,
      devicesOnline: 1,
      changedAt: '2026-12-07T08:00:00.000Z',
    ),
    PresenceEntry(
      extensionId: '4',
      number: '202',
      name: 'Lea Brandt',
      departmentId: '1',
      departmentName: '',
      numbers: [],
      status: 'available',
      statusMessage: '',
      line: 'on_call',
      ringing: false,
      devicesOnline: 1,
      changedAt: '2026-12-07T08:00:00.000Z',
    ),
    PresenceEntry(
      extensionId: '5',
      number: '301',
      name: 'Ben Schulz',
      departmentId: '2',
      departmentName: '',
      numbers: [],
      status: 'dnd',
      statusMessage: '',
      line: 'idle',
      ringing: false,
      devicesOnline: 1,
      changedAt: '2026-12-07T08:00:00.000Z',
    ),
  ];

  final ChatViewer _viewer;
  final List<ChatConversation> _conversations;
  final Map<String, List<ChatMessage>> _messages;
  final Map<String, List<ChatMember>> _members;
  final List<ChatPersonResult> _people;
  final List<PresenceEntry> _presence;
  final List<ChatQuickReply> _quickReplies;
  final List<ChatSMSNumber> _smsNumbers;
  final ChatPreferences _preferences;
  final _fileBytes = <String, Uint8List>{'501': Uint8List.fromList(utf8.encode('%PDF-1.4\nSample handover sheet'))};
  final _uploadedFiles = <String, ChatFile>{};

  final _liveMessages = StreamController<LiveMessage>.broadcast();
  final _liveStates = StreamController<LiveConnection>.broadcast();

  ApiException? failList;
  ApiException? failMessages;
  ApiException? failSend;
  ApiException? failEdit;

  /// For tests: a read after an id gives the last messages again.
  bool repeatsMessages = false;

  /// How often messages after an id were read.
  int newerReads = 0;

  /// What the next sends wait for, and a people search by its text.
  Future<void>? holdSend;

  /// What [sendMessage] answers for the message it took, when that is not the message as it is by then.
  ChatMessage Function(ChatMessage sent)? answerSend;
  final holdPeople = <String, Future<void>>{};
  ApiException? failUpload;
  Duration delay;

  @override
  final String? appSessionId;

  final sentBodies = <String>[];
  final typingCalls = <String>[];
  final declineCalls = <String>[];
  final readMarksSent = <(String, String?)>[];
  int _nextId = 900;

  void emitLive(LiveMessage message) {
    if (!_liveMessages.isClosed) _liveMessages.add(message);
  }

  void emitConnection(LiveConnection state) {
    if (!_liveStates.isClosed) _liveStates.add(state);
  }

  Future<void> _pause() async {
    if (delay > Duration.zero) await Future<void>.delayed(delay);
  }

  @override
  Future<ChatViewer> viewer() async {
    await _pause();
    return _viewer;
  }

  @override
  Future<ChatConversationPage> listConversations({
    ChatShowFilter show = ChatShowFilter.all,
    String? search,
    int limit = 200,
    int offset = 0,
  }) async {
    await _pause();
    if (failList != null) throw failList!;
    final filtered = filterCachedConversations(_conversations, show, search ?? '', _viewer.accountId);
    final slice = filtered.skip(offset).take(limit).toList();
    return ChatConversationPage(items: slice, total: filtered.length, limit: limit, offset: offset);
  }

  @override
  Future<ChatConversation> getConversation(String id) async {
    await _pause();
    if (failMessages != null) throw failMessages!;
    final found = _conversations.where((c) => c.id == id).firstOrNull;
    if (found == null) throw const ApiException(ApiFailure.refused, status: 404, code: 'chat_conversation_not_found');
    return found;
  }

  @override
  Future<ChatConversation> startDirect(String accountId) async {
    await _pause();
    final existing = _conversations.where((c) => c.kind == 'direct' && c.peer?.id == accountId).firstOrNull;
    if (existing != null) return existing;
    final person = _people.where((p) => p.id == accountId).firstOrNull;
    if (person == null) throw const ApiException(ApiFailure.refused, status: 404, code: 'chat_person_not_found');
    final now = DateTime.now().toUtc().toIso8601String();
    final created = ChatConversation(
      id: '${++_nextId}',
      kind: 'direct',
      title: person.name,
      state: 'open',
      channel: '',
      channelAddress: '',
      peer: ChatPerson(id: person.id, username: person.username, name: person.name),
      destinationName: '',
      offeredToMe: false,
      memberCount: 2,
      role: '',
      muted: false,
      unreadCount: 0,
      lastReadId: '0',
      can: const ChatAbilities(
        write: true,
        manage: false,
        take: false,
        decline: false,
        transfer: false,
        close: false,
        reopen: false,
        delete: true,
        leave: false,
      ),
      createdAt: now,
      updatedAt: now,
    );
    _conversations.insert(0, created);
    _messages[created.id] = [];
    return created;
  }

  @override
  Future<ChatConversation> startGroup({required String title, required List<String> accountIds}) async {
    await _pause();
    final now = DateTime.now().toUtc().toIso8601String();
    final created = ChatConversation(
      id: '${++_nextId}',
      kind: 'group',
      title: title,
      state: 'open',
      channel: '',
      channelAddress: '',
      destinationName: '',
      offeredToMe: false,
      memberCount: accountIds.length + 1,
      role: 'owner',
      muted: false,
      unreadCount: 0,
      lastReadId: '0',
      can: const ChatAbilities(
        write: true,
        manage: true,
        take: false,
        decline: false,
        transfer: false,
        close: false,
        reopen: false,
        delete: true,
        leave: true,
      ),
      createdAt: now,
      updatedAt: now,
    );
    _conversations.insert(0, created);
    _messages[created.id] = [];
    _members[created.id] = [
      ChatMember(
        id: _viewer.accountId,
        username: _viewer.username,
        name: _viewer.displayName,
        role: 'owner',
        online: true,
        lastReadId: '0',
      ),
      for (final id in accountIds)
        ..._people
            .where((p) => p.id == id)
            .map(
              (p) => ChatMember(
                id: p.id,
                username: p.username,
                name: p.name,
                role: 'member',
                online: p.online,
                lastReadId: '0',
              ),
            ),
    ];
    return created;
  }

  @override
  Future<ChatConversation> startSms({required String numberId, required String to, String? body}) async {
    await _pause();
    if (!_viewer.canViewExternal) {
      throw const ApiException(ApiFailure.refused, status: 403, code: 'forbidden', message: 'Forbidden.');
    }
    final num = _smsNumbers.where((n) => n.id == numberId).firstOrNull;
    final now = DateTime.now().toUtc().toIso8601String();
    final id = '${++_nextId}';
    final firstMsg = (body != null && body.trim().isNotEmpty)
        ? ChatMessage(
            id: '${++_nextId}',
            conversationId: id,
            author: ChatParty(kind: 'account', id: _viewer.accountId, name: _viewer.displayName),
            body: body.trim(),
            attachments: const [],
            mentions: const [],
            clientId: '',
            direction: 'out',
            delivery: 'queued',
            deliveryError: '',
            createdAt: now,
            deleted: false,
          )
        : null;
    final created = ChatConversation(
      id: id,
      kind: 'external',
      title: to,
      departmentId: num?.departmentId ?? '1',
      state: 'active',
      channel: 'sms',
      channelAddress: num?.number ?? '+493023125005',
      contact: ChatContact(
        id: '${++_nextId}',
        departmentId: num?.departmentId ?? '1',
        channel: 'sms',
        address: to,
        name: '',
        optedOut: false,
        createdAt: now,
        updatedAt: now,
      ),
      assignee: ChatPerson(id: _viewer.accountId, username: _viewer.username, name: _viewer.displayName),
      destinationName: num?.destinationName ?? '',
      offeredToMe: false,
      memberCount: 0,
      role: '',
      muted: false,
      lastMessage: firstMsg == null
          ? null
          : ChatPreview(
              id: firstMsg.id,
              authorName: _viewer.displayName,
              text: firstMsg.body,
              files: 0,
              deleted: false,
              createdAt: now,
            ),
      lastMessageAt: firstMsg == null ? null : now,
      unreadCount: 0,
      lastReadId: firstMsg?.id ?? '0',
      can: const ChatAbilities(
        write: true,
        manage: false,
        take: false,
        decline: false,
        transfer: true,
        close: true,
        reopen: false,
        delete: true,
        leave: false,
      ),
      createdAt: now,
      updatedAt: now,
    );
    _conversations.insert(0, created);
    _messages[id] = [?firstMsg];
    return created;
  }

  @override
  Future<ChatConversation> updateConversation(String id, {String? title, bool? muted}) async {
    await _pause();
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404);
    final old = _conversations[idx];
    final updated = ChatConversation(
      id: old.id,
      kind: old.kind,
      title: title ?? old.title,
      departmentId: old.departmentId,
      state: old.state,
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      assignee: old.assignee,
      destination: old.destination,
      destinationName: old.destinationName,
      offeredTo: old.offeredTo,
      offeredToMe: old.offeredToMe,
      memberCount: old.memberCount,
      role: old.role,
      muted: muted ?? old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: old.unreadCount,
      lastReadId: old.lastReadId,
      closedAt: old.closedAt,
      can: old.can,
      createdAt: old.createdAt,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _conversations[idx] = updated;
    return updated;
  }

  @override
  Future<void> deleteConversation(String id) async {
    await _pause();
    _conversations.removeWhere((c) => c.id == id);
    _messages.remove(id);
  }

  @override
  Future<List<ChatMember>> listMembers(String id) async {
    await _pause();
    return List.unmodifiable(_members[id] ?? const []);
  }

  @override
  Future<List<ChatMember>> addMember(String id, String accountId) async {
    await _pause();
    final person = _people.where((p) => p.id == accountId).firstOrNull;
    if (person != null) {
      final list = _members[id] ??= [];
      if (!list.any((m) => m.id == accountId)) {
        list.add(
          ChatMember(
            id: person.id,
            username: person.username,
            name: person.name,
            role: 'member',
            online: person.online,
            lastReadId: '0',
          ),
        );
      }
    }
    return List.unmodifiable(_members[id] ?? const []);
  }

  @override
  Future<List<ChatMember>> setMemberRole(String id, String accountId, String role) async {
    await _pause();
    final list = _members[id] ?? const <ChatMember>[];
    _members[id] = [
      for (final m in list)
        m.id == accountId
            ? ChatMember(
                id: m.id,
                username: m.username,
                name: m.name,
                role: role,
                online: m.online,
                lastReadId: m.lastReadId,
                joinedAt: m.joinedAt,
              )
            : m,
    ];
    return List.unmodifiable(_members[id]!);
  }

  @override
  Future<void> removeMember(String id, String accountId) async {
    await _pause();
    _members[id]?.removeWhere((m) => m.id == accountId);
    if (accountId == _viewer.accountId) {
      _conversations.removeWhere((c) => c.id == id);
    }
  }

  @override
  Future<ChatMessagePage> listMessages(
    String id, {
    String? afterId,
    int limit = chatMessagePageSize,
    int offset = 0,
  }) async {
    await _pause();
    if (failMessages != null) throw failMessages!;
    final all = _messages[id] ?? const <ChatMessage>[];
    if (afterId != null && afterId.isNotEmpty) {
      newerReads++;
      if (repeatsMessages && newerReads > 5) throw StateError('asked forever');
      final newer = repeatsMessages
          ? all.sublist(max(0, all.length - limit))
          : all.where((m) => compareChatIds(m.id, afterId) > 0).take(limit).toList();
      return ChatMessagePage(items: newer, total: all.length, limit: limit, offset: 0, hasMore: false);
    }
    final end = max(0, all.length - offset);
    final start = max(0, end - limit);
    final slice = all.sublist(start, end);
    return ChatMessagePage(items: slice, total: all.length, limit: limit, offset: offset, hasMore: start > 0);
  }

  @override
  Future<ChatMessage> sendMessage(
    String id, {
    required String body,
    String? replyToId,
    List<String>? fileIds,
    String? clientId,
  }) async {
    await _pause();
    await holdSend;
    if (failSend != null) throw failSend!;
    final conv = await getConversation(id);
    final now = DateTime.now().toUtc();
    final replySource = replyToId == null
        ? null
        : (_messages[id] ?? const []).where((m) => m.id == replyToId).firstOrNull;
    final msg = ChatMessage(
      id: '${++_nextId}',
      conversationId: id,
      author: ChatParty(kind: 'account', id: _viewer.accountId, name: _viewer.displayName),
      body: body,
      replyTo: replySource == null
          ? null
          : ChatReplyRef(
              id: replySource.id,
              authorName: replySource.author.name,
              preview: replySource.body,
              deleted: replySource.deleted,
            ),
      attachments: [
        for (final fid in fileIds ?? const <String>[])
          _uploadedFiles[fid] ??
              ChatFile(
                id: fid,
                name: 'attachment-$fid.jpg',
                mediaType: 'image/jpeg',
                sizeBytes: 1200,
                url: '/api/chat/files/$fid',
              ),
      ],
      mentions: const [],
      clientId: clientId ?? '',
      direction: conv.kind == 'external' ? 'out' : '',
      delivery: conv.kind == 'external' ? 'sent' : '',
      deliveryError: '',
      createdAt: now.toIso8601String(),
      deleted: false,
      editableUntil: conv.kind == 'external' ? null : now.add(const Duration(hours: 1)).toIso8601String(),
    );
    sentBodies.add(body);
    (_messages[id] ??= []).add(msg);
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx >= 0) {
      final old = _conversations[idx];
      _conversations[idx] = ChatConversation(
        id: old.id,
        kind: old.kind,
        title: old.title,
        departmentId: old.departmentId,
        state: old.state,
        channel: old.channel,
        channelAddress: old.channelAddress,
        contact: old.contact,
        peer: old.peer,
        assignee: old.assignee,
        destination: old.destination,
        destinationName: old.destinationName,
        offeredTo: old.offeredTo,
        offeredToMe: old.offeredToMe,
        memberCount: old.memberCount,
        role: old.role,
        muted: old.muted,
        lastMessage: ChatPreview(
          id: msg.id,
          authorName: _viewer.displayName,
          text: body,
          files: msg.attachments.length,
          deleted: false,
          createdAt: msg.createdAt,
        ),
        lastMessageAt: msg.createdAt,
        unreadCount: 0,
        lastReadId: msg.id,
        closedAt: old.closedAt,
        can: old.can,
        createdAt: old.createdAt,
        updatedAt: msg.createdAt,
      );
    }
    return answerSend?.call(msg) ?? msg;
  }

  @override
  Future<ChatMessage> editMessage(String messageId, String body) async {
    await _pause();
    if (failEdit != null) throw failEdit!;
    for (final entry in _messages.entries) {
      final idx = entry.value.indexWhere((m) => m.id == messageId);
      if (idx < 0) continue;
      final old = entry.value[idx];
      final updated = ChatMessage(
        id: old.id,
        conversationId: old.conversationId,
        author: old.author,
        body: body,
        replyTo: old.replyTo,
        attachments: old.attachments,
        mentions: old.mentions,
        system: old.system,
        clientId: old.clientId,
        direction: old.direction,
        delivery: old.delivery,
        deliveryError: old.deliveryError,
        createdAt: old.createdAt,
        editedAt: DateTime.now().toUtc().toIso8601String(),
        deleted: false,
        editableUntil: old.editableUntil,
      );
      entry.value[idx] = updated;
      return updated;
    }
    throw const ApiException(ApiFailure.refused, status: 404, code: 'chat_message_not_found');
  }

  @override
  Future<ChatMessage> deleteMessage(String messageId) async {
    await _pause();
    for (final entry in _messages.entries) {
      final idx = entry.value.indexWhere((m) => m.id == messageId);
      if (idx < 0) continue;
      final old = entry.value[idx];
      final deleted = ChatMessage(
        id: old.id,
        conversationId: old.conversationId,
        author: old.author,
        body: '',
        replyTo: old.replyTo,
        attachments: const [],
        mentions: const [],
        system: old.system,
        clientId: old.clientId,
        direction: old.direction,
        delivery: old.delivery,
        deliveryError: old.deliveryError,
        createdAt: old.createdAt,
        editedAt: old.editedAt,
        deleted: true,
      );
      entry.value[idx] = deleted;
      return deleted;
    }
    throw const ApiException(ApiFailure.refused, status: 404, code: 'chat_message_not_found');
  }

  @override
  Future<String> markRead(String id, {String? lastReadId}) async {
    await _pause();
    readMarksSent.add((id, lastReadId));
    final idx = _conversations.indexWhere((c) => c.id == id);
    final mark = lastReadId ?? ((_messages[id]?.isNotEmpty ?? false) ? _messages[id]!.last.id : '0');
    if (idx >= 0) {
      final old = _conversations[idx];
      _conversations[idx] = ChatConversation(
        id: old.id,
        kind: old.kind,
        title: old.title,
        departmentId: old.departmentId,
        state: old.state,
        channel: old.channel,
        channelAddress: old.channelAddress,
        contact: old.contact,
        peer: old.peer,
        assignee: old.assignee,
        destination: old.destination,
        destinationName: old.destinationName,
        offeredTo: old.offeredTo,
        offeredToMe: old.offeredToMe,
        memberCount: old.memberCount,
        role: old.role,
        muted: old.muted,
        lastMessage: old.lastMessage,
        lastMessageAt: old.lastMessageAt,
        unreadCount: 0,
        lastReadId: mark,
        closedAt: old.closedAt,
        can: old.can,
        createdAt: old.createdAt,
        updatedAt: old.updatedAt,
      );
    }
    return mark;
  }

  @override
  Future<void> sendTyping(String id) async {
    typingCalls.add(id);
  }

  @override
  Future<ChatConversation> takeConversation(String id) async {
    await _pause();
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404);
    final old = _conversations[idx];
    final taken = ChatConversation(
      id: old.id,
      kind: old.kind,
      title: old.title,
      departmentId: old.departmentId,
      state: 'active',
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      assignee: ChatPerson(id: _viewer.accountId, username: _viewer.username, name: _viewer.displayName),
      destination: old.destination,
      destinationName: old.destinationName,
      offeredTo: old.offeredTo,
      offeredToMe: old.offeredToMe,
      memberCount: old.memberCount,
      role: old.role,
      muted: old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: old.unreadCount,
      lastReadId: old.lastReadId,
      can: const ChatAbilities(
        write: true,
        manage: false,
        take: false,
        decline: false,
        transfer: true,
        close: true,
        reopen: false,
        delete: true,
        leave: false,
      ),
      createdAt: old.createdAt,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _conversations[idx] = taken;
    return taken;
  }

  /// The offer moves on: the viewer no longer reads the chat, as on the server.
  @override
  Future<ChatConversation> declineConversation(String id) async {
    await _pause();
    declineCalls.add(id);
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0 || !_conversations[idx].offeredToMe) {
      throw const ApiException(ApiFailure.refused, status: 409);
    }
    final old = _conversations.removeAt(idx);
    return ChatConversation(
      id: old.id,
      kind: old.kind,
      title: old.title,
      departmentId: old.departmentId,
      state: old.state,
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      destination: old.destination,
      destinationName: old.destinationName,
      offeredToMe: false,
      memberCount: old.memberCount,
      role: old.role,
      muted: old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: old.unreadCount,
      lastReadId: old.lastReadId,
      can: const ChatAbilities(
        write: false,
        manage: false,
        take: false,
        decline: false,
        transfer: false,
        close: false,
        reopen: false,
        delete: false,
        leave: false,
      ),
      createdAt: old.createdAt,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
  }

  @override
  Future<ChatConversation> transferConversation(String id, {String? accountId, Destination? destination}) async {
    await _pause();
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404);
    final old = _conversations[idx];
    final nextPerson = accountId == null ? null : _people.where((p) => p.id == accountId).firstOrNull;
    final updated = ChatConversation(
      id: old.id,
      kind: old.kind,
      title: old.title,
      departmentId: old.departmentId,
      state: destination != null ? 'waiting' : 'active',
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      assignee: nextPerson == null
          ? null
          : ChatPerson(id: nextPerson.id, username: nextPerson.username, name: nextPerson.name),
      destination: destination ?? old.destination,
      destinationName: old.destinationName,
      offeredTo: old.offeredTo,
      offeredToMe: old.offeredToMe,
      memberCount: old.memberCount,
      role: old.role,
      muted: old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: old.unreadCount,
      lastReadId: old.lastReadId,
      can: ChatAbilities(
        write: false,
        manage: false,
        take: destination != null,
        decline: false,
        transfer: true,
        close: true,
        reopen: false,
        delete: true,
        leave: false,
      ),
      createdAt: old.createdAt,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _conversations[idx] = updated;
    return updated;
  }

  @override
  Future<ChatConversationClosed> closeConversation(String id, {String? transcriptTo}) async {
    await _pause();
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404);
    final old = _conversations[idx];
    final now = DateTime.now().toUtc().toIso8601String();
    final closed = ChatConversation(
      id: old.id,
      kind: old.kind,
      title: old.title,
      departmentId: old.departmentId,
      state: 'closed',
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      assignee: old.assignee,
      destination: old.destination,
      destinationName: old.destinationName,
      offeredTo: old.offeredTo,
      offeredToMe: old.offeredToMe,
      memberCount: old.memberCount,
      role: old.role,
      muted: old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: 0,
      lastReadId: old.lastReadId,
      closedAt: now,
      can: const ChatAbilities(
        write: false,
        manage: false,
        take: false,
        decline: false,
        transfer: false,
        close: false,
        reopen: true,
        delete: true,
        leave: false,
      ),
      createdAt: old.createdAt,
      updatedAt: now,
    );
    _conversations[idx] = closed;
    return ChatConversationClosed(
      id: closed.id,
      kind: closed.kind,
      title: closed.title,
      departmentId: closed.departmentId,
      state: closed.state,
      channel: closed.channel,
      channelAddress: closed.channelAddress,
      contact: closed.contact,
      peer: closed.peer,
      assignee: closed.assignee,
      destination: closed.destination,
      destinationName: closed.destinationName,
      offeredTo: closed.offeredTo,
      offeredToMe: closed.offeredToMe,
      memberCount: closed.memberCount,
      role: closed.role,
      muted: closed.muted,
      lastMessage: closed.lastMessage,
      lastMessageAt: closed.lastMessageAt,
      unreadCount: closed.unreadCount,
      lastReadId: closed.lastReadId,
      closedAt: closed.closedAt,
      can: closed.can,
      createdAt: closed.createdAt,
      updatedAt: closed.updatedAt,
      transcriptQueued: transcriptTo != null && transcriptTo.isNotEmpty,
    );
  }

  @override
  Future<ChatConversation> reopenConversation(String id) async {
    await _pause();
    final idx = _conversations.indexWhere((c) => c.id == id);
    if (idx < 0) throw const ApiException(ApiFailure.refused, status: 404);
    final old = _conversations[idx];
    final reopened = ChatConversation(
      id: old.id,
      kind: old.kind,
      title: old.title,
      departmentId: old.departmentId,
      state: 'active',
      channel: old.channel,
      channelAddress: old.channelAddress,
      contact: old.contact,
      peer: old.peer,
      assignee:
          old.assignee ?? ChatPerson(id: _viewer.accountId, username: _viewer.username, name: _viewer.displayName),
      destination: old.destination,
      destinationName: old.destinationName,
      offeredTo: old.offeredTo,
      offeredToMe: old.offeredToMe,
      memberCount: old.memberCount,
      role: old.role,
      muted: old.muted,
      lastMessage: old.lastMessage,
      lastMessageAt: old.lastMessageAt,
      unreadCount: old.unreadCount,
      lastReadId: old.lastReadId,
      can: const ChatAbilities(
        write: true,
        manage: false,
        take: false,
        decline: false,
        transfer: true,
        close: true,
        reopen: false,
        delete: true,
        leave: false,
      ),
      createdAt: old.createdAt,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _conversations[idx] = reopened;
    return reopened;
  }

  @override
  Future<ChatFile> uploadFile(ChatPickedFile file, {void Function(double progress)? onProgress}) async {
    onProgress?.call(0.3);
    await _pause();
    if (failUpload != null) throw failUpload!;
    onProgress?.call(1);
    final id = '${++_nextId}';
    final diskFile = file.path.isNotEmpty ? File(file.path) : null;
    final Uint8List bytes;
    if (diskFile != null && diskFile.existsSync()) {
      final raw = diskFile.readAsBytesSync();
      bytes = file.stripMetadata ? stripPhotoMetadata(raw) : raw;
    } else {
      bytes = Uint8List.fromList(utf8.encode('fake-file-$id'));
    }
    _fileBytes[id] = bytes;
    final uploaded = ChatFile(
      id: id,
      name: file.name,
      mediaType: file.mimeType,
      sizeBytes: diskFile != null && diskFile.existsSync() ? bytes.length : file.sizeBytes,
      url: '/api/chat/files/$id',
    );
    _uploadedFiles[id] = uploaded;
    return uploaded;
  }

  @override
  Future<Uint8List> downloadFile(ChatFile file) async {
    await _pause();
    if (file.sizeBytes > maxDownloadFileBytes) {
      throw const ApiException(
        ApiFailure.refused,
        status: 413,
        code: 'file_too_large',
        message: 'Attachment exceeds maximum allowed size.',
      );
    }
    return _fileBytes[file.id] ?? Uint8List.fromList(utf8.encode('downloaded-${file.name}'));
  }

  @override
  Future<ChatSearchResultPage> searchMessages(String query, {int limit = 20, int offset = 0}) async {
    await _pause();
    final hits = searchCachedMessages(_messages, _conversations, query);
    return ChatSearchResultPage(
      items: hits.skip(offset).take(limit).toList(),
      total: hits.length,
      limit: limit,
      offset: offset,
    );
  }

  @override
  Future<List<ChatPersonResult>> listPeople({String? search, int limit = 100}) async {
    await _pause();
    final q = (search ?? '').trim().toLowerCase();
    await holdPeople[q];
    if (q.isEmpty) return List.unmodifiable(_people.take(limit));
    return List.unmodifiable(
      _people
          .where(
            (p) => p.name.toLowerCase().contains(q) || p.username.toLowerCase().contains(q) || p.extension.contains(q),
          )
          .take(limit),
    );
  }

  @override
  Future<ChatUnread> getUnread() async {
    await _pause();
    var convs = 0;
    var msgs = 0;
    var waiting = 0;
    for (final c in _conversations) {
      if (c.state == 'closed') continue;
      if (c.unreadCount > 0) {
        convs++;
        msgs += c.unreadCount;
      }
      if (c.kind == 'external' && c.state == 'waiting' && c.assignee == null) waiting++;
    }
    return ChatUnread(conversations: convs, messages: msgs, waiting: waiting);
  }

  @override
  Future<ChatPreferences> getPreferences() async {
    await _pause();
    return _preferences;
  }

  @override
  Future<List<ChatQuickReply>> listQuickReplies() async {
    await _pause();
    return List.unmodifiable(_quickReplies);
  }

  @override
  Future<List<ChatSMSNumber>> listSmsNumbers() async {
    await _pause();
    return List.unmodifiable(_smsNumbers);
  }

  @override
  Future<List<PresenceEntry>> listPresence() async {
    await _pause();
    return List.unmodifiable(_presence);
  }

  @override
  Stream<LiveMessage> get liveMessages => _liveMessages.stream;

  @override
  Stream<LiveConnection> get liveStates => _liveStates.stream;

  bool liveRunning = false;

  @override
  void startLive() {
    liveRunning = true;
    emitConnection(const LiveConnection(LiveStatus.open));
  }

  @override
  void reconnectLive() {
    liveRunning = true;
    emitConnection(const LiveConnection(LiveStatus.open));
  }

  @override
  Future<void> stopLive() async {
    liveRunning = false;
    emitConnection(const LiveConnection(LiveStatus.stopped));
  }

  @override
  Future<void> dispose() async {
    liveRunning = false;
    await _liveMessages.close();
    await _liveStates.close();
  }
}
