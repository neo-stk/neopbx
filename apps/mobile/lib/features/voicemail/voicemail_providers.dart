import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../calls/call_providers.dart';
import '../calls/telecom_voicemail_audio_platform.dart';
import '../desktop/desktop_audio_channel.dart';
import 'voicemail_audio_platform.dart';
import 'voicemail_models.dart';
import 'voicemail_player.dart';
import 'voicemail_recorder.dart';
import 'voicemail_repository.dart';

/// Current time provider so tests and goldens render deterministic dates.
final voicemailClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// How long a deleted message waits before being removed on the server.
final voicemailDeleteUndoDurationProvider = Provider<Duration>((ref) => const Duration(seconds: 5));

/// Audio route and proximity sensor seam backed by `packages/telecom` (#716).
final voicemailAudioPlatformProvider = Provider<VoicemailAudioPlatform>((ref) {
  final platform = TelecomVoicemailAudioPlatform(ref.watch(telecomProvider));
  ref.onDispose(() => unawaited(platform.dispose()));
  return platform;
});

/// Shared voicemail & greeting audio player.
final voicemailPlayerProvider = Provider<VoicemailAudioPlayer>((ref) {
  final player = NativeVoicemailPlayer(
    ref.watch(voicemailAudioPlatformProvider),
    channel: isDesktopPlatform ? DesktopAudioChannel('org.neopbx.app/voicemail_audio') : null,
  );
  ref.listen(activeSystemProvider.select((s) => (s?.id, s?.signedIn, s?.username)), (prev, next) {
    if (prev != null && prev != next) {
      unawaited(player.stop());
    }
  });
  ref.onDispose(() => unawaited(player.dispose()));
  return player;
});

/// Reactive playback state stream for player controls.
final voicemailPlaybackProvider = StreamProvider<VoicemailPlaybackState>((ref) async* {
  final player = ref.watch(voicemailPlayerProvider);
  yield player.current;
  yield* player.states;
});

/// Microphone recorder for voicemail greetings.
final voicemailRecorderProvider = Provider<VoicemailGreetingRecorder>((ref) {
  final recorder = RecordVoicemailGreetingRecorder();
  ref.onDispose(() => unawaited(recorder.dispose()));
  return recorder;
});

/// Voicemail repository bound to the active phone system's session.
final voicemailRepositoryProvider = Provider<VoicemailRepository>((ref) {
  final activeId = ref.watch(activeSystemProvider.select((s) => (s != null && s.signedIn) ? s.id : null));
  if (activeId == null) return FakeVoicemailRepository.empty();
  final asyncConnection = ref.watch(connectionProvider(activeId));
  final connection = asyncConnection.isLoading || asyncConnection.hasError ? null : asyncConnection.value;
  if (connection == null) return FakeVoicemailRepository.empty();
  final repo = ServerVoicemailRepository(
    connection,
    // Only this connection's session: a newer sign-in to the system stays.
    onSignedOut: () => unawaited(
      ref
          .read(phoneSystemsProvider.notifier)
          .markSignedOut(
            activeId,
            session: connection.appSessionId == null ? null : (sessionId: connection.appSessionId!, keyId: ''),
          ),
    ),
  );
  ref.onDispose(() => unawaited(repo.dispose()));
  return repo;
});

/// The voicemail routes of one phone system, also while another one is active; null until
/// its connection is made.
final systemVoicemailRepositoryProvider = Provider.autoDispose.family<VoicemailRepository?, String>((ref, systemId) {
  final connection = ref.watch(connectionProvider(systemId)).value;
  if (connection == null) return null;
  final repo = ServerVoicemailRepository(connection);
  ref.onDispose(() => unawaited(repo.dispose()));
  return repo;
});

/// A message hidden from the list while the user can still tap Undo.
@immutable
class PendingVoicemailDelete {
  const PendingVoicemailDelete({required this.message, required this.index});

  final VoicemailEntry message;
  final int index;
}

/// Complete state of the voicemail tab.
@immutable
class VoicemailState {
  const VoicemailState({
    required this.boxes,
    required this.access,
    this.selectedBoxId,
    this.filter = VoicemailFilter.all,
    this.messages = const [],
    this.totalMessages = 0,
    this.loadingMessages = false,
    this.loadingMore = false,
    this.messagesError,
    this.expandedMessageId,
    this.transcripts = const {},
    this.pendingDelete,
    this.notice,
  });

