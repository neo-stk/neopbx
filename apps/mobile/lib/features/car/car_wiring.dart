// The phone app's side of CarPlay and Android Auto (docs/mobile-car.md): it
// turns what the app knows into the car's state, hands it to the car package
// and does what the driver asks from the car's screen or by voice. Everything
// else of the car is in packages/car.
import 'dart:async';
import 'dart:typed_data';
import 'dart:ui' show PlatformDispatcher;

import 'package:audio_session/audio_session.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';
import 'package:neopbx_car/neopbx_car.dart';

import '../../app/providers.dart';
import '../../app/router.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/app_permissions.dart';
import '../../design/widgets/avatar.dart';
import '../../l10n/gen/app_localizations.dart';
import '../calls/call_providers.dart';
import '../calls/call_state.dart';
import '../contacts/contacts_models.dart';
import '../contacts/contacts_providers.dart';
import '../dialpad/dial_controller.dart';
import '../dialpad/number_format.dart';
import '../recent/recent_models.dart';
import '../recent/recent_providers.dart';
import '../settings/app_lock_guard.dart';
import '../settings/settings_providers.dart';
import '../status/status_repository.dart';
import '../status/status_view.dart';
import '../team/pictures.dart';
import '../team/team_models.dart';
import '../team/team_providers.dart';
import '../voicemail/voicemail_models.dart';
import '../voicemail/voicemail_providers.dart';

/// The car platform. Tests override it with a [FakeCarBridge].
final carBridgeProvider = Provider<CarBridge>((ref) {
  final bridge = PlatformCarBridge();
  ref.onDispose(() => unawaited(bridge.dispose()));
  return bridge;
});

/// Whether a car shows the app now. The lists are loaded only then.
final carConnectedProvider = NotifierProvider<CarConnected, bool>(CarConnected.new);

class CarConnected extends Notifier<bool> {
  @override
  bool build() => false;

  void set(bool connected) => state = connected;
}

/// Starts the car with the app (main.dart reads it), like push and calls, so
/// a car that connects while the app is closed gets its screens.
final carServiceProvider = Provider<CarService>((ref) {
  final service = CarService(ref, ref.watch(carBridgeProvider));
  ref.onDispose(service.dispose);
  unawaited(service.start());
  return service;
});

/// The texts of the car in [languageCode], from the product's language files.
CarStrings carStringsFor(String languageCode) {
  final l = _appTexts(languageCode);
  return CarStrings({for (final t in CarText.values) t: _text(l, t)});
}

/// The app's texts in [languageCode] ("de", "zh_TW"), English for a language
/// the app does not have.
AppLocalizations _appTexts(String languageCode) {
  final parts = languageCode.split(RegExp('[-_]'));
  final locale = Locale(parts.first, parts.length > 1 ? parts[1] : null);
  final supported = AppLocalizations.supportedLocales.any((l) => l.languageCode == locale.languageCode);
  return lookupAppLocalizations(supported ? locale : const Locale('en'));
}

/// The language the app speaks: the one chosen in Settings, else the phone's.
final carLanguageProvider = Provider<String>((ref) {
  final chosen = ref.watch(localeProvider).value;
  final locale = chosen ?? PlatformDispatcher.instance.locale;
  final code = locale.languageCode;
  if (code == 'zh' && (locale.countryCode == 'TW' || locale.scriptCode == 'Hant')) return 'zh_TW';
  return code;
});

/// The app lock covers the app: the car shows nothing but that. Read from the
/// setting, not only from the lock screen's widget: a car that starts the app
/// in the background builds no screen, and the lock has to hold there too.
/// Null while the setting is still being read.
final _appLockedProvider = Provider<bool?>((ref) {
  final guard = ref.watch(appLockGuardProvider);
  void changed() => ref.invalidateSelf();
  guard.addListener(changed);
  ref.onDispose(() => guard.removeListener(changed));
  final settings = ref.watch(appLockSettingsProvider);
  if (settings.hasError) return true;
  final lock = settings.value;
  if (lock == null) return null;
  return guard.isLocked || (lock.enabled && !guard.unlockedOnce);
});

/// The network as the call engine sees it.
final _onlineProvider = StreamProvider<bool>((ref) async* {
  final monitor = ref.watch(connectivityMonitorProvider);
  yield monitor.current.connected;
  yield* monitor.changes.map((s) => s.connected);
});

