// The app's side of managed_authorities_test.dart: TLS servers on the phone
// with the certificates the host sends, and the app's own connections to them.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/widgets.dart';
import 'package:flutter_driver/driver_extension.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/net/websocket.dart';
import 'package:neopbx/core/platform/managed_authorities.dart';

final _callers = <String, (ServerAddress, HttpApiCaller)>{};

Future<void> _serve(String name, String pem) async {
  final bytes = utf8.encode(pem);
  final server = await HttpServer.bindSecure(
    InternetAddress.loopbackIPv4,
    0,
    SecurityContext()
      ..useCertificateChainBytes(bytes)
      ..usePrivateKeyBytes(bytes),
  );
  server.listen((r) async {
    if (WebSocketTransformer.isUpgradeRequest(r)) {
      await (await WebSocketTransformer.upgrade(r)).close();
      return;
    }
    r.response.headers.persistentConnection = false;
    r.response.headers.contentType = ContentType.json;
    r.response.write('{"success":true,"data":{}}');
    await r.response.close();
  });
  final address = ServerAddress.parse('https://127.0.0.1:${server.port}').$1!;
  // One client for the whole test, as a signed-in phone system has one
  _callers[name] = (address, HttpApiCaller(address: address, cookies: CookieJar()));
}

/// `request socket`, each "ok" or why it was refused.
Future<String> _connect(String name) async {
  final (address, caller) = _callers[name]!;
  String request;
  try {
    await caller.json('GET', '/api/health');
    request = 'ok';
  } on ApiException catch (e) {
    request = e.certificate?.name ?? e.failure.name;
  }
  try {
    await (await openServerSocket(address, '/ws/sip', cookies: CookieJar())).close();
    return '$request ok';
  } on TlsException {
    return '$request refused';
  }
}

void main() {
  enableFlutterDriverExtension(
    handler: (message) async {
      final [what, name, pem] = [...(jsonDecode(message!) as List).cast<String>(), '', ''].take(3).toList();
      switch (what) {
        case 'serve':
          await _serve(name, pem);
          return '';
        case 'connect':
          return _connect(name);
        case 'notes':
          return managedAuthorities.notes.join('\n');
      }
      return 'unknown';
    },
  );
  runApp(const SizedBox());
}
