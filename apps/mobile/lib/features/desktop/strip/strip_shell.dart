import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../../app/providers.dart';
import '../../../core/phone_systems/phone_system.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/desktop_window.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../calls/call_overlay.dart';
import '../../calls/call_providers.dart';
import '../../calls/call_screens.dart';
import '../../calls/call_state.dart';
import '../../chat/chat_providers.dart';
import '../../chat/chat_screen.dart';
import '../../contacts/contacts_providers.dart';
import '../../dialpad/dial_contacts.dart';
import '../../dialpad/dial_controller.dart';
import '../../dialpad/matching.dart';
import '../../dialpad/number_format.dart';
import '../../dialpad/real_dial_contacts.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_notifications.dart';
import '../../fax/fax_progress.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_sender.dart';
import '../../fax/fax_shell.dart';
import '../../fax/fax_widgets.dart';
import '../../recent/recent_providers.dart';
import '../../settings/settings_screen.dart';
import '../../shell/home_shell.dart';
import '../../status/status_view.dart';
import '../../team/pictures.dart';
import '../../team/team_models.dart';
import '../../team/team_providers.dart';
import '../../voicemail/voicemail_providers.dart';
import '../desktop_providers.dart';
import '../fax_printer/printout_widgets.dart';
import '../updates/linux_install.dart';
import '../updates/update_providers.dart';
import '../window/desktop_window_chrome.dart';
import '../window/window_place.dart';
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
  StripSection.fax: HomeTab.fax,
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
        if (mounted && widget.shell.currentIndex != tab.index) widget.shell.goBranch(tab.index);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    // The window narrows to the strip only once this screen has arrived: the
    // screen before it (the sign-in) would otherwise be drawn 76 px wide
    // while it slides out.
    if (_arrived) ref.watch(stripWindowProvider);
    // Docking turned off undocks and gives the window its place back, also
    // where the app was not started through main (tests, the integration
    // tests' host).
    ref.watch(windowKeeperProvider);
    ref.watch(faxEndNotifierProvider);
    // A window by default (P87): the strip and the content side by side,
    // nothing folds. Docked to a screen edge only when the person says so.
    final docked = ref.watch(stripDockedProvider);
    // Both are read before the first frame (main.dart); until then, nothing
    // that could switch from a window to a strip.
    if (!ref.watch(dockCapabilitiesProvider).hasValue || !ref.watch(desktopSettingsProvider).hasValue) {
      return ColoredBox(color: context.neo.bg);
    }
    final settings = ref.watch(desktopSettingsProvider).value ?? const DesktopSettings();
    final strip = ref.watch(stripProvider);
    ref.listen(stripProvider, (prev, next) {
      _syncBranch(next);
      // The field filters Team's and Contacts' own lists; leaving one, its
      // list is whole again.
      String within(StripState? s, StripSection section) => s != null && s.section == section ? s.query : '';
      final team = within(next, StripSection.team);
      if (team != within(prev, StripSection.team)) ref.read(teamProvider.notifier).setQuery(team);
      final contacts = within(next, StripSection.contacts);
      if (contacts != within(prev, StripSection.contacts)) ref.read(contactsProvider.notifier).setQuery(contacts);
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
      return _keepDraft(
        ref,
        widget.shell,
        CallSessionHost(
          child: Scaffold(
            backgroundColor: context.neo.bg,
            body: IncomingPopup(call: call),
          ),
        ),
      );
    }
    // Back from the incoming-call window, the window grows a moment after:
    // until it has the height, nothing to draw.
    if (MediaQuery.sizeOf(context).height < popupSize.height * 2) {
      return _keepDraft(ref, widget.shell, ColoredBox(color: context.neo.bg));
    }
    // A window has no strip to fold to: the content is always there.
    final wanted = strip.expanded || !docked;
    final left = !docked || settings.edge == DockEdge.left;
    final showChrome = isDesktopPlatform && !docked;
    final windowWidth = MediaQuery.sizeOf(context).width;
    // The window grows a moment after the column is asked for, and a window
    // just undocked is a moment as narrow as the strip: until it has the
    // room, the strip alone.
    final expanded = wanted && windowWidth >= StripSize.strip + stripColumnMinimum;
    final bar = _Strip(expanded: wanted, docks: docked);
    final column = Column(
      children: [
        if (showChrome) const DesktopWindowBar(),
        Expanded(
          child: _Column(field: _field, shell: widget.shell, docks: docked, left: left),
        ),
      ],
    );
    final children = <Widget>[
      if (expanded) Expanded(child: column),
      if (expanded) VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
      if (expanded) bar else _keepDraft(ref, widget.shell, bar),
    ];
    return DesktopWindowFrame(
      enabled: showChrome,
      child: CallSessionHost(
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
                  child: PrinterHost(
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
        ),
      ),
    );
  }
}

