import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../fax/fax_widgets.dart';
import '../team/pictures.dart';
import 'call_devices.dart';
import 'call_quality.dart';
import 'call_sheets.dart';
import 'call_state.dart';
import 'door_camera.dart';

/// The call screens never draw text larger than this factor of the design's
/// sizes: at the system's largest setting the name, the time and the words
/// under the keys are half again as large, and Hang up, Answer and Decline
/// still fit on the smallest phone. Sheets and every other page follow the
/// system setting in full.
const callTextScaleLimit = 1.5;

/// The sizes of a call screen, from the space it has. Every number follows
/// the screen: the round keys grow with the width and shrink when the height
/// is short (two calls, a small phone, landscape), Answer and Decline grow on
/// a large phone, and the name steps down a size on a short screen.
@immutable
class CallLayout {
  const CallLayout._({
    required this.landscape,
    required this.contentWidth,
    required this.side,
    required this.columns,
    required this.keySize,
    required this.columnWidth,
    required this.rowGap,
    required this.answerSize,
    required this.hangUpHeight,
    required this.nameSize,
    required this.top,
    required this.gap,
    required this.bottom,
    this.picture = true,
  });

  /// [keyCount] is the number of round keys, [headerHeight] the height of the
  /// name, number and time as drawn, [otherHeight] the height of the other
  /// call's rows above them and [textScale] the clamped text scale.
  factory CallLayout.compute({
    required double width,
    required double height,
    required int keyCount,
    double textScale = 1,
    double headerHeight = 120,
    double otherHeight = 0,
    double pictureHeight = 0,
    bool desktop = false,
  }) {
    final w = width.isFinite ? math.max(240.0, width) : 390.0;
    final h = height.isFinite ? math.max(200.0, height) : 780.0;
    final landscape = !desktop && w > h && h < 500 && w >= 480;
    final short = h < 640;
    final labelHeight = NeoType.line1 * textScale * 2 + NeoSpace.s2;

    if (desktop) {
      // A computer's column: no thumb to reach, so the name, the keys and
      // Hang up are one group, and the keys fill what the column has across
      // and down. When the column is short or the text large, the group
      // gives way in steps until it fits without scrolling: the picture
      // above the name goes, then the gaps narrow, then more keys go to a
      // row. [headerHeight] includes [pictureHeight].
      final contentWidth = math.min(w, 520.0);
      final side = w < 380 ? NeoSpace.s4 : NeoSpace.s5;
      final inner = contentWidth - side * 2;
      final natural = (keyCount <= 9 && inner < 440) || keyCount % 3 == 0 ? 3 : 4;
      final roomy = ((h - 560) / 10).clamp(NeoSpace.s4, NeoSpace.s6).toDouble();
      final steps = <(bool, bool, int, double)>[
        (true, false, natural, 64),
        (false, false, natural, 64),
        (false, true, natural, 52),
        for (var c = natural + 1; c <= 5; c++) (false, true, c, c == 5 ? 0 : NeoSize.touch),
      ];
      late CallLayout result;
      for (final (picture, tight, columns, enough) in steps) {
        final gap = tight || short ? NeoSpace.s3 : NeoSpace.s5;
        final rowGap = tight || short ? NeoSpace.s2 : NeoSpace.s4;
        final hangUpHeight = tight || short ? 48.0 : NeoSize.callButton;
        final top = tight ? NeoSpace.s2 : roomy;
        final bottom = tight ? NeoSpace.s3 : NeoSpace.s4;
        final rows = math.max(1, (keyCount / columns).ceil());
        final colWidth = inner / columns;
        final header = headerHeight - (picture ? 0 : pictureHeight);
        // Above and under the keys, and above the foot of the frame.
        final gridSpace = h - otherHeight - top - header - gap * 3 - hangUpHeight - bottom;
        final byHeight = (gridSpace - rows * labelHeight - (rows - 1) * rowGap) / rows;
        result = CallLayout._(
          landscape: false,
          contentWidth: contentWidth,
          side: side,
          columns: columns,
          keySize: _clampKey(math.min(colWidth - NeoSpace.s3, byHeight), colWidth, max: 112),
          columnWidth: colWidth,
          rowGap: rowGap,
          answerSize: math.min((inner - NeoSpace.s5) / 2 * 0.75, h * 0.14).clamp(64.0, 112.0).toDouble(),
          hangUpHeight: hangUpHeight,
          nameSize: short ? NeoType.size4 : NeoType.size5,
          top: top,
          gap: gap,
          bottom: bottom,
          picture: picture,
        );
        if (keyCount == 0 || byHeight >= enough) break;
      }
      return result;
    }

    if (landscape) {
      final contentWidth = math.min(w, 860.0);
      final side = h < 340 ? NeoSpace.s4 : NeoSpace.s5;
      final column = (contentWidth - side * 2 - NeoSpace.s5) / 2;
      final columns = keyCount <= 8 ? 4 : 5;
      final rows = (keyCount / columns).ceil().clamp(1, 3);
      final colWidth = column / columns;
      final pad = h < 340 ? NeoSpace.s2 : NeoSpace.s3;
      final rowGap = h < 340 ? NeoSpace.s2 : NeoSpace.s3;
      final byHeight = (h - otherHeight - pad * 2 - rows * labelHeight - (rows - 1) * rowGap) / rows;
      final key = _clampKey(math.min(math.min(colWidth * 0.8, colWidth - 8), byHeight), colWidth, max: 72);
      return CallLayout._(
        landscape: true,
        contentWidth: contentWidth,
        side: side,
        columns: columns,
        keySize: key,
        columnWidth: colWidth,
        rowGap: rowGap,
        answerSize: (h * 0.2).clamp(56.0, 72.0).toDouble(),
        hangUpHeight: h < 340 ? 44 : 48,
        nameSize: NeoType.size4,
        top: pad,
        gap: pad,
        bottom: pad,
      );
    }

    final contentWidth = math.min(w, 480.0);
    final side = w < 360 ? NeoSpace.s4 : (w >= 420 ? NeoSpace.s6 : NeoSpace.s5);
    final inner = contentWidth - side * 2;
    // Four to a row as in the web caller; three when four would leave one
    // or two alone in the last row, on the narrowest phones and with large
    // text, so the words under the keys keep their room.
    final columns = (inner < 300 || textScale >= 1.3 || keyCount % 3 == 0 || keyCount == 5) ? 3 : 4;
    final rows = (keyCount / columns).ceil();
    final colWidth = inner / columns;
    final top = short ? NeoSpace.s2 : ((h - 560) / 8).clamp(NeoSpace.s4, NeoSpace.s7).toDouble();
    final gap = short ? NeoSpace.s3 : NeoSpace.s5;
    final bottom = short ? NeoSpace.s3 : NeoSpace.s4;
    final hangUpHeight = short ? 48.0 : NeoSize.callButton;
    final rowGap = short ? NeoSpace.s3 : NeoSpace.s5;
    final gridSpace = h - otherHeight - top - headerHeight - gap * 2 - hangUpHeight - bottom;
    final byHeight = (gridSpace - rows * labelHeight - (rows - 1) * rowGap) / math.max(1, rows);
    // The largest key grows with the width: 60 on the smallest phone, 80
    // from 430 on.
    final largest = (60 + (w - 320) / 110 * 20).clamp(60.0, 80.0).toDouble();
    final key = _clampKey(math.min(math.min(colWidth * 0.75, colWidth - 16), byHeight), colWidth, max: largest);
    return CallLayout._(
      landscape: false,
      contentWidth: contentWidth,
      side: side,
      columns: columns,
      keySize: key,
      columnWidth: colWidth,
      rowGap: rowGap,
      answerSize: math.min(w * 0.19, h * 0.09).clamp(64.0, 84.0).toDouble(),
      hangUpHeight: hangUpHeight,
      nameSize: short ? NeoType.size4 : NeoType.size5,
      top: top,
      gap: gap,
      bottom: bottom,
    );
  }

