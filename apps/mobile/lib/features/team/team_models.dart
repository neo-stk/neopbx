import 'package:flutter/foundation.dart';

import '../../design/widgets/avatar.dart';
import '../dialpad/real_dial_contacts.dart';

/// Where favourites are stored for the active phone system.
enum FavouritesStorage {
  /// Stored on the server in `PUT /api/devices/{web_device_id}/keys` (kind `blf`).
  server,

  /// Stored locally on this phone in [PreferencesStore] (when the account has
  /// no editable web device on the server).
  device,
}

/// One extra phone number for a colleague (beyond their extension).
@immutable
class TeamNumber {
  const TeamNumber({required this.number, this.label = ''});

  final String number;
  final String label;
}

/// One visible colleague in the Team directory.
@immutable
class TeamColleague {
  const TeamColleague({
    required this.extensionId,
    required this.number,
    required this.name,
    required this.departmentId,
    required this.departmentName,
    required this.status,
    required this.statusMessage,
    required this.line,
    required this.ringing,
    required this.devicesOnline,
    this.extraNumbers = const [],
  });

  final String extensionId;
  final String number;
  final String name;
  final String departmentId;
  final String departmentName;

  /// "available", "away", "dnd", "custom_1" or "custom_2".
  final String status;
  final String statusMessage;

  /// "offline", "idle", "ringing", "calling", "in_call" or "on_hold".
  final String line;
  final bool ringing;
  final int devicesOnline;
  final List<TeamNumber> extraNumbers;

  PresenceKind get presenceKind => presenceKindFor(line: line, status: status, ringing: ringing);

  TeamColleague copyWith({
    String? departmentName,
    String? status,
    String? statusMessage,
    String? line,
    bool? ringing,
    int? devicesOnline,
    List<TeamNumber>? extraNumbers,
  }) => TeamColleague(
    extensionId: extensionId,
    number: number,
    name: name,
    departmentId: departmentId,
    departmentName: departmentName ?? this.departmentName,
    status: status ?? this.status,
    statusMessage: statusMessage ?? this.statusMessage,
    line: line ?? this.line,
    ringing: ringing ?? this.ringing,
    devicesOnline: devicesOnline ?? this.devicesOnline,
    extraNumbers: extraNumbers ?? this.extraNumbers,
  );
}

/// One visible department the person may see in the Team directory.
@immutable
class TeamDepartment {
  const TeamDepartment({required this.id, required this.name});

  final String id;
  final String name;
}

/// Server-configured labels for `custom_1` and `custom_2` statuses.
@immutable
class CustomStatusNames {
  const CustomStatusNames({this.custom1 = '', this.custom2 = ''});

  final String custom1;
  final String custom2;
}

/// One queue the signed-in person is an agent of.
@immutable
class AgentQueueItem {
  const AgentQueueItem({
    required this.queueId,
    required this.number,
    required this.name,
    required this.loggedIn,
    this.state,
    this.waiting,
  });

  final String queueId;
  final String number;
  final String name;
  final bool loggedIn;

  /// "available", "ringing", "busy", "wrap_up", "on_break", "logged_out" or null.
  final String? state;

  /// Callers waiting in this queue, or null when not reported.
  final int? waiting;

  AgentQueueItem copyWith({bool? loggedIn, String? state, int? waiting}) => AgentQueueItem(
    queueId: queueId,
    number: number,
    name: name,
    loggedIn: loggedIn ?? this.loggedIn,
    state: state ?? this.state,
    waiting: waiting ?? this.waiting,
  );
}

/// Overall agent queue state for the signed-in person.
@immutable
class AgentQueuesStatus {
  const AgentQueuesStatus({
    this.queues = const [],
    this.onBreak = false,
    this.breakStartedAt,
    this.loggedInQueues = 0,
    this.totalQueues = 0,
  });

  final List<AgentQueueItem> queues;
  final bool onBreak;
  final DateTime? breakStartedAt;
  final int loggedInQueues;
  final int totalQueues;

  bool get isEmpty => queues.isEmpty;
}

/// Loaded snapshot of the Team directory, favourites and the person's queues.
@immutable
class TeamSnapshot {
  const TeamSnapshot({
    required this.colleagues,
    required this.departments,
    required this.favouriteIds,
    required this.favouritesStorage,
    this.statusNames = const CustomStatusNames(),
    this.queues = const AgentQueuesStatus(),
    this.country,
  });

  final List<TeamColleague> colleagues;
  final List<TeamDepartment> departments;
  final Set<String> favouriteIds;
  final FavouritesStorage favouritesStorage;
  final CustomStatusNames statusNames;
  final AgentQueuesStatus queues;

  /// The phone system's country, which national numbers belong to.
  final String? country;

  TeamSnapshot copyWith({
    List<TeamColleague>? colleagues,
    List<TeamDepartment>? departments,
    Set<String>? favouriteIds,
    FavouritesStorage? favouritesStorage,
    CustomStatusNames? statusNames,
    AgentQueuesStatus? queues,
  }) => TeamSnapshot(
    colleagues: colleagues ?? this.colleagues,
    departments: departments ?? this.departments,
    favouriteIds: favouriteIds ?? this.favouriteIds,
    favouritesStorage: favouritesStorage ?? this.favouritesStorage,
    statusNames: statusNames ?? this.statusNames,
    queues: queues ?? this.queues,
    country: country,
  );
}
