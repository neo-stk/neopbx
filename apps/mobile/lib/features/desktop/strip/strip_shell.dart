import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../../app/providers.dart';
import '../../../core/phone_systems/phone_system.dart';
import '../../../core/platform/desktop_window.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../calls/call_overlay.dart';
import '../../calls/call_providers.dart';
import '../../calls/call_screens.dart';
import '../../calls/call_state.dart';
import '../../chat/chat_providers.dart';
import '../../chat/chat_screen.dart';
import '../../dialpad/dial_contacts.dart';
import '../../dialpad/dial_controller.dart';
import '../../dialpad/matching.dart';
import '../../dialpad/number_format.dart';
import '../../dialpad/real_dial_contacts.dart';
import '../../recent/recent_providers.dart';
import '../../settings/settings_screen.dart';
import '../../shell/home_shell.dart';
import '../../team/pictures.dart';
import '../../team/team_models.dart';
import '../../team/team_providers.dart';
import '../../voicemail/voicemail_providers.dart';
import '../desktop_providers.dart';
import 'strip_state.dart';

/// The desktop app's frame, concept C "Strip": a 76 px strip on a screen
/// edge, always there, with the favourites' busy lamps and the counts, and
/// beside it the column that opens on a call, when the person types or
/// picks a section, and folds after the call or on Esc. The column shows the
/// phone app's screens (the router's tab branches), the call and settings.
class StripShell extends ConsumerStatefulWidget {
  const StripShell({required this.shell, super.key});

  final StatefulNavigationShell shell;

  @override
  ConsumerState<StripShell> createState() => _StripShellState();
}

const _sectionTabs = {
  StripSection.recent: HomeTab.recent,
  StripSection.team: HomeTab.team,
  StripSection.contacts: HomeTab.contacts,
  StripSection.chat: HomeTab.chat,
  StripSection.voicemail: HomeTab.voicemail,
};