  /// At least a touch target, never wider than its column allows.
  static double _clampKey(double size, double colWidth, {required double max}) =>
      size.clamp(math.min(NeoSize.touch, colWidth - 4), max).toDouble();

  /// Phones turned on their side: the call on the left, the keys on the right.
  final bool landscape;

  /// The call's width: the whole screen up to 480 (860 in landscape).
  final double contentWidth;

  /// The space at the start and end.
  final double side;

  /// Round keys to a row.
  final int columns;

  /// The diameter of a round key.
  final double keySize;

  /// The width of a key's column, which its word may fill.
  final double columnWidth;
  final double rowGap;

  /// The diameter of Answer and Decline.
  final double answerSize;
  final double hangUpHeight;
  final double nameSize;

  /// Space above the name, between the parts, and under Hang up.
  final double top;
  final double gap;
  final double bottom;

  /// Whether the picture or the initials show above the name; a short
  /// computer column leaves them out for the keys.
  final bool picture;
}

/// "01:38", "1:02:05".
String formatClock(Duration d) {
  final h = d.inHours;
  final m = d.inMinutes.remainder(60).toString().padLeft(2, '0');
  final s = d.inSeconds.remainder(60).toString().padLeft(2, '0');
  return h > 0 ? '$h:$m:$s' : '$m:$s';
}

/// The one entry point the shell uses for a call: the incoming call or the
/// call itself.
class CallView extends StatelessWidget {
  const CallView({required this.state, required this.actions, super.key});

  final CallViewState state;
  final CallActions actions;

  @override
  Widget build(BuildContext context) => SafeArea(
    child: MediaQuery.withClampedTextScaling(
      maxScaleFactor: callTextScaleLimit,
      child: state.phase == CallPhase.incoming
          ? IncomingCallScreen(state: state, actions: actions)
          : ActiveCallScreen(state: state, actions: actions),
    ),
  );
}

/// The height [text] takes in [style] at [width], with the context's text
/// scale.
double _textHeight(BuildContext context, String text, TextStyle style, double width) {
  if (text.isEmpty) return 0;
  final painter = TextPainter(
    text: TextSpan(text: text, style: style),
    textDirection: Directionality.of(context),
    textScaler: MediaQuery.textScalerOf(context),
  )..layout(maxWidth: math.max(1, width));
  final height = painter.height;
  painter.dispose();
  return height;
}

/// The screen's parts in a column that fills the space: [top] (the other
/// call), [body] (with Spacers, scrolling only when nothing else helps) and
/// [bottom] pinned at the foot.
class _Frame extends StatefulWidget {
  const _Frame({required this.layout, required this.body, required this.bottom, this.top = const [], this.label});

  final CallLayout layout;
  final List<Widget> top;
  final List<Widget> body;
  final Widget bottom;
  final String? label;

  @override
  State<_Frame> createState() => _FrameState();
}

class _FrameState extends State<_Frame> {
  final _scroll = ScrollController();

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  CallLayout get layout => widget.layout;
  List<Widget> get top => widget.top;
  List<Widget> get body => widget.body;
  Widget get bottom => widget.bottom;
  String? get label => widget.label;

  @override
  Widget build(BuildContext context) => Semantics(
    container: true,
    label: label,
    explicitChildNodes: true,
    child: Center(
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: layout.contentWidth),
        child: Padding(
          padding: EdgeInsetsDirectional.fromSTEB(layout.side, 0, layout.side, layout.bottom),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              ...top,
              Expanded(
                // At the largest text on a small phone the keys may not all
                // fit: the scroll bar stays in sight then, so the person
                // sees there is more below (#1036). It shows only when the
                // part scrolls.
                child: LayoutBuilder(
                  builder: (context, box) => Scrollbar(
                    controller: _scroll,
                    thumbVisibility: true,
                    child: SingleChildScrollView(
                      controller: _scroll,
                      child: ConstrainedBox(
                        constraints: BoxConstraints(minHeight: box.maxHeight.isFinite ? box.maxHeight : 0),
                        child: IntrinsicHeight(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: body),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
              SizedBox(height: layout.gap),
              bottom,
            ],
          ),
        ),
      ),
    ),
  );
}

/// The name, large, and under it one quiet line.
class _Who extends StatelessWidget {
  const _Who({required this.name, required this.meta, required this.nameSize, this.dim = false, this.number = ''});

  final String name;
  final String meta;
  final double nameSize;
  final bool dim;

  /// The other side's number: a colleague's profile picture shows above the
  /// name; nothing shows without one.
  final String number;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (number.isNotEmpty)
          // A phone shows only a profile picture; a computer the initials too.
          PersonAvatar(
            name: name,
            number: number,
            size: AvatarSize.call,
            pictureOnly: !isDesktopPlatform,
            gapBelow: NeoSpace.s3,
          ),
        Semantics(
          header: true,
          child: Text(
            name,
            textAlign: TextAlign.center,
            style: NeoText.callName.copyWith(color: dim ? c.ink2 : c.ink, fontSize: nameSize, height: 1.2),
          ),
        ),
        if (meta.isNotEmpty) ...[
          const SizedBox(height: NeoSpace.s1),
          Text(
            meta,
            textAlign: TextAlign.center,
            style: NeoText.body.copyWith(color: c.ink2),
          ),
        ],
      ],
    );
  }
}