  final List<VoicemailBox> boxes;
  final VoicemailAccess access;
  final String? selectedBoxId;
  final VoicemailFilter filter;
  final List<VoicemailEntry> messages;
  final int totalMessages;
  final bool loadingMessages;
  final bool loadingMore;
  final Object? messagesError;
  final String? expandedMessageId;
  final Map<String, AsyncValue<VoicemailTranscript?>> transcripts;
  final PendingVoicemailDelete? pendingDelete;
  final String? notice;

  VoicemailBox? get selectedBox {
    if (boxes.isEmpty) return null;
    if (selectedBoxId != null) {
      final found = boxes.where((b) => b.id == selectedBoxId).firstOrNull;
      if (found != null) return found;
    }
    return boxes.where((b) => b.own).firstOrNull ?? boxes.first;
  }

  /// Total new messages across every mailbox the person may hear.
  int get totalNewMessages => boxes.fold<int>(0, (sum, box) => sum + box.newMessages);

  bool get hasMoreMessages => messages.length < totalMessages;

  VoicemailEntry? get expandedMessage =>
      expandedMessageId == null ? null : messages.where((m) => m.id == expandedMessageId).firstOrNull;

  VoicemailState copyWith({
    List<VoicemailBox>? boxes,
    VoicemailAccess? access,
    String? selectedBoxId,
    VoicemailFilter? filter,
    List<VoicemailEntry>? messages,
    int? totalMessages,
    bool? loadingMessages,
    bool? loadingMore,
    Object? messagesError,
    bool clearMessagesError = false,
    String? expandedMessageId,
    bool clearExpanded = false,
    Map<String, AsyncValue<VoicemailTranscript?>>? transcripts,
    PendingVoicemailDelete? pendingDelete,
    bool clearPendingDelete = false,
    String? notice,
    bool clearNotice = false,
  }) => VoicemailState(
    boxes: boxes ?? this.boxes,
    access: access ?? this.access,
    selectedBoxId: selectedBoxId ?? this.selectedBoxId,
    filter: filter ?? this.filter,
    messages: messages ?? this.messages,
    totalMessages: totalMessages ?? this.totalMessages,
    loadingMessages: loadingMessages ?? this.loadingMessages,
    loadingMore: loadingMore ?? this.loadingMore,
    messagesError: clearMessagesError ? null : (messagesError ?? this.messagesError),
    expandedMessageId: clearExpanded ? null : (expandedMessageId ?? this.expandedMessageId),
    transcripts: transcripts ?? this.transcripts,
    pendingDelete: clearPendingDelete ? null : (pendingDelete ?? this.pendingDelete),
    notice: clearNotice ? null : (notice ?? this.notice),
  );
}

/// Manages mailboxes, messages, playback integration, delete-with-undo, and
/// live event refreshes.
final voicemailControllerProvider = AsyncNotifierProvider<VoicemailController, VoicemailState>(VoicemailController.new);

/// Live unread count across all reachable mailboxes for the tab bar badge.
final voicemailUnreadCountProvider = Provider<int>((ref) {
  final asyncState = ref.watch(voicemailControllerProvider);
  if (asyncState.isLoading || asyncState.hasError) return 0;
  return asyncState.value?.totalNewMessages ?? 0;
});

class VoicemailController extends AsyncNotifier<VoicemailState> {
  static const _pageSize = 50;

  StreamSubscription<void>? _liveSub;
  Timer? _deleteTimer;
  Timer? _transcriptPollTimer;
  int _loadGeneration = 0;

  /// The lists a refresh put in place of another.
  int _refreshed = 0;
  String? _loadingAudioKey;

  VoicemailRepository get _repo => ref.read(voicemailRepositoryProvider);
  VoicemailAudioPlayer get _player => ref.read(voicemailPlayerProvider);

