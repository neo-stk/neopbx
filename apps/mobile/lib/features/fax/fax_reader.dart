import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/display_time.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../dialpad/number_format.dart';
import 'fax_files.dart';
import 'fax_models.dart';
import 'fax_progress.dart';
import 'fax_providers.dart';
import 'fax_sender.dart';
import 'fax_widgets.dart';

/// A page of a fax as a PNG, drawn by the server at a width (docs/fax.md,
/// "Reading faxes in the web caller"). Kept while the fax is open.
final faxPageImageProvider = FutureProvider.autoDispose.family<Uint8List, (String, int, int)>((ref, key) async {
  final repo = ref.watch(faxRepositoryProvider);
  if (repo == null) throw const ApiException(ApiFailure.refused, status: 404);
  final link = ref.keepAlive();
  final forget = Timer(const Duration(minutes: 2), link.close);
  ref.onDispose(forget.cancel);
  return repo.pageImage(key.$1, key.$2, width: key.$3);
});

/// The width the server draws at for a place this wide: one of its steps.
int faxPageWidth(double logical, double ratio) {
  final px = logical * ratio;
  for (final step in const [320, 640, 1200]) {
    if (px <= step) return step;
  }
  return 1728;
}

/// One fax opened: one large page at a time (swipe and pinch on a phone;
/// the strip of pages and the arrow keys where there is room), where it
/// stands while it runs, and what to do with it.
class FaxReader extends ConsumerStatefulWidget {
  const FaxReader({required this.faxId, super.key, this.embedded = false});

  final String faxId;

  /// Beside the list: no back button.
  final bool embedded;

  @override
  ConsumerState<FaxReader> createState() => _FaxReaderState();
}

class _FaxReaderState extends ConsumerState<FaxReader> {
  final _pages = PageController();
  final _focus = FocusNode();
  int _page = 0;
  FaxItem? _loaded;
  Object? _error;
  bool _marked = false;