/// The height of a door's camera picture on a screen [height] high.
double _doorPictureHeight(double height) => (height * 0.28).clamp(96, 300);

/// "+49 30 23125 417, Greta Hansen": the number when it is not the name,
/// and the contact person.
String _partyMeta(CallParty party) =>
    [if (party.number.isNotEmpty && party.number != party.name) party.number, ?party.detail].join(', ');

TextStyle _nameStyle(double size) => NeoText.callName.copyWith(fontSize: size, height: 1.2);

/// The incoming call: the caller's name and number, the line it came in on,
/// Send to voicemail and Reply as two quiet words, and Decline and Answer
/// large at the foot, where the thumb is.
class IncomingCallScreen extends StatelessWidget {
  const IncomingCallScreen({required this.state, required this.actions, super.key});

  final CallViewState state;
  final CallActions actions;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final party = state.party;
    return LayoutBuilder(
      builder: (context, box) {
        final layout = CallLayout.compute(
          width: box.maxWidth,
          height: box.maxHeight,
          keyCount: 0,
          textScale: MediaQuery.textScalerOf(context).scale(1),
          desktop: isDesktopPlatform,
        );
        final who = Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (state.door case final door? when door.camera)
              DoorCamera(door: door, picture: actions.doorPicture, height: _doorPictureHeight(box.maxHeight)),
            _Who(
              name: party.name,
              meta: _partyMeta(party),
              nameSize: layout.nameSize,
              number: state.door?.camera ?? false ? '' : party.number,
            ),
            if (state.line != null) ...[
              const SizedBox(height: NeoSpace.s1),
              Text(
                l10n.callIncomingOn(state.line!),
                textAlign: TextAlign.center,
                style: NeoText.body.copyWith(color: c.ink2),
              ),
            ],
          ],
        );
        final words = Wrap(
          alignment: WrapAlignment.center,
          spacing: NeoSpace.s2,
          children: [
            NeoTextButton(label: l10n.callSendVoicemail, onPressed: actions.sendToVoicemail),
            Builder(
              builder: (anchor) => NeoTextButton(
                label: l10n.callReply,
                onPressed: () =>
                    showReplySheet(context, id: state.id, name: party.name, actions: actions, anchor: anchor),
              ),
            ),
          ],
        );
        final decide = Row(
          children: [
            Expanded(
              child: Center(
                child: RoundCallAction(
                  label: l10n.decline,
                  tone: CallTone.red,
                  size: layout.answerSize,
                  keyHint: isDesktopPlatform ? 'Esc' : null,
                  onPressed: actions.decline,
                ),
              ),
            ),
            Expanded(
              child: Center(
                child: RoundCallAction(
                  label: l10n.answer,
                  tone: CallTone.lime,
                  size: layout.answerSize,
                  keyHint: isDesktopPlatform ? 'Enter' : null,
                  onPressed: actions.answer,
                ),
              ),
            ),
          ],
        );

        if (layout.landscape) {
          return Semantics(
            container: true,
            label: l10n.callIncomingFrom(party.name),
            explicitChildNodes: true,
            child: Center(
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: layout.contentWidth),
                child: Padding(
                  padding: EdgeInsetsDirectional.fromSTEB(layout.side, layout.top, layout.side, layout.bottom),
                  child: Row(
                    children: [
                      Expanded(
                        child: Center(child: SingleChildScrollView(child: who)),
                      ),
                      const SizedBox(width: NeoSpace.s5),
                      Expanded(
                        child: Column(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            Flexible(child: SingleChildScrollView(child: words)),
                            SizedBox(height: layout.gap),
                            decide,
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          );
        }

        if (isDesktopPlatform) {
          // A computer has no thumb to reach: one group in the middle, the
          // answer under the name, as concept C draws it.
          return _Frame(
            layout: layout,
            label: l10n.callIncomingFrom(party.name),
            bottom: const SizedBox.shrink(),
            body: [
              const Spacer(),
              who,
              SizedBox(height: layout.gap),
              decide,
              SizedBox(height: layout.gap),
              words,
              const Spacer(flex: 2),
            ],
          );
        }

        return _Frame(
          layout: layout,
          label: l10n.callIncomingFrom(party.name),
          bottom: decide,
          body: [
            SizedBox(height: layout.top),
            const Spacer(),
            who,
            SizedBox(height: layout.gap),
            words,
            const Spacer(flex: 2),
          ],
        );
      },
    );
  }
}

/// One round key of the call: what it shows and what it does.
class _Key {
  const _Key({
    required this.icon,
    required this.label,
    required this.enabled,
    required this.onPressed,
    this.on,
    this.labelWidget,
    this.whyOff,
    this.semanticLabel,
    this.key,
  });

  /// Finds the key again, for a sheet that its press closes too.
  final GlobalKey? key;
  final IconData icon;
  final String label;
  final String? semanticLabel;
  final bool? on;

  /// False draws it dimmed in its place: it works again in a moment.
  final bool enabled;

  /// While it is dimmed: why, and when it works again, on hover and to a
  /// screen reader.
  final String? whyOff;

  /// Gets the key's own context, for a sheet that opens beside it.
  final void Function(BuildContext anchor) onPressed;
  final Widget? labelWidget;
}

/// Asks the call screen for its list of microphones and speakers: the strip
/// on the screen edge, which has no room for one, opens the call with it.
final callDevicesAskedProvider = NotifierProvider<CallDevicesAsked, bool>(CallDevicesAsked.new);

class CallDevicesAsked extends Notifier<bool> {
  @override
  bool build() => false;

  void ask() => state = true;
  void done() => state = false;
}

/// The call: ringing out, in a call, on hold, two calls, a second call
/// ringing, weak connection, reconnecting and call moved, all from [state].
class ActiveCallScreen extends ConsumerStatefulWidget {
  const ActiveCallScreen({required this.state, required this.actions, super.key});

  final CallViewState state;
  final CallActions actions;

  @override
  ConsumerState<ActiveCallScreen> createState() => _ActiveCallScreenState();
}

class _ActiveCallScreenState extends ConsumerState<ActiveCallScreen> {
  // What the list of microphones and speakers leaves free
  final _page = GlobalKey();
  final _keyGrid = GlobalKey();
  final _hangUp = GlobalKey();
  final _audioKey = GlobalKey();
  final _hangUpFocus = FocusNode();
  bool _devicesOpen = false;

  KeptFree? _keptFree() {
    Rect? place(GlobalKey key) {
      final box = key.currentContext?.findRenderObject();
      return box is RenderBox && box.hasSize ? box.localToGlobal(Offset.zero) & box.size : null;
    }

    final page = place(_page);
    final keys = place(_keyGrid);
    final hangUp = place(_hangUp);
    if (page == null || keys == null || hangUp == null) return null;
    return (page: page, keys: keys.expandToInclude(hangUp), hangUp: hangUp);
  }

  Future<void> _toggleDevices() async {
    final anchor = _audioKey.currentContext;
    if (_devicesOpen) {
      await Navigator.of(context).maybePop();
      return;
    }
    if (anchor == null) return;
    _devicesOpen = true;
    await showCallDevices(
      context,
      live: _live,
      actions: widget.actions,
      anchor: anchor,
      free: _keptFree,
      hangUp: _hangUpFocus,
    );
    _devicesOpen = false;
  }

  /// The call as it is now, for sheets that stay open while it changes
  /// (Audio follows a headset that is plugged in or a route the car takes).
  late final ValueNotifier<CallViewState> _live = ValueNotifier(widget.state);

  @override
  void didUpdateWidget(ActiveCallScreen old) {
    super.didUpdateWidget(old);
    // After this frame: the sheet is in another route, and marking it dirty
    // while this screen builds fails in a debug build.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _live.value = widget.state;
    });
  }

