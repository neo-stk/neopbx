import 'dart:async';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:telecom/telecom.dart' as tc;

import '../../app/providers.dart';
import '../../core/api/app_session.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/desktop_connectivity.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/phone_platform.dart';
import '../desktop/backed_sound_player.dart';
import '../desktop/desktop_tone_player.dart';
import '../desktop/system_do_not_disturb.dart';
import '../recent/recent_providers.dart';
import '../settings/settings_providers.dart';
import '../team/pictures.dart';
import '../updates/app_updates.dart' show directBuildProvider;
import 'call_reply.dart';
import 'call_devices.dart';
import 'call_service.dart';
import 'call_state.dart';
import 'call_tones.dart';
import 'phone_watch.dart';

/// Places a call from the dial pad, a row or a detail page.
abstract interface class CallStarter {
  /// [target] is what the person chose: an extension, a number as typed.
  Future<void> call(String target);
}

class NoCallStarter implements CallStarter {
  const NoCallStarter();

  @override
  Future<void> call(String target) async {}
}

/// Platform telecom integration (CallKit on iOS, ConnectionService on Android).
final telecomProvider = Provider<tc.Telecom>((ref) {
  final telecom = tc.PlatformTelecom();
  ref.onDispose(() => unawaited(telecom.dispose()));
  return telecom;
});

/// Phone dialer, country code and readable phone model.
final phoneDialerProvider = Provider<PhoneDialer>((ref) => const PlatformPhoneDialer());

/// Live network change stream for SIP reconnect and ICE restart.
final connectivityMonitorProvider = Provider<ce.ConnectivityMonitor>((ref) {
  if (isDesktopPlatform) {
    final monitor = DesktopConnectivityMonitor(
      servers: () => [
        for (final s in ref.read(phoneSystemsProvider).value?.systems ?? const <PhoneSystem>[])
          if (s.signedIn) s.address.uri.host,
      ],
    );
    ref.onDispose(() => unawaited(monitor.dispose()));
    return monitor;
  }
  final monitor = PlatformConnectivityMonitor();
  ref.onDispose(() => unawaited(monitor.dispose()));
  return monitor;
});

/// The system's own sound player on a computer (the ring tones, and the
/// outputs they can ring on); none on a phone.
final soundPlayerProvider = Provider<SoundPlayer?>(
  (ref) => switch (defaultTargetPlatform) {
    TargetPlatform.windows => ChannelSoundPlayer(),
    // The chosen output through the runner, just_audio on the system's own when that cannot play
    TargetPlatform.macOS => BackedSoundPlayer(
      primary: ChannelSoundPlayer(null, false)
        ..microphoneAllowed = () => macMicrophoneAllowed(ref.read(appPermissionsProvider)),
      backup: JustAudioSoundPlayer(),
    ),
    TargetPlatform.linux => LinuxSoundPlayer(),
    _ => null,
  },
);

/// Whether the app may use the microphone: asked only, never requested, so a
/// ring never makes macOS ask (P160). An answer that does not come is no.
Future<bool> macMicrophoneAllowed(AppPermissions permissions) async {
  try {
    return await permissions.microphoneStatus() == PermissionState.granted;
  } on Object {
    return false;
  }
}

/// Whether the last tone played on the computer's own output because the
/// chosen one was not there (#1291).
final soundFellBackProvider = NotifierProvider<SoundFellBack, bool>(SoundFellBack.new);

class SoundFellBack extends Notifier<bool> {
  @override
  bool build() {
    final player = ref.watch(soundPlayerProvider);
    if (player == null) return false;
    void follow() => state = player.fellBack.value;
    player.fellBack.addListener(follow);
    ref.onDispose(() => player.fellBack.removeListener(follow));
    return player.fellBack.value;
  }
}

/// The outputs a computer can ring on; none where there is no list.
final soundDevicesProvider = FutureProvider<List<SoundDevice>>((ref) async {
  final player = ref.watch(soundPlayerProvider);
  return player == null ? const [] : player.devices();
});

/// Ringback, ringtone and speaker test tone player.
/// The tone player of a computer: the system's own sound player, the ringer
/// on the output picked in Settings.
DesktopTonePlayer desktopTonePlayer(Ref ref) => DesktopTonePlayer(
  ref.read(soundPlayerProvider)!,
  // A call that rings right after the start waits for the saved settings
  // (they load in milliseconds), at most a second.
  ringDevice: () async {
    try {
      final settings = await ref.read(callSettingsProvider.future).timeout(const Duration(seconds: 1));
      return settings.ringDevice;
    } on Object {
      return ref.read(callSettingsProvider).value?.ringDevice;
    }
  },
  ringVolume: () => ref.read(callSettingsProvider).value?.ringVolume ?? 1,
  speaker: () => ref.read(callSettingsProvider).value?.speaker,
);

