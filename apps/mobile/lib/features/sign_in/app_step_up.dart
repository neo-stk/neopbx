import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/phone_systems/connection.dart';
import '../../core/platform/browser_sign_in.dart';
import '../../core/platform/passkey_sign_in.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'provider_step_up.dart';

/// What the person proves in the app's step-up: the password when the
/// account has one, and the code of a second factor when it has one. An
/// account of an identity provider confirms there instead ([provider] is
/// its name).
@immutable
class AppStepUpNeeds {
  const AppStepUpNeeds({required this.password, required this.code, this.provider = ''});

  final bool password;
  final bool code;

  /// The identity provider the account signs in through, '' for none.
  final String provider;
}

/// The app's own step-up, `POST /api/app/step-up`. The server asks for it
/// (403 `step_up_required`) before this phone ends another sign-in of the
/// person: a browser session, another install, or every session (#1026).
/// It counts for five minutes.
abstract interface class AppStepUp {
  Future<AppStepUpNeeds> needs();

  Future<void> withPassword(String password, String code);

  /// Confirms with a passkey on this phone; false when the person cancelled.
  Future<bool> withPasskey();

  /// Confirms at the account's identity provider in the system browser.
  Future<ProviderStepUpResult> withProvider();

  /// Gives up a [withProvider] that waits in the computer's browser (#779).
  void cancelProvider();

  /// The app session ended meanwhile: the phone system goes to its
  /// sign-in, as the console sends a person to its sign-in page.
  Future<void> signInAgain();
}

/// Server-backed [AppStepUp] on the active phone system.
class ServerAppStepUp implements AppStepUp {
  const ServerAppStepUp(this._ref);

  final Ref _ref;

  Future<ServerConnection> _connection() async {
    final conn = await _ref.read(activeConnectionProvider.future);
    if (conn == null) throw const ApiException(ApiFailure.network);
    return conn;
  }

  @override
  Future<AppStepUpNeeds> needs() async {
    final c = await _connection();
    final me = await c.api.getMe();
    final provider = me.identitySource == 'oidc' ? me.identityProviderName : '';
    final password = me.hasPassword && provider.isEmpty;
    return AppStepUpNeeds(
      password: password,
      // The code goes with the password; without one, only the passkey or the provider confirms.
      code: password && me.secondFactor.isNotEmpty,
      provider: provider,
    );
  }

  @override
  Future<ProviderStepUpResult> withProvider() async {
    final c = await _connection();
    return ProviderStepUp(_ref.read(browserSignInProvider)).run(c);
  }

  @override
  void cancelProvider() {
    final browser = _ref.read(browserSignInProvider);
    if (browser is BrowserSignInCancel) browser.cancel();
  }

  @override
  Future<void> signInAgain() async {
    final system = _ref.read(activeSystemProvider);
    if (system == null) return;
    await _ref.read(phoneSystemsProvider.notifier).markSignedOut(system.id);
  }

  @override
  Future<void> withPassword(String password, String code) async {
    final c = await _connection();
    await c.api.stepUpAppSession(
      body: StepUpAppSessionBody(password: password, code: code.isEmpty ? null : code),
    );
  }

  @override
  Future<bool> withPasskey() async {
    final c = await _connection();
    final options = await c.api.getAppStepUpPasskeyOptions();
    final requestOptions = extractPublicKeyRequestOptions(
      options.options,
      expectedHost: c.address.uri.host,
      allowPlainHttp: _ref.read(appConfigProvider).allowPlainHttp,
    );
    if (requestOptions == null) throw const PasskeyException(PasskeyFailure.failed);
    final credential = await _ref.read(passkeySignInProvider).getAssertion(requestOptions);
    if (credential == null) return false;
    await c.api.stepUpAppSession(
      body: StepUpAppSessionBody(
        passkey: AppPasskeyProof(ceremony: options.ceremony, credential: credential),
      ),
    );
    return true;
  }
}

final appStepUpProvider = Provider<AppStepUp>(ServerAppStepUp.new);

