import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';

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

/// The renewal rules of #1189 against the server's own rule (RefreshServer):
/// what counts as sent, and when the one retry may still go out.
void main() {
  // The server's clock; the app's wall clock is this plus [step], its
  // monotonic clock runs apart.
  late DateTime serverNow;
  late Duration step;
  late Duration mono;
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
    step = Duration.zero;
    mono = const Duration(hours: 1);
    server = RefreshServer(() => serverNow);
    notes = MemorySpentTokenNotes();
    keys = _RefusingKeys();
    await keys.ensureKey('key-1');
    stored = server.pair();
    reasons = [];
    refuseRead = 0;
    reads = 0;
  });

  /// Time passes for the server and both of the app's clocks.
  void pass(Duration d) {
    serverNow = serverNow.add(d);
    mono += d;
  }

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
      clock: () => serverNow.add(step),
      monotonic: () => mono,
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
      test('$name, then a renewal 21 s later: one request, renewed, nobody signed out', () async {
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

  group('the one retry only while it can arrive inside the window (decision 2)', () {
    /// A run that ended right after its request: the server renewed, the
    /// answer never came back, the note says when (by the app's clock).
    Future<void> endedAfterSending() async {
      server.loseAnswers = 1;
      await expectLater(
        server.send('POST', '/api/app/refresh', body: ApiBody.json({'refresh_token': stored.refreshToken})),
        throwsA(isA<ApiException>()),
      );
      await notes.put('sys-1', 'app-sess-1', noteHash(), SpentNote(serverNow.add(step)));
    }

    test('a restart at 19.5 s with a slow connect sends nothing', () async {
      await endedAfterSending();
      pass(const Duration(milliseconds: 19500));
      server.arrival = const Duration(seconds: 1);
      final sent = server.refreshes;
      await expectLater(start().refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, sent);
      expect(server.reuse, isFalse);
      expect(reasons, [AppSignOutReason.renewalNotSaved]);
    });

    test('a restart at 12 s with a slow connect of 3 s still renews', () async {
      await endedAfterSending();
      pass(const Duration(seconds: 12));
      server.arrival = const Duration(seconds: 3);
      final renewed = await start().refresh();
      expect(renewed.refreshToken, server.current);
      expect(server.reuse, isFalse);
      expect(reasons, isEmpty);
    });

    test('a restart at 16 s with an instant connect sends nothing: past the 15 s leave-by', () async {
      await endedAfterSending();
      pass(const Duration(seconds: 16));
      final sent = server.refreshes;
      await expectLater(start().refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, sent, reason: 'a retry leaves by 15 s after the first request');
      expect(reasons, [AppSignOutReason.renewalNotSaved]);
    });

    test(
      'a restart at 15 s whose request takes 4.5 s gives up before 19 s: it never reaches the server at 19.5 s',
      () async {
        await endedAfterSending();
        pass(const Duration(seconds: 15));
        server.arrival = const Duration(milliseconds: 4500);
        final sent = server.refreshes;
        await expectLater(start().refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, sent, reason: 'the retry gives up 1 s before the window ends');
        expect(server.reuse, isFalse);
      },
    );

    test('a restart after the clock stepped back sends nothing', () async {
      await endedAfterSending();
      // 30 s later by the server; the computer's clock went back a minute.
      pass(const Duration(seconds: 30));
      step = const Duration(minutes: -1);
      final sent = server.refreshes;
      await expectLater(start().refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, sent, reason: 'a note from the future counts as outside the window');
      expect(server.reuse, isFalse);
      expect(reasons, [AppSignOutReason.renewalNotSaved]);
    });

    test('a phone resumed at 19 s sends nothing, though its monotonic clock slept', () async {
      final app = start();
      pass(const Duration(minutes: 11));
      // The request goes out; the phone sleeps 19 s before its answer is
      // lost (the monotonic clock stops in deep sleep), and the radio
      // takes 2 s to wake up.
      server.loseAnswers = 1;
      var sends = 0;
      server.onSend = () {
        if (++sends != 1) return;
        serverNow = serverNow.add(const Duration(seconds: 19));
        mono += const Duration(seconds: 1);
        server.arrival = const Duration(seconds: 2);
      };
      await expectLater(app.refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, 1, reason: 'no retry that would land after the window');
      expect(server.reuse, isFalse);
      expect(reasons, [AppSignOutReason.renewalNotSaved]);
    });
  });

  group('a gateway\'s 504 may have lost a renewal; a 502 or 503 did not arrive (decision 7)', () {
    test('inside the window the next renewal is the retry and renews', () async {
      final app = start();
      pass(const Duration(minutes: 11));
      server.gatewayAnswers = 1;
      await expectLater(app.refresh(), throwsA(isA<ApiException>().having((e) => e.status, 'status', 504)));
      expect(notes.notes[('sys-1', 'app-sess-1')], isNotEmpty, reason: 'the note stays');
      pass(const Duration(seconds: 5));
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

    test('past the window the app asks to sign in and sends nothing', () async {
      final app = start();
      pass(const Duration(minutes: 11));
      server.gatewayAnswers = 1;
      await expectLater(app.refresh(), throwsA(isA<ApiException>()));
      final sent = server.refreshes;
      pass(const Duration(seconds: 25));
      await expectLater(app.refresh(), throwsA(isA<ApiException>()));
      expect(server.refreshes, sent);
      expect(server.reuse, isFalse);
      expect(reasons, [AppSignOutReason.renewalNotSaved]);
    });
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
      monotonic: () => mono,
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