  /// Once the page has its size: the column may still be opening.
  void _openAsked() => WidgetsBinding.instance.addPostFrameCallback((_) {
    if (!mounted || !ref.read(callDevicesAskedProvider)) return;
    ref.read(callDevicesAskedProvider.notifier).done();
    if (!_devicesOpen) unawaited(_toggleDevices());
  });

  @override
  void dispose() {
    _live.dispose();
    _hangUpFocus.dispose();
    super.dispose();
  }

  List<_Key> _keys(BuildContext context) {
    final l10n = context.l10n;
    final state = widget.state;
    final actions = widget.actions;
    final phase = state.phase;
    final reconnecting = phase == CallPhase.reconnecting;
    final talking = phase == CallPhase.active;
    final answered = talking || phase == CallPhase.held;
    final two = state.onHoldCall != null;
    final route = audioKeyFor(l10n, state);
    final otherDevices = state.devices.any((d) => !d.current);
    // Why a key is dimmed now. [needsTalking] keys wait while the call is
    // on hold too.
    String? why({bool needsTalking = false}) => switch (phase) {
      CallPhase.outgoing => l10n.callKeyOffUntilAnswered,
      CallPhase.reconnecting => l10n.callKeyOffReconnecting,
      CallPhase.held when needsTalking => l10n.callKeyOffOnHold,
      _ => null,
    };
    final whyTalking = why(needsTalking: true);
    // A fax call has no controls: nobody holds, transfers or records a fax
    // machine. Hang up stays (docs/fax.md, "Fax calls are not recorded").
    if (state.fax != null) return const [];
    // Nor has a call that is not out yet
    if (state.waitsForConnection) return const [];
    return [
      _Key(
        icon: state.muted ? NeoIcons.micOff : NeoIcons.mic,
        label: l10n.mute,
        on: state.muted,
        // Without a microphone there is nothing to mute.
        enabled: talking && !state.microphoneMissing,
        whyOff: state.microphoneMissing ? l10n.callMicMissing : whyTalking,
        onPressed: (_) => actions.setMuted(!state.muted),
      ),
      _Key(
        icon: NeoIcons.hold,
        label: l10n.hold,
        on: phase == CallPhase.held,
        enabled: answered,
        whyOff: why(),
        onPressed: (_) => actions.setHeld(phase != CallPhase.held),
      ),
      _Key(
        icon: NeoIcons.dialPad,
        label: l10n.keypad,
        enabled: talking,
        whyOff: whyTalking,
        onPressed: (anchor) => showKeypadSheet(context, id: state.id, actions: actions, anchor: anchor),
      ),
      if (isDesktopPlatform)
        _Key(
          key: _audioKey,
          icon: NeoIcons.audio,
          label: l10n.audio,
          enabled: true,
          onPressed: (_) => unawaited(_toggleDevices()),
        )
      else
        _Key(
          icon: route.icon,
          label: route.label,
          on: route.on,
          enabled: !reconnecting && (state.audioRouteItems.isNotEmpty || state.audioRoutes.isNotEmpty),
          whyOff: reconnecting ? l10n.callKeyOffReconnecting : l10n.callKeyOffUntilAnswered,
          onPressed: (anchor) {
            final toggle = speakerToggleTarget(state);
            if (toggle != null) {
              actions.setAudioRoute(toggle);
            } else {
              showAudioSheet(context, live: _live, actions: actions, anchor: anchor);
            }
          },
        ),
      // After Ask first the same key hands the held call over: one Transfer,
      // in its place, rather than a second one on the other call's row. As
      // in the web caller, also while the colleague's phone still rings. It
      // says "Hand over", since one tap now ends the transfer (#1034).
      _Key(
        icon: NeoIcons.transfer,
        label: state.consulting ? l10n.callHandOver : l10n.callTransfer,
        semanticLabel: state.consulting && state.onHoldCall != null
            ? l10n.callHandOverTo(state.onHoldCall!.name, state.party.name)
            : null,
        enabled: state.consulting ? !reconnecting : answered && state.transferAllowed && !two,
        whyOff: two && !state.consulting ? l10n.callKeyOffTwoCalls : (why() ?? l10n.callKeyOffUntilAnswered),
        onPressed: (anchor) => state.consulting
            ? actions.completeTransfer()
            : showTransferSheet(
                context,
                id: state.id,
                name: state.party.name,
                actions: actions,
                callBack: state.mayBeCallBack,
                anchor: anchor,
              ),
      ),
      _Key(
        icon: NeoIcons.addPerson,
        label: l10n.callAddPerson,
        enabled: answered && !two,
        whyOff: two ? l10n.callKeyOffTwoCalls : why(),
        onPressed: (anchor) =>
            showAddPersonSheet(context, id: state.id, actions: actions, callBack: state.mayBeCallBack, anchor: anchor),
      ),
      if (state.recordAllowed)
        _Key(
          icon: NeoIcons.record,
          label: l10n.record,
          on: state.recording,
          labelWidget: state.recording ? RecordingLabel(time: formatClock(state.recordingFor)) : null,
          enabled: talking,
          whyOff: whyTalking,
          onPressed: (_) => actions.setRecording(!state.recording),
        ),
      // Its cell stays for the whole call while the server allows moving:
      // a device that comes or goes during the call dims it rather than
      // moving every key under the thumb (#1035).
      if (state.moveAllowed)
        _Key(
          icon: NeoIcons.move,
          label: l10n.callMove,
          enabled: answered && otherDevices,
          whyOff: why() ?? l10n.callMoveNone,
          onPressed: (anchor) => showMoveSheet(context, state: state, actions: actions, anchor: anchor),
        ),
      // On a computer it stands with the microphones, under Audio
      if (!isDesktopPlatform)
        _Key(
          icon: NeoIcons.noise,
          label: l10n.callNoise,
          on: state.noiseSuppression,
          enabled: !reconnecting,
          whyOff: l10n.callKeyOffReconnecting,
          onPressed: (_) => actions.setNoiseSuppression(!state.noiseSuppression),
        ),
      if (state.videoAllowed)
        _Key(
          icon: NeoIcons.video,
          label: l10n.callVideo,
          on: state.video,
          enabled: talking,
          whyOff: whyTalking,
          onPressed: (_) => actions.setVideo(!state.video),
        ),
      // The person hears a fax machine: the call goes into their fax box.
      if (state.takeFaxAllowed)
        _Key(
          icon: FaxIcons.fax,
          label: l10n.callTakeFax,
          enabled: talking,
          whyOff: whyTalking,
          onPressed: (_) => actions.takeAsFax(),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final state = widget.state;
    final actions = widget.actions;
    final party = state.party;
    final reconnecting = state.phase == CallPhase.reconnecting;
    final held = state.phase == CallPhase.held;
    final moved = state.phase == CallPhase.moved;
    final outgoing = state.phase == CallPhase.outgoing;
    final weak = state.quality == CallQuality.weak && !reconnecting && !held && !outgoing && !moved;
    final keys = moved ? const <_Key>[] : _keys(context);
    // A call of three or more is named by everyone in it.
    final name = state.others.length >= 2 ? joinNames(l10n, state.others) : party.name;
    final fax = state.fax;
    final meta = fax != null ? faxCallLine(l10n, fax) : (state.others.length >= 2 ? '' : _partyMeta(party));

    final String timeText;
    if (fax != null && fax.page > 0) {
      timeText = fax.pageCount > 0
          ? l10n.faxPageOf('${fax.page}', '${fax.pageCount}')
          : l10n.callFaxPage('${fax.page}');
    } else if (reconnecting) {
      timeText = l10n.callReconnecting('${state.reconnectingFor.inSeconds}');
    } else if (held) {
      timeText = l10n.callOnHold(formatClock(state.heldFor));
    } else if (state.waitsForConnection) {
      timeText = l10n.callEmergencyWaiting('${state.emergencyWait!.left.inSeconds}');
    } else if (outgoing) {
      timeText = state.ringingOut ? l10n.callStateRingingOut : l10n.callStateDialing;
    } else {
      timeText = formatClock(state.elapsed);
    }
    final emergencyWait = state.emergencyWait;
    final gone = ref.watch(goneDeviceProvider);
    final notes = [
      if (emergencyWait != null) ...[
        if (!state.waitsForConnection)
          ('${emergencyWait.number}: ${l10n.callEmergencyWaiting('${emergencyWait.left.inSeconds}')}', c.amber),
        (l10n.callEmergencyUsePhone, c.amber),
      ],
      if (state.signInAfterCall && !moved) (l10n.signInSessionAfterCall, c.amber),
      if (state.microphoneMissing && !moved) (l10n.callMicMissing, c.amber),
      if (gone != null && !moved)
        (l10n.callDeviceGone(gone.name), c.ink2)
      else if (state.microphoneChangedTo != null && !state.microphoneMissing && !moved)
        (
          state.microphoneChangedTo!.isEmpty
              ? l10n.callMicChangedUnnamed
              : l10n.callMicChanged(state.microphoneChangedTo!),
          c.ink2,
        ),
      if (state.remoteHeld && !reconnecting && !held && !outgoing) (l10n.callStateRemoteHeld, c.ink2),
      if (weak) (weakQualityText(l10n, state), c.amber),
      if (state.notice != null && state.notice!.isNotEmpty) (state.notice!, c.ink2),
    ];

    if (ref.watch(callDevicesAskedProvider)) _openAsked();
    return LayoutBuilder(
      key: _page,
      builder: (context, box) {
        final scale = MediaQuery.textScalerOf(context).scale(1);
        final desktop = isDesktopPlatform;
        final probe = CallLayout.compute(
          width: box.maxWidth,
          height: box.maxHeight,
          keyCount: keys.length,
          desktop: desktop,
        );
        final textWidth = probe.landscape
            ? (probe.contentWidth - probe.side * 2 - NeoSpace.s5) / 2
            : probe.contentWidth - probe.side * 2;
        double lines(String t, TextStyle s) => _textHeight(context, t, s, textWidth);
        final door = moved || state.others.length >= 2 ? null : state.door;
        final camera = door?.camera ?? false;
        // A door is opened from an answered call that is not on hold.
        final mayOpen = door != null && door.canOpen && !held;
        final doorHeight = _doorPictureHeight(box.maxHeight);
        // A computer shows the picture or the initials above the name.
        final pictureHeight = camera
            ? doorHeight + NeoSpace.s3
            : desktop && state.others.length < 2 && party.number.isNotEmpty
            ? NeoSize.avatarCall + NeoSpace.s3
            : 0.0;
        final headerHeight =
            lines(name, _nameStyle(probe.nameSize)) +
            (meta.isEmpty ? 0 : NeoSpace.s1 + lines(meta, NeoText.body)) +
            NeoSpace.s3 +
            lines(timeText, NeoText.timer) +
            notes.fold<double>(0, (sum, n) => sum + NeoSpace.s1 + lines(n.$1, NeoText.body)) +
            (held && !moved ? NeoSpace.s4 + 48 : 0) +
            (mayOpen ? NeoSpace.s4 + 56 : 0) +
            (state.microphoneMissing && !moved ? NeoSpace.s3 + 48 : 0) +
            (moved ? 120 : 0) +
            (fax != null ? 40 + NeoSpace.s3 : 0) +
            pictureHeight;
        final wide = probe.landscape;
        final others = [
          if (state.waiting != null) _OtherCall.waiting(state: state, actions: actions, wide: wide),
          if (state.onHoldCall != null) _OtherCall.held(state: state, actions: actions, wide: wide),
        ];
        final otherHeight = wide
            ? others.length * (NeoSpace.s3 * 2 + math.max(NeoSize.touch, (NeoType.line3 + NeoType.line2) * scale))
            : others.fold<double>(0, (sum, o) => sum + o.heightIn(context, textWidth));
        final layout = CallLayout.compute(
          width: box.maxWidth,
          height: box.maxHeight,
          keyCount: keys.length,
          textScale: scale,
          headerHeight: headerHeight,
          otherHeight: otherHeight,
          pictureHeight: pictureHeight,
          desktop: desktop,
        );

        final timeLine = Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Flexible(
              child: Text(
                timeText,
                textAlign: TextAlign.center,
                style: NeoText.timer.copyWith(color: outgoing || reconnecting ? c.ink2 : c.ink),
              ),
            ),
            if (weak) ...[const SizedBox(width: NeoSpace.s3), QualityBars(weak: true, semanticLabel: l10n.callWeak)],
          ],
        );
        final header = Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (fax != null) ...[
              Icon(FaxIcons.fax, key: const ValueKey('call-fax-mark'), size: 40, color: c.ink2),
              const SizedBox(height: NeoSpace.s3),
            ],
            if (camera) DoorCamera(door: door!, picture: actions.doorPicture, height: doorHeight),
            _Who(
              name: name,
              meta: meta,
              nameSize: layout.nameSize,
              dim: held,
              number: camera || state.others.length >= 2 || !layout.picture ? '' : party.number,
            ),
            const SizedBox(height: NeoSpace.s3),
            Semantics(liveRegion: reconnecting, child: timeLine),
            for (final (text, color) in notes) ...[
              const SizedBox(height: NeoSpace.s1),
              Semantics(
                // A screen reader says it as soon as the call is without
                // its microphone.
                liveRegion: text == l10n.callMicMissing || text == l10n.callEmergencyUsePhone,
                child: Text(
                  text,
                  textAlign: TextAlign.center,
                  style: NeoText.body.copyWith(color: color),
                ),
              ),
            ],
            if (state.microphoneMissing && !moved) ...[
              // The one action that turns it on (P84).
              const SizedBox(height: NeoSpace.s3),
              NeoButton(
                key: const ValueKey('call-mic-turn-on'),
                label: l10n.callMicTurnOn,
                icon: NeoIcons.mic,
                kind: NeoButtonKind.primary,
                height: 48,
                onPressed: actions.openMicrophoneSettings,
              ),
            ],
            if (mayOpen) ...[
              const SizedBox(height: NeoSpace.s4),
              Semantics(
                liveRegion: door.state == CallDoorState.opened,
                child: CallPillButton(
                  key: const ValueKey('call-open-door'),
                  label: door.state == CallDoorState.opened ? l10n.callDoorOpened : l10n.callDoorOpen,
                  icon: NeoIcons.door,
                  tone: CallTone.lime,
                  height: 56,
                  minWidth: 220,
                  onPressed: door.state == CallDoorState.shut && !reconnecting ? actions.openDoor : null,
                ),
              ),
            ],
            if (held && !moved) ...[
              const SizedBox(height: NeoSpace.s4),
              CallPillButton(
                label: l10n.callResume,
                icon: NeoIcons.resume,
                tone: CallTone.lime,
                height: 48,
                minWidth: 200,
                onPressed: () => actions.setHeld(false),
              ),
            ],
          ],
        );
        final grid = moved
            ? _Moved(state: state, actions: actions)
            : state.asksBesideEmergency
            // In the place of the keys: who calls and Hang up stay in sight
            ? _BesideEmergency(actions: actions)
            : _Keys(
                key: _keyGrid,
                keys: keys,
                columns: layout.columns,
                size: layout.keySize,
                // The full column: intrinsic heights are measured at it.
                labelWidth: layout.columnWidth,
                rowGap: layout.rowGap,
              );
        // Hang up stays where it is in every state, also while the call
        // reconnects.
        final hangUp = HangUpButton(
          key: _hangUp,
          focusNode: _hangUpFocus,
          label: l10n.callHangUp,
          height: layout.hangUpHeight,
          onPressed: actions.hangUp,
        );

        if (layout.landscape) {
          return Semantics(
            container: true,
            label: l10n.callWith(party.name),
            explicitChildNodes: true,
            child: Center(
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: layout.contentWidth),
                child: Padding(
                  padding: EdgeInsetsDirectional.fromSTEB(layout.side, layout.top, layout.side, layout.bottom),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      // The other call across the top, on one line, so both
                      // columns keep their height.
                      ...others,
                      Expanded(
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: [
                                  Expanded(
                                    child: Center(child: SingleChildScrollView(child: header)),
                                  ),
                                  SizedBox(height: layout.gap),
                                  hangUp,
                                ],
                              ),
                            ),
                            const SizedBox(width: NeoSpace.s5),
                            Expanded(
                              child: Center(child: SingleChildScrollView(child: grid)),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          );
        }

        if (desktop) {
          // A computer: the keys right under the name and the time, Hang up
          // under them, the group a little above the middle.
          return _Frame(
            layout: layout,
            label: l10n.callWith(party.name),
            top: others,
            bottom: const SizedBox.shrink(),
            body: [
              SizedBox(height: layout.top),
              const Spacer(),
              header,
              SizedBox(height: layout.gap),
              grid,
              SizedBox(height: layout.gap),
              hangUp,
              const Spacer(flex: 2),
            ],
          );
        }

        return _Frame(
          layout: layout,
          label: l10n.callWith(party.name),
          top: others,
          bottom: hangUp,
          body: [
            SizedBox(height: layout.top),
            // On a tall phone the name sits a third of the way into the
            // free space and the keys stay low, within reach of the thumb.
            const Spacer(),
            header,
            const Spacer(flex: 3),
            SizedBox(height: layout.gap),
            grid,
          ],
        );
      },
    );
  }
}