  @override
  void initState() {
    super.initState();
    // After the first frame: opening marks the fax read, which changes the
    // list the reader is built from.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_load());
    });
  }

  @override
  void dispose() {
    _pages.dispose();
    _focus.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final inList = _fromList();
    if (inList != null) {
      _markRead(inList);
      return;
    }
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) return;
    try {
      final f = await repo.get(widget.faxId);
      if (!mounted) return;
      setState(() => _loaded = f);
      _markRead(f);
    } on Object catch (e) {
      if (mounted) setState(() => _error = e);
    }
  }

  FaxItem? _fromList() => ref.read(faxControllerProvider).value?.items.where((f) => f.id == widget.faxId).firstOrNull;

  /// Opening a received fax marks it read, as in the web caller.
  void _markRead(FaxItem f) {
    if (_marked || !f.unread) return;
    _marked = true;
    unawaited(ref.read(faxControllerProvider.notifier).markRead(f));
  }

  void _go(int page, int count) {
    if (count == 0) return;
    final p = page.clamp(0, count - 1);
    setState(() => _page = p);
    if (_pages.hasClients) {
      unawaited(
        context.reduceMotion
            ? Future.sync(() => _pages.jumpToPage(p))
            : _pages.animateToPage(p, duration: const Duration(milliseconds: 220), curve: Curves.easeOut),
      );
    }
  }

  void _back() {
    if (context.canPop()) {
      context.pop();
    } else {
      context.go('/fax');
    }
  }

  Future<void> _pdf(FaxItem f, {required bool share}) async {
    final repo = ref.read(faxRepositoryProvider);
    final files = ref.read(faxFilePlatformProvider);
    if (repo == null) return;
    try {
      final bytes = await repo.document(f.id);
      final name = 'fax-${f.id}.pdf';
      await (share ? files.sharePdf(name, bytes) : files.savePdf(name, bytes));
    } on Object {
      if (mounted) _notice(context.l10n.faxActionFailed);
    }
  }

  void _notice(String text) {
    ScaffoldMessenger.maybeOf(context)?.showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _forward(FaxItem f) async {
    final l10n = context.l10n;
    final sent = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => _ForwardSheet(bottom: bottom, fax: f),
    );
    if (sent == true && mounted) _notice(l10n.faxForwardedOne);
  }

  Future<void> _delete(FaxItem f) async {
    final l10n = context.l10n;
    final name = faxPartyName(l10n, f);
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => NeoSheet(
        title: l10n.faxDeleteTitle(name),
        bottom: bottom,
        body: Text(l10n.faxDeleteMessage, style: NeoText.body.copyWith(color: sheetContext.neo.ink2)),
        actions: [
          NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop(false)),
          NeoButton(
            key: const ValueKey('fax-delete-confirm'),
            label: l10n.faxDelete,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    try {
      await ref.read(faxControllerProvider.notifier).delete(f);
      if (mounted) {
        _notice(l10n.faxDeleted);
        if (!widget.embedded) _back();
      }
    } on Object {
      if (mounted) _notice(l10n.faxActionFailed);
    }
  }

  Future<void> _markUnread(FaxItem f) async {
    try {
      await ref.read(faxControllerProvider.notifier).markUnread(f);
      if (mounted && !widget.embedded) _back();
    } on Object {
      if (mounted) _notice(context.l10n.faxActionFailed);
    }
  }

  Future<void> _cancel(FaxItem f) async {
    final l10n = context.l10n;
    final name = faxPartyName(l10n, f);
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => NeoSheet(
        title: l10n.faxCancelTitle,
        bottom: bottom,
        body: Text(l10n.faxCancelMessage(name), style: NeoText.body.copyWith(color: sheetContext.neo.ink2)),
        actions: [
          NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop(false)),
          NeoButton(
            key: const ValueKey('fax-cancel-confirm'),
            label: l10n.faxStop,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    try {
      if (await ref.read(faxControllerProvider.notifier).cancel(f) && mounted) _notice(l10n.faxCancelled);
    } on ApiException catch (e) {
      if (mounted) _notice(e.message.isNotEmpty ? e.message : l10n.faxActionFailed);
    }
  }

  Future<void> _retry(FaxItem f) async {
    try {
      await ref.read(faxControllerProvider.notifier).retry(f);
      if (mounted) _notice(context.l10n.faxRetried);
    } on ApiException catch (e) {
      if (mounted) _notice(e.message.isNotEmpty ? e.message : context.l10n.faxActionFailed);
    }
  }

  Future<void> _print(FaxItem f) async {
    try {
      await ref.read(faxControllerProvider.notifier).printFax(f);
    } on ApiException catch (e) {
      if (mounted) _notice(e.message.isNotEmpty ? e.message : context.l10n.faxActionFailed);
    }
  }

  Future<void> _printElsewhere(FaxItem f) => showNeoSheet<void>(
    context: context,
    builder: (sheetContext, bottom) => _PrinterSheet(bottom: bottom, fax: f),
  );

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    // Opened before the connection was made: the fax is read with it
    ref.listen(faxRepositoryProvider, (prev, next) {
      if (prev == null && next != null && _loaded == null) unawaited(_load());
    });
    // The server's limits, kept while the fax is open: they say whether Forward is offered
    ref.watch(faxLimitsProvider);
    final fromList = ref.watch(
      faxControllerProvider.select((s) => s.value?.items.where((f) => f.id == widget.faxId).firstOrNull),
    );
    final f = fromList ?? _loaded;
    if (f == null) {
      return _scaffold(
        _error == null
            ? Center(
                child: SizedBox(width: 24, height: 24, child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2)),
              )
            : EmptyState(icon: NeoIcons.problem, title: l10n.faxLoadFailed, text: ''),
      );
    }
    final name = faxPartyName(l10n, f);
    // A fax coming in has the pages that arrived whole, before its document
    // is written, and the paper of the one on its way
    final arriving = f.stage == FaxStage.receiving && f.pace.told;
    final count = f.hasDocument
        ? (f.pages > 0 ? f.pages : (f.incoming ? f.pagesDone : 0))
        : (arriving ? f.pagesDone : 0);
    final coming = arriving && count > 0 && f.pace.page > count;
    final when = intl.DateFormat.yMMMd(l10n.localeName).add_Hm().format(toDisplayTime(f.createdAt));
    final facts = [when, if (f.boxName.isNotEmpty) f.boxName, if (f.pages > 0) faxPagesText(l10n, f.pages)].join(', ');

    // One left edge for everything under the back key: the name's
    final edge = widget.embedded ? NeoSpace.s5 : NeoSpace.s2 + NeoSize.touch + NeoSpace.s2;
    final head = Padding(
      padding: EdgeInsetsDirectional.fromSTEB(widget.embedded ? NeoSpace.s5 : NeoSpace.s2, NeoSpace.s2, NeoSpace.s4, 0),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (!widget.embedded)
            NeoIconButton(
              key: const ValueKey('fax-reader-back'),
              icon: NeoIcons.back,
              label: l10n.faxBack,
              onPressed: _back,
            ),
          if (!widget.embedded) const SizedBox(width: NeoSpace.s2),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Semantics(
                  header: true,
                  child: Padding(
                    padding: const EdgeInsets.only(top: NeoSpace.s2),
                    child: Text(
                      name,
                      style: NeoText.rowTitle.copyWith(color: c.ink),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ),
              ],
            ),
          ),
          Builder(
            builder: (anchor) => NeoIconButton(
              key: const ValueKey('fax-more'),
              icon: NeoIcons.more,
              label: l10n.faxMore(name),
              onPressed: () => unawaited(_more(f, anchor)),
            ),
          ),
        ],
      ),
    );

    final progress = faxProgressText(l10n, f);
    final live = progress.isEmpty
        ? null
        : Padding(
            padding: EdgeInsetsDirectional.fromSTEB(edge, NeoSpace.s2, NeoSpace.s3, 0),
            child: Row(
              // Stop fax and Send again on the line of the words, not of the meter
              crossAxisAlignment: CrossAxisAlignment.baseline,
              textBaseline: TextBaseline.alphabetic,
              children: [
                Expanded(child: FaxProgressLine(fax: f, large: true)),
                if (f.cancellable)
                  NeoButton(
                    key: const ValueKey('fax-stop'),
                    label: l10n.faxStop,
                    onPressed: () => unawaited(_cancel(f)),
                  ),
                if (f.retryable)
                  NeoButton(
                    key: const ValueKey('fax-send-again'),
                    label: l10n.faxSendAgain,
                    kind: NeoButtonKind.fill,
                    onPressed: () => unawaited(_retry(f)),
                  ),
              ],
            ),
          );

    final prints = ref.watch(
      faxControllerProvider.select((s) => s.value?.boxes.any((b) => b.id == f.boxId && b.prints) ?? false),
    );
    final paper = faxPrintText(l10n, f.print);

    // Who and when, under where it stands: what runs comes first.
    final details = Padding(
      padding: EdgeInsetsDirectional.fromSTEB(edge, NeoSpace.s2, NeoSpace.s5, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (f.remoteName.isNotEmpty && f.remoteNumber.isNotEmpty)
            Text(formatNumber(f.remoteNumber), style: NeoText.body.copyWith(color: c.ink2)),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Padding(
                padding: const EdgeInsetsDirectional.only(top: 2, end: NeoSpace.s1),
                child: Icon(f.incoming ? NeoIcons.incoming : NeoIcons.outgoing, size: 18, color: c.ink2),
              ),
              Expanded(
                child: Text(facts, style: NeoText.body.copyWith(color: c.ink2)),
              ),
            ],
          ),
          if (paper.isNotEmpty)
            Text(
              paper,
              key: const ValueKey('fax-print-state'),
              style: NeoText.body.copyWith(color: c.ink2),
            ),
        ],
      ),
    );

    final number = f.remoteNumber;
    final actions = Wrap(
      spacing: NeoSpace.s1,
      runSpacing: NeoSpace.s1,
      children: [
        if (f.incoming && number.isNotEmpty)
          NeoButton(
            key: const ValueKey('fax-answer'),
            label: l10n.faxAnswer,
            icon: FaxIcons.fax,
            onPressed: () => openFaxSender(context, number: number, name: f.remoteName),
          ),
        if (!f.incoming && number.isNotEmpty && !f.live)
          NeoButton(
            key: const ValueKey('fax-new-to'),
            label: l10n.faxNewTo,
            icon: FaxIcons.fax,
            onPressed: () => openFaxSender(context, number: number, name: f.remoteName),
          ),
        if (number.isNotEmpty)
          NeoButton(
            key: const ValueKey('fax-call'),
            label: l10n.faxCall,
            icon: NeoIcons.call,
            onPressed: () => unawaited(ref.read(callStarterProvider).call(number)),
          ),
        if (f.hasDocument)
          NeoButton(
            key: const ValueKey('fax-share'),
            label: l10n.faxShare,
            icon: FaxIcons.share,
            onPressed: () => unawaited(_pdf(f, share: true)),
          ),
        if (prints && f.hasDocument && !f.live && !(f.print?.running ?? false))
          NeoButton(
            key: const ValueKey('fax-print'),
            label: f.print == null ? l10n.faxPrint : l10n.faxPrintAgain,
            icon: FaxIcons.print,
            onPressed: () => unawaited(_print(f)),
          )
        else if (f.print?.elsewhere ?? false)
          NeoButton(
            key: const ValueKey('fax-print-elsewhere'),
            label: l10n.faxPrintElsewhere,
            icon: FaxIcons.print,
            onPressed: () => unawaited(_printElsewhere(f)),
          ),
      ],
    );

    final body = count == 0
        ? Padding(
            padding: const EdgeInsets.all(NeoSpace.s5),
            child: Text(f.live ? '' : l10n.faxNoPictures, style: NeoText.body.copyWith(color: c.ink2)),
          )
        : LayoutBuilder(
            builder: (context, box) {
              final ratio = MediaQuery.devicePixelRatioOf(context);
              final strip = box.maxWidth >= 640;
              final pages = _PageViewer(
                faxId: f.id,
                count: count,
                controller: _pages,
                width: faxPageWidth(strip ? box.maxWidth - 140 : box.maxWidth, ratio),
                onPage: (p) => setState(() => _page = p),
              );
              final label = Padding(
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
                child: Text(
                  count > 1 ? l10n.faxPageOf('${_page + 1}', '$count') : l10n.faxPage('1'),
                  key: const ValueKey('fax-page-label'),
                  textAlign: TextAlign.center,
                  style: NeoText.body.copyWith(color: c.ink2),
                ),
              );
              // The pages take the height of a page at this width, so the
              // page number sits under the page, not at the foot of the room
              final pageHeight = (box.maxWidth - 2 * NeoSpace.s3) * 1.414 + 2 * NeoSpace.s3;
              if (!strip || (count < 2 && !coming)) {
                return Column(
                  mainAxisAlignment: MainAxisAlignment.start,
                  children: [
                    Flexible(
                      child: ConstrainedBox(
                        constraints: BoxConstraints(maxHeight: pageHeight),
                        child: pages,
                      ),
                    ),
                    label,
                  ],
                );
              }
              return Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  SizedBox(
                    width: 120,
                    child: _PageStrip(
                      fax: f,
                      count: count,
                      coming: coming,
                      current: _page,
                      onPick: (p) => _go(p, count),
                    ),
                  ),
                  Expanded(
                    child: Column(
                      children: [
                        Expanded(child: pages),
                        label,
                      ],
                    ),
                  ),
                ],
              );
            },
          );

    return _scaffold(
      Shortcuts(
        shortcuts: const {
          SingleActivator(LogicalKeyboardKey.arrowRight): _PageIntent(1),
          SingleActivator(LogicalKeyboardKey.arrowDown): _PageIntent(1),
          SingleActivator(LogicalKeyboardKey.pageDown): _PageIntent(1),
          SingleActivator(LogicalKeyboardKey.arrowLeft): _PageIntent(-1),
          SingleActivator(LogicalKeyboardKey.arrowUp): _PageIntent(-1),
          SingleActivator(LogicalKeyboardKey.pageUp): _PageIntent(-1),
        },
        child: Actions(
          actions: {
            _PageIntent: CallbackAction<_PageIntent>(
              onInvoke: (i) {
                _go(_page + (Directionality.of(context) == TextDirection.rtl ? -i.by : i.by), count);
                return null;
              },
            ),
          },
          child: Focus(
            focusNode: _focus,
            autofocus: true,
            // The page keeps at least half the height: with large text the
            // words above it scroll instead.
            child: LayoutBuilder(
              builder: (context, box) => Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  ConstrainedBox(
                    constraints: BoxConstraints(maxHeight: box.maxHeight * 0.5),
                    child: SingleChildScrollView(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          head,
                          ?live,
                          details,
                          Padding(
                            // The first key's icon on the edge: a text key pads its icon by s3
                            padding: EdgeInsetsDirectional.fromSTEB(
                              edge - NeoSpace.s3,
                              NeoSpace.s2,
                              NeoSpace.s3,
                              NeoSpace.s2,
                            ),
                            child: actions,
                          ),
                        ],
                      ),
                    ),
                  ),
                  const Hairline(),
                  Expanded(child: body),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _scaffold(Widget child) => widget.embedded
      ? child
      : Scaffold(
          backgroundColor: context.neo.bg,
          body: SafeArea(child: child),
        );

  /// Another printer may take the fax: its box may use more than one, and no
  /// printer has it already. Where its computer is gone, a button of its own
  /// offers it.
  bool _offersPrinters(FaxItem f) {
    final box = ref.read(faxControllerProvider).value?.boxes.where((b) => b.id == f.boxId).firstOrNull;
    final p = f.print;
    return f.hasDocument &&
        !f.live &&
        (box?.prints ?? false) &&
        (box?.picksPrinter ?? false) &&
        !(p?.elsewhere ?? false) &&
        (p == null || !p.running || p.state == 'waiting');
  }

  Future<void> _more(FaxItem f, BuildContext anchor) => showNeoSheet<void>(
    context: context,
    anchor: anchor,
    builder: (sheetContext, bottom) {
      final l10n = sheetContext.l10n;
      void run(VoidCallback action) {
        Navigator.of(sheetContext).pop();
        action();
      }

      return NeoSheet(
        title: faxPartyName(l10n, f),
        bottom: bottom,
        body: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (f.hasDocument)
              LineRow(
                key: const ValueKey('fax-more-download'),
                icon: NeoIcons.download,
                label: l10n.faxDownloadPdf,
                opens: false,
                onPressed: () => run(() => unawaited(_pdf(f, share: false))),
              ),
            // Forwarding by mail is a server setting: off, it is not offered
            if (f.hasDocument && ref.read(faxLimitsProvider).value?.forward != FaxForwardMode.off)
              LineRow(
                key: const ValueKey('fax-more-forward'),
                icon: NeoIcons.email,
                label: l10n.faxForward,
                onPressed: () => run(() => unawaited(_forward(f))),
              ),
            if (_offersPrinters(f))
              LineRow(
                key: const ValueKey('fax-more-printer'),
                icon: FaxIcons.print,
                label: l10n.faxPrintElsewhere,
                onPressed: () => run(() => unawaited(_printElsewhere(f))),
              ),
            if (f.incoming && f.readAt != null && f.status == 'received')
              LineRow(
                key: const ValueKey('fax-more-unread'),
                icon: NeoIcons.notifications,
                label: l10n.faxMarkUnread,
                opens: false,
                onPressed: () => run(() => unawaited(_markUnread(f))),
              ),
            LineRow(
              key: const ValueKey('fax-more-delete'),
              icon: NeoIcons.remove,
              label: l10n.faxDeleteAsk,
              onPressed: () => run(() => unawaited(_delete(f))),
            ),
          ],
        ),
      );
    },
  );
}

