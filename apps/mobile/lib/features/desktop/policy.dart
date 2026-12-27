import 'dart:async';
import 'dart:convert';
import 'dart:isolate';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/server_address.dart';
import '../../core/logging/app_log.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/windows_paths.dart';
import '../../core/platform/windows_registry.dart';
import 'call_page.dart';
import 'desktop_providers.dart';
import 'policy_file.dart';
import 'shortcuts/hotkey.dart';

export 'policy_file.dart';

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
/// not understand it leaves out and names in [problems] by a code.
@immutable
class DesktopPolicy {
  const DesktopPolicy({
    this.server,
    this.startAtSignIn,
    this.openPhoneLinks,
    this.faxPrinter,
    this.shortcuts = const {},
    this.callPage,
    this.updates,
    this.updateChannel,
    this.updatesInstall,
    this.problems = const [],
    this.unread,
  });

  /// The policy while the file cannot be read and no earlier one is known:
  /// the fax printer and the start at sign-in stay off, so a managed computer
  /// never gets more than its administrator allowed. Updates go on: one may
  /// bring the repair, and only a policy that is known holds them off.
  factory DesktopPolicy.closed(List<String> problems) => DesktopPolicy(
    startAtSignIn: false,
    faxPrinter: false,
    updatesInstall: false,
    problems: problems,
    unread: UnreadPolicy.closed,
  );

  /// [json]: the text as the worker decoded it ([PolicyFile.json]); when
  /// left out it is decoded here.
  factory DesktopPolicy.parse(String text, {Object? json = PolicyFile.notDecoded}) {
    final problems = <String>[];
    Object? raw;
    if (identical(json, PolicyFile.notJson)) return const DesktopPolicy(problems: ['not_json']);
    if (identical(json, PolicyFile.notDecoded)) {
      try {
        raw = jsonDecode(text);
      } on FormatException {
        return const DesktopPolicy(problems: ['not_json']);
      }
    } else {
      raw = json;
    }
    if (raw is! Map<String, Object?>) return const DesktopPolicy(problems: ['not_object']);

    bool? flag(String key) {
      final v = raw! as Map<String, Object?>;
      if (!v.containsKey(key)) return null;
      if (v[key] is bool) return v[key]! as bool;
      problems.add('not_true_or_false:$key');
      return null;
    }

    final s = raw['server'];
    final server = administratorServer(s);
    if (server == null && s != null) problems.add('server_not_https');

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
          problems.add('unknown_key:shortcuts.${policyProblemField(e.key)}');
        } else if (value is String && value.trim().isEmpty) {
          shortcuts[action] = null;
        } else if (value is String && Hotkey.parse(value) != null) {
          shortcuts[action] = Hotkey.parse(value);
        } else {
          problems.add('shortcut_invalid:${e.key}');
        }
      }
      // One shortcut, one action: keys given to two actions go to neither.
      final seen = <Hotkey, ShortcutAction>{};
      final twice = <ShortcutAction>{};
      for (final e in shortcuts.entries) {
        final key = e.value;
        if (key == null) continue;
        final other = seen[key];
        if (other != null) twice.addAll([other, e.key]);
        seen[key] = e.key;
      }
      for (final a in twice) {
        // Locked to none: they do not fall back to the person's own keys.
        shortcuts[a] = null;
        problems.add('shortcut_twice:${names.entries.firstWhere((n) => n.value == a).key}');
      }
    } else if (keys != null) {
      problems.add('shortcuts_not_object');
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
        problems.add('call_page_invalid');
      } else {
        callPage = CallPageSettings(template: url, when: when);
      }
    } else if (page != null) {
      problems.add('call_page_not_object');
    }

    // Updates of the app (P155): false switches them off, the channel fixes stable or pre-release. Nothing
    // a phone system says reaches these.
    String? channel;
    final c = raw['update_channel'];
    if (c == 'stable' || c == 'prerelease') {
      channel = c! as String;
    } else if (c != null) {
      problems.add('update_channel_invalid');
    }

    // When a waiting update installs (#3228): by itself at a quiet moment, or only as the person quits
    bool? install;
    final when = raw['update_install'];
    if (when == 'automatic' || when == 'on_quit') {
      install = when == 'automatic';
    } else if (when != null) {
      // Not understood: the strict side
      install = false;
      problems.add('update_install_invalid');
    }

    const known = {
      'server',
      'start_at_sign_in',
      'open_phone_links',
      'fax_printer',
      'shortcuts',
      'call_page',
      'updates',
      'update_channel',
      'update_install',
    };
    for (final k in raw.keys.where((k) => !known.contains(k))) {
      problems.add('unknown_key:${policyProblemField(k)}');
    }
    return DesktopPolicy(
      server: server,
      startAtSignIn: flag('start_at_sign_in'),
      openPhoneLinks: flag('open_phone_links'),
      faxPrinter: flag('fax_printer'),
      shortcuts: shortcuts,
      callPage: callPage,
      updates: flag('updates'),
      updateChannel: channel,
      updatesInstall: install,
      problems: problems,
    );
  }

  static const none = DesktopPolicy();

  /// This policy, read earlier, standing in for a file that cannot be read now.
  DesktopPolicy asLastKnown(List<String> problems) => DesktopPolicy(
    server: server,
    startAtSignIn: startAtSignIn,
    openPhoneLinks: openPhoneLinks,
    faxPrinter: faxPrinter,
    shortcuts: shortcuts,
    callPage: callPage,
    updates: updates,
    updateChannel: updateChannel,
    updatesInstall: updatesInstall,
    problems: problems,
    unread: UnreadPolicy.lastKnown,
  );

  final String? server;
  final bool? startAtSignIn;
  final bool? openPhoneLinks;
  final bool? faxPrinter;

  /// The shortcuts the administrator set; null for none.
  final Map<ShortcutAction, Hotkey?> shortcuts;

  /// The page for incoming calls; an empty address means none.
  final CallPageSettings? callPage;

  /// Whether the app looks for and installs updates of itself; false
  /// switches them off. Null: the app's own way (on).
  final bool? updates;

  /// The update channel the administrator fixed: `stable` or `prerelease`.
  /// Null: stable.
  final String? updateChannel;

  /// Whether a waiting update installs by itself at a quiet moment
  /// (`update_install`: `automatic` or `on_quit`). Null: as the person set it.
  final bool? updatesInstall;

  /// What the app did not understand in the file, or why it did not read
  /// it: codes such as `file_writable` or `unknown_key:colour`, for the
  /// diagnostics.
  final List<String> problems;

  /// Why a policy file that is there is not used at all, as a code
  /// (`file_owner`, `not_json`, ...); null when there is no file or it is
  /// used.
  String? get refusedReason =>
      problems.where((p) => p.startsWith('file_') || p == 'not_json' || p == 'not_object').firstOrNull;

  /// What stands in for a file that is there and cannot be read; null when
  /// it was read, or proven not to be an administrator's.
  final UnreadPolicy? unread;

  /// Whether the file was looked at and is not an administrator's: anybody
  /// could have put it there, so it sets nothing and forbids nothing.
  bool get notAnAdministrators => const {
    'file_owner',
    'file_writable',
    'file_access_list',
    'file_link',
    'file_not_regular',
  }.contains(refusedReason);

  /// Whether anything is fixed for the person.
  bool get locksSomething =>
      startAtSignIn != null || openPhoneLinks != null || faxPrinter != null || shortcuts.isNotEmpty || callPage != null;
}

