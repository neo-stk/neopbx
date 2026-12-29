import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/dialpad/dial_contacts.dart';
import 'package:neopbx/features/dialpad/matching.dart';

void main() {
  const people = FakeDialContacts.people;
  List<String> names(String q, {String? country = 'DE'}) =>
      rankMatches(q, people, country: country).map((c) => c.name).toList();

  test('an extension typed in full is the best match', () {
    expect(names('202').first, 'Lea Brandt');
  });

  test('a start of an extension matches its people, at most three', () {
    final found = names('30');
    expect(found, hasLength(3));
    expect(found, containsAll(['Mira Novak', 'Ben Schulz', 'Aylin Kaya']));
  });

  test('a whole outside number written another way matches', () {
    expect(names('03023125417').first, 'Nordlicht Bäckerei');
  });

  test('a national number names no contact abroad, and none while the country is not known', () {
    expect(names('03023125417', country: 'AT'), isEmpty);
    expect(names('03023125417', country: null), isEmpty);
  });

  test('names typed on the keys match (T9)', () {
    expect(t9Word('Lea'), '532');
    expect(names('532').first, 'Lea Brandt');
  });

  test('letters match the start of a word before the inside of a name', () {
    expect(names('kay').first, 'Aylin Kaya');
    expect(names('ka').first, 'Kanzlei Voss & Partner');
    expect(names('voss').first, 'Kanzlei Voss & Partner');
  });

  test('people called lately come first among equals', () {
    // Jonas (recent rank 5) and Lea (2) both start with 20; Lea was called later.
    expect(names('20').take(2), ['Lea Brandt', 'Jonas Weber']);
  });

  test('nothing typed matches nobody', () {
    expect(names(''), isEmpty);
    expect(names('99999'), isEmpty);
  });
}