final _callProvider = StreamProvider<CallViewState?>((ref) async* {
  final source = ref.watch(callStateSourceProvider);
  yield source.current;
  yield* source.changes;
});

/// Conference rooms and today's meetings of the phone system in use, read
/// every minute while a car is connected.
final _meetingsProvider = FutureProvider<_Meetings>((ref) async {
  final timer = Timer(const Duration(minutes: 1), ref.invalidateSelf);
  ref.onDispose(timer.cancel);
  final connection = await ref.watch(activeConnectionProvider.future);
  if (connection == null) return const _Meetings();
  final status = await ref
      .watch(myStatusProvider.future)
      .catchError((Object _) => const MyStatusSnapshot.noExtension());
  Future<T?> soft<T>(Future<T> f) async {
    try {
      return await f;
    } on ApiException {
      // Not allowed (403) or not there (404): the car leaves it out.
      return null;
    }
  }

  final ownRooms = await soft(connection.api.listMyConferenceRooms(limit: 50));
  final rooms = await soft(connection.api.listConferenceRooms(limit: 50));
  final channels = await soft(connection.api.listDiscordChannels(limit: 50));
  final own = await soft(connection.api.listMeetings(upcoming: 'true', limit: 20));
  // And the meetings the person is invited to: the car joins those by
  // phone too (#939).
  final invited = await soft(connection.api.listMeetings(scope: 'invited', upcoming: 'true', limit: 20));
  final seen = <String>{};
  final meetings = [
    for (final m in [...?own?.items, ...?invited?.items])
      if (seen.add(m.id)) m,
  ];
  final me = await soft(connection.api.getBootstrap());
  return _Meetings(
    ownRooms: ownRooms?.items ?? const [],
    rooms: rooms?.items ?? const [],
    channels: channels?.items ?? const [],
    meetings: meetings,
    accountId: me?.user.id ?? '',
    extensionNumber: status.number,
  );
});

final _contactsProvider = FutureProvider<List<ContactRecord>>((ref) async {
  final snapshot = await ref.watch(contactsRepositoryProvider).loadPhonebook();
  return [...snapshot.personal, ...snapshot.company];
});

class _Meetings {
  const _Meetings({
    this.ownRooms = const [],
    this.rooms = const [],
    this.channels = const [],
    this.meetings = const [],
    this.accountId = '',
    this.extensionNumber = '',
  });

  /// The rooms the person moderates, which everyone may list (#940).
  final List<api.MyConferenceRoom> ownRooms;

  /// The rooms conference.view shows.
  final List<api.ConferenceRoom> rooms;
  final List<api.DiscordChannel> channels;
  final List<api.Meeting> meetings;
  final String accountId;
  final String extensionNumber;
}

