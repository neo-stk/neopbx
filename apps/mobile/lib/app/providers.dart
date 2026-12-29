/// The app's dependency injection: every service a screen uses comes from a
/// provider here or in its feature's `providers.dart`. `main.dart` overrides
/// the platform ones; tests override whatever they fake.
library;

import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../core/api/api_caller.dart';
import '../core/api/app_session.dart';
import '../core/api/cookie_jar.dart';
import '../core/api/server_address.dart';
import '../core/events/live_events.dart';
import '../core/logging/app_log.dart';
import '../core/phone_systems/connection.dart';
import '../core/phone_systems/phone_system.dart';
import '../core/phone_systems/phone_systems_repository.dart';
import '../core/platform/browser_sign_in.dart';
import '../core/platform/desktop_enrolment.dart';
import '../core/platform/desktop_platform.dart';
import '../core/platform/device_contacts.dart';
import '../core/platform/dial_clipboard.dart';
import '../core/platform/enrolment_platform.dart';
import '../core/platform/install_key.dart';
import '../core/platform/passkey_sign_in.dart';
import '../core/platform/recording_audio.dart';
import '../core/platform/secret_install_key.dart';
import '../core/storage/stores.dart';
import '../features/chat/chat_providers.dart';
import '../features/desktop/desktop_audio_channel.dart';
import '../features/desktop/desktop_providers.dart';
import '../features/fax/fax_files.dart';
import '../features/settings/app_lock_guard.dart';
import '../features/voicemail/voicemail_providers.dart';

/// Settings fixed at build time.
@immutable
class AppConfig {
  const AppConfig({this.allowPlainHttp = false, this.showGallery = false});

  /// From the build: `--dart-define=NEOPBX_ALLOW_HTTP=true` in a debug build
  /// lets the app talk plain http, for the test stack on an emulator
  /// (`http://10.0.2.2:PORT`). A release build never does, whatever is set.
  factory AppConfig.fromEnvironment() =>
      const AppConfig(allowPlainHttp: kDebugMode && bool.fromEnvironment('NEOPBX_ALLOW_HTTP'), showGallery: kDebugMode);

  final bool allowPlainHttp;

  /// The component gallery is reachable from Settings.
  final bool showGallery;
}

final appConfigProvider = Provider<AppConfig>((ref) => AppConfig.fromEnvironment());

/// Must be overridden: `main.dart` gives [PlatformSecretStore], tests a
/// [MemorySecretStore].
final secretStoreProvider = Provider<SecretStore>((ref) => throw UnimplementedError('override secretStoreProvider'));

/// Must be overridden like [secretStoreProvider].
final preferencesProvider = Provider<PreferencesStore>(
  (ref) => throw UnimplementedError('override preferencesProvider'),
);

final connectionFactoryProvider = Provider<ConnectionFactory>((ref) => HttpConnectionFactory());

/// Non-exportable P-256 install keys in the platform's Keychain or Android
/// Keystore (Windows: CNG, macOS: the keychain), one per install and phone
/// system. Linux has no such store: the key lives in its secret service.
final installKeyStoreProvider = Provider<InstallKeyStore>(
  (ref) => defaultTargetPlatform == TargetPlatform.linux
      ? SecretInstallKeyStore(ref.watch(secretStoreProvider))
      : const PlatformInstallKeyStore(),
);

/// Serializes token refreshes per phone system across callers and isolates.
final sessionRefreshLockProvider = Provider<SessionRefreshLock>(
  (ref) => FileSessionRefreshLock(() => ref.read(installKeyStoreProvider).lockDirectory()),
);

/// App-lock gate consulted before using a refresh token.
final refreshGateProvider = Provider<RefreshGate?>((ref) => ref.read(appLockGuardProvider).authorizeRefresh);

/// The system browser for an identity provider's sign-in.
final browserSignInProvider = Provider<BrowserSignIn>(
  (ref) => isDesktopPlatform ? ref.watch(desktopBrowserSignInProvider) : const PlatformBrowserSignIn(),
);

/// Native passkey assertions through iOS AuthenticationServices or Android
/// Credential Manager.
final passkeySignInProvider = Provider<PasskeySignIn>((ref) => const PlatformPasskeySignIn());
final passkeyCreatorProvider = Provider<PasskeyCreator>((ref) => const PlatformPasskeyCreator());

/// Platform QR scanner, `.enrolment` file picker and `neopbx://enrol#...` deep links.
final enrolmentPlatformProvider = Provider<EnrolmentPlatform>((ref) {
  if (isDesktopPlatform) {
    final desktop = DesktopEnrolmentPlatform();
    ref.onDispose(desktop.dispose);
    return desktop;
  }
  final platform = PlatformEnrolmentPlatform();
  ref.onDispose(platform.dispose);
  return platform;
});

/// Holds an incoming `neopbx://enrol#...` deep link in memory until
/// [SignInScreen] consumes it, keeping the one-time secret out of router URLs.
final pendingEnrolmentLinkProvider = NotifierProvider<PendingEnrolmentLink, String?>(PendingEnrolmentLink.new);

class PendingEnrolmentLink extends Notifier<String?> {
  @override
  String? build() => null;

  void offer(String link) => state = link;

  String? take() {
    final current = state;
    if (current != null) state = null;
    return current;
  }
}

/// Tracks non-revoking reachability blocks (`403 address_not_allowed`, `429`,
/// `5xx`) per signed-in phone system so the shell can show a clear sentence
/// while keeping the install key and tokens intact.
final systemReachabilityProvider = NotifierProvider<SystemReachabilityController, Map<String, AppReachabilityBlock>>(
  SystemReachabilityController.new,
);

class SystemReachabilityController extends Notifier<Map<String, AppReachabilityBlock>> {
  @override
  Map<String, AppReachabilityBlock> build() => const {};

  void setBlock(String systemId, AppReachabilityBlock? block) {
    if (block == null) {
      if (!state.containsKey(systemId)) return;
      state = {
        for (final entry in state.entries)
          if (entry.key != systemId) entry.key: entry.value,
      };
      return;
    }
    if (state[systemId] == block) return;
    state = {...state, systemId: block};
  }
}

/// Current reachability block for [activeSystemProvider], or null when
/// reachable or signed out.
final activeReachabilityBlockProvider = Provider<AppReachabilityBlock?>((ref) {
  final active = ref.watch(activeSystemProvider);
  if (active == null || !active.signedIn) return null;
  return ref.watch(systemReachabilityProvider.select((blocks) => blocks[active.id]));
});

/// The phone's own address book, read on the device only with permission.
final deviceContactsProvider = Provider<DeviceContacts>((ref) => const PlatformDeviceContacts());

/// Clipboard access for dial pad paste and resume smart paste.
final dialClipboardProvider = Provider<DialClipboard>((ref) => const PlatformDialClipboard());

