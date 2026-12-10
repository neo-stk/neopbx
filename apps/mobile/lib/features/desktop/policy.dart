import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import 'call_page.dart';
import 'desktop_providers.dart';
import 'shortcuts/hotkey.dart';

/// What an administrator sets for every person on a computer, in a file an
/// installer, Intune, a group policy or a configuration tool writes:
///
/// ```json
/// {
///   "server": "https://pbx.example.com",
///   "start_at_sign_in": true,
///   "open_phone_links": true,
///   "shortcuts": { "show": "Ctrl+Shift+Space", "call_selection": "", "answer": "Ctrl+Shift+A", "hang_up": "" },
///   "call_page": { "url": "https://crm.example.com/search?number={number}", "when": "ringing" }
/// }
/// ```
///
/// Every key is optional. `server` sets up that phone system on the first
/// start (as `--server=` does); the others are fixed: the person sees them
/// and cannot change them. An empty shortcut means none. What the app does
/// not understand it leaves out and names in [problems].
@immutable
class DesktopPolicy {
  const DesktopPolicy({
    this.server,
    this.startAtSignIn,
    this.openPhoneLinks,
    this.shortcuts = const {},
    this.callPage,
    this.problems = const [],
  });

  factory DesktopPolicy.parse(String text) {
    final problems = <String>[];
    Object? raw;
    try {
      raw = jsonDecode(text);
    } on FormatException catch (e) {
      return DesktopPolicy(problems: ['not JSON: ${e.message}']);
    }
    if (raw is! Map<String, Object?>) return const DesktopPolicy(problems: ['not a JSON object']);

    bool? flag(String key) {
      final v = raw! as Map<String, Object?>;
      if (!v.containsKey(key)) return null;
      if (v[key] is bool) return v[key]! as bool;
      problems.add('$key: true or false');
      return null;
    }

    String? server;
    final s = raw['server'];
    if (s is String && s.trim().isNotEmpty) {
      final text = s.trim();
      final uri = Uri.tryParse(text.contains('://') ? text : 'https://$text');
      if (uri != null && uri.scheme == 'https' && uri.host.isNotEmpty) {
        server = text;
      } else {
        problems.add('server: an https address');
      }
    } else if (s != null) {
      problems.add('server: an https address');
    }

    final shortcuts = <ShortcutAction, Hotkey?>{};
    final keys = raw['shortcuts'];
    if (keys is Map<String, Object?>) {
      const names = {
        'show': ShortcutAction.show,
        'call_selection': ShortcutAction.callSelection,
        'answer': ShortcutAction.answer,
        'hang_up': ShortcutAction.hangUp,
      };
      for (final e in keys.entries) {
        final action = names[e.key];
        final value = e.value;
        if (action == null) {
          problems.add('shortcuts.${e.key}: unknown');
        } else if (value is String && value.trim().isEmpty) {
          shortcuts[action] = null;
        } else if (value is String && Hotkey.parse(value) != null) {
          shortcuts[action] = Hotkey.parse(value);
        } else {
          problems.add('shortcuts.${e.key}: keys such as Ctrl+Shift+D, or "" for none');
        }
      }
    } else if (keys != null) {
      problems.add('shortcuts: an object');
    }

    CallPageSettings? callPage;
    final page = raw['call_page'];
    if (page is Map<String, Object?>) {
      final url = readCallPage('${page['url'] ?? ''}');
      final when = switch (page['when']) {
        null || 'ringing' => CallPageWhen.ringing,
        'answered' => CallPageWhen.answered,
        _ => null,
      };
      if (url == null || when == null) {
        problems.add('call_page: an https address with {number}, and "ringing" or "answered"');
      } else {
        callPage = CallPageSettings(template: url, when: when);
      }
    } else if (page != null) {
      problems.add('call_page: an object');
    }

    const known = {'server', 'start_at_sign_in', 'open_phone_links', 'shortcuts', 'call_page'};
    for (final k in raw.keys.where((k) => !known.contains(k))) {
      problems.add('$k: unknown');
    }
    return DesktopPolicy(
      server: server,
      startAtSignIn: flag('start_at_sign_in'),
      openPhoneLinks: flag('open_phone_links'),
      shortcuts: shortcuts,
      callPage: callPage,
      problems: problems,
    );
  }

