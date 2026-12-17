import 'commands.dart';
import 'distraction.dart';
import 'models.dart';
import 'state.dart';
import 'strings.dart';

/// The ids of the car's screens.
abstract final class CarScreenIds {
  static const String favourites = 'favourites';
  static const String recent = 'recent';
  static const String voicemail = 'voicemail';
  static const String more = 'more';
  static const String team = 'team';
  static const String contacts = 'contacts';
  static const String meetings = 'meetings';
  static const String status = 'status';
  static const String queues = 'queues';
  static const String systems = 'systems';
  static const String call = 'call';
  static const String incoming = 'incoming';
  static const String transfer = 'pick/transfer';
  static const String add = 'pick/add';
  static const String notice = 'notice';

  static String person(String id) => 'person/$id';
  static String message(String id) => 'vm/$id';
}

/// Builds every car screen from [state] in the person's language.
///
/// [maxListItems] is the car's limit for a list (CarPlay's
/// `CPListTemplate.maximumItemCount`, Android Auto's `ConstraintManager`
/// list limit), clamped to 12. Every task takes at most three screens: a tab,
/// a list it opens, and a person's numbers or a call's targets.
CarModel buildCarModel(CarState state, CarStrings strings, {int maxListItems = CarLimits.defaultListItems}) {
  final limit = CarLimits.clampListItems(maxListItems);
  return _Builder(state, strings, limit).build();
}

class _Builder {
  _Builder(this.s, this.t, this.limit);

  final CarState s;
  final CarStrings t;
  final int limit;
  final List<CarScreen> _screens = <CarScreen>[];

  CarModel build() {
    // Starting: only the app's name until it knows whether it may show more.
    if (s.loading) return _notice(t[CarText.appName], null, blocked: true);
    if (s.locked) return _notice(t[CarText.lockedTitle], t[CarText.lockedText], blocked: true);
    if (!s.signedIn || s.notice == CarNotice.signedOut) {
      return _notice(t[CarText.signedOutTitle], t[CarText.signedOutText], blocked: true);
    }
    final notice = s.notice;
    if (notice != null && s.call == null) {
      final text = switch (notice) {
        CarNotice.offline => t[CarText.offlineText],
        CarNotice.unreachable => t[CarText.unreachableText],
        CarNotice.microphone => t[CarText.microphoneText],
        CarNotice.signedOut => t[CarText.signedOutText],
      };
      return _notice(s.activeSystem?.name ?? t[CarText.appName], text, blocked: false);
    }

    _favouritesTab();
    _recentTab();
    _voicemailTab();
    _moreTab();
    _callScreens();
    return CarModel(
      tabs: [
        CarTab(title: t[CarText.favourites], icon: CarIcon.favourite, screenId: CarScreenIds.favourites),
        CarTab(
          title: t[CarText.recent],
          icon: CarIcon.recent,
          screenId: CarScreenIds.recent,
          badge: s.recent.any((c) => c.kind == CarCallKind.missed && c.unseen),
        ),
        CarTab(
          title: t[CarText.voicemail],
          icon: CarIcon.voicemail,
          screenId: CarScreenIds.voicemail,
          badge: s.voicemails.any((v) => !v.heard),
        ),
        CarTab(title: t[CarText.more], icon: CarIcon.more, screenId: CarScreenIds.more),
      ],
      rootScreenId: CarScreenIds.favourites,
      screens: List.unmodifiable(_screens),
      languageCode: s.languageCode,
    );
  }

  CarModel _notice(String title, String? text, {required bool blocked}) => CarModel(
    rootScreenId: CarScreenIds.notice,
    screens: [CarScreen(id: CarScreenIds.notice, kind: CarScreenKind.message, title: title, message: text)],
    blocked: blocked,
    languageCode: s.languageCode,
  );

  void _add(CarScreen screen) => _screens.add(screen);

