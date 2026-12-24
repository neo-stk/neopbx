import 'package:intl/intl.dart';

import '../../core/display_time.dart';
import '../../l10n/l10n.dart';
import '../dialpad/number_format.dart';
import 'fax_models.dart';
import 'fax_pace.dart';

/// Who is on the other side: the name the fax carries, or the number.
String faxPartyName(AppLocalizations l10n, FaxItem f, {String Function(String number)? known}) {
  if (f.remoteName.trim().isNotEmpty) return f.remoteName.trim();
  final name = f.remoteNumber.isEmpty || known == null ? '' : known(f.remoteNumber);
  if (name.isNotEmpty) return name;
  return f.remoteNumber.isEmpty ? l10n.faxUnknownNumber : formatNumber(f.remoteNumber);
}

/// "14,4" for 14400 bit/s, in the reader's language.
String faxSpeed(AppLocalizations l10n, int bps) =>
    NumberFormat.decimalPatternDigits(locale: l10n.localeName, decimalDigits: 1).format(bps / 1000);

/// The one line that says where a fax stands, drawn from the stage model
/// alone (docs/fax.md, "Progress"); empty for a fax that is simply there.
/// The words are the web caller's.
String faxProgressText(AppLocalizations l10n, FaxItem f) {
  switch (f.stage) {
    case FaxStage.queued:
      return l10n.faxProgressWaiting;
    case FaxStage.retryWait:
      final at = f.nextAttemptAt;
      return l10n.faxProgressRetry(
        '${f.attempts + 1}',
        f.maxAttempts > 0 ? '${f.maxAttempts}' : '${f.attempts + 1}',
        faxRetryReason(l10n, f.error),
        at == null ? '' : DateFormat.Hm(l10n.localeName).format(toDisplayTime(at)),
      );
    case FaxStage.dialling:
      return l10n.faxProgressDialling;
    case FaxStage.connected:
      return l10n.faxProgressConnected;
    case FaxStage.sending:
    case FaxStage.receiving:
      final page = f.page > 0 ? f.page : f.pagesDone + 1;
      final speed = faxSpeed(l10n, f.rateBps);
      if (f.stage == FaxStage.sending) {
        return l10n.faxProgressSendingOf('$page', '${f.pages > 0 ? f.pages : page}', speed);
      }
      // A received fax knows only the pages that arrived (docs/fax.md).
      return l10n.faxProgressReceiving('$page', speed);
    case FaxStage.done:
      return f.error == 'incomplete' ? l10n.faxErrorIncomplete : '';
    case FaxStage.failed:
      final reason = faxErrorText(l10n, f.error, pagesDone: f.pagesDone);
      return f.incoming ? l10n.faxProgressNotReceived(reason) : l10n.faxProgressFailed(reason);
    case FaxStage.cancelled:
      return l10n.faxStatusCancelled;
  }
}

/// The line of a list, the strip and a notification: where the fax stands,
/// with about how long it takes in place of the speed once that is known.
String faxRowText(AppLocalizations l10n, FaxItem f, {int? nowMs}) {
  final left = f.pace.left(l10n, nowMs ?? FaxPace.steadyMs());
  if (f.stage != FaxStage.sending || left.isEmpty) return faxProgressText(l10n, f);
  return '${faxPageText(l10n, f)}, $left';
}

/// "Sending page 1 of 4", without the speed.
String faxPageText(AppLocalizations l10n, FaxItem f) {
  if (f.stage != FaxStage.sending) return faxProgressText(l10n, f);
  final page = f.page > 0 ? f.page : f.pagesDone + 1;
  return l10n.faxProgressSendingPage('$page', '${f.pages > 0 ? f.pages : page}');
}

/// The share of a live fax that is done now, 0 to 1, for its meter; null
/// when nothing moves: it waits, or it is over.
double? faxShare(FaxItem f, {int? nowMs}) {
  if (!f.live) return null;
  return switch (f.stage) {
    FaxStage.sending || FaxStage.receiving => f.pace.share(nowMs ?? FaxPace.steadyMs()),
    FaxStage.connected => 0.02,
    FaxStage.dialling => 0,
    _ => null,
  };
}

/// The reason of a retry in a word or two ("Busy").
String faxRetryReason(AppLocalizations l10n, String code) => switch (code) {
  'busy' => l10n.faxReasonBusy,
  'no_answer' => l10n.faxReasonNoAnswer,
  'unavailable' => l10n.faxReasonUnavailable,
  'trunks_failed' => l10n.faxReasonTrunksFailed,
  'call_limit' => l10n.faxReasonCallLimit,
  'fax_failed' || 'negotiation_failed' || 'transmission_failed' => l10n.faxReasonFaxFailed,
  'hung_up' || 'line_dropped' => l10n.faxReasonHungUp,
  'timeout' => l10n.faxReasonTimeout,
  _ => l10n.faxReasonFailed,
};

/// The reason a fax failed, in a sentence. The refusals of a number use the
/// words of the API's refusals before a fax is queued (docs/fax.md).
String faxErrorText(AppLocalizations l10n, String code, {int pagesDone = 0}) => switch (code) {
  'busy' => l10n.faxErrorBusy,
  'no_answer' => l10n.faxErrorNoAnswer,
  'unavailable' => l10n.faxErrorUnavailable,
  'trunks_failed' => l10n.faxErrorTrunksFailed,
  'call_limit' => l10n.faxErrorCallLimit,
  // A country the outbound rules leave out is a refused number too.
  'number_not_allowed' || 'country_refused' => l10n.faxApiNumberNotAllowed,
  'sender_left' => l10n.faxErrorSenderLeft,
  'number_unreachable' => l10n.faxApiNumberUnreachable,
  'recipient_emergency' => l10n.faxApiRecipientEmergency,
  'recipient_help_line' => l10n.faxApiRecipientHelpLine,
  'recipient_internal' => l10n.faxApiRecipientInternal,
  'recipient_invalid' => l10n.faxErrorRecipientInvalid,
  'no_extension' => l10n.faxErrorNoExtension,
  'not_a_fax' => l10n.faxErrorNotAFax,
  'negotiation_failed' => l10n.faxErrorNegotiationFailed,
  'line_dropped' => l10n.faxErrorLineDropped('${pagesDone + 1}'),
  'transmission_failed' => l10n.faxErrorTransmissionFailed,
  'document_error' => l10n.faxErrorDocumentError,
  'timeout' => l10n.faxErrorTimeout,
  'interrupted' => l10n.faxErrorInterrupted,
  'maybe_sent' => l10n.faxErrorMaybeSent,
  'fax_failed' => l10n.faxErrorFaxFailed,
  'incomplete' => l10n.faxErrorIncomplete,
  'no_pages' => l10n.faxErrorNoPages,
  'too_large' => l10n.faxErrorTooLarge,
  // Codes of faxes from before the fixed list.
  'no_route' => l10n.faxErrorNoRoute,
  'barred' => l10n.faxErrorBarred,
  'blocked' => l10n.faxErrorBlocked,
  'refused' => l10n.faxErrorRefused,
  'unknown_number' => l10n.faxErrorUnknownNumber,
  'hung_up' => l10n.faxErrorHungUp,
  'cancelled' => l10n.faxErrorCancelled,
  _ => l10n.faxErrorFailed,
};

/// "3 pages".
String faxPagesText(AppLocalizations l10n, int count) =>
    count == 1 ? l10n.faxPagesOne('$count') : l10n.faxPagesOther('$count');