  static const none = DesktopPolicy();

  final String? server;
  final bool? startAtSignIn;
  final bool? openPhoneLinks;

  /// The shortcuts the administrator set; null for none.
  final Map<ShortcutAction, Hotkey?> shortcuts;

  /// The page for incoming calls; an empty address means none.
  final CallPageSettings? callPage;

  /// What the app did not understand in the file.
  final List<String> problems;

  /// Whether anything is fixed for the person.
  bool get locksSomething =>
      startAtSignIn != null || openPhoneLinks != null || shortcuts.isNotEmpty || callPage != null;
}

/// Where the policy file is: machine-wide, writable by administrators only.
String? policyFilePath(TargetPlatform platform, Map<String, String> environment) => switch (platform) {
  TargetPlatform.windows => '${environment['ProgramData'] ?? r'C:\ProgramData'}\\NeoPBX\\policy.json',
  TargetPlatform.macOS => '/Library/Application Support/NeoPBX/policy.json',
  TargetPlatform.linux => '/etc/neopbx/policy.json',
  _ => null,
};

/// Reads the policy file; none when there is no file.
final policyReaderProvider = Provider<Future<String?> Function()>((ref) {
  return () async {
    final path = policyFilePath(defaultTargetPlatform, Platform.environment);
    if (path == null) return null;
    final file = File(path);
    return file.existsSync() ? await file.readAsString() : null;
  };
});

/// Windows: the server of the machine policy `HKLM\SOFTWARE\Policies\NeoPBX`
/// (`Server`), which the MSI's SERVER, Intune or a group policy writes.
final policyRegistryServerProvider = Provider<Future<String?> Function()>((ref) {
  return () async {
    if (defaultTargetPlatform != TargetPlatform.windows) return null;
    try {
      final r = await runProgram('reg', ['query', r'HKLM\SOFTWARE\Policies\NeoPBX', '/v', 'Server']);
      return r.exitCode == 0 ? registryString(r.stdout, 'Server') : null;
    } on Object {
      return null;
    }
  };
});

/// A REG_SZ of `reg query`'s answer, or null.
String? registryString(String output, String name) {
  final m = RegExp('^\\s*$name\\s+REG_SZ\\s+(.+?)\\s*\$', multiLine: true, caseSensitive: false).firstMatch(output);
  return m?.group(1);
}

final desktopPolicyProvider = FutureProvider<DesktopPolicy>((ref) async {
  if (!isDesktopPlatform) return DesktopPolicy.none;
  DesktopPolicy policy;
  try {
    final text = await ref.watch(policyReaderProvider)();
    policy = text == null ? DesktopPolicy.none : DesktopPolicy.parse(text);
  } on FileSystemException catch (e) {
    policy = DesktopPolicy(problems: ['cannot read the file: ${e.message}']);
  }
  if (policy.server != null) return policy;
  final server = await ref.watch(policyRegistryServerProvider)();
  if (server == null) return policy;
  final checked = DesktopPolicy.parse(jsonEncode({'server': server}));
  return DesktopPolicy(
    server: checked.server,
    startAtSignIn: policy.startAtSignIn,
    openPhoneLinks: policy.openPhoneLinks,
    shortcuts: policy.shortcuts,
    callPage: policy.callPage,
    problems: [...policy.problems, for (final p in checked.problems) 'registry $p'],
  );
});

/// The phone system to set up on the first start: the policy's, else
/// `--server=` of the start.
final presetServerProvider = FutureProvider<String?>((ref) async {
  if (!isDesktopPlatform) return null;
  final policy = await ref.watch(desktopPolicyProvider.future);
  return policy.server ?? await ref.watch(desktopLinksProvider).startServer();
});