/// What the car shows, from the app's providers. Without a car only the
/// states that decide whether the car may show anything are read.
final carStateProvider = Provider<CarState>((ref) {
  final language = ref.watch(carLanguageProvider);
  final systemsAsync = ref.watch(phoneSystemsProvider);
  final systems = systemsAsync.value;
  final active = systems?.active;
  final lockState = ref.watch(_appLockedProvider);
  // Right after a start the phone systems and the lock are still read: a call
  // asked for by voice waits for them (#981).
  if (lockState == null || (systems == null && !systemsAsync.hasError)) {
    return CarState(signedIn: false, loading: true, languageCode: language);
  }
  final locked = lockState;
  final carSystems = [
    for (final s in systems?.systems ?? const <PhoneSystem>[])
      CarPhoneSystem(
        id: s.id,
        name: s.name.isNotEmpty ? s.name : s.address.display,
        active: s.id == active?.id,
        signedIn: s.signedIn,
      ),
  ];
  if (active == null || !active.signedIn || locked) {
    return CarState(signedIn: active?.signedIn ?? false, locked: locked, languageCode: language, systems: carSystems);
  }
  final call = ref.watch(_callProvider).value;
  final notice = _notice(ref);
  if (!ref.watch(carConnectedProvider)) {
    return CarState(languageCode: language, systems: carSystems, notice: notice, call: _carCall(call));
  }

  final l = carStringsFor(language);
  final time = _Clock(language);
  final team = ref.watch(teamProvider).value?.snapshot;
  final colleagues = team?.colleagues ?? const <TeamColleague>[];
  // Colleagues' pictures (#1101) for the rows the car shows first, the
  // favourites and the latest calls; the team list takes those in hand.
  final pictures = <String, Uint8List>{};
  Uint8List? pictureOf(String number) {
    if (number.isEmpty) return null;
    final p = ref.watch(personPictureProvider((accountId: null, number: number, small: true)));
    if (p != null) pictures[number] = p;
    return p;
  }

  var favouriteCount = 0;
  final favourites = [
    for (final c in colleagues)
      if (team!.favouriteIds.contains(c.extensionId))
        _person(c, picture: favouriteCount++ < CarLimits.maxListItems ? pictureOf(c.number) : null),
  ];
  final recent = ref.watch(recentListProvider).value?.items ?? const <RecentCallItem>[];
  final seen = ref.watch(missedCallsSeenProvider).value;
  final vm = ref.watch(voicemailControllerProvider).value;
  final playback = ref.watch(voicemailPlaybackProvider).value;
  final meetings = ref.watch(_meetingsProvider).value ?? const _Meetings();
  final notes = ref.watch(_meetingNotesProvider);
  final status = ref.watch(myStatusProvider).value;
  final contacts = ref.watch(_contactsProvider).value ?? const <ContactRecord>[];
  final carRecent = [
    for (final (i, c) in recent.take(40).indexed)
      CarRecentCall(
        id: c.id,
        name: c.name.isNotEmpty ? c.name : formatNumber(c.number),
        number: c.canCallBack ? c.callbackNumber : '',
        kind: switch (c.kind) {
          RecentCallKind.missed => CarCallKind.missed,
          RecentCallKind.incoming => CarCallKind.incoming,
          RecentCallKind.outgoing => CarCallKind.outgoing,
        },
        time: time.when(c.startedAt),
        unseen: c.kind == RecentCallKind.missed && (seen == null || c.startedAt.isAfter(seen)),
        picture: i < CarLimits.maxListItems && !c.fax ? pictureOf(c.number) : null,
      ),
  ];
  final appL10n = _appTexts(language);

  return CarState(
    languageCode: language,
    systems: carSystems,
    notice: notice,
    favourites: favourites,
    team: [for (final c in colleagues.take(100)) _person(c, picture: pictures[c.number])],
    contacts: [
      for (final c in contacts.take(100))
        if (c.numbers.isNotEmpty)
          CarPerson(
            id: c.id,
            name: c.name,
            number: formatNumber(c.numbers.first.number),
            otherNumbers: [for (final n in c.numbers.skip(1)) CarNumber(label: n.kind, number: formatNumber(n.number))],
            detail: c.company.isEmpty ? null : c.company,
          ),
    ],
    recent: carRecent,
    voicemails: [
      for (final m in vm?.messages ?? const <VoicemailEntry>[])
        CarVoicemail(
          id: m.id,
          caller: m.displayCaller(l[CarText.noNumber]),
          number: m.hasCallerNumber ? m.callerNumber : '',
          time: time.when(m.receivedAt),
          length: _length(m.duration),
          heard: m.heard,
        ),
    ],
    playingVoicemailId: (playback != null && playback.isPlaying && (playback.sourceKey?.startsWith('msg:') ?? false))
        ? playback.sourceKey!.substring(4)
        : null,
    rooms: carRooms(meetings.ownRooms, meetings.rooms),
    channels: [
      for (final c in meetings.channels)
        if (c.connected) carChannelOf(c),
    ],
    meetings: [
      for (final m in meetings.meetings)
        if (_today(m, time))
          CarMeeting(
            id: m.id,
            title: m.kind == 'personal' ? l[CarText.yourRoom] : m.title,
            time: m.startsAt == null ? '' : time.clock(DateTime.parse(m.startsAt!)),
            live: m.liveSince != null,
            startsSoon: _soon(m),
            // The server calls the person's own extension into the meeting;
            // a locked meeting takes only its organiser.
            canJoin: carMeetingJoinable(m, accountId: meetings.accountId, extensionNumber: meetings.extensionNumber),
            note: carMeetingNote(m, accountId: meetings.accountId, failed: notes[m.id]),
          ),
    ],
    status: status == null || !status.hasExtension
        ? null
        : CarStatus(
            currentId: status.status,
            options: [
              for (final c in status.choices)
                CarStatusOption(
                  id: c.id,
                  name: statusLabel(appL10n, c.id, names: status.names),
                  presence: _presence(c.kind),
                ),
            ],
          ),
    queues: [
      for (final q in team?.queues.queues ?? const <AgentQueueItem>[])
        CarQueue(id: q.queueId, name: q.name, loggedIn: q.loggedIn, waiting: q.waiting),
    ],
    call: _carCall(call),
  );
});

