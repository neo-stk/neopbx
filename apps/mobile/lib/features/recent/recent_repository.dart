import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/phone_systems/connection.dart';
import '../dialpad/number_format.dart';
import '../recordings/recordings_repository.dart' show MissingSide;
import '../team/team_repository.dart' show loadAllPresence;
import 'recent_models.dart';

/// Loads the person's recent calls, call details, recordings and transcripts.
abstract interface class RecentRepository {
  Future<RecentCallsPage> listCalls({int limit = 30, int offset = 0});

  Future<RecentCallDetail> getCallDetail(String callId);

  Future<RecordingAudioData> fetchRecordingAudio(String recordingId);

  Future<RecordingTranscript> requestTranscription(String recordingId);
}

/// Server-backed [RecentRepository].
class ServerRecentRepository implements RecentRepository {
  ServerRecentRepository({required this.connection, this.ownExtensionNumber});

  final ServerConnection? connection;
  final String? ownExtensionNumber;

  String? _ownExtId;
  bool _profileLoaded = false;
  Map<String, String>? _trunkNames;
  Map<String, String>? _deviceNames;
  Map<String, String>? _queueNames;
  Map<String, String>? _extNumbers;

  Future<String> _resolveOwnExtensionId(NeoPbxApi api) async {
    if (_profileLoaded) return _ownExtId ?? '';
    final profile = await api.getWebCallerProfile();
    _ownExtId = profile.extension?.id ?? '';
    _profileLoaded = true;
    return _ownExtId!;
  }

  Future<void> _ensureLookupTables(NeoPbxApi api) async {
    if (_trunkNames != null && _deviceNames != null && _queueNames != null && _extNumbers != null) return;
    final futures = await Future.wait<void>([
      _loadFilters(api),
      _loadDevices(api),
      _loadQueues(api),
      _loadPresenceNumbers(api),
    ]);
    assert(futures.length == 4);
  }

  Future<void> _loadFilters(NeoPbxApi api) async {
    if (_trunkNames != null) return;
    try {
      final filters = await api.callFilters();
      _trunkNames = {for (final t in filters.trunks) t.id: t.name};
      _extNumbers ??= {};
      for (final e in filters.extensions) {
        if (e.number.isNotEmpty) _extNumbers![e.id] = e.number;
      }
    } on Object {
      _trunkNames = const {};
    }
  }

  Future<void> _loadDevices(NeoPbxApi api) async {
    if (_deviceNames != null) return;
    try {
      final overview = await api.getOverview();
      _deviceNames = {for (final d in overview.devices ?? const <OverviewDevice>[]) d.id: d.name};
    } on Object {
      _deviceNames = const {};
    }
  }

  Future<void> _loadQueues(NeoPbxApi api) async {
    if (_queueNames != null) return;
    try {
      final queues = await api.listMyQueues(limit: 200);
      _queueNames = {for (final q in queues.items) q.queueId: q.name};
    } on Object {
      _queueNames = const {};
    }
  }

  Future<void> _loadPresenceNumbers(NeoPbxApi api) async {
    if (_extNumbers != null && _extNumbers!.isNotEmpty) return;
    try {
      final presence = await loadAllPresence(api);
      _extNumbers = {...?_extNumbers, for (final p in presence) p.extensionId: p.number};
    } on Object {
      _extNumbers ??= {};
    }
  }