Widget _keepDraft(WidgetRef ref, StatefulNavigationShell shell, Widget foreground) {
  if (ref.read(openFaxDraftsProvider).isEmpty) return foreground;
  return Stack(
    children: [
      foreground,
      Positioned.fill(
        child: Offstage(
          child: ExcludeFocus(
            child: TickerMode(
              enabled: false,
              child: OverflowBox(
                minWidth: StripSize.column.toDouble(),
                maxWidth: StripSize.column.toDouble(),
                minHeight: 720,
                maxHeight: 720,
                child: shell,
              ),
            ),
          ),
        ),
      ),
    ],
  );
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
          if (!docks && defaultTargetPlatform == TargetPlatform.macOS)
            const SizedBox(key: ValueKey('mac-traffic-light-clearance'), height: desktopMacTrafficLightHeight),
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
          // On top, so that nothing moves below the pointer when it comes
          if (call == null) const _WaitingUpdate(),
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
          // Fax has room of its own here, next to Voicemail; a plain SIP
          // account has none (P81).
          if (ref.watch(faxAvailableProvider))
            _StripButton(
              key: const ValueKey('strip-fax'),
              icon: FaxIcons.fax,
              label: l10n.tabsFax,
              count: ref.watch(faxUnreadCountProvider),
              sending: ref.watch(faxSendingProvider),
              selected: on(StripSection.fax),
              onPressed: () => controller.show(StripSection.fax),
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

/// An update that waits (#3228): Restart now installs it. One that did not go
/// through leads to Settings, which says so.
class _WaitingUpdate extends ConsumerWidget {
  const _WaitingUpdate();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final updates = ref.watch(updatesProvider);
    if (updates.failed != null) {
      return _StripButton(
        key: const ValueKey('strip-update-failed'),
        icon: NeoIcons.problem,
        label: l10n.desktopUpdateFailedShort,
        twoLines: true,
        onPressed: () => ref.read(stripProvider.notifier).show(StripSection.settings),
      );
    }
    final ready = updates.ready;
    // A deb or rpm asks for a password: that is for Settings
    if (ready != null && linuxPackages.any((kind) => ready.update.package.name.endsWith('.$kind'))) {
      return const SizedBox.shrink();
    }
    final version = ready?.update.version ?? updates.inPlace;
    if (version == null) return const SizedBox.shrink();
    return Tooltip(
      message: l10n.desktopUpdateReady('$version'),
      child: _StripButton(
        key: const ValueKey('strip-update'),
        icon: NeoIcons.restart,
        label: l10n.desktopUpdateRestart,
        twoLines: true,
        onPressed: () => unawaited(_restart(context, ref)),
      ),
    );
  }

  /// Says why when it cannot be now: a call hides the button, the others do not show here.
  Future<void> _restart(BuildContext context, WidgetRef ref) async {
    final l10n = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    if (await ref.read(updatesProvider.notifier).installNow() != InstallOutcome.notNow || !context.mounted) return;
    final why = ref.read(waitingHangupsProvider).hasPendingHangups
        ? l10n.callHangupNotSent
        : ref.read(faxUploadsProvider) > 0
        ? l10n.desktopUpdateWaitsFax
        : null;
    if (why != null) messenger.showSnackBar(SnackBar(content: Text(why)));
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
    final content = SizedBox(
      height: 56,
      child: Center(
        child: Image.asset(
          dark ? 'assets/logo/mark-on-dark-256.png' : 'assets/logo/mark-on-light-256.png',
          width: 28,
          height: 28,
          filterQuality: FilterQuality.medium,
        ),
      ),
    );
    if (onPressed == null && isDesktopPlatform) {
      return DesktopWindowDragArea(
        child: Semantics(label: 'NeoPBX', image: true, child: content),
      );
    }
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: onPressed == null ? 'NeoPBX' : (expanded ? l10n.desktopStripFold : l10n.desktopStripOpen),
      builder: (context, state) => content,
    );
  }
}

/// A word under an icon of the strip: whole, in every language and at
/// every text size, drawn a little smaller where it would touch the strip's
/// sides ("Einstellungen" at 125 %), never cut.
class _StripLabel extends StatelessWidget {
  const _StripLabel(this.text, {required this.style, this.twoLines = false});

  final String text;

  /// Two lines for words that would shrink too much in one.
  final bool twoLines;
  final TextStyle style;