  // The first tab: the call now, a meeting that starts soon, the favourites.
  void _favouritesTab() {
    final pinned = <CarItem>[];
    final call = s.call;
    if (call != null) pinned.add(_callRow(call));
    final soon = s.meetings.where((m) => m.startsSoon && m.canJoin).firstOrNull;
    if (soon != null) {
      pinned.add(
        CarItem(
          id: 'soon/${soon.id}',
          title: soon.title,
          texts: [_meetingWhen(soon)],
          icon: CarIcon.meeting,
          actionId: JoinMeeting(soon.id).id,
        ),
      );
    }
    final room = limit - pinned.length;
    final people = s.favourites.take(room < 0 ? 0 : room).map((p) => _personRow('f', p, showPresence: true)).toList();
    _add(
      CarScreen(
        id: CarScreenIds.favourites,
        title: t[CarText.favourites],
        sections: [
          if (pinned.isNotEmpty) CarSection(items: pinned),
          if (people.isNotEmpty) CarSection(title: pinned.isEmpty ? null : t[CarText.favourites], items: people),
        ],
        emptyText: t[CarText.noFavourites],
      ),
    );
  }

  CarItem _callRow(CarCall call) {
    if (call.phase == CarCallPhase.incoming) {
      return CarItem(
        id: 'call',
        title: call.name,
        texts: [t[CarText.incomingCall], if (call.line case final line? when line.isNotEmpty) _calledLine(line)],
        icon: CarIcon.callIncoming,
        screenId: CarScreenIds.incoming,
      );
    }
    return CarItem(
      id: 'call',
      title: call.name,
      texts: [_phaseText(call)],
      icon: CarIcon.call,
      screenId: CarScreenIds.call,
    );
  }

  String _calledLine(String line) => t.format(CarText.calledLine, {'line': line});

  String _phaseText(CarCall call) {
    if (call.fax) return t[CarText.fax];
    final phase = switch (call.phase) {
      CarCallPhase.incoming => t[CarText.incomingCall],
      CarCallPhase.outgoing => t[CarText.calling],
      CarCallPhase.active => t[CarText.talking],
      CarCallPhase.held => t[CarText.onHold],
      CarCallPhase.reconnecting => t[CarText.reconnecting],
    };
    return call.muted ? formatAttributeLine([phase, t[CarText.muted]]) : phase;
  }

  // A person: one number calls at once, more open their numbers.
  CarItem _personRow(String origin, CarPerson p, {bool showPresence = false}) {
    final key = '$origin:${p.id}';
    final presence = showPresence ? _presenceText(p.presence) : null;
    final texts = <String>[
      formatAttributeLine([presence, p.number.isEmpty ? null : p.number]),
    ];
    if (p.otherNumbers.isNotEmpty && p.number.isNotEmpty) {
      _add(
        CarScreen(
          id: CarScreenIds.person(key),
          title: p.name,
          sections: [
            CarSection(
              items: [
                CarItem(
                  id: 'n0',
                  title: p.number,
                  texts: [t[CarText.call]],
                  icon: CarIcon.call,
                  actionId: CallNumber(p.number, name: p.name).id,
                ),
                for (final (i, n) in p.otherNumbers.take(CarLimits.maxOtherNumbers).indexed)
                  CarItem(
                    id: 'n${i + 1}',
                    title: n.number,
                    texts: [n.label],
                    icon: CarIcon.call,
                    actionId: CallNumber(n.number, name: p.name).id,
                  ),
              ],
            ),
          ],
        ),
      );
      return CarItem(
        id: key,
        title: p.name,
        texts: texts,
        icon: _presenceIcon(p.presence, fallback: CarIcon.person),
        screenId: CarScreenIds.person(key),
        picture: p.picture,
      );
    }
    return CarItem(
      id: key,
      title: p.name,
      texts: texts,
      icon: _presenceIcon(p.presence, fallback: CarIcon.call),
      actionId: p.number.isEmpty ? null : CallNumber(p.number, name: p.name).id,
      picture: p.picture,
    );
  }

  String? _presenceText(CarPresence p) => switch (p) {
    CarPresence.available => t[CarText.available],
    CarPresence.onCall => t[CarText.onCall],
    CarPresence.ringing => t[CarText.ringing],
    CarPresence.away => t[CarText.away],
    CarPresence.doNotDisturb => t[CarText.doNotDisturb],
    CarPresence.offline => t[CarText.offline],
    CarPresence.unknown => null,
  };

  CarIcon _presenceIcon(CarPresence p, {required CarIcon fallback}) => switch (p) {
    CarPresence.available => CarIcon.available,
    CarPresence.onCall || CarPresence.ringing => CarIcon.onCall,
    CarPresence.away => CarIcon.away,
    CarPresence.doNotDisturb => CarIcon.doNotDisturb,
    CarPresence.offline => CarIcon.offline,
    CarPresence.unknown => fallback,
  };

