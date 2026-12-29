import 'dart:io';

import 'package:material_ui/material_ui.dart';

import '../../core/api/http_api_caller.dart';
import '../../core/phone_systems/phone_system.dart';
import 'settings_providers.dart';

/// Builds a shareable diagnostics file with no tokens, cookies, phone numbers,
/// extension numbers, user names, system names or hostnames.
String buildRedactedDiagnostics({
  required DateTime timestamp,
  required PhoneSystems systems,
  required Map<String, String> serverVersions,
  required ThemeMode themeMode,
  required Locale? locale,
  required CallSettings callSettings,
  required NotificationSettings notificationSettings,
  required AppLockSettings appLockSettings,
  required PermissionsSnapshot? permissions,
  List<String> recentEvents = const [],
  List<String> desktop = const [],
  List<String> authorities = const [],
  String? sessionNotes,
}) {
  final sensitive = <String>[
    for (final s in systems.systems) ...[
      s.name,
      s.address.origin,
      s.address.display,
      s.address.uri.host,
      s.username,
      s.displayName,
      s.extension,
    ],
  ];

  final buf = StringBuffer()
    ..writeln('NeoPBX diagnostics')
    ..writeln('Generated: ${timestamp.toUtc().toIso8601String()}')
    ..writeln('App version: $appVersion')
    ..writeln('Platform: ${Platform.operatingSystem}')
    ..writeln('Appearance: ${themeMode.name}')
    ..writeln('Language: ${locale?.toLanguageTag() ?? 'system'}')
    ..writeln('Phone systems: ${systems.systems.length}')
    ..writeln('Active system index: ${_activeIndex(systems)}');

  for (var i = 0; i < systems.systems.length; i++) {
    final s = systems.systems[i];
    final version = serverVersions[s.id] ?? s.version;
    final safeVersion = version.isEmpty ? 'unknown' : redactDiagnosticsText(version, sensitiveValues: sensitive);
    buf.writeln(
      'System ${i + 1}: signed_in=${s.signedIn}, has_extension=${s.extension.isNotEmpty}, '
      'server_version=$safeVersion',
    );
  }

  buf
    ..writeln(
      'Call settings: ring_tone=${callSettings.ringTone.name}, vibration=${callSettings.vibration}, '
      'default_route=${callSettings.defaultRoute.name}, call_waiting=${callSettings.callWaiting}, '
      'phone_call_list=${callSettings.showInPhoneCallList}, noise_default=${callSettings.noiseSuppressionDefault}, echo=${callSettings.echoCancellation}, '
      'smart_paste=${callSettings.smartPaste}',
    )
    ..writeln(
      'Notifications: calls=true, messages=${notificationSettings.messages}, '
      'voicemail=${notificationSettings.voicemail}, missed=${notificationSettings.missedCalls}, '
      'hide_preview=${notificationSettings.hideMessagePreview}',
    )
    ..writeln(
      'Permissions: microphone=${permissions?.microphone.name ?? 'unknown'}, '
      'notifications=${permissions?.notifications.name ?? 'unknown'}',
    )
    ..writeln('App lock: enabled=${appLockSettings.enabled}, timeout_seconds=${appLockSettings.timeoutSeconds}')
    // The notes of spent refresh tokens (#1189): what went wrong, in words.
    ..writeln('Session notes: ${sessionNotes ?? 'ok'}');

  // What the device management entered (docs/mobile.md, Certificates)
  if (authorities.isNotEmpty) {
    buf.writeln('Certificate authorities of the device management:');
    for (final line in authorities) {
      buf.writeln('  - ${redactDiagnosticsText(line, sensitiveValues: sensitive)}');
    }
  }

  if (desktop.isNotEmpty) {
    buf.writeln('Desktop:');
    for (final line in desktop) {
      buf.writeln('  - ${redactDiagnosticsText(line, sensitiveValues: sensitive)}');
    }
  }

  if (recentEvents.isNotEmpty) {
    buf.writeln('Events:');
    for (final line in recentEvents) {
      buf.writeln('  - ${redactDiagnosticsText(line, sensitiveValues: sensitive)}');
    }
  }

  return buf.toString();
}

int _activeIndex(PhoneSystems systems) {
  final activeId = systems.active?.id;
  if (activeId == null) return 0;
  final idx = systems.systems.indexWhere((s) => s.id == activeId);
  return idx < 0 ? 0 : idx + 1;
}

