import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:intl/date_symbol_data_local.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_progress.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

/// Every state of a fax as the app words it, drawn from the stage model's
/// example sequences in docs/fax.md ("Example: a fax sent that finds the
/// line busy once", "Example: a fax received"): each `fax.changed` message
/// is applied to the fax as the list does, and the line is read after it.
void main() {
  final en = lookupAppLocalizations(const Locale('en'));
  final de = lookupAppLocalizations(const Locale('de'));
  setUpAll(initializeDateFormatting);
  setUp(() => setDisplayTimeConverter(toUtcDisplayTime));
  tearDown(() => setDisplayTimeConverter(toLocalDisplayTime));

  Map<String, Object?> msg(String json) => (jsonDecode(json) as Map<String, Object?>)['fax']! as Map<String, Object?>;

  test('a fax sent that finds the line busy once', () {
    final sequence = [
      '{"type": "fax.changed", "fax": {"id": "41", "direction": "out", "event": "queued", "status": "queued", "stage": "queued", "pages": 7, "pages_done": 0, "page": 0, "attempts": 0, "max_attempts": 3, "error": "", "next_attempt_at": "2026-12-14T13:59:58.000Z"}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "sending", "status": "sending", "stage": "dialling", "attempts": 1}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "retry_scheduled", "status": "queued", "stage": "retry_wait", "attempts": 1, "error": "busy", "next_attempt_at": "2026-12-14T14:05:01.900Z"}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "sending", "status": "sending", "stage": "dialling", "attempts": 2, "error": "busy"}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "connected"}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 1, "pages_done": 0, "rate_bps": 14400, "t38": true}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 3, "pages_done": 2}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "progress", "status": "sending", "stage": "sending", "page": 7, "pages_done": 6}}',
      '{"type": "fax.changed", "fax": {"id": "41", "event": "sent", "status": "sent", "stage": "done", "page": 0, "pages_done": 7, "attempts": 2, "error": ""}}',
    ];
    var fax = FaxItem(
      id: '41',
      direction: FaxDirection.outgoing,
      status: 'queued',
      stage: FaxStage.queued,
      createdAt: DateTime.utc(2026, 12, 14, 13, 59),
    );
    final lines = <String>[];
    final live = <bool>[];
    final stop = <bool>[];
    for (final m in sequence) {
      fax = fax.merge(msg(m));
      lines.add(faxProgressText(en, fax));
      live.add(fax.live);
      stop.add(fax.cancellable);
    }
    expect(lines, [
      'Waiting to be sent',
      'Dialling',
      'Busy, trying again at 14:05 (2 of 3)',
      'Dialling',
      'Connected',
      'Sending page 1 of 7, 14.4 kbit/s',
      'Sending page 3 of 7, 14.4 kbit/s',
      'Sending page 7 of 7, 14.4 kbit/s',
      '',
    ]);
    // Stop works at every step before the last page is out.
    expect(stop, [true, true, true, true, true, true, true, true, false]);
    expect(live.last, isFalse);
    expect(fax.retryable, isFalse);
    // The speed in the reader's language: 14,4 in German.
    expect(
      faxProgressText(de, fax.merge({'stage': 'sending', 'status': 'sending', 'page': 3})),
      'Sendet Seite 3 von 7, 14,4 kbit/s',
    );
  });

  test('a fax received knows only the pages that arrived', () {
    final sequence = [
      '{"type": "fax.changed", "fax": {"id": "42", "direction": "in", "event": "receiving", "status": "receiving", "stage": "connected", "pages": 0, "pages_done": 0, "page": 0}}',
      '{"type": "fax.changed", "fax": {"id": "42", "event": "progress", "status": "receiving", "stage": "receiving", "page": 1, "rate_bps": 9600}}',
      '{"type": "fax.changed", "fax": {"id": "42", "event": "progress", "status": "receiving", "stage": "receiving", "page": 2, "pages": 1, "pages_done": 1}}',
      '{"type": "fax.changed", "fax": {"id": "42", "event": "received", "status": "received", "stage": "done", "page": 0, "pages": 2, "pages_done": 2}}',
    ];
    var fax = FaxItem(
      id: '42',
      direction: FaxDirection.incoming,
      status: 'receiving',
      stage: FaxStage.connected,
      createdAt: DateTime.utc(2026, 12, 14, 9, 12),
    );
    final lines = [for (final m in sequence) faxProgressText(en, fax = fax.merge(msg(m)))];
    expect(lines, ['Connected', 'Receiving page 1, 9.6 kbit/s', 'Receiving page 2, 9.6 kbit/s', '']);
    expect(fax.unread, isTrue, reason: 'a fax that arrived and nobody opened');
    expect(fax.cancellable, isFalse, reason: 'nobody stops a fax that comes in');
  });

  test('a failure says why in plain words and offers Send again', () {
    FaxItem failed(String error, {int done = 0, FaxDirection dir = FaxDirection.outgoing}) => FaxItem(
      id: '9',
      direction: dir,
      status: 'failed',
      stage: FaxStage.failed,
      error: error,
      pagesDone: done,
      createdAt: DateTime.utc(2026, 12, 14),
    );
    expect(faxProgressText(en, failed('not_a_fax')), 'Not sent. The number did not answer as a fax machine.');
    expect(faxProgressText(en, failed('line_dropped', done: 2)), 'Not sent. The line dropped at page 3.');
    expect(
      faxProgressText(en, failed('number_not_allowed')),
      'Not sent. Your extension may not call this number, so it cannot get a fax from you. Ask an administrator.',
    );
    expect(faxProgressText(en, failed('no_pages', dir: FaxDirection.incoming)), 'Not received. No page arrived.');
    expect(faxProgressText(en, failed('something_new')), 'Not sent. The fax failed.');
    expect(faxProgressText(en, failed('sender_left')), 'Not sent. The sender may no longer send from this box.');
    expect(faxProgressText(en, failed('country_refused')), faxProgressText(en, failed('number_not_allowed')));
    // Send again only where a new try can work.
    for (final code in ['busy', 'no_answer', 'call_limit', 'line_dropped', 'interrupted', 'fax_failed']) {
      expect(failed(code).retryable, isTrue, reason: code);
    }
    for (final code in [
      'not_a_fax',
      'number_not_allowed',
      'country_refused',
      'recipient_emergency',
      'sender_left',
      'document_error',
    ]) {
      expect(failed(code).retryable, isFalse, reason: code);
    }
    expect(failed('busy').retryable, isTrue);
    expect(failed('no_pages', dir: FaxDirection.incoming).retryable, isFalse);

    final cancelled = failed('').merge({'status': 'cancelled', 'stage': 'cancelled', 'pages_done': 1});
    expect(faxProgressText(en, cancelled), 'Cancelled');
    expect(cancelled.retryable, isTrue);
  });

  test('a server without the stage model: the stage follows the status', () {
    FaxItem old(Map<String, Object?> j) =>
        FaxItem.fromJson({'id': '5', 'direction': 'out', 'created_at': '2026-12-14T10:00:00.000Z', ...j});
    expect(old({'status': 'queued'}).stage, FaxStage.queued);
    expect(
      old({'status': 'queued', 'attempts': 1, 'next_attempt_at': '2026-12-14T10:05:00.000Z'}).stage,
      FaxStage.retryWait,
    );
    expect(old({'status': 'sending'}).stage, FaxStage.dialling);
    expect(old({'status': 'sent'}).stage, FaxStage.done);
    expect(old({'status': 'failed', 'error': 'busy'}).stage, FaxStage.failed);
    expect(old({'status': 'sent', 'stage': 'done'}).pagesDone, 0, reason: 'a missing member is its default');
  });
}
