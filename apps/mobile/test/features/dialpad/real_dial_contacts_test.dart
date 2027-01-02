import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/device_contacts.dart';
import 'package:neopbx/design/widgets/avatar.dart';
import 'package:neopbx/features/dialpad/dial_contacts.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/dialpad/matching.dart';
import 'package:neopbx/features/dialpad/real_dial_contacts.dart';

class _FakeDialServer {
  late HttpServer _server;
  final recordedRequests = <({String method, String uri, String body})>[];
  bool companyPhonebookForbidden = false;
  bool noExtension = false;
  String leaStatus = 'available';

  Future<ServerConnection> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server.listen(_handle);
    final address = ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;
    final cookies = CookieJar({'neopbx.sid': 's' * 64});
    return HttpConnectionFactory().connect(address, cookies);
  }

  Future<void> close() => _server.close(force: true);

  void _json(HttpRequest r, int status, Object body) {
    r.response.statusCode = status;
    r.response.headers.contentType = ContentType.json;
    r.response.write(jsonEncode(body));
    unawaited(r.response.close());
  }

  Future<void> _handle(HttpRequest r) async {
    final body = await utf8.decoder.bind(r).join();
    recordedRequests.add((method: r.method, uri: r.uri.toString(), body: body));
    final path = r.uri.path;

    if (path == '/api/webcaller/me') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'extension': noExtension
              ? null
              : {
                  'id': 'ext-200',
                  'number': '200',
                  'name': 'Clara Fernhill',
                  'department_id': 'dept-1',
                  'enabled': true,
                },
          'web_device_id': 'dev-web-1',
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
        },
      });
    }

    if (path == '/api/presence') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'extension_id': 'ext-201',
              'number': '201',
              'name': 'Jonas Weber',
              'department_id': 'dept-1',
              'department_name': '',
              'numbers': <Object?>[],
              'status': 'available',
              'status_message': '',
              'line': 'idle',
              'ringing': false,
              'devices_online': 1,
              'changed_at': '2026-12-07T08:00:00Z',
            },
            {
              'extension_id': 'ext-202',
              'number': '202',
              'name': 'Lea Brandt',
              'department_id': 'dept-1',
              'department_name': '',
              'numbers': <Object?>[],
              'status': leaStatus,
              'status_message': '',
              'line': 'in_call',
              'ringing': false,
              'devices_online': 1,
              'changed_at': '2026-12-07T08:00:00Z',
            },
          ],
          'total': 2,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/phonebook') {
      final scope = r.uri.queryParameters['scope'];
      if (scope == 'company' && companyPhonebookForbidden) {
        return _json(r, 403, {'success': false, 'error': 'Forbidden.', 'code': 'forbidden'});
      }
      if (scope == 'personal') {
        return _json(r, 200, {
          'success': true,
          'data': {
            'items': [
              {
                'id': 'pb-1',
                'scope': 'personal',
                'first_name': '',
                'last_name': '',
                'company': 'Nordlicht Bäckerei',
                'email': '',
                'numbers': [
                  {'kind': 'work', 'number': '+49 (0)30 23125-417'},
                  {'kind': 'fax', 'number': '+49 30 23125 418'},
                ],
                'display_name': 'Nordlicht Bäckerei',
                'can_edit': true,
                'created_at': '2026-12-01T10:00:00Z',
                'updated_at': '2026-12-01T10:00:00Z',
              },
            ],
            'total': 1,
            'limit': 200,
            'offset': 0,
          },
        });
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'id': 'pb-2',
              'scope': 'company',
              'first_name': '',
              'last_name': '',
              'company': 'Kanzlei Voss & Partner',
              'email': '',
              'numbers': [
                {'kind': 'work', 'number': '+493023125682'},
              ],
              'display_name': 'Kanzlei Voss & Partner',
              'can_edit': false,
              'created_at': '2026-12-01T10:00:00Z',
              'updated_at': '2026-12-01T10:00:00Z',
            },
          ],
          'total': 1,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/calls') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'id': 'call-latest-out',
              'department_id': 'dept-1',
              'direction': 'internal',
              'from_number': '200',
              'from_name': 'Clara Fernhill',
              'from_extension_id': 'ext-200',
              'from_device_id': 'dev-web-1',
              'to_number': '202',
              'to_name': 'Lea Brandt',
              'to_extension_id': 'ext-202',
              'answered_extension_id': 'ext-202',
              'answered_device_id': 'dev-2',
              'trunk_id': '',
              'did': '',
              'outbound_rule_id': '',
              'inbound_rule_id': '',
              'caller_id_received': '',
              'caller_id_presented': '',
              'anonymous': false,
              'emergency': false,
              'help_line': false,
              'missed_as_fax': false,
              'started_at': '2026-12-07T08:30:00Z',
              'answered_at': '2026-12-07T08:30:03Z',
              'ended_at': '2026-12-07T08:33:00Z',
              'ring_ms': 3000,
              'talk_ms': 177000,
              'outcome': 'answered',
              'ended_by': 'caller',
              'cause': 16,
            },
            {
              'id': 'call-unknown',
              'department_id': 'dept-1',
              'direction': 'inbound',
              'from_number': '+493023125909',
              'from_name': '',
              'from_extension_id': '',
              'from_device_id': '',
              'to_number': '200',
              'to_name': 'Clara Fernhill',
              'to_extension_id': 'ext-200',
              'answered_extension_id': '',
              'answered_device_id': '',
              'trunk_id': 'trunk-1',
              'did': '+493023125000',
              'outbound_rule_id': '',
              'inbound_rule_id': '',
              'caller_id_received': '+493023125909',
              'caller_id_presented': '+493023125909',
              'anonymous': false,
              'emergency': false,
              'help_line': false,
              'missed_as_fax': false,
              'started_at': '2026-12-07T08:10:00Z',
              'answered_at': null,
              'ended_at': '2026-12-07T08:10:20Z',
              'ring_ms': 20000,
              'talk_ms': 0,
              'outcome': 'missed',
              'ended_by': 'caller',
              'cause': 16,
            },
            {
              'id': 'call-hidden',
              'department_id': 'dept-1',
              'direction': 'inbound',
              'from_number': 'anonymous',
              'from_name': '',
              'from_extension_id': '',
              'from_device_id': '',
              'to_number': '200',
              'to_name': 'Clara Fernhill',
              'to_extension_id': 'ext-200',
              'answered_extension_id': '',
              'answered_device_id': '',
              'trunk_id': 'trunk-1',
              'did': '+493023125000',
              'outbound_rule_id': '',
              'inbound_rule_id': '',
              'caller_id_received': '',
              'caller_id_presented': '',
              'anonymous': true,
              'emergency': false,
              'help_line': false,
              'missed_as_fax': false,
              'started_at': '2026-12-07T07:50:00Z',
              'answered_at': null,
              'ended_at': '2026-12-07T07:50:10Z',
              'ring_ms': 10000,
              'talk_ms': 0,
              'outcome': 'missed',
              'ended_by': 'caller',
              'cause': 16,
            },
          ],
          'total': 3,
          'limit': 100,
          'offset': 0,
        },
      });
    }

    _json(r, 404, {'success': false, 'error': 'Not found.', 'code': 'not_found'});
  }
}