/// "Incoming fax, Clara Fernhill" or "Outgoing fax, Office": the box, or
/// the word Fax where the box's name is not known.
String faxCallLine(AppLocalizations l10n, CallFax fax) {
  if (fax.boxName.isEmpty) return l10n.tabsFax;
  return fax.incoming ? l10n.callFaxIn(fax.boxName) : l10n.callFaxOut(fax.boxName);
}

/// "Lukas Meyer and Lea Brandt", "Lukas Meyer, Lea Brandt and Jonas Weber".
String joinNames(AppLocalizations l10n, List<String> names) {
  if (names.length < 2) return names.join();
  return l10n.callAnd(names.sublist(0, names.length - 1).join(', '), names.last);
}

/// What the Audio key shows: "Audio" while the sound is at the ear, and the
/// route on, with its name, when it is anywhere else.
({IconData icon, String label, bool on}) audioKeyFor(AppLocalizations l10n, CallViewState state) {
  final active = state.audioRouteItems.where((r) => r.active).firstOrNull;
  if (active == null) return (icon: NeoIcons.audio, label: l10n.audio, on: false);
  return switch (active.kind) {
    CallAudioRouteKind.earpiece => (icon: NeoIcons.audio, label: l10n.audio, on: false),
    CallAudioRouteKind.speaker => (icon: NeoIcons.speaker, label: l10n.settingsRouteSpeaker, on: true),
    CallAudioRouteKind.bluetooth => (
      icon: NeoIcons.bluetooth,
      label: active.name.isNotEmpty ? active.name : l10n.settingsRouteBluetooth,
      on: true,
    ),
    CallAudioRouteKind.wired => (icon: NeoIcons.headset, label: l10n.callRouteWired, on: true),
    CallAudioRouteKind.car => (
      icon: NeoIcons.car,
      label: active.name.isNotEmpty ? active.name : l10n.callRouteCar,
      on: true,
    ),
  };
}