  // Recent calls, missed ones on top.
  void _recentTab() {
    final missed = s.recent.where((c) => c.kind == CarCallKind.missed).toList();
    final other = s.recent.where((c) => c.kind != CarCallKind.missed).toList();
    final missedShown = missed.take(limit).toList();
    final otherShown = other.take(limit - missedShown.length).toList();
    _add(
      CarScreen(
        id: CarScreenIds.recent,
        title: t[CarText.recent],
        sections: [
          if (missedShown.isNotEmpty) CarSection(title: t[CarText.missed], items: missedShown.map(_recentRow).toList()),
          if (otherShown.isNotEmpty)
            CarSection(
              title: missedShown.isEmpty ? null : t[CarText.otherCalls],
              items: otherShown.map(_recentRow).toList(),
            ),
        ],
        emptyText: t[CarText.noCalls],
      ),
    );
  }

  CarItem _recentRow(CarRecentCall c) {
    final kind = switch (c.kind) {
      CarCallKind.missed => t[CarText.missed],
      CarCallKind.incoming => t[CarText.incoming],
      CarCallKind.outgoing => t[CarText.outgoing],
    };
    return CarItem(
      id: 'r:${c.id}',
      title: c.name,
      texts: [
        formatAttributeLine([kind, c.time, if (c.number.isEmpty) t[CarText.noNumber]]),
      ],
      icon: switch (c.kind) {
        CarCallKind.missed => CarIcon.callMissed,
        CarCallKind.incoming => CarIcon.callIncoming,
        CarCallKind.outgoing => CarIcon.callOutgoing,
      },
      actionId: c.number.isEmpty ? null : CallNumber(c.number, name: c.name).id,
      picture: c.picture,
    );
  }

  void _voicemailTab() {
    final shown = s.voicemails.take(limit).toList();
    _add(
      CarScreen(
        id: CarScreenIds.voicemail,
        title: t[CarText.voicemail],
        sections: [
          if (shown.isNotEmpty)
            CarSection(
              items: [
                for (final v in shown)
                  CarItem(
                    id: 'v:${v.id}',
                    title: v.caller,
                    texts: [
                      formatAttributeLine([if (!v.heard) t[CarText.newMessage], v.time, v.length]),
                    ],
                    icon: s.playingVoicemailId == v.id ? CarIcon.play : CarIcon.voicemail,
                    screenId: CarScreenIds.message(v.id),
                  ),
              ],
            ),
        ],
        emptyText: t[CarText.noVoicemail],
      ),
    );
    for (final v in shown) {
      final playing = s.playingVoicemailId == v.id;
      _add(
        CarScreen(
          id: CarScreenIds.message(v.id),
          title: v.caller,
          sections: [
            CarSection(
              items: [
                CarItem(
                  id: 'play',
                  title: playing ? t[CarText.stop] : t[CarText.play],
                  texts: [
                    formatAttributeLine([v.time, v.length]),
                  ],
                  icon: playing ? CarIcon.stop : CarIcon.play,
                  actionId: playing ? const StopVoicemail().id : PlayVoicemail(v.id).id,
                ),
                if (v.number.isNotEmpty)
                  CarItem(
                    id: 'callback',
                    title: t[CarText.callBack],
                    texts: [v.number],
                    icon: CarIcon.call,
                    actionId: CallNumber(v.number, name: v.caller).id,
                  ),
                CarItem(
                  id: 'heard',
                  title: v.heard ? t[CarText.markNew] : t[CarText.markHeard],
                  icon: CarIcon.heard,
                  actionId: MarkVoicemail(v.id, heard: !v.heard).id,
                ),
                CarItem(
                  id: 'delete',
                  title: t[CarText.delete],
                  icon: CarIcon.delete,
                  actionId: DeleteVoicemail(v.id).id,
                ),
              ],
            ),
          ],
        ),
      );
    }
  }

