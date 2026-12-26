/// Why a typed address is not one the app can use.
enum AddressProblem {
  /// Nothing typed.
  empty,

  /// Not an address at all.
  invalid,

  /// Plain http outside a development build.
  plainHttp,
}

/// The address of a phone system: scheme, host and port, nothing else.
class ServerAddress {
  const ServerAddress._(this.uri);

  /// Reads what a person typed: "pbx.example.com", "https://pbx.example.com/",
  /// "pbx.example.com:8443". Without a scheme it is https. A path, a query
  /// and credentials are dropped or refused. Plain http only when
  /// [allowPlainHttp] (a development build talking to the test stack).
  static (ServerAddress?, AddressProblem?) parse(String input, {bool allowPlainHttp = false}) {
    final text = input.trim();
    if (text.isEmpty) return (null, AddressProblem.empty);
    final withScheme = text.contains('://') ? text : 'https://$text';
    final uri = Uri.tryParse(withScheme);
    if (uri == null || uri.host.isEmpty || uri.userInfo.isNotEmpty) return (null, AddressProblem.invalid);
    if (uri.scheme != 'https' && uri.scheme != 'http') return (null, AddressProblem.invalid);
    // A character no host has (a space, an umlaut) comes back percent-encoded; an IPv6 zone may hold a %.
    if (uri.host.contains('%') && !uri.host.contains(':')) return (null, AddressProblem.invalid);
    if (uri.hasQuery || uri.hasFragment) return (null, AddressProblem.invalid);
    if (uri.scheme == 'http' && !allowPlainHttp) return (null, AddressProblem.plainHttp);
    final clean = Uri(scheme: uri.scheme, host: uri.host.toLowerCase(), port: uri.hasPort ? uri.port : null);
    return (ServerAddress._(clean), null);
  }

  /// An address read back from storage; null when it no longer reads.
  static ServerAddress? stored(String value, {bool allowPlainHttp = false}) =>
      parse(value, allowPlainHttp: allowPlainHttp).$1;

  /// Scheme, host and port, without a trailing slash.
  final Uri uri;

  bool get secure => uri.scheme == 'https';

  /// "https://pbx.example.com": also the Origin the app sends, which the
  /// server's socket and CSRF checks expect to be its own.
  String get origin => uri.toString();

  /// The host with a port other than the default, for people to read.
  String get display => uri.hasPort && uri.port != (secure ? 443 : 80) ? '${uri.host}:${uri.port}' : uri.host;

  /// The address of [path] on this server.
  Uri resolve(String path, [Map<String, String>? query]) {
    final p = Uri.parse(path);
    return uri.replace(path: p.path, queryParameters: query == null || query.isEmpty ? null : query);
  }

  /// The websocket address of [path]: wss for https, ws for http.
  Uri socket(String path, [Map<String, String>? query]) => resolve(path, query).replace(scheme: secure ? 'wss' : 'ws');

  @override
  bool operator ==(Object other) => other is ServerAddress && other.uri == uri;

  @override
  int get hashCode => uri.hashCode;

  @override
  String toString() => origin;
}
