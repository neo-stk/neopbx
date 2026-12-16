import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/desktop_enrolment.dart';
import 'package:neopbx/core/platform/desktop_permissions.dart';
import 'package:neopbx/core/platform/desktop_platform.dart';
import 'package:neopbx/core/platform/enrolment_platform.dart';
import 'package:neopbx/core/platform/secret_install_key.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/core/storage/stores.dart';

import '../../../tool/src/ecdsa_p256.dart';
import '../../support/fake_registry.dart';

void main() {
  group('desktop platform', () {
    test('a computer signs in as a desktop, a phone as a mobile', () {
      for (final p in TargetPlatform.values) {
        debugDefaultTargetPlatformOverride = p;
        final desktop = p == TargetPlatform.linux || p == TargetPlatform.macOS || p == TargetPlatform.windows;
        expect(isDesktopPlatform, desktop, reason: '$p');
        expect(installKind, desktop ? 'desktop' : 'mobile', reason: '$p');
      }
      debugDefaultTargetPlatformOverride = null;
    });

    test('the host name loses its domain', () {
      expect(desktopHostName(() => 'pc-17.fernhill.example'), 'pc-17');
      expect(desktopHostName(() => 'Claras-MacBook.local'), 'Claras-MacBook');
      expect(desktopHostName(() => 'desk'), 'desk');
      expect(desktopHostName(() => throw const OSError('no name')), '');
    });

    test('the app folder is where each system keeps app state', () {
      expect(
        desktopAppDirectory(
          environment: {'LOCALAPPDATA': r'C:\Users\clara\AppData\Local'},
          platform: TargetPlatform.windows,
        ),
        r'C:\Users\clara\AppData\Local\NeoPBX',
      );
      expect(
        desktopAppDirectory(environment: {'HOME': '/Users/clara'}, platform: TargetPlatform.macOS),
        '/Users/clara/Library/Application Support/org.neopbx.app',
      );
      expect(
        desktopAppDirectory(environment: {'HOME': '/home/clara'}, platform: TargetPlatform.linux),
        '/home/clara/.local/state/neopbx',
      );
      expect(
        desktopAppDirectory(
          environment: {'HOME': '/home/clara', 'XDG_STATE_HOME': '/state'},
          platform: TargetPlatform.linux,
        ),
        '/state/neopbx',
      );
      expect(desktopAppDirectory(environment: const {}, platform: TargetPlatform.linux), isNull);
      expect(desktopAppDirectory(environment: {'HOME': '/x'}, platform: TargetPlatform.android), isNull);
    });
  });

  group('SecretInstallKeyStore', () {
    late MemorySecretStore secrets;
    late SecretInstallKeyStore keys;

    setUp(() {
      secrets = MemorySecretStore();
      keys = SecretInstallKeyStore(secrets, random: Random(7), hostName: () => 'pc-17.fernhill.example');
    });

    test('makes one key per id, keeps it in the secret store and signs ES256 that verifies', () async {
      expect(await keys.hasKey('k1'), isFalse);
      final pub = await keys.ensureKey('k1');
      expect(pub.hardwareBacked, isFalse);
      expect(await keys.hasKey('k1'), isTrue);
      expect(secrets.values.keys, [SecretInstallKeyStore.secretName('k1')]);
      // The same key the next time, also from a new store on the same secrets.
      expect(await keys.ensureKey('k1'), pub);
      expect(await SecretInstallKeyStore(secrets).ensureKey('k1'), pub);

      final message = Uint8List.fromList(utf8.encode('header.payload'));
      final sig = await keys.sign('k1', message);
      expect(sig, hasLength(64));
      expect(verifyP256Raw64(x: pub.x, y: pub.y, message: message, sig64: sig), isTrue);
      final other = Uint8List.fromList(utf8.encode('header.other'));
      expect(verifyP256Raw64(x: pub.x, y: pub.y, message: other, sig64: sig), isFalse);

      final second = await keys.ensureKey('k2');
      expect(second.thumbprint, isNot(pub.thumbprint));
    });

    test('a deleted key is gone and cannot sign', () async {
      await keys.ensureKey('k1');
      await keys.deleteKey('k1');
      expect(await keys.hasKey('k1'), isFalse);
      expect(secrets.values, isEmpty);
      await expectLater(keys.sign('k1', Uint8List(1)), throwsStateError);
    });

    test('a damaged secret is refused, not used', () async {
      secrets.values[SecretInstallKeyStore.secretName('k1')] = base64Url.encode(List<int>.filled(32, 0));
      await expectLater(keys.ensureKey('k1'), throwsFormatException);
    });

    test('ids are checked as on the phones', () async {
      await expectLater(keys.ensureKey('../k'), throwsArgumentError);
    });

    test('names the install after the computer and makes the lock folder', () async {
      expect(await keys.installName(), 'NeoPBX on pc-17');
      final tmp = await Directory.systemTemp.createTemp('neopbx-locks');
      addTearDown(() => tmp.delete(recursive: true));
      final store = SecretInstallKeyStore(secrets, lockDirectory: tmp.path);
      final dir = await store.lockDirectory();
      expect(dir, '${tmp.path}${Platform.pathSeparator}locks');
      expect(Directory(dir!).existsSync(), isTrue);
    });
  });

  group('DesktopAppPermissions', () {
    const store = r'Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone';

    test('Windows: off for desktop apps means denied, and the page opens', () async {
      final ran = <String>[];
      final registry = FakeRegistry()
        ..set(RegistryHive.currentUser, store, 'Value', 'Allow')
        ..set(RegistryHive.currentUser, '$store\\NonPackaged', 'Value', 'Deny');
      final p = DesktopAppPermissions(
        platform: TargetPlatform.windows,
        registry: registry,
        run: (exe, args) async {
          ran.add('$exe ${args.join(' ')}');
          return (exitCode: 0, stdout: '');
        },
      );
      expect(await p.microphoneStatus(), PermissionState.denied);
      expect(await p.openAppSettings(), isTrue);
      expect(ran, ['explorer.exe ms-settings:privacy-microphone']);
    });

    test('Windows: off for the whole computer means denied (#1159)', () async {
      final registry = FakeRegistry()
        ..set(RegistryHive.currentUser, store, 'Value', 'Allow')
        ..set(RegistryHive.localMachine, store, 'Value', 'Deny');
      final p = DesktopAppPermissions(platform: TargetPlatform.windows, registry: registry);
      expect(await p.microphoneStatus(), PermissionState.denied);
      // The account's own switch alone does not say it
      registry.set(RegistryHive.localMachine, store, 'Value', 'Allow');
      expect(await p.microphoneStatus(), PermissionState.granted);
    });

    test('Windows: on, or no answer from the registry, means granted', () async {
      final on = DesktopAppPermissions(
        platform: TargetPlatform.windows,
        registry: FakeRegistry()..set(RegistryHive.currentUser, store, 'Value', 'Allow'),
      );
      expect(await on.microphoneStatus(), PermissionState.granted);
      final none = DesktopAppPermissions(platform: TargetPlatform.windows, registry: FakeRegistry()..failing = true);
      expect(await none.microphoneStatus(), PermissionState.granted);
    });

    test('Linux asks nobody; macOS asks the system', () async {
      final linux = DesktopAppPermissions(
        platform: TargetPlatform.linux,
        run: (_, _) async => fail('no process on Linux'),
      );
      expect(await linux.microphoneStatus(), PermissionState.granted);
      expect(await linux.notificationsStatus(), PermissionState.granted);
      expect(await linux.openAppSettings(), isFalse);

      final mac = FakeAppPermissions(
        microphone: PermissionState.denied,
        requestMicrophoneResult: PermissionState.denied,
      );
      final macOS = DesktopAppPermissions(platform: TargetPlatform.macOS, macOS: mac);
      expect(await macOS.microphoneStatus(), PermissionState.denied);
      expect(await macOS.requestMicrophone(), PermissionState.denied);
      await macOS.openAppSettings();
      expect(mac.openedSettingsCount, 1);
    });
  });

  group('DesktopEnrolmentPlatform', () {
    test('reads a setup file as text and gives null when cancelled', () async {
      const link = 'neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=abc';
      final p = DesktopEnrolmentPlatform(openFile: () async => utf8.encode('$link\n'));
      expect(await p.pickSetupFile(), '$link\n');
      final cancelled = DesktopEnrolmentPlatform(openFile: () async => null);
      expect(await cancelled.pickSetupFile(), isNull);
    });

    test('refuses a file that is no setup file', () async {
      Future<void> refused(List<int> bytes) => expectLater(
        DesktopEnrolmentPlatform(openFile: () async => bytes).pickSetupFile(),
        throwsA(isA<EnrolmentPlatformException>()),
      );
      await refused(List<int>.filled(DesktopEnrolmentPlatform.maxSetupFileBytes + 1, 0x61));
      await refused([0xff, 0xfe, 0x00]);
      await expectLater(
        DesktopEnrolmentPlatform(openFile: () async => throw const FileSystemException('gone')).pickSetupFile(),
        throwsA(isA<EnrolmentPlatformException>()),
      );
    });

    test('has no camera scanner', () async {
      await expectLater(
        DesktopEnrolmentPlatform(openFile: () async => null).scanQrCode(),
        throwsA(
          isA<EnrolmentPlatformException>().having(
            (e) => e.failure,
            'failure',
            EnrolmentPlatformFailure.cameraUnavailable,
          ),
        ),
      );
    });
  });
}