/// The conference rooms the car offers: first those the person moderates
/// ([own]), then the others the phone system lists for them ([listed]).
/// Joined with one tap only when the call will ask for no PIN: a room's
/// moderators join without one; everyone else is asked as soon as the room
/// has any PIN (a room with only a moderator's PIN asks too, and takes #
/// alone), and the driver types nothing.
@visibleForTesting
List<CarRoom> carRooms(List<api.MyConferenceRoom> own, List<api.ConferenceRoom> listed) {
  final moderated = {for (final r in own) r.id};
  return [
    for (final r in own) CarRoom(id: r.id, name: r.name, number: r.number, people: r.participants, canJoin: !r.locked),
    for (final r in listed)
      if (!moderated.contains(r.id))
        CarRoom(
          id: r.id,
          name: r.name,
          number: r.number,
          people: r.participants,
          canJoin: !r.locked && !r.hasParticipantPin && !r.hasModeratorPin,
        ),
  ];
}

/// Whether the car may join [m] by phone: the server calls the person's own
/// extension into a meeting they organise, are invited to or may see
/// (`POST /api/meetings/{id}/join-by-phone`, the lobby as in the browser),
/// so they need an extension, the meeting must not have ended, and a locked
/// meeting takes only its organiser (#939).
@visibleForTesting
bool carMeetingJoinable(api.Meeting m, {required String accountId, required String extensionNumber}) =>
    extensionNumber.isNotEmpty && m.endedAt == null && (!m.locked || _organises(m, accountId));

bool _organises(api.Meeting m, String accountId) => accountId.isNotEmpty && m.organiser?.id == accountId;

/// What the car says in place of "Not by phone": "Locked" for a locked
/// meeting the person does not organise, "No phone online" after a join
/// that found none of their phones (#939).
@visibleForTesting
CarText? carMeetingNote(api.Meeting m, {required String accountId, CarText? failed}) {
  if (m.locked && !_organises(m, accountId)) return CarText.meetingLocked;
  return failed;
}

/// Notes of joins that failed, by meeting id, until the next join.
final _meetingNotesProvider = NotifierProvider<_MeetingNotes, Map<String, CarText>>(_MeetingNotes.new);

class _MeetingNotes extends Notifier<Map<String, CarText>> {
  @override
  Map<String, CarText> build() => const {};

  void put(String id, CarText? note) => state = {
    for (final e in state.entries)
      if (e.key != id) e.key: e.value,
    id: ?note,
  };
}

/// A Discord channel as the car offers it. The phone system asks only callers
/// from outside for a channel's PIN; the app calls as one of the person's
/// devices, so a channel with a PIN is joined like any other.
@visibleForTesting
CarRoom carChannelOf(api.DiscordChannel c) => CarRoom(id: c.id, name: c.name, number: c.number, people: c.calls);

CarNotice? _notice(Ref ref) {
  if (ref.watch(_onlineProvider).value == false) return CarNotice.offline;
  if (ref.watch(activeReachabilityBlockProvider) != null) return CarNotice.unreachable;
  if (ref.watch(permissionsProvider).value?.microphone == PermissionState.denied) return CarNotice.microphone;
  return null;
}

CarCall? _carCall(CallViewState? s) {
  if (s == null) return null;
  final phase = switch (s.phase) {
    _ when s.waitsForConnection => CarCallPhase.reconnecting,
    CallPhase.incoming => CarCallPhase.incoming,
    CallPhase.outgoing => CarCallPhase.outgoing,
    CallPhase.active => CarCallPhase.active,
    CallPhase.held => CarCallPhase.held,
    CallPhase.reconnecting => CarCallPhase.reconnecting,
    CallPhase.moved => null,
  };
  if (phase == null) return null;
  return CarCall(
    name: s.party.name,
    number: s.party.number,
    phase: phase,
    line: s.line,
    muted: s.muted,
    onHoldName: s.onHoldCall?.name,
    canTransfer: s.transferAllowed && s.fax == null,
    canAdd: s.transferAllowed && s.fax == null,
    fax: s.fax != null,
  );
}

