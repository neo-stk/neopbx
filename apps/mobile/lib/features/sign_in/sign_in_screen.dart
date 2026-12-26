import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/app_session.dart';
import '../../core/api/server_address.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/policy.dart';
import '../desktop/strip/strip_state.dart';
import '../desktop/window/desktop_window_chrome.dart';
import '../shell/home_shell.dart';
import 'sign_in_controller.dart';

/// Adding a phone system and signing in to it: discovery first, then only the
/// methods the phone system offers, plus QR code, deep link, and setup file
/// enrolment.
class SignInScreen extends ConsumerStatefulWidget {
  const SignInScreen({super.key, this.systemId});

  /// Sign in again to this phone system; null adds a new one.
  final String? systemId;

  @override
  ConsumerState<SignInScreen> createState() => _SignInScreenState();
}

class _SignInScreenState extends ConsumerState<SignInScreen> {
  final _address = TextEditingController();
  final _username = TextEditingController();
  final _password = TextEditingController();
  final _code = TextEditingController();
  final _newPassword = TextEditingController();
  final _repeatPassword = TextEditingController();
  SignInActiveCountNotifier? _signInActive;

  @override
  void initState() {
    super.initState();
    final active = ref.read(signInActiveCountProvider.notifier);
    _signInActive = active;
    Future.microtask(active.enter);
    Future.microtask(() {
      if (!mounted) return;
      final pendingLink = ref.read(pendingEnrolmentLinkProvider.notifier).take();
      if (pendingLink != null) {
        unawaited(ref.read(signInProvider.notifier).offerEnrolmentLink(pendingLink));
        return;
      }
      final id = widget.systemId;
      if (id != null) {
        unawaited(ref.read(signInProvider.notifier).resume(id));
        return;
      }
      unawaited(_resumeOrPreset());
    });
  }

  /// An invitation setup the app was closed in goes on first (#835).
  Future<void> _resumeOrPreset() async {
    final resumed = await ref.read(signInProvider.notifier).resumeUnfinishedSetup();
    if (!resumed && mounted && isDesktopPlatform) await _usePresetServer();
  }

  /// The preset server (the policy file, or `--server=`): on the first
  /// start the app checks it and goes on without asking.
  Future<void> _usePresetServer() async {
    final systems = await ref.read(phoneSystemsProvider.future);
    if (systems.systems.isNotEmpty) return;
    final preset = await ref.read(presetServerProvider.future);
    if (preset == null || !mounted || _address.text.isNotEmpty) return;
    if (ref.read(signInProvider).step != SignInStep.address) return;
    _address.text = preset.server;
    // Said only for the administrator's file: a flag of the start can come
    // from anyone who started the app.
    if (preset.source == PresetSource.policy) {
      setState(
        () => _preset = Uri.tryParse(preset.server.contains('://') ? preset.server : 'https://${preset.server}'),
      );
    }
    await ref.read(signInProvider.notifier).checkAddress(preset.server);
  }

  /// The administrator's server, said before and while the password and
  /// the second factor are asked for it.
  Uri? _preset;

  /// Whether [address] is the administrator's server.
  bool _isPreset(ServerAddress? address) {
    final preset = _preset;
    return preset != null && address != null && address.uri.host == preset.host && address.uri.port == preset.port;
  }

  @override
  void dispose() {
    final active = _signInActive;
    if (active != null) Future.microtask(active.leave);
    _address.dispose();
    _username.dispose();
    _password.dispose();
    _code.dispose();
    _newPassword.dispose();
    _repeatPassword.dispose();
    super.dispose();
  }

  String? _problem(AppLocalizations l10n, SignInState s) => switch (s.problem) {
    null => null,
    SignInProblem.addressEmpty => l10n.addErrorEmpty,
    SignInProblem.addressInvalid => l10n.addErrorInvalid,
    SignInProblem.plainHttp => l10n.addErrorHttp,
    SignInProblem.notNeoPbx => l10n.addErrorNotNeopbx,
    SignInProblem.serverTooOld => l10n.addErrorServerTooOld,
    SignInProblem.appTooOld => l10n.addErrorAppTooOld,
    SignInProblem.network => l10n.addErrorNetwork,
    SignInProblem.certificate => certificateText(l10n, s.certificate),
    SignInProblem.refused => s.serverMessage.isEmpty ? l10n.signInErrorUnknown : s.serverMessage,
    SignInProblem.mustEnrol => l10n.signInMustEnrol,
    SignInProblem.passkeyNoCredential => isDesktopPlatform ? l10n.desktopPasskeyNone : l10n.signInPasskeyNone,
    SignInProblem.passkeyFailed => l10n.signInPasskeyFailed,
    SignInProblem.providerUnsupported => l10n.signInProviderUnsupported(s.problemProvider),
    SignInProblem.providerFailed => l10n.signInProviderFailed(s.problemProvider),
    SignInProblem.enrolInvalid => l10n.signInEnrolInvalid,
    SignInProblem.enrolExpired => l10n.signInEnrolExpired,
    SignInProblem.inviteInvalid => l10n.signInInviteInvalid,
    SignInProblem.inviteNeedsBrowser => l10n.signInInviteNeedsBrowser,
    SignInProblem.passwordMismatch => l10n.signInSetupPasswordMismatch,
    SignInProblem.cameraDenied => l10n.signInEnrolCameraDenied,
    SignInProblem.cameraUnavailable => l10n.signInEnrolCameraUnavailable,
    SignInProblem.noKeyring => l10n.signInNoKeyring,
    SignInProblem.unknown => l10n.signInErrorUnknown,
  };