final callTonePlayerProvider = Provider<CallTonePlayer>((ref) {
  // just_audio plays on Android and iOS; a computer plays the tones with
  // the system's own player, the ringer on the output picked in Settings.
  final fallback = switch (defaultTargetPlatform) {
    TargetPlatform.windows || TargetPlatform.linux || TargetPlatform.macOS => desktopTonePlayer(ref),
    _ => JustAudioCallTonePlayer(),
  };
  final player = TelecomCallTonePlayer(
    telecom: ref.watch(telecomProvider),
    fallback: fallback,
    systemPlaysCallWaiting: !isDesktopPlatform,
  );
  ref.onDispose(() => unawaited(player.dispose()));
  return player;
});

/// Optional test override for creating [ce.CallEngine] instances inside [MobileCallService].
final callEngineBuilderProvider = Provider<CallEngineBuilder?>((ref) => null);

/// The app's single call service owning [ce.CallEngine] per phone system and
/// bridging [tc.Telecom].
/// Hang-ups that wait for their phone system's server, for Quit (#2324).
abstract interface class WaitingHangups {
  bool get hasPendingHangups;

  /// [hasPendingHangups] each time it may have changed.
  Stream<bool> get pendingChanges;

  /// Waits at most [limit]: true when no hang-up waits any more.
  Future<bool> sendWaitingHangups(Duration limit);
}

final waitingHangupsProvider = Provider<WaitingHangups>((ref) => ref.watch(mobileCallServiceProvider));

/// Whether an emergency call is up on a phone system, by its id.
final emergencyUpProvider = Provider<bool Function(String systemId)>(
  (ref) => ref.watch(mobileCallServiceProvider).emergencyUpOn,
);

/// Whether one is up on any phone system, also on one signed out or removed during the call.
final anyEmergencyUpProvider = Provider<bool Function()>((ref) {
  final calls = ref.watch(mobileCallServiceProvider);
  return () => calls.emergencyUp;
});