CarPerson _person(TeamColleague c, {Uint8List? picture}) => CarPerson(
  id: c.extensionId,
  name: c.name,
  number: c.number,
  otherNumbers: [for (final n in c.extraNumbers) CarNumber(label: n.label, number: formatNumber(n.number))],
  presence: c.ringing ? CarPresence.ringing : _presence(c.presenceKind),
  detail: c.departmentName.isEmpty ? null : c.departmentName,
  picture: picture,
);

CarPresence _presence(PresenceKind kind) => switch (kind) {
  PresenceKind.available => CarPresence.available,
  PresenceKind.onCall => CarPresence.onCall,
  PresenceKind.away => CarPresence.away,
  PresenceKind.doNotDisturb => CarPresence.doNotDisturb,
  PresenceKind.offline => CarPresence.offline,
};

String _length(Duration d) =>
    '${d.inMinutes.toString().padLeft(2, '0')}:${(d.inSeconds % 60).toString().padLeft(2, '0')}';

bool _today(api.Meeting m, _Clock clock) {
  if (m.kind == 'personal' || m.liveSince != null) return true;
  final starts = m.startsAt == null ? null : DateTime.tryParse(m.startsAt!)?.toLocal();
  return starts != null && clock.isToday(starts);
}

/// Runs now, or starts within fifteen minutes.
bool _soon(api.Meeting m) {
  if (m.liveSince != null && m.kind != 'personal') return true;
  final starts = m.startsAt == null ? null : DateTime.tryParse(m.startsAt!)?.toLocal();
  if (starts == null) return false;
  final until = starts.difference(DateTime.now());
  return until <= const Duration(minutes: 15) && until >= const Duration(minutes: -5);
}

/// Times as the phone shows them: "09:42" today, else the day.
class _Clock {
  _Clock(String language) : _locale = language.replaceAll('_', '-');

  final String _locale;

  bool isToday(DateTime t) {
    final now = DateTime.now();
    final local = t.toLocal();
    return local.year == now.year && local.month == now.month && local.day == now.day;
  }

  String clock(DateTime t) => _format(DateFormat.Hm, t);

  String when(DateTime t) => isToday(t) ? clock(t) : _format(DateFormat.MMMd, t);

  String _format(DateFormat Function([String?]) pattern, DateTime t) {
    try {
      return pattern(_locale).format(t.toLocal());
    } on Object {
      return pattern().format(t.toLocal());
    }
  }
}

/// Hands the car its state and does what the driver asks.
class CarService {
  CarService(this._ref, this.bridge);

  final Ref _ref;
  final CarBridge bridge;
  final List<StreamSubscription<Object?>> _subs = [];

  /// Null until this run told the voice assistant anybody: it may still know
  /// the people of an earlier run.
  List<CarVoiceContact>? _donated;
  Set<String> _signedIn = const {};
  ProviderSubscription<CarState>? _stateSub;

  Future<void> start() async {
    bridge.update(_ref.read(carStateProvider));
    _subs
      ..add(bridge.commands.listen((c) => unawaited(handle(c))))
      ..add(bridge.callRequests.listen((r) => unawaited(handleVoice(r))))
      ..add(
        bridge.drivingState.listen((d) {
          _ref.read(carConnectedProvider.notifier).set(d.connected);
        }),
      );
    _stateSub = _ref.listen<CarState>(carStateProvider, (_, next) {
      bridge.update(next);
      unawaited(_donate(next));
    });
    try {
      await bridge.start(strings: carStringsFor);
      _ref.read(carConnectedProvider.notifier).set(bridge.currentDrivingState.connected);
    } on Object {
      // No car plugin on this platform (tests, desktop): nothing to show.
    }
    if (_stateSub case final sub?) await _donate(sub.read());
  }