/// With only the earpiece and the speaker, the Audio key switches between
/// the two in one tap: the id of the route it switches to. Null when there
/// is more to choose from, and the key opens the Audio sheet.
String? speakerToggleTarget(CallViewState state) {
  final items = state.audioRouteItems;
  if (items.length != 2) return null;
  final kinds = {for (final r in items) r.kind};
  if (!kinds.containsAll(const {CallAudioRouteKind.earpiece, CallAudioRouteKind.speaker})) return null;
  // To the speaker unless it is on, also when the phone names no route yet.
  final speakerOn = items.any((r) => r.kind == CallAudioRouteKind.speaker && r.active);
  final want = speakerOn ? CallAudioRouteKind.earpiece : CallAudioRouteKind.speaker;
  return items.firstWhere((r) => r.kind == want).id;
}

/// The round keys, [columns] to a row. Every cell keeps its place, so a key
/// that is dimmed for a moment does not move the others.
class _Keys extends StatelessWidget {
  const _Keys({
    super.key,
    required this.keys,
    required this.columns,
    required this.size,
    required this.labelWidth,
    required this.rowGap,
  });

  final List<_Key> keys;
  final int columns;
  final double size;
  final double labelWidth;
  final double rowGap;

  @override
  Widget build(BuildContext context) {
    final rows = (keys.length / columns).ceil();
    return Semantics(
      container: true,
      label: context.l10n.callControls,
      explicitChildNodes: true,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (var row = 0; row < rows; row++) ...[
            if (row > 0) SizedBox(height: rowGap),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                for (var i = row * columns; i < (row + 1) * columns; i++)
                  Expanded(
                    child: i >= keys.length
                        ? const SizedBox.shrink()
                        : Builder(
                            builder: (anchor) {
                              final k = keys[i];
                              return Center(
                                child: CallControl(
                                  key: k.key,
                                  icon: k.icon,
                                  label: k.label,
                                  semanticLabel: k.semanticLabel,
                                  size: size,
                                  labelWidth: labelWidth,
                                  on: k.on,
                                  labelWidget: k.labelWidget,
                                  onPressed: k.enabled ? () => k.onPressed(anchor) : null,
                                  whyOff: k.enabled ? null : k.whyOff,
                                ),
                              );
                            },
                          ),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

/// The other call above this one, as a plain row with a hairline under it:
/// a call ringing during this one (Decline, Hold and answer) or the call on
/// hold (Swap, Join; after Ask first the round Transfer key hands it over).
/// The question before another call gets the microphone and the sound beside an
/// emergency call. Only its button says yes; Enter and Esc stay.
class _BesideEmergency extends StatelessWidget {
  const _BesideEmergency({required this.actions});

  final CallActions actions;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    void stay() => actions.answerBesideEmergency(take: false);
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.enter): stay,
        const SingleActivator(LogicalKeyboardKey.numpadEnter): stay,
        const SingleActivator(LogicalKeyboardKey.escape): stay,
      },
      child: Focus(
        autofocus: true,
        child: Semantics(
          key: const ValueKey('emergency-other'),
          container: true,
          liveRegion: true,
          explicitChildNodes: true,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                l10n.callEmergencyOtherText,
                textAlign: TextAlign.center,
                style: NeoText.body.copyWith(color: c.ink),
              ),
              const SizedBox(height: NeoSpace.s4),
              NeoButton(
                key: const ValueKey('emergency-other-stay'),
                label: l10n.callEmergencyOtherStay,
                kind: NeoButtonKind.primary,
                height: 48,
                onPressed: stay,
              ),
              const SizedBox(height: NeoSpace.s2),
              NeoButton(
                key: const ValueKey('emergency-other-take'),
                label: l10n.callEmergencyOtherTake,
                kind: NeoButtonKind.fill,
                height: 48,
                onPressed: () => actions.answerBesideEmergency(take: true),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _OtherCall extends StatelessWidget {
  const _OtherCall._({
    required this.name,
    required this.detail,
    required this.label,
    required this.pills,
    required this.wide,
  });

  factory _OtherCall.waiting({required CallViewState state, required CallActions actions, bool wide = false}) =>
      _OtherCall._(
        wide: wide,
        name: state.waiting!.name,
        detail: (l10n) => [
          if (state.waitingLine != null) l10n.callIncomingOn(state.waitingLine!),
          if (state.waiting!.number.isNotEmpty && state.waiting!.number != state.waiting!.name) state.waiting!.number,
        ].join(', '),
        label: (l10n) => l10n.callSecondCall,
        pills: (l10n) => [
          CallPillButton(label: l10n.decline, icon: NeoIcons.end, tone: CallTone.red, onPressed: actions.decline),
          CallPillButton(
            label: state.emergency ? l10n.answer : l10n.callHoldAnswer,
            icon: NeoIcons.call,
            tone: CallTone.lime,
            onPressed: actions.holdAndAnswer,
          ),
        ],
      );

  factory _OtherCall.held({required CallViewState state, required CallActions actions, bool wide = false}) =>
      _OtherCall._(
        wide: wide,
        name: state.onHoldCall!.name,
        detail: (l10n) => !state.otherTalks
            ? l10n.callOnHold(formatClock(state.onHoldFor))
            : [if (state.otherMuted) l10n.callSystemMuted, formatClock(state.onHoldFor)].join(', '),
        label: (l10n) => l10n.callWith(state.onHoldCall!.name),
        pills: (l10n) => [
          if (state.otherMuted) _PlainPill(label: l10n.carUnmute, icon: NeoIcons.mic, onPressed: actions.unmuteOther),
          if (state.emergency)
            _PlainPill(
              label: state.otherTalks ? l10n.hold : l10n.callResume,
              icon: state.otherTalks ? NeoIcons.hold : NeoIcons.resume,
              onPressed: actions.swap,
            )
          else
            _PlainPill(label: l10n.callSwap, icon: NeoIcons.swap, onPressed: actions.swap),
          // Three do not fit the smallest phone, and Unmute comes first
          if (state.joinAllowed && !state.otherMuted)
            _PlainPill(label: l10n.callJoin, icon: NeoIcons.join, onPressed: actions.join),
        ],
      );

  /// The height of the row as drawn: two lines of text and its pills, which
  /// wrap to a second line when they do not fit.
  double heightIn(BuildContext context, double width) {
    final l10n = context.l10n;
    final scaler = MediaQuery.textScalerOf(context);
    final scale = scaler.scale(1);
    final pillHeight = math.max(NeoSize.touch, NeoType.line2 * scale);
    var lines = 1;
    var x = 0.0;
    for (final pill in pills(l10n)) {
      final text = switch (pill) {
        CallPillButton(:final label) => label,
        _PlainPill(:final label) => label,
        _ => '',
      };
      final painter = TextPainter(
        text: TextSpan(
          text: text,
          style: NeoText.bodyStrong.copyWith(fontWeight: FontWeight.w600),
        ),
        textDirection: Directionality.of(context),
        textScaler: scaler,
        maxLines: 1,
      )..layout();
      final w = painter.width + 20 + NeoSpace.s2 + NeoSpace.s4 * 2;
      painter.dispose();
      if (x > 0 && x + NeoSpace.s2 + w > width) {
        lines++;
        x = w;
      } else {
        x += (x > 0 ? NeoSpace.s2 : 0) + w;
      }
    }
    return NeoSpace.s3 * 3 + (NeoType.line3 + NeoType.line2) * scale + lines * pillHeight + (lines - 1) * NeoSpace.s2;
  }

  final String name;
  final String Function(AppLocalizations) detail;
  final String Function(AppLocalizations) label;
  final List<Widget> Function(AppLocalizations) pills;

  /// Across a phone on its side: the name and the pills on one line.
  final bool wide;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final sub = detail(l10n);
    final info = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          name,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: NeoText.rowTitle.copyWith(color: c.ink),
        ),
        if (sub.isNotEmpty)
          Text(
            sub,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: NeoText.body.copyWith(color: c.ink2),
          ),
      ],
    );
    return Semantics(
      container: true,
      label: label(l10n),
      explicitChildNodes: true,
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
        decoration: BoxDecoration(
          border: Border(bottom: BorderSide(color: c.line)),
        ),
        child: wide
            ? Row(
                children: [
                  Expanded(child: info),
                  const SizedBox(width: NeoSpace.s3),
                  Wrap(spacing: NeoSpace.s2, runSpacing: NeoSpace.s2, children: pills(l10n)),
                ],
              )
            : Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  info,
                  const SizedBox(height: NeoSpace.s3),
                  Wrap(spacing: NeoSpace.s2, runSpacing: NeoSpace.s2, children: pills(l10n)),
                ],
              ),
      ),
    );
  }
}