  void _moreTab() {
    final rows = <CarItem>[
      CarItem(id: 'team', title: t[CarText.team], icon: CarIcon.team, screenId: CarScreenIds.team),
      CarItem(id: 'contacts', title: t[CarText.contacts], icon: CarIcon.contacts, screenId: CarScreenIds.contacts),
      CarItem(
        id: 'meetings',
        title: t[CarText.meetings],
        texts: [
          if (s.meetings.where((m) => m.canJoin).firstOrNull case final next?)
            formatAttributeLine([next.title, _meetingWhen(next)]),
        ],
        icon: CarIcon.meeting,
        screenId: CarScreenIds.meetings,
      ),
      if (s.status case final status?)
        CarItem(
          id: 'status',
          title: t[CarText.status],
          texts: [status.options.where((o) => o.id == status.currentId).firstOrNull?.name ?? ''],
          icon: CarIcon.status,
          screenId: CarScreenIds.status,
        ),
      if (s.queues.isNotEmpty)
        CarItem(
          id: 'queues',
          title: t[CarText.queues],
          texts: [s.queues.any((q) => q.loggedIn) ? t[CarText.loggedIn] : t[CarText.loggedOut]],
          icon: CarIcon.queue,
          screenId: CarScreenIds.queues,
        ),
      if (s.systems.length > 1)
        CarItem(
          id: 'systems',
          title: t[CarText.phoneSystem],
          texts: [s.activeSystem?.name ?? ''],
          icon: CarIcon.phoneSystem,
          screenId: CarScreenIds.systems,
        ),
    ];
    _add(
      CarScreen(
        id: CarScreenIds.more,
        title: t[CarText.more],
        sections: [CarSection(items: rows)],
      ),
    );

    _peopleScreen(
      CarScreenIds.team,
      t[CarText.team],
      'c',
      _byPresence(s.team),
      t[CarText.noColleagues],
      showPresence: true,
    );
    _peopleScreen(CarScreenIds.contacts, t[CarText.contacts], 'p', s.contacts, t[CarText.noContacts]);
    _meetingsScreen();
    _statusScreen();
    _queuesScreen();
    _systemsScreen();
  }

  // Free colleagues first, then on a call, away, do not disturb, offline.
  List<CarPerson> _byPresence(List<CarPerson> people) {
    int rank(CarPresence p) => switch (p) {
      CarPresence.available => 0,
      CarPresence.ringing => 1,
      CarPresence.onCall => 2,
      CarPresence.away => 3,
      CarPresence.doNotDisturb => 4,
      CarPresence.unknown => 5,
      CarPresence.offline => 6,
    };
    final indexed = people.indexed.toList()
      ..sort((a, b) {
        final r = rank(a.$2.presence).compareTo(rank(b.$2.presence));
        return r != 0 ? r : a.$1.compareTo(b.$1);
      });
    return [for (final e in indexed) e.$2];
  }

  void _peopleScreen(
    String id,
    String title,
    String origin,
    List<CarPerson> people,
    String empty, {
    bool showPresence = false,
  }) {
    final rows = people.take(limit).map((p) => _personRow(origin, p, showPresence: showPresence)).toList();
    _add(
      CarScreen(
        id: id,
        title: title,
        sections: [if (rows.isNotEmpty) CarSection(items: rows)],
        emptyText: empty,
      ),
    );
  }

  String _meetingWhen(CarMeeting m) {
    if (m.live) return t[CarText.runningNow];
    if (m.time.isEmpty) return t[CarText.yourRoom];
    return t.format(CarText.startsAt, {'time': m.time});
  }

