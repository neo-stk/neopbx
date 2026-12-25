import 'dart:typed_data';

import 'package:material_ui/material_ui.dart' show immutable;

import '../../core/api/generated/neopbx_api.g.dart' as api;
import 'fax_pace.dart';

/// Which way a fax went.
enum FaxDirection {
  incoming,
  outgoing;

  static FaxDirection parse(String? v) => v == 'out' ? outgoing : incoming;
}

/// How far a fax got: the stage model of docs/fax.md, "Progress". The same
/// in the API, the live message `fax.changed` and the CLI.
enum FaxStage {
  queued('queued'),
  retryWait('retry_wait'),
  dialling('dialling'),
  connected('connected'),
  sending('sending'),
  receiving('receiving'),
  done('done'),
  failed('failed'),
  cancelled('cancelled');

  const FaxStage(this.wire);

  final String wire;

  static FaxStage? parse(String? v) => values.where((s) => s.wire == v).firstOrNull;

  /// The fax waits, rings or runs: it can still change.
  bool get live => this != done && this != failed && this != cancelled;
}

/// A fax as the list, the reader and the progress show it.
@immutable
class FaxItem {
  const FaxItem({
    required this.id,
    required this.direction,
    required this.status,
    required this.stage,
    required this.createdAt,
    this.boxId = '',
    this.boxName = '',
    this.remoteNumber = '',
    this.remoteName = '',
    this.subject = '',
    this.pages = 0,
    this.pagesDone = 0,
    this.page = 0,
    this.rateBps = 0,
    this.t38 = false,
    this.error = '',
    this.attempts = 0,
    this.maxAttempts = 0,
    this.nextAttemptAt,
    this.readAt,
    this.hasDocument = false,
    this.sentBy,
    this.serverRetryable,
    this.print,
    this.pace = const FaxPace(),
  });

  factory FaxItem.fromApi(api.Fax f) => FaxItem.fromJson(f.toJson());

  /// Reads a fax of the API. Members a server of before the stage model
  /// lacks take their documented default; the stage then follows the status.
  factory FaxItem.fromJson(Map<String, Object?> j) {
    final status = j['status'] as String? ?? '';
    final attempts = _int(j['attempts']);
    final next = _time(j['next_attempt_at']);
    final error = j['error'] as String? ?? '';
    return FaxItem(
      id: '${j['id'] ?? ''}',
      boxId: '${j['box_id'] ?? ''}',
      boxName: j['box_name'] as String? ?? '',
      direction: FaxDirection.parse(j['direction'] as String?),
      status: status,
      stage: FaxStage.parse(j['stage'] as String?) ?? stageOfStatus(status, attempts: attempts, next: next),
      remoteNumber: j['remote_number'] as String? ?? '',
      remoteName: j['remote_name'] as String? ?? '',
      subject: j['subject'] as String? ?? '',
      pages: _int(j['pages']),
      pagesDone: _int(j['pages_done']),
      page: _int(j['page']),
      rateBps: _int(j['rate_bps']),
      t38: j['t38'] == true,
      error: error,
      attempts: attempts,
      maxAttempts: _int(j['max_attempts']),
      nextAttemptAt: next,
      readAt: _time(j['read_at']),
      createdAt: _time(j['created_at']) ?? DateTime.fromMillisecondsSinceEpoch(0, isUtc: true),
      hasDocument: j['has_document'] == true,
      sentBy: j['sent_by'] == null ? null : '${j['sent_by']}',
      serverRetryable: j['retryable'] is bool ? j['retryable']! as bool : null,
      print: j['print'] is Map ? FaxPrintout.fromJson((j['print']! as Map).cast()) : null,
      pace: _paceOf(
        j,
        stage: FaxStage.parse(j['stage'] as String?),
        incoming: j['direction'] != 'out',
        page: _int(j['page']),
        pagesDone: _int(j['pages_done']),
        pages: _int(j['pages']),
      ),
    );
  }

  /// How far the page is, as [j] says it now; nothing while no page goes over.
  static FaxPace _paceOf(
    Map<String, Object?> j, {
    required FaxStage? stage,
    required bool incoming,
    required int page,
    required int pagesDone,
    required int pages,
  }) => stage != FaxStage.sending && stage != FaxStage.receiving
      ? const FaxPace()
      : FaxPace(
          page: page,
          pagesDone: pagesDone,
          pages: incoming ? 0 : pages,
          elapsedMs: _int(j['page_elapsed_ms']),
          estimateMs: _int(j['page_estimate_ms']),
          leftMs: _int(j['left_ms']),
          atMs: _int(j['page_estimate_ms']) > 0 ? FaxPace.steadyMs() : 0,
          told: j.containsKey('page_estimate_ms'),
        );

