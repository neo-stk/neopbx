import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_platform.dart';
import 'package:neopbx/features/desktop/desktop_browser_sign_in.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('classifyDesktopLink', () {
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

    test('gives up after its time, and when no browser opens', () async {
      final browser = DesktopBrowserSignIn(open: (_) async => true, timeout: const Duration(milliseconds: 20));
      expect(await browser.authenticate(Uri.parse('https://pbx.fernhill.example/x')), isNull);
      expect(browser.waiting, isFalse);
      final none = DesktopBrowserSignIn(open: (_) async => false);
      await expectLater(none.authenticate(Uri.parse('https://pbx.fernhill.example/x')), throwsStateError);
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
      expect(await openInSystemBrowser(url, run: run, platform: TargetPlatform.windows), isTrue);
      expect(await openInSystemBrowser(url, run: run, platform: TargetPlatform.macOS), isTrue);
      expect(await openInSystemBrowser(url, run: run, platform: TargetPlatform.linux), isTrue);
      expect(ran, ['rundll32 url.dll,FileProtocolHandler $url', 'open $url', 'xdg-open $url']);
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

    test(
      'Linux from a deb or rpm: the package\'s menu entry takes the links, none of the person\'s hides it',
      () async {
        final system = Directory('${home.path}/usr-share-applications')..createSync();
        File('${system.path}/org.neopbx.app.desktop').writeAsStringSync(
          '[Desktop Entry]\nName=NeoPBX\nExec=/opt/neopbx/neopbx %u\nMimeType=x-scheme-handler/tel;\n',
        );
        final own = File('${home.path}/.local/share/applications/org.neopbx.app.desktop')
          ..createSync(recursive: true)
          ..writeAsStringSync('[Desktop Entry]\nNoDisplay=true\n');
        final ran = <String>[];
        final d = DesktopIntegration(
          platform: TargetPlatform.linux,
          environment: {'HOME': home.path},
          executable: '/opt/neopbx/neopbx',
          systemApplications: [system.path],
          run: (exe, args) async {
            ran.add([exe, ...args].join(' '));
            return (exitCode: 0, stdout: '');
          },
        );
        await d.registerLinks(phoneLinks: true);
        expect(own.existsSync(), isFalse, reason: 'it would hide the menu entry');
        expect(ran, contains('xdg-mime default org.neopbx.app.desktop x-scheme-handler/tel'));
      },
    );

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
          'MimeType=x-scheme-handler/neopbx;x-scheme-handler/org.neopbx.app;x-scheme-handler/tel;'
          'x-scheme-handler/callto;x-scheme-handler/sip;',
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
      ]);
    });

    test('Linux: an AppImage starts itself, not the file inside it', () async {
      final d = DesktopIntegration(
        platform: TargetPlatform.linux,
        environment: {'HOME': home.path, 'APPIMAGE': '/home/clara/Apps/NeoPBX x86_64.AppImage'},
        executable: '/tmp/.mount_NeoPBX/neopbx',
        run: (_, _) async => (exitCode: 0, stdout: ''),
      );
      await d.setAutostart(true);
      final auto = File('${home.path}/.config/autostart/org.neopbx.app.desktop').readAsStringSync();
      expect(auto, contains(r'Exec="/home/clara/Apps/NeoPBX x86_64.AppImage" --hidden'));
    });

    test('Windows: the Run key and the classes of the person', () async {
      final ran = <List<String>>[];
      const exe = r'C:\Program Files\NeoPBX\neopbx.exe';
      final d = DesktopIntegration(
        platform: TargetPlatform.windows,
        environment: const {},
        executable: exe,
        run: (e, args) async {
          ran.add([e, ...args]);
          final query = args.first == 'query';
          return (exitCode: 0, stdout: query ? '    (Default)    REG_SZ    "$exe" "%1"' : '');
        },
      );
      await d.setAutostart(true);
      expect(ran.single, [
        'reg',
        'add',
        r'HKCU\Software\Microsoft\Windows\CurrentVersion\Run',
        '/v',
        'NeoPBX',
        '/t',
        'REG_SZ',
        '/d',
        '"$exe" --hidden',
        '/f',
      ]);
      ran.clear();
      List<String> lines() => [for (final r in ran) r.join('|')];
      await d.registerLinks(phoneLinks: true);
      expect(
        lines(),
        contains(
          ['reg', 'add', r'HKCU\Software\Classes\tel\shell\open\command', '/ve', '/d', '"$exe" "%1"', '/f'].join('|'),
        ),
      );
      expect(
        lines(),
        contains(
          ['reg', 'add', r'HKCU\Software\Classes\org.neopbx.app', '/v', 'URL Protocol', '/d', '', '/f'].join('|'),
        ),
      );
      ran.clear();
      await d.registerLinks(phoneLinks: false);
      expect(lines(), contains(['reg', 'delete', r'HKCU\Software\Classes\tel', '/f'].join('|')));
      expect(ran.where((r) => r[1] == 'add' && r[2].contains(r'\tel')), isEmpty);
    });

    test('Windows: another program\'s phone links stay', () async {
      final ran = <List<String>>[];
      final d = DesktopIntegration(
        platform: TargetPlatform.windows,
        environment: const {},
        executable: r'C:\NeoPBX\neopbx.exe',
        run: (e, args) async {
          ran.add([e, ...args]);
          return (
            exitCode: 0,
            stdout: args.first == 'query' ? r'    (Default)    REG_SZ    "C:\Other\phone.exe" "%1"' : '',
          );
        },
      );
      await d.registerLinks(phoneLinks: false);
      expect(ran.where((r) => r[1] == 'delete'), isEmpty);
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
