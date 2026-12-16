import 'package:meta/meta.dart';

import '../models/call_snapshot.dart';

/// Party entry in `GET /api/calls/live` used to match SIP calls to server calls.
@immutable
class ServerLiveParty {
  const ServerLiveParty({
    this.deviceId = '',
    this.extension = '',
    this.number = '',
  });

  final String deviceId;
  final String extension;
  final String number;

  String get effectiveNumber => extension.isNotEmpty ? extension : number;
}

/// Live call record from `GET /api/calls/live` used by three-way call merge.
@immutable
class ServerLiveCall {
  ServerLiveCall({
    required this.id,
    required this.state,
    required this.from,
    required this.to,
    this.answeredBy,
    List<ServerLiveParty> parties = const <ServerLiveParty>[],
  }) : parties = List<ServerLiveParty>.unmodifiable(parties);

  final String id;
  final String state;
  final ServerLiveParty from;
  final ServerLiveParty to;
  final ServerLiveParty? answeredBy;
  final List<ServerLiveParty> parties;
}

/// Matches a local [CallSnapshot] to its server call ID from `GET /api/calls/live`.
///
/// A call whose INVITE carried the server's call id
/// ([CallSnapshot.serverCallId]) matches that live call. Otherwise, as in
/// `web-ui/src/lib/webcaller/callmatch.ts`: filters to live calls that
/// involve [deviceId], matches the remote party number (normalizing leading
/// `0` and `00` prefixes), and returns the ID only when exactly one call matches.
String? matchEngineCall(
  CallSnapshot call,
  List<ServerLiveCall> liveCalls,
  String deviceId,
) {
  final known = call.serverCallId;
  if (known != null) {
    for (final live in liveCalls) {
      if (live.id == known && live.state != 'ended') {
        return live.id;
      }
    }
  }
  final hits = <ServerLiveCall>[];
  for (final live in liveCalls) {
    if (live.state == 'ended' || !_involves(live, deviceId)) {
      continue;
    }
    final others = _otherParties(live, deviceId);
    if (others.any((p) => _sameNumber(p.effectiveNumber, call.remote.number))) {
      hits.add(live);
    }
  }
  return hits.length == 1 ? hits.first.id : null;
}

bool _involves(ServerLiveCall call, String deviceId) {
  return call.from.deviceId == deviceId ||
      call.answeredBy?.deviceId == deviceId ||
      call.parties.any((p) => p.deviceId == deviceId);
}

List<ServerLiveParty> _otherParties(ServerLiveCall call, String deviceId) {
  final all = <ServerLiveParty>[
    call.from,
    call.to,
    if (call.answeredBy != null) call.answeredBy!,
    ...call.parties,
  ];
  return all.where((p) => p.deviceId != deviceId).toList(growable: false);
}

String _nationalDigits(String raw) {
  final d = raw.replaceAll(RegExp(r'[^0-9]'), '');
  if (d.startsWith('00')) {
    return d.substring(2);
  }
  if (d.startsWith('0')) {
    return d.substring(1);
  }
  return d;
}

bool _sameNumber(String a, String b) {
  final x = _nationalDigits(a);
  final y = _nationalDigits(b);
  if (x.isEmpty || y.isEmpty) {
    return false;
  }
  if (x == y) {
    return true;
  }
  if (x.length < 6 || y.length < 6) {
    return false;
  }
  return x.endsWith(y) || y.endsWith(x);
}

/// Interface implemented by the app to merge two calls into a three-way call
/// through the server's call control API (`POST /api/calls/{id}/merge`).
abstract interface class CallMergeDelegate {
  Future<void> mergeCalls({
    required CallSnapshot first,
    required CallSnapshot second,
    required String deviceId,
  });
}

/// Function-backed [CallMergeDelegate].
class CallbackCallMergeDelegate implements CallMergeDelegate {
  const CallbackCallMergeDelegate(this._merge);

  final Future<void> Function({
    required CallSnapshot first,
    required CallSnapshot second,
    required String deviceId,
  }) _merge;

  @override
  Future<void> mergeCalls({
    required CallSnapshot first,
    required CallSnapshot second,
    required String deviceId,
  }) =>
      _merge(first: first, second: second, deviceId: deviceId);
}