/// Strips tokens, cookies, bearer secrets, email addresses, URLs, URIs, IPv4
/// and IPv6 addresses, phone numbers and any caller-supplied sensitive strings
/// from [input].
String redactDiagnosticsText(String input, {Iterable<String> sensitiveValues = const []}) {
  // Preserve a leading ISO-8601 UTC timestamp so a 4-digit extension such as
  // "2026" cannot corrupt event timestamps.
  var prefix = '';
  var out = input;
  final leadingStamp = RegExp(r'^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z\s+').firstMatch(out);
  if (leadingStamp != null) {
    prefix = leadingStamp.group(0)!;
    out = out.substring(prefix.length);
  }

  // Replace known names, hostnames, usernames and extensions first (longest first),
  // without corrupting structured numeric call metrics such as sip=200 or rtt_ms=31.
  final exact = sensitiveValues.map((v) => v.trim()).where((v) => v.length >= 2).toSet().toList()
    ..sort((a, b) => b.length.compareTo(a.length));
  for (final value in exact) {
    final escaped = RegExp.escape(value);
    final isDigitsOnly = RegExp(r'^\d+$').hasMatch(value);
    final pattern = isDigitsOnly ? '(?<![A-Za-z0-9_=])\\b$escaped\\b' : (value.length < 4 ? '\\b$escaped\\b' : escaped);
    out = out.replaceAll(RegExp(pattern, caseSensitive: false), '[redacted]');
  }

  // API and app session tokens (npt_, npa_, npr_), JWTs, Cookie headers, bearer/DPoP tokens and hex secrets.
  out = out.replaceAll(RegExp(r'\bnp[atr]_[A-Za-z0-9._-]+\b'), '[redacted-token]');
  out = out.replaceAll(RegExp(r'\beyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}(?:\.[A-Za-z0-9_-]*)?'), '[redacted-token]');
  out = out.replaceAll(RegExp(r'\b(?:Set-Cookie|Cookie)\s*:\s*[^\r\n]+', caseSensitive: false), 'Cookie: [redacted]');
  out = out.replaceAllMapped(
    RegExp(
      r'\b(neopbx\.sid|neopbx[._]csrf|session_id|csrf_token|refresh_token|access_token|id_token|api_key|challenge|token|secret|password|authorization|dpop)\s*[:=]\s*\S+',
      caseSensitive: false,
    ),
    (m) => '${m[1]}=[redacted]',
  );
  out = out.replaceAllMapped(
    RegExp(r'\b(code)\s*[:=]\s*(?![0-9]{1,3}\b)\S+', caseSensitive: false),
    (m) => '${m[1]}=[redacted]',
  );
  out = out.replaceAllMapped(
    RegExp(r'\b(Bearer|DPoP)\s+[A-Za-z0-9._~+/=-]+', caseSensitive: false),
    (m) => '${m[1]} [redacted]',
  );
  out = out.replaceAll(RegExp(r'\b[0-9a-fA-F]{32,}\b'), '[redacted-token]');

  // Web, WebSocket, app deep-link, SIP, STUN and TURN URLs/URIs and email addresses.
  out = out.replaceAll(RegExp(r'(?:https?|wss?)://[^\s,;]+', caseSensitive: false), '[redacted-url]');
  out = out.replaceAll(
    RegExp(r'\b(?:neopbx|org\.neopbx\.app|turns?|stuns?|sips?):[^\s,;]+', caseSensitive: false),
    '[redacted-uri]',
  );
  out = out.replaceAll(RegExp(r'\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b'), '[redacted-email]');

  // IPv6 (full 8-group or :: compressed) and IPv4 addresses (preserving 3-part semver and HH:MM:SS).
  out = out.replaceAll(
    RegExp(
      r'\[?(?:\b[0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}\]?'
      r'|\[?(?:[0-9a-fA-F]{1,4}:){1,6}:[0-9a-fA-F]{0,4}\]?'
      r'|\[?(?:[0-9a-fA-F]{1,4})?::(?:[0-9a-fA-F]{1,4}:){0,5}[0-9a-fA-F]{1,4}\]?',
    ),
    '[redacted-ip]',
  );
  out = out.replaceAll(RegExp(r'\b(?:\d{1,3}\.){3}\d{1,3}\b'), '[redacted-ip]');

  // Phone numbers: E.164, 00-prefixed international or national dial strings (including German 030/...).
  out = out.replaceAll(RegExp(r'(?<!\d)\+\d[\d\s\-()./]{5,}\d'), '[redacted-number]');
  out = out.replaceAll(RegExp(r'(?<![\dT:\-.])\b0\d[\d\s\-()/]{5,}\d\b'), '[redacted-number]');

  return '$prefix$out';
}
