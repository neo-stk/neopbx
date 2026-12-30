import 'dart:convert';
import 'dart:io';

import '../../core/api/api_caller.dart';
import '../../core/api/app_api_caller.dart';
import '../../core/api/http_api_caller.dart' as http show appVersion;
import '../../core/api/http_api_caller.dart' hide appVersion;
import '../../core/api/server_address.dart';
import '../../core/phone_systems/connection.dart';

/// One push registration of this install (docs/push-relay.md, "Phone system API").
class PushRegistration {
  const PushRegistration({
    required this.platform,
    required this.token,
    required this.deviceCredential,
    this.appVersion = http.appVersion,
    this.appId = 'org.neopbx.app',
    this.alertsOff = const [],
  });

  /// `android`, `ios_voip` or `ios_alert`.
  final String platform;
  final String token;
  final String deviceCredential;
  final String appVersion;
  final String appId;

  /// The alert wakes the notification settings turned off (`message`,
  /// `voicemail`, `fax`): the server sends none of them to this install.
  final List<String> alertsOff;

  PushRegistration without(String alert) => PushRegistration(
    platform: platform,
    token: token,
    deviceCredential: deviceCredential,
    appVersion: appVersion,
    alertsOff: [
      for (final kind in alertsOff)
        if (kind != alert) kind,
    ],
  );

  /// `voip` for `ios_voip`, `alert` for the others.
  String get kind => platform == 'ios_voip' ? 'voip' : 'alert';

  Map<String, Object?> toJson() => {
    'platform': platform,
    'kind': kind,
    'token': token,
    'app_version': appVersion,
    'app_id': appId,
    'device_credential': deviceCredential,
    // Left out when every alert is on, so the body stays the one every
    // server takes.
    if (alertsOff.isNotEmpty) 'alerts_off': alertsOff,
  };
}

/// One item a wake is about, read with the device credential.
class PushItem {
  const PushItem({
    required this.handle,
    required this.kind,
    required this.itemId,
    required this.state,
    this.fromName = '',
    this.fromNumber = '',
  });

  factory PushItem.fromJson(Map<String, Object?> json) => PushItem(
    handle: json['handle'] as String? ?? '',
    kind: json['kind'] as String? ?? '',
    itemId: json['item_id'] as String? ?? '',
    state: json['state'] as String? ?? '',
    fromName: json['from_name'] as String? ?? '',
    fromNumber: json['from_number'] as String? ?? '',
  );

  final String handle;

  /// `incoming_call`, `message` or `voicemail`.
  final String kind;

  /// The call id, the conversation id or the voicemail message id.
  final String itemId;

  /// `ringing` or `missed` for a call, `new` for the others.
  final String state;
  final String fromName;
  final String fromNumber;

  /// A test call the person asked for (`POST .../push/test`): no caller.
  bool get isTestCall => kind == 'incoming_call' && itemId == 'test' && state.startsWith('test_');
}

/// What the server answers a calling device's push registration.
class PushRegistrationAnswer {
  const PushRegistrationAnswer({required this.serverId, this.wakesFailing = false});

  /// The relay's server id, empty while push is off or not registered yet.
  final String serverId;

  /// The last wake to this token did not go out (#903).
  final bool wakesFailing;
}

/// The push routes of one phone system.
abstract interface class PushServerApi {
  /// Saves [registration] for this install's calling device and answers the
  /// relay's server id and whether wakes to it go out.
  Future<PushRegistrationAnswer> register({
    required String deviceId,
    required String sipPassword,
    required PushRegistration registration,
  });

  /// Removes every push registration of this install's calling device.
  Future<void> remove({required String deviceId, required String sipPassword});

  /// Saves the alert [registration] for the account's notices, for a
  /// sign-in without a calling device (#1614). Calls never wake it.
  Future<String> registerAccount({required PushRegistration registration});

  /// The items waiting for this device, or only the one of [handle]. Needs no
  /// session, only the device credential, so it works right after a wake.
  /// An empty [deviceId] reads the account registration's items.
  Future<List<PushItem>> pending({required String deviceId, required String deviceCredential, String? handle});

  /// Asks the server to ring this phone as a test after [delaySeconds];
  /// answers the wake's handle.
  Future<String> testCall({required String deviceId, required String sipPassword, required int delaySeconds});

  /// Declines the call the wake [handle] rang on this phone: the person's
  /// other devices keep ringing. Needs only the device credential.
  Future<void> decline({required String deviceId, required String deviceCredential, required String handle});
}