class _PageIntent extends Intent {
  const _PageIntent(this.by);

  final int by;
}

/// The pages one at a time, as wide as there is room; pinch to look closer.
class _PageViewer extends StatelessWidget {
  const _PageViewer({
    required this.faxId,
    required this.count,
    required this.controller,
    required this.width,
    required this.onPage,
  });

  final String faxId;
  final int count;
  final PageController controller;
  final int width;
  final ValueChanged<int> onPage;

  @override
  Widget build(BuildContext context) => PageView.builder(
    key: const ValueKey('fax-pages'),
    controller: controller,
    itemCount: count,
    onPageChanged: onPage,
    itemBuilder: (context, i) => InteractiveViewer(
      maxScale: 5,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: NeoSpace.s3),
        // The page starts under the header, not in the middle of the room
        child: Align(
          alignment: Alignment.topCenter,
          child: DecoratedBox(
            position: DecorationPosition.foreground,
            decoration: BoxDecoration(border: Border.all(color: context.neo.line)),
            child: _PageImage(faxId: faxId, page: i + 1, of: count, width: width, fit: BoxFit.contain),
          ),
        ),
      ),
    ),
  );
}

class _PageStrip extends StatelessWidget {
  const _PageStrip({
    required this.fax,
    required this.count,
    required this.coming,
    required this.current,
    required this.onPick,
  });

