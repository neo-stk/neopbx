import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../dialpad/dial_contacts.dart';
import '../dialpad/dial_controller.dart';
import '../settings/settings_providers.dart';
import '../team/pictures.dart';
import 'call_devices.dart';
import 'call_providers.dart';
import 'call_state.dart';
import 'device_options.dart';

/// A sheet of the call [id]. It closes with that call, and when another one
/// takes its place on the screen: what is picked in it would go there.
/// [ringing] sheets close when the call is answered, too.
Future<void> _showCallSheet(
  BuildContext context, {
  required String id,
  required Widget Function(BuildContext context, bool bottom) builder,
  bool ringing = false,
  BuildContext? anchor,
}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (context, bottom) => _OfCall(id: id, ringing: ringing, child: builder(context, bottom)),
);

class _OfCall extends ConsumerStatefulWidget {
  const _OfCall({required this.id, required this.ringing, required this.child});

  /// Empty for a sample of the gallery, which is no call.
  final String id;
  final bool ringing;
  final Widget child;

  @override
  ConsumerState<_OfCall> createState() => _OfCallState();
}

class _OfCallState extends ConsumerState<_OfCall> {
  @override
  void initState() {
    super.initState();
    if (widget.id.isEmpty) return;
    // By hand: ref.listen says nothing while a page covers the sheet, such as
    // the one of a second call
    ref.listenManual(currentCallProvider, (_, next) {
      final call = next.value;
      final over = call?.id != widget.id || widget.ringing && call?.phase != CallPhase.incoming;
      if (over) WidgetsBinding.instance.addPostFrameCallback((_) => _close());
    }, fireImmediately: true);
  }

