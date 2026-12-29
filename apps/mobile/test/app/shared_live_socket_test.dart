import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/app_security.dart';
import 'package:neopbx/core/platform/device_contacts.dart';
import 'package:neopbx/core/platform/diagnostics_exporter.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/status/status_repository.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_recorder.dart';

import '../support/harness.dart';
import '../support/memory_install_key.dart';

class _FullAppServer {
  late HttpServer _server;
  late ServerAddress address;
  final openedSockets = <WebSocket>[];
  final activeSockets = <WebSocket>[];
  final requests = <String>[];
  int statusReloads = 0;
  int voicemailReloads = 0;
  int chatReloads = 0;
  int recentReloads = 0;
  bool sawDpopOnWs = false;
  bool sawOriginOnWs = false;

  bool get disconnected => activeSockets.isEmpty && _server.connectionsInfo().total == 0;

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    address = ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;
    _server.listen(_handle);
  }

  Future<void> close() async {
    for (final ws in List<WebSocket>.from(openedSockets)) {
      await ws.close();
    }
    await _server.close(force: true);
  }

  Future<void> _handle(HttpRequest req) async {
    final path = req.uri.path;
    requests.add('${req.method} $path');
    if (path == '/ws/console-events') {
      final auth = req.headers.value(HttpHeaders.authorizationHeader) ?? '';
      if (auth.startsWith('DPoP ') && (req.headers.value('DPoP')?.isNotEmpty ?? false)) {
        sawDpopOnWs = true;
      }
      if (req.headers.value('Origin') != null) {
        sawOriginOnWs = true;
      }
      final ws = await WebSocketTransformer.upgrade(req);
      openedSockets.add(ws);
      activeSockets.add(ws);
      ws.listen(null, onDone: () => activeSockets.remove(ws));
      return;
    }
    await req.drain<void>();
    if (req.method == 'DELETE' && path.startsWith('/api/me/app-sessions/')) {
      return _json(req, <String, Object?>{});
    }
    switch (path) {
      case '/api/app/refresh':
        req.response
          ..statusCode = 401
          ..headers.contentType = ContentType.json
          ..write(jsonEncode({'success': false, 'code': 'token_invalid', 'error': 'Session ended.'}));
        unawaited(req.response.close());
        return;
      case '/api/health':
        return _json(req, {'product': 'neopbx', 'version': '0.0.92', 'status': 'ok'});
      case '/api/auth/state':
        return _json(req, {'csrf_token': 'tok', 'signed_in': true});
      case '/api/console/bootstrap':
        return _json(req, {
          'user': {
            'id': '1',
            'username': 'clara',
            'display_name': 'Clara Fernhill',
            'role': 'owner',
            'role_label': 'Owner',
            'time_zone': 'UTC',
            'formats': 'en-GB',
            'clock': '24h',
            'theme': '',
          },
          'permissions': ['chat.view', 'chat.edit', 'voicemail.view', 'voicemail.edit'],
          'grants': {'everywhere': <Object?>[], 'departments': <Object?>[]},
          'is_owner': true,
          'nav': <Object?>[],
          'lang': {'code': 'en', 'dir': 'ltr', 'strings_url': '/lang/en.json', 'available': <Object?>[]},
          'branding': {
            'app_name': 'Fernhill IT',
            'app_description': '',
            'theme_mode': 'system',
            'logo_url': '',
            'logo_dark_url': '',
            'footer_text': '',
            'revision': '1',
          },
          'palettes': <String, Object?>{},
          'session_policy': {'idle_timeout_ms': 1800000, 'warn_before_ms': 60000, 'max_age_ms': 0},
          'csrf_token': 'tok',
          'app_version': '0.0.92',
          'server_time_zone': 'UTC',
          'formats_locales': ['en-GB'],
          'server_name': 'Fernhill IT',
          'default_formats': 'en-GB',
          'default_clock': '24h',
        });
      case '/api/webcaller/me':
        return _json(req, {
          'extension': {'id': '200', 'number': '200', 'name': 'Clara Fernhill', 'department_id': '1', 'enabled': true},
          'web_device_id': 'dev-web',
          'features': {
            'status': true,
            'record': true,
            'merge': true,
            'transfer': true,
            'move': true,
            'voicemail': true,
            'reply': true,
            'pickup_code': '*8',
          },
          'push': {'enabled': false, 'public_key': '', 'show_caller': false},
        });
      case '/api/calls/filters':
        return _json(req, {
          'departments': <Object?>[],
          'extensions': <Object?>[],
          'trunks': <Object?>[],
          'queues': <Object?>[],
        });
      case '/api/overview':
        return _json(req, {'devices': <Object?>[]});
      case '/api/me/status':
        statusReloads++;
        return _json(req, {
          'extension_id': '200',
          'number': '200',
          'name': 'Clara Fernhill',
          'department_id': '1',
          'status': 'available',
          'message': '',
          'until': null,
          'revert_to': '',
          'on_call': false,
          'names': <String, Object?>{},
          'changed_at': '2026-12-07T08:00:00.000Z',
        });
      case '/api/extensions/200/forwarding':
        return _json(req, {
          'extension_id': '200',
          'mobile_number': '',
          'mobile_confirm': false,
          'custom_1_name': '',
          'custom_2_name': '',
          'profiles': [for (final p in FakeStatusRepository.defaultProfiles()) p.toJson()],
          'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
          'has_office_hours': false,
          'updated_at': '2026-12-01T08:00:00.000Z',
        });
      case '/api/status-settings':
        return _json(req, {'custom_1_name': '', 'custom_2_name': ''});
      case '/api/presence':
      case '/api/phonebook':
      case '/api/departments':
      case '/api/me/queues':
      case '/api/chat/people':
      case '/api/chat/quick-replies':
      case '/api/chat/sms-numbers':
      case '/api/voicemail/boxes/box-200/messages':
        return _json(req, {'items': <Object?>[], 'total': 0, 'limit': 50, 'offset': 0});
      case '/api/calls':
        recentReloads++;
        return _json(req, {'items': <Object?>[], 'total': 0, 'limit': 30, 'offset': 0});
      case '/api/me/agent':
        return _json(req, {'extension_id': '200', 'logged_in': false, 'on_break': false, 'reason': ''});
      case '/api/chat/conversations':
        chatReloads++;
        return _json(req, {'items': <Object?>[], 'total': 0, 'limit': 200, 'offset': 0});
      case '/api/chat/unread':
        return _json(req, {'messages': 0, 'waiting': 0});
      case '/api/chat/preferences':
        return _json(req, {
          'max_file_bytes': 10485760,
          'file_types': ['.png'],
          'sound': true,
          'team_chats_archived': false,
        });
      case '/api/voicemail/my-boxes':
        voicemailReloads++;
        return _json(req, {
          'items': [
            {
              'id': 'box-200',
              'kind': 'extension',
              'department_id': '1',
              'extension_id': '200',
              'number': '200',
              'name': 'Clara Fernhill',
              'own': true,
              'enabled': true,
              'take_unanswered': true,
              'pin_set': true,
              'skip_pin_own_device': true,
              'play_caller_id': true,
              'play_received_at': true,
              'language': 'en',
              'temporary_greeting': false,
              'delivery': 'notify',
              'mail_address': '',
              'operator': {'kind': '', 'id': ''},
              'max_messages': 50,
              'dial_out': false,
              'transcripts': 'server',
              'members': <String>[],
              'new_messages': 0,
              'total_messages': 0,
              'size_bytes': 0,
              'greetings': <String>[],
              'created_at': '2026-12-01T08:00:00Z',
              'updated_at': '2026-12-07T08:00:00Z',
            },
          ],
          'total': 1,
          'limit': 200,
          'offset': 0,
        });
      default:
        req.response
          ..statusCode = 404
          ..headers.contentType = ContentType.json
          ..write(jsonEncode({'success': false, 'code': 'not_found', 'error': 'Not found.'}));
        unawaited(req.response.close());
    }
  }

  void _json(HttpRequest req, Object data) {
    req.response
      ..statusCode = 200
      ..headers.contentType = ContentType.json
      ..write(jsonEncode({'success': true, 'data': data}));
    unawaited(req.response.close());
  }
}