  void _meetingsScreen() {
    final meetings = s.meetings.take(limit).toList();
    final rooms = s.rooms.take(limit - meetings.length).toList();
    final channels = s.channels.take(limit - meetings.length - rooms.length).toList();
    _add(
      CarScreen(
        id: CarScreenIds.meetings,
        title: t[CarText.meetings],
        sections: [
          if (meetings.isNotEmpty)
            CarSection(
              title: t[CarText.today],
              items: [
                for (final m in meetings)
                  CarItem(
                    id: 'm:${m.id}',
                    title: m.title,
                    texts: [
                      formatAttributeLine([
                        _meetingWhen(m),
                        if (m.note != null) t[m.note!] else if (!m.canJoin) t[CarText.notByPhone],
                      ]),
                    ],
                    icon: CarIcon.meeting,
                    actionId: m.canJoin ? JoinMeeting(m.id).id : null,
                  ),
              ],
            ),
          if (rooms.isNotEmpty)
            CarSection(
              title: t[CarText.rooms],
              items: [
                for (final r in rooms)
                  CarItem(
                    id: 'room:${r.id}',
                    title: r.name,
                    texts: [
                      formatAttributeLine([
                        r.number,
                        if (!r.canJoin)
                          t[CarText.needsPin]
                        else if (r.people > 0)
                          t.format(CarText.peopleInRoom, {'count': r.people})
                        else
                          t[CarText.emptyRoom],
                      ]),
                    ],
                    icon: CarIcon.conference,
                    actionId: r.canJoin ? JoinRoom(r.id).id : null,
                  ),
              ],
            ),
          if (channels.isNotEmpty)
            CarSection(
              title: t[CarText.discordChannels],
              items: [
                for (final c in channels)
                  CarItem(
                    id: 'discord:${c.id}',
                    title: c.name,
                    texts: [
                      formatAttributeLine([
                        c.number,
                        if (c.people > 0) t.format(CarText.peopleInRoom, {'count': c.people}) else t[CarText.emptyRoom],
                      ]),
                    ],
                    icon: CarIcon.conference,
                    actionId: c.canJoin ? CallNumber(c.number, name: c.name).id : null,
                  ),
              ],
            ),
        ],
        emptyText: t[CarText.noMeetings],
      ),
    );
  }

  void _statusScreen() {
    final status = s.status;
    if (status == null) return;
    _add(
      CarScreen(
        id: CarScreenIds.status,
        title: t[CarText.status],
        sections: [
          CarSection(
            items: [
              for (final o in status.options.take(limit))
                CarItem(
                  id: 's:${o.id}',
                  title: o.name,
                  icon: o.id == status.currentId
                      ? CarIcon.selected
                      : _presenceIcon(o.presence, fallback: CarIcon.status),
                  selected: o.id == status.currentId,
                  actionId: o.id == status.currentId ? null : SetStatus(o.id).id,
                ),
            ],
          ),
        ],
      ),
    );
  }

  void _queuesScreen() {
    if (s.queues.isEmpty) return;
    _add(
      CarScreen(
        id: CarScreenIds.queues,
        title: t[CarText.queues],
        sections: [
          CarSection(
            items: [
              for (final q in s.queues.take(limit))
                CarItem(
                  id: 'q:${q.id}',
                  title: q.name,
                  texts: [
                    formatAttributeLine([
                      q.loggedIn ? t[CarText.loggedIn] : t[CarText.loggedOut],
                      if (q.waiting case final n? when n > 0) t.format(CarText.waiting, {'count': n}),
                    ]),
                  ],
                  icon: q.loggedIn ? CarIcon.selected : CarIcon.queue,
                  selected: q.loggedIn,
                  actionId: SetQueue(q.id, loggedIn: !q.loggedIn).id,
                ),
            ],
          ),
        ],
        emptyText: t[CarText.noQueues],
      ),
    );
  }

  void _systemsScreen() {
    if (s.systems.length < 2) return;
    _add(
      CarScreen(
        id: CarScreenIds.systems,
        title: t[CarText.phoneSystem],
        sections: [
          CarSection(
            items: [
              for (final p in s.systems.take(limit))
                CarItem(
                  id: 'sys:${p.id}',
                  title: p.name,
                  texts: [if (p.active) t[CarText.inUse] else if (!p.signedIn) t[CarText.signedOutTitle]],
                  icon: p.active ? CarIcon.selected : CarIcon.phoneSystem,
                  selected: p.active,
                  actionId: p.active || !p.signedIn ? null : SwitchSystem(p.id).id,
                ),
            ],
          ),
        ],
      ),
    );
  }

