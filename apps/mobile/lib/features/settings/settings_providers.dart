import 'dart:async';
import 'dart:convert';
import 'dart:ui' show PlatformDispatcher;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/app_api_caller.dart';
import '../../core/api/http_api_caller.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/app_security.dart';
import '../../core/platform/desktop_platform.dart';
import '../calls/call_devices.dart';
import '../sign_in/sign_in_controller.dart' show signInActiveCountProvider;
import 'app_lock_guard.dart';
import 'call_audio_service.dart';

/// Injectable wall clock for diagnostics timestamps and tests.
final settingsClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// Injectable monotonic clock immune to system date/time changes while awake.
final monotonicClockProvider = Provider<Duration Function()>((ref) {
  final stopwatch = Stopwatch()..start();
  return () => stopwatch.elapsed;
});

/// System, light or dark; stored on this phone.
final themeModeProvider = AsyncNotifierProvider<ThemeModeController, ThemeMode>(ThemeModeController.new);

class ThemeModeController extends AsyncNotifier<ThemeMode> {
  static const key = 'appearance';

  @override
  Future<ThemeMode> build() async {
    final stored = await ref.read(preferencesProvider).getString(key);
    return ThemeMode.values.where((m) => m.name == stored).firstOrNull ?? ThemeMode.system;
  }

  Future<void> set(ThemeMode mode) async {
    state = AsyncData(mode);
    await ref.read(preferencesProvider).setString(key, mode.name);
  }
}

/// The language the person chose, or null for the phone's own; stored on
/// this phone.
final localeProvider = AsyncNotifierProvider<LocaleController, Locale?>(LocaleController.new);

class LocaleController extends AsyncNotifier<Locale?> {
  static const key = 'language';

  @override
  Future<Locale?> build() async {
    ref.listen(activeConnectionProvider, (_, next) {
      _setCallerLanguage(next.value?.caller, _effectiveTag(state.value));
    });
    final stored = await ref.read(preferencesProvider).getString(key);
    Locale? parsed;
    if (stored != null && stored.isNotEmpty) {
      final parts = stored.split('_');
      parsed = Locale(parts.first, parts.length > 1 ? parts[1] : null);
    }
    _syncConnectionLanguage(parsed);
    return parsed;
  }

  /// [locale] null follows the phone.
  Future<void> set(Locale? locale) async {
    state = AsyncData(locale);
    _syncConnectionLanguage(locale);
    final prefs = ref.read(preferencesProvider);
    if (locale == null) {
      await prefs.remove(key);
    } else {
      await prefs.setString(key, [locale.languageCode, if (locale.countryCode != null) locale.countryCode].join('_'));
    }
  }

  String _effectiveTag(Locale? locale) {
    if (locale != null) return locale.toLanguageTag();
    try {
      return WidgetsBinding.instance.platformDispatcher.locale.toLanguageTag();
    } on Object {
      return PlatformDispatcher.instance.locale.toLanguageTag();
    }
  }

  void _setCallerLanguage(ApiCaller? caller, String tag) {
    if (caller is HttpApiCaller) caller.language = tag;
    if (caller is AppApiCaller) caller.language = tag;
    if (caller is PublicAppApiCaller) caller.language = tag;
  }

  void _syncConnectionLanguage(Locale? locale) {
    final tag = _effectiveTag(locale);
    final factory = ref.read(connectionFactoryProvider);
    if (factory is HttpConnectionFactory) factory.language = tag;
    _setCallerLanguage(ref.read(activeConnectionProvider).value?.caller, tag);
    final systems = ref.read(phoneSystemsProvider).value?.systems ?? const [];
    for (final s in systems) {
      _setCallerLanguage(ref.read(connectionProvider(s.id)).value?.caller, tag);
    }
  }
}

