import 'package:flutter/foundation.dart';
import 'package:intl/intl.dart';

import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/display_time.dart';
import '../dialpad/number_format.dart';

/// Filter for the voicemail message list.
enum VoicemailFilter {
  all(''),
  newOnly('new'),
  heard('heard');

  const VoicemailFilter(this.queryValue);

  /// The query parameter value accepted by `GET /api/voicemail/boxes/{id}/messages`.
  final String queryValue;
}

/// How the server mails about new messages in a box.
enum VoicemailDelivery {
  none('none'),
  notify('notify'),
  attach('attach'),
  attachDelete('attach_delete');

  const VoicemailDelivery(this.wire);

  final String wire;

  static VoicemailDelivery parse(String value) =>
      values.where((v) => v.wire == value).firstOrNull ?? VoicemailDelivery.notify;
}

/// A greeting slot on a voicemail box.
enum VoicemailGreetingKind {
  unavailable('unavailable'),
  busy('busy'),
  temporary('temporary'),
  name('name');

  const VoicemailGreetingKind(this.wire);

  final String wire;

  static VoicemailGreetingKind? tryParse(String value) => values.where((v) => v.wire == value).firstOrNull;
}

/// A voicemail box the person may hear (their own or a shared one).
@immutable
class VoicemailBox {
  const VoicemailBox({
    required this.id,
    required this.kind,
    required this.departmentId,
    required this.number,
    required this.name,
    required this.own,
    required this.enabled,
    required this.takeUnanswered,
    required this.pinSet,
    required this.skipPinOwnDevice,
    required this.playCallerId,
    required this.playReceivedAt,
    required this.language,
    required this.temporaryGreeting,
    required this.delivery,
    required this.mailAddress,
    required this.newMessages,
    required this.totalMessages,
    required this.sizeBytes,
    required this.greetings,
    this.extensionId,
    this.lockedUntil,
    this.temporaryUntil,
    this.updatedAt = '',
  });

  factory VoicemailBox.fromMyBox(api.VoicemailMyBox raw) => VoicemailBox(
    id: raw.id,
    kind: raw.kind,
    departmentId: raw.departmentId,
    extensionId: raw.extensionId,
    number: raw.number,
    name: raw.name,
    own: raw.own,
    enabled: raw.enabled,
    takeUnanswered: raw.takeUnanswered,
    pinSet: raw.pinSet,
    lockedUntil: raw.lockedUntil == null ? null : DateTime.tryParse(raw.lockedUntil!),
    skipPinOwnDevice: raw.skipPinOwnDevice,
    playCallerId: raw.playCallerId,
    playReceivedAt: raw.playReceivedAt,
    language: raw.language,
    temporaryGreeting: raw.temporaryGreeting,
    temporaryUntil: raw.temporaryUntil == null ? null : DateTime.tryParse(raw.temporaryUntil!),
    delivery: VoicemailDelivery.parse(raw.delivery),
    mailAddress: raw.mailAddress,
    newMessages: raw.newMessages,
    totalMessages: raw.totalMessages,
    sizeBytes: raw.sizeBytes,
    greetings: [for (final g in raw.greetings) ?VoicemailGreetingKind.tryParse(g)],
    updatedAt: raw.updatedAt,
  );

  final String id;

  /// `extension` or `shared`.
  final String kind;
  final String departmentId;
  final String? extensionId;
  final String number;
  final String name;
  final bool own;
  final bool enabled;
  final bool takeUnanswered;
  final bool pinSet;
  final DateTime? lockedUntil;
  final bool skipPinOwnDevice;
  final bool playCallerId;
  final bool playReceivedAt;
  final String language;
  final bool temporaryGreeting;
  final DateTime? temporaryUntil;
  final VoicemailDelivery delivery;
  final String mailAddress;
  final int newMessages;
  final int totalMessages;
  final int sizeBytes;
  final List<VoicemailGreetingKind> greetings;

  /// The settings' `updated_at` as loaded: a save on it is refused with 412
  /// `changed_meanwhile` when someone saved them since (#2440). Empty when
  /// unknown.
  final String updatedAt;

  bool get isShared => kind == 'shared';

  bool hasGreeting(VoicemailGreetingKind kind) => greetings.contains(kind);

  /// Whether the temporary greeting is currently playing for callers.
  bool isTemporaryActive(DateTime now) =>
      temporaryGreeting &&
      hasGreeting(VoicemailGreetingKind.temporary) &&
      (temporaryUntil == null || now.isBefore(temporaryUntil!));

  /// Whether the dial-in PIN lockout is currently active.
  bool isLocked(DateTime now) => lockedUntil != null && now.isBefore(lockedUntil!);

