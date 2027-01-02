import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/phone_systems/connection.dart';
import 'fax_models.dart';

/// Everything the fax feature reads from and writes to NeoPBX
/// (docs/fax.md, "The API"). Screens reach it through
/// `faxRepositoryProvider`; tests give it [FakeFaxRepository].
abstract interface class FaxRepository {
  /// The boxes the person reads themselves (`mine=true`).
  Future<List<FaxBoxInfo>> myBoxes();

  /// The boxes the person may send from.
  Future<List<FaxBoxInfo>> sendableBoxes();

  /// Received and sent faxes of the person's boxes, newest first.
  Future<FaxListPage> list({String? boxId, int limit = 100, int offset = 0});

  /// How many received faxes of the person's boxes nobody opened.
  Future<int> unreadCount();

  /// The id of the newest one of them, null when all were opened.
  Future<String?> newestUnread();

  Future<FaxItem> get(String id);

  /// One page as a PNG, [width] pixels wide.
  Future<Uint8List> pageImage(String id, int page, {int width = 1200});

  /// The PDF. Opening it marks a received fax read on the server.
  Future<Uint8List> document(String id);

  Future<FaxItem> markRead(String id);
  Future<FaxItem> markUnread(String id);
  Future<void> delete(String id);
  Future<FaxItem> retry(String id);
  Future<FaxItem> cancel(String id);

  /// Prints the fax on its box's printer, or on [printer].
  Future<FaxItem> print(String id, {String? printer});

  /// The printers that can take the fax now instead of its box's.
  Future<List<FaxPrinterName>> otherPrinters(String id);

  /// Mails the fax as PDF to 1 to 5 addresses.
  Future<void> forward(String id, List<String> to);

  Future<FaxUploadLimits> limits();

  /// The pages as the recipient gets them, with every refusal of sending
  /// ([ApiException] with its code) and nothing stored.
  Future<FaxPreview> preview(FaxDraft draft, {int width = 640});

  Future<FaxItem> send(FaxDraft draft);
}

/// The fax routes of a phone system.
class ServerFaxRepository implements FaxRepository {
  ServerFaxRepository(this._connection, {Random? random}) : _random = random ?? Random.secure();

  final ServerConnection _connection;
  final Random _random;

  api.NeoPbxApi get _api => _connection.api;

  @override
  Future<List<FaxBoxInfo>> myBoxes() async {
    final page = await _api.listFaxBoxes(mine: 'true', limit: 200);
    return _sorted([for (final b in page.items) FaxBoxInfo.fromApi(b)]);
  }

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async {
    final page = await _api.listFaxBoxes(sendable: 'true', limit: 200);
    return _sorted([for (final b in page.items) FaxBoxInfo.fromApi(b)]);
  }

  /// The person's own box first, then by name.
  List<FaxBoxInfo> _sorted(List<FaxBoxInfo> boxes) => boxes
    ..sort((a, b) {
      if (a.personal != b.personal) return a.personal ? -1 : 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });

  @override
  Future<FaxListPage> list({String? boxId, int limit = 100, int offset = 0}) async {
    final page = await _api.listFaxes(mine: 'true', boxId: boxId, limit: limit, offset: offset);
    return FaxListPage(items: [for (final f in page.items) FaxItem.fromApi(f)], total: page.total);
  }

  @override
  Future<int> unreadCount() async {
    final page = await _api.listFaxes(mine: 'true', direction: 'in', unread: 'true', limit: 1);
    return page.total;
  }

  @override
  Future<String?> newestUnread() async {
    final page = await _api.listFaxes(mine: 'true', direction: 'in', unread: 'true', limit: 1);
    return page.items.firstOrNull?.id;
  }

  @override
  Future<FaxItem> get(String id) async => FaxItem.fromApi(await _api.getFax(id: id));

  @override
  Future<Uint8List> pageImage(String id, int page, {int width = 1200}) async {
    final r = await _api.getFaxPage(id: id, page: '$page', width: '$width');
    if (!r.ok) throw _refusal(r);
    return r.body;
  }

  @override
  Future<Uint8List> document(String id) async {
    final r = await _api.getFaxDocument(id: id);
    if (!r.ok) throw _refusal(r);
    return r.body;
  }

  ApiException _refusal(ApiResponse r) {
    try {
      final env = jsonDecode(r.text);
      if (env is Map<String, Object?>) {
        return ApiException(
          ApiFailure.refused,
          status: r.status,
          code: env['code'] as String? ?? '',
          message: env['error'] as String? ?? '',
        );
      }
    } on FormatException {
      // Not the envelope.
    }
    return ApiException(ApiFailure.badAnswer, status: r.status);
  }

  @override
  Future<FaxItem> markRead(String id) async => FaxItem.fromApi(await _api.markFaxRead(id: id));

  @override
  Future<FaxItem> markUnread(String id) async => FaxItem.fromApi(await _api.markFaxUnread(id: id));