  @override
  Future<VoicemailState> build() async {
    final repo = ref.watch(voicemailRepositoryProvider);
    ref.onDispose(_cleanup);

    // Pause voicemail playback whenever a phone call becomes active.
    ref.listen(currentCallProvider, (_, next) {
      if (next.value != null && _player.current.isPlaying) {
        unawaited(_player.pause());
      }
    });

    // Wipe private audio from RAM when switching phone systems or signing out.
    ref.listen(activeSystemProvider, (prev, next) {
      if (prev?.id != next?.id || (prev?.signedIn ?? false) != (next?.signedIn ?? false)) {
        unawaited(_player.stop());
      }
    });

    final gen = ++_loadGeneration;
    await _liveSub?.cancel();
    _liveSub = repo.liveChanges().listen((_) => unawaited(refresh()));

    final results = await Future.wait<Object?>([repo.loadAccess(), repo.listMyBoxes()]);
    final access = results[0]! as VoicemailAccess;
    final boxes = results[1]! as List<VoicemailBox>;

    final initialBox = boxes.where((b) => b.own).firstOrNull ?? boxes.firstOrNull;
    if (initialBox == null) {
      return VoicemailState(boxes: boxes, access: access);
    }

    final page = await repo.listMessages(initialBox.id, limit: _pageSize, offset: 0);
    if (gen != _loadGeneration) {
      await _liveSub?.cancel();
      _liveSub = null;
    }
    return VoicemailState(
      boxes: boxes,
      access: access,
      selectedBoxId: initialBox.id,
      messages: page.items,
      totalMessages: page.total,
    );
  }

  void _cleanup() {
    _loadGeneration++;
    _loadingAudioKey = null;
    unawaited(_liveSub?.cancel());
    _liveSub = null;
    _deleteTimer?.cancel();
    _deleteTimer = null;
    _transcriptPollTimer?.cancel();
    _transcriptPollTimer = null;
  }