  bool _isEnrolNotice(SignInProblem? problem) => switch (problem) {
    SignInProblem.enrolInvalid ||
    SignInProblem.enrolExpired ||
    SignInProblem.inviteInvalid ||
    SignInProblem.cameraDenied ||
    SignInProblem.cameraUnavailable => true,
    _ => false,
  };

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final s = ref.watch(signInProvider);
    final flow = ref.read(signInProvider.notifier);
    final hasSystems = (ref.watch(phoneSystemsProvider).value?.systems ?? const []).isNotEmpty;
    ref.listen(pendingEnrolmentLinkProvider, (_, next) {
      if (next != null) {
        final taken = ref.read(pendingEnrolmentLinkProvider.notifier).take();
        if (taken != null) unawaited(flow.offerEnrolmentLink(taken));
      }
    });
    ref.listen(signInProvider.select((s) => s.step), (prev, step) {
      if (prev == SignInStep.password && step != SignInStep.password) _password.clear();
      if (prev == SignInStep.secondFactor && step != SignInStep.secondFactor) _code.clear();
      if (prev == SignInStep.setupSignIn && step != SignInStep.setupSignIn) {
        _newPassword.clear();
        _repeatPassword.clear();
      }
      if (step == SignInStep.done && context.mounted) {
        FocusManager.instance.primaryFocus?.unfocus();
        context.go('/dial');
      }
    });
    if (_username.text.isEmpty && s.username.isNotEmpty) _username.text = s.username;
    final problem = _problem(l10n, s);
    final signedOutNotice = s.signedOutReason == AppSignOutReason.none
        ? null
        : phoneSystemSignedOutReason(l10n, s.signedOutReason);

    final presetHost = serverHostText(_preset?.toString());
    Widget presetLine() => Padding(
      padding: const EdgeInsets.only(top: NeoSpace.s3),
      child: Text(
        l10n.signInPresetServer(presetHost!),
        key: const ValueKey('preset-server'),
        style: NeoText.body.copyWith(color: context.neo.ink2),
      ),
    );

