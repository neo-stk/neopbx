import 'dart:async';
import 'dart:convert';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/app_security.dart';
import 'package:neopbx/core/platform/device_contacts.dart';
import 'package:neopbx/core/platform/diagnostics_exporter.dart';
import 'package:neopbx/core/platform/dial_clipboard.dart';
import 'package:neopbx/core/platform/enrolment_platform.dart';
import 'package:neopbx/core/platform/install_key.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/contacts/contacts_providers.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_controller.dart';
import 'package:neopbx/features/desktop/message_notifications.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/dialpad/dial_contacts.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/fax/fax_files.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/fax/fax_scan.dart';
import 'package:neopbx/features/push/phone_checks.dart';
import 'package:neopbx/features/push/push_providers.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/settings/account_security_repository.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/forwarding_repository.dart';
import 'package:neopbx/features/status/status_repository.dart';
import 'package:neopbx/features/team/team_providers.dart';
import 'package:neopbx/features/team/team_repository.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_recorder.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';
import 'package:neopbx/l10n/l10n.dart';
import 'package:telecom/telecom.dart' as tc;

import 'memory_install_key.dart';

/// No hang-up waits for a server.
class NoWaitingHangups implements WaitingHangups {
  const NoWaitingHangups();

  @override
  bool get hasPendingHangups => false;

  @override
  Stream<bool> get pendingChanges => const Stream.empty();

  @override
  Future<bool> sendWaitingHangups(Duration limit) async => true;
}

/// In-memory [EnrolmentPlatform] for tests.
class FakeEnrolmentPlatform implements EnrolmentPlatform {
  FakeEnrolmentPlatform({this.initialLink, this.qrResult, this.fileResult, this.qrError, this.fileError});

  String? initialLink;
  String? qrResult;
  String? fileResult;
  EnrolmentPlatformFailure? qrError;
  EnrolmentPlatformFailure? fileError;
  int scanCalls = 0;
  int pickFileCalls = 0;
  final _links = StreamController<String>.broadcast();

  void emitLink(String raw) => _links.add(raw);

  @override
  Future<String?> scanQrCode() async {
    scanCalls++;
    if (qrError != null) throw EnrolmentPlatformException(qrError!);
    return qrResult;
  }

  @override
  Future<String?> pickSetupFile() async {
    pickFileCalls++;
    if (fileError != null) throw EnrolmentPlatformException(fileError!);
    return fileResult;
  }

  @override
  Future<String?> takeInitialLink() async {
    final link = initialLink;
    initialLink = null;
    return link;
  }

  @override
  Stream<String> get incomingLinks => _links.stream;

  Future<void> dispose() => _links.close();
}

/// Builds test [AppSessionCredentials] for [systemId].
AppSessionCredentials testAppSession({
  String systemId = 'fernhill',
  String sessionId = 'sess-1',
  String? keyId,
  String? accessToken,
  String? refreshToken,
  DateTime? accessExpiresAt,
  DateTime? refreshExpiresAt,
}) {
  final now = DateTime.now().toUtc();
  return AppSessionCredentials(
    sessionId: sessionId,
    keyId: keyId ?? 'key-$systemId',
    accessToken: accessToken ?? 'npa_${'a' * 64}',
    refreshToken: refreshToken ?? 'npr_${'b' * 64}',
    accessExpiresAt: accessExpiresAt ?? now.add(const Duration(minutes: 10)),
    refreshExpiresAt: refreshExpiresAt ?? now.add(const Duration(days: 90)),
  );
}

/// A phone system of the sample company, signed in.
PhoneSystem fernhill({bool signedIn = true}) => PhoneSystem(
  id: 'fernhill',
  address: ServerAddress.parse('pbx.fernhill.example').$1!,
  name: 'Fernhill IT',
  version: '0.0.92',
  username: 'e2e_owner',
  displayName: 'Clara Fernhill',
  extension: '200',
  signedIn: signedIn,
  installKeyId: signedIn ? 'key-fernhill' : '',
);

/// Stores that already hold [systems], the first one active.
(MemoryPreferencesStore, MemorySecretStore) storesWith(List<PhoneSystem> systems) {
  final prefs = MemoryPreferencesStore({
    PhoneSystemsRepository.key: jsonEncode({
      'systems': [for (final s in systems) s.toJson()],
      'active': systems.isEmpty ? null : systems.first.id,
    }),
  });
  final secrets = MemorySecretStore({
    for (final s in systems)
      if (s.signedIn)
        s.sessionKey: testAppSession(
          systemId: s.id,
          keyId: s.installKeyId.isNotEmpty ? s.installKeyId : 'key-${s.id}',
        ).encode(),
  });
  return (prefs, secrets);
}

