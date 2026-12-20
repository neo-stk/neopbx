import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/app_security.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/strip/strip_state.dart';
import '../desktop/window/desktop_window_chrome.dart';
import 'app_lock_guard.dart';
import 'settings_providers.dart';

/// Wraps the whole app: covers app content while inactive/backgrounded whenever
/// app-switcher protection is active (any signed-in phone system, an open
/// sign-in step, or biometric app lock), and locks behind the system
/// biometric/passcode prompt on cold launch or after the configured timeout
/// when app lock is on. Shares its lock state with [AppLockGuard] so refresh
/// token use is guarded by the same timeout.
class AppLockGate extends ConsumerStatefulWidget {
  const AppLockGate({required this.child, super.key});

  final Widget child;

  @override
  ConsumerState<AppLockGate> createState() => _AppLockGateState();
}

class _AppLockGateState extends ConsumerState<AppLockGate> with WidgetsBindingObserver {
  bool _initialChecked = false;
  (bool, bool)? _lastShieldState;
  int _bgGeneration = 0;
  AppLockGuard? _guard;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final guard = ref.read(appLockGuardProvider);
    if (!identical(_guard, guard)) {
      _guard?.removeListener(_onGuardChanged);
      _guard = guard;
      guard.addListener(_onGuardChanged);
    }
    guard.setLocalizedReason(context.l10n.settingsAppLockedReason);
  }

  void _onGuardChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    _guard?.removeListener(_onGuardChanged);
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  Future<bool> didPopRoute() async {
    final guard = ref.read(appLockGuardProvider);
    return !_initialChecked || guard.isLocked || guard.isCovered;
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // On a computer a window without the focus is on screen: not leaving the
    // app. Minimised or hidden (paused, hidden) still counts.
    if (isDesktopPlatform && state == AppLifecycleState.inactive) return;
    final guard = ref.read(appLockGuardProvider);
    final settings = ref.read(appLockSettingsProvider).value;
    final lockEnabled = settings?.enabled ?? false;
    final protectSwitcher = ref.read(appSwitcherProtectedProvider);
    final inSettingsAuth = ref.read(appLockSettingsProvider.notifier).inAppAuthInProgress;

    if (!lockEnabled) {
      if (!protectSwitcher) {
        guard.markDisabled();
        return;
      }
      switch (state) {
        case AppLifecycleState.inactive:
        case AppLifecycleState.hidden:
        case AppLifecycleState.paused:
          if (inSettingsAuth && state == AppLifecycleState.inactive) return;
          guard.setCovered(true);
        case AppLifecycleState.detached:
          break;
        case AppLifecycleState.resumed:
          guard.markDisabled();
      }
      return;
    }

    final wallNow = ref.read(settingsClockProvider)();
    final monoNow = ref.read(monotonicClockProvider)();

    switch (state) {
      case AppLifecycleState.inactive:
      case AppLifecycleState.hidden:
      case AppLifecycleState.paused:
        if (guard.isPrompting || inSettingsAuth) {
          if (state != AppLifecycleState.inactive) {
            guard.setCovered(true);
          }
          return;
        }
        FocusManager.instance.primaryFocus?.unfocus();
        final firstBg = guard.markBackgrounded(wallNow: wallNow, monoNow: monoNow);
        if (firstBg) {
          final token = ++_bgGeneration;
          unawaited(
            ref.read(appSwitcherShieldProvider).elapsedRealtimeMs().then((ms) {
              if (mounted && _bgGeneration == token) {
                guard.updateBackgroundBootMs(ms);
              }
            }),
          );
        }
      case AppLifecycleState.detached:
        break;
      case AppLifecycleState.resumed:
        final token = ++_bgGeneration;
        final bgWall = guard.backgroundedWall;
        final bgMono = guard.backgroundedMono;
        final bgBoot = guard.backgroundedBootMs;
        guard.clearBackgroundTimestamps();

        final immediateLock =
            guard.isLocked ||
            guard.hasTimedOut(settings: settings!, wallNow: wallNow, monoNow: monoNow, bgWall: bgWall, bgMono: bgMono);

        if (immediateLock || bgBoot == null) {
          if (immediateLock) FocusManager.instance.primaryFocus?.unfocus();
          guard.setLockState(locked: immediateLock, covered: false);
          if (immediateLock) {
            unawaited(_authenticate());
          }
          return;
        }

        // Verify monotonic boot uptime (which ticks across deep sleep) before
        // uncovering the screen when wall time appears within the timeout.
        unawaited(_verifyBootElapsedAndUncover(token: token, bgBootMs: bgBoot, settings: settings));
    }
  }

  Future<void> _verifyBootElapsedAndUncover({
    required int token,
    required int bgBootMs,
    required AppLockSettings settings,
  }) async {
    final guard = ref.read(appLockGuardProvider);
    final bootNow = await ref.read(appSwitcherShieldProvider).elapsedRealtimeMs();
    if (!mounted || _bgGeneration != token) return;
    final timeout = Duration(seconds: settings.timeoutSeconds);
    final bootLock = bootNow == null || bootNow < bgBootMs || Duration(milliseconds: bootNow - bgBootMs) >= timeout;
    final shouldLock = guard.isLocked || bootLock;
    if (shouldLock) FocusManager.instance.primaryFocus?.unfocus();
    guard.setLockState(locked: shouldLock, covered: false);
    if (shouldLock) {
      unawaited(_authenticate());
    }
  }

  Future<void> _authenticate() async {
    if (!mounted) return;
    final guard = ref.read(appLockGuardProvider);
    if (guard.isPrompting) return;
    await guard.authenticate(localizedReason: context.l10n.settingsAppLockedReason);
  }

  @override
  Widget build(BuildContext context) {
    final guard = ref.read(appLockGuardProvider);
    final asyncSettings = ref.watch(appLockSettingsProvider);
    final settings = asyncSettings.value;
    final lockEnabled = settings?.enabled ?? false;
    final protectSwitcher = ref.watch(appSwitcherProtectedProvider);
    final shieldState = (protectSwitcher, lockEnabled);
    if (_lastShieldState != shieldState) {
      _lastShieldState = shieldState;
      unawaited(ref.read(appSwitcherShieldProvider).setProtected(protectSwitcher, blockScreenshots: lockEnabled));
    }
    if (!_initialChecked) {
      if (settings != null) {
        _initialChecked = true;
        guard.markInitialChecked(enabled: settings.enabled, hasError: false);
        if (settings.enabled) {
          FocusManager.instance.primaryFocus?.unfocus();
          WidgetsBinding.instance.addPostFrameCallback((_) => unawaited(_authenticate()));
        }
      } else if (asyncSettings.hasError) {
        // Fail closed if preferences cannot be read.
        _initialChecked = true;
        guard.markInitialChecked(enabled: false, hasError: true);
        FocusManager.instance.primaryFocus?.unfocus();
        WidgetsBinding.instance.addPostFrameCallback((_) => unawaited(_authenticate()));
      }
    } else if (settings != null && !settings.enabled) {
      if (!protectSwitcher) {
        guard.markDisabled(notify: false);
      } else if (guard.isLocked) {
        guard.clearBackgroundTimestamps();
        guard.setLockState(locked: false, covered: guard.isCovered, notify: false);
      }
    }

    final showCover = !_initialChecked || guard.isCovered;
    final blocked = showCover || guard.isLocked;

    return Stack(
      children: [
        ExcludeSemantics(
          excluding: blocked,
          child: ExcludeFocus(
            excluding: blocked,
            child: IgnorePointer(ignoring: blocked, child: widget.child),
          ),
        ),
        if (showCover) const Positioned.fill(child: _AppSwitcherCover()),
        if (guard.isLocked && !showCover) Positioned.fill(child: _LockedOverlay(onUnlock: _authenticate)),
      ],
    );
  }
}