  /// The stage a server without the stage model implies by its status.
  static FaxStage stageOfStatus(String status, {int attempts = 0, DateTime? next}) => switch (status) {
    'queued' when attempts > 0 && next != null => FaxStage.retryWait,
    'queued' => FaxStage.queued,
    'sending' => FaxStage.dialling,
    'receiving' => FaxStage.receiving,
    'sent' || 'received' => FaxStage.done,
    'failed' => FaxStage.failed,
    'cancelled' => FaxStage.cancelled,
    _ => FaxStage.done,
  };

  final String id;
  final String boxId;
  final String boxName;
  final FaxDirection direction;

  /// What the store keeps: queued, sending, sent, receiving, received,
  /// failed, cancelled.
  final String status;
  final FaxStage stage;

  /// Who sent it, or the number it goes to.
  final String remoteNumber;

  /// The recipient's name of a fax sent, the sending box of one between boxes.
  final String remoteName;
  final String subject;

  /// A sent fax's page count; for a received fax the pages that arrived.
  final int pages;
  final int pagesDone;

  /// The page going over now, 1 for the first; 0 when none does.
  final int page;
  final int rateBps;
  final bool t38;

  /// A code of docs/fax.md, "Reasons"; empty when it went well.
  final String error;
  final int attempts;
  final int maxAttempts;
  final DateTime? nextAttemptAt;
  final DateTime? readAt;
  final DateTime createdAt;
  final bool hasDocument;
  final String? sentBy;

  /// Whether the server would take `POST /api/faxes/{id}/retry` from this
  /// person now (`retryable`: the box's rule, the sender still there with an
  /// extension, the pages kept); null from a server without the member.
  final bool? serverRetryable;

  /// The newest print of the fax on its box's printer; null when it was
  /// never to be printed.
  final FaxPrintout? print;

  /// How far the page going over is, and when the server said so.
  final FaxPace pace;

  bool get incoming => direction == FaxDirection.incoming;

  /// A received fax nobody opened.
  bool get unread => incoming && status == 'received' && readAt == null;

  bool get live => stage.live;

  /// Stop works at every step before the last page is out (docs/fax.md,
  /// "Cancel"); the server answers what it did.
  bool get cancellable => !incoming && live;

  /// "Send again" where a new try can work: a fax that was stopped, or one
  /// that failed for a reason that may pass (docs/fax.md, "Reasons"), and
  /// that the server says it would send again (#1584).
  bool get retryable =>
      !incoming &&
      (serverRetryable ?? true) &&
      (stage == FaxStage.cancelled || (stage == FaxStage.failed && faxRetryReasons.contains(error)));

  /// Applies the members a `fax.changed` message carries. Members it lacks
  /// stay as they are.
  FaxItem merge(Map<String, Object?> m) {
    final status = m.containsKey('status') ? m['status'] as String? ?? this.status : this.status;
    final attempts = m.containsKey('attempts') ? _int(m['attempts']) : this.attempts;
    final next = m.containsKey('next_attempt_at') ? _time(m['next_attempt_at']) : nextAttemptAt;
    return FaxItem(
      id: id,
      boxId: m.containsKey('box_id') ? '${m['box_id']}' : boxId,
      boxName: boxName,
      direction: m.containsKey('direction') ? FaxDirection.parse(m['direction'] as String?) : direction,
      status: status,
      stage: m.containsKey('stage')
          ? FaxStage.parse(m['stage'] as String?) ?? stage
          : (m.containsKey('status') ? stageOfStatus(status, attempts: attempts, next: next) : stage),
      remoteNumber: m.containsKey('remote_number') ? m['remote_number'] as String? ?? '' : remoteNumber,
      remoteName: m.containsKey('remote_name') ? m['remote_name'] as String? ?? '' : remoteName,
      subject: subject,
      pages: m.containsKey('pages') ? _int(m['pages']) : pages,
      pagesDone: m.containsKey('pages_done') ? _int(m['pages_done']) : pagesDone,
      page: m.containsKey('page') ? _int(m['page']) : page,
      rateBps: m.containsKey('rate_bps') ? _int(m['rate_bps']) : rateBps,
      t38: m.containsKey('t38') ? m['t38'] == true : t38,
      error: m.containsKey('error') ? m['error'] as String? ?? '' : error,
      attempts: attempts,
      maxAttempts: m.containsKey('max_attempts') ? _int(m['max_attempts']) : maxAttempts,
      nextAttemptAt: next,
      readAt: m.containsKey('read_at') ? _time(m['read_at']) : readAt,
      createdAt: createdAt,
      hasDocument: m.containsKey('has_document') ? m['has_document'] == true : hasDocument,
      sentBy: sentBy,
      serverRetryable: m['retryable'] is bool ? m['retryable']! as bool : serverRetryable,
      print: print,
      pace: m.containsKey('page') || m.containsKey('stage') || m.containsKey('status')
          ? _paceOf(
              m,
              stage: m.containsKey('stage') ? FaxStage.parse(m['stage'] as String?) ?? stage : stage,
              incoming: m.containsKey('direction') ? m['direction'] != 'out' : incoming,
              page: m.containsKey('page') ? _int(m['page']) : page,
              pagesDone: m.containsKey('pages_done') ? _int(m['pages_done']) : pagesDone,
              pages: m.containsKey('pages') ? _int(m['pages']) : pages,
            )
          : pace,
    );
  }

