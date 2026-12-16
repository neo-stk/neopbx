import 'dart:async';
import 'dart:isolate';
import 'dart:ui' show AppExitResponse, IsolateNameServer;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/platform/desktop_window.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../dialpad/number_format.dart';

const _portName = 'org.neopbx.app/fax-popup';
// The fax window keeps its engine between printouts: its isolate listens
// here, and one starting up looks for its parent under the second name.
const _viewPort = '$_portName/view';
const _viewStarting = '$_viewPort/starting';
// The main isolate answers the system's quit requests that reach the fax
// window's engine (macOS asks the engine started last) with its own.
const _exitPort = '$_portName/exit';
ReceivePort? _exits;

void _answerExits() {
  if (_exits != null) return;
  final exits = _exits = ReceivePort();
  IsolateNameServer.removePortNameMapping(_exitPort);
  IsolateNameServer.registerPortWithName(exits.sendPort, _exitPort);
  exits.listen((reply) async {
    final answer = await WidgetsBinding.instance.handleRequestAppExit();
    (reply as SendPort).send(answer.index);
  });
}

Future<AppExitResponse> _askMain() async {
  final main = IsolateNameServer.lookupPortByName(_exitPort);
  if (main == null) return AppExitResponse.exit;
  final reply = ReceivePort();
  main.send(reply.sendPort);
  try {
    return AppExitResponse.values[await reply.first as int];
  } finally {
    reply.close();
  }
}

typedef PopupMessage = Map<String, Object?>;

bool runFaxPopup() {
  final parent = IsolateNameServer.lookupPortByName(_portName) ?? IsolateNameServer.lookupPortByName(_viewStarting);
  if (parent == null) return false;
  WidgetsFlutterBinding.ensureInitialized();
  AppLifecycleListener(onExitRequested: _askMain);
  final incoming = ReceivePort();
  IsolateNameServer.registerPortWithName(incoming.sendPort, _viewPort);
  IsolateNameServer.removePortNameMapping(_viewStarting);
  var main = parent;
  final state = ValueNotifier<PopupMessage?>(null);
  runApp(
    ValueListenableBuilder<PopupMessage?>(
      valueListenable: state,
      builder: (context, data, _) =>
          data == null ? const SizedBox.shrink() : FaxPopupApp(key: ValueKey(main), data: data, send: main.send),
    ),
  );
  main.send(incoming.sendPort);
  incoming.listen((message) {
    if (message is SendPort) {
      main = message;
      main.send(incoming.sendPort);
      return;
    }
    if (message == null) {
      state.value = null;
      PaintingBinding.instance.imageCache.clear();
      return;
    }
    final data = (message as Map).cast<String, Object?>();
    state.value = data.containsKey('image') ? data : {...data, 'image': state.value?['image']};
  });
  return true;
}

class FaxPopupWindow {
  FaxPopupWindow(this.window);

  final DesktopWindow window;
  late final _incoming = ReceivePort();
  StreamSubscription<void>? _close;
  SendPort? _out;
  PopupMessage? _latest;
  Timer? _timeout;
  bool _registered = false;

  Future<void> open(void Function(PopupMessage) action) async {
    _answerExits();
    _registered = IsolateNameServer.registerPortWithName(_incoming.sendPort, _portName);
    if (!_registered) throw StateError('Fax popup is already open');
    _incoming.listen((message) {
      if (message is SendPort) {
        _timeout?.cancel();
        _out = message;
        if (_latest != null) message.send(_latest);
      } else {
        action((message as Map).cast<String, Object?>());
      }
    });
    _close = window.faxCloseRequests.listen((_) => action({'action': 'close'}));
    _timeout = Timer(const Duration(seconds: 8), () => action({'action': 'failed'}));
    final view = IsolateNameServer.lookupPortByName(_viewPort);
    if (view == null) {
      IsolateNameServer.registerPortWithName(_incoming.sendPort, _viewStarting);
    } else {
      view.send(_incoming.sendPort);
    }
    await window.showFaxPopup();
  }

  void update(PopupMessage data) {
    final samePage = identical(_latest?['image'], data['image']);
    _latest = data;
    _out?.send(samePage ? (PopupMessage.of(data)..remove('image')) : data);
  }

  void close() {
    _timeout?.cancel();
    unawaited(_close?.cancel());
    _incoming.close();
    if (!_registered) return;
    _registered = false;
    _latest = null;
    _out?.send(null);
    IsolateNameServer.removePortNameMapping(_portName);
    unawaited(window.closeFaxPopup());
  }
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
  bool _getting = false;
  int? _shown;
  Timer? _delay;

  @override
  void initState() {
    super.initState();
    _delay = Timer(const Duration(milliseconds: 300), () {
      if (widget.data['image'] == null) setState(() => _getting = true);
    });
  }

  @override
  void dispose() {
    _delay?.cancel();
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
      return Center(
        child: Text(_getting ? l10n.desktopFaxPopupGetting : '', style: NeoText.body.copyWith(color: context.neo.ink2)),
      );
    }
    return SingleChildScrollView(
      key: ValueKey(page),
      child: Image.memory(
        image,
        key: const ValueKey('fax-popup-preview'),
        width: double.infinity,
        fit: BoxFit.fitWidth,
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
        body: data['refused'] == true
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
                      Expanded(
                        child: Padding(
                          padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s4, NeoSpace.s5, 0),
                          child: Center(
                            child: DecoratedBox(
                              position: DecorationPosition.foreground,
                              decoration: BoxDecoration(
                                border: data['image'] == null ? null : Border.all(color: colors.line, width: 0),
                              ),
                              child: _preview(context),
                            ),
                          ),
                        ),
                      ),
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
                              if (pages > 1)
                                Row(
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
                              if (boxes.length > 1)
                                Row(
                                  crossAxisAlignment: CrossAxisAlignment.baseline,
                                  textBaseline: TextBaseline.alphabetic,
                                  children: [
                                    Text(l10n.faxFrom, style: NeoText.body.copyWith(color: colors.ink2)),
                                    const SizedBox(width: NeoSpace.s4),
                                    Expanded(
                                      child: FocusTraversalOrder(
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
                                                child: Text.rich(
                                                  TextSpan(
                                                    text: box[1] as String,
                                                    children: [
                                                      if (box[2] != '')
                                                        TextSpan(
                                                          text: '  ${box[2]}',
                                                          style: TextStyle(color: colors.ink2),
                                                        ),
                                                    ],
                                                  ),
                                                  overflow: TextOverflow.ellipsis,
                                                ),
                                              ),
                                          ],
                                          onChanged: busy
                                              ? null
                                              : (value) {
                                                  setState(() => _box = value);
                                                  _act('select');
                                                },
                                        ),
                                      ),
                                    ),
                                  ],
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