  /// Reloads boxes and the current box's messages from the server.
  Future<void> refresh() async {
    final current = state.value;
    if (current == null) {
      ref.invalidateSelf();
      return;
    }
    final gen = ++_loadGeneration;
    // A message deleted or taken back meanwhile: what was read counts it wrong
    bool deletionChanged() => !identical(state.value?.pendingDelete, current.pendingDelete);
    try {
      final boxes = await _repo.listMyBoxes();
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      if (deletionChanged()) return await refresh();
      final selected =
          boxes.where((b) => b.id == current.selectedBoxId).firstOrNull ??
          boxes.where((b) => b.own).firstOrNull ??
          boxes.firstOrNull;
      if (selected == null) {
        state = AsyncData(
          current.copyWith(
            boxes: boxes,
            messages: const [],
            totalMessages: 0,
            loadingMore: false,
            clearExpanded: true,
            clearMessagesError: true,
          ),
        );
        return;
      }
      final page = await _repo.listMessages(selected.id, filter: current.filter, limit: _pageSize, offset: 0);
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      if (deletionChanged()) return await refresh();
      final pending = current.pendingDelete?.message;
      final pendingId = pending?.id;
      final visible = pendingId == null ? page.items : page.items.where((m) => m.id != pendingId).toList();
      // A next page asked for meanwhile goes on after the list this replaces
      _refreshed++;
      final latest = state.value ?? current;
      final keepExpanded = latest.expandedMessageId != null && visible.any((m) => m.id == latest.expandedMessageId);
      state = AsyncData(
        latest.copyWith(
          // The server still counts the message that waits for Undo
          boxes: pending == null
              ? boxes
              : _adjustBoxCount(boxes, pending.boxId, newDelta: pending.heard ? 0 : -1, totalDelta: -1),
          selectedBoxId: selected.id,
          messages: visible,
          totalMessages: pendingId == null ? page.total : (page.total - (page.items.length - visible.length)),
          loadingMessages: false,
          loadingMore: false,
          clearMessagesError: true,
          expandedMessageId: keepExpanded ? latest.expandedMessageId : null,
          clearExpanded: !keepExpanded,
        ),
      );
    } on Object catch (e) {
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      if (deletionChanged()) return await refresh();
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(loadingMessages: false, loadingMore: false, messagesError: e));
    }
  }

  /// Switches the active mailbox and loads its messages.
  Future<void> selectBox(String boxId) async {
    final before = state.value;
    if (before == null || before.selectedBox?.id == boxId) return;
    await commitPendingDelete();
    if (!ref.mounted) return;
    await _player.stop();
    if (!ref.mounted) return;
    _transcriptPollTimer?.cancel();
    final current = state.value;
    if (current == null) return;
    final gen = ++_loadGeneration;
    state = AsyncData(
      current.copyWith(
        selectedBoxId: boxId,
        messages: const [],
        totalMessages: 0,
        loadingMessages: true,
        loadingMore: false,
        clearExpanded: true,
        clearPendingDelete: true,
        clearMessagesError: true,
        clearNotice: true,
      ),
    );
    try {
      final page = await _repo.listMessages(boxId, filter: current.filter, limit: _pageSize, offset: 0);
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      final latest = state.value ?? current;
      state = AsyncData(
        latest.copyWith(
          messages: page.items,
          totalMessages: page.total,
          loadingMessages: false,
          clearMessagesError: true,
        ),
      );
    } on Object catch (e) {
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(loadingMessages: false, messagesError: e));
    }
  }

  /// Changes the All / New / Heard filter.
  Future<void> setFilter(VoicemailFilter filter) async {
    final before = state.value;
    if (before == null || before.selectedBox == null || before.filter == filter) return;
    await commitPendingDelete();
    if (!ref.mounted) return;
    final current = state.value;
    final box = current?.selectedBox;
    if (current == null || box == null || current.filter == filter) return;
    final previousFilter = current.filter;
    final gen = ++_loadGeneration;
    state = AsyncData(
      current.copyWith(
        filter: filter,
        loadingMessages: true,
        loadingMore: false,
        clearMessagesError: true,
        clearNotice: true,
      ),
    );
    try {
      final page = await _repo.listMessages(box.id, filter: filter, limit: _pageSize, offset: 0);
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      final latest = state.value ?? current;
      final pendingId = latest.pendingDelete?.message.id;
      final visible = pendingId == null ? page.items : page.items.where((m) => m.id != pendingId).toList();
      final keepExpanded = latest.expandedMessageId != null && visible.any((m) => m.id == latest.expandedMessageId);
      state = AsyncData(
        latest.copyWith(
          messages: visible,
          totalMessages: pendingId == null ? page.total : (page.total - (page.items.length - visible.length)),
          loadingMessages: false,
          clearMessagesError: true,
          expandedMessageId: keepExpanded ? latest.expandedMessageId : null,
          clearExpanded: !keepExpanded,
        ),
      );
    } on Object catch (e) {
      if (!ref.mounted) return;
      if (gen != _loadGeneration) return;
      final latest = state.value ?? current;
      state = AsyncData(
        latest.copyWith(
          filter: latest.messages.isNotEmpty ? previousFilter : filter,
          loadingMessages: false,
          messagesError: e,
        ),
      );
    }
  }

  /// Loads the next page of messages for the active box.
  Future<void> loadMore() async {
    final current = state.value;
    final box = current?.selectedBox;
    if (current == null || box == null || !current.hasMoreMessages) return;
    if (current.loadingMessages || current.loadingMore) return;
    final (gen, refreshed) = (_loadGeneration, _refreshed);
    bool stale() => !ref.mounted || gen != _loadGeneration || refreshed != _refreshed;
    state = AsyncData(current.copyWith(loadingMore: true));
    try {
      final page = await _repo.listMessages(
        box.id,
        filter: current.filter,
        limit: _pageSize,
        offset: current.messages.length,
      );
      if (stale()) return;
      final latest = state.value ?? current;
      final existingIds = {for (final m in latest.messages) m.id};
      final added = page.items.where((m) => existingIds.add(m.id)).toList();
      state = AsyncData(
        latest.copyWith(messages: [...latest.messages, ...added], totalMessages: page.total, loadingMore: false),
      );
    } on Object {
      if (stale()) return;
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(loadingMore: false));
    }
  }

  /// Toggles expansion of [messageId] (phone) or selects it (tablet).
  void toggleExpanded(String messageId, {bool allowCollapse = true}) {
    final current = state.value;
    if (current == null) return;
    final nextId = allowCollapse && current.expandedMessageId == messageId ? null : messageId;
    if (nextId == null) {
      _transcriptPollTimer?.cancel();
      if (_player.current.sourceKey == 'msg:$messageId') {
        unawaited(_player.stop());
      }
      state = AsyncData(current.copyWith(clearExpanded: true));
      return;
    }
    state = AsyncData(current.copyWith(expandedMessageId: nextId, clearNotice: true));
    unawaited(loadTranscript(nextId));
  }

  /// Loads the speech transcript & summary for [messageId] when available.
  Future<void> loadTranscript(String messageId) async {
    final current = state.value;
    if (current == null) return;
    _transcriptPollTimer?.cancel();
    final message = current.messages.where((m) => m.id == messageId).firstOrNull;
    if (message != null && current.transcripts[messageId] == null) {
      final map = Map<String, AsyncValue<VoicemailTranscript?>>.from(current.transcripts);
      map[messageId] = const AsyncLoading();
      state = AsyncData(current.copyWith(transcripts: map));
    }
    try {
      final result = await _repo.getTranscript(messageId);
      if (!ref.mounted) return;
      final latest = state.value;
      if (latest == null) return;
      final map = Map<String, AsyncValue<VoicemailTranscript?>>.from(latest.transcripts);
      map[messageId] = AsyncData(result);
      var messages = latest.messages;
      if (result != null && result.text.isNotEmpty) {
        messages = [
          for (final m in messages)
            if (m.id == messageId) m.copyWith(transcript: result.text, transcriptStatus: result.state) else m,
        ];
      }
      state = AsyncData(latest.copyWith(messages: messages, transcripts: map));
      if (result != null &&
          (result.state == 'pending' || result.summaryState == 'pending') &&
          latest.expandedMessageId == messageId) {
        _transcriptPollTimer = Timer(const Duration(seconds: 3), () => unawaited(loadTranscript(messageId)));
      }
    } on Object {
      // Speech may be off or unreachable; fall back cleanly to message.transcript.
      final latest = state.value;
      if (latest == null) return;
      final map = Map<String, AsyncValue<VoicemailTranscript?>>.from(latest.transcripts);
      final fallback = latest.messages.where((m) => m.id == messageId).firstOrNull;
      map[messageId] = AsyncData(
        fallback == null ? null : VoicemailTranscript(state: fallback.transcriptStatus, text: fallback.transcript),
      );
      state = AsyncData(latest.copyWith(transcripts: map));
    }
  }

  /// Requests (or retries) server transcription for [messageId].
  Future<void> requestTranscript(String messageId) async {
    final current = state.value;
    if (current == null) return;
    try {
      final result = await _repo.requestTranscript(messageId);
      if (!ref.mounted) return;
      final latest = state.value;
      if (latest == null) return;
      final map = Map<String, AsyncValue<VoicemailTranscript?>>.from(latest.transcripts);
      map[messageId] = AsyncData(result);
      state = AsyncData(latest.copyWith(transcripts: map, clearNotice: true));
      if (result.state == 'pending' && latest.expandedMessageId == messageId) {
        _transcriptPollTimer?.cancel();
        _transcriptPollTimer = Timer(const Duration(seconds: 3), () => unawaited(loadTranscript(messageId)));
      }
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      setNotice(e.message.isNotEmpty ? e.message : null);
    }
  }

  /// Plays or pauses [message]. Playing a new message marks it heard.
  Future<void> togglePlayMessage(VoicemailEntry message) async {
    final key = 'msg:${message.id}';
    final playback = _player.current;
    if (playback.sourceKey == key) {
      if (playback.isPlaying) {
        await _player.pause();
      } else {
        await _player.play();
      }
      return;
    }
    if (_loadingAudioKey == key) return;
    final repo = _repo;
    final gen = _loadGeneration;
    final boxId = state.value?.selectedBox?.id;
    _loadingAudioKey = key;
    Uint8List? bytes;
    try {
      bytes = await repo.downloadMessageAudio(message.id);
      if (!ref.mounted) return;
      if (gen != _loadGeneration || !identical(repo, _repo) || state.value?.selectedBox?.id != boxId) {
        return;
      }
      await _player.loadBytes(key, bytes, fallbackDuration: message.duration);
      if (!ref.mounted) return;
      await _player.play();
      if (!ref.mounted) return;
      if (!message.heard) {
        unawaited(markHeard(message.id, heard: true));
      }
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      if (gen == _loadGeneration) {
        setNotice(e.message.isNotEmpty ? e.message : null);
      }
    } on Object {
      // Player state captures playback errors.
    } finally {
      if (bytes != null && bytes.isNotEmpty) {
        bytes.fillRange(0, bytes.length, 0);
      }
      if (_loadingAudioKey == key) {
        _loadingAudioKey = null;
      }
    }
  }

  /// Marks [messageId] heard or new and keeps mailbox badge counts in sync.
  Future<void> markHeard(String messageId, {required bool heard}) async {
    final current = state.value;
    if (current == null) return;
    final idx = current.messages.indexWhere((m) => m.id == messageId);
    if (idx < 0) return;
    final original = current.messages[idx];
    if (original.heard == heard) return;

    final optimistic = original.copyWith(heard: heard, clearHeardAt: !heard);
    final updatedMessages = [
      for (final m in current.messages)
        if (m.id == messageId) optimistic else m,
    ];
    final delta = heard ? -1 : 1;
    final updatedBoxes = _adjustBoxCount(current.boxes, original.boxId, newDelta: delta);
    state = AsyncData(current.copyWith(boxes: updatedBoxes, messages: updatedMessages, clearNotice: true));

    try {
      final saved = await _repo.markHeard(messageId, heard: heard);
      if (!ref.mounted) return;
      final latest = state.value;
      if (latest == null) return;
      final list = [
        for (final m in latest.messages)
          if (m.id == messageId) saved else m,
      ];
      state = AsyncData(latest.copyWith(messages: list));
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      // Revert optimistic update on refusal.
      final latest = state.value;
      if (latest == null) return;
      final reverted = [
        for (final m in latest.messages)
          if (m.id == messageId) original else m,
      ];
      state = AsyncData(
        latest.copyWith(
          boxes: _adjustBoxCount(latest.boxes, original.boxId, newDelta: -delta),
          messages: reverted,
          notice: e.message.isNotEmpty ? e.message : null,
        ),
      );
    }
  }

  /// Hides [message] with an undo window before deleting it permanently on the server.
  Future<void> deleteWithUndo(VoicemailEntry message) async {
    final current = state.value;
    if (current == null) return;
    final index = current.messages.indexWhere((m) => m.id == message.id);
    if (index < 0) return;

    _deleteTimer?.cancel();
    _deleteTimer = null;
    final previousPending = current.pendingDelete;
    final repo = _repo;

    final remaining = [...current.messages]..removeAt(index);
    final boxes = _adjustBoxCount(current.boxes, message.boxId, newDelta: message.heard ? 0 : -1, totalDelta: -1);
    state = AsyncData(
      current.copyWith(
        boxes: boxes,
        messages: remaining,
        totalMessages: (current.totalMessages - 1).clamp(0, 1 << 30),
        clearExpanded: current.expandedMessageId == message.id,
        pendingDelete: PendingVoicemailDelete(message: message, index: index),
        clearNotice: true,
      ),
    );

    _deleteTimer = Timer(ref.read(voicemailDeleteUndoDurationProvider), () => unawaited(commitPendingDelete()));

    if (_player.current.sourceKey == 'msg:${message.id}') {
      await _player.stop();
    }
    if (previousPending != null) {
      await _executeDelete(previousPending, repo);
    }
  }

  /// Cancels the pending delete and restores the message to its original position.
  void undoDelete() {
    _deleteTimer?.cancel();
    _deleteTimer = null;
    final current = state.value;
    final pending = current?.pendingDelete;
    if (current == null || pending == null) return;

    final restored = [...current.messages];
    final insertAt = pending.index.clamp(0, restored.length);
    restored.insert(insertAt, pending.message);
    final boxes = _adjustBoxCount(
      current.boxes,
      pending.message.boxId,
      newDelta: pending.message.heard ? 0 : 1,
      totalDelta: 1,
    );
    state = AsyncData(
      current.copyWith(
        boxes: boxes,
        messages: restored,
        totalMessages: current.totalMessages + 1,
        clearPendingDelete: true,
      ),
    );
  }

  /// Executes the pending server deletion immediately.
  Future<void> commitPendingDelete() async {
    _deleteTimer?.cancel();
    _deleteTimer = null;
    final current = state.value;
    final pending = current?.pendingDelete;
    if (current == null || pending == null) return;

    final repo = _repo;
    state = AsyncData(current.copyWith(clearPendingDelete: true));
    await _executeDelete(pending, repo);
  }

  Future<void> _executeDelete(PendingVoicemailDelete pending, VoicemailRepository repo) async {
    try {
      await repo.deleteMessage(pending.message.id);
    } on Object catch (e) {
      if (!ref.mounted) return;
      if (!identical(repo, _repo)) return;
      // Restore message if the server refused or failed to delete it.
      final latest = state.value;
      if (latest == null) return;
      final sameBox = latest.selectedBox?.id == pending.message.boxId;
      final restored = [...latest.messages];
      var total = latest.totalMessages;
      if (sameBox && !restored.any((m) => m.id == pending.message.id)) {
        final insertAt = pending.index.clamp(0, restored.length);
        restored.insert(insertAt, pending.message);
        total += 1;
      }
      final boxes = _adjustBoxCount(
        latest.boxes,
        pending.message.boxId,
        newDelta: pending.message.heard ? 0 : 1,
        totalDelta: 1,
      );
      final msg = e is ApiException && e.message.isNotEmpty ? e.message : null;
      state = AsyncData(latest.copyWith(boxes: boxes, messages: restored, totalMessages: total, notice: msg));
    }
  }

  /// Forwards a copy of [message] to [targetBoxId].
  Future<void> forwardMessage(VoicemailEntry message, String targetBoxId) async {
    await _repo.forwardMessage(message.id, targetBoxId);
    if (!ref.mounted) return;
    final current = state.value;
    if (current != null) {
      // If forwarded to one of the user's own boxes, refresh counts.
      if (current.boxes.any((b) => b.id == targetBoxId)) {
        unawaited(refresh());
      }
    }
  }

  /// Resolves forward target mailboxes for [boxId].
  Future<List<VoicemailForwardTarget>> forwardTargets(String boxId) {
    final boxes = state.value?.boxes ?? const <VoicemailBox>[];
    return _repo.listForwardTargets(boxId, boxes);
  }

  /// Opens a direct chat with the colleague who left [message].
  Future<String?> openColleagueChat(VoicemailEntry message) => _repo.openColleagueChat(message);

  /// Updates the cached box after greetings or mailbox settings change.
  void applyUpdatedBox(VoicemailBox updated) {
    // A save that ends after the voicemail went away (signed out, closed).
    if (!ref.mounted) return;
    final current = state.value;
    if (current == null) return;
    final boxes = [
      for (final b in current.boxes)
        if (b.id == updated.id)
          // Preserve ownership flag from my-boxes.
          VoicemailBox(
            id: updated.id,
            kind: updated.kind,
            departmentId: updated.departmentId,
            extensionId: updated.extensionId,
            number: updated.number,
            name: updated.name,
            own: b.own,
            enabled: updated.enabled,
            takeUnanswered: updated.takeUnanswered,
            pinSet: updated.pinSet,
            lockedUntil: updated.lockedUntil,
            skipPinOwnDevice: updated.skipPinOwnDevice,
            playCallerId: updated.playCallerId,
            playReceivedAt: updated.playReceivedAt,
            language: updated.language,
            temporaryGreeting: updated.temporaryGreeting,
            temporaryUntil: updated.temporaryUntil,
            delivery: updated.delivery,
            mailAddress: updated.mailAddress,
            newMessages: updated.newMessages,
            totalMessages: updated.totalMessages,
            sizeBytes: updated.sizeBytes,
            greetings: updated.greetings,
            updatedAt: updated.updatedAt,
          )
        else
          b,
    ];
    state = AsyncData(current.copyWith(boxes: boxes));
  }

  /// Switches the temporary greeting on or off for [boxId].
  Future<VoicemailBox> setTemporaryGreeting(String boxId, {required bool enabled}) async {
    final saved = await _repo.updateBox(boxId, VoicemailBoxPatch(temporaryGreeting: enabled));
    applyUpdatedBox(saved);
    return saved;
  }

  /// Saves self-service mailbox settings for [boxId].
  ///
  /// With [version] (the settings' `updated_at` as loaded), a save on settings
  /// someone changed since is refused with 412 `changed_meanwhile` (#2440).
  Future<VoicemailBox> saveBoxSettings(String boxId, VoicemailBoxPatch patch, {String? version}) async {
    final saved = await _repo.updateBox(boxId, patch, version: version);
    applyUpdatedBox(saved);
    return saved;
  }

  /// Saves a new dial-in PIN for [boxId].
  Future<VoicemailBox> setPin(String boxId, String pin) async {
    final saved = await _repo.setPin(boxId, pin);
    applyUpdatedBox(saved);
    return saved;
  }

  /// Ends a PIN lockout on [boxId].
  Future<VoicemailBox> unlockBox(String boxId) async {
    final saved = await _repo.unlockBox(boxId);
    applyUpdatedBox(saved);
    return saved;
  }

  void setNotice(String? message) {
    if (!ref.mounted) return;
    final current = state.value;
    if (current == null) return;
    state = AsyncData(message == null ? current.copyWith(clearNotice: true) : current.copyWith(notice: message));
  }

  List<VoicemailBox> _adjustBoxCount(List<VoicemailBox> boxes, String boxId, {int newDelta = 0, int totalDelta = 0}) =>
      [
        for (final b in boxes)
          if (b.id == boxId)
            b.copyWith(
              newMessages: (b.newMessages + newDelta).clamp(0, 1 << 30),
              totalMessages: (b.totalMessages + totalDelta).clamp(0, 1 << 30),
            )
          else
            b,
      ];
}