/// Call audio and telephony preferences stored on this phone.
@immutable
class CallSettings {
  const CallSettings({
    this.ringTone = RingToneChoice.chord,
    this.vibration = true,
    this.defaultRoute = AudioRouteChoice.earpiece,
    this.callWaiting = true,
    this.showInPhoneCallList = true,
    this.noiseSuppressionDefault = true,
    this.smartPaste = true,
    this.ringDevice,
    this.ringVolume = 1,
    this.microphone,
    this.speaker,
  });

  factory CallSettings.fromJson(Map<String, Object?> json) => CallSettings(
    ringTone: RingToneChoice.values.where((e) => e.name == json['ring_tone']).firstOrNull ?? RingToneChoice.chord,
    vibration: json['vibration'] is bool ? json['vibration']! as bool : true,
    defaultRoute:
        AudioRouteChoice.values.where((e) => e.name == json['default_route']).firstOrNull ?? AudioRouteChoice.earpiece,
    callWaiting: json['call_waiting'] is bool ? json['call_waiting']! as bool : true,
    showInPhoneCallList: json['show_in_phone_call_list'] is bool ? json['show_in_phone_call_list']! as bool : true,
    noiseSuppressionDefault: json['noise_suppression_default'] is bool
        ? json['noise_suppression_default']! as bool
        : true,
    smartPaste: json['smart_paste'] is bool ? json['smart_paste']! as bool : true,
    ringDevice: json['ring_device'] is String && (json['ring_device']! as String).isNotEmpty
        ? json['ring_device']! as String
        : null,
    ringVolume: json['ring_volume'] is num ? (json['ring_volume']! as num).toDouble().clamp(0.0, 1.0) : 1,
    microphone: CallDevice.fromJson(json['microphone']),
    speaker: CallDevice.fromJson(json['speaker']),
  );

  final RingToneChoice ringTone;
  final bool vibration;
  final AudioRouteChoice defaultRoute;
  final bool callWaiting;
  final bool showInPhoneCallList;
  final bool noiseSuppressionDefault;
  final bool smartPaste;

  /// The output a computer rings on (#1291); null is the system's own.
  final String? ringDevice;

  /// How loud it rings, 0 to 1.
  final double ringVolume;

  /// What a computer's calls use; null is the system's default.
  final CallDevice? microphone;
  final CallDevice? speaker;

  CallSettings copyWith({
    RingToneChoice? ringTone,
    bool? vibration,
    AudioRouteChoice? defaultRoute,
    bool? callWaiting,
    bool? showInPhoneCallList,
    bool? noiseSuppressionDefault,
    bool? smartPaste,
    String? Function()? ringDevice,
    double? ringVolume,
    CallDevice? Function()? microphone,
    CallDevice? Function()? speaker,
  }) => CallSettings(
    ringTone: ringTone ?? this.ringTone,
    vibration: vibration ?? this.vibration,
    defaultRoute: defaultRoute ?? this.defaultRoute,
    callWaiting: callWaiting ?? this.callWaiting,
    showInPhoneCallList: showInPhoneCallList ?? this.showInPhoneCallList,
    noiseSuppressionDefault: noiseSuppressionDefault ?? this.noiseSuppressionDefault,
    smartPaste: smartPaste ?? this.smartPaste,
    ringDevice: ringDevice != null ? ringDevice() : this.ringDevice,
    ringVolume: ringVolume ?? this.ringVolume,
    microphone: microphone != null ? microphone() : this.microphone,
    speaker: speaker != null ? speaker() : this.speaker,
  );

  Map<String, Object?> toJson() => {
    'ring_tone': ringTone.name,
    'vibration': vibration,
    'default_route': defaultRoute.name,
    'call_waiting': callWaiting,
    'show_in_phone_call_list': showInPhoneCallList,
    'noise_suppression_default': noiseSuppressionDefault,
    'smart_paste': smartPaste,
    'ring_device': ?ringDevice,
    'ring_volume': ringVolume,
    'microphone': ?microphone?.toJson(),
    'speaker': ?speaker?.toJson(),
  };
}