  /// Label for lists and pickers ("200 Clara Fernhill" or "700 Support mailbox").
  String get displayLabel {
    final trimmedName = name.trim();
    final trimmedNumber = number.trim();
    if (trimmedName.isEmpty) return trimmedNumber;
    if (trimmedNumber.isEmpty) return trimmedName;
    return '$trimmedName, $trimmedNumber';
  }

  /// Replaces fields from a server `VoicemailBox` response while preserving [own].
  VoicemailBox mergedWithApiBox(api.VoicemailBox raw) => VoicemailBox(
    id: raw.id,
    kind: raw.kind,
    departmentId: raw.departmentId,
    extensionId: raw.extensionId,
    number: raw.number,
    name: raw.name,
    own: own,
    enabled: raw.enabled,
    takeUnanswered: raw.takeUnanswered,
    pinSet: raw.pinSet,
    lockedUntil: raw.lockedUntil == null ? null : DateTime.tryParse(raw.lockedUntil!),
    skipPinOwnDevice: raw.skipPinOwnDevice,
    playCallerId: raw.playCallerId,
    playReceivedAt: raw.playReceivedAt,
    language: raw.language,
    temporaryGreeting: raw.temporaryGreeting,
    temporaryUntil: raw.temporaryUntil == null ? null : DateTime.tryParse(raw.temporaryUntil!),
    delivery: VoicemailDelivery.parse(raw.delivery),
    mailAddress: raw.mailAddress,
    newMessages: raw.newMessages,
    totalMessages: raw.totalMessages,
    sizeBytes: raw.sizeBytes,
    greetings: [for (final g in raw.greetings) ?VoicemailGreetingKind.tryParse(g)],
    updatedAt: raw.updatedAt,
  );

  VoicemailBox copyWith({
    bool? enabled,
    bool? takeUnanswered,
    bool? pinSet,
    DateTime? lockedUntil,
    bool clearLockedUntil = false,
    bool? skipPinOwnDevice,
    bool? playCallerId,
    bool? playReceivedAt,
    String? language,
    bool? temporaryGreeting,
    DateTime? temporaryUntil,
    bool clearTemporaryUntil = false,
    VoicemailDelivery? delivery,
    String? mailAddress,
    int? newMessages,
    int? totalMessages,
    int? sizeBytes,
    List<VoicemailGreetingKind>? greetings,
    String? updatedAt,
  }) => VoicemailBox(
    id: id,
    kind: kind,
    departmentId: departmentId,
    extensionId: extensionId,
    number: number,
    name: name,
    own: own,
    enabled: enabled ?? this.enabled,
    takeUnanswered: takeUnanswered ?? this.takeUnanswered,
    pinSet: pinSet ?? this.pinSet,
    lockedUntil: clearLockedUntil ? null : (lockedUntil ?? this.lockedUntil),
    skipPinOwnDevice: skipPinOwnDevice ?? this.skipPinOwnDevice,
    playCallerId: playCallerId ?? this.playCallerId,
    playReceivedAt: playReceivedAt ?? this.playReceivedAt,
    language: language ?? this.language,
    temporaryGreeting: temporaryGreeting ?? this.temporaryGreeting,
    temporaryUntil: clearTemporaryUntil ? null : (temporaryUntil ?? this.temporaryUntil),
    delivery: delivery ?? this.delivery,
    mailAddress: mailAddress ?? this.mailAddress,
    newMessages: newMessages ?? this.newMessages,
    totalMessages: totalMessages ?? this.totalMessages,
    sizeBytes: sizeBytes ?? this.sizeBytes,
    greetings: greetings ?? this.greetings,
    updatedAt: updatedAt ?? this.updatedAt,
  );
}

/// One voicemail message in a box.
@immutable
class VoicemailEntry {
  const VoicemailEntry({
    required this.id,
    required this.boxId,
    required this.callId,
    required this.callerNumber,
    required this.callerName,
    required this.receivedAt,
    required this.duration,
    required this.sizeBytes,
    required this.heard,
    required this.transcript,
    required this.transcriptStatus,
    this.callerExtensionId,
    this.heardAt,
    this.forwardedFromBoxId,
  });

  factory VoicemailEntry.fromApi(api.VoicemailMessage raw) => VoicemailEntry(
    id: raw.id,
    boxId: raw.boxId,
    callId: raw.callId,
    callerNumber: raw.callerNumber,
    callerName: raw.callerName,
    callerExtensionId: raw.callerExtensionId,
    receivedAt: DateTime.tryParse(raw.receivedAt) ?? DateTime.fromMillisecondsSinceEpoch(0, isUtc: true),
    duration: Duration(milliseconds: raw.durationMs),
    sizeBytes: raw.sizeBytes,
    heard: raw.heard,
    heardAt: raw.heardAt == null ? null : DateTime.tryParse(raw.heardAt!),
    forwardedFromBoxId: raw.forwardedFromBoxId,
    transcript: raw.transcript,
    transcriptStatus: raw.transcriptStatus,
  );