  @override
  Future<void> delete(String id) => _api.deleteFax(id: id);

  @override
  Future<FaxItem> retry(String id) async => FaxItem.fromApi(await _api.retryFax(id: id));

  @override
  Future<FaxItem> cancel(String id) async => FaxItem.fromApi(await _api.cancelFax(id: id));

  @override
  Future<FaxItem> print(String id, {String? printer}) async => FaxItem.fromApi(
    await _api.printFax(
      id: id,
      body: printer == null ? null : api.PrintFaxBody(printerId: printer),
    ),
  );

  @override
  Future<List<FaxPrinterName>> otherPrinters(String id) async => [
    for (final p in (await _api.listOtherFaxPrinters(id: id)).items) (id: p.id, name: p.name),
  ];

  @override
  Future<void> forward(String id, List<String> to) async {
    await _api.forwardFax(
      id: id,
      body: api.ForwardFaxBody(to: to),
    );
  }

  @override
  Future<FaxUploadLimits> limits() async {
    final l = await _api.getFaxLimits();
    return FaxUploadLimits(
      maxBytes: l.maxUploadBytes,
      maxPages: l.maxPages,
      pdf: l.pdf,
      forward: FaxForwardMode.of(l.forward),
      forwardDomains: l.forwardDomains,
      forwardAddresses: l.forwardAddresses,
    );
  }

  @override
  Future<FaxPreview> preview(FaxDraft draft, {int width = 640}) async {
    final data = await _api.previewFax(
      body: faxForm(draft, width: width, random: _random),
    );
    return FaxPreview(pages: data.pages, images: [for (final i in data.images) decodeDataUrl(i)]);
  }

  @override
  Future<FaxItem> send(FaxDraft draft) async =>
      FaxItem.fromApi(await _api.sendFax(body: faxForm(draft, random: _random)));
}

/// The multipart form of sending and the preview: the fields, then one
/// `file` part per document in the order the person gave them.
ApiBody faxForm(FaxDraft draft, {int? width, Random? random}) {
  final rnd = random ?? Random.secure();
  final boundary = 'neopbx-fax-${List.generate(16, (_) => rnd.nextInt(36).toRadixString(36)).join()}';
  final out = BytesBuilder(copy: false);
  void field(String name, String value) {
    out
      ..add(utf8.encode('--$boundary\r\nContent-Disposition: form-data; name="$name"\r\n\r\n'))
      ..add(utf8.encode(value))
      ..add(utf8.encode('\r\n'));
  }

  final box = draft.boxId;
  if (box != null && box.isNotEmpty) field('box_id', box);
  field('number', draft.number.trim());
  if (draft.recipientName.trim().isNotEmpty) field('recipient_name', draft.recipientName.trim());
  if (draft.cover) {
    field('cover', 'true');
    if (draft.note.trim().isNotEmpty) field('note', draft.note.trim());
  }
  if (width != null) field('width', '$width');
  for (final doc in draft.documents) {
    final name = doc.name.replaceAll(RegExp(r'["\r\n\\]'), '_');
    out
      ..add(
        utf8.encode(
          '--$boundary\r\nContent-Disposition: form-data; name="file"; filename="$name"\r\n'
          'Content-Type: ${doc.mediaType}\r\n\r\n',
        ),
      )
      ..add(doc.bytes)
      ..add(utf8.encode('\r\n'));
  }
  out.add(utf8.encode('--$boundary--\r\n'));
  return ApiBody(out.takeBytes(), 'multipart/form-data; boundary=$boundary');
}

/// The bytes of a `data:image/png;base64,...` URL.
Uint8List decodeDataUrl(String url) {
  final comma = url.indexOf(',');
  if (!url.startsWith('data:') || comma < 0) return Uint8List(0);
  return base64Decode(url.substring(comma + 1));
}

/// A fax server in memory, for tests and the gallery. Faxes it sends move
/// through the stages only when a test says so ([advance]).
class FakeFaxRepository implements FaxRepository {
  FakeFaxRepository({
    List<FaxBoxInfo>? boxes,
    List<FaxItem>? faxes,
    this.limitsValue = const FaxUploadLimits(),
    Uint8List? pagePng,
  }) : boxes = boxes ?? const [FaxBoxInfo(id: '1', name: 'Clara Fernhill', faxNumber: '+493023125400')],
       faxes = [...?faxes],
       pagePng = pagePng ?? Uint8List(0);

  final List<FaxBoxInfo> boxes;
  final List<FaxItem> faxes;
  final FaxUploadLimits limitsValue;
  final Uint8List pagePng;

  /// The refusal the next preview and send answer, by its code.
  ApiException? refusal;

  /// The refusal the next forward answers, in the server's words.
  ApiException? forwardRefusal;

  /// What asking for the limits throws: the app then knows no limit.
  Object? limitsError;