  // The call now: an incoming call to answer or decline, a call to control,
  // and the people to transfer it to or add.
  void _callScreens() {
    final call = s.call;
    if (call == null) return;
    if (call.phase == CarCallPhase.incoming) {
      _add(
        CarScreen(
          id: CarScreenIds.incoming,
          kind: CarScreenKind.pane,
          title: t[CarText.incomingCall],
          message: formatAttributeLine([
            call.name,
            if (call.line case final line? when line.isNotEmpty) _calledLine(line),
          ]),
          buttons: [
            CarButton(actionId: const AnswerCall().id, title: t[CarText.answer], icon: CarIcon.answer, primary: true),
            CarButton(actionId: const DeclineCall().id, title: t[CarText.decline], icon: CarIcon.decline),
          ],
        ),
      );
      return;
    }
    final talking = call.phase == CarCallPhase.active || call.phase == CarCallPhase.held;
    final rows = <CarItem>[
      if (!call.fax) ..._controls(call, talking),
      CarItem(id: 'hangup', title: t[CarText.hangUp], icon: CarIcon.hangUp, actionId: const HangUp().id),
    ];
    _add(
      CarScreen(
        id: CarScreenIds.call,
        title: call.name,
        sections: [
          CarSection(
            items: [
              CarItem(id: 'state', title: _phaseText(call), texts: [if (call.number != call.name) call.number]),
              ...rows,
            ].take(limit).toList(),
          ),
        ],
      ),
    );
    if (!talking || call.fax) return;
    _callTargets(call);
  }

  /// Mute, hold, swap, transfer and add for a call of people; a fax call has
  /// none of them.
  List<CarItem> _controls(CarCall call, bool talking) => [
    CarItem(
      id: 'mute',
      title: call.muted ? t[CarText.unmute] : t[CarText.mute],
      icon: call.muted ? CarIcon.unmute : CarIcon.mute,
      selected: call.muted,
      actionId: SetMuted(muted: !call.muted).id,
    ),
    if (talking)
      CarItem(
        id: 'hold',
        title: call.phase == CarCallPhase.held ? t[CarText.resume] : t[CarText.hold],
        icon: call.phase == CarCallPhase.held ? CarIcon.resume : CarIcon.hold,
        selected: call.phase == CarCallPhase.held,
        actionId: SetHeld(held: call.phase != CarCallPhase.held).id,
      ),
    if (call.onHoldName case final held? when talking)
      CarItem(
        id: 'swap',
        title: t[CarText.swap],
        texts: [
          t.format(CarText.heldCall, {'name': held}),
        ],
        icon: CarIcon.swap,
        actionId: const SwapCalls().id,
      ),
    if (talking && call.canTransfer)
      CarItem(id: 'transfer', title: t[CarText.transfer], icon: CarIcon.transfer, screenId: CarScreenIds.transfer),
    if (call.phase == CarCallPhase.active && call.canAdd && call.onHoldName == null)
      CarItem(id: 'add', title: t[CarText.addPerson], icon: CarIcon.addPerson, screenId: CarScreenIds.add),
  ];

  void _callTargets(CarCall call) {
    final targets = _targets(call);
    _add(
      CarScreen(
        id: CarScreenIds.transfer,
        title: t[CarText.transferTo],
        sections: [
          if (targets.isNotEmpty)
            CarSection(
              items: [
                for (final (name, number) in targets)
                  CarItem(
                    id: 't:$number',
                    title: name,
                    texts: [if (name != number) number],
                    icon: CarIcon.transfer,
                    actionId: TransferCall(number).id,
                  ),
              ],
            ),
        ],
        emptyText: t[CarText.noFavourites],
      ),
    );
    _add(
      CarScreen(
        id: CarScreenIds.add,
        title: t[CarText.addTo],
        sections: [
          if (targets.isNotEmpty)
            CarSection(
              items: [
                for (final (name, number) in targets)
                  CarItem(
                    id: 'a:$number',
                    title: name,
                    texts: [if (name != number) number],
                    icon: CarIcon.addPerson,
                    actionId: AddToCall(number).id,
                  ),
              ],
            ),
        ],
        emptyText: t[CarText.noFavourites],
      ),
    );
  }

  // Favourites, then the numbers of recent calls, each number once, without
  // the person on the call.
  List<(String, String)> _targets(CarCall call) {
    final seen = <String>{_digits(call.number)};
    final out = <(String, String)>[];
    void add(String name, String number) {
      final key = _digits(number);
      if (number.isEmpty || key.isEmpty || !seen.add(key) || out.length >= limit) return;
      out.add((name, number));
    }

    for (final p in s.favourites) {
      add(p.name, p.number);
    }
    for (final c in s.recent) {
      add(c.name, c.number);
    }
    return out;
  }

  static String _digits(String number) => number.replaceAll(RegExp(r'[^0-9+*#]'), '');
}