class _StripShellState extends ConsumerState<StripShell> {
  /// The window narrows to the strip only once the strip's page has slid in
  /// and nothing leaves over it: the pages before it (sign-in, first run)
  /// are laid out for a full window and would be drawn 76 px wide. Decided
  /// after a frame and on every step of the page's animations, since a page
  /// can report itself in place before its slide begins.
  bool _arrived = false;
  final _routeAnimations = <Animation<double>>[];

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final route = ModalRoute.of(context);
    final animations = [?route?.animation, ?route?.secondaryAnimation];
    final same =
        animations.length == _routeAnimations.length &&
        [for (var i = 0; i < animations.length; i++) identical(animations[i], _routeAnimations[i])].every((s) => s);
    if (same) return;
    for (final a in _routeAnimations) {
      a.removeStatusListener(_onRoute);
    }
    _routeAnimations
      ..clear()
      ..addAll(animations);
    for (final a in animations) {
      a.addStatusListener(_onRoute);
    }
    WidgetsBinding.instance.addPostFrameCallback((_) => _onRoute(AnimationStatus.completed));
  }

  void _onRoute(AnimationStatus _) {
    if (_arrived || !mounted) return;
    final route = ModalRoute.of(context);
    final own = route?.animation;
    final over = route?.secondaryAnimation;
    if ((own == null || own.isCompleted) && (over == null || over.isDismissed)) setState(() => _arrived = true);
  }

  final _field = TextEditingController();

  @override
  void dispose() {
    for (final a in _routeAnimations) {
      a.removeStatusListener(_onRoute);
    }
    _field.dispose();
    super.dispose();
  }

  void _syncBranch(StripState s) {
    final tab = _sectionTabs[s.section];
    if (tab != null && widget.shell.currentIndex != tab.index) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.shell.goBranch(tab.index);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    // The window narrows to the strip only once this screen has arrived: the
    // screen before it (the sign-in) would otherwise be drawn 76 px wide
    // while it slides out.
    if (_arrived) ref.watch(stripWindowProvider);
    // Until the runner says what it can do, the strip is a strip: a window
    // that turns out not to dock opens its column a moment later.
    final caps = ref.watch(dockCapabilitiesProvider).value ?? const DockCapabilities(DockMode.floating);
    final settings = ref.watch(desktopSettingsProvider).value ?? const DesktopSettings();
    final strip = ref.watch(stripProvider);
    ref.listen(stripProvider, (prev, next) {
      _syncBranch(next);
      // The field follows what the state says is typed (a link's number).
      if (next.query != _field.text) {
        _field.value = TextEditingValue(
          text: next.query,
          selection: TextSelection.collapsed(offset: next.query.length),
        );
      }
    });
    final call = ref.watch(currentCallProvider).value;
    if (strip.popup && call != null) {
      return CallSessionHost(
        child: Scaffold(
          backgroundColor: context.neo.bg,
          body: IncomingPopup(call: call),
        ),
      );
    }
    // Back from the incoming-call window, the window grows a moment after:
    // until it has the height, nothing to draw.
    if (MediaQuery.sizeOf(context).height < popupSize.height * 2) {
      return ColoredBox(color: context.neo.bg);
    }
    // A normal window has no strip to fold to: the column is always open.
    final wanted = strip.expanded || !caps.docks;
    final left = settings.edge == DockEdge.left;
    final windowWidth = MediaQuery.sizeOf(context).width;
    // The window grows a moment after the column is asked for: until it has
    // the room, the strip alone, at its edge.
    final expanded = wanted && (!caps.docks || windowWidth >= StripSize.strip + stripColumnMinimum);
    final bar = _Strip(expanded: wanted, docks: caps.docks);
    final children = <Widget>[
      if (expanded)
        Expanded(
          child: _Column(field: _field, shell: widget.shell, docks: caps.docks, left: left),
        ),
      if (expanded) VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
      bar,
    ];
    return CallSessionHost(
      child: ChatLifecycleObserver(
        child: Scaffold(
          backgroundColor: context.neo.bg,
          body: Shortcuts(
            shortcuts: const {
              SingleActivator(LogicalKeyboardKey.escape): _FoldIntent(),
              SingleActivator(LogicalKeyboardKey.enter): _AnswerIntent(),
            },
            child: Actions(
              actions: {
                // While a call rings, Esc declines it and Enter answers.
                _FoldIntent: CallbackAction<_FoldIntent>(
                  onInvoke: (_) {
                    if (ref.read(currentCallProvider).value?.phase == CallPhase.incoming) {
                      ref.read(callStateSourceProvider).actions.decline();
                    } else {
                      ref.read(stripProvider.notifier).fold();
                    }
                    return null;
                  },
                ),
                _AnswerIntent: _AnswerAction(ref),
              },
              // Esc reaches the shell also when nothing in it has the
              // keyboard (the call screen).
              child: Focus(
                autofocus: true,
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisAlignment: left ? MainAxisAlignment.start : MainAxisAlignment.end,
                  children: left ? children.reversed.toList() : children,
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _FoldIntent extends Intent {
  const _FoldIntent();
}

class _AnswerIntent extends Intent {
  const _AnswerIntent();
}

/// Enter answers a ringing call; otherwise it is the field's or a button's.
class _AnswerAction extends Action<_AnswerIntent> {
  _AnswerAction(this.ref);

  final WidgetRef ref;

  @override
  bool isEnabled(_AnswerIntent intent) => ref.read(currentCallProvider).value?.phase == CallPhase.incoming;

  @override
  bool consumesKey(_AnswerIntent intent) => isEnabled(intent);

  @override
  Object? invoke(_AnswerIntent intent) {
    ref.read(callStateSourceProvider).actions.answer();
    return null;
  }
}

/// The strip: 76 px, the full height of the screen.
class _Strip extends ConsumerWidget {
  const _Strip({required this.expanded, required this.docks});

  final bool expanded;
  final bool docks;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final strip = ref.watch(stripProvider);
    final controller = ref.read(stripProvider.notifier);
    final call = ref.watch(currentCallProvider).value;
    final source = ref.watch(callStateSourceProvider);
    final team = ref.watch(teamProvider).value?.snapshot;
    final favourites = [
      if (team != null)
        for (final p in team.colleagues)
          if (team.favouriteIds.contains(p.extensionId)) p,
    ];
    final systems = ref.watch(phoneSystemsProvider).value;
    bool on(StripSection s) => expanded && strip.section == s && strip.query.isEmpty;

    return SizedBox(
      key: const ValueKey('strip'),
      width: StripSize.strip.toDouble(),
      child: Column(
        children: [
          _Mark(onPressed: docks ? controller.toggle : null, expanded: expanded),
          if (call != null)
            _LiveCall(
              call: call,
              expanded: expanded,
              actions: source.actions,
              onOpen: () => controller.show(StripSection.call),
            )
          else
            _StripButton(
              key: const ValueKey('strip-call'),
              icon: NeoIcons.search,
              label: l10n.call,
              selected: expanded && strip.section == StripSection.recent && strip.query.isEmpty,
              onPressed: controller.dial,
            ),
          const Hairline(),
          Expanded(
            child: ListView(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
              children: [
                for (final p in favourites) _Favourite(person: p),
                _StripButton(
                  icon: NeoIcons.team,
                  label: l10n.tabsTeam,
                  selected: on(StripSection.team),
                  onPressed: () => controller.show(StripSection.team),
                ),
              ],
            ),
          ),
          const Hairline(),
          _StripButton(
            key: const ValueKey('strip-recent'),
            icon: NeoIcons.recent,
            label: l10n.tabsRecent,
            count: ref.watch(missedCallsCountProvider),
            selected: on(StripSection.recent) && call == null,
            onPressed: () {
              unawaited(ref.read(missedCallsSeenProvider.notifier).markSeen());
              controller.show(StripSection.recent);
            },
          ),
          _StripButton(
            key: const ValueKey('strip-voicemail'),
            icon: NeoIcons.voicemail,
            label: l10n.tabsVoicemail,
            count: ref.watch(voicemailUnreadCountProvider),
            selected: on(StripSection.voicemail),
            onPressed: () => controller.show(StripSection.voicemail),
          ),
          _StripButton(
            key: const ValueKey('strip-chat'),
            icon: NeoIcons.chat,
            label: l10n.tabsChat,
            count: ref.watch(chatUnreadCountProvider),
            selected: on(StripSection.chat),
            onPressed: () => controller.show(StripSection.chat),
          ),
          if (systems != null && systems.systems.length > 1) _Accounts(systems: systems),
          _StripButton(
            key: const ValueKey('strip-settings'),
            icon: NeoIcons.settings,
            label: l10n.settingsTitle,
            selected: on(StripSection.settings),
            onPressed: () => controller.show(StripSection.settings),
          ),
          const SizedBox(height: NeoSpace.s2),
        ],
      ),
    );
  }
}

class _Mark extends StatelessWidget {
  const _Mark({required this.onPressed, required this.expanded});

  final VoidCallback? onPressed;
  final bool expanded;

  @override
  Widget build(BuildContext context) {
    final dark = context.neo.brightness == Brightness.dark;
    final l10n = context.l10n;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: onPressed == null ? 'NeoPBX' : (expanded ? l10n.desktopStripFold : l10n.desktopStripOpen),
      builder: (context, state) => SizedBox(
        height: 56,
        child: Center(
          child: Image.asset(
            dark ? 'assets/logo/mark-on-dark-256.png' : 'assets/logo/mark-on-light-256.png',
            width: 28,
            height: 28,
            filterQuality: FilterQuality.medium,
          ),
        ),
      ),
    );
  }
}

/// An icon with its word under it, and the count beside the icon.
class _StripButton extends StatelessWidget {
  const _StripButton({
    required this.icon,
    required this.label,
    required this.onPressed,
    super.key,
    this.count = 0,
    this.selected = false,
  });

  final IconData icon;
  final String label;
  final int count;
  final bool selected;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final color = selected ? c.ink : c.ink2;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: count > 0 ? '$label, $count' : label,
      selected: selected,
      builder: (context, state) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              height: 24,
              width: 48,
              child: Stack(
                clipBehavior: Clip.none,
                alignment: Alignment.center,
                children: [
                  Icon(icon, size: 22, color: color),
                  // The count clear of the icon's corner, raised above it,
                  // as concept C sets it: the icon ends at 35.
                  if (count > 0)
                    PositionedDirectional(
                      top: -6,
                      start: 38,
                      child: Text(
                        count > 99 ? '99+' : '$count',
                        style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                      ),
                    ),
                ],
              ),
            ),
            const SizedBox(height: 2),
            Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: NeoText.caption.copyWith(color: color, fontWeight: selected ? FontWeight.w600 : FontWeight.w400),
            ),
          ],
        ),
      ),
    );
  }
}