  final String id;
  final String boxId;
  final String callId;
  final String callerNumber;
  final String callerName;
  final String? callerExtensionId;
  final DateTime receivedAt;
  final Duration duration;
  final int sizeBytes;
  final bool heard;
  final DateTime? heardAt;
  final String? forwardedFromBoxId;
  final String transcript;

  /// `""`, `pending`, `done`, or `failed`.
  final String transcriptStatus;

  /// True when an internal colleague's extension left this message.
  bool get isColleague => callerExtensionId != null && callerExtensionId!.isNotEmpty;

  /// True when the caller did not withhold their number.
  bool get hasCallerNumber => callerNumber.trim().isNotEmpty;

  /// First non-empty line of the transcript for list preview, or empty.
  String get transcriptPreview {
    for (final line in transcript.split('\n')) {
      final trimmed = line.trim();
      if (trimmed.isNotEmpty) return trimmed;
    }
    return '';
  }

  /// Display title: caller name from the server, else formatted number, else [unknownLabel].
  String displayCaller(String unknownLabel) {
    final name = callerName.trim();
    if (name.isNotEmpty) return name;
    final formatted = formatCallerNumber(callerNumber);
    if (formatted.isNotEmpty) return formatted;
    return unknownLabel;
  }

  /// Secondary formatted number when [callerName] is shown as the title.
  String get formattedNumber => formatCallerNumber(callerNumber);

  VoicemailEntry copyWith({
    bool? heard,
    DateTime? heardAt,
    bool clearHeardAt = false,
    String? transcript,
    String? transcriptStatus,
  }) => VoicemailEntry(
    id: id,
    boxId: boxId,
    callId: callId,
    callerNumber: callerNumber,
    callerName: callerName,
    callerExtensionId: callerExtensionId,
    receivedAt: receivedAt,
    duration: duration,
    sizeBytes: sizeBytes,
    heard: heard ?? this.heard,
    heardAt: clearHeardAt ? null : (heardAt ?? this.heardAt),
    forwardedFromBoxId: forwardedFromBoxId,
    transcript: transcript ?? this.transcript,
    transcriptStatus: transcriptStatus ?? this.transcriptStatus,
  );
}

/// Transcript and summary metadata returned by `GET /api/speech/voicemail/{id}`.
@immutable
class VoicemailTranscript {
  const VoicemailTranscript({
    required this.state,
    required this.text,
    this.summary = '',
    this.summaryState = 'none',
    this.summaryAvailable = false,
    this.error = '',
    this.language = '',
  });

  factory VoicemailTranscript.fromApi(api.SpeechResult raw) => VoicemailTranscript(
    state: raw.transcriptState,
    text: raw.text,
    summary: raw.summary,
    summaryState: raw.summaryState,
    summaryAvailable: raw.summaryAvailable,
    error: raw.error,
    language: raw.language,
  );

  /// `""` or `none`, `pending`, `done`, `failed`.
  final String state;
  final String text;
  final String summary;
  final String summaryState;
  final bool summaryAvailable;
  final String error;
  final String language;
}

/// One recorded greeting stored on the server.
@immutable
class VoicemailGreetingItem {
  const VoicemailGreetingItem({
    required this.boxId,
    required this.kind,
    required this.source,
    required this.duration,
    required this.createdAt,
  });

  factory VoicemailGreetingItem.fromApi(api.VoicemailGreeting raw) => VoicemailGreetingItem(
    boxId: raw.boxId,
    kind: VoicemailGreetingKind.tryParse(raw.kind) ?? VoicemailGreetingKind.unavailable,
    source: raw.source,
    duration: Duration(milliseconds: raw.durationMs),
    createdAt: DateTime.tryParse(raw.createdAt) ?? DateTime.fromMillisecondsSinceEpoch(0, isUtc: true),
  );

  final String boxId;
  final VoicemailGreetingKind kind;

  /// `upload` or `phone`.
  final String source;
  final Duration duration;
  final DateTime createdAt;
}

/// A mailbox a message can be forwarded to.
@immutable
class VoicemailForwardTarget {
  const VoicemailForwardTarget({required this.id, required this.number, required this.name, required this.kind});

  final String id;
  final String number;
  final String name;
  final String kind;

  String get displayLabel {
    final trimmedName = name.trim();
    final trimmedNumber = number.trim();
    if (trimmedName.isEmpty) return trimmedNumber;
    if (trimmedNumber.isEmpty) return trimmedName;
    return '$trimmedName, $trimmedNumber';
  }
}