/// Plays call recordings through the earpiece or speaker with scrubbing.
final recordingAudioPlayerProvider = Provider<RecordingAudioPlayer>((ref) {
  final player = PlatformRecordingAudioPlayer(
    channel: isDesktopPlatform ? DesktopAudioChannel('org.neopbx.app/recording_audio') : null,
  );
  ref.listen(activeSystemProvider.select((s) => (s?.id, s?.signedIn, s?.username)), (prev, next) {
    if (prev != null && prev != next) {
      unawaited(player.stop());
    }
  });
  ref.onDispose(player.dispose);
  return player;
});

/// Live messages from the active phone system's shared `/ws/console-events`
/// socket, including synthetic [LiveMessage.resync] frames after reconnects.
final liveEventMessagesProvider = StreamProvider<LiveMessage>((ref) {
  final system = ref.watch(activeSystemProvider);
  return system != null && system.signedIn ? _liveMessages(ref, system.id) : const Stream<LiveMessage>.empty();
});

/// The same of one phone system, also while another one is active. It keeps that
/// connection open as long as somebody listens.
final systemLiveMessagesProvider = StreamProvider.autoDispose.family<LiveMessage, String>((ref, systemId) {
  final signedIn = ref.watch(phoneSystemsProvider.select((v) => v.value?.byId(systemId)?.signedIn ?? false));
  return signedIn ? _liveMessages(ref, systemId) : const Stream<LiveMessage>.empty();
});

Stream<LiveMessage> _liveMessages(Ref ref, String systemId) {
  final connection = ref.watch(connectionProvider(systemId)).value;
  if (connection == null) return const Stream<LiveMessage>.empty();
  final controller = StreamController<LiveMessage>();
  final socket = connection.liveEvents();
  final msgSub = socket.messages.listen((msg) {
    if (!controller.isClosed) controller.add(msg);
  });
  void handleState(LiveConnection conn) {
    if (conn.status == LiveStatus.signedOut) {
      unawaited(
        ref
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(
              systemId,
              reason: AppSignOutReason.refreshRefused,
              // Only this socket's session: a newer sign-in stays.
              session: connection.appSessionId == null ? null : (sessionId: connection.appSessionId!, keyId: ''),
            ),
      );
    }
  }

  final stateSub = socket.states.listen(handleState);
  final lease = connection.acquireLiveEvents();
  handleState(socket.state);
  ref.onDispose(() {
    unawaited(msgSub.cancel());
    unawaited(stateSub.cancel());
    unawaited(lease.release());
    unawaited(controller.close());
  });
  return controller.stream;
}

/// Per-phone-system cleanup callback invoked when a phone system is removed.
typedef SystemDataCleaner = Future<void> Function(String systemId);

