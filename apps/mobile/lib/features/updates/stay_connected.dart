import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../calls/call_providers.dart';
import '../car/car_wiring.dart' show carConnectedProvider;
import '../push/push_providers.dart';
import '../settings/settings_providers.dart';
import 'app_updates.dart';

/// The native side: channel org.neopbx.app/stay_connected
/// (StayConnected.kt), a foreground service that keeps the app running.
class ConnectionKeeper {
  ConnectionKeeper([this._channel = const MethodChannel('org.neopbx.app/stay_connected')]);

  final MethodChannel _channel;

  /// Called when an alarm woke the phone to look at the connection; the
  /// phone sleeps again once it is done.
  set onCheck(Future<void> Function()? call) => _channel.setMethodCallHandler(
    call == null
        ? null
        : (m) async {
            if (m.method == 'check') await call();
          },
  );

  /// Starts the service or gives it a new notification. [offline] and
  /// [offlineText] are for the notification that shows instead when Android
  /// ended the app and does not let the service start again.
  Future<bool> start({
    required String channel,
    required String title,
    required String text,
    required String offline,
    required String offlineText,
  }) async =>
      await _channel.invokeMethod<bool>('start', {
        'channel': channel,
        'title': title,
        'text': text,
        'offline': offline,
        'offlineText': offlineText,
      }) ??
      false;

  Future<void> stop() => _channel.invokeMethod<void>('stop');

  /// Since when calls did not ring, when the app was stopped and nothing
  /// but the person brought it back.
  Future<DateTime?> missedSince() async {
    final at = await _channel.invokeMethod<int>('missedSince');
    return at == null ? null : DateTime.fromMillisecondsSinceEpoch(at);
  }

  /// Shows Android's own question whether the app may run in the
  /// background; false when Android has none to ask.
  Future<bool> askBattery() async => await _channel.invokeMethod<bool>('askBattery') ?? false;
}

final connectionKeeperProvider = Provider<ConnectionKeeper>((ref) => ConnectionKeeper());

/// Since when calls did not ring because the app was stopped; null once the
/// person has read it. Android lets a stopped app say nothing before that.
class MissedSince extends Notifier<DateTime?> {
  @override
  DateTime? build() => null;

  void say(DateTime? since) => state = since;
}

final missedSinceProvider = NotifierProvider<MissedSince, DateTime?>(MissedSince.new);

/// The person's switch "Stay connected for calls"; on by default. Null
/// where there is none: a store's build, or one that push wakes.
final stayConnectedProvider = AsyncNotifierProvider<StayConnected, bool?>(StayConnected.new);

/// Keeps the app running without push, so that it rings while it is closed
/// (docs/mobile.md, "Without push"). The service runs while the switch is
/// on and a phone system is signed in that no push reaches; it ends with
/// the last sign-out, and as soon as push works.
class StayConnected extends AsyncNotifier<bool?> {
  static const _key = 'stay_connected';

  /// How long a phone system may be away before the notification says so:
  /// a change from Wi-Fi to mobile data takes a few seconds.
  static const troubleAfter = Duration(seconds: 20);

  Timer? _trouble;
  ({String title, String text})? _shown;

  @override
  Future<bool?> build() async {
    if (!ref.watch(directBuildProvider)) return null;
    // Also the first time the switch is known: without a screen there is no frame to wait for
    listenSelf((_, _) => _follow());
    final calls = ref.watch(mobileCallServiceProvider);
    ref.read(connectionKeeperProvider).onCheck = calls.confirmConnections;
    final changes = calls.registrationChanges.listen((_) => _follow());
    final push = ref.watch(pushServiceProvider).reachChanges.listen((_) => _follow());
    ref
      ..listen(carConnectedProvider, (_, on) => calls.shownInCar = on, fireImmediately: true)
      ..listen(phoneSystemsProvider, (_, _) => _follow())
      ..listen(localeProvider, (_, _) => _follow())
      ..onDispose(() {
        _trouble?.cancel();
        unawaited(changes.cancel());
        unawaited(push.cancel());
      });
    final on = await ref.read(preferencesProvider).getString(_key) != 'false';
    // Before the service starts and counts as running
    final since = await ref.read(connectionKeeperProvider).missedSince().catchError((Object _) => null);
    if (ref.mounted && on && since != null) ref.read(missedSinceProvider.notifier).say(since);
    return on;
  }

  Future<void> set(bool on) async {
    state = AsyncData(on);
    await ref.read(preferencesProvider).setString(_key, '$on');
  }

  void _follow() {
    if (!ref.mounted) return;
    final systems = ref.read(phoneSystemsProvider).value?.systems;
    final on = state.value;
    // Not read yet: a service from before the start goes on as it was
    if (systems == null || on == null) return;
    final push = ref.read(pushServiceProvider);
    final wanted = [
      if (on)
        for (final s in systems)
          if (s.signedIn && !push.isRegistered(s.id)) s,
    ];
    ref.read(mobileCallServiceProvider).keptWithoutPush = {for (final s in wanted) s.id};
    if (wanted.isEmpty) {
      _trouble?.cancel();
      _shown = null;
      unawaited(_quietly(ref.read(connectionKeeperProvider).stop()));
      return;
    }
    final registered = ref.read(mobileCallServiceProvider).registeredSystems;
    final away = [
      for (final s in wanted)
        if (!registered.contains(s.id)) s.name,
    ];
    final l10n = pushL10n(ref.read(localeProvider).value);
    void show(String title, String text) {
      if (_shown == (title: title, text: text)) return;
      _shown = (title: title, text: text);
      unawaited(
        _quietly(
          ref
              .read(connectionKeeperProvider)
              .start(
                channel: l10n.stayChannel,
                title: title,
                text: text,
                offline: l10n.stayOffline,
                offlineText: l10n.stayOpenAgain,
              ),
        ),
      );
    }

    if (away.isEmpty) {
      _trouble?.cancel();
      _trouble = null;
      show(l10n.stayReady, '');
      return;
    }
    if (_shown == null) show(l10n.stayConnecting, '');
    _trouble ??= Timer(troubleAfter, () {
      _trouble = null;
      if (!ref.mounted) return;
      final still = ref.read(mobileCallServiceProvider).registeredSystems;
      final names = [
        for (final s in wanted)
          if (!still.contains(s.id)) s.name,
      ];
      if (names.isEmpty) return _follow();
      final all = still.isEmpty;
      show(all ? l10n.stayOffline : l10n.stayReady, l10n.staySystemsAway(names.join(', ')));
    });
  }

  Future<void> _quietly(Future<Object?> call) async {
    try {
      await call;
    } on Object {
      // No service: the app rings while it is open, as before
    }
  }
}