/// [PushServerApi] over a signed-in [ServerConnection].
class ServerPushApi implements PushServerApi {
  ServerPushApi(this.connection, {HttpClient? client}) : _client = client ?? secureHttpClient();

  final ServerConnection connection;
  final HttpClient _client;

  ServerAddress get _address => connection.address;

  Future<Object?> _withSipPassword(String method, String path, String sipPassword, {Object? body}) {
    final caller = connection.caller;
    if (caller is! AppApiCaller) {
      throw const ApiException(ApiFailure.refused, code: 'app_session_required');
    }
    return caller.jsonWithHeaders(method, path, body: body, headers: {'X-Neopbx-Sip-Password': sipPassword});
  }

  /// A server from before the meetings' notice (#3563) refuses a registration
  /// that turns it off, and calls would not wake the phone: it gets the rest.
  Future<Object?> _knownAlertsOff(PushRegistration registration, Future<Object?> Function(Object body) send) async {
    try {
      return await send(registration.toJson());
    } on ApiException catch (e) {
      if (e.code != 'mobile_push_input_invalid' || !registration.alertsOff.contains('knock')) rethrow;
      return send(registration.without('knock').toJson());
    }
  }

  @override
  Future<PushRegistrationAnswer> register({
    required String deviceId,
    required String sipPassword,
    required PushRegistration registration,
  }) async {
    final data = await _knownAlertsOff(
      registration,
      (body) =>
          _withSipPassword('PUT', '/api/me/devices/${Uri.encodeComponent(deviceId)}/push', sipPassword, body: body),
    );
    if (data is! Map<String, Object?>) return const PushRegistrationAnswer(serverId: '');
    return PushRegistrationAnswer(
      serverId: data['server_id'] as String? ?? '',
      wakesFailing: data['wakes_failing'] == true,
    );
  }

  @override
  Future<String> registerAccount({required PushRegistration registration}) async {
    final caller = connection.caller;
    if (caller is! AppApiCaller) {
      throw const ApiException(ApiFailure.refused, code: 'app_session_required');
    }
    final data = await _knownAlertsOff(
      registration,
      (body) => caller.jsonWithHeaders('PUT', '/api/me/push', body: body, headers: const {}),
    );
    return data is Map<String, Object?> ? (data['server_id'] as String? ?? '') : '';
  }

  @override
  Future<void> remove({required String deviceId, required String sipPassword}) async {
    await _withSipPassword('DELETE', '/api/me/devices/${Uri.encodeComponent(deviceId)}/push', sipPassword);
  }

  @override
  Future<String> testCall({required String deviceId, required String sipPassword, required int delaySeconds}) async {
    final data = await _withSipPassword(
      'POST',
      '/api/me/devices/${Uri.encodeComponent(deviceId)}/push/test',
      sipPassword,
      body: {'delay_seconds': delaySeconds},
    );
    return data is Map<String, Object?> ? (data['handle'] as String? ?? '') : '';
  }

  @override
  Future<void> decline({required String deviceId, required String deviceCredential, required String handle}) async {
    final response = await sendHttpRequest(
      client: _client,
      address: _address,
      method: 'POST',
      path: '/api/me/devices/${Uri.encodeComponent(deviceId)}/push/decline',
      headers: {'Authorization': 'Device $deviceCredential'},
      body: ApiBody.json({'handle': handle}),
      timeout: const Duration(seconds: 10),
    );
    final error = readEnvelope(response);
    if (error != null) throw error;
  }

  @override
  Future<List<PushItem>> pending({required String deviceId, required String deviceCredential, String? handle}) async {
    final response = await sendHttpRequest(
      client: _client,
      address: _address,
      method: 'GET',
      path: deviceId.isEmpty ? '/api/me/push/pending' : '/api/me/devices/${Uri.encodeComponent(deviceId)}/push/pending',
      query: {'handle': ?handle, 'limit': '20', 'offset': '0'},
      headers: {'Authorization': 'Device $deviceCredential'},
      timeout: const Duration(seconds: 10),
    );
    final error = readEnvelope(response);
    if (error != null) throw error;
    final decoded = response.body.isEmpty ? null : jsonDecode(response.text);
    final data = decoded is Map<String, Object?> ? decoded['data'] : null;
    final items = data is Map<String, Object?> ? data['items'] : null;
    if (items is! List) return const [];
    return [
      for (final item in items)
        if (item is Map<String, Object?>) PushItem.fromJson(item),
    ];
  }
}