/// A favourite with the busy lamp; one click calls (or asks first, when
/// the settings say so).
class _Favourite extends ConsumerWidget {
  const _Favourite({required this.person});

  final TeamColleague person;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final name = person.name;
    final number = person.number;
    final presence = presenceKindFor(line: person.line, status: person.status, ringing: person.ringing);
    final first = name.split(' ').first;
    return NeoPressable(
      onPressed: () async {
        final ask = ref.read(desktopSettingsProvider).value?.askBeforeStripCall ?? false;
        if (ask && !await _confirmCall(context, l10n.desktopStripCallPerson(name))) return;
        unawaited(ref.read(callStarterProvider).call(number));
      },
      semanticLabel: '${l10n.call} $name, $number',
      builder: (context, state) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 4),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              width: 42,
              height: 40,
              child: Stack(
                children: [
                  PersonAvatar(name: name, number: number, diameter: 38),
                  PositionedDirectional(bottom: 0, end: 0, child: PresenceMark(kind: presence)),
                ],
              ),
            ),
            const SizedBox(height: 2),
            Text(
              first,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: NeoText.caption.copyWith(color: context.neo.ink),
            ),
          ],
        ),
      ),
    );
  }
}

Future<bool> _confirmCall(BuildContext context, String title) async {
  final l10n = context.l10n;
  final yes = await showNeoSheet<bool>(
    context: context,
    builder: (sheetContext, bottom) => NeoSheet(
      title: title,
      bottom: bottom,
      body: const SizedBox.shrink(),
      actions: [
        NeoButton(label: l10n.cancel, height: 44, onPressed: () => Navigator.of(sheetContext).pop(false)),
        NeoButton(
          label: l10n.call,
          icon: NeoIcons.call,
          kind: NeoButtonKind.lime,
          height: 44,
          onPressed: () => Navigator.of(sheetContext).pop(true),
        ),
      ],
    ),
  );
  return yes ?? false;
}