  /// Every draft the fake was asked to preview or send.
  final previews = <FaxDraft>[];
  final sent = <FaxDraft>[];
  final calls = <String>[];
  int _next = 900;

  /// What the next cancel answers instead of stopping the fax.
  ApiException? cancelRefusal;

  /// Error of every read, to draw the error state.
  Object? failWith;

  @override
  Future<List<FaxBoxInfo>> myBoxes() async {
    if (failWith != null) throw failWith!;
    return boxes;
  }

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async => boxes;

  @override
  Future<FaxListPage> list({String? boxId, int limit = 100, int offset = 0}) async {
    if (failWith != null) throw failWith!;
    final items = [
      for (final f in faxes)
        if (boxId == null || f.boxId == boxId) f,
    ]..sort((a, b) => b.createdAt.compareTo(a.createdAt));
    return FaxListPage(items: items.skip(offset).take(limit).toList(), total: items.length);
  }

  @override
  Future<int> unreadCount() async => faxes.where((f) => f.unread).length;

  @override
  Future<String?> newestUnread() async => (await list()).items.where((f) => f.unread).firstOrNull?.id;

  @override
  Future<FaxItem> get(String id) async {
    final f = faxes.where((f) => f.id == id).firstOrNull;
    if (f == null) throw const ApiException(ApiFailure.refused, status: 404, code: 'fax_not_found');
    return f;
  }

  @override
  Future<Uint8List> pageImage(String id, int page, {int width = 1200}) async => pagePng;

  @override
  Future<Uint8List> document(String id) async {
    calls.add('document $id');
    return Uint8List.fromList(utf8.encode('%PDF-1.4\n'));
  }

  void _put(FaxItem f) {
    final i = faxes.indexWhere((x) => x.id == f.id);
    if (i >= 0) faxes[i] = f;
  }

  @override
  Future<FaxItem> markRead(String id) async {
    calls.add('read $id');
    final f = (await get(id)).copyWith(readAt: DateTime.utc(2026, 12, 14, 9));
    _put(f);
    return f;
  }

  @override
  Future<FaxItem> markUnread(String id) async {
    calls.add('unread $id');
    final f = (await get(id)).copyWith(clearRead: true);
    _put(f);
    return f;
  }

  @override
  Future<FaxItem> print(String id, {String? printer}) async {
    calls.add(printer == null ? 'print $id' : 'print $id on $printer');
    final f = await get(id);
    final name = printers.where((p) => p.id == printer).firstOrNull?.name ?? 'Office';
    final next = f.withPrint(FaxPrintout(state: 'waiting', printer: name));
    _put(next);
    return next;
  }

  /// What [otherPrinters] answers.
  List<FaxPrinterName> printers = const [];

  @override
  Future<List<FaxPrinterName>> otherPrinters(String id) async => printers;

  @override
  Future<void> delete(String id) async {
    calls.add('delete $id');
    faxes.removeWhere((f) => f.id == id);
  }

  @override
  Future<FaxItem> retry(String id) async {
    calls.add('retry $id');
    final f = (await get(id)).merge({'status': 'queued', 'stage': 'queued', 'error': '', 'attempts': 0});
    _put(f);
    return f;
  }

  @override
  Future<FaxItem> cancel(String id) async {
    calls.add('cancel $id');
    final refused = cancelRefusal;
    if (refused != null) {
      cancelRefusal = null;
      throw refused;
    }
    final f = (await get(id)).merge({'status': 'cancelled', 'stage': 'cancelled', 'page': 0});
    _put(f);
    return f;
  }

  @override
  Future<void> forward(String id, List<String> to) async {
    final r = forwardRefusal;
    if (r != null) throw r;
    calls.add('forward $id ${to.join(',')}');
  }

  @override
  Future<FaxUploadLimits> limits() async {
    final e = limitsError;
    if (e != null) throw e;
    return limitsValue;
  }

  int pagesOf(FaxDraft d) => d.documents.length + (d.cover ? 1 : 0);

  @override
  Future<FaxPreview> preview(FaxDraft draft, {int width = 640}) async {
    previews.add(draft);
    if (refusal != null) throw refusal!;
    final n = pagesOf(draft);
    return FaxPreview(pages: n, images: List.filled(n, pagePng));
  }

  @override
  Future<FaxItem> send(FaxDraft draft) async {
    sent.add(draft);
    if (refusal != null) throw refusal!;
    final f = FaxItem(
      id: '${_next++}',
      boxId: draft.boxId ?? boxes.first.id,
      boxName: boxes.first.name,
      direction: FaxDirection.outgoing,
      status: 'queued',
      stage: FaxStage.queued,
      createdAt: DateTime.now().toUtc(),
      remoteNumber: draft.number,
      remoteName: draft.recipientName,
      pages: pagesOf(draft),
      maxAttempts: 3,
    );
    faxes.add(f);
    return f;
  }
}