final callSettingsProvider = AsyncNotifierProvider<CallSettingsController, CallSettings>(CallSettingsController.new);

class CallSettingsController extends AsyncNotifier<CallSettings> {
  static const key = 'call_settings';

  @override
  Future<CallSettings> build() async {
    final raw = await ref.read(preferencesProvider).getString(key);
    if (raw == null || raw.isEmpty) return const CallSettings();
    try {
      final map = jsonDecode(raw);
      if (map is Map<String, Object?>) return CallSettings.fromJson(map);
    } on FormatException {
      // Fall back to defaults if corrupt.
    }
    return const CallSettings();
  }

  Future<void> updateSettings(CallSettings Function(CallSettings current) transform) async {
    final current = state.value ?? await future;
    final next = transform(current);
    state = AsyncData(next);
    await ref.read(preferencesProvider).setString(key, jsonEncode(next.toJson()));
  }
}

/// Which events notify on this phone. Incoming calls always notify.
@immutable
class NotificationSettings {
  const NotificationSettings({
    this.messages = true,
    this.voicemail = true,
    this.missedCalls = true,
    this.hideMessagePreview = false,
    this.fax = true,
  });

  factory NotificationSettings.fromJson(Map<String, Object?> json) => NotificationSettings(
    messages: json['messages'] is bool ? json['messages']! as bool : true,
    voicemail: json['voicemail'] is bool ? json['voicemail']! as bool : true,
    missedCalls: json['missed_calls'] is bool ? json['missed_calls']! as bool : true,
    hideMessagePreview: json['hide_message_preview'] is bool ? json['hide_message_preview']! as bool : false,
    fax: json['fax'] is bool ? json['fax']! as bool : true,
  );

  bool get incomingCalls => true;
  final bool messages;
  final bool voicemail;
  final bool missedCalls;
  final bool hideMessagePreview;

  /// A new fax, and the end of a fax the person sent.
  final bool fax;

  NotificationSettings copyWith({
    bool? messages,
    bool? voicemail,
    bool? missedCalls,
    bool? hideMessagePreview,
    bool? fax,
  }) => NotificationSettings(
    messages: messages ?? this.messages,
    voicemail: voicemail ?? this.voicemail,
    missedCalls: missedCalls ?? this.missedCalls,
    hideMessagePreview: hideMessagePreview ?? this.hideMessagePreview,
    fax: fax ?? this.fax,
  );

  Map<String, Object?> toJson() => {
    'messages': messages,
    'voicemail': voicemail,
    'missed_calls': missedCalls,
    'hide_message_preview': hideMessagePreview,
    'fax': fax,
  };
}

final notificationSettingsProvider = AsyncNotifierProvider<NotificationSettingsController, NotificationSettings>(
  NotificationSettingsController.new,
);

class NotificationSettingsController extends AsyncNotifier<NotificationSettings> {
  static const key = 'notification_settings';

  @override
  Future<NotificationSettings> build() async {
    final raw = await ref.read(preferencesProvider).getString(key);
    if (raw == null || raw.isEmpty) return const NotificationSettings();
    try {
      final map = jsonDecode(raw);
      if (map is Map<String, Object?>) return NotificationSettings.fromJson(map);
    } on FormatException {
      // Fall back to defaults.
    }
    return const NotificationSettings();
  }

  Future<void> updateSettings(NotificationSettings Function(NotificationSettings current) transform) async {
    final current = state.value ?? await future;
    final next = transform(current);
    state = AsyncData(next);
    await ref.read(preferencesProvider).setString(key, jsonEncode(next.toJson()));
  }
}

/// Allowed app-lock timeout options in seconds.
const appLockTimeouts = [0, 60, 300, 900, 1800];

/// Biometric app-lock preference stored on this phone.
@immutable
class AppLockSettings {
  const AppLockSettings({this.enabled = false, this.timeoutSeconds = 60});