/// The call on the strip: who, and the time; Answer and Decline while it
/// rings with the column folded, Hang up while it runs folded.
class _LiveCall extends StatelessWidget {
  const _LiveCall({required this.call, required this.expanded, required this.actions, required this.onOpen});

  final CallViewState call;
  final bool expanded;
  final CallActions actions;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final ringing = call.phase == CallPhase.incoming;
    final word = switch (call.phase) {
      CallPhase.incoming => l10n.callStateRingingOut,
      CallPhase.outgoing => l10n.callStateDialing,
      CallPhase.held => l10n.callSystemOnHold,
      _ => formatClock(call.elapsed),
    };
    return DecoratedBox(
      key: const ValueKey('strip-live'),
      position: DecorationPosition.background,
      decoration: BoxDecoration(
        color: c.tint,
        border: Border(top: BorderSide(color: c.lime, width: 2)),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            NeoPressable(
              onPressed: onOpen,
              semanticLabel: '${call.party.name}, $word',
              builder: (context, state) => Column(
                children: [
                  PersonAvatar(name: call.party.name, number: call.party.number, diameter: 38, ringing: ringing),
                  const SizedBox(height: 4),
                  Text(
                    word,
                    style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                  ),
                ],
              ),
            ),
            if (!expanded && ringing) ...[
              const SizedBox(height: NeoSpace.s3),
              _SmallCallAction(label: l10n.answer, tone: CallTone.lime, onPressed: actions.answer),
              const SizedBox(height: NeoSpace.s2),
              _SmallCallAction(label: l10n.decline, tone: CallTone.red, onPressed: actions.decline),
            ] else if (!expanded) ...[
              const SizedBox(height: NeoSpace.s2),
              _SmallCallAction(label: l10n.callHangUp, tone: CallTone.red, onPressed: actions.hangUp),
            ],
          ],
        ),
      ),
    );
  }
}