  @override
  Future<RecentCallsPage> listCalls({int limit = 30, int offset = 0}) async {
    final conn = connection;
    if (conn == null) return const RecentCallsPage(items: [], total: 0, offset: 0);
    final api = conn.api;
    final ownExtId = await _resolveOwnExtensionId(api);
    if (ownExtId.isEmpty) {
      return const RecentCallsPage(items: [], total: 0, offset: 0, noExtension: true);
    }
    await _ensureLookupTables(api);
    // The answer as it came, so members the typed client does not know yet
    // (`missed_as_fax`) are read too.
    final raw = await conn.reads.json(
      'GET',
      '/api/calls',
      // Own calls, those of an extension the person had included. The
      // extension is for a server that does not know `own` yet.
      query: {'own': 'true', 'extension_id': ownExtId, 'limit': '$limit', 'offset': '$offset'},
    );
    if (raw is! Map<String, Object?>) {
      throw const ApiException(ApiFailure.badAnswer, message: 'Unexpected calls answer.');
    }
    final page = CallPage.fromJson(raw);
    final rawItems = raw['items'] is List ? raw['items']! as List<Object?> : const <Object?>[];
    return RecentCallsPage(
      items: [
        for (var i = 0; i < page.items.length; i++)
          _mapCall(
            page.items[i],
            ownExtId,
            missedAsFax: i < rawItems.length && rawItems[i] is Map && (rawItems[i] as Map)['missed_as_fax'] == true,
          ),
      ],
      total: page.total,
      offset: page.offset,
    );
  }

  @override
  Future<RecentCallDetail> getCallDetail(String callId) async {
    final conn = connection;
    if (conn == null) {
      throw const ApiException(ApiFailure.network, message: 'Not connected.');
    }
    final api = conn.api;
    final ownExtId = await _resolveOwnExtensionId(api);
    await _ensureLookupTables(api);

    // Fetch raw JSON so we can also read `legs[].quality` from servers that
    // expose call quality alongside the generated Call fields.
    final raw = await conn.reads.json('GET', '/api/calls/${Uri.encodeComponent(callId)}');
    if (raw is! Map<String, Object?>) {
      throw const ApiException(ApiFailure.badAnswer, message: 'Unexpected call answer.');
    }
    final call = Call.fromJson(raw);
    var item = _mapCall(call, ownExtId, missedAsFax: raw['missed_as_fax'] == true);

    // If the call has a number without a name, ask the phonebook lookup once.
    if (item.name.isEmpty && item.callbackNumber.isNotEmpty) {
      try {
        final lookup = await api.lookupPhonebookNumber(number: item.callbackNumber);
        if (lookup.name.trim().isNotEmpty) {
          item = RecentCallItem(
            id: item.id,
            kind: item.kind,
            name: lookup.name.trim(),
            number: item.number,
            callbackNumber: item.callbackNumber,
            startedAt: item.startedAt,
            talkDuration: item.talkDuration,
            elsewhere: item.elsewhere,
            lineName: item.lineName,
            queueName: item.queueName,
            deviceName: item.deviceName,
            anonymous: item.anonymous,
            hasRecording: item.hasRecording,
            helpLine: item.helpLine,
            fax: item.fax,
            missedAsFax: item.missedAsFax,
          );
        }
      } on Object {
        // Optional enrichment; keep the raw number if lookup fails.
      }
    }

    final quality = _extractQuality(raw, _ownIn(call, ownExtId));
    final (recordings, forbidden) = await _loadRecordings(api, call);

    return RecentCallDetail(call: item, quality: quality, recordings: recordings, recordingsForbidden: forbidden);
  }

  CallQualityInfo? _extractQuality(Map<String, Object?> rawCall, String ownExtId) {
    final legs = rawCall['legs'];
    if (legs is! List) return null;
    CallQualityInfo? fallback;
    for (final leg in legs) {
      if (leg is! Map<String, Object?>) continue;
      final q = CallQualityInfo.tryParse(leg['quality']);
      if (q == null) continue;
      if (ownExtId.isNotEmpty && leg['extension_id'] == ownExtId) return q;
      fallback ??= q;
    }
    return fallback;
  }

  Future<(List<CallRecordingItem>, bool)> _loadRecordings(NeoPbxApi api, Call call) async {
    final segmentRecordingIds = <String>{
      for (final seg in call.segments ?? const <CallSegment>[])
        if (seg.recordingId.isNotEmpty) seg.recordingId,
    };

    try {
      final page = await api.listRecordings(callId: call.id, limit: 20);
      final items = <CallRecordingItem>[];
      for (final rec in page.items) {
        final (transcript, transcriptForbidden) = rec.state == 'ready'
            ? await _loadTranscript(api, rec.id)
            : (null, false);
        items.add(
          CallRecordingItem(
            id: rec.id,
            state: rec.state,
            duration: Duration(milliseconds: rec.durationMs),
            missing: MissingSide.of(rec),
            transcript: transcript,
            transcriptForbidden: transcriptForbidden,
          ),
        );
      }
      return (items, false);
    } on ApiException catch (e) {
      if (e.status == 403) {
        // Only show a forbidden notice when the call actually has a recording.
        return (const <CallRecordingItem>[], segmentRecordingIds.isNotEmpty);
      }
      return (const <CallRecordingItem>[], false);
    } on Object {
      return (const <CallRecordingItem>[], false);
    }
  }