  // The people the voice assistant may call: favourites, the team, the
  // phonebook, each once. Nobody of a phone system stays after its sign-out.
  Future<void> _donate(CarState s) async {
    if (s.loading) return;
    final blocked = s.locked || !s.signedIn;
    final signedIn = {
      for (final p in s.systems)
        if (p.signedIn) p.id,
    };
    final signedOut = !signedIn.containsAll(_signedIn);
    _signedIn = signedIn;
    // Without a car the state carries no lists: the people donated last stay.
    if (!blocked && !signedOut && s.favourites.isEmpty && s.team.isEmpty && s.contacts.isEmpty) return;
    final seen = <String>{};
    final people = [
      for (final p in [...s.favourites, ...s.team, ...s.contacts])
        if (p.number.isNotEmpty && seen.add(p.name.toLowerCase()))
          CarVoiceContact(id: p.id, name: p.name, number: p.number, phoneSystemId: s.activeSystem?.id ?? ''),
    ].take(CarLimits.maxVoiceContacts).toList();
    final last = _donated;
    final same = last == null ? people.isEmpty && s.signedIn : _sameContacts(people, last);
    if (same && !signedOut) return;
    _donated = people;
    try {
      await bridge.donateContacts(people);
    } on Object {
      // The platform has no voice assistant to tell.
    }
  }