  FaxItem withPrint(FaxPrintout print) => copyWith(print: print);

  FaxItem copyWith({DateTime? readAt, bool clearRead = false, FaxPrintout? print}) => FaxItem(
    id: id,
    boxId: boxId,
    boxName: boxName,
    direction: direction,
    status: status,
    stage: stage,
    remoteNumber: remoteNumber,
    remoteName: remoteName,
    subject: subject,
    pages: pages,
    pagesDone: pagesDone,
    page: page,
    rateBps: rateBps,
    t38: t38,
    error: error,
    attempts: attempts,
    maxAttempts: maxAttempts,
    nextAttemptAt: nextAttemptAt,
    readAt: clearRead ? null : (readAt ?? this.readAt),
    createdAt: createdAt,
    hasDocument: hasDocument,
    sentBy: sentBy,
    serverRetryable: serverRetryable,
    print: print ?? this.print,
    pace: pace,
  );

  /// The members the fax window's own process needs to show where the fax
  /// stands (fax_popup.dart): the ones of the API, as of this moment.
  Map<String, Object?> progressJson() => {
    'id': id,
    'direction': incoming ? 'in' : 'out',
    'status': status,
    'stage': stage.wire,
    'remote_number': remoteNumber,
    'remote_name': remoteName,
    'pages': pages,
    'pages_done': pagesDone,
    'page': page,
    'rate_bps': rateBps,
    'error': error,
    'attempts': attempts,
    'max_attempts': maxAttempts,
    'next_attempt_at': nextAttemptAt?.toIso8601String(),
    'created_at': createdAt.toIso8601String(),
    'retryable': serverRetryable,
    'page_elapsed_ms': pace.moves ? pace.elapsedMs + FaxPace.steadyMs() - pace.atMs : 0,
    'page_estimate_ms': pace.estimateMs,
    'left_ms': pace.leftMs > 0 ? (pace.leftMs - (FaxPace.steadyMs() - pace.atMs)).clamp(1000, pace.leftMs) : 0,
  };

  @override
  bool operator ==(Object other) =>
      other is FaxItem &&
      other.id == id &&
      other.status == status &&
      other.stage == stage &&
      other.page == page &&
      other.pagesDone == pagesDone &&
      other.pages == pages &&
      other.rateBps == rateBps &&
      other.error == error &&
      other.attempts == attempts &&
      other.nextAttemptAt == nextAttemptAt &&
      other.readAt == readAt &&
      other.serverRetryable == serverRetryable &&
      other.print == print &&
      other.remoteName == remoteName &&
      other.remoteNumber == remoteNumber &&
      other.hasDocument == hasDocument &&
      other.pace == pace;

  @override
  int get hashCode => Object.hash(id, status, stage, page, pagesDone, pages, error, attempts, readAt);
}

/// A fax on its way to the paper (docs/fax.md, "Printing").
@immutable
class FaxPrintout {
  const FaxPrintout({required this.state, this.printer = '', this.reason = '', this.elsewhere = false});

  factory FaxPrintout.fromJson(Map<String, Object?> j) => FaxPrintout(
    state: j['state'] as String? ?? '',
    printer: j['printer_name'] as String? ?? '',
    reason: j['reason_text'] as String? ?? '',
    elsewhere: j['elsewhere'] as bool? ?? false,
  );

  /// waiting, sending, printing, printed, failed, unsure or cancelled.
  final String state;
  final String printer;

  /// What holds it up or why it failed, a sentence of the server.
  final String reason;

  /// Its computer has been off for long: another printer may take it now.
  final bool elsewhere;

  /// Nobody knows whether it came out: a person looks there first.
  bool get mayBeOut => state == 'unsure' || (elsewhere && state != 'waiting');

  /// It waits for the printer or is there: printing again waits for its end.
  bool get running => state == 'waiting' || state == 'sending' || state == 'printing';

  @override
  bool operator ==(Object other) =>
      other is FaxPrintout &&
      other.state == state &&
      other.printer == printer &&
      other.reason == reason &&
      other.elsewhere == elsewhere;

  @override
  int get hashCode => Object.hash(state, printer, reason, elsewhere);
}

/// A printer a fax can be printed on, by name only.
typedef FaxPrinterName = ({String id, String name});