  factory AppLockSettings.fromJson(Map<String, Object?> json) {
    final rawTimeout = json['timeout_seconds'];
    final timeout = rawTimeout is num && appLockTimeouts.contains(rawTimeout.toInt()) ? rawTimeout.toInt() : 60;
    return AppLockSettings(
      enabled: json['enabled'] is bool ? json['enabled']! as bool : false,
      timeoutSeconds: timeout,
    );
  }

  final bool enabled;
  final int timeoutSeconds;

  AppLockSettings copyWith({bool? enabled, int? timeoutSeconds}) =>
      AppLockSettings(enabled: enabled ?? this.enabled, timeoutSeconds: timeoutSeconds ?? this.timeoutSeconds);

  Map<String, Object?> toJson() => {'enabled': enabled, 'timeout_seconds': timeoutSeconds};
}

final appLockSettingsProvider = AsyncNotifierProvider<AppLockSettingsController, AppLockSettings>(
  AppLockSettingsController.new,
);

/// True whenever the OS app switcher must hide screen contents: while security
/// or phone-system state is still loading on cold start, when biometric app
/// lock is on, when any phone system is signed in, or while a sign-in screen is open.
final appSwitcherProtectedProvider = Provider<bool>((ref) {
  // A computer has no app switcher that shows the app's picture, and its
  // window loses the focus all day: no cover there.
  if (isDesktopPlatform) return false;
  final lock = ref.watch(appLockSettingsProvider);
  if (lock.isLoading || lock.hasError || (lock.value?.enabled ?? false)) return true;
  final systems = ref.watch(phoneSystemsProvider);
  if (systems.isLoading || systems.hasError || (systems.value?.systems.any((s) => s.signedIn) ?? false)) return true;
  return ref.watch(signInActiveCountProvider) > 0;
});

class AppLockSettingsController extends AsyncNotifier<AppLockSettings> {
  static const key = 'app_lock_settings';

  int _inAppAuthDepth = 0;

  /// True while Settings itself is prompting biometrics to turn app lock on or
  /// off, so [AppLockGate] does not treat that prompt's lifecycle transition as
  /// leaving the app.
  bool get inAppAuthInProgress => _inAppAuthDepth > 0;

  @override
  Future<AppLockSettings> build() async {
    final raw = await ref.read(preferencesProvider).getString(key);
    var parsed = const AppLockSettings();
    if (raw != null && raw.isNotEmpty) {
      try {
        final map = jsonDecode(raw);
        if (map is Map<String, Object?>) parsed = AppLockSettings.fromJson(map);
      } on FormatException {
        // Fall back to defaults.
      }
    }
    return parsed;
  }

  Future<bool> authenticateForToggle({required String localizedReason}) async {
    _inAppAuthDepth++;
    try {
      return await ref.read(biometricAuthenticatorProvider).authenticate(localizedReason: localizedReason);
    } finally {
      _inAppAuthDepth--;
    }
  }

  Future<void> setEnabled(bool enabled) async {
    final current = state.value ?? await future;
    final next = current.copyWith(enabled: enabled);
    state = AsyncData(next);
    await ref.read(preferencesProvider).setString(key, jsonEncode(next.toJson()));
    if (enabled) {
      ref.read(appLockGuardProvider).markEnabledFromSettings();
    } else {
      ref.read(appLockGuardProvider).markDisabled();
    }
  }

  Future<void> setTimeoutSeconds(int seconds) async {
    if (!appLockTimeouts.contains(seconds)) return;
    final current = state.value ?? await future;
    final next = current.copyWith(timeoutSeconds: seconds);
    state = AsyncData(next);
    await ref.read(preferencesProvider).setString(key, jsonEncode(next.toJson()));
  }
}

/// Current microphone and notification permission states.
@immutable
class PermissionsSnapshot {
  const PermissionsSnapshot({required this.microphone, required this.notifications});

