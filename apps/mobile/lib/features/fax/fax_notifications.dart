import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../l10n/l10n.dart';
import '../chat/chat_notifications.dart';
import '../chat/chat_providers.dart';
import '../push/live_alerts.dart';
import '../push/push_providers.dart';
import '../settings/settings_providers.dart';
import 'fax_models.dart';
import 'fax_progress.dart';
import 'fax_providers.dart';

/// Shows the notification of a fax through the app's notifications (the
/// same path as a voicemail): "New fax" for one that arrived, with no
/// sender, since it shows on a locked phone; "The fax to Nordlicht went
/// out." or why it was not sent for one the person sent. A tap opens Fax.
Future<void> showFaxNotification(
  Ref ref, {
  required String systemId,
  required String faxId,
  required FaxItem? fax,
  required AppLocalizations l10n,
}) async {
  final String body;
  if (fax == null || fax.incoming) {
    body = l10n.pushNewFax;
  } else if (fax.stage == FaxStage.done) {
    body = l10n.faxNotifySent(faxPartyName(l10n, fax));
  } else if (fax.stage == FaxStage.failed) {
    body = l10n.faxNotifyFailed(faxPartyName(l10n, fax), faxErrorText(l10n, fax.error, pagesDone: fax.pagesDone));
  } else {
    // A wake for a fax that runs again (a retry): nothing to say yet.
    return;
  }
  final strings = ref.read(chatNotificationStringsProvider);
  final notifier = ref.read(chatLocalNotifierProvider);
  if (fax != null && !fax.incoming) {
    // Its end takes the place of its progress, also when a push woke the app
    await notifier.cancelConversation(systemId: systemId, conversationId: faxProgressNotificationConversation);
  }
  await notifier.initialize(
    channelName: strings.channelName,
    replyLabel: strings.replyLabel,
    replyHint: strings.replyHint,
  );
  await notifier.showMessage(
    ChatLocalNotification(
      systemId: systemId,
      conversationId: fax != null && !fax.incoming ? faxEndNotificationConversation : faxNotificationConversation,
      title: 'NeoPBX',
      body: body,
      messageId: 'fax-$faxId',
      channelName: strings.channelName,
      publicBody: fax != null && !fax.incoming ? l10n.tabsFax : l10n.pushNewFax,
      hidePreview: fax == null || fax.incoming,
    ),
  );
}

/// Says when a fax the person sent from here went out or failed while the
/// app is in the background and no push service reaches this install (a
/// computer, a build without push): the server's push says it otherwise.
final faxEndNotifierProvider = Provider<void>((ref) {
  final sending = ref.watch(faxSendingProvider.notifier);
  sending.onEnded = (fax) {
    final background = WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed;
    final pushed = ref.read(pushAvailableProvider).value ?? false;
    final system = ref.read(activeSystemProvider);
    if (!background || pushed || system == null) return;
    unawaited(() async {
      final settings = ref.read(notificationSettingsProvider).value ?? const NotificationSettings();
      if (!settings.fax) return;
      if (!ref.read(liveAlertsProvider).takeFaxEnd(system.id, fax.id)) return;
      await showFaxNotification(
        ref,
        systemId: system.id,
        faxId: fax.id,
        fax: fax,
        l10n: pushL10n(ref.read(localeProvider).value),
      );
    }());
  };
  ref.onDispose(() => sending.onEnded = null);
});

/// Android's notification with a progress bar for a fax sent from here
/// while the app is in the background. iOS has none without a widget
/// extension of its own (Live Activities), and a computer has the tray and
/// the strip: there it does nothing.
class FaxProgressNotification {
  const FaxProgressNotification();

  static const _channel = MethodChannel('org.neopbx.app/chat_notifications');

  bool get supported => defaultTargetPlatform == TargetPlatform.android;

  /// [share] is 0 to 1, null while the fax waits; the system takes the
  /// notification away after [forMs] if the app was stopped meanwhile.
  Future<void> show({
    required String systemId,
    required String title,
    required String text,
    required String publicText,
    required double? share,
    required int forMs,
  }) => _invoke('showProgress', {
    'systemId': systemId,
    'conversationId': faxProgressNotificationConversation,
    'openConversationId': faxNotificationConversation,
    'title': title,
    'body': text,
    'publicBody': publicText,
    'progress': share == null ? -1 : (share * 100).round(),
    'timeoutMs': forMs,
  });

  Future<void> cancel(String systemId) =>
      _invoke('cancelConversation', {'systemId': systemId, 'conversationId': faxProgressNotificationConversation});

  Future<void> _invoke(String method, Map<String, Object?> arguments) async {
    try {
      await _channel.invokeMethod<void>(method, arguments);
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Notifications blocked by the system.
    }
  }
}

final faxProgressNotificationProvider = Provider<FaxProgressNotification>((ref) => const FaxProgressNotification());

/// Shows the progress notification while a fax sent from here runs and the
/// app is in the background, with every message and every quarter of a
/// minute while the system lets the app run.
final faxProgressNotifierProvider = Provider<void>((ref) {
  final notification = ref.watch(faxProgressNotificationProvider);
  if (!notification.supported) return;
  String? shownFor;
  Timer? again;

  Future<void> draw() async {
    again?.cancel();
    final state = WidgetsBinding.instance.lifecycleState;
    final away = state == AppLifecycleState.paused || state == AppLifecycleState.hidden;
    final fax = ref.read(faxSendingProvider);
    final system = ref.read(activeSystemProvider);
    final wanted = (ref.read(notificationSettingsProvider).value ?? const NotificationSettings()).fax;
    if (!away || fax == null || system == null || !wanted) {
      if (shownFor case final id?) {
        shownFor = null;
        await notification.cancel(id);
      }
      return;
    }
    shownFor = system.id;
    final l10n = pushL10n(ref.read(localeProvider).value);
    final wait = fax.nextAttemptAt?.difference(DateTime.now()).inMilliseconds ?? 0;
    const margin = 5 * 60 * 1000;
    again = Timer(const Duration(seconds: 15), () => unawaited(draw()));
    await notification.show(
      systemId: system.id,
      title: faxPartyName(l10n, fax),
      text: faxRowText(l10n, fax),
      publicText: l10n.tabsFax,
      share: faxShare(fax),
      forMs: margin + (fax.stage == FaxStage.retryWait ? wait.clamp(0, 1 << 30) : fax.pace.leftMs),
    );
  }

  final lifecycle = _LifecycleChanges(() => unawaited(draw()));
  WidgetsBinding.instance.addObserver(lifecycle);
  ref.listen(faxSendingProvider, (_, _) => unawaited(draw()));
  ref.onDispose(() {
    again?.cancel();
    WidgetsBinding.instance.removeObserver(lifecycle);
    if (shownFor case final id?) unawaited(notification.cancel(id));
  });
});

class _LifecycleChanges with WidgetsBindingObserver {
  _LifecycleChanges(this.changed);

  final void Function() changed;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) => changed();
}