  Future<(RecordingTranscript?, bool)> _loadTranscript(NeoPbxApi api, String recordingId) async {
    try {
      final result = await api.getRecordingTranscript(id: recordingId);
      return (_mapSpeech(result), false);
    } on ApiException catch (e) {
      if (e.status == 403) return (null, true);
      if (e.status == 404) return (null, false);
      return (null, false);
    } on Object {
      return (null, false);
    }
  }

  static RecordingTranscript _mapSpeech(SpeechResult s) {
    final speakerNames = {
      for (final sp in s.speakers) sp.channel: sp.name.trim().isNotEmpty ? sp.name.trim() : formatNumber(sp.number),
    };
    return RecordingTranscript(
      state: s.transcriptState,
      text: s.text,
      turns: [
        for (final seg in s.segments)
          TranscriptTurn(
            channel: seg.channel,
            speakerName: speakerNames[seg.channel] ?? '',
            startMs: seg.startMs,
            endMs: seg.endMs,
            text: seg.text,
          ),
      ],
      summary: s.summary,
      summaryState: s.summaryState,
      error: s.error,
    );
  }

  @override
  Future<RecordingAudioData> fetchRecordingAudio(String recordingId) async {
    final conn = connection;
    if (conn == null) {
      throw const ApiException(ApiFailure.network, message: 'Not connected.');
    }
    final response = await conn.api.playRecording(id: recordingId);
    if (!response.ok) {
      var msg = '';
      try {
        final decoded = jsonDecode(utf8.decode(response.body));
        if (decoded is Map<String, Object?> && decoded['error'] is String) {
          msg = decoded['error']! as String;
        }
      } on Object {
        // Non-JSON error body.
      }
      throw ApiException(ApiFailure.refused, status: response.status, message: msg);
    }
    final mime = response.headers['content-type'] ?? 'audio/wav';
    return RecordingAudioData(bytes: response.body, mimeType: mime);
  }

  @override
  Future<RecordingTranscript> requestTranscription(String recordingId) async {
    final conn = connection;
    if (conn == null) {
      throw const ApiException(ApiFailure.network, message: 'Not connected.');
    }
    final result = await conn.api.transcribeRecording(id: recordingId, body: const <String, Object?>{});
    return _mapSpeech(result);
  }

  /// The person's extension in the call: the one they had then, else the
  /// one they have.
  static String _ownIn(Call call, String current) {
    final then = call.ownExtensionId ?? '';
    return then.isEmpty ? current : then;
  }