  final FaxItem fax;
  final int count;

  /// A page of a fax coming in is on its way: its paper ends the strip.
  final bool coming;
  final int current;
  final ValueChanged<int> onPick;

  /// How far the page going over is, under its picture.
  Widget _going() => Padding(
    padding: const EdgeInsets.only(top: NeoSpace.s1),
    child: FaxClock(
      moves: fax.pace.moves,
      builder: (context, now) => FaxMeter(share: fax.pace.pageShare(now), line: fax.pace.page),
    ),
  );

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final pace = fax.pace;
    final sending = fax.stage == FaxStage.sending;
    bool over(int page) => sending && page <= pace.pagesDone;
    return Semantics(
      label: l10n.faxPagesStrip,
      container: true,
      child: ListView.builder(
        key: const ValueKey('fax-page-strip'),
        padding: const EdgeInsets.all(NeoSpace.s3),
        itemCount: count + (coming ? 1 : 0),
        itemBuilder: (context, i) => Padding(
          padding: const EdgeInsets.only(bottom: NeoSpace.s3),
          child: i == count
              ? Semantics(
                  key: const ValueKey('fax-strip-coming'),
                  label: l10n.faxPage('${i + 1}'),
                  child: Column(
                    children: [
                      DecoratedBox(
                        decoration: BoxDecoration(
                          color: Colors.white,
                          border: Border.all(color: c.line),
                        ),
                        child: const AspectRatio(aspectRatio: 1 / 1.414),
                      ),
                      _going(),
                    ],
                  ),
                )
              : NeoPressable(
                  key: ValueKey('fax-strip-$i'),
                  onPressed: () => onPick(i),
                  selected: i == current,
                  semanticLabel: [l10n.faxPageOf('${i + 1}', '$count'), if (over(i + 1)) l10n.faxStageDone].join(', '),
                  builder: (context, state) => Column(
                    children: [
                      DecoratedBox(
                        decoration: BoxDecoration(
                          border: Border.all(color: i == current ? c.ink : c.line, width: i == current ? 2 : 1),
                        ),
                        child: _PageImage(faxId: fax.id, page: i + 1, of: count, width: 320, fit: BoxFit.fitWidth),
                      ),
                      if (over(i + 1))
                        Padding(
                          key: ValueKey('fax-strip-over-$i'),
                          padding: const EdgeInsets.only(top: NeoSpace.s1),
                          child: Icon(NeoIcons.check, size: 16, color: c.ink2),
                        )
                      else if (sending && i + 1 == pace.page)
                        _going(),
                    ],
                  ),
                ),
        ),
      ),
    );
  }
}