/// One round mark per phone system; the chosen one has a ring.
class _Accounts extends ConsumerWidget {
  const _Accounts({required this.systems});

  final PhoneSystems systems;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
      child: Wrap(
        alignment: WrapAlignment.center,
        spacing: 2,
        runSpacing: 2,
        children: [
          for (final s in systems.systems)
            NeoPressable(
              onPressed: () => unawaited(ref.read(phoneSystemsProvider.notifier).setActive(s.id)),
              semanticLabel: s.name,
              selected: s.id == systems.activeId,
              builder: (context, state) => Container(
                width: 32,
                height: 32,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  border: Border.all(
                    color: s.id == systems.activeId ? c.ink : c.line,
                    width: s.id == systems.activeId ? 2 : 1,
                  ),
                ),
                child: Text(
                  s.name.isEmpty ? '?' : s.name.characters.first.toUpperCase(),
                  style: NeoText.caption.copyWith(color: s.id == systems.activeId ? c.ink : c.ink2),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// The open column: the call, settings, search results or a section; wide
/// enough, a list and a detail side by side.
class _Column extends ConsumerWidget {
  const _Column({required this.field, required this.shell, required this.docks, required this.left});

  final TextEditingController field;
  final StatefulNavigationShell shell;
  final bool docks;
  final bool left;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final strip = ref.watch(stripProvider);
    final call = ref.watch(currentCallProvider).value;
    final source = ref.watch(callStateSourceProvider);
    final callView = call == null ? null : CallView(state: call, actions: source.actions);
    return LayoutBuilder(
      builder: (context, box) {
        final wide = box.maxWidth >= StripSize.split;
        Widget body;
        if (strip.section == StripSection.settings) {
          body = SettingsScreen(onClose: () => ref.read(stripProvider.notifier).fold());
        } else if (!wide || callView == null || strip.section != StripSection.call) {
          // Narrow, the section or the call; wide, the section's own screen
          // puts its list and the chosen item side by side.
          if (callView != null && strip.section == StripSection.call && strip.query.isEmpty) {
            // The call's own ground: the tint and the lime line the strip
            // shows it with.
            body = DecoratedBox(
              decoration: BoxDecoration(
                color: context.neo.tint,
                border: Border(top: BorderSide(color: context.neo.lime, width: 2)),
              ),
              child: callView,
            );
          } else {
            body = Column(
              children: [
                _Head(field: field, docks: docks, left: left),
                Expanded(child: strip.query.isEmpty ? shell : _Results(query: strip.query)),
              ],
            );
          }
        } else {
          body = Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(
                width: StripSize.column.toDouble(),
                child: Column(
                  children: [
                    _Head(field: field, docks: docks, left: left),
                    Expanded(child: strip.query.isEmpty ? shell : _Results(query: strip.query)),
                  ],
                ),
              ),
              VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
              Expanded(child: callView),
            ],
          );
        }
        if (!docks) return body;
        return Stack(
          children: [
            Positioned.fill(child: body),
            // The column's outer edge widens it; the width is kept.
            PositionedDirectional(
              top: 0,
              bottom: 0,
              start: left ? null : 0,
              end: left ? 0 : null,
              width: 6,
              child: _WidthHandle(left: left),
            ),
          ],
        );
      },
    );
  }
}

class _WidthHandle extends ConsumerStatefulWidget {
  const _WidthHandle({required this.left});

  final bool left;

  @override
  ConsumerState<_WidthHandle> createState() => _WidthHandleState();
}

class _WidthHandleState extends ConsumerState<_WidthHandle> {
  double? _start;
  int _startWidth = StripSize.column;

  @override
  Widget build(BuildContext context) => MouseRegion(
    cursor: SystemMouseCursors.resizeLeftRight,
    child: GestureDetector(
      behavior: HitTestBehavior.translucent,
      onHorizontalDragStart: (d) {
        _start = d.globalPosition.dx;
        _startWidth = ref.read(desktopSettingsProvider).value?.columnWidth ?? StripSize.column;
      },
      onHorizontalDragEnd: (_) => _start = null,
      onHorizontalDragUpdate: (d) {
        final start = _start;
        if (start == null) return;
        // The column grows away from the edge it is docked to.
        final delta = (d.globalPosition.dx - start) * (widget.left ? 1 : -1);
        unawaited(ref.read(desktopSettingsProvider.notifier).setColumnWidth(_startWidth + delta.round()));
      },
    ),
  );
}

/// The field at the top of the column: type a name or number, Enter calls
/// the first match or the number; Esc folds.
class _Head extends ConsumerWidget {
  const _Head({required this.field, required this.docks, required this.left});

  final TextEditingController field;
  final bool docks;
  final bool left;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final c = context.neo;
    final controller = ref.read(stripProvider.notifier);
    final fold = docks
        ? NeoIconButton(
            icon: left ? NeoIcons.back : NeoIcons.next,
            label: l10n.desktopStripFold,
            onPressed: controller.fold,
          )
        : null;
    return DecoratedBox(
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(NeoSpace.s3, NeoSpace.s3, NeoSpace.s2, NeoSpace.s3),
        child: Row(
          children: [
            if (left && fold != null) fold,
            Expanded(
              child: NeoTextField(
                fieldKey: const ValueKey('strip-field'),
                label: l10n.desktopStripSearch,
                hint: l10n.desktopStripSearch,
                icon: NeoIcons.search,
                controller: field,
                autofocus: true,
                textInputAction: TextInputAction.go,
                onChanged: controller.type,
                onSubmitted: (text) => unawaited(_callFirst(ref, text)),
              ),
            ),
            if (!left && fold != null) fold,
          ],
        ),
      ),
    );
  }
}

