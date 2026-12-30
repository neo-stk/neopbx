import 'dart:async';
import 'dart:ui' show Locale, PlatformDispatcher;

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../chat/chat_notifications.dart';
import '../chat/chat_providers.dart';
import '../fax/fax_models.dart';
import '../fax/fax_notifications.dart';
import '../fax/fax_repository.dart';
import '../meetings/meeting_knocks.dart';
import '../settings/settings_providers.dart';
import 'push_api.dart';
import 'push_service.dart';

/// The push routes of a signed-in phone system. Tests override it.
final pushServerApiProvider = Provider<PushApiResolver>(
  (ref) => (systemId) async {
    try {
      final connection = await ref.read(connectionProvider(systemId).future);
      return connection == null ? null : ServerPushApi(connection);
    } on Object {
      return null;
    }
  },
);

/// Turns message and voicemail wakes into notifications, as the person's
/// notification settings allow.
final pushAlertSinkProvider = Provider<PushAlertSink>(_AppPushAlertSink.new);

/// The app's push service. `main()` reads it before the first screen, so a
/// push that starts the app in the background is handled without one.
final pushServiceProvider = Provider<PushService>((ref) {
  final calls = ref.watch(mobileCallServiceProvider);
  final service = PushService(
    telecom: ref.watch(telecomProvider),
    calls: calls,
    secrets: ref.watch(secretStoreProvider),
    apiFor: ref.watch(pushServerApiProvider),
    recordSecretKey: (systemId, key) async {
      await PhoneSystemsController.registerSystemSecretKey(ref.read(preferencesProvider), systemId, key);
      await ref.read(phoneSystemsRepositoryProvider).keepSecret(key);
    },
    deleteOwed: (key) => ref.read(phoneSystemsRepositoryProvider).deleteOwed(key),
    alerts: ref.watch(pushAlertSinkProvider),
    preferences: ref.watch(preferencesProvider),
  );

  calls.pushReachable = service.isRegistered;
  calls.confirmPushReach = service.confirmReach;

  void sync(PhoneSystems? systems) {
    if (systems == null) return;
    service.syncSystems([
      for (final s in systems.systems)
        if (s.signedIn) s.id,
    ]);
  }

  void name(Locale? chosen) {
    final l10n = pushL10n(chosen);
    calls.setProvisionalCallerName(l10n.pushProvisionalCaller);
    service.testCallName = l10n.pushTestCallName;
  }

  void alerts(NotificationSettings? s) {
    if (s == null) return;
    service.setAlertsOff([
      if (!s.messages) 'message',
      if (!s.voicemail) 'voicemail',
      if (!s.fax) 'fax',
      if (!s.meetings) 'knock',
    ]);
  }

  sync(ref.read(phoneSystemsProvider).value);
  name(ref.read(localeProvider).value);
  alerts(ref.read(notificationSettingsProvider).value);
  ref
    ..listen(phoneSystemsProvider, (_, next) => sync(next.value))
    ..listen(localeProvider, (_, next) {
      if (next.hasValue) name(next.value);
    })
    ..listen(notificationSettingsProvider, (_, next) => alerts(next.value));
  unawaited(service.start());
  ref.onDispose(() => unawaited(service.dispose()));
  return service;
});

/// Whether this build can be woken by push: false without Firebase on Android
/// (calls then arrive only while the app is open), null until known.
final pushAvailableProvider = StreamProvider<bool?>((ref) async* {
  final service = ref.watch(pushServiceProvider);
  yield service.tokens?.pushCompiledIn;
  yield* service.tokenChanges.map((t) => t.pushCompiledIn);
});

/// The app's texts in the chosen language, or the phone's, outside a widget.
AppLocalizations pushL10n(Locale? chosen) {
  var candidate = chosen ?? const Locale('en');
  if (chosen == null) {
    try {
      candidate = PlatformDispatcher.instance.locale;
    } on Object {
      candidate = const Locale('en');
    }
  }
  final matched =
      AppLocalizations.supportedLocales
          .where(
            (l) =>
                l.languageCode == candidate.languageCode &&
                (candidate.countryCode == null || l.countryCode == candidate.countryCode),
          )
          .firstOrNull ??
      AppLocalizations.supportedLocales.where((l) => l.languageCode == candidate.languageCode).firstOrNull ??
      const Locale('en');
  return lookupAppLocalizations(matched);
}

class _AppPushAlertSink implements PushAlertSink {
  _AppPushAlertSink(this._ref);

  final Ref _ref;

  Future<NotificationSettings> _settings() async {
    final current = _ref.read(notificationSettingsProvider).value;
    if (current != null) return current;
    try {
      return await _ref.read(notificationSettingsProvider.future);
    } on Object {
      return const NotificationSettings();
    }
  }

  @override
  Future<void> message({required String systemId, required String conversationId}) async {
    // The handler follows Messages and the hidden previews itself.
    await _ref
        .read(chatNotificationHandlerProvider)
        .handleIncomingWake(systemId: systemId, conversationId: conversationId);
  }

  @override
  Future<void> callEndedOffline({required String systemId}) async {
    if (!(await _settings()).missedCalls) return;
    final l10n = pushL10n(_ref.read(localeProvider).value);
    final strings = _ref.read(chatNotificationStringsProvider);
    final notifier = _ref.read(chatLocalNotifierProvider);
    await notifier.initialize(
      channelName: strings.channelName,
      replyLabel: strings.replyLabel,
      replyHint: strings.replyHint,
    );
    // No caller in the text, as for every push; Recent shows who it was.
    await notifier.showMessage(
      ChatLocalNotification(
        systemId: systemId,
        conversationId: missedCallNotificationConversation,
        title: 'NeoPBX',
        body: l10n.pushEndedOffline,
        messageId: 'offline-${DateTime.now().millisecondsSinceEpoch}',
        channelName: strings.channelName,
        publicBody: l10n.pushEndedOffline,
        hidePreview: true,
      ),
    );
  }

  @override
  Future<void> fax({required String systemId, required String faxId}) async {
    if (!(await _settings()).fax) return;
    final l10n = pushL10n(_ref.read(localeProvider).value);
    FaxItem? fax;
    try {
      final connection = await _ref.read(connectionProvider(systemId).future);
      if (connection != null) fax = await ServerFaxRepository(connection).get(faxId);
    } on Object {
      fax = null;
    }
    await showFaxNotification(_ref, systemId: systemId, faxId: faxId, fax: fax, l10n: l10n);
  }

  @override
  Future<void> knock({required String systemId, required String meetingId}) =>
      _ref.read(meetingKnocksProvider.notifier).wake(systemId, meetingId);

  @override
  Future<void> voicemail({required String systemId, required String messageId}) async {
    if (!(await _settings()).voicemail) return;
    final l10n = pushL10n(_ref.read(localeProvider).value);
    final strings = _ref.read(chatNotificationStringsProvider);
    final notifier = _ref.read(chatLocalNotifierProvider);
    await notifier.initialize(
      channelName: strings.channelName,
      replyLabel: strings.replyLabel,
      replyHint: strings.replyHint,
    );
    // No caller in the text: it would show on a locked phone. No reply either.
    await notifier.showMessage(
      ChatLocalNotification(
        systemId: systemId,
        conversationId: voicemailNotificationConversation,
        title: 'NeoPBX',
        body: l10n.pushNewVoicemail,
        messageId: messageId,
        channelName: strings.channelName,
        publicBody: l10n.pushNewVoicemail,
        hidePreview: true,
      ),
    );
  }
}