/// A pill for the other call's actions: the same filled face as the round
/// keys, no frame.
class _PlainPill extends StatelessWidget {
  const _PlainPill({required this.label, required this.icon, required this.onPressed});

  final String label;
  final IconData icon;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      pressScale: NeoMotion.pressScale,
      builder: (context, s) => Container(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s4),
        decoration: BoxDecoration(
          color: Color.alphaBlend(c.ink.withValues(alpha: s.pressed ? 0.16 : 0.08), c.bg),
          borderRadius: BorderRadius.circular(NeoRadius.round),
        ),
        foregroundDecoration: s.focused
            ? BoxDecoration(
                borderRadius: BorderRadius.circular(NeoRadius.round),
                border: Border.all(color: c.focus, width: 2),
              )
            : null,
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 20, color: c.ink),
            const SizedBox(width: NeoSpace.s2),
            Flexible(
              child: Text(label, style: NeoText.bodyStrong.copyWith(color: c.ink)),
            ),
          ],
        ),
      ),
    );
  }
}

/// "Now on Desktop app" and "Move back to this phone", in place of the keys.
class _Moved extends StatelessWidget {
  const _Moved({required this.state, required this.actions});

  final CallViewState state;
  final CallActions actions;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(NeoIcons.move, color: c.ink2),
            const SizedBox(width: NeoSpace.s2),
            Flexible(
              child: Text(l10n.callNowOn(state.movedTo ?? ''), style: NeoText.rowTitle.copyWith(color: c.ink)),
            ),
          ],
        ),
        const SizedBox(height: NeoSpace.s4),
        CallPillButton(
          label: isDesktopPlatform ? l10n.desktopMoveBack : l10n.callMoveBack,
          icon: NeoIcons.call,
          tone: CallTone.lime,
          height: 48,
          onPressed: actions.moveBack,
        ),
      ],
    );
  }
}