/// Enter in the field: the first match, or what was typed when it is a
/// number.
Future<void> _callFirst(WidgetRef ref, String text) async {
  final query = text.trim();
  if (query.isEmpty) return;
  final matches = await ref.read(stripMatchesProvider(query).future);
  final number = matches.isNotEmpty ? matches.first.number : extractPastedPhoneNumber(query);
  if (number == null || number.isEmpty) return;
  ref.read(stripProvider.notifier).type('');
  ref.read(dialProvider.notifier).clear();
  await ref.read(callStarterProvider).call(number);
}

/// People and numbers for what is typed, best first.
final stripMatchesProvider = FutureProvider.family<List<DialContact>, String>((ref, query) async {
  final repo = ref.watch(dialContactsProvider);
  return rankMatches(query, await repo.candidates(query), limit: 8);
});

class _Results extends ConsumerWidget {
  const _Results({required this.query});

  final String query;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final matches = ref.watch(stripMatchesProvider(query)).value ?? const <DialContact>[];
    final number = extractPastedPhoneNumber(query);
    Widget row(
      String name,
      String sub,
      String call, {
      required bool first,
      PresenceKind? presence,
      bool person = true,
    }) => NeoRow(
      key: first ? const ValueKey('strip-result-first') : null,
      title: name,
      subtitle: sub,
      // Enter calls the first one.
      selected: first,
      onPressed: () => unawaited(ref.read(callStarterProvider).call(call)),
      leading: person
          ? Stack(
              clipBehavior: Clip.none,
              children: [
                PersonAvatar(name: name, number: call, diameter: NeoSize.avatarRow),
                if (presence != null) PositionedDirectional(bottom: 0, end: 0, child: PresenceMark(kind: presence)),
              ],
            )
          : const Icon(NeoIcons.call),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (first) ...[const KeyCap('Enter'), const SizedBox(width: NeoSpace.s2)],
          NeoIconButton(
            icon: NeoIcons.call,
            label: '${l10n.call} $name',
            disc: true,
            onPressed: () => unawaited(ref.read(callStarterProvider).call(call)),
          ),
        ],
      ),
    );
    final typed = number != null && !matches.any((m) => sameNumber(m.number, number));
    return ListView(
      key: const ValueKey('strip-results'),
      children: [
        for (final (i, m) in matches.indexed)
          row(
            m.name,
            [?m.presenceLabel, m.extension ?? formatNumber(m.number)].join(', '),
            m.number,
            first: i == 0,
            presence: m.presence,
          ),
        if (typed) row(formatNumber(number), l10n.call, number, first: matches.isEmpty, person: false),
      ],
    );
  }
}

