import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/platform/desktop_platform.dart';
import '../calls/call_providers.dart';
import '../calls/call_state.dart';
import 'policy.dart';

/// When the page for incoming calls opens.
enum CallPageWhen { ringing, answered }

/// The page for incoming calls: a web address with `{number}` where the
/// caller's number goes, such as a search in a customer system (#528).
@immutable
class CallPageSettings {
  const CallPageSettings({this.template = '', this.when = CallPageWhen.ringing});

  /// Empty: no page.
  final String template;
  final CallPageWhen when;

  @override
  bool operator ==(Object other) => other is CallPageSettings && other.template == template && other.when == when;

  @override
  int get hashCode => Object.hash(template, when);
}

/// [input] as a page address, as the Electron app takes it: https (http
/// only on this computer), `{number}` once, no user or password, at most
/// 500 characters. Empty is no page; null is not an address it takes.
String? readCallPage(String input) {
  final t = input.trim();
  if (t.isEmpty) return '';
  if (t.length > 500 || t.split('{number}').length != 2 || RegExp(r'[\x00-\x1f\x7f]').hasMatch(t)) return null;
  final u = Uri.tryParse(t.replaceFirst('{number}', '0'));
  if (u == null || !u.hasAuthority || u.userInfo.isNotEmpty) return null;
  final loopback = u.host == 'localhost' || RegExp(r'^127(?:\.\d{1,3}){3}$').hasMatch(u.host) || u.host == '::1';
  if (!(u.scheme == 'https' || (u.scheme == 'http' && loopback))) return null;
  return t;
}

/// The page for [number], or null when the address or the number does not
/// make one on the template's own site.
Uri? callPageUrl(String template, String number) {
  final checked = readCallPage(template);
  final n = number.trim();
  if (checked == null || checked.isEmpty || n.isEmpty || RegExp(r'[\x00-\x1f\x7f]').hasMatch(n)) return null;
  final built = Uri.tryParse(checked.replaceFirst('{number}', Uri.encodeComponent(n)));
  final base = Uri.parse(checked.replaceFirst('{number}', '0'));
  if (built == null || built.scheme != base.scheme || built.origin != base.origin) return null;
  return built;
}

const _templateKey = 'desktop.call_page';
const _whenKey = 'desktop.call_page_when';

final callPageSettingsProvider = AsyncNotifierProvider<CallPageSettingsController, CallPageSettings>(
  CallPageSettingsController.new,
);

class CallPageSettingsController extends AsyncNotifier<CallPageSettings> {
  @override
  Future<CallPageSettings> build() async {
    final fixed = (await ref.watch(desktopPolicyProvider.future)).callPage;
    if (fixed != null) return fixed;
    final prefs = ref.watch(preferencesProvider);
    return CallPageSettings(
      template: readCallPage(await prefs.getString(_templateKey) ?? '') ?? '',
      when: await prefs.getString(_whenKey) == 'answered' ? CallPageWhen.answered : CallPageWhen.ringing,
    );
  }

  /// Keeps [template] when it is a page address (or empty); false when not.
  Future<bool> setTemplate(String template) async {
    if ((await ref.read(desktopPolicyProvider.future)).callPage != null) return false;
    final checked = readCallPage(template);
    if (checked == null) return false;
    await ref.read(preferencesProvider).setString(_templateKey, checked);
    state = AsyncData(CallPageSettings(template: checked, when: (await future).when));
    return true;
  }

  Future<void> setWhen(CallPageWhen when) async {
    if ((await ref.read(desktopPolicyProvider.future)).callPage != null) return;
    await ref.read(preferencesProvider).setString(_whenKey, when.name);
    state = AsyncData(CallPageSettings(template: (await future).template, when: when));
  }
}

/// Opens a page in the default browser; the tests record it.
final callPageOpenerProvider = Provider<Future<bool> Function(Uri url)>((ref) => openInSystemBrowser);

/// Opens the page for each incoming call once: when it starts to ring, or
/// when it is answered, as the setting says. A call waiting during another
/// counts as ringing.
final callPageProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  Future<void> open(CallViewState? prev, CallViewState next) async {
    // The first call after the start may come before the settings are read
    final settings = await ref.read(callPageSettingsProvider.future);
    if (settings.template.isEmpty || !ref.mounted) return;
    String? number;
    final incoming = !next.outgoing;
    if (settings.when == CallPageWhen.ringing) {
      if (incoming && next.phase == CallPhase.incoming && prev?.phase != CallPhase.incoming) {
        number = next.party.number;
      } else if (next.waiting != null && prev?.waiting == null) {
        number = next.waiting!.number;
      }
    } else if (incoming && prev?.phase == CallPhase.incoming && next.phase != CallPhase.incoming) {
      number = next.party.number;
    }
    final url = number == null ? null : callPageUrl(settings.template, number);
    if (url != null) await ref.read(callPageOpenerProvider)(url);
  }

  ref.listen<CallViewState?>(currentCallProvider.select((c) => c.value), (prev, next) {
    // Settings that can't be read open no page
    if (next != null) unawaited(open(prev, next).catchError((Object _) {}));
  });
});
