import 'dart:io';
import 'dart:typed_data';

/// Why a server's certificate was refused. The platform decides whether it
/// is; this only finds the words for the person.
enum CertificateProblem {
  /// It has run out, or is not valid yet.
  expired,

  /// It belongs to another server.
  name,

  /// The platform does not trust the authority that issued it.
  authority,
}

final _refused = Expando<X509Certificate>('refused certificate');

/// Refuses every certificate the platform refused, and remembers it for
/// [certificateProblem].
bool Function(X509Certificate, String, int) refuseCertificate(HttpClient client) => (certificate, host, port) {
  _refused[client] = certificate;
  return false;
};

/// Why [client] refused the certificate of [host], or null when the
/// handshake failed for another reason. The systems word it differently
/// (Apple's says only that the check failed), so the certificate itself is
/// read as well; when several apply, the first of [CertificateProblem]
/// counts.
CertificateProblem? certificateProblem(TlsException error, HttpClient client, String host, {DateTime? now}) {
  final certificate = _refused[client];
  _refused[client] = null;
  final text = '${error.message} ${error.osError?.message ?? ''}'.toLowerCase();
  if (!text.contains('certificate_verify_failed') && certificate == null) return null;
  final at = now ?? DateTime.now();
  if (text.contains('has expired') ||
      text.contains('not yet valid') ||
      (certificate != null && (at.isAfter(certificate.endValidity) || at.isBefore(certificate.startValidity)))) {
    return CertificateProblem.expired;
  }
  if (text.contains('mismatch') || (certificate != null && namesAnother(certificate.der, host))) {
    return CertificateProblem.name;
  }
  return CertificateProblem.authority;
}

/// Whether the certificate names servers (subjectAltName) and [host] is not
/// among them. False for one without names, such as an authority's.
bool namesAnother(Uint8List der, String host) {
  final names = _subjectAltNames(der);
  if (names.isEmpty) return false;
  final address = InternetAddress.tryParse(host.replaceAll(RegExp(r'^\[|\]$'), ''));
  final wanted = host.toLowerCase();
  for (final (tag, value) in names) {
    if (tag == 0x87 && address != null) {
      final raw = address.rawAddress;
      if (raw.length == value.length && Iterable<int>.generate(raw.length).every((i) => raw[i] == value[i])) {
        return false;
      }
    } else if (tag == 0x82 && address == null) {
      final name = String.fromCharCodes(value).toLowerCase();
      if (name == wanted) return false;
      final dot = wanted.indexOf('.');
      if (name.startsWith('*.') && dot > 0 && wanted.substring(dot) == name.substring(1)) return false;
    }
  }
  return true;
}

/// The entries of the subjectAltName extension (2.5.29.17): tag and value.
List<(int, Uint8List)> _subjectAltNames(Uint8List der) {
  const oid = [0x06, 0x03, 0x55, 0x1d, 0x11];
  var at = -1;
  for (var i = 0; i + oid.length < der.length && at < 0; i++) {
    if (Iterable<int>.generate(oid.length).every((k) => der[i + k] == oid[k])) at = i + oid.length;
  }
  if (at < 0) return const [];
  try {
    // An optional "critical", then the octet string that holds the list
    if (der[at] == 0x01) at += 2 + der[at + 1];
    final (_, string, _) = _element(der, at);
    final (_, list, _) = _element(string, 0);
    final names = <(int, Uint8List)>[];
    for (var i = 0; i < list.length;) {
      final (tag, value, next) = _element(list, i);
      names.add((tag, value));
      i = next;
    }
    return names;
  } on RangeError {
    return const [];
  }
}

/// One DER element at [at]: its tag, its value and where the next begins.
(int, Uint8List, int) _element(Uint8List bytes, int at) {
  var length = bytes[at + 1];
  var start = at + 2;
  if (length >= 0x80) {
    final count = length & 0x7f;
    length = 0;
    for (var i = 0; i < count; i++) {
      length = length << 8 | bytes[start++];
    }
  }
  return (bytes[at], Uint8List.sublistView(bytes, start, start + length), start + length);
}