class _PageImage extends ConsumerWidget {
  const _PageImage({required this.faxId, required this.page, required this.of, required this.width, required this.fit});

  final String faxId;
  final int page;
  final int of;
  final int width;
  final BoxFit fit;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    final png = ref.watch(faxPageImageProvider((faxId, page, width)));
    return Semantics(
      image: true,
      label: context.l10n.faxPageOf('$page', '$of'),
      child: png.when(
        data: (bytes) => bytes.isEmpty
            ? AspectRatio(
                aspectRatio: 1 / 1.414,
                child: ColoredBox(color: Colors.white),
              )
            : Image.memory(bytes, fit: fit, gaplessPlayback: true, filterQuality: FilterQuality.medium),
        loading: () => AspectRatio(
          aspectRatio: 1 / 1.414,
          child: ColoredBox(color: c.raised),
        ),
        error: (_, _) => AspectRatio(
          aspectRatio: 1 / 1.414,
          child: Center(child: Icon(NeoIcons.problem, color: c.ink2)),
        ),
      ),
    );
  }
}

/// Forward by mail: addresses as many as the server's limits allow, at the
/// listed domains where the server says so; a refusal shows its words.
/// Prints a fax on another printer than its box's (docs/fax.md, Print by hand).
class _PrinterSheet extends ConsumerStatefulWidget {
  const _PrinterSheet({required this.bottom, required this.fax});