/// The call quality's level and reason in words when the call service
/// measured them, and [AppLocalizations.callWeakNote] for samples.
String weakQualityText(AppLocalizations l10n, CallViewState state) {
  final reason = state.qualityReason;
  if (reason == null) return l10n.callWeakNote;
  final levelText = state.qualityLevel == QualityLevel.fair ? l10n.callQualityFair : l10n.callQualityPoor;
  final reasonText = switch (reason) {
    QualityReason.packetLoss => l10n.callQualityReasonPacketLoss,
    QualityReason.latency => l10n.callQualityReasonLatency,
    QualityReason.jitter => l10n.callQualityReasonJitter,
    QualityReason.noAudio => l10n.callQualityReasonNoAudio,
  };
  return l10n.callQualityLine(levelText, reasonText);
}

/// "Allow the microphone": shown when a call is placed or taken while the
/// microphone is blocked.
class NoMicrophoneScreen extends StatelessWidget {
  const NoMicrophoneScreen({required this.actions, super.key});

  final CallActions actions;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s5, vertical: NeoSpace.s6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const StateMark(icon: NeoIcons.micOff),
            const SizedBox(height: NeoSpace.s5),
            Semantics(
              header: true,
              child: Text(
                l10n.callMicTitle,
                textAlign: TextAlign.center,
                style: NeoText.pageTitle.copyWith(color: context.neo.ink),
              ),
            ),
            const SizedBox(height: NeoSpace.s3),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 300),
              child: Text(
                isDesktopPlatform ? l10n.desktopMicText : l10n.callMicText,
                textAlign: TextAlign.center,
                style: NeoText.body.copyWith(color: context.neo.ink2),
              ),
            ),
            const SizedBox(height: NeoSpace.s5),
            NeoButton(label: l10n.callMicOpen, kind: NeoButtonKind.primary, onPressed: actions.openMicrophoneSettings),
          ],
        ),
      ),
    );
  }
}