/// Solid Quiet cover drawn when the app enters the app switcher so private
/// call, chat and account details never appear in OS previews.
class _AppSwitcherCover extends StatelessWidget {
  const _AppSwitcherCover();

  @override
  Widget build(BuildContext context) => ColoredBox(
    key: const Key('app-switcher-cover'),
    color: context.neo.bg,
    child: const Center(child: NeoLogo(semanticLabel: 'NeoPBX', height: 34)),
  );
}

class _LockedOverlay extends ConsumerWidget {
  const _LockedOverlay({required this.onUnlock});

  final VoidCallback onUnlock;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final c = context.neo;
    final showChrome = isDesktopPlatform && !ref.watch(stripDockedProvider);
    final body = Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s5, vertical: NeoSpace.s6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const StateMark(icon: NeoIcons.lock),
            const SizedBox(height: NeoSpace.s4),
            Semantics(
              header: true,
              child: Text(
                l10n.settingsAppLockedTitle,
                textAlign: TextAlign.center,
                style: NeoText.pageTitle.copyWith(color: c.ink),
              ),
            ),
            const SizedBox(height: NeoSpace.s3),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 280),
              child: Text(
                l10n.settingsAppLockedReason,
                textAlign: TextAlign.center,
                style: NeoText.body.copyWith(color: c.ink2),
              ),
            ),
            const SizedBox(height: NeoSpace.s5),
            NeoButton(label: l10n.settingsAppUnlock, kind: NeoButtonKind.primary, onPressed: onUnlock),
          ],
        ),
      ),
    );
    return DesktopWindowFrame(
      enabled: showChrome,
      child: Material(
        key: const Key('app-lock-screen'),
        color: c.bg,
        child: SafeArea(
          child: showChrome
              ? Column(
                  children: [
                    const DesktopWindowBar(),
                    Expanded(child: body),
                  ],
                )
              : body,
        ),
      ),
    );
  }
}