  final bool bottom;
  final FaxItem fax;

  @override
  ConsumerState<_PrinterSheet> createState() => _PrinterSheetState();
}

class _PrinterSheetState extends ConsumerState<_PrinterSheet> {
  /// null while they load.
  List<FaxPrinterName>? _printers;
  String? _picked;
  String _problem = '';
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  String _words(Object e) => e is ApiException && e.message.isNotEmpty ? e.message : context.l10n.faxActionFailed;

  Future<void> _load() async {
    try {
      final all = await ref.read(faxControllerProvider.notifier).otherPrinters(widget.fax);
      if (!mounted) return;
      setState(() {
        _printers = all;
        _picked = all.firstOrNull?.id;
      });
    } on Object catch (e) {
      if (mounted) setState(() => _problem = _words(e));
    }
  }

  Future<void> _print() async {
    if (_busy || _picked == null) return;
    setState(() {
      _busy = true;
      _problem = '';
    });
    try {
      await ref.read(faxControllerProvider.notifier).printFax(widget.fax, printer: _picked);
      if (mounted) Navigator.of(context).pop();
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _busy = false;
          _problem = _words(e);
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final was = widget.fax.print;
    final printers = _printers;
    return NeoSheet(
      title: l10n.faxPrintElsewhere,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (was != null && was.mayBeOut)
            Padding(
              padding: const EdgeInsets.only(bottom: NeoSpace.s3),
              child: Text(
                l10n.faxPrintUnsure(was.printer),
                key: const ValueKey('fax-printer-look'),
                style: NeoText.body.copyWith(color: c.ink),
              ),
            ),
          if (printers != null && printers.isEmpty)
            Text(l10n.faxPrintElsewhereNone, style: NeoText.body.copyWith(color: c.ink2)),
          for (final p in printers ?? const <FaxPrinterName>[])
            NeoRow(
              key: ValueKey('fax-printer-${p.id}'),
              title: p.name,
              wrap: true,
              trailing: p.id == _picked ? Icon(NeoIcons.check, color: c.ink) : null,
              onPressed: () => setState(() => _picked = p.id),
            ),
          if (_problem.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s3),
              child: NoticeBox(text: _problem, icon: NeoIcons.problem),
            ),
        ],
      ),
      actions: [
        NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(context).pop()),
        NeoButton(
          key: const ValueKey('fax-printer-print'),
          label: l10n.faxPrint,
          kind: NeoButtonKind.primary,
          onPressed: _busy || _picked == null ? null : () => unawaited(_print()),
        ),
      ],
    );
  }
}