final mobileCallServiceProvider = Provider<MobileCallService>((ref) {
  final service = MobileCallService(
    telecom: ref.watch(telecomProvider),
    permissions: ref.watch(appPermissionsProvider),
    phoneDialer: ref.watch(phoneDialerProvider),
    connectivity: ref.watch(connectivityMonitorProvider),
    tonePlayer: ref.watch(callTonePlayerProvider),
    engineBuilder: ref.watch(callEngineBuilderProvider),
    devices: ref.watch(callDevicesProvider),
    onMissedCall: (systemId, party) async {
      final activeId = ref.read(activeSystemProvider)?.id;
      final notifyMissed = ref.read(notificationSettingsProvider).value?.missedCalls ?? true;
      if (activeId == systemId && notifyMissed) {
        ref.invalidate(recentListProvider);
      }
    },
    onReplyMessage: (systemId, party, text) => _sendReplyToCaller(ref, systemId, party, text),
    onOpenMicrophoneSettings: () => ref.read(permissionsProvider.notifier).openAppSettings(),
    signInAfterCall: (systemId) =>
        ref.read(systemReachabilityProvider)[systemId]?.kind == AppReachabilityKind.signInAfterCall,
    signOutPending: (systemId) => ref.read(pendingSignOutsProvider).containsKey(systemId),
    onSignedOut: (systemId, sessionId) => ref
        .read(phoneSystemsProvider.notifier)
        .markSignedOut(
          systemId,
          reason: AppSignOutReason.refreshRefused,
          session: sessionId == null ? null : (sessionId: sessionId, keyId: ''),
        ),
    // The busy and ended tones play this long before the call leaves Telecom.
    endToneHold: const Duration(milliseconds: 1500),
    emergencyToPhoneDialer: !isDesktopPlatform,
    preferences: ref.watch(preferencesProvider),
    ringsItself: isDesktopPlatform,
    onEmergencyCall: () => ref.read(lastEmergencyCallProvider.notifier).up(),
    mayRing: isDesktopPlatform ? () async => !await SystemDoNotDisturb().active() : null,
    callerPicture: (systemId, number) => callerPicture(ref, systemId, number),
    screenShown: _screenShownAtStart(),
    onVibrate: () async {
      // Android's ringer vibrates as the phone is set to (CallRinger.kt).
      if (defaultTargetPlatform == TargetPlatform.android) return;
      try {
        await HapticFeedback.vibrate();
      } on Object {
        // Ignore on hosts without vibration hardware.
      }
    },
  );

  // Longer than the time Android may let the phone sleep between two looks
  // at the connection (StayConnected.kt); set before the first one is made
  if (ref.watch(directBuildProvider)) service.registerExpires = const Duration(minutes: 20);

  void syncFromSystems(PhoneSystems? systems) {
    if (systems == null) return;
    unawaited(
      service.syncSystems(
        systems.systems,
        activeSystemId: systems.activeId,
        connectionFor: (id) async {
          try {
            // One that could not be made stays so until it is asked for anew
            final last = ref.read(connectionProvider(id));
            if (!last.isLoading && last.value == null) ref.invalidate(connectionProvider(id));
            // A keyring that waits at its prompt does not hold up the other phone systems
            return await ref.read(connectionProvider(id).future).timeout(const Duration(seconds: 10));
          } on Object {
            return null;
          }
        },
      ),
    );
  }

  // Initial sync & settings application.
  syncFromSystems(ref.read(phoneSystemsProvider).value);
  final initialSettings = ref.read(callSettingsProvider).value;
  if (initialSettings != null) {
    unawaited(service.applySettings(initialSettings));
  }

  // Which systems have a call up: an automatic sign-out waits for them.
  final inCall = service.systemsInCallChanges.listen((ids) {
    if (ref.mounted) ref.read(systemsInCallProvider.notifier).set(ids);
  });
  ref.onDispose(() => unawaited(inCall.cancel()));
  final inEmergency = service.systemsInEmergencyChanges.listen((ids) {
    if (ref.mounted) ref.read(systemsInEmergencyProvider.notifier).set(ids);
  });
  ref.onDispose(() => unawaited(inEmergency.cancel()));

  ref
    ..listen(systemReachabilityProvider, (_, _) => service.signInAfterCallChanged())
    ..listen(phoneSystemsProvider, (_, next) => syncFromSystems(next.value))
    // A sign-out through or taken back: the system's phone may start again while it is signed in
    ..listen(pendingSignOutsProvider, (previous, next) {
      service.watchHeldSignOuts();
      final done = (previous ?? const {}).keys.where((id) => !next.containsKey(id)).toList();
      if (done.isEmpty) return;
      done.forEach(service.reopenAfterSignOut);
      syncFromSystems(ref.read(phoneSystemsProvider).value);
    })
    ..listen(callSettingsProvider, (_, next) {
      final value = next.value;
      if (value != null) unawaited(service.applySettings(value));
    });

  final observer = _CallLifecycleObserver(service);
  try {
    WidgetsBinding.instance.addObserver(observer);
  } on Object {
    // Bare unit tests without WidgetsBinding skip lifecycle attachment.
  }

  ref.onDispose(() {
    try {
      WidgetsBinding.instance.removeObserver(observer);
    } on Object {
      // Bare unit tests without WidgetsBinding have no observer attached.
    }
    unawaited(service.dispose());
  });
  return service;
});

// The replies to callers that were not sent, for [callNoticesProvider].
final _replyNotices = Provider<StreamController<CallNotice>>((ref) {
  final notices = StreamController<CallNotice>.broadcast();
  ref.onDispose(() => unawaited(notices.close()));
  return notices;
});

Future<bool> _sendReplyToCaller(Ref ref, String systemId, CallParty party, String text) async {
  var sent = false;
  try {
    final conn = await ref.read(connectionProvider(systemId).future);
    if (conn != null) sent = await sendReplyToCaller(conn.api, party, text);
  } on Object {
    // Not sent, which the person is told below
  }
  if (!sent && ref.mounted) {
    ref.read(_replyNotices).add(CallNotice(kind: CallNoticeKind.replyNotSent, targetName: party.name));
  }
  return sent;
}

// Whether the app is on the screen. A push that starts the app runs the
// engine with no activity, so with no lifecycle state yet.
bool _screenShownAtStart() {
  try {
    final state = WidgetsBinding.instance.lifecycleState;
    return state == AppLifecycleState.resumed || state == AppLifecycleState.inactive;
  } on Object {
    return true;
  }
}

class _CallLifecycleObserver with WidgetsBindingObserver {
  _CallLifecycleObserver(this._service);

  final MobileCallService _service;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _service.setScreenShown(state == AppLifecycleState.resumed || state == AppLifecycleState.inactive);
    if (state == AppLifecycleState.resumed) {
      unawaited(_service.onAppResumed());
    }
  }
}

