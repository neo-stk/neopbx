import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

import '../../tool/src/fake_server.dart';
import '../../tool/src/paths.dart';

/// The fake server answers the lists beside the strip from the contract
/// goldens, so the desktop walkthrough shows them filled (#1323): parsed by
/// the app's own API client, with an id of their own per item.
void main() {
  late FakeNeoPbx server;
  late ServerConnection conn;

  setUp(() async {
    HttpOverrides.global = null;
    server = FakeNeoPbx(goldenDir: goldenCasesDir);
    final uri = await server.start();
    final (address, _) = ServerAddress.parse(uri.toString(), allowPlainHttp: true);
    conn = HttpConnectionFactory().connect(address!, CookieJar());
    await conn.api.signIn(
      body: const SignInBody(username: 'e2e_owner', password: 'fernhill-test-password'),
    );
  });

  tearDown(() => server.close());

  test('calls, contacts, voicemail, queues and departments come back filled', () async {
    final api = conn.api;
    final calls = await api.listCalls(limit: 50);
    expect(calls.items.length, greaterThanOrEqualTo(4), reason: 'the call-list goldens joined');
    expect(calls.items.map((c) => c.id).toSet(), hasLength(calls.items.length), reason: 'one id per call');

    final contacts = await api.listPhonebook(limit: 200);
    expect(contacts.items, isNotEmpty);
    expect(contacts.items.map((c) => c.id).toSet(), hasLength(contacts.items.length));

    final boxes = await api.listMyVoicemailBoxes(limit: 200);
    expect(boxes.items, isNotEmpty);
    final messages = await api.listVoicemailMessages(id: boxes.items.first.id);
    expect(messages.items, isNotEmpty);
    expect(messages.items.first.boxId, boxes.items.first.id, reason: 'the messages belong to the box');

    expect((await api.listMyQueues()).items, isNotEmpty);
    expect((await api.listDepartments()).items, isNotEmpty);
    await api.getOverview();
    await api.callFilters();
  });

  test('signed out, the lists are refused', () async {
    final signedOut = HttpConnectionFactory().connect(
      ServerAddress.parse(server.address.toString(), allowPlainHttp: true).$1!,
      CookieJar(),
    );
    await expectLater(signedOut.api.listCalls(), throwsA(anything));
  });
}