/// What the app goes by while a policy file is there and cannot be read.
enum UnreadPolicy {
  /// What the file could forbid is off.
  closed,

  /// The policy as it was read last.
  lastKnown,
}

/// A field name from the file as a problem code may show it: letters,
/// digits and `_` only, at most 32 of them.
String policyProblemField(String name) => RegExp(r'^[A-Za-z0-9_]{1,32}$').hasMatch(name) ? name : '?';

/// Where the policy file is: machine-wide, writable by administrators only.
///
/// [programData] is Windows' folder as Windows names it, never as the
/// environment says: that is the person's to set.
String? policyFilePath(TargetPlatform platform, {String? programData}) => switch (platform) {
  TargetPlatform.windows => '${programData ?? r'C:\ProgramData'}\\NeoPBX\\policy.json',
  TargetPlatform.macOS => '/Library/Application Support/NeoPBX/policy.json',
  TargetPlatform.linux => '/etc/neopbx/policy.json',
  _ => null,
};

/// The policy file as read: its text, nothing (no file), or the code of
/// why it is not used.
/// Reads the policy file at [path] if it is an administrator's file that
/// no standard user can change or replace, else says why not.
///
/// Linux and macOS: root owns the file and every folder above it (from
/// [trustedFrom], `/` by default; [trustedUid] for the tests), none is a
/// link, none lets group or others write, Linux shows no access list and
/// macOS's access lists give nobody else write, append, delete,
/// delete_child, chown or writesecurity. Such a chain cannot be changed by
/// a standard user, so the bytes read are the file checked; its inode is
/// compared once more after the read.
///
/// Windows: the file and each folder above it up to, not including,
/// ProgramData belong to Administrators, SYSTEM, TrustedInstaller or a
/// direct member of the local Administrators group; nobody else may write,
/// append to, change, delete, re-permission or take the file, nor delete,
/// rename, re-permission or take a folder (adding files to a folder is
/// fine: it is how ProgramData's folders are); none is a reparse point.
/// The script reads the bytes through the handle it opened first, which
/// nobody may write, delete or rename while it is open.
///
/// The whole lookup runs on an isolate of its own; one taking longer than
/// [deadline] in all is ended and the answer is `file_timeout`. A file over
/// [maxBytes] is not used. A path that cannot be looked at
/// (`file_unreadable`) is told apart from one that is not there (no policy).
Future<PolicyFile> readPolicyFile(
  String path, {
  required TargetPlatform platform,
  int trustedUid = 0,
  String trustedFrom = '/',
  int maxBytes = maxPolicyBytes,
  Duration deadline = policyDeadline,
  @visibleForTesting PolicyRunner? run,
  @visibleForTesting Map<String, String>? environment,
  @visibleForTesting Future<void> Function()? afterCheck,
  @visibleForTesting Duration stall = Duration.zero,
  @visibleForTesting String? helper,
  @visibleForTesting void Function(Isolate worker)? onWorker,
}) async {
  final system = switch (platform) {
    TargetPlatform.linux => PolicySystem.linux,
    TargetPlatform.macOS => PolicySystem.macOS,
    TargetPlatform.windows => PolicySystem.windows,
    _ => null,
  };
  if (system == null) return PolicyFile.none;
  return readPolicyFileOn(
    path,
    system: system,
    trustedUid: trustedUid,
    trustedFrom: trustedFrom,
    maxBytes: maxBytes,
    deadline: deadline,
    run: run,
    environment: environment,
    afterCheck: afterCheck,
    stall: stall,
    helper: helper,
    onWorker: onWorker,
  );
}