  void _close() {
    final route = mounted ? ModalRoute.of(context) : null;
    // Not active: the person closed it in this moment
    if (route == null || !route.isActive) return;
    route.isCurrent ? route.navigator?.pop() : route.navigator?.removeRoute(route);
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

/// Transfer: pick a colleague, then Send now or Ask first.
Future<void> showTransferSheet(
  BuildContext context, {
  required String id,
  required String name,
  required CallActions actions,
  bool callBack = false,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: id,
  anchor: anchor,
  builder: (context, bottom) => ColleagueSheet(
    bottom: bottom,
    title: context.l10n.callTransferTitle(name),
    callBack: callBack,
    actions: (picked) => [
      NeoButton(
        label: context.l10n.callSendNow,
        height: bottom ? 48 : 44,
        onPressed: picked == null
            ? null
            : () {
                actions.transfer(picked.number, askFirst: false);
                Navigator.of(context).pop();
              },
      ),
      NeoButton(
        label: context.l10n.askFirst,
        kind: NeoButtonKind.primary,
        height: bottom ? 48 : 44,
        // Asking first is a call between colleagues, which do not disturb
        // refuses
        onPressed: picked == null || callBack && picked.doNotDisturb
            ? null
            : () {
                actions.transfer(picked.number, askFirst: true);
                Navigator.of(context).pop();
              },
      ),
    ],
  ),
);

/// Add a person: pick a colleague, then Add to call.
Future<void> showAddPersonSheet(
  BuildContext context, {
  required String id,
  required CallActions actions,
  bool callBack = false,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: id,
  anchor: anchor,
  builder: (context, bottom) => ColleagueSheet(
    bottom: bottom,
    title: context.l10n.callAddTitle,
    callBack: callBack,
    actions: (picked) => [
      NeoButton(
        label: context.l10n.callAddNow,
        kind: NeoButtonKind.primary,
        height: bottom ? 48 : 44,
        onPressed: picked == null
            ? null
            : () {
                actions.addPerson(picked.number, name: picked.name, quiet: callBack && picked.doNotDisturb);
                Navigator.of(context).pop();
              },
      ),
    ],
  ),
);

/// The sheet of transfer and add a person: a search field and the
/// colleagues as radio rows; people on do not disturb cannot be picked,
/// unless the emergency service may be on the call ([callBack]).
class ColleagueSheet extends ConsumerStatefulWidget {
  const ColleagueSheet({
    required this.title,
    required this.actions,
    super.key,
    this.bottom = true,
    this.callBack = false,
  });

  final String title;
  final List<Widget> Function(DialContact? picked) actions;
  final bool bottom;
  final bool callBack;

  @override
  ConsumerState<ColleagueSheet> createState() => _ColleagueSheetState();
}

class _ColleagueSheetState extends ConsumerState<ColleagueSheet> {
  String _query = '';
  DialContact? _picked;
  List<DialContact> _all = const [];

  @override
  void initState() {
    super.initState();
    ref.read(dialContactsProvider).candidates('').then((all) {
      if (mounted) setState(() => _all = all.where((c) => c.source == DialSource.colleague).toList());
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final trimmedQuery = _query.trim();
    final q = trimmedQuery.toLowerCase();
    final found = _all.where((c) => '${c.name} ${c.extension ?? ''}'.toLowerCase().contains(q)).toList();
    final dialableNumber =
        found.isEmpty && trimmedQuery.isNotEmpty && RegExp(r'^[+\d*#][\d\s\-()./*#]*$').hasMatch(trimmedQuery)
        ? DialContact(id: 'typed:$trimmedQuery', name: trimmedQuery, number: trimmedQuery, source: DialSource.recent)
        : null;
    // Only a row that is still in the list is acted on.
    final picked = [...found, ?dialableNumber].where((c) => c.id == _picked?.id).firstOrNull;
    return NeoSheet(
      title: widget.title,
      bottom: widget.bottom,
      actions: widget.actions(picked),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          NeoTextField(
            label: l10n.callFindColleague,
            icon: NeoIcons.search,
            onChanged: (v) => setState(() => _query = v),
          ),
          const SizedBox(height: NeoSpace.s2),
          const Hairline(),
          for (final c in found)
            OptionRow(
              leading: PersonAvatar(name: c.name, number: c.extension, size: AvatarSize.small),
              title: c.name,
              subtitleWidget: c.presence == null
                  ? null
                  : PresenceLabel(kind: c.presence!, label: presenceKindLabel(l10n, c.presence!)),
              end: c.extension,
              selected: _picked?.id == c.id,
              disabled: c.presence == PresenceKind.doNotDisturb && !widget.callBack,
              onPressed: () => setState(() => _picked = c),
            ),
          if (dialableNumber != null)
            OptionRow(
              leading: Avatar(name: dialableNumber.name, size: AvatarSize.small),
              title: dialableNumber.name,
              selected: _picked?.id == dialableNumber.id,
              onPressed: () => setState(() => _picked = dialableNumber),
            ),
          if (found.isEmpty && dialableNumber == null)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
              child: Text(l10n.commonNobodyMatches, style: NeoText.body.copyWith(color: context.neo.ink2)),
            ),
        ],
      ),
    );
  }
}

/// Move this call: the person's other devices.
Future<void> showMoveSheet(
  BuildContext context, {
  required CallViewState state,
  required CallActions actions,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: state.id,
  anchor: anchor,
  builder: (context, bottom) => MoveSheet(state: state, actions: actions, bottom: bottom),
);

class MoveSheet extends StatefulWidget {
  const MoveSheet({required this.state, required this.actions, super.key, this.bottom = true});

  final CallViewState state;
  final CallActions actions;
  final bool bottom;

  @override
  State<MoveSheet> createState() => _MoveSheetState();
}

class _MoveSheetState extends State<MoveSheet> {
  String? _picked;

  static IconData _icon(CallDeviceKind kind) => switch (kind) {
    CallDeviceKind.deskPhone => NeoIcons.deskPhone,
    CallDeviceKind.mobile => NeoIcons.mobile,
    CallDeviceKind.desktop || CallDeviceKind.web => NeoIcons.desktop,
  };

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return NeoSheet(
      title: l10n.callMove,
      bottom: widget.bottom,
      actions: [
        NeoButton(
          label: l10n.callMoveCall,
          kind: NeoButtonKind.primary,
          height: widget.bottom ? 48 : 44,
          onPressed: _picked == null
              ? null
              : () {
                  widget.actions.moveTo(_picked!);
                  Navigator.of(context).pop();
                },
        ),
      ],
      body: Column(
        children: [
          const Hairline(),
          for (final d in widget.state.devices)
            OptionRow(
              leading: Icon(_icon(d.kind)),
              title: d.id == 'mobile' && d.name.isEmpty ? l10n.callMoveMobile : d.name,
              subtitle: d.current ? l10n.callHereNow : d.detail,
              selected: _picked == d.id,
              disabled: d.current,
              onPressed: () => setState(() => _picked = d.id),
            ),
        ],
      ),
    );
  }
}

/// Audio: where the sound goes. The sheet follows [live], so a headset
/// plugged in, a car that takes the call or a route the phone refused shows
/// as it is; a tap picks the route and closes the sheet.
Future<void> showAudioSheet(
  BuildContext context, {
  required ValueListenable<CallViewState> live,
  required CallActions actions,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: live.value.id,
  anchor: anchor,
  builder: (context, bottom) => AudioSheet(live: live, actions: actions, bottom: bottom),
);

class AudioSheet extends StatelessWidget {
  const AudioSheet({required this.live, required this.actions, super.key, this.bottom = true});

  final ValueListenable<CallViewState> live;
  final CallActions actions;
  final bool bottom;

  /// "AirPods Pro" for a device with a name, else the kind of route.
  static String labelFor(AppLocalizations l10n, CallAudioRouteItem item) => switch (item.kind) {
    CallAudioRouteKind.earpiece => l10n.settingsRouteEarpiece,
    CallAudioRouteKind.speaker => l10n.settingsRouteSpeaker,
    CallAudioRouteKind.bluetooth => item.name.isNotEmpty ? item.name : l10n.settingsRouteBluetooth,
    CallAudioRouteKind.wired => l10n.callRouteWired,
    CallAudioRouteKind.car => item.name.isNotEmpty ? item.name : l10n.callRouteCar,
  };

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return NeoSheet(
      title: l10n.audio,
      bottom: bottom,
      body: ValueListenableBuilder<CallViewState>(
        valueListenable: live,
        builder: (context, state, _) {
          void pick(String id) {
            actions.setAudioRoute(id);
            Navigator.of(context).maybePop();
          }

          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Hairline(),
              if (state.audioRouteItems.isNotEmpty)
                for (final item in state.audioRouteItems)
                  OptionRow(title: labelFor(l10n, item), selected: item.active, onPressed: () => pick(item.id))
              else
                for (final r in state.audioRoutes)
                  OptionRow(title: r, selected: r == state.audioRoute, onPressed: () => pick(r)),
            ],
          );
        },
      ),
    );
  }
}

/// Audio on a computer: the microphone and the speaker, picked during the
/// call and at once, and the noise suppression. The list stays open, follows
/// what is plugged in, and leaves the keys and Hang up [free].
Future<void> showCallDevices(
  BuildContext context, {
  required ValueListenable<CallViewState> live,
  required CallActions actions,
  required BuildContext anchor,
  required KeptFree? Function() free,
  required FocusNode hangUp,
}) => showNeoSheetBesideCall(
  context: context,
  anchor: anchor,
  free: free,
  next: hangUp,
  builder: (context) => _OfCall(
    id: live.value.id,
    ringing: false,
    child: CallDevicesSheet(live: live, actions: actions),
  ),
);

class CallDevicesSheet extends ConsumerWidget {
  const CallDevicesSheet({required this.live, required this.actions, super.key});

