import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// The certificate authorities an administrator entered for this app in the
/// device management of an Android phone (docs/mobile.md, Certificates). They
/// count beside the system's, for connections to a NeoPBX server only
/// (`secureHttpClient`). Names and dates are checked as for any other.
ManagedAuthorities managedAuthorities = ManagedAuthorities();

class ManagedAuthorities {
  ManagedAuthorities({this._channel = defaultChannel, bool? supported}) : supported = supported ?? Platform.isAndroid;

  static const defaultChannel = MethodChannel('org.neopbx.app/managed_authorities');

  /// How long the first connection waits for the first look: a phone whose
  /// answer takes longer connects with the system's authorities alone.
  static const firstLook = Duration(seconds: 1);

  final MethodChannel _channel;

  /// Android has a device management that writes a configuration for one app;
  /// the other systems put an administrator's authority into their own store.
  final bool supported;

  SecurityContext? _context;
  List<String> _notes = const [];
  Future<void>? _first;
  bool _waited = false;

  /// What became of each certificate entered, for the diagnostics.
  List<String> get notes => _notes;

  /// What a new connection trusts; null for the system's authorities alone.
  /// Only the first ones wait, for [firstLook] at most: a look that does not
  /// answer costs no later connection anything, and counts once it does.
  Future<SecurityContext?> context() async {
    final first = _first ??= _start();
    if (!_waited) {
      await first.timeout(firstLook, onTimeout: () {});
      _waited = true;
    }
    return _context;
  }

  Future<void> _start() {
    // The management changed the configuration: connections made from now on
    // follow it
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'changed') await _read();
    });
    return _read();
  }

  Future<void> _read() async {
    if (!supported) return;
    try {
      final read = await _channel.invokeMapMethod<String, Object?>('read');
      final notes = [...((read?['notes'] as List?) ?? const []).cast<String>()];
      final pems = ((read?['pem'] as List?) ?? const []).cast<String>();
      SecurityContext? context;
      for (final pem in pems) {
        try {
          final next = context ?? SecurityContext(withTrustedRoots: true);
          next.setTrustedCertificatesBytes(ascii.encode(pem));
          context = next;
        } on Object {
          notes.add('a certificate ignored: the TLS library does not take it');
        }
      }
      _context = context;
      _notes = notes;
    } on Object catch (e) {
      // The answer from before stands: a read that failed takes nothing away
      _notes = [..._notes, 'not read: ${e.runtimeType}'];
      debugPrint('managed authorities: $e');
    }
  }
}
