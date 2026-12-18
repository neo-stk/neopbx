import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart' show Locale;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/features/shell/home_shell.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

/// An install key store whose next signatures fail (a keystore that
/// refuses while the phone is locked).
class _RefusingKeys extends MemoryInstallKeyStore {
  int refuse = 0;

  @override
  Future<Uint8List> sign(String keyId, Uint8List message) async {
    if (refuse > 0) {
      refuse--;
      throw PlatformException(code: 'key_locked');
    }
    return super.sign(keyId, message);
  }
}

/// The renewal rules of #1189 and #1832 against the server's own rule
/// (RefreshServer): what counts as sent, a noted token goes out again, and
/// only the server's 401 signs out, each code with its own reason.
void main() {
  late DateTime serverNow;
  late RefreshServer server;
  late MemorySpentTokenNotes notes;
  late _RefusingKeys keys;
  late AppSessionCredentials stored;
  late List<AppSignOutReason> reasons;
  // The keyring refuses this read of the pair (counted from 1); the third
  // one in a refresh is the one after the token was noted.
  var refuseRead = 0;
  var reads = 0;

  setUp(() async {
    serverNow = DateTime.utc(2026, 12, 12, 9);
    server = RefreshServer(() => serverNow);
    notes = MemorySpentTokenNotes();
    keys = _RefusingKeys();
    await keys.ensureKey('key-1');
    stored = server.pair();
    reasons = [];
    refuseRead = 0;
    reads = 0;
  });

  void pass(Duration d) => serverNow = serverNow.add(d);

  /// The app as it starts: the pair stored, the notes it left.
  AppSessionManager start() {
    final m = AppSessionManager(
      systemId: 'sys-1',
      address: ServerAddress.stored('https://pbx.example.com')!,
      initialSession: stored,
      keyStore: keys,
      readStored: () async {
        if (++reads == refuseRead) throw StateError('keyring locked');
        return stored;
      },
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (reason, _) async => reasons.add(reason),
      sendRaw: server.send,
      clock: () => serverNow,
      spentNotes: notes,
    );
    addTearDown(m.dispose);
    return m;
  }

  String noteHash() => spentTokenHash(stored.refreshToken);

  group('a request that never left spends nothing (decision 1)', () {
    for (final (name, fail) in [
      (
        'a certificate error',
        () => server.failBeforeSending = const ApiException(
          ApiFailure.certificate,
          message: 'certificate verify failed',
          maybeArrived: false,
        ),
      ),
      ('no connection', () => server.failBeforeSending = const ApiException(ApiFailure.network, maybeArrived: false)),
      ('a proof the key store would not sign', () => keys.refuse = 1),
      ('a keyring read refused after the note', () => refuseRead = reads + 3),
    ]) {
      test('$name, then a renewal later: one request, renewed, nobody signed out', () async {
        final app = start();
        pass(const Duration(minutes: 11));
        fail();
        await expectLater(app.refresh(), throwsA(anything));
        expect(server.refreshes, 0);
        server.failBeforeSending = null;

        pass(const Duration(seconds: 21));
        final renewed = await app.refresh();
        expect(server.refreshes, 1);
        expect(renewed.refreshToken, server.current);
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      });
    }
  });

  /// A run that ended right after its request: the server renewed, the
  /// answer never came back, the note says when.
  Future<void> endedAfterSending() async {
    server.loseAnswers = 1;
    await expectLater(
      server.send('POST', '/api/app/refresh', body: ApiBody.json({'refresh_token': stored.refreshToken})),
      throwsA(isA<ApiException>()),
    );
    await notes.put('sys-1', 'app-sess-1', noteHash(), SpentNote(serverNow));
  }

  group('a noted token goes out again, with no time limit (#1832)', () {
    test(
      'a restart an hour after a lost answer: the server answers again, the pair is stored, the note dropped',
      () async {
        await endedAfterSending();
        pass(const Duration(hours: 1));
        final sent = server.refreshes;
        final renewed = await start().refresh();
        expect(server.refreshes, sent + 1);
        expect(renewed.refreshToken, server.current);
        expect(stored.refreshToken, server.current, reason: 'the pair is stored');
        expect(notes.notes, isEmpty, reason: 'the note is dropped');
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      },
    );

    test('a network failure keeps the note and the sign-in and says nothing; the next try renews', () async {
      final app = start();
      pass(const Duration(minutes: 11));
      final token = stored.refreshToken;
      // The request reaches the server; its answer is lost.
      server.loseAnswers = 1;
      await expectLater(
        app.refresh(),
        throwsA(isA<ApiException>().having((e) => e.failure, 'failure', ApiFailure.network)),
      );
      expect(server.refreshes, 1, reason: 'no retry at once');
      expect(notes.notes[('sys-1', 'app-sess-1')]!.keys, [spentTokenHash(token)], reason: 'the note stays');
      expect(stored.refreshToken, token, reason: 'the stored pair stays');
      expect(app.isRevoked, isFalse);
      expect(reasons, isEmpty, reason: 'no sign-in page for a network failure');
      expect(app.reachabilityBlock, isNull, reason: 'nothing to say');

      // Two minutes later the proof of the lost request is stale.
      pass(const Duration(minutes: 2));
      final renewed = await app.refresh();
      expect(renewed.refreshToken, server.current);
      expect(reasons, isEmpty);
      expect(server.reuse, isFalse);
      expect(notes.notes, isEmpty);
    });

    test(
      'every answer lost for ten minutes: still signed in, few requests, none while an earlier proof holds',
      () async {
        final app = start();
        pass(const Duration(minutes: 11));
        server.loseAnswers = 1000;
        final sends = <DateTime>[];
        server.onSend = () => sends.add(serverNow);
        // Each request the person makes asks for a renewal again, every 2 s.
        final end = serverNow.add(const Duration(minutes: 10));
        while (serverNow.isBefore(end)) {
          await expectLater(app.refresh(), throwsA(isA<ApiException>()));
          pass(const Duration(seconds: 2));
        }
        expect(reasons, isEmpty, reason: 'no sign-in page for lost answers');
        expect(app.isRevoked, isFalse);
        expect(server.ended, isFalse);
        expect(server.refreshes, lessThanOrEqualTo(5), reason: 'far below the ten answers again');
        for (var i = 1; i < sends.length; i++) {
          expect(
            sends[i].difference(sends[i - 1]),
            greaterThan(const Duration(seconds: 60)),
            reason: 'a token goes out again only once the proof before it is stale',
          );
        }

        // The answers come back: the next try after the wait renews.
        server.loseAnswers = 0;
        pass(const Duration(minutes: 10));
        final renewed = await app.refresh();
        expect(renewed.refreshToken, server.current);
        expect(reasons, isEmpty);
      },
    );
  });

  group('only a 401 signs out, each code with its own text (#1832)', () {
    final en = lookupAppLocalizations(const Locale('en'));
    for (final (code, reason, text, setUpServer) in <(String, AppSignOutReason, String, Future<void> Function())>[
      (
        'refresh_reused',
        AppSignOutReason.refreshReused,
        "An older copy of this sign-in was used, so it was ended for safety. Sign in again, and check Sessions for devices you don't know.",
        // The pair after the lost answer was used elsewhere.
        () async => server.accessUsed = true,
      ),
      (
        'token_invalid',
        AppSignOutReason.signInUnknown,
        'This phone system no longer knows this sign-in. Sign in again.',
        // The session was ended on the server.
        () async => server.ended = true,
      ),
      (
        'session_not_kept',
        AppSignOutReason.renewalNotSaved,
        "The new sign-in couldn't be stored on this device. Unlock the device or its keyring, check its storage, then sign in again.",
        // Ten answers again before, none of them kept.
        () async {
          for (var i = 0; i < RefreshServer.maxReissues; i++) {
            final answer = await server.send(
              'POST',
              '/api/app/refresh',
              body: ApiBody.json({'refresh_token': stored.refreshToken}),
            );
            expect(answer.status, 200);
          }
        },
      ),
    ]) {
      test('$code: signed out as ${reason.name}', () async {
        await endedAfterSending();
        await setUpServer();
        pass(const Duration(minutes: 2));
        await expectLater(start().refresh(), throwsA(isA<ApiException>().having((e) => e.code, 'code', code)));
        expect(reasons, [reason]);
        expect(phoneSystemSignedOutReason(en, reasons.single), text);
      });
    }
  });

  group('a gateway\'s 504 may have lost a renewal; a 502 or 503 did not arrive (decision 7)', () {
    test('the next renewal sends the token again once its proof is stale, and renews', () async {
      final app = start();
      pass(const Duration(minutes: 11));
      server.gatewayAnswers = 1;
      await expectLater(app.refresh(), throwsA(isA<ApiException>().having((e) => e.status, 'status', 504)));
      expect(notes.notes[('sys-1', 'app-sess-1')], isNotEmpty, reason: 'the note stays');
      pass(const Duration(seconds: 30));
      await expectLater(app.refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, 1, reason: 'the proof of the first request may still be taken');
      pass(const Duration(seconds: 45));
      final renewed = await app.refresh();
      expect(renewed.refreshToken, server.current);
      expect(server.reuse, isFalse);
      expect(reasons, isEmpty);
    });

    for (final status in [502, 503]) {
      test(
        'a server restarting behind its proxy ($status for 60 s): the same token renews after, nobody signs in',
        () async {
          final app = start();
          pass(const Duration(minutes: 11));
          final token = stored.refreshToken;
          server.downStatus = status;
          for (var i = 0; i < 6; i++) {
            await expectLater(app.refresh(), throwsA(isA<ApiException>().having((e) => e.status, 'status', status)));
            expect(notes.notes, isEmpty, reason: 'not arrived: no note left behind');
            pass(const Duration(seconds: 10));
          }
          server.downStatus = null;
          final renewed = await app.refresh();
          expect(server.refreshes, 1, reason: 'the first request that reached the server');
          expect(server.proxied, 6);
          expect(renewed.refreshToken, server.current);
          expect(renewed.refreshToken, isNot(token));
          expect(reasons, isEmpty);
          expect(server.reuse, isFalse);
          expect(notes.notes, isEmpty);
        },
      );
    }
  });

  test('a renewal whose session ended here is not stored, and its notes stay for the sign-out\'s cleanup', () async {
    final m = AppSessionManager(
      systemId: 'sys-1',
      address: ServerAddress.stored('https://pbx.example.com')!,
      initialSession: stored,
      keyStore: keys,
      readStored: () async => stored,
      // The session ended here while it renewed.
      writeStored: (next) async => false,
      onRevoked: (reason, _) async => reasons.add(reason),
      sendRaw: server.send,
      clock: () => serverNow,
      spentNotes: notes,
    );
    addTearDown(m.dispose);
    await notes.put('sys-1', 'app-sess-2', spentTokenHash('npr_new'), SpentNote(serverNow));
    pass(const Duration(minutes: 11));
    await m.refresh();
    expect(notes.notes[('sys-1', 'app-sess-1')], isNotEmpty, reason: 'gone only after the delete went through');
    expect(notes.notes[('sys-1', 'app-sess-2')], isNotEmpty, reason: 'another session\'s notes are its own');
  });
}
