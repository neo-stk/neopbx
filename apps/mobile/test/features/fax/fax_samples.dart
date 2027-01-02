import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_repository.dart';

/// The time the samples are seen at.
final faxNow = DateTime.utc(2026, 12, 14, 13, 30);

FaxItem sampleFax(
  String id, {
  FaxDirection direction = FaxDirection.incoming,
  String status = 'received',
  FaxStage stage = FaxStage.done,
  String number = '+493023125417',
  String name = '',
  int pages = 2,
  int pagesDone = 0,
  int page = 0,
  int rateBps = 14400,
  String error = '',
  int attempts = 1,
  int maxAttempts = 3,
  DateTime? next,
  DateTime? readAt,
  Duration ago = const Duration(hours: 1),
  String boxId = '1',
  String boxName = 'Clara Fernhill',
  bool hasDocument = true,
  String? sentBy,
}) => FaxItem(
  id: id,
  direction: direction,
  status: status,
  stage: stage,
  createdAt: faxNow.subtract(ago),
  remoteNumber: number,
  remoteName: name,
  pages: pages,
  pagesDone: pagesDone,
  page: page,
  rateBps: rateBps,
  error: error,
  attempts: attempts,
  maxAttempts: maxAttempts,
  nextAttemptAt: next,
  readAt: readAt,
  boxId: boxId,
  boxName: boxName,
  hasDocument: hasDocument,
  sentBy: sentBy,
);

/// Faxes of Fernhill IT's Clara Fernhill: new ones, read ones, one being
/// sent, one waiting for a retry and one that failed.
List<FaxItem> sampleFaxes() => [
  sampleFax(
    '41',
    direction: FaxDirection.outgoing,
    status: 'sending',
    stage: FaxStage.sending,
    number: '+493023125950',
    name: 'Nordlicht Bäckerei',
    pages: 7,
    page: 3,
    pagesDone: 2,
    ago: const Duration(minutes: 2),
  ),
  sampleFax('40', number: '+493023125417', pages: 3, ago: const Duration(minutes: 25)),
  sampleFax(
    '39',
    direction: FaxDirection.outgoing,
    status: 'queued',
    stage: FaxStage.retryWait,
    number: '+493023125630',
    name: 'Praxis Dr. Albers',
    pages: 2,
    error: 'busy',
    attempts: 1,
    next: DateTime.utc(2026, 12, 14, 13, 5),
    ago: const Duration(minutes: 40),
  ),
  sampleFax(
    '38',
    number: '+493023125288',
    name: 'Steuerbüro Haas',
    pages: 4,
    readAt: faxNow.subtract(const Duration(hours: 2)),
    ago: const Duration(hours: 3),
  ),
  sampleFax(
    '37',
    direction: FaxDirection.outgoing,
    status: 'failed',
    stage: FaxStage.failed,
    number: '+493023125771',
    name: 'Autohaus Kranich',
    pages: 1,
    error: 'not_a_fax',
    attempts: 1,
    ago: const Duration(days: 1),
  ),
  sampleFax(
    '36',
    direction: FaxDirection.outgoing,
    status: 'sent',
    number: '+493023125950',
    name: 'Nordlicht Bäckerei',
    pages: 5,
    ago: const Duration(days: 2),
  ),
];

/// A fax page drawn for the samples: a letter head, a few lines and a
/// table, black on white as a fax machine prints it.
Future<Uint8List> samplePagePng(WidgetTester tester, {int width = 620}) async {
  final png = await tester.runAsync(() async {
    final h = (width * 1.414).round();
    final recorder = ui.PictureRecorder();
    final canvas = ui.Canvas(recorder);
    final black = ui.Paint()..color = const ui.Color(0xFF000000);
    canvas.drawRect(
      ui.Rect.fromLTWH(0, 0, width.toDouble(), h.toDouble()),
      ui.Paint()..color = const ui.Color(0xFFFFFFFF),
    );
    void text(String s, double x, double y, double size, {bool bold = false}) {
      final b =
          ui.ParagraphBuilder(
              ui.ParagraphStyle(
                fontFamily: 'IBM Plex Sans',
                fontSize: size,
                fontWeight: bold ? ui.FontWeight.w600 : ui.FontWeight.w400,
              ),
            )
            ..pushStyle(ui.TextStyle(color: const ui.Color(0xFF000000)))
            ..addText(s);
      final p = b.build()..layout(ui.ParagraphConstraints(width: width - x - 40));
      canvas.drawParagraph(p, ui.Offset(x, y));
    }

    final u = width / 620;
    text('Nordlicht Bäckerei', 48 * u, 56 * u, 22 * u, bold: true);
    text('Hauptstraße 12, 10827 Berlin', 48 * u, 88 * u, 12 * u);
    text('Fax +49 30 23125 417', 48 * u, 106 * u, 12 * u);
    text('Bestellung 1042', 48 * u, 170 * u, 18 * u, bold: true);
    text('An Fernhill IT, Clara Fernhill', 48 * u, 200 * u, 13 * u);
    for (var i = 0; i < 6; i++) {
      final y = (250 + i * 34) * u;
      text(['Brötchen', 'Croissants', 'Brezeln', 'Kuchen', 'Kaffee', 'Lieferung'][i], 48 * u, y, 13 * u);
      text('${(i + 2) * 12},00 €', 460 * u, y, 13 * u);
      canvas.drawRect(ui.Rect.fromLTWH(48 * u, y + 24 * u, (width - 96 * u).toDouble(), 1), black);
    }
    for (var i = 0; i < 8; i++) {
      canvas.drawRect(
        ui.Rect.fromLTWH(48 * u, (500 + i * 22) * u, (width - 96 * u) * (i.isEven ? 0.92 : 0.7), 6 * u),
        black,
      );
    }
    final image = await recorder.endRecording().toImage(width, h);
    final data = await image.toByteData(format: ui.ImageByteFormat.png);
    return data!.buffer.asUint8List();
  });
  return png!;
}

/// The sample repository: Clara reads her own box and the shared Office box.
Future<FakeFaxRepository> sampleRepository(
  WidgetTester tester, {
  bool twoBoxes = true,
  FaxUploadLimits limits = const FaxUploadLimits(),
}) async => FakeFaxRepository(
  limitsValue: limits,
  boxes: [
    const FaxBoxInfo(id: '1', name: 'Clara Fernhill', faxNumber: '+493023125400'),
    if (twoBoxes) const FaxBoxInfo(id: '2', name: 'Office', kind: 'shared', faxNumber: '+493023125401'),
  ],
  faxes: sampleFaxes(),
  pagePng: await samplePagePng(tester),
);