/// Pumps the whole app at [size] with [systems] on the phone.
Future<ProviderContainer> pumpApp(
  WidgetTester tester, {
  List<PhoneSystem>? systems,
  Size size = const Size(390, 844),
  List<Override> overrides = const [],
  StatusRepository? statusRepository,
  ForwardingRepository? forwardingRepository,
  AccountSecurityRepository? accountSecurityRepository,
  AppPermissions? appPermissions,
  BiometricAuthenticator? biometricAuthenticator,
  AppSwitcherShield? appSwitcherShield,
  DiagnosticsExporter? diagnosticsExporter,
  CallAudioService? callAudioService,
  InstallKeyStore? installKeyStore,
  EnrolmentPlatform? enrolmentPlatform,
  DialClipboard? dialClipboard,
  Map<String, String> extraPrefs = const {},
  bool includeVoicemailDefaults = true,
  double textScale = 1,
  Locale? locale,
  double pixelRatio = 3,
  bool dark = false,
  ChatRepository? Function(String systemId)? chatRepositoryFor,
  ChatCacheStore? chatCache,
  ChatLocalNotifier? chatNotifier,
  ChatPlatform? chatPlatform,
  FaxRepository? faxRepository,
  // Fax over the phone system's connection, as in the app, instead of [faxRepository].
  bool connectedFax = false,
  FaxFilePlatform? faxFiles,
  FaxScanner? faxScanner,
}) async {
  tester.view
    ..physicalSize = size * pixelRatio
    ..devicePixelRatio = pixelRatio;
  // The app is in front of the person, as a real screen says at its start
  if (tester.binding.lifecycleState == null) {
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
  }
  tester.platformDispatcher.platformBrightnessTestValue = dark ? Brightness.dark : Brightness.light;
  addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
  tester.platformDispatcher.textScaleFactorTestValue = textScale;
  addTearDown(tester.view.reset);
  addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
  final (prefs, secrets) = storesWith(systems ?? [fernhill()]);
  prefs.values.addAll(extraPrefs);
  if (locale != null) prefs.values['language'] = localeTag(locale);
  final defaultChatRepos = <String, FakeChatRepository>{};
  final resolvedCache = chatCache ?? MemoryChatCacheStore();
  final resolvedNotifier = chatNotifier ?? FakeChatLocalNotifier();
  final resolvedPlatform = chatPlatform ?? FakeChatPlatform();
  final resolvedInstallKeys = installKeyStore ?? MemoryInstallKeyStore();
  final defaultEnrolment = enrolmentPlatform == null ? FakeEnrolmentPlatform() : null;
  final defaults = <Override>[
    preferencesProvider.overrideWithValue(prefs),
    secretStoreProvider.overrideWithValue(secrets),
    // Not this machine's own screen
    screenLockProvider.overrideWithValue(const ScreenLock()),
    installKeyStoreProvider.overrideWithValue(resolvedInstallKeys),
    enrolmentPlatformProvider.overrideWithValue(enrolmentPlatform ?? defaultEnrolment!),
    sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
    deviceContactsProvider.overrideWithValue(FakeDeviceContacts()),
    dialClipboardProvider.overrideWithValue(dialClipboard ?? FakeDialClipboard()),
    recordingAudioPlayerProvider.overrideWithValue(FakeRecordingAudioPlayer()),
    liveEventMessagesProvider.overrideWith((ref) => const Stream<LiveMessage>.empty()),
    dialContactsProvider.overrideWithValue(const FakeDialContacts()),
    contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.empty()),
    recentRepositoryProvider.overrideWithValue(FakeRecentRepository.empty()),
    // No fax unless a test gives the account a fax server: what a plain SIP
    // account shows (P81).
    if (!connectedFax) ...[
      faxRepositoryProvider.overrideWithValue(faxRepository),
      faxAvailableProvider.overrideWith((ref) => ref.watch(faxRepositoryProvider) != null),
    ],
    startPrinterProvider.overrideWithValue(({required wanted}) async => null),
    faxFilePlatformProvider.overrideWithValue(faxFiles ?? FakeFaxFiles()),
    faxScannerProvider.overrideWithValue(faxScanner ?? FakeFaxScanner()),
    teamRepositoryProvider.overrideWithValue(FakeTeamRepository.empty()),
    chatCacheStoreProvider.overrideWithValue(resolvedCache),
    chatLocalNotifierProvider.overrideWithValue(resolvedNotifier),
    chatPlatformProvider.overrideWithValue(resolvedPlatform),
    chatSystemRepositoryProvider.overrideWith((ref, id) async {
      ref.watch(phoneSystemsProvider.select((systems) => systems.value?.byId(id)?.username));
      return chatRepositoryFor != null
          ? chatRepositoryFor(id)
          : defaultChatRepos.putIfAbsent(id, FakeChatRepository.empty);
    }),
    if (includeVoicemailDefaults) ...[
      voicemailRepositoryProvider.overrideWith((ref) {
        final repo = FakeVoicemailRepository.empty();
        ref.onDispose(() => unawaited(repo.dispose()));
        return repo;
      }),
      voicemailAudioPlatformProvider.overrideWith((ref) {
        final platform = FakeVoicemailAudioPlatform();
        ref.onDispose(() => unawaited(platform.dispose()));
        return platform;
      }),
      voicemailPlayerProvider.overrideWith((ref) {
        final player = FakeVoicemailAudioPlayer(ref.watch(voicemailAudioPlatformProvider));
        ref.onDispose(() => unawaited(player.dispose()));
        return player;
      }),
      voicemailRecorderProvider.overrideWith((ref) {
        final recorder = FakeVoicemailGreetingRecorder();
        ref.onDispose(() => unawaited(recorder.dispose()));
        return recorder;
      }),
    ],
    statusRepositoryProvider.overrideWith((ref) {
      if (statusRepository != null) return statusRepository;
      final repo = FakeStatusRepository();
      ref.onDispose(repo.dispose);
      return repo;
    }),
    forwardingRepositoryProvider.overrideWithValue(forwardingRepository ?? FakeForwardingRepository()),
    accountSecurityRepositoryProvider.overrideWithValue(accountSecurityRepository ?? FakeAccountSecurityRepository()),
    appPermissionsProvider.overrideWithValue(appPermissions ?? FakeAppPermissions()),
    biometricAuthenticatorProvider.overrideWithValue(biometricAuthenticator ?? FakeBiometricAuthenticator()),
    appSwitcherShieldProvider.overrideWithValue(appSwitcherShield ?? FakeAppSwitcherShield()),
    diagnosticsExporterProvider.overrideWithValue(diagnosticsExporter ?? FakeDiagnosticsExporter()),
    telecomProvider.overrideWith((ref) {
      final telecom = tc.FakeTelecom();
      ref.onDispose(() => unawaited(telecom.dispose()));
      return telecom;
    }),
    phoneDialerProvider.overrideWithValue(FakePhoneDialer()),
    connectivityMonitorProvider.overrideWithValue(const ce.StaticConnectivityMonitor()),
    callTonePlayerProvider.overrideWith((ref) {
      final player = FakeCallTonePlayer();
      ref.onDispose(() => unawaited(player.dispose()));
      return player;
    }),
    callStateSourceProvider.overrideWithValue(const NoCallsSource()),
    callDiagnosticsLinesProvider.overrideWithValue(
      () async => const ['2026-12-07T10:00:00.000Z call_state call=c1 direction=outgoing state=answered'],
    ),
    callStarterProvider.overrideWithValue(const NoCallStarter()),
    // Quit asks for them: without this one it starts the whole call service
    waitingHangupsProvider.overrideWithValue(const NoWaitingHangups()),
    callAudioServiceProvider.overrideWith((ref) {
      if (callAudioService != null) return callAudioService;
      final audio = FakeCallAudioService();
      ref.onDispose(audio.dispose);
      return audio;
    }),
    // A build with push: no push service runs, and screens do not change
    // with how fast it would answer (tests that need it override it).
    pushAvailableProvider.overrideWith((ref) => Stream.value(true)),
    // No test call was asked for (tests that need one override it).
    testCallOutcomeProvider.overrideWith((ref) async => null),
    // No policy file: the real lookup runs on an isolate of its own, which a
    // widget test's clock does not wait for (tests that need one override it).
    policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
    // No MSI on a test host: the real `reg` is not asked.
    machineServerProvider.overrideWith((ref) async => (server: null, refused: false)),
  ];
  final explicit = {for (final o in overrides) o.origin};
  final container = ProviderContainer(
    retry: (count, error) => null,
    overrides: [
      for (final d in defaults)
        if (!explicit.contains(d.origin)) d,
      ...overrides,
    ],
  );
  addTearDown(() async {
    for (final repo in defaultChatRepos.values) {
      await repo.dispose();
    }
    if (chatNotifier == null) {
      await resolvedNotifier.dispose();
    }
    if (defaultEnrolment != null) {
      await defaultEnrolment.dispose();
    }
  });
  addTearDown(container.dispose);
  await tester.pumpWidget(UncontrolledProviderScope(container: container, child: const NeoPbxApp()));
  await tester.pumpAndSettle();
  await settleImages(tester);
  return container;
}

/// Decodes every image on screen (the logo) so a picture never misses one.
Future<void> settleImages(WidgetTester tester) async {
  await tester.runAsync(() async {
    for (final element in find.byType(Image).evaluate()) {
      await precacheImage((element.widget as Image).image, element);
    }
  });
  await tester.pumpAndSettle();
}