/// Answer, Decline and Hang up on the 76 px strip: a 44 px round key with a
/// small word under it.
class _SmallCallAction extends StatelessWidget {
  const _SmallCallAction({required this.label, required this.tone, required this.onPressed});

  final String label;
  final CallTone tone;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final lime = tone == CallTone.lime;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: label,
      builder: (context, state) => Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 44,
            height: 44,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: lime ? (state.pressed ? c.limePressed : c.lime) : (state.pressed ? c.redPressed : c.red),
            ),
            foregroundDecoration: state.focused
                ? BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(color: c.focus, width: 2),
                  )
                : null,
            child: Icon(lime ? NeoIcons.call : NeoIcons.end, size: 22, color: lime ? c.onLime : c.onRed),
          ),
          const SizedBox(height: 2),
          Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: NeoText.caption.copyWith(color: c.ink),
          ),
        ],
      ),
    );
  }
}

/// The small incoming-call window over other programs while the app is in
/// the tray (concept C, "Incoming, app in tray"): who calls, their number
/// and the line, Decline and Answer.
class IncomingPopup extends ConsumerWidget {
  const IncomingPopup({required this.call, super.key});

  final CallViewState call;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    final l10n = context.l10n;
    final actions = ref.watch(callStateSourceProvider).actions;
    final party = call.party;
    final number = party.number.isNotEmpty && party.number != party.name ? party.number : null;
    final line = (call.line ?? '').isEmpty ? null : l10n.desktopPopupOn(call.line!);
    return DecoratedBox(
      key: const ValueKey('incoming-popup'),
      decoration: BoxDecoration(
        color: c.raised,
        border: Border(
          top: BorderSide(color: c.lime, width: 2),
          left: BorderSide(color: c.lineStrong),
          right: BorderSide(color: c.lineStrong),
          bottom: BorderSide(color: c.lineStrong),
        ),
      ),
      child: Padding(
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s3, NeoSpace.s3, NeoSpace.s3),
        child: Row(
          children: [
            Avatar(name: party.name.isEmpty ? (number ?? '') : party.name, diameter: 40, ringing: true),
            const SizedBox(width: NeoSpace.s3),
            Expanded(
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    party.name.isEmpty ? (number ?? '') : party.name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                  ),
                  if (number != null && party.name.isNotEmpty)
                    Text(
                      number,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.body.copyWith(color: c.ink2),
                    ),
                  if (line != null)
                    Text(
                      line,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.body.copyWith(color: c.ink2),
                    ),
                ],
              ),
            ),
            const SizedBox(width: NeoSpace.s2),
            _SmallCallAction(label: l10n.decline, tone: CallTone.red, onPressed: actions.decline),
            const SizedBox(width: NeoSpace.s3),
            _SmallCallAction(label: l10n.answer, tone: CallTone.lime, onPressed: actions.answer),
          ],
        ),
      ),
    );
  }
}