  final ValueListenable<CallViewState> live;
  final CallActions actions;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final settings = ref.watch(callSettingsProvider).value ?? const CallSettings();
    final devices = ref.watch(callDeviceListProvider).value ?? const CallDeviceList();
    final now = ref.watch(microphoneShownProvider).value;
    final chosen = findDevice(devices.microphones, settings.microphone)?.id;
    void set(CallSettings Function(CallSettings s) change) =>
        unawaited(ref.read(callSettingsProvider.notifier).updateSettings(change));
    return NeoSheet(
      title: l10n.audio,
      bottom: false,
      flat: true,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          DeviceOptions(
            label: l10n.microphone,
            compact: true,
            devices: devices.microphones,
            // What the call has, which is not the chosen one while that opens
            selected: now == null ? chosen : now.inUse,
            opening: now != null && now.moving ? now.to ?? '' : null,
            onPicked: (device) => set((s) => s.copyWith(microphone: () => device)),
          ),
          DeviceOptions(
            label: l10n.speaker,
            compact: true,
            devices: devices.speakers,
            selected: findDevice(devices.speakers, settings.speaker)?.id,
            onPicked: (device) => set((s) => s.copyWith(speaker: () => device)),
          ),
          const SizedBox(height: NeoSpace.s2),
          ValueListenableBuilder<CallViewState>(
            valueListenable: live,
            builder: (context, state, _) => LineRow(
              label: l10n.callNoise,
              compact: true,
              switchValue: state.noiseSuppression,
              onPressed: () => actions.setNoiseSuppression(!state.noiseSuppression),
            ),
          ),
        ],
      ),
    );
  }
}