Future<void> _waitFor(WidgetTester tester, bool Function() predicate, {String Function()? describe}) async {
  final deadline = DateTime.now().add(const Duration(seconds: 5));
  while (!predicate()) {
    if (DateTime.now().isAfter(deadline)) {
      fail('Condition not met within 5 seconds${describe == null ? '' : ': ${describe()}'}');
    }
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
    await tester.pump(const Duration(milliseconds: 25));
  }
}

void main() {
  testWidgets('app opens one shared live event socket across all tabs, resyncs on reconnect, and signs out on 1008', (
    tester,
  ) async {
    HttpOverrides.global = null;
    tester.view
      ..physicalSize = const Size(390, 844) * 3
      ..devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    final server = _FullAppServer();
    await tester.runAsync(server.start);
    addTearDown(() => tester.runAsync(server.close));

    final system = PhoneSystem(
      id: 'fernhill',
      address: server.address,
      name: 'Fernhill IT',
      version: '0.0.92',
      username: 'clara',
      displayName: 'Clara Fernhill',
      extension: '200',
      signedIn: true,
    );
    final (prefs, secrets) = storesWith([system]);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');
    final enrolment = FakeEnrolmentPlatform();
    final audioPlatform = FakeVoicemailAudioPlatform();
    final vmPlayer = FakeVoicemailAudioPlayer(audioPlatform);
    final vmRecorder = FakeVoicemailGreetingRecorder();
    final callAudio = FakeCallAudioService();
    addTearDown(() async {
      await enrolment.dispose();
      await vmRecorder.dispose();
      await vmPlayer.dispose();
      await audioPlatform.dispose();
      callAudio.dispose();
    });

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          enrolmentPlatformProvider.overrideWithValue(enrolment),
          connectionFactoryProvider.overrideWithValue(
            HttpConnectionFactory(client: HttpClient.new, liveBackoff: (_) => const Duration(milliseconds: 20)),
          ),
          deviceContactsProvider.overrideWithValue(FakeDeviceContacts()),
          recordingAudioPlayerProvider.overrideWithValue(FakeRecordingAudioPlayer()),
          chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
          chatLocalNotifierProvider.overrideWithValue(FakeChatLocalNotifier()),
          chatPlatformProvider.overrideWithValue(FakeChatPlatform()),
          voicemailAudioPlatformProvider.overrideWithValue(audioPlatform),
          voicemailPlayerProvider.overrideWithValue(vmPlayer),
          voicemailRecorderProvider.overrideWithValue(vmRecorder),
          appPermissionsProvider.overrideWithValue(FakeAppPermissions()),
          biometricAuthenticatorProvider.overrideWithValue(FakeBiometricAuthenticator()),
          appSwitcherShieldProvider.overrideWithValue(FakeAppSwitcherShield()),
          diagnosticsExporterProvider.overrideWithValue(FakeDiagnosticsExporter()),
          callAudioServiceProvider.overrideWithValue(callAudio),
        ],
        child: const NeoPbxApp(),
      ),
    );
    final container = ProviderScope.containerOf(tester.element(find.byType(NeoPbxApp)));

    // Wait for initial Dial tab, Status and shared live socket.
    await _waitFor(tester, () => server.openedSockets.isNotEmpty && server.statusReloads > 0);
    await tester.pump(const Duration(milliseconds: 400));
    expect(server.openedSockets, hasLength(1));
    expect(server.sawDpopOnWs, isTrue);
    expect(server.sawOriginOnWs, isFalse);

    // Visit every remaining tab so Recent, Team, Chat and Voicemail all attach.
    for (final tab in ['Recent', 'Team', 'Chat', 'Voicemail']) {
      await tester.tap(find.text(tab).first);
      await tester.pump(const Duration(milliseconds: 50));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 80)));
      await tester.pump(const Duration(milliseconds: 50));
    }
    await _waitFor(
      tester,
      () => server.recentReloads > 0 && server.chatReloads > 0 && server.voicemailReloads > 0,
      describe: () =>
          'sockets=${server.openedSockets.length} recent=${server.recentReloads} chat=${server.chatReloads} vm=${server.voicemailReloads} reqs=${server.requests}',
    );

    // Every feature is mounted and active; still only one /ws/console-events socket.
    expect(server.openedSockets, hasLength(1));

    // Drop the single socket: it reconnects once and triggers resync reloads across features.
    final statusBefore = server.statusReloads;
    final voicemailBefore = server.voicemailReloads;
    final chatBefore = server.chatReloads;
    final recentBefore = server.recentReloads;
    await tester.runAsync(() => server.openedSockets.first.close(1011));
    await _waitFor(
      tester,
      () =>
          server.openedSockets.length == 2 &&
          server.statusReloads > statusBefore &&
          server.voicemailReloads > voicemailBefore &&
          server.chatReloads > chatBefore &&
          server.recentReloads > recentBefore,
    );
    expect(server.openedSockets, hasLength(2));

    // Close with 1008: session ends, phone system is marked signed out, no further reconnects.
    await tester.runAsync(() => server.openedSockets[1].close(1008, 'session ended'));
    await _waitFor(tester, () => container.read(phoneSystemsProvider).value?.active?.signedIn == false);
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 80)));
    expect(server.openedSockets, hasLength(2));

    // Unmount cleanly so provider teardown runs before the server closes.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets('switching systems, resuming after 4000 backoff, and removing a system manage live sockets cleanly', (
    tester,
  ) async {
    HttpOverrides.global = null;
    tester.view
      ..physicalSize = const Size(390, 844) * 3
      ..devicePixelRatio = 3;
    addTearDown(tester.view.reset);

    final serverA = _FullAppServer();
    final serverB = _FullAppServer();
    await tester.runAsync(() => Future.wait([serverA.start(), serverB.start()]));
    addTearDown(() => tester.runAsync(() => Future.wait([serverA.close(), serverB.close()])));

    final systemA = PhoneSystem(
      id: 'fernhill',
      address: serverA.address,
      name: 'Fernhill IT',
      version: '0.0.92',
      username: 'clara',
      displayName: 'Clara Fernhill',
      extension: '200',
      signedIn: true,
    );
    final systemB = PhoneSystem(
      id: 'oakridge',
      address: serverB.address,
      name: 'Oakridge Dental',
      version: '0.0.92',
      username: 'clara',
      displayName: 'Clara Fernhill',
      extension: '200',
      signedIn: true,
    );
    final (prefs, secrets) = storesWith([systemA, systemB]);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-oakridge');
    final enrolment = FakeEnrolmentPlatform();
    final audioPlatform = FakeVoicemailAudioPlatform();
    final vmPlayer = FakeVoicemailAudioPlayer(audioPlatform);
    final vmRecorder = FakeVoicemailGreetingRecorder();
    final callAudio = FakeCallAudioService();
    addTearDown(() async {
      await enrolment.dispose();
      await vmRecorder.dispose();
      await vmPlayer.dispose();
      await audioPlatform.dispose();
      callAudio.dispose();
    });

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          // The fake server does not say its country
          systemCountryProvider.overrideWith((ref) async => null),
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          enrolmentPlatformProvider.overrideWithValue(enrolment),
          connectionFactoryProvider.overrideWithValue(
            HttpConnectionFactory(
              client: HttpClient.new,
              liveBackoff: (_) => const Duration(milliseconds: 20),
              liveReplacedBackoff: (_) => const Duration(minutes: 5),
            ),
          ),
          deviceContactsProvider.overrideWithValue(FakeDeviceContacts()),
          recordingAudioPlayerProvider.overrideWithValue(FakeRecordingAudioPlayer()),
          chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
          chatLocalNotifierProvider.overrideWithValue(FakeChatLocalNotifier()),
          chatPlatformProvider.overrideWithValue(FakeChatPlatform()),
          voicemailAudioPlatformProvider.overrideWithValue(audioPlatform),
          voicemailPlayerProvider.overrideWithValue(vmPlayer),
          voicemailRecorderProvider.overrideWithValue(vmRecorder),
          appPermissionsProvider.overrideWithValue(FakeAppPermissions()),
          biometricAuthenticatorProvider.overrideWithValue(FakeBiometricAuthenticator()),
          appSwitcherShieldProvider.overrideWithValue(FakeAppSwitcherShield()),
          diagnosticsExporterProvider.overrideWithValue(FakeDiagnosticsExporter()),
          callAudioServiceProvider.overrideWithValue(callAudio),
        ],
        child: const NeoPbxApp(),
      ),
    );
    final container = ProviderScope.containerOf(tester.element(find.byType(NeoPbxApp)));

    bool connected(PhoneSystem system) =>
        container.read(connectionProvider(system.id)).value?.liveEvents().state.status == LiveStatus.open;

    await _waitFor(
      tester,
      () => serverA.activeSockets.length == 1 && serverA.statusReloads > 0 && connected(systemA),
      describe: () =>
          'active=${serverA.activeSockets.length} status=${serverA.statusReloads} open=${connected(systemA)}',
    );
    await _waitFor(tester, () => serverA.chatReloads > 0, describe: () => 'requests=${serverA.requests}');
    expect(serverB.activeSockets, isEmpty);

    // Switch active system to Oakridge: Fernhill's live socket closes and Oakridge opens one.
    await tester.runAsync(() => container.read(phoneSystemsProvider.notifier).setActive('oakridge'));
    await tester.pump();
    await _waitFor(
      tester,
      () =>
          serverA.activeSockets.isEmpty &&
          serverB.activeSockets.length == 1 &&
          serverB.statusReloads > 0 &&
          connected(systemB),
      describe: () => 'activeA=${serverA.activeSockets.length} activeB=${serverB.activeSockets.length}',
    );

    // Server closes Oakridge's socket with 4000 (5-minute replaced backoff); resuming the app reconnects right away.
    await tester.runAsync(() => serverB.openedSockets.first.close(4000, 'replaced'));
    await _waitFor(tester, () => serverB.activeSockets.isEmpty);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();
    await _waitFor(
      tester,
      () => serverB.openedSockets.length == 2 && serverB.activeSockets.length == 1 && connected(systemB),
    );

    // Removing Oakridge closes its socket and switches back to Fernhill.
    final previousReloads = serverA.chatReloads;
    await tester.runAsync(() => container.read(phoneSystemsProvider.notifier).remove('oakridge'));
    await tester.pump();
    await _waitFor(
      tester,
      () =>
          serverB.activeSockets.isEmpty &&
          serverA.activeSockets.length == 1 &&
          serverA.chatReloads > previousReloads &&
          connected(systemA),
    );

    await tester.pumpWidget(const SizedBox.shrink());
    await _waitFor(tester, () => serverA.disconnected && serverB.disconnected);
    // Past HttpClient's idle timeout of 15 seconds: a request that ended in
    // the fake zone leaves that timer behind, even with the server gone (#793)
    await tester.pump(const Duration(seconds: 16));
  });
}