/// Cleanup hooks run by [PhoneSystemsController.remove] to wipe feature-owned
/// caches, notifications and in-memory audio buffers for the removed system.
final systemDataCleanersProvider = Provider<List<SystemDataCleaner>>(
  (ref) => [
    (id) async {
      try {
        await ref.read(chatCacheStoreProvider).clearSystem(id);
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
    },
    (id) async {
      try {
        await ref.read(chatLocalNotifierProvider).cancelSystem(id);
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
    },
    (id) async {
      try {
        await ref.read(faxFilePlatformProvider).clear();
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
    },
  ],
);

final phoneSystemsRepositoryProvider = Provider<PhoneSystemsRepository>((ref) {
  late final PhoneSystemsRepository repo;
  repo = PhoneSystemsRepository(
    preferences: ref.watch(preferencesProvider),
    secrets: ref.watch(secretStoreProvider),
    allowPlainHttp: ref.watch(appConfigProvider).allowPlainHttp,
    // A refused delete that went through later: the notes of its session go.
    onEndedDeleted: (systemId, sessionId) async {
      try {
        await ref.read(spentTokenNotesProvider)?.drop(systemId, sessionId);
      } on Object {
        // A note of an ended session names a token never sent.
      }
    },
    // A sign-out the server has not had yet, sent again at the next start and on the retries
    revokeOnServer: (system, pair) => ref.read(sessionRevokerProvider)(repo, system, pair),
    // Its install key goes once no phone system here uses it
    onRevokePaid: (revoke) async {
      if (revoke.keyId.isEmpty) return;
      try {
        final systems = ref.read(phoneSystemsProvider).value?.systems ?? const <PhoneSystem>[];
        if (systems.any((s) => s.installKeyId == revoke.keyId)) return;
        await ref.read(installKeyStoreProvider).deleteKey(revoke.keyId);
      } on Object {
        // An install key left behind signs nothing the server still takes
      }
    },
  );
  ref.onDispose(repo.dispose);
  return repo;
});

/// Ends a session at its server for a sign-out ([endSessionAtServer]); tests answer for the server.
final sessionRevokerProvider =
    Provider<Future<bool> Function(PhoneSystemsRepository repo, PhoneSystem system, AppSessionCredentials pair)>(
      (ref) =>
          (repo, system, pair) => endSessionAtServer(ref, repo, system, pair),
    );

/// Ends [pair]'s session at [system]'s server through a connection of its own (the shared one
/// depends on the phone systems): true once the server answered that it ended, or that it was no
/// longer valid; false when it could not be asked in [PhoneSystemsController.serverSignOutDeadline]
/// or answered anything else. A renewal on the way uses [pair] and keeps the renewed pair for the
/// revoke ([PhoneSystemsRepository.keepToRevoke]).
Future<bool> endSessionAtServer(
  Ref ref,
  PhoneSystemsRepository repo,
  PhoneSystem system,
  AppSessionCredentials pair,
) async {
  final factory = ref.read(connectionFactoryProvider);
  if (factory is! HttpConnectionFactory) return false;
  final keyStore = ref.read(installKeyStoreProvider);
  // Without its install key no request of the session can be signed: owed until it expires
  if (!await keyStore.hasKey(pair.keyId)) return false;
  // The server refused the session's renewal: nothing of it is valid any more
  var refused = false;
  // The renewal ended here without an answer from the server: the session may still be valid
  var endedHere = false;
  var latest = pair;
  ServerConnection? temp;
  try {
    temp = factory.connectApp(
      systemId: system.id,
      address: system.address,
      session: pair,
      keyStore: keyStore,
      // The renewal uses the pair being signed out; the repository hands out no ended session
      readStored: () async => latest,
      // A renewed pair is kept for the revoke before it is used: its refresh token replaces the spent one
      writeStored: (next) async {
        await repo.keepToRevoke(system, next);
        latest = next;
        return true;
      },
      storeUnlocked: repo.secretsUnlocked,
      spentNotes: ref.read(spentTokenNotesProvider),
      onRevoked: (reason, error) async {
        if (reason == AppSignOutReason.refreshRefused && error != null) {
          refused = true;
        } else {
          endedHere = true;
        }
      },
      lock: ref.read(sessionRefreshLockProvider),
    );
    await temp.api.removeMyAppSession(sessionId: pair.sessionId).timeout(PhoneSystemsController.serverSignOutDeadline);
    return true;
  } on ApiException catch (error) {
    // Final only as the server said it: the session is gone (404) or not valid (401 token_invalid). A
    // refusal by the network (403 from an allow-list), a wait (408, 429), a server error or no answer:
    // owed
    if (refused) return true;
    if (endedHere) return false;
    return error.status == 404 || error.status == 401 && error.code == 'token_invalid';
  } on Object {
    return refused;
  } finally {
    temp?.close();
  }
}

/// The phone systems signed out here whose stored sign-in the secret store
/// has not deleted yet (a dismissed keyring prompt), by id. The app tries
/// again; Settings says so at the system.
final sessionDeleteFailuresProvider = NotifierProvider<SessionDeleteFailures, Set<String>>(SessionDeleteFailures.new);

class SessionDeleteFailures extends Notifier<Set<String>> {
  @override
  Set<String> build() {
    final failures = ref.watch(phoneSystemsRepositoryProvider).deleteFailures;
    void follow() => state = failures.value;
    failures.addListener(follow);
    ref.onDispose(() => failures.removeListener(follow));
    return failures.value;
  }
}

/// The session a sign-out or cleanup is for: captured when it starts, so it
/// never ends a newer sign-in to the same phone system.
typedef EndedSession = ({String sessionId, String keyId});

/// A sign-out that waits for the last call of its system to end (#1834): the server ended the session
/// (refused renewal, revoked), or the person asked for it during the call and can take it back while
/// the call lasts ([byPerson]).
@immutable
class PendingSignOut {
  const PendingSignOut({required this.reason, this.session, this.byPerson = false});

  final AppSignOutReason reason;
  final EndedSession? session;
  final bool byPerson;

  Map<String, Object?> toJson() => {
    'reason': reason.code,
    if (session != null) 'session_id': session!.sessionId,
    if (session != null) 'key_id': session!.keyId,
    'by_person': byPerson,
  };

  static PendingSignOut? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final sessionId = raw['session_id'];
    final keyId = raw['key_id'];
    return PendingSignOut(
      reason: AppSignOutReason.fromCode(raw['reason'] as String?),
      session: sessionId is String && keyId is String ? (sessionId: sessionId, keyId: keyId) : null,
      byPerson: raw['by_person'] == true,
    );
  }
}

/// The sign-outs that wait for their system's last call, by system. Saved in the preferences, so one
/// a restart cuts short is carried out at the next start (#1834).
final pendingSignOutsProvider = NotifierProvider<PendingSignOuts, Map<String, PendingSignOut>>(PendingSignOuts.new);

class PendingSignOuts extends Notifier<Map<String, PendingSignOut>> {
  /// The preference that holds them.
  static const key = 'sign_outs_after_call';

  @override
  Map<String, PendingSignOut> build() => const {};

  /// The ones a run before this one left, from the preferences.
  static Future<Map<String, PendingSignOut>> load(PreferencesStore prefs) async {
    try {
      final raw = jsonDecode(await prefs.getString(key) ?? '{}');
      if (raw is! Map) return const {};
      return {
        for (final e in raw.entries)
          if (e.key is String && PendingSignOut.fromJson(e.value) != null)
            e.key as String: PendingSignOut.fromJson(e.value)!,
      };
    } on Object {
      return const {};
    }
  }

  Future<void> put(String id, PendingSignOut pending) => _save({...state, id: pending});

  Future<void> remove(String id) async {
    if (!state.containsKey(id)) return;
    await _save({...state}..remove(id));
  }

  Future<void> _save(Map<String, PendingSignOut> next) async {
    state = Map.unmodifiable(next);
    final prefs = ref.read(preferencesProvider);
    try {
      if (next.isEmpty) {
        await prefs.remove(key);
      } else {
        await prefs.setString(key, jsonEncode({for (final e in next.entries) e.key: e.value.toJson()}));
      }
    } on Object {
      // Only a restart needs the note: the sign-out goes on in this run without it (#2479)
    }
  }
}

/// The phone systems with a call up here now (the call service sets it).
final systemsInCallProvider = NotifierProvider<SystemsInCall, Set<String>>(SystemsInCall.new);

/// The phone systems with an emergency call of the person up here now, also one that outlived its
/// session (the call service sets it).
final systemsInEmergencyProvider = NotifierProvider<SystemsInCall, Set<String>>(SystemsInCall.new);

/// The connections an emergency call still needs after the person signed out during it (#2598).
final heldConnectionsProvider = Provider<HeldConnections>((ref) {
  final held = HeldConnections();
  ref.onDispose(held.releaseAll);
  return held;
});

/// Keeps a phone system's connection open while [hold] is asked for it, so that the emergency call's
/// phone can connect again, as from Wi-Fi to mobile data.
class HeldConnections {
  final _ids = <String>{};
  final _kept = <String, ServerConnection>{};

  void hold(String systemId) => _ids.add(systemId);

  bool holds(String systemId) => _ids.contains(systemId);

  /// Takes a connection that is about to close; false when nothing holds it.
  bool keep(String systemId, ServerConnection connection) {
    if (!_ids.contains(systemId) || _kept.containsKey(systemId)) return false;
    _kept[systemId] = connection;
    return true;
  }

  void release(String systemId) {
    _ids.remove(systemId);
    if (_kept.remove(systemId) case final connection?) closeConnection(connection);
  }

  void releaseAll() => {..._ids, ..._kept.keys}.forEach(release);

  static void closeConnection(ServerConnection connection) {
    connection.cookies.clear();
    connection.close();
  }
}

class SystemsInCall extends Notifier<Set<String>> {
  @override
  Set<String> build() => const {};

  void set(Set<String> ids) => state = ids;
}

/// The phone systems on this phone and the active one.
final phoneSystemsProvider = AsyncNotifierProvider<PhoneSystemsController, PhoneSystems>(PhoneSystemsController.new);

/// Adds, switches, signs out and removes phone systems.
class PhoneSystemsController extends AsyncNotifier<PhoneSystems> {
  PhoneSystemsRepository get _repo => ref.read(phoneSystemsRepositoryProvider);
  final _signingOut = <String, Future<void>>{};

  PendingSignOuts get _pending => ref.read(pendingSignOutsProvider.notifier);

  @override
  Future<PhoneSystems> build() async {
    // The last call of a system with a sign-out waiting has ended: the call service took its phone away
    // in that same step, so no call is answered or placed before the sign-out (#1834)
    ref
      ..listen(systemsInCallProvider, (_, _) => _settlePending())
      ..listen(systemsInEmergencyProvider, (_, _) => _settlePending());
    final loaded = await _repo.load();
    // A sign-out that waited for a call when the app ended: no call is up now, so it is carried out, and
    // the app starts with the system signed out (#1834)
    final left = await PendingSignOuts.load(ref.read(preferencesProvider));
    // Deletes the keyring refused before (a sign-out, a removed system).
    unawaited(_repo.retryDeletes());
    var changed = false;
    final migrated = <PhoneSystem>[];
    for (final system in loaded.systems) {
      final pending = left[system.id];
      if (system.signedIn && pending != null && !await _replaced(system, pending)) {
        migrated.add(system.copyWith(signedIn: false, installKeyId: '', signedOutReason: pending.reason));
        changed = true;
      } else if (system.signedIn && await _repo.hasLegacyCookieSession(system)) {
        await _forgetQuietly(system);
        migrated.add(
          system.copyWith(signedIn: false, installKeyId: '', signedOutReason: AppSignOutReason.sessionMigrated),
        );
        changed = true;
      } else if (system.signedIn && await _repo.appSession(system) == null) {
        // Preferences survived without device-only Keychain/Keystore credentials
        // (for example after an iOS device backup restore): sign out cleanly.
        await _forgetQuietly(system);
        if (system.installKeyId.isNotEmpty) {
          await _deleteInstallKey(system.installKeyId);
        }
        migrated.add(
          system.copyWith(signedIn: false, installKeyId: '', signedOutReason: AppSignOutReason.refreshRefused),
        );
        changed = true;
      } else {
        migrated.add(system);
      }
    }
    if (left.isNotEmpty) {
      // The keyring, the install key and the server's sign-out after the start, as at the call's end
      unawaited(
        Future<void>.microtask(() async {
          for (final e in left.entries) {
            final system = loaded.byId(e.key);
            if (system == null) continue;
            await _finish(system, e.value);
          }
          await ref.read(preferencesProvider).remove(PendingSignOuts.key);
        }),
      );
    }
    if (!changed) return loaded;
    final next = PhoneSystems(List.unmodifiable(migrated), loaded.activeId);
    await _repo.save(next);
    return next;
  }

  /// Whether a sign-in after [pending] was noted replaced the session it is for: that one stays signed
  /// in. A store that can't be read leaves the sign-out standing.
  Future<bool> _replaced(PhoneSystem system, PendingSignOut pending) async {
    final ended = pending.session?.sessionId ?? '';
    if (ended.isEmpty) return false;
    final now = await _repo.sessionIdOf(system);
    return now != null && now != ended;
  }

  /// Carries out the sign-outs whose last call ended. One the person asked for also waits for an
  /// emergency call, out of their sight.
  void _settlePending() {
    final inCall = ref.read(systemsInCallProvider);
    final inEmergency = ref.read(systemsInEmergencyProvider);
    for (final MapEntry(key: id, value: pending) in ref.read(pendingSignOutsProvider).entries.toList()) {
      if (inCall.contains(id)) continue;
      if (pending.byPerson && inEmergency.contains(id)) {
        _signOutInSight(id);
      } else if (_carrying.add(id)) {
        unawaited(_carryOut(id, pending).whenComplete(() => _carrying.remove(id)));
      }
    }
  }

  final _carrying = <String>{};

  /// Adds to the person's waiting sign-out of [id] which session it is for, when this run has not read
  /// it yet: without it a start after a restart could not end that session.
  Future<void> _noteSession(String id) async {
    final noted = ref.read(pendingSignOutsProvider)[id];
    if (noted == null || noted.session != null) return;
    final session = await _sessionOf(id);
    if (!ref.mounted || session == null || session.sessionId.isEmpty || _carrying.contains(id)) return;
    if (!identical(ref.read(pendingSignOutsProvider)[id], noted)) return;
    await _pending.put(id, PendingSignOut(reason: noted.reason, session: session, byPerson: noted.byPerson));
  }

  /// Shows [id] signed out while its session lives on for the emergency call (#2598): until that is
  /// over it can connect again, and its hang-up arrives. The list is not saved, so a restart finds the
  /// system signed in, with the sign-out noted.
  void _signOutInSight(String id) {
    final now = state.value;
    if (now == null || !(now.byId(id)?.signedIn ?? false)) return;
    ref.read(heldConnectionsProvider).hold(id);
    state = AsyncData(
      PhoneSystems([for (final s in now.systems) s.id == id ? s.copyWith(signedIn: false) : s], now.activeId),
    );
  }

  /// The pending sign-out of [id], once its last call ended.
  Future<void> _carryOut(String id, PendingSignOut pending) async {
    try {
      if (pending.byPerson) {
        await _signOutNow(id);
      } else {
        await _markSignedOut(id, reason: pending.reason, session: pending.session);
      }
    } finally {
      // Only now: until the sign-out is through, the call service keeps the system's phone away
      // (an app that ended meanwhile keeps the note for its next start)
      if (ref.mounted && identical(ref.read(pendingSignOutsProvider)[id], pending)) await _pending.remove(id);
    }
  }

  /// A sign-out a run before this one left waiting, for [system] as the list had it then.
  Future<void> _finish(PhoneSystem system, PendingSignOut pending) async {
    final ended = pending.session ?? _repo.knownSession(system) ?? (sessionId: '', keyId: system.installKeyId);
    if (!await _repo.endSession(system, sessionId: ended.sessionId, readPairToEnd: pending.byPerson)) return;
    var owed = false;
    if (pending.byPerson) {
      // Owed until the server answered, as a sign-out at once (#1833)
      await _oweQuietly(system, sessionId: ended.sessionId, keyId: ended.keyId);
      var read = true;
      AppSessionCredentials? pair;
      try {
        pair = await _repo.pairToEnd(system, sessionId: ended.sessionId);
      } on Object {
        read = false;
      }
      if (pair != null) {
        owed = await _signOutOnServer(system, pair);
      } else if (read) {
        await _repo.revokePaid(system, ended.sessionId, quiet: true).catchError((Object _) {});
      } else {
        owed = true;
      }
    }
    await _deleteEnded(system);
    if (owed) _repo.retryLater();
    if (!owed && ended.keyId.isNotEmpty && ended.keyId != _repo.boundKeyId(system)) {
      await _deleteInstallKey(ended.keyId);
    }
    if (!ref.mounted || _repo.isBound(system)) return;
    await _wipeSystemData(system.id, clearPrefsAndSecrets: true, stopActiveMedia: false);
  }

  /// Takes back the person's own sign-out while the call lasts (#1834); one the server asked for stays.
  Future<void> keepSignedIn(String id) async {
    final pending = ref.read(pendingSignOutsProvider)[id];
    if (pending == null || !pending.byPerson) return;
    await _pending.remove(id);
  }

  Future<PhoneSystems> _current() async => state.value ?? await future;

  /// Ends [system]'s session here; a delete the store refuses is tried
  /// again by the repository and shown in Settings.
  Future<bool> _forgetQuietly(PhoneSystem system, {String? sessionId}) async {
    if (!await _repo.endSession(system, sessionId: sessionId)) return false;
    await _deleteEnded(system);
    return true;
  }

  /// Deletes the pair of [system]'s ended session ([PhoneSystemsRepository.endSession]
  /// first), then its notes of spent tokens (#1189). Under the refresh lock:
  /// a renewal still under way, and its note, end first. When the lock does
  /// not come in time (an unlock prompt held by a renewal), the keyring
  /// queue still keeps that renewal's write before the delete, and the
  /// notes go only after a delete that went through.
  Future<void> _deleteEnded(PhoneSystem system) async {
    Future<void> run() async {
      String? sessionId;
      try {
        sessionId = await _repo.endedSessionOf(system);
        await _repo.deleteEnded(system);
      } on SessionDeleteFailed {
        // Tried again by the repository and shown in Settings; its notes go
        // with that delete.
        return;
      }
      if (sessionId != null && sessionId.isNotEmpty) await _dropSpentNotes(system.id, sessionId);
    }

    try {
      await ref.read(sessionRefreshLockProvider).runExclusive(system.id, run);
    } on ApiException {
      await run();
    }
  }

  /// No note of [sessionId]'s tokens is on disk any more; a damaged file
  /// goes too.
  Future<void> _dropSpentNotes(String systemId, String sessionId) async {
    try {
      await ref.read(spentTokenNotesProvider)?.drop(systemId, sessionId);
    } on Object {
      // A note that stays names a token of an ended session: never sent.
    }
  }

  Future<void> _set(PhoneSystems value) async {
    state = AsyncData(value);
    await _repo.save(value);
  }

  /// Adds [system] signed in with a DPoP [session], or replaces the one with
  /// its id or address (signing in again), and makes it the active one.
  Future<void> addAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final now = await _current();
    final same = now.systems.where((s) => s.id == system.id || s.address == system.address).firstOrNull;
    final stored = (same == null ? system : system.withId(same.id)).copyWith(
      signedIn: true,
      installKeyId: session.keyId,
      signedOutReason: AppSignOutReason.none,
    );
    final oldKeyId = same?.installKeyId ?? '';
    // The sessions before this one here: the one signed in, and one that
    // ended whose pair the keyring has not deleted yet.
    final oldSessions = <String>{};
    if (same != null) {
      try {
        oldSessions.addAll([?await _repo.sessionIdOf(stored), ?await _repo.endedSessionOf(stored)]);
      } on Object {
        // Their notes stay; they name tokens of sessions that ended.
      }
    }
    // Stored first. Until it is committed below, everything stays as it was
    // (an open connection keeps its pair and install key), and a write the
    // store refuses leaves it so.
    await _repo.stageAppSession(stored, session);
    final PhoneSystems latest;
    try {
      if (same != null && same.username != stored.username) {
        await _wipeSystemData(stored.id, clearPrefsAndSecrets: true, stopActiveMedia: now.activeId == stored.id);
      }
      // Into the list as it is now: a change made while the keyring waited
      // (another system removed) stays.
      latest = await _current();
    } on Object {
      // The sign-in failed after its pair was staged: the session before stays as it was, and its
      // renewals are stored again instead of waiting for a commit that never comes (#1833)
      await _repo.dropStaged(stored, session);
      rethrow;
    }
    final list = [
      for (final s in latest.systems)
        if (s.id == stored.id) stored else s,
      if (latest.byId(stored.id) == null) stored,
    ];
    if (now.systems.isEmpty) {
      final prefs = ref.read(preferencesProvider);
      if (await prefs.getString('first_run_done') != 'true') {
        await prefs.setString('first_run_pending', 'true');
      }
    }
    ref.read(systemReachabilityProvider.notifier).setBlock(stored.id, null);
    // The new pair and its install key become visible in one step: from
    // here a sign-out or a renewal of the session before passes it by.
    final committing = _repo.commitAppSession(stored, session);
    // A sign-out that waits for a call's end was for the session before: signing in again takes it back
    await _pending.remove(stored.id);
    // The old session's connection, held for an emergency call, goes with it
    ref.read(heldConnectionsProvider).release(stored.id);
    await _set(PhoneSystems(List.unmodifiable(list), stored.id));
    await committing;
    // The sessions before are replaced in the keyring: their notes go, a
    // damaged file too. The new session's notes are its own and stay.
    for (final old in oldSessions) {
      if (old.isNotEmpty && old != session.sessionId) await _dropSpentNotes(stored.id, old);
    }
    if (oldKeyId.isNotEmpty && oldKeyId != session.keyId && oldKeyId != _repo.boundKeyId(stored)) {
      await _deleteInstallKey(oldKeyId);
    }
  }

  /// Adds [system] signed in with [cookies], or replaces the one with its
  /// id or address (signing in again), and makes it the active one.
  Future<void> add(PhoneSystem system, CookieJar cookies) async {
    final now = await _current();
    final same = now.systems.where((s) => s.id == system.id || s.address == system.address).firstOrNull;
    final stored = same == null ? system : system.withId(same.id);
    if (same != null && same.username != stored.username) {
      await _wipeSystemData(stored.id, clearPrefsAndSecrets: true, stopActiveMedia: now.activeId == stored.id);
    }
    await _repo.saveSession(stored, cookies);
    final list = [
      for (final s in now.systems)
        if (s.id == stored.id) stored else s,
      if (same == null) stored,
    ];
    if (now.systems.isEmpty) {
      final prefs = ref.read(preferencesProvider);
      if (await prefs.getString('first_run_done') != 'true') {
        await prefs.setString('first_run_pending', 'true');
      }
    }
    await _set(PhoneSystems(List.unmodifiable(list), stored.id));
  }

  /// Changes what the app knows about [system] (its name, the person's
  /// extension), not its session.
  Future<void> updateSystem(PhoneSystem system) async {
    final now = await _current();
    await _set(PhoneSystems([for (final s in now.systems) s.id == system.id ? system : s], now.activeId));
  }

  /// Renames one phone system on this phone only.
  Future<void> rename(String id, String name) async {
    final trimmed = name.trim();
    if (trimmed.isEmpty) return;
    final now = await _current();
    final system = now.byId(id);
    if (system == null) return;
    await updateSystem(system.copyWith(name: trimmed));
  }

  /// Moves the phone system at [oldIndex] to [newIndex].
  Future<void> reorder(int oldIndex, int newIndex) async {
    final now = await _current();
    if (oldIndex < 0 || oldIndex >= now.systems.length) return;
    if (newIndex < 0 || newIndex >= now.systems.length || oldIndex == newIndex) return;
    final list = [...now.systems];
    final moved = list.removeAt(oldIndex);
    list.insert(newIndex, moved);
    await _set(PhoneSystems(List.unmodifiable(list), now.activeId));
  }

  /// Records a preference key belonging to [systemId] so [remove] clears it.
  static Future<void> registerSystemKey(PreferencesStore prefs, String systemId, String key) =>
      _registerIndexKey(prefs, 'system_keys.$systemId', key);

  /// Records a [SecretStore] key belonging to [systemId] (such as per-system
  /// SIP credentials) so [remove] deletes it from the keychain or keystore.
  static Future<void> registerSystemSecretKey(PreferencesStore prefs, String systemId, String key) =>
      _registerIndexKey(prefs, 'system_secret_keys.$systemId', key);

  static Future<void> _registerIndexKey(PreferencesStore prefs, String indexKey, String key) async {
    final raw = await prefs.getString(indexKey);
    final keys = <String>{};
    if (raw != null && raw.isNotEmpty) {
      try {
        final decoded = jsonDecode(raw);
        if (decoded is List) keys.addAll(decoded.whereType<String>());
      } on FormatException {
        // Replace corrupt index cleanly.
      }
    }
    if (keys.add(key)) {
      await prefs.setString(indexKey, jsonEncode(keys.toList()));
    }
  }

  static Future<List<String>> _readAndClearIndex(PreferencesStore prefs, String indexKey) async {
    final raw = await prefs.getString(indexKey);
    final keys = <String>[];
    if (raw != null && raw.isNotEmpty) {
      try {
        final decoded = jsonDecode(raw);
        if (decoded is List) keys.addAll(decoded.whereType<String>());
      } on FormatException {
        // Ignore corrupt index and still remove it.
      }
    }
    try {
      await prefs.remove(indexKey);
    } on Object {
      // What it names is deleted all the same
    }
    return keys;
  }

  Future<void> setActive(String id) async {
    final now = await _current();
    if (now.byId(id) == null) return;
    await _set(PhoneSystems(now.systems, id));
  }

  Future<void> _deleteInstallKey(String keyId) async {
    if (keyId.isEmpty) return;
    try {
      await ref.read(installKeyStoreProvider).deleteKey(keyId);
    } on Object {
      // Best-effort when no platform binding exists in bare unit tests.
    }
  }

  /// Ends [pair]'s session at the server; one the server did not answer is owed and sent again at the
  /// next start and on the retries ([PhoneSystemsRepository.payRevokes]), with its pair kept in the
  /// secret store. True when it is owed: its install key stays until then.
  Future<bool> _signOutOnServer(PhoneSystem system, AppSessionCredentials pair) async {
    try {
      return await _repo.revokeNow(system, pair);
    } on Object {
      return true;
    }
  }

  /// Signs out on the server (when it answers) and wipes the session, install
  /// key, SIP credentials and cached account data. The phone system stays in
  /// the list, signed out. Done once the stored sign-in is deleted; when the
  /// keyring refuses that, the system is signed out all the same and
  /// [sessionDeleteFailuresProvider] has it.
  Future<void> signOut(String id) async {
    // During a call it waits for the call's end, and the person can take it back until then (#1834).
    // During an emergency call only that call is left at once (#2598)
    if (ref.read(systemsInCallProvider).contains(id) || ref.read(systemsInEmergencyProvider).contains(id)) {
      final waiting = ref.read(pendingSignOutsProvider)[id];
      // One the server asked for goes all the same; the person's own adds nothing to it
      if (waiting == null) {
        final system = (await _current()).byId(id);
        final known = system == null ? null : _repo.knownSession(system);
        await _pending.put(id, PendingSignOut(reason: AppSignOutReason.none, session: known, byPerson: true));
      }
      _settlePending();
      if (waiting == null) await _noteSession(id);
      return;
    }
    await _signOutNow(id);
  }

  Future<void> _signOutNow(String id) async {
    final now = await _current();
    final system = now.byId(id);
    if (system == null) return;
    // Signed out in the list first, from what this process knows: a keyring that waits at its unlock
    // prompt does not hold the sign-out, and the pair for the server's sign-out is read after (#1833)
    final held = _repo.heldPair(system);
    final known = _repo.knownSession(system);
    final EndedSession ended = held != null
        ? (sessionId: held.sessionId, keyId: held.keyId)
        : known ?? (sessionId: '', keyId: system.installKeyId);
    await _markSignedOut(
      id,
      reason: AppSignOutReason.none,
      session: ended,
      askStore: false,
      tellServer: true,
      held: held,
    );
  }

  /// The server ended or refused the session: wipe credentials, install key
  /// and cached account data here. Only for [session], or the one signed in
  /// when this starts: a newer sign-in to the same system stays.
  ///
  /// One the app finds by itself (a refused renewal, a revoked session)
  /// never ends a call: while a call is up on the system, it keeps its call
  /// engine and its connection, says that the person signs in again after
  /// the call, and signs out once the last call has ended. One the person
  /// asks for ([byPerson]) goes at once.
  Future<void> markSignedOut(
    String id, {
    AppSignOutReason reason = AppSignOutReason.none,
    EndedSession? session,
    bool byPerson = false,
  }) async {
    if (!byPerson && ref.read(systemsInCallProvider).contains(id)) {
      // The newest wins: a session that ended after another during the same call is the one to end (#1834)
      await _pending.put(id, PendingSignOut(reason: reason, session: session));
      ref
          .read(systemReachabilityProvider.notifier)
          .setBlock(id, const AppReachabilityBlock(kind: AppReachabilityKind.signInAfterCall));
      return;
    }
    await _pending.remove(id);
    return _markSignedOut(id, reason: reason, session: session);
  }

  Future<void> _markSignedOut(
    String id, {
    required AppSignOutReason reason,
    EndedSession? session,
    bool askStore = true,
    bool tellServer = false,
    AppSessionCredentials? held,
  }) async {
    final ended = session ?? await _sessionOf(id);
    final key = '$id ${ended?.sessionId}';
    var inflight = _signingOut[key];
    // A sign-out of the session this run never read (the button after a start) and one of the same
    // system's session by its id (the connection's) are one, unless a sign-in since is signed in
    final system = state.value?.byId(id);
    if (inflight == null && system != null && !_repo.isBound(system)) {
      inflight = ended?.sessionId == ''
          ? _signingOut.entries.where((e) => e.key.startsWith('$id ')).firstOrNull?.value
          : _signingOut['$id '];
    }
    if (inflight != null) return inflight;
    final work = _doMarkSignedOut(
      id,
      reason: reason,
      ended: ended,
      askStore: askStore,
      tellServer: tellServer,
      held: held,
    );
    _signingOut[key] = work;
    try {
      await work;
    } finally {
      _signingOut.removeWhere((k, v) => k == key && identical(v, work));
      if (ref.mounted) ref.read(heldConnectionsProvider).release(id);
    }
  }

  /// The session [id] is signed in with here now, read inside its own error
  /// handling: a store that can't be read leaves what this process knows.
  Future<EndedSession?> _sessionOf(String id) async {
    final system = (await _current()).byId(id);
    if (system == null) return null;
    String? sessionId;
    try {
      sessionId = await _repo.sessionIdOf(system);
    } on Object {
      sessionId = null;
    }
    return (sessionId: sessionId ?? '', keyId: _repo.boundKeyId(system) ?? system.installKeyId);
  }

  /// How long a sign-out or a removal waits for the server's answer. The
  /// phone system is signed out here before it asks.
  static const serverSignOutDeadline = Duration(seconds: 10);

  Future<void> _doMarkSignedOut(
    String id, {
    required AppSignOutReason reason,
    required EndedSession? ended,
    bool askStore = true,
    bool tellServer = false,
    AppSessionCredentials? held,
  }) async {
    final now = await _current();
    if (!ref.mounted) return;
    final system = now.byId(id);
    if (system == null) return;
    final keyId = ended?.keyId ?? '';
    // Ended before anything else: from here nothing hands its pair out, also
    // after a new start, and a renewal of it is not stored.
    final ours = await _repo.endSession(
      system,
      sessionId: ended?.sessionId,
      askStore: askStore,
      readPairToEnd: tellServer && held == null,
    );
    if (!ours) {
      // A newer sign-in replaced the session: only this one's own install
      // key goes, and a line that the session before ended during a call
      // does not stay on the new one.
      final reachability = ref.read(systemReachabilityProvider.notifier);
      if (ref.read(systemReachabilityProvider)[id]?.kind == AppReachabilityKind.signInAfterCall) {
        reachability.setBlock(id, null);
      }
      if (keyId.isNotEmpty && keyId != _repo.boundKeyId(system)) await _deleteInstallKey(keyId);
      return;
    }
    final endedId = ended?.sessionId ?? '';
    // Owed until the server answered, also when the app ends at the unlock prompt (#1833)
    if (tellServer) await _oweQuietly(system, sessionId: endedId, keyId: keyId);
    // Signed out in the list before anything is deleted: whatever fails
    // after this, the app shows the system signed out.
    await _saveSignedOut(id, reason);
    var owed = false;
    AppSessionCredentials? pair;
    if (tellServer) {
      // The pair for the server's sign-out: what this process holds, else the store's, read in the
      // account's queue when the session ended, now that the list shows the system signed out
      var read = true;
      try {
        pair = await _repo.pairToEnd(system, sessionId: endedId, held: held);
      } on Object {
        read = false;
      }
      if (pair != null) {
        owed = await _signOutOnServer(system, pair);
      } else if (read) {
        // Nothing stored to end it with
        await _repo.revokePaid(system, endedId, quiet: true).catchError((Object _) {});
      } else {
        // The pair stays in the store: kept from the session's item before that goes
        owed = true;
      }
    }
    await _deleteEnded(system);
    if (owed) _repo.retryLater();
    // A session this run had not read: its notes go with the pair the sign-out read (#1189)
    if (endedId.isEmpty && pair != null && !_repo.isBound(system)) await _dropSpentNotes(id, pair.sessionId);
    final owedKey = owed ? (pair?.keyId ?? keyId) : '';
    if (keyId.isNotEmpty && keyId != owedKey && keyId != _repo.boundKeyId(system)) await _deleteInstallKey(keyId);
    if (system.installKeyId.isNotEmpty &&
        system.installKeyId != keyId &&
        system.installKeyId != owedKey &&
        !_repo.isBound(system)) {
      await _deleteInstallKey(system.installKeyId);
    }
    // A sign-in that came in the meantime keeps its data and stays signed in.
    if (!ref.mounted || _repo.isBound(system)) return;
    await _wipeSystemData(id, clearPrefsAndSecrets: true, stopActiveMedia: now.activeId == id);
  }

  /// Records a revoke owed; a store that refuses leaves it to the retries of the delete.
  Future<void> _oweQuietly(PhoneSystem system, {required String sessionId, required String keyId}) async {
    try {
      await _repo.oweRevoke(system, sessionId: sessionId, keyId: keyId);
    } on Object {
      // The sign-out goes on: the server call below is still made
    }
  }

  /// Saves [id] signed out with [reason], unless a sign-in came since.
  Future<void> _saveSignedOut(String id, AppSignOutReason reason) async {
    // The list as it is now, with no await before the save: sign-outs of several systems at once
    // each keep the others'
    final latest = state.value ?? await _current();
    if (!ref.mounted) return;
    final current = latest.byId(id);
    if (current == null || _repo.isBound(current)) return;
    ref.read(systemReachabilityProvider.notifier).setBlock(id, null);
    if (!current.signedIn && current.signedOutReason == reason && current.installKeyId.isEmpty) return;
    try {
      await _set(
        PhoneSystems([
          for (final s in latest.systems)
            s.id == id ? s.copyWith(signedIn: false, installKeyId: '', signedOutReason: reason) : s,
        ], latest.activeId),
      );
    } on Object {
      // Signed out in this run all the same; the server's sign-out and the deletes still have to go (#2479)
    }
  }

  /// Signs out, clears per-system data and install key on this phone, and
  /// removes the system. Bound to the session it starts with: when the
  /// person signs in again at this address meanwhile, the system stays.
  Future<void> remove(String id) async {
    final before = await _current();
    final system = before.byId(id);
    final wasActive = before.activeId == id;
    if (system != null) {
      AppSessionCredentials? stored;
      var read = true;
      try {
        stored = await _repo.appSession(system);
      } on Object {
        stored = null;
        read = false;
      }
      final ended = stored == null ? await _sessionOf(id) : (sessionId: stored.sessionId, keyId: stored.keyId);
      final keyId = ended?.keyId ?? '';
      var owed = false;
      if (stored != null) {
        await _oweQuietly(system, sessionId: stored.sessionId, keyId: stored.keyId);
        owed = await _signOutOnServer(system, stored);
      } else if (!read && ended != null) {
        // The pair stays in the store: kept from the session's item before that goes
        await _oweQuietly(system, sessionId: ended.sessionId, keyId: keyId);
        owed = true;
      }
      if (!await _repo.endSession(system, sessionId: ended?.sessionId)) {
        if (keyId.isNotEmpty && !owed && keyId != _repo.boundKeyId(system)) await _deleteInstallKey(keyId);
        return;
      }
      await _deleteEnded(system);
      if (keyId.isNotEmpty && !owed && keyId != _repo.boundKeyId(system)) await _deleteInstallKey(keyId);
      if (system.installKeyId.isNotEmpty &&
          system.installKeyId != keyId &&
          !(owed && keyId.isEmpty) &&
          !_repo.isBound(system)) {
        await _deleteInstallKey(system.installKeyId);
      }
      if (_repo.isBound(system)) return;
    }
    await _wipeSystemData(id, clearPrefsAndSecrets: true, stopActiveMedia: wasActive);
    if (system != null && _repo.isBound(system)) return;
    ref.read(systemReachabilityProvider.notifier).setBlock(id, null);
    final now = await _current();
    if (system != null && _repo.isBound(system)) return;
    final rest = now.systems.where((s) => s.id != id).toList();
    final active = now.activeId == id ? rest.firstOrNull?.id : now.activeId;
    await _set(PhoneSystems(List.unmodifiable(rest), active));
  }

  Future<void> _wipeSystemData(String id, {required bool clearPrefsAndSecrets, required bool stopActiveMedia}) async {
    if (clearPrefsAndSecrets) {
      final prefs = ref.read(preferencesProvider);
      for (final key in [...await _readAndClearIndex(prefs, 'system_keys.$id'), 'recent_seen:$id', 'favourites:$id']) {
        try {
          await prefs.remove(key);
        } on Object {
          // The secrets, the chat cache and the media below go all the same (#2479)
        }
      }
      // One the store refuses is tried again, also at the next start.
      for (final secretKey in await _readAndClearIndex(prefs, 'system_secret_keys.$id')) {
        await _repo.deleteSecret(id, secretKey);
      }
    }
    for (final cleaner in ref.read(systemDataCleanersProvider)) {
      await cleaner(id);
    }
    if (stopActiveMedia) {
      try {
        await ref.read(chatPlatformProvider).clearTemporaryFiles();
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
      try {
        await ref.read(voicemailPlayerProvider).stop();
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
      try {
        await ref.read(recordingAudioPlayerProvider).stop();
      } on Object {
        // Best-effort when no platform binding exists in bare unit tests.
      }
    }
  }
}

/// The connection to a signed-in phone system, null while it is signed out.
/// It is made again only when the system's address, sign-in, user or install
/// key changes.
final connectionProvider = FutureProvider.family<ServerConnection?, String>((ref, id) async {
  if (!ref.read(phoneSystemsProvider).hasValue) {
    try {
      await ref.read(phoneSystemsProvider.future);
    } on Object {
      // Made again once the phone systems could be read
      ref.watch(phoneSystemsProvider.select((v) => v.hasValue));
      rethrow;
    }
  }
  // Not selectAsync, which says a change a moment later: whoever asked right after a sign-in got the
  // connection of before, null after a sign-out, and the phone never registered (#3059)
  final key = ref.watch(
    phoneSystemsProvider.select((v) {
      final s = v.value?.byId(id);
      return s == null ? null : (s.address.origin, s.signedIn, s.username, s.installKeyId);
    }),
  );
  if (key == null || !key.$2) return null;
  final system = ref.read(phoneSystemsProvider).requireValue.byId(id)!;
  final repo = ref.read(phoneSystemsRepositoryProvider);
  final appSession = await repo.appSession(system);
  if (appSession == null) return null;
  final factory = ref.read(connectionFactoryProvider);
  if (factory is! HttpConnectionFactory) return null;
  final connection = factory.connectApp(
    systemId: id,
    address: system.address,
    session: appSession,
    keyStore: ref.read(installKeyStoreProvider),
    readStored: () => repo.appSession(system),
    writeStored: (next) => repo.saveAppSession(system, next),
    storeUnlocked: repo.secretsUnlocked,
    spentNotes: ref.read(spentTokenNotesProvider),
    onRevoked: (reason, _) async {
      if (!ref.mounted) return;
      await ref
          .read(phoneSystemsProvider.notifier)
          .markSignedOut(id, reason: reason, session: (sessionId: appSession.sessionId, keyId: appSession.keyId));
    },
    onReachabilityChanged: (block) {
      if (!ref.mounted) return;
      ref.read(systemReachabilityProvider.notifier).setBlock(id, block);
    },
    lock: ref.read(sessionRefreshLockProvider),
    refreshGate: ref.read(refreshGateProvider),
  );
  final held = ref.read(heldConnectionsProvider);
  ref.onDispose(() {
    if (!held.keep(id, connection)) HeldConnections.closeConnection(connection);
  });
  // A sign-out a server did not answer before is sent again with each new connection (#1833)
  unawaited(repo.payRevokes().catchError((Object _) => false));
  return connection;
});

/// The phone system the app shows.
final activeSystemProvider = Provider<PhoneSystem?>((ref) => ref.watch(phoneSystemsProvider).value?.active);

/// The connection of [activeSystemProvider].
final activeConnectionProvider = FutureProvider<ServerConnection?>((ref) async {
  final id = ref.watch(activeSystemProvider.select((s) => s?.id));
  if (id == null) return null;
  return ref.watch(connectionProvider(id).future);
});

/// The time before a country that could not be read is asked for again.
const countryReadAgain = Duration(seconds: 30);

/// The country of the phone system in use, whose rules its people's numbers
/// follow; null while it is not known.
final systemCountryProvider = FutureProvider<String?>((ref) async {
  String? country;
  ref.listen(liveEventMessagesProvider, (_, next) {
    final type = next.value?.type;
    if (type == LiveMessage.emergencyChanged || (type == LiveMessage.resync && country == null)) {
      ref.invalidateSelf();
    }
  });
  final connection = await ref.watch(activeConnectionProvider.future);
  if (connection == null) return null;
  try {
    return country = (await connection.api.getEmergencyNumbers()).country;
  } on Object {
    if (ref.mounted) ref.onDispose(Timer(countryReadAgain, ref.invalidateSelf).cancel);
    return null;
  }
});

/// Reads a typed address with the build's http rule.
(ServerAddress?, AddressProblem?) parseAddress(Ref ref, String input) =>
    ServerAddress.parse(input, allowPlainHttp: ref.read(appConfigProvider).allowPlainHttp);

/// Notes of the refresh tokens sent while the pair after them is not stored
/// yet (#1189): a file in the app's folder on a computer, the preferences on
/// a phone.
final spentTokenNotesProvider = Provider<SpentTokenNotes?>((ref) {
  if (!isDesktopPlatform) {
    final prefs = ref.watch(preferencesProvider);
    return PreferencesSpentTokenNotes(
      get: prefs.getString,
      set: (key, value) => value == null ? prefs.remove(key) : prefs.setString(key, value),
      report: logSpentNotesProblem,
    );
  }
  final dir = ref.watch(desktopAppDirectoryProvider);
  return dir == null
      ? null
      : FileSpentTokenNotes('$dir${Platform.pathSeparator}session-notes', report: logSpentNotesProblem);
});

/// A problem of the notes of spent tokens, in the app's log (a computer's).
void logSpentNotesProblem(SpentNotesProblem problem, Object? error) {
  appLog?.log('session_notes', {'problem': problem.name, ...?(error == null ? null : errorFields(error))});
}

/// The app's own folder on a computer (its log, the notes of spent tokens);
/// null on a phone.
final desktopAppDirectoryProvider = Provider<String?>((ref) => isDesktopPlatform ? desktopAppDirectory() : null);