  final PermissionState microphone;
  final PermissionState notifications;

  PermissionsSnapshot copyWith({PermissionState? microphone, PermissionState? notifications}) => PermissionsSnapshot(
    microphone: microphone ?? this.microphone,
    notifications: notifications ?? this.notifications,
  );
}

final permissionsProvider = AsyncNotifierProvider<PermissionsController, PermissionsSnapshot>(
  PermissionsController.new,
);

class _PermissionsResumeObserver with WidgetsBindingObserver {
  _PermissionsResumeObserver(this._onResumed);

  final VoidCallback _onResumed;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _onResumed();
  }
}

class PermissionsController extends AsyncNotifier<PermissionsSnapshot> {
  @override
  Future<PermissionsSnapshot> build() async {
    final perms = ref.watch(appPermissionsProvider);
    try {
      final observer = _PermissionsResumeObserver(() => unawaited(refresh()));
      WidgetsBinding.instance.addObserver(observer);
      ref.onDispose(() => WidgetsBinding.instance.removeObserver(observer));
    } on FlutterError {
      // Non-widget unit tests without a binding skip lifecycle observation.
    }
    final mic = await perms.microphoneStatus();
    final notify = await perms.notificationsStatus();
    return PermissionsSnapshot(microphone: mic, notifications: notify);
  }

  Future<void> refresh() async {
    final perms = ref.read(appPermissionsProvider);
    final mic = await perms.microphoneStatus();
    final notify = await perms.notificationsStatus();
    state = AsyncData(PermissionsSnapshot(microphone: mic, notifications: notify));
  }

  Future<PermissionState> requestMicrophone() async {
    final perms = ref.read(appPermissionsProvider);
    final next = await perms.requestMicrophone();
    final current =
        state.value ??
        const PermissionsSnapshot(
          microphone: PermissionState.notDetermined,
          notifications: PermissionState.notDetermined,
        );
    state = AsyncData(current.copyWith(microphone: next));
    return next;
  }

  Future<PermissionState> requestNotifications() async {
    final perms = ref.read(appPermissionsProvider);
    final next = await perms.requestNotifications();
    final current =
        state.value ??
        const PermissionsSnapshot(
          microphone: PermissionState.notDetermined,
          notifications: PermissionState.notDetermined,
        );
    state = AsyncData(current.copyWith(notifications: next));
    return next;
  }

  Future<bool> openAppSettings() => ref.read(appPermissionsProvider).openAppSettings();
}

/// First-run onboarding state stored on this phone.
@immutable
class FirstRunState {
  const FirstRunState({required this.pending, required this.completed});

  final bool pending;
  final bool completed;
}

final firstRunProvider = AsyncNotifierProvider<FirstRunController, FirstRunState>(FirstRunController.new);

class FirstRunController extends AsyncNotifier<FirstRunState> {
  static const pendingKey = 'first_run_pending';
  static const doneKey = 'first_run_done';

  @override
  Future<FirstRunState> build() async {
    // Reload whenever phone systems change (e.g. first sign-in marks pending).
    ref.watch(phoneSystemsProvider.select((s) => s.value?.systems.length));
    final prefs = ref.read(preferencesProvider);
    final pending = await prefs.getString(pendingKey) == 'true';
    final completed = await prefs.getString(doneKey) == 'true';
    return FirstRunState(pending: pending && !completed, completed: completed);
  }

  Future<void> finish() async {
    final prefs = ref.read(preferencesProvider);
    await prefs.remove(pendingKey);
    await prefs.setString(doneKey, 'true');
    state = const AsyncData(FirstRunState(pending: false, completed: true));
  }

  Future<void> restart() async {
    final prefs = ref.read(preferencesProvider);
    await prefs.setString(pendingKey, 'true');
    await prefs.remove(doneKey);
    state = const AsyncData(FirstRunState(pending: true, completed: false));
  }
}