/// Where the policy file is on this computer, and from where the folders
/// above it must be an administrator's.
final policyLocationProvider = Provider<({String? path, String trustedFrom, int trustedUid})>(
  (ref) =>
      (path: policyFilePath(defaultTargetPlatform, programData: windowsProgramData()), trustedFrom: '/', trustedUid: 0),
);

/// Where the text of the policy read last is kept.
const lastPolicyKey = 'desktop.policy.last';

/// How long after a policy file could not be read the app looks again; twice
/// as long after each further time, up to [policyRetryAtMost].
final policyRetryProvider = Provider<Duration>((ref) => const Duration(minutes: 1));
const policyRetryAtMost = Duration(hours: 1);

/// Reads the policy file ([readPolicyFile]).
final policyReaderProvider = Provider<Future<PolicyFile> Function()>((ref) {
  final at = ref.watch(policyLocationProvider);
  return () async {
    final path = at.path;
    if (path == null) return PolicyFile.none;
    return readPolicyFile(
      path,
      platform: defaultTargetPlatform,
      trustedFrom: at.trustedFrom,
      trustedUid: at.trustedUid,
    );
  };
});

/// How long anything waits for the policy file. After that the app goes by
/// what stands in for it, and takes the file's answer when it comes.
final policyPatienceProvider = Provider<Duration>((ref) => const Duration(seconds: 3));

/// What a look at the policy file leaves for the next one.
class _PolicyLooks {
  /// The answer that came after the app stopped waiting for it.
  PolicyFile? late;

  /// How often in a row the file could not be read.
  int failed = 0;
}

final _policyLooksProvider = Provider<_PolicyLooks>((ref) => _PolicyLooks());

/// The administrator's policy for this computer.
///
/// A file that is there and cannot be read, checked or understood never
/// gives more than the administrator allowed: the policy read last applies,
/// and without one the fax printer and the start at sign-in stay off
/// ([UnreadPolicy]).
final desktopPolicyProvider = FutureProvider<DesktopPolicy>((ref) async {
  if (!isDesktopPlatform) return DesktopPolicy.none;
  final prefs = ref.read(preferencesProvider);
  final looks = ref.read(_policyLooksProvider);
  final reader = ref.watch(policyReaderProvider);
  var file = looks.late;
  looks.late = null;
  var coming = false;
  if (file == null) {
    final reading = reader();
    file = await reading.timeout(
      ref.read(policyPatienceProvider),
      onTimeout: () {
        coming = true;
        return const PolicyFile.refused('file_timeout');
      },
    );
    if (coming) {
      unawaited(
        reading.then((answer) {
          if (!ref.mounted) return;
          looks.late = answer;
          ref.invalidateSelf();
        }),
      );
    }
  }
  final text = file.text;
  if (text == null && file.problem == null) {
    looks.failed = 0;
    await prefs.remove(lastPolicyKey);
    return DesktopPolicy.none;
  }
  final policy = text != null ? DesktopPolicy.parse(text, json: file.json) : DesktopPolicy(problems: [file.problem!]);
  if (policy.refusedReason == null) {
    looks.failed = 0;
    await prefs.setString(lastPolicyKey, text!);
    return policy;
  }
  if (policy.notAnAdministrators) return policy;
  if (!coming) {
    // Looked at again, ever more seldom
    final wait = ref.read(policyRetryProvider) * (1 << looks.failed.clamp(0, 6));
    looks.failed++;
    final again = Timer(wait < policyRetryAtMost ? wait : policyRetryAtMost, ref.invalidateSelf);
    ref.onDispose(again.cancel);
  }
  final kept = await prefs.getString(lastPolicyKey);
  final last = kept == null ? null : DesktopPolicy.parse(kept);
  // A kept text that is no policy any more says nothing about what was allowed
  return last == null || last.refusedReason != null
      ? DesktopPolicy.closed(policy.problems)
      : last.asLastKnown(policy.problems);
});

