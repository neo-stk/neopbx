import 'package:flutter/foundation.dart';

import 'strings.dart';

/// What the car shows, as plain data the phone app fills in. Numbers come
/// formatted for people (`+49 30 23125 417`, `030 23125 417`, `202`) and
/// times as the phone shows them (`09:42`).
@immutable
class CarState {
  const CarState({
    this.signedIn = true,
    this.loading = false,
    this.locked = false,
    this.notice,
    this.languageCode = 'en',
    this.systems = const <CarPhoneSystem>[],
    this.favourites = const <CarPerson>[],
    this.team = const <CarPerson>[],
    this.contacts = const <CarPerson>[],
    this.recent = const <CarRecentCall>[],
    this.voicemails = const <CarVoicemail>[],
    this.playingVoicemailId,
    this.rooms = const <CarRoom>[],
    this.channels = const <CarRoom>[],
    this.meetings = const <CarMeeting>[],
    this.status,
    this.queues = const <CarQueue>[],
    this.call,
  });

  /// False: no phone system is signed in.
  final bool signedIn;

  /// The app has not read its phone systems or its lock yet, right after it
  /// started: whether it may call is not known.
  final bool loading;

  /// The phone is not unlocked since it started, or the app lock is on: the
  /// car shows nothing but that.
  final bool locked;

  /// Why the phone system cannot be used right now.
  final CarNotice? notice;
  final String languageCode;
  final List<CarPhoneSystem> systems;
  final List<CarPerson> favourites;

  /// Colleagues with presence.
  final List<CarPerson> team;

  /// Phonebook entries.
  final List<CarPerson> contacts;

  /// Newest first; [CarRecentCall.missed] ones are put on top by the screen.
  final List<CarRecentCall> recent;
  final List<CarVoicemail> voicemails;
  final String? playingVoicemailId;
  final List<CarRoom> rooms;

  /// Discord voice channels the phone system connects callers to.
  final List<CarRoom> channels;

  /// Today's meetings, soonest first.
  final List<CarMeeting> meetings;

  /// Null when the person has no extension to set a status for.
  final CarStatus? status;

  /// The queues the person is an agent of; empty for everyone else.
  final List<CarQueue> queues;
  final CarCall? call;

  CarPhoneSystem? get activeSystem => systems.where((s) => s.active).firstOrNull;
}

/// Why the car cannot offer the phone system.
enum CarNotice {
  /// The phone has no network.
  offline,

  /// The phone system does not answer.
  unreachable,

  /// The app may not use the microphone.
  microphone,

  /// The phone system signed this phone out.
  signedOut,
}

@immutable
class CarPhoneSystem {
  const CarPhoneSystem({required this.id, required this.name, required this.active, this.signedIn = true});

  final String id;
  final String name;
  final bool active;
  final bool signedIn;
}

/// How a colleague can be reached now.
enum CarPresence { available, onCall, ringing, away, doNotDisturb, offline, unknown }

@immutable
class CarNumber {
  const CarNumber({required this.label, required this.number});

  /// "Mobile", "Extension".
  final String label;
  final String number;
}

/// A favourite, a colleague or a phonebook entry.
@immutable
class CarPerson {
  const CarPerson({
    required this.id,
    required this.name,
    required this.number,
    this.otherNumbers = const <CarNumber>[],
    this.presence = CarPresence.unknown,
    this.detail,
    this.picture,
  });

  final String id;
  final String name;

  /// The number a tap calls.
  final String number;
  final List<CarNumber> otherNumbers;
  final CarPresence presence;

  /// A department or company, shown when there is room.
  final String? detail;

  /// A colleague's profile picture (PNG or JPEG, 96 px), null for none.
  final Uint8List? picture;
}

enum CarCallKind { missed, incoming, outgoing }

@immutable
class CarRecentCall {
  const CarRecentCall({
    required this.id,
    required this.name,
    required this.number,
    required this.kind,
    required this.time,
    this.unseen = false,
    this.picture,
  });

  final String id;

  /// The name, or the number when nobody is known.
  final String name;

  /// What call back dials; empty when the caller hid the number.
  final String number;
  final CarCallKind kind;

  /// "09:42", "Yesterday".
  final String time;

  /// A missed call the person has not seen yet.
  final bool unseen;

  /// The colleague's profile picture, null for none or someone outside.
  final Uint8List? picture;
}

@immutable
class CarVoicemail {
  const CarVoicemail({
    required this.id,
    required this.caller,
    required this.number,
    required this.time,
    required this.length,
    required this.heard,
  });

  final String id;
  final String caller;

  /// What call back dials; empty when the caller hid the number.
  final String number;
  final String time;

  /// "00:48".
  final String length;
  final bool heard;
}

@immutable
class CarRoom {
  const CarRoom({
    required this.id,
    required this.name,
    required this.number,
    required this.people,
    this.canJoin = true,
  });

  final String id;
  final String name;
  final String number;

  /// How many people are in it now.
  final int people;

  /// False when it asks for a PIN the app does not have.
  final bool canJoin;
}

@immutable
class CarMeeting {
  const CarMeeting({
    required this.id,
    required this.title,
    required this.time,
    this.live = false,
    this.startsSoon = false,
    this.canJoin = true,
    this.note,
  });

  final String id;
  final String title;

  /// Why the meeting cannot be joined now ("Locked", "No phone online"),
  /// shown in place of "Not by phone"; null for none.
  final CarText? note;

  /// "09:00", empty for a personal room.
  final String time;

  /// People are in it now.
  final bool live;

  /// It starts within the next fifteen minutes or runs: offered on the
  /// first tab.
  final bool startsSoon;

  /// False when the phone system cannot bring this person in by phone.
  final bool canJoin;
}

/// The person's own status and what they may choose.
@immutable
class CarStatus {
  const CarStatus({required this.currentId, required this.options});

  final String currentId;
  final List<CarStatusOption> options;
}

@immutable
class CarStatusOption {
  const CarStatusOption({required this.id, required this.name, required this.presence});

  /// The server's status id ("available", "away", "dnd", "custom1").
  final String id;
  final String name;
  final CarPresence presence;
}

@immutable
class CarQueue {
  const CarQueue({required this.id, required this.name, required this.loggedIn, this.waiting});

  final String id;
  final String name;
  final bool loggedIn;

  /// Callers waiting, when the server says.
  final int? waiting;
}

/// The call the phone has now, as the car shows it.
enum CarCallPhase { incoming, outgoing, active, held, reconnecting }

@immutable
class CarCall {
  const CarCall({
    required this.name,
    required this.number,
    required this.phase,
    this.line,
    this.muted = false,
    this.onHoldName,
    this.canTransfer = true,
    this.canAdd = true,
    this.fax = false,
  });

  /// The call is a fax: the car shows it as one, with Hang up only.
  final bool fax;

  final String name;
  final String number;
  final CarCallPhase phase;

  /// What an incoming call called: a queue, a line, a number.
  final String? line;
  final bool muted;

  /// The second call, held while this one talks.
  final String? onHoldName;
  final bool canTransfer;
  final bool canAdd;
}
