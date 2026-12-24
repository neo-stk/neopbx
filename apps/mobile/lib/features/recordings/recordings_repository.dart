import 'package:flutter/foundation.dart';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/phone_systems/connection.dart';

/// One side of a recorded call.
@immutable
class RecordingSide {
  const RecordingSide({this.name = '', this.number = '', this.own = false});

  factory RecordingSide.of(api.RecordingParty p, {String own = ''}) =>
      RecordingSide(name: p.name.trim(), number: p.number.trim(), own: own.isNotEmpty && p.extensionId == own);

  final String name;
  final String number;

  /// The person's own extension.
  final bool own;
}

/// Where a recording lacks one of its sides, from its start.
@immutable
class MissingSide {
  const MissingSide({required this.side, required this.from, this.to});

  final RecordingSide side;
  final Duration from;

  /// Null when it is missing to the end.
  final Duration? to;

  static List<MissingSide> of(api.Recording r, {String own = ''}) => [
    for (final m in r.missingSides)
      MissingSide(
        side: RecordingSide.of(m.side == 'from' ? r.from : r.to, own: own),
        from: Duration(milliseconds: m.fromMs),
        to: m.toMs == null ? null : Duration(milliseconds: m.toMs!),
      ),
  ];
}

/// A call recording the person may play, as the server lists it.
@immutable
class RecordingEntry {
  const RecordingEntry({
    required this.id,
    required this.state,
    required this.startedAt,
    required this.duration,
    required this.from,
    required this.to,
    required this.mayDelete,
    this.missing = const [],
  });

  final String id;

  /// recording, processing, ready or failed.
  final String state;
  final DateTime startedAt;
  final Duration duration;
  final RecordingSide from;
  final RecordingSide to;

  /// Whether the server lets the person delete it (recording.delete in the
  /// recording's department).
  final bool mayDelete;

  final List<MissingSide> missing;
}

/// The person's recordings: those of their own calls, and those of the
/// departments recording.view reaches. The server decides; the audio itself
/// comes through `RecentRepository.fetchRecordingAudio`, into memory only.
abstract interface class RecordingsRepository {
  Future<({List<RecordingEntry> items, int total})> list({required int limit, int offset = 0});

  /// Deletes on the server. Throws when the server kept it, with its reason.
  Future<void> delete(String id);
}

class ServerRecordingsRepository implements RecordingsRepository {
  ServerRecordingsRepository(this.connection);

  final ServerConnection? connection;
  Future<(bool everywhere, Set<String> departments)>? _deleteRights;
  Future<String>? _ownExtension;

  @override
  Future<({List<RecordingEntry> items, int total})> list({required int limit, int offset = 0}) async {
    final server = connection?.api;
    if (server == null) return (items: const <RecordingEntry>[], total: 0);
    // A right may have gone since: every list from the start asks again.
    if (offset == 0) _deleteRights = null;
    final page = await server.listRecordings(limit: limit, offset: offset);
    if (page.items.isEmpty) return (items: const <RecordingEntry>[], total: page.total);
    final own = await (_ownExtension ??= _loadOwn(server));
    final (everywhere, departments) = await (_deleteRights ??= _loadRights(server));
    return (
      items: [
        for (final r in page.items)
          RecordingEntry(
            id: r.id,
            state: r.state,
            startedAt: DateTime.parse(r.startedAt).toLocal(),
            duration: Duration(milliseconds: r.durationMs),
            from: RecordingSide.of(r.from, own: own),
            to: RecordingSide.of(r.to, own: own),
            mayDelete: everywhere || departments.contains(r.departmentId),
            missing: MissingSide.of(r),
          ),
      ],
      total: page.total,
    );
  }

  @override
  Future<void> delete(String id) async {
    final server = connection?.api;
    if (server == null) throw const ApiException(ApiFailure.network, message: 'Not connected.');
    await server.deleteRecording(id: id);
  }

  Future<String> _loadOwn(api.NeoPbxApi server) async {
    try {
      return (await server.getWebCallerProfile()).extension?.id ?? '';
    } on Object {
      _ownExtension = null;
      return '';
    }
  }

  /// Without an answer no recording offers Delete; the next list asks again.
  Future<(bool, Set<String>)> _loadRights(api.NeoPbxApi server) async {
    const right = 'recording.delete';
    try {
      final boot = await server.getBootstrap();
      // An older server does not say where the account holds its rights: only the owner has them
      // everywhere for sure
      final grants = boot.grants;
      return (
        boot.isOwner || (grants?.everywhere.contains(right) ?? false),
        {
          for (final d in grants?.departments ?? const <api.BootstrapGrantsDepartmentsItem>[])
            if (d.permissions.contains(right)) d.id,
        },
      );
    } on Object {
      _deleteRights = null;
      return (false, const <String>{});
    }
  }
}