  /// The room a word has: the strip less 4 px at each side.
  static const width = StripSize.strip - 8.0;

  @override
  Widget build(BuildContext context) => SizedBox(
    width: width,
    child: FittedBox(
      fit: BoxFit.scaleDown,
      child: Text(
        twoLines ? _halved(context) : text,
        maxLines: 2,
        softWrap: false,
        textAlign: TextAlign.center,
        style: style,
      ),
    ),
  );

  String _halved(BuildContext context) {
    final painter = TextPainter(
      text: TextSpan(text: text, style: DefaultTextStyle.of(context).style.merge(style)),
      textDirection: Directionality.of(context),
      textScaler: MediaQuery.textScalerOf(context),
    )..layout();
    final fits = painter.width <= width;
    painter.dispose();
    final spaces = [for (final m in ' '.allMatches(text)) m.start];
    if (fits || spaces.isEmpty) return text;
    int uneven(int at) => (text.length - 2 * at).abs();
    final at = spaces.reduce((a, b) => uneven(a) <= uneven(b) ? a : b);
    return '${text.substring(0, at)}\n${text.substring(at + 1)}';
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
    this.sending,
    this.selected = false,
    this.twoLines = false,
  });

  final IconData icon;
  final String label;
  final bool twoLines;
  final int count;

  /// A fax being sent: how far it is, as a line under the word.
  final FaxItem? sending;
  final bool selected;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final color = selected ? c.ink : c.ink2;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: [
        label,
        if (count > 0) '$count',
        if (sending case final fax?) faxPageText(context.l10n, fax),
      ].join(', '),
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
            _StripLabel(
              label,
              twoLines: twoLines,
              style: NeoText.caption.copyWith(color: color, fontWeight: selected ? FontWeight.w600 : FontWeight.w400),
            ),
            if (sending case final fax?)
              Padding(
                padding: const EdgeInsets.only(top: 4),
                child: SizedBox(
                  key: const ValueKey('strip-fax-sending'),
                  width: 36,
                  child: FaxClock(
                    moves: fax.pace.moves,
                    builder: (context, now) => FaxMeter(
                      key: ValueKey('fax-meter-${fax.id}'),
                      share: faxShare(fax, nowMs: now) ?? 0,
                      line: fax.attempts,
                    ),
                  ),
                ),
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
            _StripLabel(first, style: NeoText.caption.copyWith(color: context.neo.ink)),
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
      _ when call.waitsForConnection => l10n.callEmergencyWaiting('${call.emergencyWait!.left.inSeconds}'),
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
              semanticLabel: [call.party.name, word, if (call.signInAfterCall) l10n.signInSessionAfterCall].join(', '),
              builder: (context, state) => Column(
                children: [
                  PersonAvatar(name: call.party.name, number: call.party.number, diameter: 38, ringing: ringing),
                  const SizedBox(height: 4),
                  Text(
                    word,
                    textAlign: TextAlign.center,
                    style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                  ),
                  // The session ended during the call: the whole sentence is
                  // in the call window and the label.
                  if (call.signInAfterCall)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s1),
                      child: Text(
                        l10n.settingsSignInAgain,
                        key: const ValueKey('strip-sign-in-after-call'),
                        textAlign: TextAlign.center,
                        style: NeoText.caption.copyWith(color: c.amber),
                      ),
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

  /// Under the field: the section, or what is typed. Team is filtered in
  /// its own list, with a typed number offered to call above it; elsewhere
  /// the people and numbers that match.
  Widget _content(WidgetRef ref, StripState strip) {
    if (strip.query.isEmpty) return shell;
    final StripState(:query, :pasted) = strip;
    if (!_filtersInPlace(strip.section) ||
        _numbersIn(query, pasted: pasted, country: ref.watch(systemCountryProvider).value).length > 1) {
      return _keepDraft(ref, shell, _Results(query: query, pasted: pasted));
    }
    final number = _numberIn(query, pasted: pasted, country: ref.watch(systemCountryProvider).value);
    if (number == null || number.isEmpty) return shell;
    return Column(
      children: [
        _CallNumber(number: number),
        Expanded(child: shell),
      ],
    );
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final strip = ref.watch(stripProvider);
    final call = ref.watch(currentCallProvider).value;
    final source = ref.watch(callStateSourceProvider);
    final callView = call == null ? null : CallView(state: call, actions: source.actions);
    // A fax being sent stays in sight outside the Fax section, as on a phone
    final sending = strip.section == StripSection.fax && strip.query.isEmpty
        ? null
        : FaxSendingStrip(
            onOpen: (fax) {
              // The strip keeps which section is open, the address which fax
              ref.read(stripProvider.notifier).show(StripSection.fax);
              context.go(faxLocation(fax));
            },
          );
    return LayoutBuilder(
      builder: (context, box) {
        final wide = box.maxWidth >= StripSize.split;
        Widget body;
        if (strip.section == StripSection.settings) {
          final controller = ref.read(stripProvider.notifier);
          body = _keepDraft(ref, shell, SettingsScreen(onClose: docks ? controller.fold : controller.dial));
        } else if (!wide || callView == null || strip.section != StripSection.call) {
          // Narrow, the section or the call; wide, the section's own screen
          // puts its list and the chosen item side by side.
          if (callView != null && strip.section == StripSection.call && strip.query.isEmpty) {
            // The call's own ground: the tint and the lime line the strip
            // shows it with.
            body = _keepDraft(
              ref,
              shell,
              DecoratedBox(
                decoration: BoxDecoration(
                  color: context.neo.tint,
                  border: Border(top: BorderSide(color: context.neo.lime, width: 2)),
                ),
                child: callView,
              ),
            );
          } else {
            body = Column(
              children: [
                _Head(field: field, docks: docks, left: left, section: strip.section),
                const PhoneProblemRow(),
                const ForwardRows(),
                ?sending,
                Expanded(child: _content(ref, strip)),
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
                    _Head(field: field, docks: docks, left: left, section: strip.section),
                    const PhoneProblemRow(),
                    const ForwardRows(),
                    ?sending,
                    Expanded(child: _content(ref, strip)),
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
/// the name's first match or the number; Esc folds.
class _Head extends ConsumerWidget {
  const _Head({required this.field, required this.docks, required this.left, required this.section});

  final TextEditingController field;
  final bool docks;
  final bool left;
  final StripSection section;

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
        padding: EdgeInsets.fromLTRB(
          left && fold != null ? NeoSpace.s2 : NeoSpace.s3,
          docks ? NeoSpace.s3 : NeoSpace.s1,
          !left && fold != null ? NeoSpace.s2 : NeoSpace.s3,
          NeoSpace.s3,
        ),
        child: Row(
          children: [
            if (left && fold != null) fold,
            Expanded(
              child: NeoTextField(
                fieldKey: const ValueKey('strip-field'),
                label: _fieldLabel(l10n, section),
                hint: _fieldLabel(l10n, section),
                icon: NeoIcons.search,
                controller: field,
                autofocus: true,
                textInputAction: TextInputAction.go,
                pastedLines: (text) => onOneLine(text, country: ref.read(systemCountryProvider).value),
                onChanged: controller.type,
                onSubmitted: (text) => unawaited(_callFirst(ref, text, section)),
              ),
            ),
            if (!left && fold != null) fold,
          ],
        ),
      ),
    );
  }
}

/// Sections that the field filters in their own list instead of showing
/// matches: one search field per screen.
bool _filtersInPlace(StripSection section) => section == StripSection.team || section == StripSection.contacts;

/// The column's one search field says what it searches.
String _fieldLabel(AppLocalizations l10n, StripSection section) => switch (section) {
  StripSection.team => l10n.teamSearch,
  StripSection.contacts => l10n.contactsSearch,
  _ => l10n.desktopStripSearch,
};

/// A typed number above a filtered list: one click calls it.
class _CallNumber extends ConsumerWidget {
  const _CallNumber({required this.number});

  final String number;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    return NeoRow(
      key: const ValueKey('strip-call-number'),
      leading: const Icon(NeoIcons.call),
      title: formatNumber(number),
      subtitle: l10n.call,
      onPressed: () => unawaited(ref.read(callStarterProvider).call(number)),
    );
  }
}

/// The numbers in the field's text, several to pick from. One that was typed is
/// called as typed, such as 0, *8 or *67 before a number; a pasted text is read
/// for the numbers in it.
List<Pasted> _numbersIn(String text, {required bool pasted, required String? country}) {
  if (isNameQuery(text) || (pasted && !_oneKey.hasMatch(text))) return pastedNumbers(text, country: country);
  final typed = dialDigits(text);
  return [if (typed.isNotEmpty && typed != '+') (number: typed, fax: false)];
}

/// The one number in the field's text.
String? _numberIn(String text, {required bool pasted, required String? country}) {
  final found = _numbersIn(text, pasted: pasted, country: country);
  return found.length == 1 ? found.single.number : null;
}

/// What is left of a pasted text the person cut down to a digit, or a code of one (*8).
final _oneKey = RegExp(r'^\s*[*#]?\d\s*$');

/// Enter in the field: the number, or a name's first match. Without a letter
/// it is never somebody who only matches, so 112 never reaches the extension
/// 1120.
Future<void> _callFirst(WidgetRef ref, String text, StripSection section) async {
  final query = text.trim();
  if (query.isEmpty) return;
  final found = _numbersIn(
    query,
    pasted: ref.read(stripProvider).pasted,
    country: ref.read(systemCountryProvider).value,
  );
  // Several numbers: the person picks one
  if (found.length > 1) return;
  final inText = found.firstOrNull?.number;
  final String? number;
  if (!isNameQuery(query)) {
    number = inText;
  } else if (section == StripSection.team) {
    // The first colleague the list shows, or the number in the text.
    final first = ref.read(teamProvider).value?.filteredColleagues.firstOrNull;
    number = first?.number ?? inText;
  } else if (section == StripSection.contacts) {
    // The first contact the list shows, or the number in the text.
    final first = ref.read(contactsProvider).value?.activeList.firstOrNull;
    number = first?.primaryCallableNumber?.number ?? inText;
  } else {
    final matches = await ref.read(stripMatchesProvider(query).future);
    number = matches.isNotEmpty ? matches.first.number : inText;
  }
  if (number == null || number.isEmpty) return;
  ref.read(stripProvider.notifier).type('');
  ref.read(dialProvider.notifier).clear();
  await ref.read(callStarterProvider).call(number);
}

/// People and numbers for what is typed, best first.
final stripMatchesProvider = FutureProvider.family<List<DialContact>, String>((ref, query) async {
  final repo = ref.watch(dialContactsProvider);
  final country = ref.watch(systemCountryProvider).value;
  return rankMatches(query, await repo.candidates(query), limit: 8, country: country);
});

class _Results extends ConsumerWidget {
  const _Results({required this.query, required this.pasted});

  final String query;
  final bool pasted;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final matches = ref.watch(stripMatchesProvider(query)).value ?? const <DialContact>[];
    final several = _numbersIn(query, pasted: pasted, country: ref.watch(systemCountryProvider).value);
    final number = _numberIn(query, pasted: pasted, country: ref.watch(systemCountryProvider).value);
    final name = isNameQuery(query);
    Widget row(
      String name,
      String sub,
      String call, {
      required bool first,
      PresenceKind? presence,
      bool person = true,
      IconData icon = NeoIcons.call,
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
          : Icon(icon),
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
    final country = ref.watch(systemCountryProvider).value;
    final offered = number != null && !matches.any((m) => sameNumber(m.number, number, country: country));
    // A number is what Enter calls, so it stands above the matches.
    final numberFirst = offered && (matches.isEmpty || !name);
    final numberRow = offered ? row(formatNumber(number), l10n.call, number, first: numberFirst, person: false) : null;
    if (several.length > 1) {
      return ListView(
        key: const ValueKey('strip-results'),
        children: [
          for (final n in several)
            row(
              formatNumber(n.number),
              n.fax ? l10n.contactKindFax : l10n.call,
              n.number,
              first: false,
              person: false,
              icon: n.fax ? FaxIcons.fax : NeoIcons.call,
            ),
        ],
      );
    }
    return ListView(
      key: const ValueKey('strip-results'),
      children: [
        if (numberFirst) ?numberRow,
        for (final (i, m) in matches.indexed)
          row(
            m.name,
            [
              if (m.presence case final kind?) presenceKindLabel(l10n, kind),
              m.extension ?? formatNumber(m.number),
            ].join(', '),
            m.number,
            first: i == 0 && !numberFirst && (name || number != null),
            presence: m.presence,
          ),
        if (!numberFirst) ?numberRow,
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
      // A layer over other programs: one quiet surface with a hairline.
      decoration: BoxDecoration(
        color: c.raised,
        border: Border.all(color: c.lineStrong),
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
                  // A number is whole, smaller where the room ends, never cut.
                  if (party.name.isEmpty)
                    _WholeNumber(number ?? '', NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600))
                  else
                    Text(
                      party.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                    ),
                  if (number != null && party.name.isNotEmpty)
                    _WholeNumber(number, NeoText.body.copyWith(color: c.ink2)),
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

/// A phone number on one line, drawn smaller where the room ends.
class _WholeNumber extends StatelessWidget {
  const _WholeNumber(this.number, this.style);

  final String number;
  final TextStyle style;

  @override
  Widget build(BuildContext context) => FittedBox(
    fit: BoxFit.scaleDown,
    alignment: AlignmentDirectional.centerStart,
    child: Text(number, maxLines: 1, softWrap: false, style: style, textDirection: TextDirection.ltr),
  );
}