void main() {
  setUp(() {
    // flutter_test answers every HTTP request with 400; these tests talk to
    // a real local server.
    HttpOverrides.global = null;
  });

  test('merges colleagues, phonebooks, recent calls and device contacts without uploading device contacts', () async {
    final server = _FakeDialServer();
    final connection = await server.start();
    addTearDown(server.close);

    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.granted,
      contacts: const [
        // Duplicate of Nordlicht Bäckerei written locally: phonebook keeps priority.
        DeviceContact(
          id: 'd1',
          name: 'Local Bakery Duplicate',
          numbers: [DeviceContactNumber(number: '030 23125 417')],
        ),
        // Unique local contact: must match locally and never be uploaded.
        DeviceContact(
          id: 'd2',
          name: 'Private Dentists SecretName',
          numbers: [DeviceContactNumber(number: '+49 30 23125 777')],
        ),
      ],
    );

    final repo = RealDialContactsRepository(
      connection: connection,
      deviceContacts: deviceContacts,
      country: () async => 'DE',
    );

    // Colleague match + recent rank boost + live presence.
    final lea = await repo.candidates('202');
    expect(lea.first.name, 'Lea Brandt');
    expect(lea.first.source, DialSource.colleague);
    expect(lea.first.presence, PresenceKind.onCall);
    expect(lea.first.recentRank, 0);

    // Phonebook wins over duplicate device contact.
    final bakery = await repo.candidates('03023125417');
    expect(bakery.first.name, 'Nordlicht Bäckerei');
    expect(bakery.first.source, DialSource.phonebook);
    expect(bakery.where((c) => c.name.contains('Duplicate')), isEmpty);

    // Company phonebook matches by letters.
    final kanzlei = await repo.candidates('voss');
    expect(kanzlei.first.name, 'Kanzlei Voss & Partner');
    expect(kanzlei.first.source, DialSource.phonebook);

    // Unknown recent caller matches by digits.
    final recentUnknown = await repo.candidates('23125909');
    expect(recentUnknown.first.source, DialSource.recent);
    expect(recentUnknown.first.number, '+493023125909');

    // Hidden/anonymous caller is never surfaced.
    expect(await repo.candidates('anonymous'), isEmpty);

    // Device contact matches both by letters and digits.
    final privateByName = await repo.candidates('SecretName');
    expect(privateByName.first.name, 'Private Dentists SecretName');
    expect(privateByName.first.source, DialSource.device);
    final privateByDigits = await repo.candidates('03023125777');
    expect(privateByDigits.first.name, 'Private Dentists SecretName');

    // Redial resolves to enriched colleague record.
    final redial = await repo.lastDialled();
    expect(redial?.name, 'Lea Brandt');
    expect(redial?.extension, '202');

    // Device contacts were never sent to the server in any request.
    for (final req in server.recordedRequests) {
      expect(req.uri, isNot(contains('SecretName')));
      expect(req.uri, isNot(contains('23125777')));
      expect(req.body, isNot(contains('SecretName')));
      expect(req.body, isNot(contains('23125777')));
    }

    // Live presence update changes colleague state without new HTTP requests.
    final requestCount = server.recordedRequests.length;
    repo.applyPresenceUpdate(extensionId: 'ext-202', line: 'idle', ringing: false);
    final leaIdle = await repo.candidates('202');
    expect(leaIdle.first.presence, PresenceKind.available);
    expect(server.recordedRequests.length, requestCount);
  });

  test("a colleague's extension is never merged with an outside number that ends the same", () async {
    final server = _FakeDialServer();
    final connection = await server.start();
    addTearDown(server.close);
    final repo = RealDialContactsRepository(
      connection: connection,
      deviceContacts: FakeDeviceContacts(
        permission: ContactsPermission.granted,
        contacts: const [
          DeviceContact(
            id: 'out',
            name: 'Taxi Letzebuerg',
            numbers: [DeviceContactNumber(number: '+352 202')],
          ),
          DeviceContact(
            id: 'in',
            name: 'Lea at work',
            numbers: [DeviceContactNumber(number: '202')],
          ),
        ],
      ),
      country: () async => 'LU',
    );
    Future<List<String>> names(String typed) async => [
      for (final c in rankMatches(typed, await repo.candidates(typed), country: 'LU')) c.name,
    ];
    final typed = await names('202');
    expect(typed.first, 'Lea Brandt');
    expect(typed, contains('Taxi Letzebuerg'));
    expect(typed, isNot(contains('Lea at work')), reason: 'the extension itself, saved as a contact');
    expect((await names('+352 202')).first, 'Taxi Letzebuerg');
  });

  test('skips device contacts when permission is not granted and tolerates 403 on company phonebook', () async {
    final server = _FakeDialServer()..companyPhonebookForbidden = true;
    final connection = await server.start();
    addTearDown(server.close);

    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.denied,
      contacts: const [
        DeviceContact(
          id: 'd1',
          name: 'Hidden Local',
          numbers: [DeviceContactNumber(number: '+493023125888')],
        ),
      ],
    );

    final repo = RealDialContactsRepository(connection: connection, deviceContacts: deviceContacts);
    expect(await repo.candidates('Hidden Local'), isEmpty);
    expect(deviceContacts.readCalls, 0);
    expect(await repo.candidates('Nordlicht'), isNotEmpty);
    expect(await repo.candidates('Jonas'), isNotEmpty);
    // Fax numbers from phonebooks never appear in dial matches.
    expect(await repo.candidates('23125418'), isEmpty);
    // Empty query returns merged contacts so Transfer and Add-a-person sheets list colleagues.
    final all = await repo.candidates('');
    expect(
      all.where((c) => c.source == DialSource.colleague).map((c) => c.name),
      containsAll(['Jonas Weber', 'Lea Brandt']),
    );
  });

  test(
    'never reads device contacts while signed out and purges cached device contacts on permission withdrawal',
    () async {
      final deviceContacts = FakeDeviceContacts(
        permission: ContactsPermission.granted,
        contacts: const [
          DeviceContact(
            id: 'd1',
            name: 'Local AddressBook Entry',
            numbers: [DeviceContactNumber(number: '+49 30 23125 909')],
          ),
        ],
      );

      // While signed out (connection == null), device contacts are never read.
      final signedOutRepo = RealDialContactsRepository(connection: null, deviceContacts: deviceContacts);
      expect(await signedOutRepo.candidates('Local'), isEmpty);
      expect(await signedOutRepo.lastDialled(), isNull);
      expect(deviceContacts.readCalls, 0);

      // Once signed in with permission granted, device contacts match locally.
      final server = _FakeDialServer()..leaStatus = 'dnd';
      final connection = await server.start();
      addTearDown(server.close);
      final repo = RealDialContactsRepository(connection: connection, deviceContacts: deviceContacts);
      expect((await repo.candidates('Local')).first.name, 'Local AddressBook Entry');
      expect(deviceContacts.readCalls, 1);

      // Colleague on DND who finishes a call returns to doNotDisturb, not available.
      expect((await repo.candidates('202')).first.presence, PresenceKind.onCall);
      repo.applyPresenceUpdate(extensionId: 'ext-202', line: 'idle', ringing: false);
      expect((await repo.candidates('202')).first.presence, PresenceKind.doNotDisturb);

      // Withdrawing contacts permission immediately purges cached device contacts.
      deviceContacts.permission = ContactsPermission.denied;
      expect(await repo.candidates('Local'), isEmpty);
      expect((await repo.candidates('')).where((c) => c.source == DialSource.device), isEmpty);
    },
  );

  test('does not fetch other people calls when the signed-in account has no extension', () async {
    final server = _FakeDialServer()..noExtension = true;
    final connection = await server.start();
    addTearDown(server.close);

    final repo = RealDialContactsRepository(
      connection: connection,
      deviceContacts: FakeDeviceContacts(permission: ContactsPermission.denied),
    );
    await repo.candidates('Jonas');
    expect(await repo.lastDialled(), isNull);
    expect(server.recordedRequests.where((r) => r.uri.startsWith('/api/calls')), isEmpty);
  });

  test('matches 5,000 distinct contacts end-to-end fast enough for every key press', () async {
    final server = _FakeDialServer();
    final connection = await server.start();
    addTearDown(server.close);

    final deviceContacts = FakeDeviceContacts(
      permission: ContactsPermission.granted,
      contacts: [
        for (var i = 0; i < 4000; i++)
          DeviceContact(
            id: 'dev-$i',
            name: 'Contact ${String.fromCharCode(65 + (i % 26))}${i.toString().padLeft(4, '0')} Local',
            numbers: [
              DeviceContactNumber(
                number: i < 3000 ? '${1000 + i}' : '+493023125${(i - 3000).toString().padLeft(3, '0')}',
              ),
            ],
          ),
      ],
    );
    final repo = RealDialContactsRepository(
      connection: connection,
      deviceContacts: deviceContacts,
      country: () async => 'DE',
      maxPerSource: 5000,
    );
    // Warm up load and index once, then measure per-keypress candidate + rank lookup.
    await repo.candidates('2');

    final contacts = <DialContact>[
      for (var i = 0; i < 5000; i++)
        DialContact(
          id: 'c-$i',
          name: i == 4321
              ? 'Lea Brandt'
              : 'Person ${String.fromCharCode(65 + (i % 26))}${i.toString().padLeft(4, '0')} Example',
          number: i == 4321
              ? '+493023125417'
              : i < 4000
              ? '${1000 + i}'
              : '+493023125${(i - 4000).toString().padLeft(3, '0')}',
          extension: i < 1000 ? '${1000 + i}' : null,
          source: i < 1000
              ? DialSource.colleague
              : i < 3000
              ? DialSource.phonebook
              : DialSource.device,
          recentRank: i == 4321 ? 0 : null,
        ),
    ];

    final index = ContactSearchIndex(contacts, country: 'DE');
    expect(index.length, 5000);
    index.search('2');

    final queries = ['0', '03', '030', '03023125417', '532', '14', '1420', 'l', 'le', 'lea', 'brandt'];
    final sw = Stopwatch()..start();
    for (final q in queries) {
      final hits = index.search(q);
      expect(hits, isNotEmpty, reason: 'query "$q" should match');
      final repoHits = rankMatches(q, await repo.candidates(q), country: 'DE');
      expect(repoHits, isNotEmpty, reason: 'repository query "$q" should match');
    }
    sw.stop();

    final perKeypressMs = sw.elapsedMicroseconds / 1000.0 / queries.length;
    expect(index.search('03023125417').first.name, 'Lea Brandt');
    expect(index.search('532').first.name, 'Lea Brandt');
    expect(index.search('lea').first.name, 'Lea Brandt');
    expect(index.search('1420').first.extension, '1420');
    // A keypress budget is 16 ms (one 60 Hz frame); indexed lookup should stay well under it.
    expect(perKeypressMs, lessThan(16.0), reason: 'average keypress took ${perKeypressMs.toStringAsFixed(2)} ms');
  });

  test('live presence and call.ended events refresh dialMatchesProvider without CircularDependencyError', () async {
    final server = _FakeDialServer();
    final connection = await server.start();
    addTearDown(server.close);

    final liveEvents = StreamController<LiveMessage>.broadcast();
    addTearDown(liveEvents.close);

    final system = PhoneSystem(
      id: 'sys-1',
      address: connection.address,
      name: 'Fernhill IT',
      username: 'e2e_owner',
      displayName: 'Clara Fernhill',
      extension: '200',
      signedIn: true,
    );

    final errors = <Object>[];
    final container = ProviderContainer(
      overrides: [
        activeSystemProvider.overrideWithValue(system),
        connectionProvider('sys-1').overrideWith((_) async => connection),
        deviceContactsProvider.overrideWithValue(FakeDeviceContacts(permission: ContactsPermission.denied)),
        liveEventMessagesProvider.overrideWith((_) => liveEvents.stream),
      ],
      observers: [_ErrorCollectingObserver(errors)],
    );
    addTearDown(container.dispose);

    // Wait for connectionProvider to resolve so dialContactsProvider uses the real connection.
    await container.read(connectionProvider('sys-1').future);

    container.read(dialProvider.notifier).type('201');
    final subMatches = container.listen(dialMatchesProvider, (_, _) {});
    final subLast = container.listen(lastDialledProvider, (_, _) {});
    addTearDown(subMatches.close);
    addTearDown(subLast.close);

    final initialMatches = await container.read(dialMatchesProvider.future);
    expect(initialMatches.first.name, 'Jonas Weber');
    expect(initialMatches.first.presence, PresenceKind.available);
    await container.read(lastDialledProvider.future);

    liveEvents.add(
      LiveMessage('extension.presence', DateTime.utc(2026, 12, 7), const {
        'type': 'extension.presence',
        'extension': {'id': 'ext-201', 'state': 'ringing'},
      }),
    );
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(errors, isEmpty);

    final ringingMatches = await container.read(dialMatchesProvider.future);
    expect(ringingMatches.first.presence, PresenceKind.onCall);

    // The status the person set comes with the same event
    liveEvents.add(
      LiveMessage('extension.presence', DateTime.utc(2026, 12, 7), const {
        'type': 'extension.presence',
        'extension': {'id': 'ext-201', 'state': 'idle', 'status': 'dnd'},
      }),
    );
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect((await container.read(dialMatchesProvider.future)).first.presence, PresenceKind.doNotDisturb);

    liveEvents.add(LiveMessage('call.ended', DateTime.utc(2026, 12, 7), const {'type': 'call.ended'}));
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(errors, isEmpty);

    await container.read(dialMatchesProvider.future);
    await container.read(lastDialledProvider.future);
    expect(errors, isEmpty);
  });
}

final class _ErrorCollectingObserver extends ProviderObserver {
  _ErrorCollectingObserver(this.errors);

  final List<Object> errors;

  @override
  void providerDidFail(ProviderObserverContext context, Object error, StackTrace stackTrace) {
    errors.add(error);
  }
}
