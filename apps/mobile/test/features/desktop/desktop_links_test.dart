import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/browser_sign_in.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_platform.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/features/desktop/desktop_browser_sign_in.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';

import '../../support/fake_registry.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('classifyDesktopLink', () {
    test("the uninstaller's --quit asks the app to quit, and no link does (#2351)", () {
      expect(classifyDesktopLink('--quit'), isA<QuitRequest>());
      expect(classifyDesktopLink('neopbx://quit'), isNull);
      expect(classifyDesktopLink('--quit-now'), isNull);
    });

    test('phone links of each scheme give the number', () {
      expect(classifyDesktopLink('tel:+49-30-23125417'), const PhoneLink(number: '+493023125417', scheme: 'tel'));
      expect(
        classifyDesktopLink('tel:+49%2030%2023125%20417'),
        const PhoneLink(number: '+493023125417', scheme: 'tel'),
      );
      expect(classifyDesktopLink('callto://202'), const PhoneLink(number: '202', scheme: 'callto'));
      expect(classifyDesktopLink('sip:202@pbx.fernhill.example'), const PhoneLink(number: '202', scheme: 'sip'));
      expect(
        classifyDesktopLink('sips:+493023125417@pbx.fernhill.example;transport=tls'),
        const PhoneLink(number: '+493023125417', scheme: 'sip'),
      );
      expect(classifyDesktopLink('TEL:030 23125 417'), const PhoneLink(number: '03023125417', scheme: 'tel'));
    });

    test('a # in a phone link belongs to the number, raw or escaped', () {
      for (final link in ['tel:#31#112', 'tel:%2331%23112']) {
        expect(
          classifyDesktopLink(link),
          const PhoneLink(number: '#31#112', scheme: 'tel'),
          reason: link,
        );
      }
      expect(classifyDesktopLink('tel:*31#112'), const PhoneLink(number: '*31#112', scheme: 'tel'));
      expect(
        classifyDesktopLink('tel:#31#%2B49-30-23125417'),
        const PhoneLink(number: '#31#+493023125417', scheme: 'tel'),
      );
      expect(
        classifyDesktopLink('sip:#31#202@pbx.fernhill.example'),
        const PhoneLink(number: '#31#202', scheme: 'sip'),
      );
      // Text after it is a fragment
      expect(classifyDesktopLink('tel:03023125417#contact'), const PhoneLink(number: '03023125417', scheme: 'tel'));
    });

    test('a phone link without a number, or something else, asks for nothing', () {
      expect(classifyDesktopLink('tel:'), isNull);
      expect(classifyDesktopLink('sip:alice@pbx.fernhill.example'), isNull);
      expect(classifyDesktopLink('tel:%E0%A4%A'), isNull);
      expect(classifyDesktopLink('https://pbx.fernhill.example/'), isNull);
      expect(classifyDesktopLink('--hidden'), isNull);
      expect(classifyDesktopLink(''), isNull);
    });

    test('setup links and the sign-in return are told apart', () {
      expect(classifyDesktopLink('neopbx://enrol#v=1&secret=x'), isA<SetupLink>());
      expect(classifyDesktopLink('neopbx://invite#v=1&secret=x'), isA<SetupLink>());
      final back = classifyDesktopLink('org.neopbx.app:/sign-in#code=c&state=s');
      expect(back, isA<SignInReturnLink>());
      expect((back! as SignInReturnLink).uri.fragment, 'code=c&state=s');
    });
  });

  group('DesktopBrowserSignIn', () {
    test('opens the page and finishes with the way back', () async {
      final opened = <Uri>[];
      final browser = DesktopBrowserSignIn(
        open: (u) async {
          opened.add(u);
          return true;
        },
      );
      final start = Uri.parse('https://pbx.fernhill.example/api/app/sign-in/provider/browser?id=1');
      final result = browser.authenticate(start);
      await Future<void>.delayed(Duration.zero);
      expect(opened, [start]);
      expect(browser.waiting, isTrue);
      expect(browser.complete(Uri.parse('https://evil.example/sign-in')), isFalse);
      expect(browser.complete(Uri.parse('org.neopbx.app:/sign-in#code=c')), isTrue);
      expect(await result, Uri.parse('org.neopbx.app:/sign-in#code=c'));
      expect(browser.complete(Uri.parse('org.neopbx.app:/sign-in#code=again')), isFalse, reason: 'nobody waits');
    });

    test('a sign-in given up in the app ends as cancelled, and a late answer is nobody\'s (#779)', () async {
      final browser = DesktopBrowserSignIn(open: (_) async => true);
      final waiting = browser.authenticate(Uri.parse('https://pbx.fernhill.example/api/app/sign-in/provider/browser'));
      await Future<void>.delayed(Duration.zero);
      browser.cancel();
      expect(await waiting, isNull);
      expect(browser.waiting, isFalse);
      expect(browser.complete(Uri.parse('org.neopbx.app:/sign-in#code=late&state=x')), isFalse);
    });

    test('gives up after its time with a timeout, not a cancel, and says when no browser opens (#1422)', () async {
      final browser = DesktopBrowserSignIn(open: (_) async => true, timeout: const Duration(milliseconds: 20));
      await expectLater(
        browser.authenticate(Uri.parse('https://pbx.fernhill.example/x')),
        throwsA(isA<TimeoutException>()),
      );
      expect(browser.waiting, isFalse);
      // As long as the server's sign-in waits
      expect(DesktopBrowserSignIn().timeout, const Duration(minutes: 10));
      final none = DesktopBrowserSignIn(open: (_) async => false);
      await expectLater(
        none.authenticate(Uri.parse('https://pbx.fernhill.example/x')),
        throwsA(isA<NoBrowserException>()),
      );
    });

    test('a new sign-in ends the one that still waits', () async {
      final browser = DesktopBrowserSignIn(open: (_) async => true);
      final first = browser.authenticate(Uri.parse('https://pbx.fernhill.example/1'));
      await Future<void>.delayed(Duration.zero);
      final second = browser.authenticate(Uri.parse('https://pbx.fernhill.example/2'));
      expect(await first, isNull);
      await Future<void>.delayed(Duration.zero);
      browser.complete(Uri.parse('org.neopbx.app:/sign-in#code=2'));
      expect(await second, Uri.parse('org.neopbx.app:/sign-in#code=2'));
    });
  });

  group('openInSystemBrowser', () {
    test('opens https with the system own program, without a shell', () async {
      final ran = <String>[];
      Future<({int exitCode, String stdout})> run(String exe, List<String> args) async {
        ran.add([exe, ...args].join(' '));
        return (exitCode: 0, stdout: '');
      }

      final url = Uri.parse('https://pbx.fernhill.example/a?b=1&c=2');
      expect(
        await openInSystemBrowser(
          url,
          run: run,
          platform: TargetPlatform.windows,
          openOnWindows: (target) async {
            ran.add('Windows $target');
            return true;
          },
        ),
        isTrue,
      );
      expect(await openInSystemBrowser(url, run: run, platform: TargetPlatform.macOS), isTrue);
      expect(await openInSystemBrowser(url, run: run, platform: TargetPlatform.linux), isTrue);
      expect(ran, ['Windows $url', 'open $url', 'xdg-open $url']);
    });

    test('opens nothing but https and this computer over http', () async {
      var ran = 0;
      Future<({int exitCode, String stdout})> run(String exe, List<String> args) async {
        ran++;
        return (exitCode: 0, stdout: '');
      }

      for (final bad in ['file:///etc/passwd', 'javascript:alert(1)', 'http://pbx.fernhill.example/', 'tel:112']) {
        expect(
          await openInSystemBrowser(Uri.parse(bad), run: run, platform: TargetPlatform.linux),
          isFalse,
          reason: bad,
        );
      }
      expect(ran, 0);
      expect(
        await openInSystemBrowser(Uri.parse('http://127.0.0.1:3399/x'), run: run, platform: TargetPlatform.linux),
        isTrue,
      );
    });
  });

  group('DesktopIntegration', () {
    late Directory home;
    setUp(() async => home = await Directory.systemTemp.createTemp('neopbx-home'));
    tearDown(() => home.delete(recursive: true));

    test('Linux: an autostart entry, and a desktop entry that takes the links', () async {
      final ran = <String>[];
      final d = DesktopIntegration(
        platform: TargetPlatform.linux,
        environment: {'HOME': home.path},
        executable: '/opt/NeoPBX/neopbx',
        run: (exe, args) async {
          ran.add([exe, ...args].join(' '));
          return (exitCode: 0, stdout: '');
        },
      );
      expect(await d.autostartEnabled(), isFalse);
      await d.setAutostart(true);
      expect(await d.autostartEnabled(), isTrue);
      final auto = File('${home.path}/.config/autostart/org.neopbx.app.desktop').readAsStringSync();
      expect(auto, contains('Exec=/opt/NeoPBX/neopbx --hidden'));
      await d.setAutostart(false);
      expect(await d.autostartEnabled(), isFalse);

      await d.registerLinks(phoneLinks: true);
      final entry = File('${home.path}/.local/share/applications/org.neopbx.app.desktop').readAsStringSync();
      expect(entry, contains('Exec=/opt/NeoPBX/neopbx %u'));
      expect(
        entry,
        contains(
          'MimeType=x-scheme-handler/neopbx;x-scheme-handler/org.neopbx.app;x-scheme-handler/neopbx-fax;'
          'x-scheme-handler/tel;x-scheme-handler/callto;x-scheme-handler/sip;',
        ),
      );
      expect(ran, contains('xdg-mime default org.neopbx.app.desktop x-scheme-handler/tel'));

      ran.clear();
      await d.registerLinks(phoneLinks: false);
      final appOnly = File('${home.path}/.local/share/applications/org.neopbx.app.desktop').readAsStringSync();
      expect(appOnly, isNot(contains('x-scheme-handler/tel')));
      expect(ran, [
        'xdg-mime default org.neopbx.app.desktop x-scheme-handler/neopbx',
        'xdg-mime default org.neopbx.app.desktop x-scheme-handler/org.neopbx.app',
        // The fax printer's link stays the app's with phone links off (#1720)
        'xdg-mime default org.neopbx.app.desktop x-scheme-handler/neopbx-fax',
      ]);
    });

    test('Linux: an AppImage starts itself, not the file inside it', () async {
      final mount = Directory('${home.resolveSymbolicLinksSync()}/.mount_NeoPBX/usr')..createSync(recursive: true);
      File('${mount.path}/package-kind').writeAsStringSync('appimage\n');
      final d = DesktopIntegration(
        platform: TargetPlatform.linux,
        environment: {
          'HOME': home.path,
          'APPIMAGE': '/home/clara/Apps/NeoPBX x86_64.AppImage',
          'APPDIR': mount.parent.path,
        },
        executable: '${mount.path}/neopbx',
        run: (_, _) async => (exitCode: 0, stdout: ''),
      );
      await d.setAutostart(true);
      final auto = File('${home.path}/.config/autostart/org.neopbx.app.desktop').readAsStringSync();
      expect(auto, contains(r'Exec="/home/clara/Apps/NeoPBX x86_64.AppImage" --hidden'));
    });

    test('Linux: a deb install started from inside another AppImage starts itself at sign-in', () async {
      final d = DesktopIntegration(
        platform: TargetPlatform.linux,
        environment: {'HOME': home.path, 'APPIMAGE': '/home/clara/Applications/Editor.AppImage', 'APPDIR': home.path},
        executable: '/opt/neopbx/neopbx',
        run: (_, _) async => (exitCode: 0, stdout: ''),
      );
      await d.setAutostart(true);
      final auto = File('${home.path}/.config/autostart/org.neopbx.app.desktop').readAsStringSync();
      expect(auto, contains('Exec=/opt/neopbx/neopbx --hidden'));
      expect(auto, isNot(contains('Editor.AppImage')));
    });

    test('Windows: the Run key and the classes of the person', () async {
      const exe = r'C:\Program Files\NeoPBX\neopbx.exe';
      const run = r'Software\Microsoft\Windows\CurrentVersion\Run';
      const hkcu = RegistryHive.currentUser;
      final registry = FakeRegistry()..set(hkcu, run, 'OneDrive', r'"C:\OneDrive.exe" /background');
      final d = DesktopIntegration(
        platform: TargetPlatform.windows,
        environment: const {},
        executable: exe,
        registry: registry,
        run: (e, args) async => fail('no program for the registry: $e'),
      );
      await d.setAutostart(true);
      expect(registry.get(hkcu, run, 'NeoPBX'), '"$exe" --hidden');
      expect(await d.autostartEnabled(), isTrue);
      await d.setAutostart(false);
      expect(registry.get(hkcu, run, 'NeoPBX'), isNull);
      expect(registry.get(hkcu, run, 'OneDrive'), isNotNull, reason: "another program's entry stays");
      expect(await d.autostartEnabled(), isFalse);
      // Removing what is not there is fine
      await d.setAutostart(false);

      await d.registerLinks(phoneLinks: true);
      expect(registry.get(hkcu, r'Software\Classes\tel\shell\open\command'), '"$exe" "%1"');
      expect(registry.get(hkcu, r'Software\Classes\tel'), 'URL:tel');
      expect(registry.get(hkcu, r'Software\Classes\org.neopbx.app', 'URL Protocol'), '');
      await d.registerLinks(phoneLinks: false);
      expect(registry.get(hkcu, r'Software\Classes\tel\shell\open\command'), isNull);
      expect(registry.get(hkcu, r'Software\Classes\tel'), isNull);
      expect(registry.get(hkcu, r'Software\Classes\org.neopbx.app\shell\open\command'), '"$exe" "%1"');
    });

    test(
      'Windows: start at sign-in not known when the registry does not answer, and a refused change is said',
      () async {
        final registry = FakeRegistry()..failing = true;
        final d = DesktopIntegration(
          platform: TargetPlatform.windows,
          environment: const {},
          executable: r'C:\NeoPBX\neopbx.exe',
          registry: registry,
        );
        await expectLater(d.autostartEnabled(), throwsA(isA<FileSystemException>()));
        await expectLater(d.setAutostart(true), throwsA(isA<FileSystemException>()));
        await expectLater(d.setAutostart(false), throwsA(isA<FileSystemException>()));
        await expectLater(d.registerLinks(phoneLinks: true), throwsA(isA<FileSystemException>()));
      },
    );

    test('Windows: another program\'s phone links stay', () async {
      const hkcu = RegistryHive.currentUser;
      final registry = FakeRegistry()
        ..set(hkcu, r'Software\Classes\tel', null, 'URL:tel')
        ..set(hkcu, r'Software\Classes\tel\shell\open\command', null, r'"C:\Other\phone.exe" "%1"');
      final d = DesktopIntegration(
        platform: TargetPlatform.windows,
        environment: const {},
        executable: r'C:\NeoPBX\neopbx.exe',
        registry: registry,
      );
      await d.registerLinks(phoneLinks: false);
      expect(registry.get(hkcu, r'Software\Classes\tel\shell\open\command'), r'"C:\Other\phone.exe" "%1"');
    });

    test('macOS: a launch agent that opens the bundle hidden', () async {
      final d = DesktopIntegration(
        platform: TargetPlatform.macOS,
        environment: {'HOME': home.path},
        executable: '/Applications/NeoPBX.app/Contents/MacOS/NeoPBX',
      );
      await d.setAutostart(true);
      final plist = File('${home.path}/Library/LaunchAgents/org.neopbx.app.plist').readAsStringSync();
      expect(plist, contains('<string>/Applications/NeoPBX.app</string>'));
      expect(plist, contains('<string>--hidden</string>'));
      expect(await d.autostartEnabled(), isTrue);
      await d.setAutostart(false);
      expect(await d.autostartEnabled(), isFalse);
    });

    test('quotes programs for an Exec line', () {
      expect(DesktopIntegration.quoteExec('/opt/neopbx/neopbx'), '/opt/neopbx/neopbx');
      expect(DesktopIntegration.quoteExec(r'/home/a b/$x"y'), r'"/home/a b/\$x\"y"');
      expect(DesktopIntegration.quoteExec('/opt/100%/neopbx'), '"/opt/100%%/neopbx"');
    });
  });

  group('PlatformDesktopLinks', () {
    const channel = MethodChannel('test/desktop_links');

    test('gives the start links once and later ones as they come', () async {
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(channel, (call) async {
        expect(call.method, 'start');
        return {
          'links': ['tel:202'],
          'hidden': true,
        };
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      final links = PlatformDesktopLinks(channel);
      addTearDown(links.dispose);
      expect(await links.takeInitialLinks(), ['tel:202']);
      expect(await links.takeInitialLinks(), isEmpty);
      expect(await links.startedHidden(), isTrue);

      final got = <String>[];
      final sub = links.links.listen(got.add);
      addTearDown(sub.cancel);
      await messenger.handlePlatformMessage(
        channel.name,
        channel.codec.encodeMethodCall(const MethodCall('onLinks', ['sip:203@pbx.fernhill.example', ''])),
        (_) {},
      );
      expect(got, ['sip:203@pbx.fernhill.example']);
    });
  });
}
