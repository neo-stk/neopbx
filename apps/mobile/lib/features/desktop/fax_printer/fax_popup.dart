import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/platform/desktop_window.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../dialpad/number_format.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_progress.dart';
import '../../fax/fax_widgets.dart';

typedef PopupMessage = Map<String, Object?>;

/// The window the popup session shows a printout in: the fax window's own
/// process (fax_process.dart). [open] shows it and hands it what the person
/// does; [update] what it shows; [close] hides it.
abstract class FaxPopupWindow {
  FaxPopupWindow(this.window);

  final DesktopWindow window;

  Future<void> open(void Function(PopupMessage) action);

  void update(PopupMessage data);

  void close();

  /// Lets go of the window without hiding it: a printout's session takes it
  /// over (#2391).
  void handOver() => close();
}

class FaxPopupApp extends StatelessWidget {
  const FaxPopupApp({super.key, required this.data, required this.send});

  final PopupMessage data;
  final void Function(PopupMessage) send;

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'NeoPBX Fax',
    debugShowCheckedModeBanner: false,
    theme: neoTheme(neoLight),
    darkTheme: neoTheme(neoDark),
    themeMode: ThemeMode.values[data['theme']! as int],
    locale: AppLocalizations.supportedLocales.firstWhere((locale) => localeTag(locale) == data['locale']),
    supportedLocales: AppLocalizations.supportedLocales,
    localizationsDelegates: AppLocalizations.localizationsDelegates,
    home: _FaxPopup(data: data, send: send),
  );
}

class _FaxPopup extends StatefulWidget {
  const _FaxPopup({required this.data, required this.send});

  final PopupMessage data;
  final void Function(PopupMessage) send;

  @override
  State<_FaxPopup> createState() => _FaxPopupState();
}

class _FaxPopupState extends State<_FaxPopup> {
  final _to = TextEditingController();
  String _name = '';
  String? _box;
  int? _shown;

  /// The fax once it was sent from here (fax_sent_view.dart), read once per
  /// message: its page moves on from the moment it came.
  FaxItem? _sent;

  @override
  void initState() {
    super.initState();
    _readSent();
  }

  @override
  void didUpdateWidget(_FaxPopup old) {
    super.didUpdateWidget(old);
    if (!identical(old.data, widget.data)) _readSent();
  }

  void _readSent() => _sent = switch (widget.data['sent']) {
    final Map<Object?, Object?> fax => FaxItem.fromJson(fax.cast<String, Object?>()),
    _ => null,
  };

  @override
  void dispose() {
    _to.dispose();
    super.dispose();
  }

  void _act(String action, {int? page}) =>
      widget.send({'action': action, 'number': _to.text.trim(), 'name': _name, 'box': _box, 'page': page});

