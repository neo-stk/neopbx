import 'dart:async';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/foundation.dart';

/// Why a signed-in phone system has no phone registered here.
enum PhoneProblem {
  /// The server does not answer, or not yet.
  network,

  /// The server answers, but not with what a registration needs.
  server,

  /// The stored sign-in cannot be read (a locked keyring).
  signInUnreadable,
  deviceDisabled,
  deviceRemoved,
  deviceLimit,
  replaced,
  refused,
  signedOut;

  static PhoneProblem of(ce.CallEngineErrorCode code) => switch (code) {
    ce.CallEngineErrorCode.server => server,
    ce.CallEngineErrorCode.deviceDisabled => deviceDisabled,
    ce.CallEngineErrorCode.deviceRemoved => deviceRemoved,
    ce.CallEngineErrorCode.deviceLimit => deviceLimit,
    ce.CallEngineErrorCode.replaced => replaced,
    ce.CallEngineErrorCode.registrationRefused => refused,
    ce.CallEngineErrorCode.signedOut => signedOut,
    _ => network,
  };

  /// Whether trying again by itself can help and harms nobody. A device somebody removed comes back
  /// only when the person asks, and two apps on one device would take it from each other without end.
  /// A refused registration is a wrong password to the server, and enough of them block the address
  /// the whole office shares (docs/security.md). The others end at the server's own answer, before
  /// Asterisk, and count as no failed sign-in.
  bool get triesAgain => this != deviceRemoved && this != replaced && this != refused;
}

/// The phone systems whose phone should be registered here and is not, and why. A problem is told
/// once it has lasted [tellAfter], so a reconnect of a few seconds stays quiet.
class PhoneWatch {
  PhoneWatch({this.tellAfter = const Duration(seconds: 15)});

  final Duration tellAfter;
  final _missing = <String, _Missing>{};
  final _told = ValueNotifier<Map<String, PhoneProblem>>(const {});

  /// What the app says now, by phone system.
  ValueListenable<Map<String, PhoneProblem>> get told => _told;

  /// Every phone system without its phone, told or not yet.
  Iterable<String> get missingIds => _missing.keys;

  /// The phone of [systemId] is not registered; [problem] stays until another one is known.
  void missing(String systemId, [PhoneProblem? problem]) {
    final entry = _missing[systemId] ??= _Missing();
    entry.problem = problem ?? entry.problem;
    entry.timer ??= Timer(tellAfter, () {
      entry.due = true;
      _tell();
    });
    if (entry.due) _tell();
  }

  /// The phone of [systemId] is registered, or none is wanted.
  void settled(String systemId) {
    final entry = _missing.remove(systemId);
    if (entry == null) return;
    entry.timer?.cancel();
    if (entry.due) _tell();
  }

  /// Counts from now again: a phone's app comes back to the screen and registers in a moment.
  void restart() {
    final waiting = {for (final MapEntry(:key, :value) in _missing.entries) key: value.problem};
    waiting.keys.forEach(settled);
    waiting.forEach(missing);
  }

  void _tell() {
    final now = {
      for (final MapEntry(:key, :value) in _missing.entries)
        if (value.due) key: value.problem ?? PhoneProblem.network,
    };
    if (!mapEquals(now, _told.value)) _told.value = Map.unmodifiable(now);
  }

  void dispose() {
    for (final entry in _missing.values) {
      entry.timer?.cancel();
    }
    _missing.clear();
    _told.dispose();
  }
}

class _Missing {
  Timer? timer;
  bool due = false;
  PhoneProblem? problem;
}
