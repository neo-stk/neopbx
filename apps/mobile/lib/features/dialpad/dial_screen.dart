import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../fax/fax_widgets.dart';
import '../settings/no_microphone_view.dart';
import '../settings/settings_providers.dart';
import '../status/status_view.dart';
import 'dial_contacts.dart';
import 'dial_controller.dart';
import 'number_format.dart';
import 'smart_paste.dart';

/// The start screen: the status, the typed number, up to three matches, smart
/// paste or the redial row, the keys and the lime Call button.
class DialScreen extends ConsumerStatefulWidget {
  const DialScreen({super.key});

  @override
  ConsumerState<DialScreen> createState() => _DialScreenState();
}

class _DialScreenState extends ConsumerState<DialScreen> with WidgetsBindingObserver {
  bool _wasVisible = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _wasVisible = _isDialVisible();
      if (_wasVisible) _checkClipboard();
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final visible = _isDialVisible();
    if (visible && !_wasVisible) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _isDialVisible()) _checkClipboard();
      });
    }
    _wasVisible = visible;
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed && mounted && _isDialVisible()) {
      _checkClipboard();
    }
  }

  bool _isDialVisible() {
    if (!mounted) return false;
    final routeCurrent = ModalRoute.of(context)?.isCurrent ?? true;
    final tickerActive = TickerMode.valuesOf(context).enabled;
    final inCall = ref.read(currentCallProvider).value != null;
    return routeCurrent && tickerActive && !inCall;
  }

  void _checkClipboard() {
    if (!ref.read(dialProvider).isEmpty) return;
    final loaded = ref.read(callSettingsProvider);
    if (loaded.hasValue && !loaded.requireValue.smartPaste) return;
    unawaited(ref.read(smartPasteProvider.notifier).checkClipboard(isStillVisible: () => mounted && _isDialVisible()));
  }

  @override
  Widget build(BuildContext context) {
    final mic = ref.watch(permissionsProvider.select((p) => p.value?.microphone));
    if (mic == PermissionState.denied) {
      return NoMicrophonePermissionView(
        onOpenSettings: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
      );
    }
    final textScale = MediaQuery.textScalerOf(context).scale(1);
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final height = constraints.maxHeight;
        final landscape = width >= 500 && width > height && height < 500;
        if (!landscape) {
          final sidePad = width < 360 ? NeoSpace.s4 : NeoSpace.s5;
          final bottomPad = height < 480 ? NeoSpace.s2 : NeoSpace.s4;
          final maxMatches = _portraitMaxMatches(height, textScale);
          return _DialKeyboard(
            child: Padding(
              padding: EdgeInsetsDirectional.fromSTEB(sidePad, 0, sidePad, bottomPad),
              child: Column(
                children: [
                  const _DialTop(),
                  const _Display(),
                  const SizedBox(height: NeoSpace.s1),
                  _Assist(maxMatches: maxMatches),
                  SizedBox(height: height < 480 ? NeoSpace.s2 : NeoSpace.s3),
                  Expanded(
                    child: LayoutBuilder(
                      builder: (context, padBox) {
                        final metrics = DialPadLayout.compute(
                          maxWidth: padBox.maxWidth,
                          maxHeight: padBox.maxHeight,
                          includeCallButton: true,
                        );
                        // Scaled down when the sizes round a pixel past the
                        // room (a short window); unchanged where it fits.
                        return FittedBox(
                          fit: BoxFit.scaleDown,
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              _Keys(
                                keySize: metrics.keySize,
                                columnGap: metrics.columnGap,
                                rowGap: metrics.rowGap,
                                smallKeys: !metrics.inlineSmallKeys,
                              ),
                              SizedBox(height: metrics.callGap),
                              if (metrics.inlineSmallKeys)
                                _InlineCallRow(
                                  width: math.max(metrics.gridWidth, math.min(padBox.maxWidth, 256.0)),
                                  callHeight: metrics.callButtonHeight,
                                )
                              else
                                _Call(width: metrics.gridWidth, height: metrics.callButtonHeight),
                            ],
                          ),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
          );
        }
        // A phone on its side: the number, matches and Call button on the start
        // side, the key grid filling the end side with no scrolling.
        final compactLandscape = height < 310;
        final landscapeMatches = height < 245 ? 0 : (height < 340 ? 1 : 2);
        return _DialKeyboard(
          child: Padding(
            padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, 0, NeoSpace.s4, NeoSpace.s2),
            child: Row(
              children: [
                Expanded(
                  child: Column(
                    children: [
                      const _DialTop(),
                      const _Display(),
                      const SizedBox(height: NeoSpace.s1),
                      _Assist(maxMatches: landscapeMatches),
                      const Spacer(),
                      if (compactLandscape)
                        _InlineCallRow(
                          width: math.min(DialPad.gridWidth(NeoSize.key), width / 2 - NeoSpace.s5),
                          callHeight: height < 240 ? 44 : 48,
                        )
                      else
                        _Call(width: math.min(DialPad.gridWidth(NeoSize.key), width / 2 - NeoSpace.s5), height: 48),
                    ],
                  ),
                ),
                const SizedBox(width: NeoSpace.s4),
                Expanded(
                  child: LayoutBuilder(
                    builder: (context, padBox) {
                      final metrics = DialPadLayout.compute(
                        maxWidth: padBox.maxWidth,
                        maxHeight: padBox.maxHeight,
                        includeCallButton: false,
                        allowSmallKeysRow: !compactLandscape,
                      );
                      return Center(
                        child: _Keys(
                          keySize: metrics.keySize,
                          columnGap: metrics.columnGap,
                          rowGap: metrics.rowGap,
                          smallKeys: !metrics.inlineSmallKeys,
                        ),
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  static int _portraitMaxMatches(double height, double textScale) {
    if (height < 380) return 0;
    if (height < 520) return 1;
    if (height < 620) return textScale >= 1.75 ? 1 : 2;
    return 3;
  }
}

/// Digits, Backspace and Enter from a hardware keyboard (tablets, the
/// emulator), and letters for a name.
class _DialKeyboard extends ConsumerWidget {
  const _DialKeyboard({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) => Focus(
    autofocus: true,
    onKeyEvent: (node, event) {
      if (event is! KeyDownEvent && event is! KeyRepeatEvent) return KeyEventResult.ignored;
      final keyboard = HardwareKeyboard.instance;
      final primaryModifier = keyboard.isControlPressed || keyboard.isMetaPressed;
      if ((primaryModifier && event.logicalKey == LogicalKeyboardKey.keyV) ||
          (keyboard.isShiftPressed && event.logicalKey == LogicalKeyboardKey.insert)) {
        unawaited(pasteFromClipboard(ref));
        return KeyEventResult.handled;
      }
      if (primaryModifier || keyboard.isAltPressed) return KeyEventResult.ignored;
      final dial = ref.read(dialProvider.notifier);
      if (event.logicalKey == LogicalKeyboardKey.backspace) {
        dial.erase();
        return KeyEventResult.handled;
      }
      if (event.logicalKey == LogicalKeyboardKey.enter || event.logicalKey == LogicalKeyboardKey.numpadEnter) {
        unawaited(placeCall(ref));
        return KeyEventResult.handled;
      }
      final c = event.character;
      if (c == null || c.isEmpty) return KeyEventResult.ignored;
      if (RegExp(r'^[\d*#+]$').hasMatch(c)) {
        dial.key(c);
        return KeyEventResult.handled;
      }
      if (RegExp(r'^\p{L}$|^ $', unicode: true).hasMatch(c)) {
        dial.type(c);
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    },
    child: child,
  );
}

/// Reads plain text from the clipboard after an explicit Paste action and
/// places a cleaned phone number into the dial pad, or flags a paste refusal
/// without changing what was already typed.
Future<bool> pasteFromClipboard(WidgetRef ref) async {
  final raw = await ref.read(dialClipboardProvider).readText();
  if (!ref.context.mounted) return false;
  final smartPaste = ref.read(smartPasteProvider.notifier)..dismiss();
  final ok = ref.read(dialProvider.notifier).tryPasteNumber(raw ?? '');
  if (ok) smartPaste.markHandled(ref.read(dialProvider));
  return ok;
}

/// What the Call button does: with nothing typed it fills in the redial
/// number; with a name typed it calls the best match; else the number.
Future<void> placeCall(WidgetRef ref) async {
  final dial = ref.read(dialProvider);
  if (dial.choice.isNotEmpty) return;
  if (dial.isEmpty) {
    final redial = await ref.read(lastDialledProvider.future);
    if (redial != null) ref.read(dialProvider.notifier).paste(redial.number);
    return;
  }
  final String target;
  if (dial.hasLetters) {
    final best = (await ref.read(dialMatchesProvider.future)).firstOrNull;
    if (best == null) return;
    target = best.number;
  } else {
    target = dialDigits(dial.typed);
  }
  await ref.read(callStarterProvider).call(target);
}

class _DialTop extends ConsumerWidget {
  const _DialTop();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final extension = ref.watch(activeSystemProvider.select((s) => s?.extension ?? ''));
    final status = Transform.translate(
      offset: Offset((Directionality.of(context) == TextDirection.rtl ? 1 : -1) * NeoSpace.s2, 0),
      child: const StatusPickerButton(),
    );
    final extensionText = extension.isEmpty ? null : context.l10n.dialExtension(extension);
    final extensionStyle = NeoText.caption.copyWith(color: context.neo.ink2);
    // On a computer the status and the extension each keep their whole words:
    // where both do not fit side by side (long words, large text, the narrow
    // window), the extension goes under the status.
    if (isDesktopPlatform) {
      return ConstrainedBox(
        // The whole width: a Wrap takes only its children's, and would sit
        // centred with the status and the extension together.
        constraints: const BoxConstraints(minHeight: NeoSize.touch, minWidth: double.infinity),
        child: Wrap(
          alignment: WrapAlignment.spaceBetween,
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: NeoSpace.s2,
          children: [
            status,
            if (extensionText != null) Text(extensionText, style: extensionStyle),
          ],
        ),
      );
    }
    return ConstrainedBox(
      constraints: const BoxConstraints(minHeight: NeoSize.touch),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Flexible(child: status),
          if (extensionText != null) ...[
            const SizedBox(width: NeoSpace.s2),
            Flexible(
              child: Text(extensionText, maxLines: 1, overflow: TextOverflow.ellipsis, style: extensionStyle),
            ),
          ],
        ],
      ),
    );
  }
}

class _Display extends ConsumerWidget {
  const _Display();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final shown = ref.watch(dialProvider.select((s) => s.shown));
    final l10n = context.l10n;
    return SizedBox(
      height: NeoType.line6,
      child: Center(
        child: TypedNumber(
          text: shown,
          // On a computer the column's field above says what to type: no
          // second "Name or number" under it, and no digit cut off.
          placeholder: isDesktopPlatform ? '' : l10n.dialPlaceholder,
          fitWhole: isDesktopPlatform,
          emptyLabel: l10n.dialNothingTyped,
          pasteLabel: l10n.dialPaste,
          onPaste: () => unawaited(pasteFromClipboard(ref)),
        ),
      ),
    );
  }
}

/// Up to [maxMatches] matches while typing, the paste refusal notice, the
/// numbers of a pasted text to pick from, or the redial row while nothing is
/// typed.
class _Assist extends ConsumerWidget {
  const _Assist({required this.maxMatches});

  final int maxMatches;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final dial = ref.watch(dialProvider);
    if (dial.pasteRejected) {
      return _PasteNotice(
        text: l10n.dialPasteNotANumber,
        onDismiss: () => ref.read(dialProvider.notifier).dismissPasteNotice(),
      );
    }
    if (dial.typed.isEmpty) {
      final smartOffer = ref.watch(smartPasteProvider);
      final choice = dial.choice.isNotEmpty ? dial.choice : (smartOffer?.numbers ?? const <Pasted>[]);
      if (choice.length > 1) return _ChoiceRows(numbers: choice, rows: math.max(1, maxMatches));
      if (smartOffer != null) {
        return _SmartPasteRow(offer: smartOffer);
      }
      if (maxMatches <= 0) return const SizedBox.shrink();
      final redial = ref.watch(lastDialledProvider).value;
      if (redial == null) return const SizedBox.shrink();
      return MatchRow(
        contact: redial,
        redial: true,
        semanticLabel: l10n.dialCallAgain(redial.name, redial.extension ?? formatNumber(redial.number)),
        onPressed: () => ref.read(callStarterProvider).call(redial.number),
      );
    }
    if (maxMatches <= 0) return const SizedBox.shrink();
    final matches = ref.watch(dialMatchesProvider).value ?? const <DialContact>[];
    final shown = matches.take(maxMatches).toList();
    if (shown.isEmpty) return const SizedBox.shrink();
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (var i = 0; i < shown.length; i++)
          MatchRow(
            contact: shown[i],
            best: i == 0,
            semanticLabel: l10n.dialCallTarget(shown[i].name),
            onPressed: () => ref.read(callStarterProvider).call(shown[i].number),
          ),
      ],
    );
  }
}

/// The numbers of a pasted text that holds several, a fax named as such. The
/// one picked goes into the field; the list scrolls past [rows].
class _ChoiceRows extends ConsumerWidget {
  const _ChoiceRows({required this.numbers, required this.rows});

  final List<Pasted> numbers;
  final int rows;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final c = context.neo;
    return Semantics(
      container: true,
      explicitChildNodes: true,
      liveRegion: true,
      child: ConstrainedBox(
        // Half a row more shows that the list goes on
        constraints: BoxConstraints(maxHeight: numbers.length > rows ? NeoSize.touch * (rows + 0.5) : double.infinity),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final n in numbers)
                NeoPressable(
                  semanticLabel: [formatNumber(n.number), if (n.fax) l10n.contactKindFax].join(', '),
                  onPressed: () => ref.read(dialProvider.notifier).paste(n.number),
                  builder: (context, state) => Container(
                    constraints: const BoxConstraints(minHeight: NeoSize.touch),
                    padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
                    decoration: BoxDecoration(
                      color: state.pressed ? c.pressed : null,
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                      border: focusRing(context, state),
                    ),
                    child: Row(
                      children: [
                        Icon(n.fax ? FaxIcons.fax : NeoIcons.paste, size: 18, color: c.ink2),
                        const SizedBox(width: NeoSpace.s3),
                        Expanded(
                          child: Text(
                            formatNumber(n.number),
                            textDirection: TextDirection.ltr,
                            textAlign: Directionality.of(context) == TextDirection.rtl
                                ? TextAlign.right
                                : TextAlign.left,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w500),
                          ),
                        ),
                        if (n.fax) ...[
                          const SizedBox(width: NeoSpace.s3),
                          Text(l10n.contactKindFax, style: NeoText.body.copyWith(color: c.ink2)),
                        ],
                      ],
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _SmartPasteRow extends ConsumerWidget {
  const _SmartPasteRow({required this.offer});

  final SmartPasteOffer offer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final c = context.neo;
    final callLabel = offer.hasKnownNumber
        ? l10n.dialCallTarget(formatNumber(offer.number!))
        : l10n.dialSmartPasteCallCopied;
    final closeLabel = MaterialLocalizations.of(context).closeButtonTooltip;

    return Semantics(
      container: true,
      label: l10n.dialSmartPasteLabel,
      explicitChildNodes: true,
      child: Container(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        padding: const EdgeInsetsDirectional.only(start: NeoSpace.s3, end: NeoSpace.s1),
        decoration: BoxDecoration(color: c.fill, borderRadius: BorderRadius.circular(NeoRadius.m)),
        child: Row(
          children: [
            Expanded(
              child: NeoPressable(
                semanticLabel: callLabel,
                onPressed: () async {
                  final number = await ref.read(smartPasteProvider.notifier).takeForCall();
                  if (number != null && context.mounted) {
                    await ref.read(callStarterProvider).call(number);
                  }
                },
                builder: (context, state) => Container(
                  constraints: const BoxConstraints(minHeight: NeoSize.touch),
                  padding: const EdgeInsetsDirectional.only(end: NeoSpace.s2),
                  decoration: BoxDecoration(
                    color: state.pressed ? c.pressed : null,
                    borderRadius: BorderRadius.circular(NeoRadius.m),
                    border: focusRing(context, state),
                  ),
                  child: Row(
                    children: [
                      Icon(NeoIcons.paste, size: 18, color: c.ink2),
                      const SizedBox(width: NeoSpace.s2),
                      Expanded(
                        child: Text(
                          callLabel,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w500),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            NeoTextButton(
              label: l10n.dialPaste,
              onPressed: () => unawaited(ref.read(smartPasteProvider.notifier).takeForPaste()),
            ),
            NeoIconButton(
              icon: NeoIcons.close,
              label: closeLabel,
              color: c.ink2,
              onPressed: () => ref.read(smartPasteProvider.notifier).dismiss(),
            ),
          ],
        ),
      ),
    );
  }
}

class _PasteNotice extends StatelessWidget {
  const _PasteNotice({required this.text, required this.onDismiss});

  final String text;
  final VoidCallback onDismiss;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Semantics(
      liveRegion: true,
      container: true,
      child: GestureDetector(
        onTap: onDismiss,
        child: Container(
          constraints: const BoxConstraints(minHeight: NeoSize.touch),
          padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3, vertical: NeoSpace.s2),
          decoration: BoxDecoration(color: c.fill, borderRadius: BorderRadius.circular(NeoRadius.m)),
          child: Row(
            children: [
              Icon(NeoIcons.problem, size: 18, color: c.ink2),
              const SizedBox(width: NeoSpace.s2),
              Expanded(
                child: Text(
                  text,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: NeoText.body.copyWith(color: c.ink2),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// A match under the typed number: the presence mark, the name and the
/// number. The best one sits on the fill colour.
class MatchRow extends StatelessWidget {
  const MatchRow({
    required this.contact,
    required this.semanticLabel,
    super.key,
    this.best = false,
    this.redial = false,
    this.onPressed,
  });

  final DialContact contact;
  final String semanticLabel;
  final bool best;
  final bool redial;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final number = contact.extension ?? formatNumber(contact.number);
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: semanticLabel,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : (best ? c.fill : null),
          borderRadius: BorderRadius.circular(NeoRadius.m),
          border: focusRing(context, state),
        ),
        child: Row(
          children: [
            SizedBox(
              width: 16,
              child: Center(
                child: redial
                    ? Icon(NeoIcons.redial, size: 18, color: c.ink2)
                    : contact.presence == null
                    ? null
                    : PresenceMark(kind: contact.presence!),
              ),
            ),
            const SizedBox(width: NeoSpace.s3),
            Expanded(
              child: Text(
                contact.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: redial ? FontWeight.w400 : FontWeight.w500),
              ),
            ),
            const SizedBox(width: NeoSpace.s3),
            Text(
              number,
              textDirection: TextDirection.ltr,
              style: NeoText.body.copyWith(color: c.ink2),
            ),
          ],
        ),
      ),
    );
  }
}

class _Keys extends ConsumerWidget {
  const _Keys({required this.keySize, this.columnGap, this.rowGap, this.smallKeys = true});

  final double keySize;
  final double? columnGap;
  final double? rowGap;
  final bool smallKeys;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final empty = ref.watch(dialProvider.select((s) => s.isEmpty));
    final dial = ref.read(dialProvider.notifier);
    // The key grid is the same in every language: 1 2 3 from the left.
    return Directionality(
      textDirection: TextDirection.ltr,
      child: DialPad(
        keySize: keySize,
        columnGapOverride: columnGap,
        rowGapOverride: rowGap,
        smallKeys: smallKeys,
        labels: DialPadLabels(star: l10n.dialStar, hash: l10n.dialHash, plus: l10n.dialPlus, erase: l10n.dialErase),
        onKey: dial.key,
        plusEnabled: empty,
        onErase: empty ? null : dial.erase,
        onClear: dial.clear,
      ),
    );
  }
}

/// Plus, Call and Erase on one row when vertical space is too short for a
/// fifth row of small keys (smallest phones with matches, compact landscape).
class _InlineCallRow extends ConsumerWidget {
  const _InlineCallRow({required this.width, required this.callHeight});

  final double width;
  final double callHeight;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final empty = ref.watch(dialProvider.select((s) => s.isEmpty));
    final dial = ref.read(dialProvider.notifier);
    final outerDirection = Directionality.of(context);
    return SizedBox(
      width: width,
      child: Directionality(
        textDirection: TextDirection.ltr,
        child: Row(
          children: [
            _SmallDialAction(
              icon: NeoIcons.plus,
              label: l10n.dialPlus,
              onPressed: empty
                  ? () {
                      HapticFeedback.selectionClick();
                      dial.key('+');
                    }
                  : null,
            ),
            const SizedBox(width: NeoSpace.s2),
            Expanded(
              child: Directionality(
                textDirection: outerDirection,
                child: _Call(width: double.infinity, height: callHeight),
              ),
            ),
            const SizedBox(width: NeoSpace.s2),
            _SmallDialAction(
              icon: NeoIcons.erase,
              label: l10n.dialErase,
              onPressed: empty ? null : dial.erase,
              onLongPress: empty ? null : dial.clear,
            ),
          ],
        ),
      ),
    );
  }
}

class _SmallDialAction extends StatelessWidget {
  const _SmallDialAction({required this.icon, required this.label, this.onPressed, this.onLongPress});

  final IconData icon;
  final String label;
  final VoidCallback? onPressed;
  final VoidCallback? onLongPress;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      onLongPress: onLongPress,
      semanticLabel: label,
      builder: (context, state) => AnimatedOpacity(
        opacity: state.enabled ? 1 : 0.3,
        duration: context.reduceMotion ? Duration.zero : NeoMotion.press,
        child: Container(
          width: NeoSize.touch,
          height: NeoSize.touch,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: state.pressed ? c.pressed : null,
            border: focusRing(context, state),
          ),
          child: Icon(icon, color: c.ink2, size: 24),
        ),
      ),
    );
  }
}

class _Call extends ConsumerWidget {
  const _Call({required this.width, this.height = NeoSize.callButton});

  final double width;
  final double height;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final dial = ref.watch(dialProvider);
    final best = ref.watch(dialMatchesProvider).value?.firstOrNull;
    final redial = ref.watch(lastDialledProvider).value;
    final country = ref.watch(systemCountryProvider).value;
    final disabled = (dial.hasLetters && best == null) || dial.choice.isNotEmpty;
    final String label;
    if (dial.isEmpty) {
      label = redial == null || disabled ? l10n.call : l10n.dialFillsIn(redial.name);
    } else if (best != null && (dial.hasLetters || sameNumber(best.number, dial.typed, country: country))) {
      label = l10n.dialCallTarget(best.name);
    } else {
      label = l10n.dialCallTarget(dial.shown);
    }
    return CallButton(
      label: l10n.call,
      semanticLabel: label,
      width: width,
      height: height,
      onPressed: disabled ? null : () => placeCall(ref),
    );
  }
}