  Widget _preview(BuildContext context) {
    final data = widget.data;
    final image = data['image'] as Uint8List?;
    final page = data['page']! as int;
    final l10n = context.l10n;
    if (image == null) {
      // From the first frame: the spooler holds the printout a second or two after Print (#2286)
      return Center(
        child: Text(
          l10n.desktopFaxPopupReceiving,
          key: const ValueKey('fax-popup-receiving'),
          style: NeoText.body.copyWith(color: context.neo.ink2),
        ),
      );
    }
    return SingleChildScrollView(
      key: ValueKey(page),
      child: Image.memory(
        image,
        key: const ValueKey('fax-popup-preview'),
        width: double.infinity,
        fit: BoxFit.fitWidth,
        // The quick first page and the fax page that replaces it swap in place, without a fade
        gaplessPlayback: true,
        semanticLabel: l10n.faxPage('$page'),
        frameBuilder: (context, child, frame, _) {
          if (frame != null && _shown != page) {
            _shown = page;
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (mounted) _act('displayed', page: page);
            });
          }
          return child;
        },
        errorBuilder: (_, _, _) => Center(child: Text(l10n.desktopFaxUnreadable)),
      ),
    );
  }

  /// The first page as a picture, with the edge of its paper.
  Widget _paper(BuildContext context) => Expanded(
    child: Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s4, NeoSpace.s5, 0),
      child: Center(
        child: DecoratedBox(
          position: DecorationPosition.foreground,
          decoration: BoxDecoration(
            border: widget.data['image'] == null ? null : Border.all(color: context.neo.line, width: 0),
          ),
          child: _preview(context),
        ),
      ),
    ),
  );

  /// After Send: who it goes to, where it stands and what can be done.
  Widget _progress(BuildContext context, FaxItem fax) {
    final l10n = context.l10n;
    final colors = context.neo;
    final busy = widget.data['busy'] == true;
    final error = widget.data['error'] as String?;
    final name = faxPartyName(l10n, fax);
    return Column(
      key: const ValueKey('fax-popup-sent'),
      children: [
        _paper(context),
        Padding(
          padding: const EdgeInsets.all(NeoSpace.s5),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: NeoText.rowTitle.copyWith(color: colors.ink),
              ),
              const SizedBox(height: NeoSpace.s2),
              if (fax.stage == FaxStage.done)
                Semantics(
                  liveRegion: true,
                  child: Text(l10n.faxNotifySent(name), style: NeoText.body.copyWith(color: colors.ink)),
                )
              else
                FaxProgressLine(fax: fax, large: true),
              if (error != null)
                Padding(
                  padding: const EdgeInsets.only(top: NeoSpace.s2),
                  child: Text(error, style: NeoText.body.copyWith(color: colors.red)),
                ),
              const SizedBox(height: NeoSpace.s4),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Flexible(
                    child: NeoButton(
                      key: const ValueKey('fax-popup-close'),
                      label: MaterialLocalizations.of(context).closeButtonLabel,
                      onPressed: () => _act('close'),
                    ),
                  ),
                  if (fax.cancellable)
                    Flexible(
                      child: NeoButton(
                        key: const ValueKey('fax-popup-stop'),
                        label: l10n.faxStop,
                        onPressed: busy ? null : () => _act('stop'),
                      ),
                    )
                  else if (fax.retryable)
                    Flexible(
                      child: NeoButton(
                        key: const ValueKey('fax-popup-again'),
                        label: l10n.faxSendAgain,
                        kind: NeoButtonKind.primary,
                        onPressed: busy ? null : () => _act('again'),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _boxLabel(List<Object?> box, NeoColors colors) => Text.rich(
    TextSpan(
      text: box[1] as String,
      style: NeoText.body.copyWith(color: colors.ink),
      children: [
        if (box[2] != '')
          TextSpan(
            text: '  ${box[2]}',
            style: TextStyle(color: colors.ink2),
          ),
      ],
    ),
    maxLines: 1,
    overflow: TextOverflow.ellipsis,
  );

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final colors = context.neo;
    final data = widget.data;
    final page = data['page']! as int;
    final pages = data['pages']! as int;
    final boxes = data['boxes']! as List;
    final matches = data['matches']! as List;
    final sending = data['sending'] == true;
    final busy = sending || data['busy'] == true;
    final ready = !busy && data['ready'] == true;
    final canSend = ready && _to.text.trim().isNotEmpty && boxes.isNotEmpty;
    final error = data['error'] as String?;
    final retry = data['retry'] == true;
    final name = data['name'] as String? ?? '';
    return CallbackShortcuts(
      bindings: {const SingleActivator(LogicalKeyboardKey.escape): () => _act('close')},
      child: Scaffold(
        key: const ValueKey('fax-popup'),
        backgroundColor: colors.bg,
        body: _sent != null
            ? _progress(context, _sent!)
            : data['refused'] == true
            ? Center(
                child: Padding(
                  padding: const EdgeInsets.all(NeoSpace.s5),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(error!, style: NeoText.body.copyWith(color: colors.ink)),
                      NeoButton(
                        label: MaterialLocalizations.of(context).closeButtonLabel,
                        onPressed: () => _act('close'),
                      ),
                    ],
                  ),
                ),
              )
            : FocusTraversalGroup(
                policy: OrderedTraversalPolicy(),
                child: LayoutBuilder(
                  builder: (context, bounds) => Column(
                    children: [
                      _paper(context),
                      ConstrainedBox(
                        constraints: BoxConstraints(maxHeight: bounds.maxHeight * .82),
                        child: SingleChildScrollView(
                          padding: const EdgeInsetsDirectional.fromSTEB(
                            NeoSpace.s5,
                            NeoSpace.s2,
                            NeoSpace.s5,
                            NeoSpace.s2,
                          ),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: [
                              if (name.isNotEmpty)
                                Text(
                                  name,
                                  key: const ValueKey('fax-popup-name'),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  textAlign: TextAlign.center,
                                  style: NeoText.body.copyWith(color: colors.ink2),
                                ),
                              // Kept in place before the pages are there, so the rows under it never move (#2286)
                              Visibility(
                                visible: pages > 1,
                                maintainSize: true,
                                maintainAnimation: true,
                                maintainState: true,
                                child: Row(
                                  key: const ValueKey('fax-popup-pages'),
                                  mainAxisAlignment: MainAxisAlignment.center,
                                  children: [
                                    NeoIconButton(
                                      icon: Icons.chevron_left,
                                      label: MaterialLocalizations.of(context).previousPageTooltip,
                                      onPressed: page > 1 && !busy ? () => _act('page', page: page - 1) : null,
                                    ),
                                    Text(
                                      l10n.faxPageOf('$page', '$pages'),
                                      style: NeoText.body.copyWith(color: colors.ink2),
                                    ),
                                    NeoIconButton(
                                      icon: NeoIcons.next,
                                      label: MaterialLocalizations.of(context).nextPageTooltip,
                                      onPressed: page < pages && !busy ? () => _act('page', page: page + 1) : null,
                                    ),
                                  ],
                                ),
                              ),
                              if (data['another'] == true)
                                Row(
                                  children: [
                                    Expanded(
                                      child: Text(
                                        l10n.desktopFaxPopupAnother,
                                        style: NeoText.body.copyWith(color: colors.ink),
                                      ),
                                    ),
                                    NeoButton(
                                      label: l10n.desktopFaxPopupAdd,
                                      onPressed: ready ? () => _act('join') : null,
                                    ),
                                  ],
                                ),
                              FocusTraversalOrder(
                                order: const NumericFocusOrder(1),
                                child: NeoTextField(
                                  key: const ValueKey('fax-popup-to'),
                                  label: l10n.faxTo,
                                  hint: l10n.faxToPlaceholder,
                                  controller: _to,
                                  autofocus: true,
                                  enabled: !busy,
                                  errorText: data['recipientError'] == true ? error : null,
                                  onChanged: (_) {
                                    setState(() => _name = '');
                                    _act('search');
                                  },
                                  onSubmitted: (_) {
                                    if (!busy) _act('send');
                                  },
                                ),
                              ),
                              for (final match in matches.cast<List<Object?>>())
                                NeoRow(
                                  title: (match[0] as String).isEmpty
                                      ? formatNumber(match[1] as String)
                                      : match[0] as String,
                                  subtitle: match[0] == '' ? null : formatNumber(match[1] as String),
                                  onPressed: () {
                                    setState(() {
                                      _name = match[0] as String;
                                      _to.text = match[1] as String;
                                    });
                                    _act('select');
                                  },
                                ),
                              // There from the first frame, filled in place when the lines come (#2286)
                              SizedBox(
                                key: const ValueKey('fax-popup-from'),
                                height: 48,
                                child: Row(
                                  children: [
                                    Text(l10n.faxFrom, style: NeoText.body.copyWith(color: colors.ink2)),
                                    const SizedBox(width: NeoSpace.s4),
                                    Expanded(
                                      child: boxes.length > 1
                                          ? FocusTraversalOrder(
                                              order: const NumericFocusOrder(2),
                                              child: DropdownButton<String>(
                                                value: _box ?? (boxes.first as List).first as String,
                                                isExpanded: true,
                                                elevation: 0,
                                                underline: const SizedBox.shrink(),
                                                style: NeoText.body.copyWith(color: colors.ink),
                                                items: [
                                                  for (final box in boxes.cast<List<Object?>>())
                                                    DropdownMenuItem(
                                                      value: box[0] as String,
                                                      child: _boxLabel(box, colors),
                                                    ),
                                                ],
                                                onChanged: busy
                                                    ? null
                                                    : (value) {
                                                        setState(() => _box = value);
                                                        _act('select');
                                                      },
                                              ),
                                            )
                                          : boxes.length == 1
                                          ? _boxLabel(boxes.first as List<Object?>, colors)
                                          : const SizedBox.shrink(),
                                    ),
                                  ],
                                ),
                              ),
                              if (error != null && data['recipientError'] != true)
                                Row(
                                  children: [
                                    Expanded(
                                      child: Text(error, style: NeoText.body.copyWith(color: colors.red)),
                                    ),
                                    if (retry)
                                      NeoButton(label: l10n.commonRetry, onPressed: busy ? null : () => _act('retry')),
                                  ],
                                ),
                              const SizedBox(height: NeoSpace.s4),
                              FocusTraversalOrder(
                                order: const NumericFocusOrder(3),
                                child: NeoButton(
                                  key: const ValueKey('fax-popup-send'),
                                  label: sending ? l10n.chatSending : l10n.faxSend,
                                  kind: NeoButtonKind.primary,
                                  expand: true,
                                  onPressed: canSend ? () => _act('send') : null,
                                ),
                              ),
                              const SizedBox(height: NeoSpace.s1),
                              Row(
                                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                                children: [
                                  Flexible(
                                    child: NeoButton(
                                      label: l10n.desktopFaxPopupMore,
                                      onPressed: ready ? () => _act('more') : null,
                                    ),
                                  ),
                                  Flexible(
                                    child: NeoButton(
                                      label: l10n.faxPrintoutsDiscard,
                                      onPressed: pages > 0 && !busy ? () => _act('discard') : null,
                                    ),
                                  ),
                                ],
                              ),
                            ],
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
      ),
    );
  }
}
