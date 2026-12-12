import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../l10n/l10n.dart';
import '../chat/chat_notifications.dart';
import '../chat/chat_providers.dart';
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
  await notifier.initialize(
    channelName: strings.channelName,
    replyLabel: strings.replyLabel,
    replyHint: strings.replyHint,
  );
  await notifier.showMessage(
    ChatLocalNotification(
      systemId: systemId,
      conversationId: faxNotificationConversation,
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