/// The log of calls for the diagnostics export: the app's and the phone's
/// (Telecom, audio focus and routes, the foreground service, the ringer).
final callDiagnosticsLinesProvider = Provider<Future<List<String>> Function()>(
  (ref) =>
      () => ref.read(mobileCallServiceProvider).callDiagnosticsLines(),
);

/// When an emergency call was last up on this computer or phone, kept over a
/// restart: the emergency service may call back.
final lastEmergencyCallProvider = NotifierProvider<LastEmergencyCall, DateTime?>(LastEmergencyCall.new);

/// How long since the app started, by a clock nobody can set. Tests move it.
final steadyClockProvider = Provider<Duration Function()>((ref) {
  final watch = Stopwatch()..start();
  return () => watch.elapsed;
});

class LastEmergencyCall extends Notifier<DateTime?> {
  static const _key = 'calls.last_emergency_call';
  Duration? _here;
  Duration? _written;

  /// When one was last up in this run of the app, by the steady clock.
  Duration? get lastUp => _here;

  /// Whether one was up within [window]: by the steady clock for one of this
  /// run of the app, by the computer's for one before it.
  bool within(Duration window) {
    if (_here case final at?) return ref.read(steadyClockProvider)() - at < window;
    final kept = state;
    return kept != null && DateTime.now().difference(kept).abs() < window;
  }

  @override
  DateTime? build() {
    unawaited(() async {
      final kept = DateTime.tryParse(await ref.read(preferencesProvider).getString(_key) ?? '');
      if (ref.mounted && state == null) state = kept;
    }());
    return null;
  }

  void up() {
    final steady = ref.read(steadyClockProvider)();
    // Told with every step of the call: written down every few seconds
    _here = steady;
    if (_written case final at? when steady - at < const Duration(seconds: 10)) return;
    _written = steady;
    final now = state = DateTime.now();
    unawaited(ref.read(preferencesProvider).setString(_key, now.toUtc().toIso8601String()));
  }
}

/// The call engine's state source. Tests may override with a fake [CallStateSource].
final callStateSourceProvider = Provider<CallStateSource>((ref) => ref.watch(mobileCallServiceProvider));

/// The call the screens show, null without one.
final currentCallProvider = StreamProvider<CallViewState?>((ref) async* {
  final source = ref.watch(callStateSourceProvider);
  yield source.current;
  yield* source.changes;
});

/// Places outgoing calls (handling emergency handoff and permissions).
final callStarterProvider = Provider<CallStarter>((ref) => ref.watch(mobileCallServiceProvider));

/// The emergency number a number is, null for any other: the phone
/// systems' lists and the country's numbers, as the call service checks.
final emergencyNumberProvider = Provider<Future<String?> Function(String number)>(
  (ref) => ref.watch(mobileCallServiceProvider).emergencyNumberOf,
);

/// An answered call on another of the person's devices that can be taken here.
final elsewhereCallProvider = StreamProvider<ElsewhereCall?>((ref) async* {
  final source = ref.watch(callStateSourceProvider);
  if (source is! MobileCallService) {
    yield null;
    return;
  }
  yield source.elsewhereCall;
  yield* source.elsewhereChanges;
});

/// The phone systems signed in here whose phone is not registered, and why, once that has lasted
/// ([PhoneWatch]).
final phoneProblemsProvider = NotifierProvider<PhoneProblems, Map<String, PhoneProblem>>(PhoneProblems.new);

class PhoneProblems extends Notifier<Map<String, PhoneProblem>> {
  @override
  Map<String, PhoneProblem> build() {
    final source = ref.watch(callStateSourceProvider);
    if (source is! MobileCallService) return const {};
    final told = source.phoneWatch.told;
    void follow() => state = told.value;
    told.addListener(follow);
    ref.onDispose(() => told.removeListener(follow));
    return told.value;
  }
}

/// Transient call notices (emergency handoff, errors, move outcomes).
final callNoticesProvider = StreamProvider<CallNotice>((ref) {
  final source = ref.watch(callStateSourceProvider);
  if (source is! MobileCallService) return const Stream<CallNotice>.empty();
  final notices = StreamController<CallNotice>();
  final from = [source.notices.listen(notices.add), ref.watch(_replyNotices).stream.listen(notices.add)];
  ref.onDispose(() {
    for (final s in from) {
      unawaited(s.cancel());
    }
    unawaited(notices.close());
  });
  return notices.stream;
});