  static bool _sameContacts(List<CarVoiceContact> a, List<CarVoiceContact> b) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (a[i] != b[i]) return false;
    }
    return true;
  }

  /// Does what a row or button on the car's screen asks.
  Future<void> handle(CarCommand command) async {
    final calls = _ref.read(callStateSourceProvider).actions;
    switch (command) {
      case CallNumber(:final number):
        await _ref.read(callStarterProvider).call(number);
      case AnswerCall():
        calls.answer();
      case DeclineCall():
        calls.decline();
      case HangUp():
        calls.hangUp();
      case SetMuted(:final muted):
        calls.setMuted(muted);
      case SetHeld(:final held):
        calls.setHeld(held);
      case SwapCalls():
        calls.swap();
      case TransferCall(:final number):
        calls.transfer(number, askFirst: false);
      case AddToCall(:final number):
        calls.addPerson(number);
      case PlayVoicemail(:final messageId):
        await _playVoicemail(messageId);
      case StopVoicemail():
        await _ref.read(voicemailPlayerProvider).stop();
      case MarkVoicemail(:final messageId, :final heard):
        await _ref.read(voicemailControllerProvider.notifier).markHeard(messageId, heard: heard);
      case DeleteVoicemail(:final messageId):
        await _deleteVoicemail(messageId);
      case SetStatus(:final statusId):
        await _ref.read(myStatusProvider.notifier).set(statusId);
      case SetQueue(:final queueId, :final loggedIn):
        await _ref.read(teamProvider.notifier).setQueueLogin(queueId, loggedIn: loggedIn, errorMessage: '');
      case JoinRoom(:final roomId):
        final known = _ref.read(_meetingsProvider).value ?? const _Meetings();
        final room = carRooms(known.ownRooms, known.rooms).where((r) => r.id == roomId).firstOrNull;
        if (room != null) await _ref.read(callStarterProvider).call(room.number);
      case JoinMeeting(:final meetingId):
        await _joinMeeting(meetingId);
      case SwitchSystem(:final systemId):
        await _ref.read(phoneSystemsProvider.notifier).setActive(systemId);
    }
  }

  /// Plays a voicemail over the car (#967). It plays as spoken media, the
  /// audio Android Auto and CarPlay send to the car's speakers (or the phone's
  /// speaker without a car), with transient focus so the radio pauses for it.
  /// The communication route Telecom steers is left alone: it carries only
  /// call audio, and a route set outside a call would follow the next call. A
  /// call that comes in pauses the message (VoicemailController).
  Future<void> _playVoicemail(String id) async {
    final entry = _ref.read(voicemailControllerProvider).value?.messages.where((m) => m.id == id).firstOrNull;
    if (entry == null) return;
    // The session is set before the sound starts; a platform without one
    // does not hold the message up.
    await carVoicemailAudio().timeout(const Duration(seconds: 1), onTimeout: () {});
    await _ref.read(voicemailControllerProvider.notifier).togglePlayMessage(entry);
  }

  Future<void> _deleteVoicemail(String id) async {
    final controller = _ref.read(voicemailControllerProvider.notifier);
    final entry = _ref.read(voicemailControllerProvider).value?.messages.where((m) => m.id == id).firstOrNull;
    if (entry == null) return;
    await controller.deleteWithUndo(entry);
    // The car has no undo bar: the message goes at once.
    await controller.commitPendingDelete();
  }

  Future<void> _joinMeeting(String id) async {
    final data = _ref.read(_meetingsProvider).value;
    final connection = await _ref.read(activeConnectionProvider.future);
    if (data == null || connection == null || data.extensionNumber.isEmpty) return;
    try {
      await connection.api.joinMeetingByPhone(id: id);
      _ref.read(_meetingNotesProvider.notifier).put(id, null);
    } on ApiException catch (e) {
      // None of the person's phones is online: the meeting says so. Any
      // other refusal shows in the meeting's state at the next refresh.
      if (e.code == 'meeting_no_phone_online') {
        _ref.read(_meetingNotesProvider.notifier).put(id, CarText.noPhoneOnline);
      }
      _ref.invalidate(_meetingsProvider);
    }
  }

  /// A call asked for by voice or a link: a known person by id or name, or a
  /// number. Only a request the platform vouches for is placed (#980); any
  /// other one opens the app on the number with its Call button.
  Future<void> handleVoice(CarCallRequest r) async {
    final number = await _numberFor(r);
    if (number == null || number.isEmpty) return;
    if (!r.trusted) {
      _ref.read(dialProvider.notifier)
        ..clear()
        ..type(number);
      _ref.read(routerProvider).go('/dial');
      return;
    }
    final system = r.phoneSystemId;
    final systems = _ref.read(phoneSystemsProvider).value;
    if (system != null &&
        system.isNotEmpty &&
        systems?.active?.id != system &&
        systems!.systems.any((s) => s.id == system && s.signedIn)) {
      await _ref.read(phoneSystemsProvider.notifier).setActive(system);
    }
    await _ref.read(callStarterProvider).call(number);
  }

  /// The number of the person asked for: by id or a unique name among the
  /// people donated, else among the team and the phonebook (read now when no
  /// car loaded them), else the number given.
  Future<String?> _numberFor(CarCallRequest r) async {
    final id = r.contactId?.trim() ?? '';
    final name = r.personName?.trim().toLowerCase() ?? '';
    String? find(List<CarVoiceContact> people) {
      if (id.isNotEmpty) {
        final byId = people.where((c) => c.id == id).firstOrNull;
        if (byId != null) return byId.number;
      }
      if (name.isEmpty) return null;
      final exact = people.where((c) => c.name.toLowerCase() == name).toList();
      if (exact.length == 1) return exact.single.number;
      final first = people.where((c) => c.name.toLowerCase().startsWith('$name ')).toList();
      return exact.isEmpty && first.length == 1 ? first.single.number : null;
    }

    final given = r.number?.trim();
    if (given != null && given.isNotEmpty) return given;
    final known = find(_donated ?? const []);
    if (known != null || (id.isEmpty && name.isEmpty)) return known;
    final people = <CarVoiceContact>[];
    try {
      final team = await _ref.read(teamProvider.future);
      people.addAll([
        for (final c in team.snapshot.colleagues)
          CarVoiceContact(id: c.extensionId, name: c.name, number: c.number, phoneSystemId: ''),
      ]);
    } on Object {
      // No team to search.
    }
    try {
      final contacts = await _ref.read(_contactsProvider.future);
      people.addAll([
        for (final c in contacts)
          if (c.numbers.isNotEmpty)
            CarVoiceContact(id: c.id, name: c.name, number: c.numbers.first.number, phoneSystemId: ''),
      ]);
    } on Object {
      // No phonebook to search.
    }
    return find(people);
  }

  void dispose() {
    _stateSub?.close();
    for (final s in _subs) {
      unawaited(s.cancel());
    }
  }
}