/// Whether [e] is the server asking for the app's step-up.
bool isStepUpRequired(Object e) => e is ApiException && e.status == 403 && e.code == 'step_up_required';

/// Runs [action]; when the server asks for the app's step-up, shows the
/// step-up sheet and, once the person confirmed, runs [action] again. A
/// cancelled step-up rethrows the server's answer.
Future<T> withAppStepUp<T>(BuildContext context, WidgetRef ref, Future<T> Function() action) async {
  try {
    return await action();
  } on ApiException catch (e) {
    if (!isStepUpRequired(e) || !context.mounted) rethrow;
    final confirmed = await showAppStepUpSheet(context, ref);
    if (!confirmed) rethrow;
    return action();
  }
}

/// Asks for the password (and code) or a passkey and steps the app session
/// up. Returns true once the server confirmed.
Future<bool> showAppStepUpSheet(BuildContext context, WidgetRef ref) async {
  final stepUp = ref.read(appStepUpProvider);
  final confirmed = await showNeoSheet<bool>(
    context: context,
    builder: (context, bottom) => _StepUpSheet(stepUp: stepUp, bottom: bottom),
  );
  return confirmed ?? false;
}

class _StepUpSheet extends StatefulWidget {
  const _StepUpSheet({required this.stepUp, required this.bottom});

  final AppStepUp stepUp;
  final bool bottom;

  @override
  State<_StepUpSheet> createState() => _StepUpSheetState();
}

class _StepUpSheetState extends State<_StepUpSheet> {
  final _password = TextEditingController();
  final _code = TextEditingController();
  AppStepUpNeeds _needs = const AppStepUpNeeds(password: true, code: false);
  bool _busy = false;

  /// Waits for the confirmation at the provider: Cancel gives it up.
  bool _atProvider = false;
  String? _problem;

  /// The app session ended during a confirmation at the provider: trying
  /// again cannot work, the way on is the sign-in.
  bool _signedOut = false;

  /// The provider does not send the sign-in time: another try fails the
  /// same way until its administrator changes that.
  bool _noSignInTime = false;

  @override
  void initState() {
    super.initState();
    widget.stepUp.needs().then((n) {
      if (mounted) setState(() => _needs = n);
    }, onError: (Object _) {});
  }

  @override
  void dispose() {
    _password.dispose();
    _code.dispose();
    super.dispose();
  }

  Future<void> _confirm() async {
    final l10n = context.l10n;
    if (_password.text.isEmpty) {
      setState(() => _problem = l10n.stepUpPasswordRequired);
      return;
    }
    if (_needs.code && _code.text.trim().isEmpty) {
      setState(() => _problem = l10n.stepUpCodeRequired);
      return;
    }
    await _run(() async {
      await widget.stepUp.withPassword(_password.text, _code.text.trim());
      return true;
    }, failed: l10n.stepUpFailed);
  }

  Future<void> _passkey() => _run(widget.stepUp.withPasskey, failed: context.l10n.stepUpPasskeyFailed);