/// A fax box the person reads or may send from.
@immutable
class FaxBoxInfo {
  const FaxBoxInfo({
    required this.id,
    required this.name,
    this.kind = 'user',
    this.faxNumber = '',
    this.number = '',
    this.prints = false,
    this.picksPrinter = false,
  });

  factory FaxBoxInfo.fromApi(api.FaxBox b) => FaxBoxInfo(
    id: b.id,
    name: b.name,
    kind: b.kind,
    faxNumber: b.faxNumber,
    number: b.number,
    prints: b.allowed?.print ?? false,
    picksPrinter: b.allowed?.pickPrinter ?? false,
  );

  final String id;
  final String name;

  /// user, department or shared.
  final String kind;
  final String faxNumber;
  final String number;

  /// The box has a printer the person may print its faxes on.
  final bool prints;

  /// The box may use more than one printer.
  final bool picksPrinter;

  bool get personal => kind == 'user';

  @override
  bool operator ==(Object other) =>
      other is FaxBoxInfo &&
      other.id == id &&
      other.name == name &&
      other.prints == prints &&
      other.picksPrinter == picksPrinter;

  @override
  int get hashCode => Object.hash(id, name);
}

/// Where a fax may be forwarded by mail (`forward` of `GET /api/fax/limits`,
/// decision P109): any address, only addresses at the listed domains, or
/// not at all.
enum FaxForwardMode {
  any,
  domains,
  off;

  static FaxForwardMode of(String s) => switch (s) {
    'domains' => domains,
    'off' => off,
    _ => any,
  };
}

/// The server's limits for sending and forwarding (`GET /api/fax/limits`).
/// The defaults are the server's own, for the fakes; the app shows a limit
/// only from the server's answer.
@immutable
class FaxUploadLimits {
  const FaxUploadLimits({
    this.maxBytes = 20 * 1000 * 1000,
    this.maxPages = 50,
    this.pdf = true,
    this.forward = FaxForwardMode.any,
    this.forwardDomains = const [],
    this.forwardAddresses = 5,
  });

  final int maxBytes;
  final int maxPages;

  /// The server draws PDFs (poppler is installed).
  final bool pdf;

  final FaxForwardMode forward;

  /// The domains of [FaxForwardMode.domains]
  final List<String> forwardDomains;

  /// How many addresses one forward takes
  final int forwardAddresses;
}

/// One file of a fax: a PDF, a picture or a scanned page.
@immutable
class FaxDocument {
  const FaxDocument({required this.name, required this.bytes, required this.mediaType});

  final String name;
  final Uint8List bytes;
  final String mediaType;

  bool get isPdf => mediaType == 'application/pdf';
}

/// A fax being written.
@immutable
class FaxDraft {
  const FaxDraft({
    this.number = '',
    this.recipientName = '',
    this.boxId,
    this.documents = const [],
    this.cover = false,
    this.note = '',
  });

  final String number;
  final String recipientName;

  /// Empty sends from the person's own box (#1459).
  final String? boxId;
  final List<FaxDocument> documents;
  final bool cover;
  final String note;

  bool get hasContent => documents.isNotEmpty || cover;

  FaxDraft copyWith({
    String? number,
    String? recipientName,
    String? boxId,
    List<FaxDocument>? documents,
    bool? cover,
    String? note,
  }) => FaxDraft(
    number: number ?? this.number,
    recipientName: recipientName ?? this.recipientName,
    boxId: boxId ?? this.boxId,
    documents: documents ?? this.documents,
    cover: cover ?? this.cover,
    note: note ?? this.note,
  );
}

/// The pages as the recipient gets them (`POST /api/faxes/preview`).
@immutable
class FaxPreview {
  const FaxPreview({required this.pages, required this.images});

  final int pages;

  /// PNG bytes of each page.
  final List<Uint8List> images;
}

/// A page of faxes and how many there are.
@immutable
class FaxListPage {
  const FaxListPage({required this.items, required this.total});

  final List<FaxItem> items;
  final int total;
}

/// The reasons a fax that failed may go through when it is sent again: the
/// ones the queue tries again itself, and the codes of faxes from before
/// the fixed list that meant the same. A refused number, an emergency
/// number, a sender who may no longer send or a fax machine that is none
/// fails again.
const faxRetryReasons = {
  'busy',
  'no_answer',
  'unavailable',
  'trunks_failed',
  'call_limit',
  'negotiation_failed',
  'line_dropped',
  'transmission_failed',
  'timeout',
  'interrupted',
  // The server restarted during the fax: the person decides
  'maybe_sent',
  'fax_failed',
  'hung_up',
  'failed',
};

int _int(Object? v) => v is int ? v : (v is num ? v.toInt() : int.tryParse('${v ?? ''}') ?? 0);

DateTime? _time(Object? v) => v is String && v.isNotEmpty ? DateTime.tryParse(v)?.toUtc() : null;