class _ForwardSheet extends ConsumerStatefulWidget {
  const _ForwardSheet({required this.bottom, required this.fax});

  final bool bottom;
  final FaxItem fax;

  @override
  ConsumerState<_ForwardSheet> createState() => _ForwardSheetState();
}

class _ForwardSheetState extends ConsumerState<_ForwardSheet> {
  final _to = TextEditingController();
  String _problem = '';
  bool _busy = false;

  @override
  void dispose() {
    _to.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    final to = _to.text.split(RegExp(r'[\s,;]+')).where((s) => s.isNotEmpty).toList();
    // The keyboard's send key reaches here too: one forward at a time.
    if (to.isEmpty || _busy) return;
    setState(() => _busy = true);
    try {
      await ref.read(faxControllerProvider.notifier).forward(widget.fax, to);
      if (mounted) Navigator.of(context).pop(true);
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _busy = false;
          _problem = e is ApiException && e.message.isNotEmpty ? e.message : context.l10n.faxActionFailed;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final limits = ref.watch(faxLimitsProvider).value;
    return NeoSheet(
      title: l10n.faxForwardTitle,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          NeoTextField(
            key: const ValueKey('fax-forward-to'),
            label: l10n.faxForwardTo,
            hint: l10n.faxForwardPlaceholder,
            controller: _to,
            keyboardType: TextInputType.emailAddress,
            autofocus: true,
            onSubmitted: (_) => unawaited(_send()),
          ),
          if (limits?.forward == FaxForwardMode.domains && limits!.forwardDomains.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s2),
              child: Text(
                l10n.faxForwardDomains(limits.forwardDomains.join(', ')),
                key: const ValueKey('fax-forward-domains'),
                style: NeoText.body.copyWith(color: context.neo.ink2),
              ),
            ),
          if (_problem.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s3),
              child: NoticeBox(text: _problem, icon: NeoIcons.problem),
            ),
        ],
      ),
      actions: [
        NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(context).pop(false)),
        NeoButton(
          key: const ValueKey('fax-forward-send'),
          label: l10n.faxForwardSend,
          kind: NeoButtonKind.primary,
          onPressed: _busy ? null : () => unawaited(_send()),
        ),
      ],
    );
  }
}