/// Manages the greetings of one mailbox.
final voicemailGreetingsProvider =
    AsyncNotifierProvider.family<VoicemailGreetingsController, List<VoicemailGreetingItem>, String>(
      VoicemailGreetingsController.new,
    );

class VoicemailGreetingsController extends AsyncNotifier<List<VoicemailGreetingItem>> {
  VoicemailGreetingsController(this.boxId);

  final String boxId;
  String? _loadingKey;

  VoicemailRepository get _repo => ref.read(voicemailRepositoryProvider);

  @override
  Future<List<VoicemailGreetingItem>> build() {
    final repo = ref.watch(voicemailRepositoryProvider);
    ref.onDispose(() => _loadingKey = null);
    return repo.listGreetings(boxId);
  }

  Future<void> refresh() async {
    state = const AsyncLoading();
    state = await AsyncValue.guard(() => _repo.listGreetings(boxId));
  }

  Future<void> upload(VoicemailGreetingKind kind, Uint8List wavBytes) async {
    final saved = await _repo.uploadGreeting(boxId, kind, wavBytes);
    final current = state.value ?? const <VoicemailGreetingItem>[];
    final next = [...current.where((g) => g.kind != kind), saved];
    state = AsyncData(next);
    final box = ref.read(voicemailControllerProvider).value?.boxes.where((b) => b.id == boxId).firstOrNull;
    if (box != null && !box.greetings.contains(kind)) {
      ref.read(voicemailControllerProvider.notifier).applyUpdatedBox(box.copyWith(greetings: [...box.greetings, kind]));
    }
  }