/// Permissions the signed-in account holds for voicemail.
@immutable
class VoicemailAccess {
  const VoicemailAccess({this.canViewAllBoxes = false, this.canEditBoxes = false});

  final bool canViewAllBoxes;
  final bool canEditBoxes;

  /// True when the account may change greetings, PIN, and settings of [box].
  bool canChangeBox(VoicemailBox box) => box.own || canEditBoxes;

  /// True when the account may delete messages in [box].
  /// All boxes returned by `my-boxes` are either owned by or shared with this
  /// extension; the server still checks every request.
  bool canDeleteInBox(VoicemailBox box) => true;
}

/// One page of messages.
@immutable
class VoicemailMessageList {
  const VoicemailMessageList({required this.items, required this.total, required this.limit, required this.offset});

  final List<VoicemailEntry> items;
  final int total;
  final int limit;
  final int offset;

  bool get hasMore => offset + items.length < total;
}

/// Self-service fields of a mailbox that an owner (or `voicemail.edit`) may change.
@immutable
class VoicemailBoxPatch {
  const VoicemailBoxPatch({
    this.enabled,
    this.takeUnanswered,
    this.skipPinOwnDevice,
    this.playCallerId,
    this.playReceivedAt,
    this.language,
    this.temporaryGreeting,
    this.clearTemporaryUntil,
    this.delivery,
    this.mailAddress,
  });

  final bool? enabled;
  final bool? takeUnanswered;
  final bool? skipPinOwnDevice;
  final bool? playCallerId;
  final bool? playReceivedAt;
  final String? language;
  final bool? temporaryGreeting;
  final bool? clearTemporaryUntil;
  final VoicemailDelivery? delivery;
  final String? mailAddress;

  bool get isEmpty =>
      enabled == null &&
      takeUnanswered == null &&
      skipPinOwnDevice == null &&
      playCallerId == null &&
      playReceivedAt == null &&
      language == null &&
      temporaryGreeting == null &&
      clearTemporaryUntil == null &&
      delivery == null &&
      mailAddress == null;

  api.UpdateVoicemailBoxBody toApiBody() => api.UpdateVoicemailBoxBody(
    enabled: enabled,
    takeUnanswered: takeUnanswered,
    skipPinOwnDevice: skipPinOwnDevice,
    playCallerId: playCallerId,
    playReceivedAt: playReceivedAt,
    language: language,
    temporaryGreeting: temporaryGreeting,
    clearTemporaryUntil: clearTemporaryUntil,
    delivery: delivery?.wire,
    mailAddress: mailAddress,
  );
}

/// Formats an outside or extension caller number according to the design's README:
/// "+49 30 23125 417", "030 23125 417", or plain extension "202".
String formatCallerNumber(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return '';
  final normalized = normalizePastedNumber(trimmed);
  if (normalized.isEmpty) return trimmed;
  return formatNumber(normalized);
}

/// Formats a duration as "00:24" or "03:18".
String formatVoicemailDuration(Duration duration) {
  final totalSeconds = duration.isNegative ? 0 : (duration.inMilliseconds / 1000).round();
  final minutes = (totalSeconds ~/ 60).toString().padLeft(2, '0');
  final seconds = (totalSeconds % 60).toString().padLeft(2, '0');
  return '$minutes:$seconds';
}

/// Formats when a voicemail arrived: "Today, 09:19", "Yesterday, 16:27", or "6 Dec, 13:32".
String formatVoicemailWhen(
  DateTime receivedAt, {
  required DateTime now,
  required String todayLabel,
  required String yesterdayLabel,
  required String locale,
}) {
  final local = toDisplayTime(receivedAt);
  final localNow = toDisplayTime(now);
  final timeText = '${local.hour.toString().padLeft(2, '0')}:${local.minute.toString().padLeft(2, '0')}';
  // In UTC every day has 24 hours, also around a clock change.
  final today = DateTime.utc(localNow.year, localNow.month, localNow.day);
  final day = DateTime.utc(local.year, local.month, local.day);
  final diffDays = today.difference(day).inDays;
  if (diffDays == 0) return '$todayLabel, $timeText';
  if (diffDays == 1) return '$yesterdayLabel, $timeText';
  DateFormat dateFormatter;
  try {
    dateFormatter = local.year == localNow.year ? DateFormat.MMMd(locale) : DateFormat.yMMMd(locale);
  } on Object {
    dateFormatter = local.year == localNow.year ? DateFormat.MMMd() : DateFormat.yMMMd();
  }
  return '${dateFormatter.format(local)}, $timeText';
}

/// Validates a mailbox PIN shape: digits only, 4 to 12 digits.
bool isValidPinShape(String pin, {int minLength = 4}) =>
    RegExp(r'^\d+$').hasMatch(pin) && pin.length >= minLength && pin.length <= 12;