    final List<Widget> body;
    switch (s.step) {
      case SignInStep.address || SignInStep.done:
        final showEnrolBox = problem != null && _isEnrolNotice(s.problem);
        // A computer has no camera pointed at the setup code, which is on
        // its own screen: the address comes first there, the setup file
        // after it.
        final scan = !isDesktopPlatform;
        final setupFile = NeoButton(
          label: l10n.signInImportFile,
          expand: true,
          height: 48,
          onPressed: s.busy ? null : flow.importSetupFile,
        );
        body = [
          PageTitle(l10n.systemsAdd),
          if (presetHost != null) presetLine(),
          const SizedBox(height: NeoSpace.s5),
          if (scan) ...[
            NeoButton(
              label: l10n.signInScanQr,
              icon: NeoIcons.qrCode,
              kind: NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : flow.scanQrCode,
            ),
            if (showEnrolBox) ...[
              const SizedBox(height: NeoSpace.s3),
              NoticeBox(text: problem, icon: NeoIcons.problem),
            ],
            const SizedBox(height: NeoSpace.s2),
            setupFile,
            const SizedBox(height: NeoSpace.s5),
            const Hairline(),
            const SizedBox(height: NeoSpace.s4),
          ],
          Text(l10n.addText, style: NeoText.body.copyWith(color: context.neo.ink2)),
          const SizedBox(height: NeoSpace.s4),
          NeoTextField(
            fieldKey: const ValueKey('address'),
            label: l10n.addAddress,
            hint: 'pbx.example.com',
            icon: NeoIcons.system,
            controller: _address,
            keyboardType: TextInputType.url,
            textInputAction: TextInputAction.go,
            textDirection: TextDirection.ltr,
            autofillHints: const [AutofillHints.url],
            enabled: !s.busy,
            errorText: showEnrolBox ? null : problem,
            onSubmitted: flow.checkAddress,
          ),
          const SizedBox(height: NeoSpace.s4),
          NeoButton(
            label: s.busy ? l10n.addChecking : l10n.commonContinue,
            kind: scan ? NeoButtonKind.text : NeoButtonKind.primary,
            expand: true,
            height: 48,
            onPressed: s.busy ? null : () => flow.checkAddress(_address.text),
          ),
          if (!scan) ...[
            const SizedBox(height: NeoSpace.s5),
            const Hairline(),
            const SizedBox(height: NeoSpace.s4),
            if (showEnrolBox) ...[
              NoticeBox(text: problem, icon: NeoIcons.problem),
              const SizedBox(height: NeoSpace.s3),
            ],
            setupFile,
          ],
        ];
      case SignInStep.enrolConfirm when s.pendingEnrolment?.isInvitation ?? false:
        final invite = s.invitation;
        final serverDisplay = s.pendingEnrolment?.server.display ?? '';
        final canSetUp = invite?.anyMethod ?? false;
        body = [
          PageTitle(l10n.signInInviteTitle),
          const SizedBox(height: NeoSpace.s4),
          if (invite != null)
            NoticeBox(
              key: const ValueKey('invite-account'),
              text: l10n.signInInviteAccount(invite.displayName, invite.username),
              icon: NeoIcons.person,
            ),
          const SizedBox(height: NeoSpace.s3),
          NoticeBox(text: l10n.signInEnrolServer(serverDisplay), icon: NeoIcons.system),
          if (s.existingEnrolAccount.isNotEmpty) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(
              text: (isDesktopPlatform
                  ? l10n.desktopEnrolReplaceNote(s.existingEnrolAccount)
                  : l10n.signInEnrolReplaceNote(s.existingEnrolAccount)),
              icon: NeoIcons.about,
            ),
          ],
          const SizedBox(height: NeoSpace.s3),
          Text(
            canSetUp ? l10n.signInInviteNote : l10n.signInInviteNeedsBrowser,
            style: NeoText.body.copyWith(color: context.neo.ink2),
          ),
          if (problem != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(text: problem, icon: NeoIcons.problem),
          ],
          const SizedBox(height: NeoSpace.s5),
          if (canSetUp)
            NeoButton(
              label: l10n.commonContinue,
              kind: NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : flow.confirmEnrolment,
            ),
          const SizedBox(height: NeoSpace.s2),
          Center(
            child: NeoTextButton(label: l10n.cancel, onPressed: s.busy ? null : flow.cancelEnrolment),
          ),
        ];
      case SignInStep.setupSignIn:
        final invite = s.invitation;
        body = [
          PageTitle(l10n.signInSetupTitle),
          const SizedBox(height: NeoSpace.s3),
          if (invite != null) ...[
            NoticeBox(text: l10n.signInInviteAccount(invite.displayName, invite.username), icon: NeoIcons.person),
            const SizedBox(height: NeoSpace.s3),
          ],
          if (!s.setupDone) ...[
            Text(l10n.signInSetupText, style: NeoText.body.copyWith(color: context.neo.ink2)),
            const SizedBox(height: NeoSpace.s5),
          ],
          if (!s.setupDone && (invite?.passkey ?? false)) ...[
            NeoButton(
              label: isDesktopPlatform ? l10n.desktopSetupPasskey : l10n.signInSetupPasskey,
              icon: NeoIcons.passkey,
              kind: NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : flow.setupPasskey,
            ),
            const SizedBox(height: NeoSpace.s5),
          ],
          if (!s.setupDone && (invite?.password ?? false)) ...[
            AutofillGroup(
              child: Column(
                children: [
                  NeoTextField(
                    fieldKey: const ValueKey('new-password'),
                    label: l10n.signInSetupNewPassword,
                    controller: _newPassword,
                    obscure: true,
                    textInputAction: TextInputAction.next,
                    autofillHints: const [AutofillHints.newPassword],
                    enabled: !s.busy,
                  ),
                  const SizedBox(height: NeoSpace.s3),
                  NeoTextField(
                    fieldKey: const ValueKey('repeat-password'),
                    label: l10n.signInSetupRepeatPassword,
                    controller: _repeatPassword,
                    obscure: true,
                    textInputAction: TextInputAction.go,
                    autofillHints: const [AutofillHints.newPassword],
                    enabled: !s.busy,
                    onSubmitted: (_) => flow.setupPassword(_newPassword.text, _repeatPassword.text),
                  ),
                ],
              ),
            ),
            const SizedBox(height: NeoSpace.s4),
            NeoButton(
              label: l10n.signInSetupSavePassword,
              kind: (invite?.passkey ?? false) ? NeoButtonKind.text : NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : () => flow.setupPassword(_newPassword.text, _repeatPassword.text),
            ),
          ],
          if (problem != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(text: problem, icon: NeoIcons.problem),
          ],
          if (s.setupDone) ...[
            const SizedBox(height: NeoSpace.s5),
            NeoButton(
              label: l10n.errorTryAgain,
              kind: NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : flow.finishSetup,
            ),
          ],
          const SizedBox(height: NeoSpace.s3),
          Center(
            child: NeoTextButton(label: l10n.cancel, onPressed: s.busy ? null : flow.cancelSetup),
          ),
        ];
      case SignInStep.setupRecovery:
        body = [
          PageTitle(l10n.signInRecoveryTitle),
          const SizedBox(height: NeoSpace.s3),
          Text(
            isDesktopPlatform ? l10n.desktopRecoveryText : l10n.signInRecoveryText,
            style: NeoText.body.copyWith(color: context.neo.ink2),
          ),
          const SizedBox(height: NeoSpace.s4),
          for (final code in s.recoveryCodes)
            Padding(
              padding: const EdgeInsetsDirectional.only(bottom: NeoSpace.s2),
              child: SelectableText(code, style: NeoText.body, textDirection: TextDirection.ltr),
            ),
          if (problem != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(text: problem, icon: NeoIcons.problem),
          ],
          const SizedBox(height: NeoSpace.s5),
          NeoButton(
            label: l10n.signInRecoverySaved,
            kind: NeoButtonKind.primary,
            expand: true,
            height: 48,
            onPressed: s.busy ? null : flow.recoveryCodesSaved,
          ),
        ];
      case SignInStep.enrolConfirm:
        final enrol = s.pendingEnrolment;
        final serverDisplay = enrol?.server.display ?? s.address?.display ?? '';
        body = [
          PageTitle(l10n.signInEnrolTitle),
          const SizedBox(height: NeoSpace.s4),
          if (serverDisplay.isNotEmpty) NoticeBox(text: l10n.signInEnrolServer(serverDisplay), icon: NeoIcons.system),
          if (s.enrolAccount case final account?) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(
              key: const ValueKey('enrol-account'),
              text: l10n.signInInviteAccount(account.displayName, account.username),
              icon: NeoIcons.person,
            ),
          ],
          if (s.existingEnrolAccount.isNotEmpty) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(
              text: (isDesktopPlatform
                  ? l10n.desktopEnrolReplaceNote(s.existingEnrolAccount)
                  : l10n.signInEnrolReplaceNote(s.existingEnrolAccount)),
              icon: NeoIcons.about,
            ),
          ],
          const SizedBox(height: NeoSpace.s3),
          Text(
            isDesktopPlatform ? l10n.desktopEnrolAccountNote : l10n.signInEnrolAccountNote,
            style: NeoText.body.copyWith(color: context.neo.ink2),
          ),
          if (problem != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(text: problem, icon: NeoIcons.problem),
          ],
          const SizedBox(height: NeoSpace.s5),
          NeoButton(
            label: l10n.signInEnrolConfirm,
            kind: NeoButtonKind.primary,
            expand: true,
            height: 48,
            onPressed: s.busy ? null : flow.confirmEnrolment,
          ),
          const SizedBox(height: NeoSpace.s2),
          Center(
            child: NeoTextButton(label: l10n.cancel, onPressed: s.busy ? null : flow.cancelEnrolment),
          ),
        ];
      case SignInStep.password:
        final address = s.address!;
        body = [
          // The title names the address; the server's version is in Settings, About.
          PageTitle(l10n.signInTitle(address.display)),
          if (_isPreset(address)) presetLine(),
          if (signedOutNotice != null && problem == null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(text: signedOutNotice, icon: NeoIcons.problem),
          ],
          const SizedBox(height: NeoSpace.s5),
          if (s.passwordEnabled) ...[
            AutofillGroup(
              child: Column(
                children: [
                  NeoTextField(
                    fieldKey: const ValueKey('username'),
                    label: l10n.username,
                    controller: _username,
                    textInputAction: TextInputAction.next,
                    autofillHints: const [AutofillHints.username],
                    enabled: !s.busy,
                  ),
                  const SizedBox(height: NeoSpace.s3),
                  NeoTextField(
                    fieldKey: const ValueKey('password'),
                    label: l10n.password,
                    controller: _password,
                    obscure: true,
                    textInputAction: TextInputAction.go,
                    autofillHints: const [AutofillHints.password],
                    enabled: !s.busy,
                    onSubmitted: (_) => flow.signIn(_username.text, _password.text),
                  ),
                ],
              ),
            ),
            if (problem != null) ...[
              const SizedBox(height: NeoSpace.s3),
              NoticeBox(text: problem, icon: NeoIcons.problem),
            ],
            const SizedBox(height: NeoSpace.s5),
            NeoButton(
              label: l10n.signIn,
              kind: NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : () => flow.signIn(_username.text, _password.text),
            ),
          ] else ...[
            if (!s.hasAnyMethod) NoticeBox(text: l10n.signInNoMethods, icon: NeoIcons.problem),
            if (problem != null) ...[
              if (!s.hasAnyMethod) const SizedBox(height: NeoSpace.s3),
              NoticeBox(text: problem, icon: NeoIcons.problem),
            ],
          ],
          if (s.passkeyEnabled) ...[
            const SizedBox(height: NeoSpace.s2),
            NeoButton(
              label: l10n.signInPasskey,
              icon: NeoIcons.passkey,
              kind: s.passwordEnabled ? NeoButtonKind.text : NeoButtonKind.primary,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : flow.passkey,
            ),
          ],
          for (final p in s.providers) ...[
            const SizedBox(height: NeoSpace.s2),
            NeoButton(
              label: l10n.signInProvider(p.name),
              icon: NeoIcons.openOutside,
              expand: true,
              height: 48,
              onPressed: s.busy ? null : () => flow.provider(p),
            ),
          ],
          const SizedBox(height: NeoSpace.s3),
          if (s.inBrowser)
            Center(
              child: NeoTextButton(
                key: const ValueKey('cancel-browser'),
                label: l10n.cancel,
                onPressed: flow.cancelBrowser,
              ),
            )
          else if (widget.systemId == null)
            Center(
              child: NeoTextButton(label: l10n.signInOtherAddress, onPressed: s.busy ? null : flow.otherAddress),
            ),
        ];
      case SignInStep.secondFactor:
        final recovery = s.useRecovery;
        body = [
          PageTitle(l10n.signInCodeTitle),
          if (_isPreset(s.address)) presetLine(),
          const SizedBox(height: NeoSpace.s3),
          if (!recovery) Text(l10n.signInCodeText, style: NeoText.body.copyWith(color: context.neo.ink2)),
          const SizedBox(height: NeoSpace.s5),
          NeoTextField(
            fieldKey: const ValueKey('code'),
            label: recovery ? l10n.recoveryCode : l10n.signInCode,
            controller: _code,
            autofocus: true,
            keyboardType: recovery ? TextInputType.visiblePassword : TextInputType.number,
            autofillHints: recovery ? null : const [AutofillHints.oneTimeCode],
            textInputAction: TextInputAction.go,
            textDirection: TextDirection.ltr,
            enabled: !s.busy,
            errorText: problem,
            onSubmitted: flow.submitCode,
          ),
          const SizedBox(height: NeoSpace.s5),
          NeoButton(
            label: l10n.signIn,
            kind: NeoButtonKind.primary,
            expand: true,
            height: 48,
            onPressed: s.busy ? null : () => flow.submitCode(_code.text),
          ),
          if (s.methods.contains('totp') && s.methods.contains('recovery_code')) ...[
            const SizedBox(height: NeoSpace.s3),
            Center(
              child: NeoTextButton(
                label: recovery ? l10n.signInUseAppCode : l10n.signInUseRecovery,
                onPressed: () {
                  _code.clear();
                  flow.useRecovery(!recovery);
                },
              ),
            ),
          ],
        ];
    }

    final showChrome = isDesktopPlatform && (!hasSystems || !ref.watch(stripDockedProvider));
    return DesktopWindowFrame(
      enabled: showChrome,
      child: Scaffold(
        backgroundColor: context.neo.bg,
        body: SafeArea(
          child: Column(
            children: [
              if (showChrome) const DesktopWindowBar(),
              const NeoTopBar(logoLabel: 'NeoPBX'),
              Expanded(
                child: Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 440),
                    child: ListView(
                      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s6),
                      children: [
                        if (hasSystems) PageBar(backLabel: l10n.commonBack, onBack: () => context.go('/dial')),
                        if (!hasSystems) const SizedBox(height: NeoSpace.s6),
                        ...body,
                      ],
                    ),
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
