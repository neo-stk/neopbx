import 'dial_contacts.dart';
import 'number_format.dart';

/// The letters on each key, for typing a name with the digits.
const _t9 = {
  'a': '2', 'b': '2', 'c': '2', 'ä': '2', 'á': '2', 'à': '2', 'â': '2', 'ã': '2', 'å': '2', 'ç': '2', 'ć': '2', //
  'd': '3', 'e': '3', 'f': '3', 'é': '3', 'è': '3', 'ê': '3', 'ë': '3', 'ę': '3', //
  'g': '4', 'h': '4', 'i': '4', 'í': '4', 'ì': '4', 'î': '4', 'ï': '4', //
  'j': '5', 'k': '5', 'l': '5', 'ł': '5', //
  'm': '6', 'n': '6', 'o': '6', 'ö': '6', 'ñ': '6', 'ń': '6', 'ó': '6', 'ò': '6', 'ô': '6', 'õ': '6', 'ø': '6', //
  'p': '7', 'q': '7', 'r': '7', 's': '7', 'ß': '7', 'ś': '7', 'š': '7', //
  't': '8', 'u': '8', 'v': '8', 'ü': '8', 'ú': '8', 'ù': '8', 'û': '8', //
  'w': '9', 'x': '9', 'y': '9', 'z': '9', 'ý': '9', 'ź': '9', 'ż': '9', 'ž': '9', //
};

final _hasLetters = RegExp(r'[^\d\s+*#()\-/.]');
final _whitespace = RegExp(r'\s+');

/// Whether [query] is a name to search, not a number to call.
bool isNameQuery(String query) => _hasLetters.hasMatch(query);

/// A word as the digits of its letters: "Lea" is "532".
String t9Word(String word) {
  final lower = word.toLowerCase();
  final buffer = StringBuffer();
  for (var i = 0; i < lower.length; i++) {
    final mapped = _t9[lower[i]];
    if (mapped != null) buffer.write(mapped);
  }
  return buffer.toString();
}

/// Pre-indexed contact entry so per-keypress search over thousands of contacts
/// allocates almost nothing and does no regex work in the inner loop.
class _IndexedContact {
  factory _IndexedContact.from(DialContact contact, String? country) {
    final nameLower = contact.name.toLowerCase();
    final words = nameLower.split(_whitespace).where((w) => w.isNotEmpty).toList(growable: false);
    final t9Words = [for (final w in words) t9Word(w)];
    final number = dialDigits(contact.number);
    final local = canonicalNumber(contact.number, country: country);
    final rank = contact.recentRank;
    final boost = rank == null ? 0.0 : (6 - rank * 0.5).clamp(0, 6).toDouble();
    return _IndexedContact._(
      contact: contact,
      nameLower: nameLower,
      words: words,
      t9Words: t9Words,
      number: number,
      local: local,
      extension: contact.extension,
      boost: boost,
    );
  }

  const _IndexedContact._({
    required this.contact,
    required this.nameLower,
    required this.words,
    required this.t9Words,
    required this.number,
    required this.local,
    required this.extension,
    required this.boost,
  });

  final DialContact contact;
  final String nameLower;
  final List<String> words;
  final List<String> t9Words;
  final String number;
  final String local;
  final String? extension;
  final double boost;
}

/// Pre-indexed set of contacts for fast keypress matching.
class ContactSearchIndex {
  ContactSearchIndex(List<DialContact> contacts, {this.country})
    : _entries = [for (final c in contacts) _IndexedContact.from(c, country)],
      length = contacts.length;

  ContactSearchIndex._(this._entries, this.country) : length = _entries.length;

  final List<_IndexedContact> _entries;

  /// The phone system's country, which national numbers belong to.
  final String? country;
  final int length;

  /// Returns a copy where the entry with [id] is replaced by [contact] without
  /// re-indexing the remaining entries.
  ContactSearchIndex replaceContact(String id, DialContact contact) => ContactSearchIndex._([
    for (final entry in _entries)
      if (entry.contact.id == id) _IndexedContact.from(contact, country) else entry,
  ], country);

  /// Returns a copy without on-device contacts.
  ContactSearchIndex withoutDeviceContacts() => ContactSearchIndex._([
    for (final entry in _entries)
      if (entry.contact.source != DialSource.device) entry,
  ], country);

  /// Up to [limit] contacts that match [query], the best first.
  List<DialContact> search(String query, {int limit = 3}) {
    final q = query.trim();
    if (q.isEmpty || limit <= 0 || _entries.isEmpty) return const [];
    final letters = _hasLetters.hasMatch(q);
    final lower = letters ? q.toLowerCase() : '';
    final digits = letters ? '' : dialDigits(q);
    final queryCanonical = letters ? '' : canonicalNumber(q, country: country);
    if (!letters && digits.isEmpty) return const [];

    // Keep only the top [limit] matches in descending score order so a
    // single-digit query over 5,000 contacts does not sort thousands of rows.
    final topContacts = <DialContact>[];
    final topScores = <double>[];

    for (var i = 0; i < _entries.length; i++) {
      final entry = _entries[i];
      var score = 0.0;
      if (letters) {
        if (entry.nameLower.startsWith(lower)) {
          score = 90;
        } else {
          var wordMatch = false;
          for (var j = 0; j < entry.words.length; j++) {
            if (entry.words[j].startsWith(lower)) {
              wordMatch = true;
              break;
            }
          }
          if (wordMatch) {
            score = 80;
          } else if (entry.nameLower.contains(lower)) {
            score = 50;
          }
        }
      } else {
        // An extension is only itself, never the end of an outside number
        final local = entry.extension == null ? queryCanonical : digits;
        if (entry.number == digits || entry.local == digits || entry.local == local) {
          score = 100;
        } else if (entry.extension != null && entry.extension!.startsWith(digits)) {
          score = 85;
        } else if (entry.local.startsWith(digits) ||
            entry.number.startsWith(digits) ||
            (local.isNotEmpty && entry.local.startsWith(local))) {
          score = 70;
        } else if (digits.length > 1) {
          var t9Match = false;
          for (var j = 0; j < entry.t9Words.length; j++) {
            if (entry.t9Words[j].startsWith(digits)) {
              t9Match = true;
              break;
            }
          }
          if (t9Match) {
            score = 60;
          } else if (entry.local.contains(digits) || entry.number.contains(digits)) {
            score = 40;
          }
        }
      }
      if (score <= 0) continue;
      final total = score + entry.boost;
      if (topScores.length == limit && total <= topScores.last) continue;
      var pos = topScores.length;
      while (pos > 0 && total > topScores[pos - 1]) {
        pos--;
      }
      if (topScores.length < limit) {
        topContacts.insert(pos, entry.contact);
        topScores.insert(pos, total);
      } else {
        topContacts
          ..removeLast()
          ..insert(pos, entry.contact);
        topScores
          ..removeLast()
          ..insert(pos, total);
      }
    }
    return topContacts;
  }
}

/// Up to [limit] contacts that match [query], the best first.
///
/// Digits match a whole number (100), the start of an extension (85), the
/// start of a number (70), a name typed on the keys (60) or the inside of a
/// number (40). Letters match the start of the name (90), the start of a
/// word in it (80) or anything inside it (50). People called lately rank
/// higher.
List<DialContact> rankMatches(String query, List<DialContact> contacts, {int limit = 3, String? country}) =>
    ContactSearchIndex(contacts, country: country).search(query, limit: limit);