  /// Confirms at the identity provider; on a failure the sheet says why and
  /// the button tries again.
  Future<void> _provider() async {
    setState(() {
      _busy = true;
      _atProvider = true;
      _problem = null;
    });
    ProviderStepUpResult result;
    try {
      result = await widget.stepUp.withProvider();
    } on Object {
      result = const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.refused);
    }
    if (!mounted) return;
    if (result.outcome == ProviderStepUpOutcome.confirmed) {
      Navigator.of(context).pop(true);
      return;
    }
    setState(() {
      _busy = false;
      _atProvider = false;
      _problem = result.outcome == ProviderStepUpOutcome.cancelled ? null : _providerProblem(result.reason);
      _signedOut = result.reason == ProviderStepUpReason.signedOut;
      _noSignInTime = result.reason == ProviderStepUpReason.noSignInTime;
    });
  }

  void _cancel() {
    if (_atProvider) widget.stepUp.cancelProvider();
    Navigator.of(context).pop(false);
  }

  Future<void> _signInAgain() async {
    Navigator.of(context).pop(false);
    await widget.stepUp.signInAgain();
  }

  String _providerProblem(ProviderStepUpReason? reason) {
    final l10n = context.l10n;
    final name = _needs.provider;
    return switch (reason) {
      ProviderStepUpReason.notSignedInAgain => l10n.stepUpProviderNotAgain(name),
      ProviderStepUpReason.otherPerson => l10n.stepUpProviderOtherPerson(name),
      ProviderStepUpReason.tooLate => l10n.stepUpProviderTooLate,
      ProviderStepUpReason.noSignInTime => l10n.stepUpProviderNoSignInTime(name),
      ProviderStepUpReason.unavailable => l10n.stepUpProviderUnavailable(name),
      ProviderStepUpReason.signedOut => l10n.stepUpProviderSignedOut,
      ProviderStepUpReason.noBrowser => l10n.stepUpProviderNoBrowser(name),
      ProviderStepUpReason.refused || null => l10n.stepUpProviderRefused(name),
    };
  }

  Future<void> _run(Future<bool> Function() step, {required String failed}) async {
    setState(() {
      _busy = true;
      _problem = null;
    });
    try {
      final done = await step();
      if (!mounted) return;
      if (done) {
        Navigator.of(context).pop(true);
        return;
      }
      setState(() => _busy = false);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _problem = e.code == 'step_up_failed' || e.message.isEmpty ? failed : e.message;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _problem = failed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final height = widget.bottom ? 48.0 : 44.0;
    return NeoSheet(
      title: l10n.stepUpTitle,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            _needs.provider.isEmpty ? l10n.stepUpMessage : l10n.stepUpProvider(_needs.provider),
            style: NeoText.body.copyWith(color: c.ink2),
          ),
          const SizedBox(height: NeoSpace.s4),
          if (_needs.password) ...[
            NeoTextField(
              fieldKey: const ValueKey('step-up-password'),
              label: l10n.stepUpPassword,
              controller: _password,
              obscure: true,
              autofocus: true,
              autofillHints: const [AutofillHints.password],
              textInputAction: _needs.code ? TextInputAction.next : TextInputAction.go,
              enabled: !_busy,
              onSubmitted: _needs.code ? null : (_) => _confirm(),
            ),
            const SizedBox(height: NeoSpace.s3),
          ],
          if (_needs.code) ...[
            NeoTextField(
              fieldKey: const ValueKey('step-up-code'),
              label: l10n.stepUpCode,
              hint: l10n.stepUpCodeHint,
              controller: _code,
              keyboardType: TextInputType.visiblePassword,
              autofillHints: const [AutofillHints.oneTimeCode],
              textInputAction: TextInputAction.go,
              enabled: !_busy,
              onSubmitted: (_) => _confirm(),
            ),
            const SizedBox(height: NeoSpace.s3),
          ],
          NeoTextButton(
            key: const ValueKey('step-up-passkey'),
            label: l10n.stepUpPasskey,
            onPressed: _busy ? null : _passkey,
          ),
          if (_problem != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(icon: NeoIcons.problem, text: _problem!),
          ],
        ],
      ),
      actions: [
        NeoButton(label: l10n.cancel, height: height, onPressed: _busy && !_atProvider ? null : _cancel),
        if (_needs.provider.isNotEmpty && _signedOut)
          NeoButton(
            key: const ValueKey('step-up-sign-in'),
            label: l10n.signIn,
            kind: NeoButtonKind.primary,
            height: height,
            onPressed: _signInAgain,
          )
        else if (_needs.provider.isNotEmpty && !_noSignInTime)
          NeoButton(
            key: const ValueKey('step-up-provider'),
            label: _problem != null ? l10n.errorTryAgain : l10n.stepUpProviderContinue,
            kind: NeoButtonKind.primary,
            height: height,
            onPressed: _busy ? null : _provider,
          ),
        if (_needs.password)
          NeoButton(
            key: const ValueKey('step-up-confirm'),
            label: l10n.stepUpConfirm,
            kind: NeoButtonKind.primary,
            height: height,
            onPressed: _busy ? null : _confirm,
          ),
      ],
    );
  }
}