String _text(AppLocalizations l, CarText t) => switch (t) {
  CarText.appName => l.carAppName,
  CarText.favourites => l.carFavourites,
  CarText.recent => l.carRecent,
  CarText.voicemail => l.carVoicemail,
  CarText.more => l.carMore,
  CarText.team => l.carTeam,
  CarText.contacts => l.carContacts,
  CarText.meetings => l.carMeetings,
  CarText.status => l.carStatus,
  CarText.queues => l.carQueues,
  CarText.phoneSystem => l.carPhoneSystem,
  CarText.missed => l.carMissed,
  CarText.incoming => l.carIncoming,
  CarText.outgoing => l.carOutgoing,
  CarText.otherCalls => l.carOtherCalls,
  CarText.today => l.carToday,
  CarText.rooms => l.carRooms,
  CarText.discordChannels => l.carDiscordChannels,
  CarText.noFavourites => l.carNoFavourites,
  CarText.noCalls => l.carNoCalls,
  CarText.noVoicemail => l.carNoVoicemail,
  CarText.noColleagues => l.carNoColleagues,
  CarText.noContacts => l.carNoContacts,
  CarText.noMeetings => l.carNoMeetings,
  CarText.noQueues => l.carNoQueues,
  CarText.noNumber => l.carNoNumber,
  CarText.available => l.carAvailable,
  CarText.onCall => l.carOnCall,
  CarText.ringing => l.carRinging,
  CarText.away => l.carAway,
  CarText.doNotDisturb => l.carDoNotDisturb,
  CarText.offline => l.carOffline,
  CarText.newMessage => l.carNewMessage,
  CarText.play => l.carPlay,
  CarText.stop => l.carStop,
  CarText.callBack => l.carCallBack,
  CarText.call => l.carCall,
  CarText.markHeard => l.carMarkHeard,
  CarText.markNew => l.carMarkNew,
  CarText.delete => l.carDelete,
  CarText.incomingCall => l.carIncomingCall,
  CarText.calling => l.carCalling,
  CarText.talking => l.carTalking,
  CarText.onHold => l.carOnHold,
  CarText.reconnecting => l.carReconnecting,
  CarText.muted => l.carMuted,
  CarText.calledLine => l.carCalledLine('{line}'),
  CarText.heldCall => l.carHeldCall('{name}'),
  CarText.answer => l.carAnswer,
  CarText.decline => l.carDecline,
  CarText.hangUp => l.carHangUp,
  CarText.fax => l.tabsFax,
  CarText.mute => l.carMute,
  CarText.unmute => l.carUnmute,
  CarText.hold => l.carHold,
  CarText.resume => l.carResume,
  CarText.swap => l.carSwap,
  CarText.transfer => l.carTransfer,
  CarText.addPerson => l.carAddPerson,
  CarText.transferTo => l.carTransferTo,
  CarText.addTo => l.carAddTo,
  CarText.startsAt => l.carStartsAt('{time}'),
  CarText.runningNow => l.carRunningNow,
  CarText.yourRoom => l.carYourRoom,
  CarText.peopleInRoom => l.carPeopleInRoom('{count}'),
  CarText.emptyRoom => l.carEmptyRoom,
  CarText.needsPin => l.carNeedsPin,
  CarText.notByPhone => l.carNotByPhone,
  CarText.noPhoneOnline => l.carNoPhoneOnline,
  CarText.meetingLocked => l.carMeetingLocked,
  CarText.loggedIn => l.carLoggedIn,
  CarText.loggedOut => l.carLoggedOut,
  CarText.waiting => l.carWaiting('{count}'),
  CarText.inUse => l.carInUse,
  CarText.lockedTitle => l.carLockedTitle,
  CarText.lockedText => l.carLockedText,
  CarText.signedOutTitle => l.carSignedOutTitle,
  CarText.signedOutText => l.carSignedOutText,
  CarText.offlineText => l.carOfflineText,
  CarText.unreachableText => l.carUnreachableText,
  CarText.microphoneText => l.carMicrophoneText,
};

/// The audio session of a voicemail played from the car: spoken media with
/// transient focus, so it comes out of the car and pauses the radio.
Future<void> carVoicemailAudio() async {
  try {
    final session = await AudioSession.instance;
    await session.configure(
      const AudioSessionConfiguration(
        avAudioSessionCategory: AVAudioSessionCategory.playback,
        avAudioSessionMode: AVAudioSessionMode.spokenAudio,
        androidAudioAttributes: AndroidAudioAttributes(
          contentType: AndroidAudioContentType.speech,
          usage: AndroidAudioUsage.media,
        ),
        androidAudioFocusGainType: AndroidAudioFocusGainType.gainTransient,
        androidWillPauseWhenDucked: true,
      ),
    );
  } on Object {
    // No audio session on this platform (tests, desktop).
  }
}