  Future<void> delete(VoicemailGreetingKind kind) async {
    final player = ref.read(voicemailPlayerProvider);
    if (player.current.sourceKey == greetingSourceKey(boxId, kind)) {
      await player.stop();
    }
    await _repo.deleteGreeting(boxId, kind);
    final current = state.value ?? const <VoicemailGreetingItem>[];
    state = AsyncData(current.where((g) => g.kind != kind).toList());
    final box = ref.read(voicemailControllerProvider).value?.boxes.where((b) => b.id == boxId).firstOrNull;
    if (box != null) {
      ref
          .read(voicemailControllerProvider.notifier)
          .applyUpdatedBox(
            box.copyWith(
              greetings: box.greetings.where((g) => g != kind).toList(),
              temporaryGreeting: kind == VoicemailGreetingKind.temporary ? false : null,
            ),
          );
    }
  }

  /// Plays or pauses the recorded greeting of [kind] for this box.
  Future<void> togglePlay(VoicemailGreetingKind kind, {Duration? fallbackDuration}) async {
    final player = ref.read(voicemailPlayerProvider);
    final key = greetingSourceKey(boxId, kind);
    if (player.current.sourceKey == key) {
      if (player.current.isPlaying) {
        await player.pause();
      } else {
        await player.play();
      }
      return;
    }
    if (_loadingKey == key) return;
    final repo = _repo;
    _loadingKey = key;
    Uint8List? bytes;
    try {
      bytes = await repo.downloadGreetingAudio(boxId, kind);
      if (!identical(repo, _repo)) return;
      await player.loadBytes(key, bytes, fallbackDuration: fallbackDuration);
      await player.play();
    } finally {
      if (bytes != null && bytes.isNotEmpty) {
        bytes.fillRange(0, bytes.length, 0);
      }
      if (_loadingKey == key) {
        _loadingKey = null;
      }
    }
  }
}

String greetingSourceKey(String boxId, VoicemailGreetingKind kind) => 'greeting:$boxId:${kind.wire}';