  RecentCallItem _mapCall(Call call, String currentExtId, {bool missedAsFax = false}) {
    final ownExtId = _ownIn(call, currentExtId);
    final outgoing = ownExtId.isNotEmpty
        ? call.fromExtensionId == ownExtId
        : (ownExtensionNumber != null && ownExtensionNumber!.isNotEmpty
              ? call.fromNumber == ownExtensionNumber
              : call.direction == 'outbound');
    final answered = call.answeredAt != null;
    final kind = outgoing
        ? RecentCallKind.outgoing
        : answered
        ? RecentCallKind.incoming
        : RecentCallKind.missed;

    final otherExtId = outgoing ? call.toExtensionId : call.fromExtensionId;
    final rawNumber = (outgoing ? call.toNumber : call.fromNumber).trim();
    final resolvedNumber = rawNumber.isNotEmpty ? rawNumber : (_extNumbers?[otherExtId] ?? '');
    final hidden = call.anonymous && !outgoing;
    final helpLine = outgoing && call.helpLine;
    final number = hidden || helpLine ? '' : resolvedNumber;
    final name = hidden || helpLine ? '' : (outgoing ? call.toName : call.fromName).trim();

    final elsewhere =
        !outgoing &&
        answered &&
        call.answeredExtensionId.isNotEmpty &&
        ownExtId.isNotEmpty &&
        call.answeredExtensionId != ownExtId &&
        // Else the call was handed on to the person, who talked in it
        call.toExtensionId == ownExtId;

    // Resolve line (trunk or DID), queue (from segments) and device (own leg or top-level).
    var lineName = '';
    if (call.trunkId.isNotEmpty) {
      lineName = _trunkNames?[call.trunkId] ?? '';
    }
    if (lineName.isEmpty && call.did.isNotEmpty) {
      lineName = formatNumber(call.did);
    }

    var queueName = '';
    var hasRecording = false;
    for (final seg in call.segments ?? const <CallSegment>[]) {
      if (seg.recordingId.isNotEmpty) hasRecording = true;
      if (queueName.isEmpty && seg.targetKind == 'queue') {
        queueName = _queueNames?[seg.targetId] ?? (seg.detail.trim().isNotEmpty ? seg.detail.trim() : '');
      }
    }

    var deviceId = outgoing ? call.fromDeviceId : call.answeredDeviceId;
    if (deviceId.isEmpty && call.legs != null) {
      for (final leg in call.legs!) {
        if (leg.deviceId.isNotEmpty && (ownExtId.isEmpty || leg.extensionId == ownExtId)) {
          deviceId = leg.deviceId;
          break;
        }
      }
    }
    final deviceName = deviceId.isEmpty ? '' : (_deviceNames?[deviceId] ?? '');

    final started = DateTime.tryParse(call.startedAt)?.toLocal() ?? DateTime.now();

    return RecentCallItem(
      id: call.id,
      kind: kind,
      name: name,
      number: number,
      callbackNumber: hidden ? '' : normalizePastedNumber(number),
      startedAt: started,
      talkDuration: Duration(milliseconds: call.talkMs),
      elsewhere: elsewhere,
      lineName: lineName,
      queueName: queueName,
      deviceName: deviceName,
      anonymous: hidden,
      hasRecording: hasRecording,
      helpLine: helpLine,
      fax: call.kind == 'fax',
      missedAsFax: missedAsFax && kind == RecentCallKind.missed,
    );
  }
}

/// Fake [RecentRepository] for tests and golden captures.
class FakeRecentRepository implements RecentRepository {
  FakeRecentRepository({
    this.items = const [],
    this.details = const {},
    this.loadError,
    this.detailError,
    this.audioError,
    this.noExtension = false,
  });

  factory FakeRecentRepository.empty() => FakeRecentRepository();

