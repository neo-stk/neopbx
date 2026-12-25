import 'dart:math' as math;

import 'package:material_ui/material_ui.dart' show immutable;

import '../../l10n/l10n.dart';

/// How a running fax moves between two messages of the server (docs/fax.md,
/// "Movement within a page"). The server says how far the page is, how long
/// it takes in all and how long the fax still takes, as of its answer; from
/// then on the app draws the movement itself. The times count from the moment
/// the answer arrived, on the device's steady clock, so a wrong clock on
/// either side changes nothing.
///
/// The web app draws the same from the same numbers (web-ui/src/lib/fax/pace.ts):
/// a change here is a change there.
@immutable
class FaxPace {
  const FaxPace({
    this.page = 0,
    this.pagesDone = 0,
    this.pages = 0,
    this.elapsedMs = 0,
    this.estimateMs = 0,
    this.leftMs = 0,
    this.atMs = 0,
    this.told = false,
  });

  /// The page going over; 0 while none does.
  final int page;
  final int pagesDone;

  /// All pages; 0 for a fax coming in, whose count nobody knows.
  final int pages;
  final int elapsedMs;

  /// How long the page takes in all, 0 when the server does not know.
  final int estimateMs;

  /// How long the whole fax still takes, 0 when that is not known.
  final int leftMs;

  /// When it arrived here, on [steadyMs].
  final int atMs;

  /// The server knows of times at all. One that does not (1.0.0) gives no
  /// page of a fax that is still coming in either.
  final bool told;

  /// The steady clock everything here counts on (tests move it).
  static int Function() steadyMs = () => _clock.elapsedMilliseconds;
  static final _clock = Stopwatch()..start();

  /// Up to here the page moves evenly; then it slows and never quite ends.
  static const _even = 0.85;

  /// Something moves between two messages.
  bool get moves => page > pagesDone && estimateMs > 0;

  /// How much of the page is over, 0 to under 1: only the server's word that
  /// it is over makes it whole.
  double pageShare(int nowMs) {
    if (page <= 0 || estimateMs <= 0) return 0;
    final x = math.max(0, elapsedMs + math.max(0, nowMs - atMs)) / estimateMs;
    if (x <= _even) return x;
    return math.min(0.99, 1 - (1 - _even) * math.exp(-(x - _even) / (1 - _even)));
  }

  /// How far the fax is, 0 to 1, for its bar: of all pages, or the page going
  /// over while nobody knows how many come.
  double share(int nowMs) {
    final going = page > pagesDone ? pageShare(nowMs) : 0.0;
    if (pages > 0) return math.min(1, (pagesDone + going) / pages);
    return page > 0 && page <= pagesDone ? 1 : going;
  }

  /// How long the fax still takes in rough words; empty when nobody can say.
  String left(AppLocalizations l10n, int nowMs) {
    if (leftMs <= 0) return '';
    // The pages after this one still wait however late this one is.
    final rest = math.max(0, leftMs - math.max(0, estimateMs - elapsedMs));
    final s = math.max(rest, leftMs - math.max(0, nowMs - atMs)) / 1000;
    if (s < 15) return l10n.faxLeftSeconds;
    if (s < 50) return l10n.faxLeftUnderMinute;
    if (s < 90) return l10n.faxLeftMinute;
    return l10n.faxLeftMinutes('${(s / 60).round()}');
  }

  @override
  bool operator ==(Object other) =>
      other is FaxPace &&
      other.page == page &&
      other.pagesDone == pagesDone &&
      other.pages == pages &&
      other.elapsedMs == elapsedMs &&
      other.estimateMs == estimateMs &&
      other.leftMs == leftMs &&
      other.atMs == atMs &&
      other.told == told;

  @override
  int get hashCode => Object.hash(page, pagesDone, pages, elapsedMs, estimateMs, leftMs, atMs, told);
}
