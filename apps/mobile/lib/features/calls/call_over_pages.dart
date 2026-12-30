import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/router.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/strip/strip_shell.dart';
import '../desktop/strip/strip_state.dart';
import '../desktop/window/desktop_window_chrome.dart';
import '../shell/home_shell.dart';
import 'call_providers.dart';
import 'call_screens.dart';
import 'call_state.dart';

/// Brings a call to the front while a page, a sheet or a dialog covers the
/// app's frame, which shows calls itself: as a page above all of them. After
/// the call the person is back where they were, with what they had typed.
///
/// Sits above the app's navigator, so that no page in it can hide it.
class CallOverPages extends ConsumerStatefulWidget {
  const CallOverPages({required this.child, super.key});

  final Widget child;

  @override
  ConsumerState<CallOverPages> createState() => _CallOverPagesState();
}

class _CallOverPagesState extends ConsumerState<CallOverPages> {
  late final GoRouterDelegate _pages;
  Route<void>? _route;

  @override
  void initState() {
    super.initState();
    _pages = ref.read(routerProvider).routerDelegate..addListener(_moved);
  }

  @override
  void dispose() {
    _pages.removeListener(_moved);
    super.dispose();
  }

  void _moved() => WidgetsBinding.instance.addPostFrameCallback((_) {
    if (mounted) setState(() {});
  });

  /// Whether a page lies over the app's frame. While the app starts there is
  /// neither: the frame comes with the call.
  bool get _covered {
    final pages = _pages.currentConfiguration;
    if (pages.isEmpty || pages.uri.path == '/') return false;
    return pages.matches.length > 1 || pages.matches.first is! ShellRouteMatch;
  }

  void _bring() {
    final navigator = _pages.navigatorKey.currentState;
    if (navigator == null || (_route?.isCurrent ?? false)) return;
    Route<dynamic>? top;
    navigator.popUntil((route) {
      top = route;
      return true;
    });
    // A sheet or a dialog covers the frame too, and is no page of the router
    if (!_covered && (top?.isFirst ?? true)) return;
    _drop();
    ref.read(callBrowsingProvider.notifier).set(false);
    final route = PageRouteBuilder<void>(
      transitionDuration: Duration.zero,
      reverseTransitionDuration: Duration.zero,
      pageBuilder: (context, _, _) => _CallPage(onLeft: () => ref.read(callBrowsingProvider.notifier).set(true)),
    );
    setState(() => _route = route);
    unawaited(
      navigator.push(route).then((_) {
        if (mounted && identical(_route, route)) setState(() => _route = null);
      }),
    );
  }

  void _drop() {
    final route = _route;
    if (route == null) return;
    setState(() => _route = null);
    if (route.isActive) route.navigator?.removeRoute(route);
  }

  /// What brings a call to the front: that it begins, that it is answered,
  /// also from the notification, that a second one rings, and the question
  /// beside an emergency call.
  static (bool, bool, bool, bool) _step(CallViewState? call) =>
      (call != null, call?.phase == CallPhase.incoming, call?.waiting != null, call?.asksBesideEmergency ?? false);

  @override
  Widget build(BuildContext context) {
    ref.listen(currentCallProvider.select((c) => _step(c.value)), (prev, next) {
      final (up, rings, waits, asks) = next;
      if (!up) return _drop();
      final (wasUp, rang, waited, asked) = prev ?? (false, false, false, false);
      if (asks && !asked) ref.read(callBrowsingProvider.notifier).set(false);
      if (!wasUp || (rang && !rings) || (waits && !waited) || (asks && !asked)) _bring();
    });
    final call = ref.watch(currentCallProvider).value;
    // A computer's window has its title bar here, and the call in its strip
    final strip = call != null && _route == null && _covered && !isDesktopPlatform;
    final media = MediaQuery.of(context);
    return Column(
      children: [
        if (strip)
          Material(
            color: context.neo.bg,
            child: SafeArea(
              bottom: false,
              child: ReturnToCallStrip(
                name: call.party.name,
                time: formatClock(call.elapsed),
                label: context.l10n.backToCall,
                onPressed: _bring,
              ),
            ),
          ),
        Expanded(
          key: const ValueKey('pages'),
          child: MediaQuery(data: strip ? media.removePadding(removeTop: true) : media, child: widget.child),
        ),
      ],
    );
  }
}

class _CallPage extends ConsumerWidget {
  const _CallPage({required this.onLeft});

  /// The person went back to the page below; the call goes on.
  final VoidCallback onLeft;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final call = ref.watch(currentCallProvider).value;
    final small = isDesktopPlatform && ref.watch(stripProvider).popup;
    final page = Scaffold(
      backgroundColor: context.neo.bg,
      body: call == null
          ? null
          : small
          ? IncomingPopup(call: call)
          : SafeArea(
              child: Column(
                children: [
                  Align(
                    alignment: AlignmentDirectional.centerStart,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3),
                      child: NeoIconButton(
                        icon: NeoIcons.down,
                        label: context.l10n.commonBack,
                        onPressed: () => Navigator.of(context).pop(),
                      ),
                    ),
                  ),
                  Expanded(
                    child: CallView(state: call, actions: ref.watch(callStateSourceProvider).actions),
                  ),
                ],
              ),
            ),
    );
    return PopScope<void>(
      onPopInvokedWithResult: (left, _) {
        if (left) onLeft();
      },
      child: small ? page : DesktopWindowPage(child: page),
    );
  }
}