  /// Fernhill IT sample calls covering missed, incoming, outgoing, queue,
  /// quality, recording and transcript.
  factory FakeRecentRepository.sample({DateTime? now}) {
    final base = now ?? DateTime(2026, 12, 7, 10, 0);
    final today = DateTime(base.year, base.month, base.day);
    final yesterday = today.subtract(const Duration(days: 1));
    final earlier = today.subtract(const Duration(days: 3));

    final c1 = RecentCallItem(
      id: 'call-1',
      kind: RecentCallKind.missed,
      name: 'Praxis Dr. Albrecht',
      number: '03023125234',
      callbackNumber: '03023125234',
      startedAt: today.add(const Duration(hours: 9, minutes: 42)),
      talkDuration: Duration.zero,
      lineName: '+49 30 23125 000',
      queueName: 'Support',
      deviceName: 'Phone',
    );
    final c2 = RecentCallItem(
      id: 'call-2',
      kind: RecentCallKind.incoming,
      name: 'Nordlicht Bäckerei',
      number: '+493023125417',
      callbackNumber: '+493023125417',
      startedAt: today.add(const Duration(hours: 9, minutes: 15)),
      talkDuration: const Duration(minutes: 4, seconds: 12),
      lineName: 'Support',
      queueName: 'Support',
      deviceName: 'Phone',
      hasRecording: true,
    );
    final c3 = RecentCallItem(
      id: 'call-3',
      kind: RecentCallKind.outgoing,
      name: 'Lea Brandt',
      number: '202',
      callbackNumber: '202',
      startedAt: yesterday.add(const Duration(hours: 16, minutes: 20)),
      talkDuration: const Duration(minutes: 1, seconds: 48),
      deviceName: 'Desk phone',
    );
    final c4 = RecentCallItem(
      id: 'call-4',
      kind: RecentCallKind.missed,
      name: '',
      number: '+493023125682',
      callbackNumber: '+493023125682',
      startedAt: earlier.add(const Duration(hours: 11, minutes: 5)),
      talkDuration: Duration.zero,
      lineName: '+49 30 23125 000',
    );

    return FakeRecentRepository(
      items: [c1, c2, c3, c4],
      details: {
        c1.id: RecentCallDetail(call: c1),
        c2.id: RecentCallDetail(
          call: c2,
          quality: const CallQualityInfo(
            level: 'good',
            mos: 4.3,
            packetsLostPercent: 0.2,
            jitterMs: 6.4,
            rttMs: 28,
            codec: 'opus',
          ),
          recordings: const [
            CallRecordingItem(
              id: 'rec-2',
              state: 'ready',
              duration: Duration(minutes: 4, seconds: 12),
              transcript: RecordingTranscript(
                state: 'done',
                summaryState: 'done',
                summary: 'Nordlicht Bäckerei asked to reschedule the router check to Thursday morning.',
                turns: [
                  TranscriptTurn(
                    channel: 0,
                    speakerName: 'Nordlicht Bäckerei',
                    startMs: 1200,
                    endMs: 9500,
                    text: 'Good morning, could we move the check on the main router to Thursday at nine?',
                  ),
                  TranscriptTurn(
                    channel: 1,
                    speakerName: 'Clara Fernhill',
                    startMs: 10200,
                    endMs: 16800,
                    text: 'Yes, Thursday at nine is open. I will update the ticket now.',
                  ),
                ],
              ),
            ),
          ],
        ),
        c3.id: RecentCallDetail(
          call: c3,
          quality: const CallQualityInfo(
            level: 'poor',
            mos: 2.6,
            reason: 'packet_loss',
            packetsLostPercent: 6.5,
            jitterMs: 42,
            rttMs: 190,
            codec: 'opus',
          ),
        ),
        c4.id: RecentCallDetail(call: c4),
      },
    );
  }

  List<RecentCallItem> items;
  final Map<String, RecentCallDetail> details;
  Object? loadError;
  Object? detailError;
  Object? audioError;
  Object? transcribeError;
  bool noExtension;
  final List<String> fetchedAudioIds = [];
  final List<String> transcribedIds = [];

  @override
  Future<RecentCallsPage> listCalls({int limit = 30, int offset = 0}) async {
    if (loadError != null) throw loadError!;
    if (noExtension) return const RecentCallsPage(items: [], total: 0, offset: 0, noExtension: true);
    final slice = items.skip(offset).take(limit).toList(growable: false);
    return RecentCallsPage(items: slice, total: items.length, offset: offset);
  }

  @override
  Future<RecentCallDetail> getCallDetail(String callId) async {
    if (detailError != null) throw detailError!;
    final existing = details[callId];
    if (existing != null) return existing;
    final found = items.where((i) => i.id == callId).firstOrNull;
    if (found == null) throw const ApiException(ApiFailure.refused, status: 404);
    return RecentCallDetail(call: found);
  }

  @override
  Future<RecordingAudioData> fetchRecordingAudio(String recordingId) async {
    if (audioError != null) throw audioError!;
    fetchedAudioIds.add(recordingId);
    return RecordingAudioData(bytes: Uint8List.fromList([82, 73, 70, 70]), mimeType: 'audio/wav');
  }

  @override
  Future<RecordingTranscript> requestTranscription(String recordingId) async {
    if (transcribeError != null) throw transcribeError!;
    transcribedIds.add(recordingId);
    return const RecordingTranscript(state: 'pending');
  }
}