/// Where the server preset at the first start came from.
/// [policy]: an administrator's, from the policy file or, on Windows, the
/// value the MSI wrote ([readMachineServer]); the sign-in screen says so.
enum PresetSource { policy, commandLine }

/// A server as an administrator gives it, as written, when the sign-in
/// takes it as an address ([ServerAddress.parse]): https only (a bare host
/// is https), no credentials, query or fragment; else null.
String? administratorServer(Object? raw) {
  if (raw is! String) return null;
  final (address, _) = ServerAddress.parse(raw);
  return address == null ? null : raw.trim();
}

/// Where the MSI puts `SERVER=` (windows/packaging/neopbx.wxs): a key only
/// administrators can write, in HKLM.
const machineServerKey = r'SOFTWARE\NeoPBX';

/// The server the MSI wrote on this Windows computer: [server] when there is
/// one the sign-in can use, [refused] when there is one it cannot (plain
/// http, a malformed address), which the diagnostics and the log say.
typedef MachineServer = ({String? server, bool refused});

/// Reads the MSI's server through the registry's own API, in the 64-bit
/// view where the 64-bit MSI writes.
MachineServer readMachineServer(WindowsRegistry registry) {
  const none = (server: null, refused: false);
  final String? value;
  try {
    // HKLM only: a value an account could write itself is never an administrator's
    value = registry.readString(RegistryHive.localMachine, machineServerKey, 'Server', view64: true);
  } on RegistryException catch (e) {
    // There, but not a string, with a NUL inside, or not readable: refused, and said
    appLog?.log('preset_server', {'from': 'msi', 'taken': false, 'error': e.code});
    return (server: null, refused: true);
  } on Object {
    return none;
  }
  if (value == null || value.trim().isEmpty) return none;
  final server = administratorServer(value);
  appLog?.log('preset_server', {'from': 'msi', 'taken': server != null});
  return (server: server, refused: server == null);
}

/// The registry [machineServerProvider] reads (tests give their own).
final machineServerRegistryProvider = Provider<WindowsRegistry>((ref) => windowsRegistry);

/// [readMachineServer] on Windows; nothing elsewhere.
final machineServerProvider = FutureProvider<MachineServer>(
  (ref) async => defaultTargetPlatform == TargetPlatform.windows
      ? readMachineServer(ref.watch(machineServerRegistryProvider))
      : (server: null, refused: false),
);

/// The phone system to set up on the first start: the policy file's, else
/// the one the MSI wrote (Windows), else `--server=` of the start.
final presetServerProvider = FutureProvider<({String server, PresetSource source})?>((ref) async {
  if (!isDesktopPlatform) return null;
  final policy = await ref.watch(desktopPolicyProvider.future);
  final fromPolicy = policy.server;
  if (fromPolicy != null) return (server: fromPolicy, source: PresetSource.policy);
  final fromMachine = (await ref.watch(machineServerProvider.future)).server;
  if (fromMachine != null) return (server: fromMachine, source: PresetSource.policy);
  final fromStart = await ref.watch(desktopLinksProvider).startServer();
  return fromStart == null ? null : (server: fromStart, source: PresetSource.commandLine);
});

/// The server's host (and port other than 443) as the person reads it:
/// an IPv6 address in brackets when a port follows, the whole kept left to
/// right in a right-to-left language.
String? serverHostText(String? server) {
  if (server == null) return null;
  final uri = Uri.tryParse(server.contains('://') ? server : 'https://$server');
  var host = uri?.host ?? '';
  if (host.isEmpty) return null;
  final port = uri!.hasPort && uri.port != 443 ? uri.port : null;
  if (host.contains(':') && port != null) host = '[$host]';
  return '\u2066${port == null ? host : '$host:$port'}\u2069';
}