/// The keypad during a call: its keys send tones.
Future<void> showKeypadSheet(
  BuildContext context, {
  required String id,
  required CallActions actions,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: id,
  anchor: anchor,
  builder: (context, bottom) => KeypadSheet(actions: actions, bottom: bottom),
);

class KeypadSheet extends StatefulWidget {
  const KeypadSheet({required this.actions, super.key, this.bottom = true});

  final CallActions actions;
  final bool bottom;

  @override
  State<KeypadSheet> createState() => _KeypadSheetState();
}

class _KeypadSheetState extends State<KeypadSheet> {
  String _sent = '';

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return NeoSheet(
      title: l10n.keypad,
      bottom: widget.bottom,
      actions: [
        NeoButton(
          label: l10n.commonDone,
          kind: NeoButtonKind.primary,
          height: widget.bottom ? 48 : 44,
          onPressed: () => Navigator.of(context).pop(),
        ),
      ],
      body: LayoutBuilder(
        builder: (context, constraints) {
          final screenH = MediaQuery.sizeOf(context).height;
          final targetHeight = constraints.maxHeight.isFinite
              ? math.max(180.0, constraints.maxHeight - NeoType.line4 - NeoSpace.s2)
              : (screenH * 0.86 - 200.0).clamp(210.0, 440.0);
          final metrics = DialPadLayout.compute(
            maxWidth: constraints.maxWidth,
            maxHeight: targetHeight,
            includeCallButton: false,
            allowSmallKeysRow: false,
          );
          return Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Semantics(
                liveRegion: true,
                label: l10n.callTonesSent,
                value: _sent,
                excludeSemantics: true,
                child: SizedBox(
                  height: NeoType.line4,
                  child: Center(
                    child: Text(
                      _sent,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      textDirection: TextDirection.ltr,
                      style: NeoText.typedNumber(NeoType.size4).copyWith(color: context.neo.ink, letterSpacing: 1),
                    ),
                  ),
                ),
              ),
              const SizedBox(height: NeoSpace.s2),
              Directionality(
                textDirection: TextDirection.ltr,
                child: DialPad(
                  keySize: metrics.keySize,
                  columnGapOverride: metrics.columnGap,
                  rowGapOverride: metrics.rowGap,
                  smallKeys: false,
                  labels: DialPadLabels(
                    star: l10n.dialStar,
                    hash: l10n.dialHash,
                    plus: l10n.dialPlus,
                    erase: l10n.dialErase,
                  ),
                  onKey: (k) {
                    setState(() => _sent += k);
                    widget.actions.sendTone(k);
                  },
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}

/// Reply with a message: three quick replies or one's own; it declines the
/// call.
Future<void> showReplySheet(
  BuildContext context, {
  required String id,
  required String name,
  required CallActions actions,
  BuildContext? anchor,
}) => _showCallSheet(
  context,
  id: id,
  ringing: true,
  anchor: anchor,
  builder: (context, bottom) => ReplySheet(name: name, actions: actions, bottom: bottom),
);

class ReplySheet extends StatefulWidget {
  const ReplySheet({required this.name, required this.actions, super.key, this.bottom = true});

  final String name;
  final CallActions actions;
  final bool bottom;

  @override
  State<ReplySheet> createState() => _ReplySheetState();
}

class _ReplySheetState extends State<ReplySheet> {
  String? _picked;
  final _own = TextEditingController();

  @override
  void dispose() {
    _own.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final replies = [l10n.callReplyLater, l10n.callReplyBusy, l10n.callReplyChat];
    final text = _own.text.trim().isNotEmpty ? _own.text.trim() : _picked;
    return NeoSheet(
      title: l10n.callReplyTitle(widget.name),
      bottom: widget.bottom,
      actions: [
        NeoButton(
          label: l10n.callReplySend,
          kind: NeoButtonKind.primary,
          height: widget.bottom ? 48 : 44,
          onPressed: text == null
              ? null
              : () {
                  widget.actions.reply(text);
                  Navigator.of(context).pop();
                },
        ),
      ],
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Hairline(),
          for (final r in replies)
            OptionRow(title: r, selected: _picked == r, onPressed: () => setState(() => _picked = r)),
          const SizedBox(height: NeoSpace.s3),
          NeoTextField(label: l10n.callReplyOwn, controller: _own, onChanged: (_) => setState(() {})),
        ],
      ),
    );
  }
}
