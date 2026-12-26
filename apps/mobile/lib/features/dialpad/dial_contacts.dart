import 'package:material_ui/material_ui.dart';

import '../../design/widgets/avatar.dart';
import '../../l10n/l10n.dart';

/// Where a match on the dial pad comes from.
enum DialSource { colleague, phonebook, device, recent }

/// A colleague's presence in words: "Available".
String presenceKindLabel(AppLocalizations l10n, PresenceKind kind) => switch (kind) {
  PresenceKind.available => l10n.statusAvailable,
  PresenceKind.onCall => l10n.teamPresenceOnCall,
  PresenceKind.away => l10n.statusAway,
  PresenceKind.doNotDisturb => l10n.statusDnd,
  PresenceKind.offline => l10n.teamPresenceOffline,
};

/// Someone the dial pad can match and call.
@immutable
class DialContact {
  const DialContact({
    required this.id,
    required this.name,
    required this.number,
    required this.source,
    this.extension,
    this.presence,
    this.recentRank,
    this.doNotDisturb = false,
  });

  final String id;
  final String name;

  /// What is dialled: an extension ("202") or a number ("+493023125417").
  final String number;
  final DialSource source;

  /// A colleague's extension; null for others.
  final String? extension;
  final PresenceKind? presence;

  /// Their status is do not disturb, also while [presence] says offline or
  /// on a call.
  final bool doNotDisturb;

  /// 0 for the latest call with them, 1 for the one before, null if none:
  /// people called lately rank higher.
  final int? recentRank;
}

/// The people the dial pad matches what is typed against: colleagues, both
/// phonebooks, the phone's own contacts and recent calls. The screens
/// workstream gives the real one built from those lists; until then the app
/// uses [FakeDialContacts].
abstract interface class DialContactsRepository {
  /// Everyone who could match [query] (the dial pad ranks them).
  Future<List<DialContact>> candidates(String query);

  /// The last number dialled, for the redial row; null without one.
  Future<DialContact?> lastDialled();
}

/// The sample company Fernhill IT, for the gallery, the tests and the app
/// until the real lists are connected.
class FakeDialContacts implements DialContactsRepository {
  const FakeDialContacts({this.empty = false});

  /// No one at all and no redial row.
  final bool empty;

  static const people = [
    DialContact(
      id: 'jonas',
      name: 'Jonas Weber',
      number: '201',
      extension: '201',
      source: DialSource.colleague,
      presence: PresenceKind.available,
      recentRank: 5,
    ),
    DialContact(
      id: 'lea',
      name: 'Lea Brandt',
      number: '202',
      extension: '202',
      source: DialSource.colleague,
      presence: PresenceKind.onCall,
      recentRank: 2,
    ),
    DialContact(
      id: 'lukas',
      name: 'Lukas Meyer',
      number: '203',
      extension: '203',
      source: DialSource.colleague,
      presence: PresenceKind.away,
    ),
    DialContact(
      id: 'mira',
      name: 'Mira Novak',
      number: '300',
      extension: '300',
      source: DialSource.colleague,
      presence: PresenceKind.available,
      recentRank: 4,
    ),
    DialContact(
      id: 'ben',
      name: 'Ben Schulz',
      number: '301',
      extension: '301',
      source: DialSource.colleague,
      presence: PresenceKind.doNotDisturb,
      doNotDisturb: true,
    ),
    DialContact(
      id: 'aylin',
      name: 'Aylin Kaya',
      number: '302',
      extension: '302',
      source: DialSource.colleague,
      presence: PresenceKind.available,
    ),
    DialContact(
      id: 'tomasz',
      name: 'Tomasz Zielinski',
      number: '400',
      extension: '400',
      source: DialSource.colleague,
      presence: PresenceKind.away,
    ),
    DialContact(
      id: 'nordlicht',
      name: 'Nordlicht Bäckerei',
      number: '+493023125417',
      source: DialSource.phonebook,
      recentRank: 0,
    ),
    DialContact(
      id: 'praxis',
      name: 'Praxis Dr. Albrecht',
      number: '03023125234',
      source: DialSource.phonebook,
      recentRank: 1,
    ),
    DialContact(
      id: 'kanzlei',
      name: 'Kanzlei Voss & Partner',
      number: '+493023125682',
      source: DialSource.phonebook,
      recentRank: 3,
    ),
  ];

  @override
  Future<List<DialContact>> candidates(String query) async => empty ? const [] : people;

  @override
  Future<DialContact?> lastDialled() async => empty ? null : people[1];
}
