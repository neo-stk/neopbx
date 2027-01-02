import 'dart:async';

import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/platform/device_contacts.dart';
import '../../design/widgets/avatar.dart';
import 'dial_contacts.dart';
import 'matching.dart';
import 'number_format.dart';

/// Maps a server [PresenceEntry]'s line (or live `extension.presence` state)
/// and user status to the Quiet design presence mark. Matches
/// `web-ui/src/lib/webcaller/lamp.ts`.
PresenceKind presenceKindFor({required String line, required String status, required bool ringing}) {
  if (ringing ||
      line == 'ringing' ||
      line == 'in_call' ||
      line == 'on_call' ||
      line == 'calling' ||
      line == 'on_hold') {
    return PresenceKind.onCall;
  }
  if (line == 'offline') return PresenceKind.offline;
  if (status == 'dnd') return PresenceKind.doNotDisturb;
  if (status != 'available') return PresenceKind.away;
  return PresenceKind.available;
}

class _MergedEntry {
  _MergedEntry({required this.contact, required this.canonicalKey});

  DialContact contact;
  final String canonicalKey;
}

class _Snapshot {
  const _Snapshot({
    required this.contacts,
    required this.index,
    required this.lastDialled,
    required this.rawLastDialled,
    required this.statusByExtensionId,
    required this.hasDeviceContacts,
  });

  static final empty = _Snapshot(
    contacts: const [],
    index: ContactSearchIndex(const []),
    lastDialled: null,
    rawLastDialled: null,
    statusByExtensionId: const {},
    hasDeviceContacts: false,
  );

  final List<DialContact> contacts;
  final ContactSearchIndex index;
  final DialContact? lastDialled;
  final DialContact? rawLastDialled;
  final Map<String, String> statusByExtensionId;
  final bool hasDeviceContacts;
}

/// Real [DialContactsRepository] merging colleagues, personal and company
/// phonebooks, recent calls and on-device contacts (read with permission and
/// never uploaded).
class RealDialContactsRepository implements DialContactsRepository {
  RealDialContactsRepository({
    required this.connection,
    required this.deviceContacts,
    this.ownExtensionNumber,
    this.country,
    this.pageSize = 200,
    this.maxPerSource = 2000,
  });

  final ServerConnection? connection;
  final DeviceContacts deviceContacts;
  final String? ownExtensionNumber;

  /// The phone system's country, null while it is not known.
  final Future<String?> Function()? country;
  final int pageSize;
  final int maxPerSource;

  _Snapshot? _snapshot;
  Future<_Snapshot>? _loading;
  ContactsPermission? _lastPermission;
  int _generation = 0;

  /// Drops the cached index so the next search or redial lookup reloads.
  void invalidate() {
    _generation++;
    _snapshot = null;
    _loading = null;
  }

  /// Rechecks device contacts permission (for example when returning from OS
  /// settings). Evicts cached on-device contacts immediately if permission was
  /// withdrawn, or invalidates the cache if permission was newly granted.
  Future<bool> refreshOnPermissionChange() async {
    if (connection?.api == null) {
      final had = _snapshot != null;
      invalidate();
      return had;
    }
    ContactsPermission current;
    try {
      current = await deviceContacts.permissionStatus();
    } on Object {
      current = ContactsPermission.denied;
    }
    final previous = _lastPermission;
    _lastPermission = current;
    final snap = _snapshot;
    if (current != ContactsPermission.granted && (snap?.hasDeviceContacts ?? false)) {
      _snapshot = _stripDeviceContacts(snap!);
      return true;
    }
    if (current == ContactsPermission.granted && previous != null && previous != ContactsPermission.granted) {
      invalidate();
      return true;
    }
    return false;
  }

  /// Updates one colleague's live line presence in memory without refetching
  /// phonebooks or device contacts.
  void applyPresenceUpdate({required String extensionId, required String line, required bool ringing, String? status}) {
    final current = _snapshot;
    if (current == null) return;
    final targetId = 'ext:$extensionId';
    final known = current.statusByExtensionId[extensionId];
    final now = status ?? known ?? 'available';
    // Kept also when nothing shows yet: the end of a call shows it
    final statuses = now == known ? current.statusByExtensionId : {...current.statusByExtensionId, extensionId: now};
    DialContact? replacement;
    final updated = [
      for (final c in current.contacts)
        if (c.id == targetId)
          () {
            final next = presenceKindFor(line: line, status: now, ringing: ringing);
            if (next != c.presence || c.doNotDisturb != (now == 'dnd')) {
              final nextContact = DialContact(
                id: c.id,
                name: c.name,
                number: c.number,
                source: c.source,
                extension: c.extension,
                presence: next,
                recentRank: c.recentRank,
                doNotDisturb: now == 'dnd',
              );
              replacement = nextContact;
              return nextContact;
            }
            return c;
          }()
        else
          c,
    ];
    if (replacement == null && now == known) return;
    final redial = current.lastDialled;
    final nextRedial = redial != null && redial.id == targetId ? replacement ?? redial : redial;
    _snapshot = _Snapshot(
      contacts: updated,
      index: replacement == null ? current.index : current.index.replaceContact(targetId, replacement!),
      lastDialled: nextRedial,
      rawLastDialled: current.rawLastDialled,
      statusByExtensionId: statuses,
      hasDeviceContacts: current.hasDeviceContacts,
    );
  }

  @override
  Future<List<DialContact>> candidates(String query) async {
    final snapshot = await _ensureFreshSnapshot();
    if (query.trim().isEmpty) return snapshot.contacts;
    return snapshot.index.search(query, limit: 12);
  }

  @override
  Future<DialContact?> lastDialled() async => (await _ensureFreshSnapshot()).lastDialled;

  Future<_Snapshot> _ensureFreshSnapshot() async {
    final snap = await _ensureLoaded();
    if (!snap.hasDeviceContacts) return snap;
    ContactsPermission perm;
    try {
      perm = await deviceContacts.permissionStatus();
    } on Object {
      perm = ContactsPermission.denied;
    }
    _lastPermission = perm;
    if (perm == ContactsPermission.granted) return snap;
    final stripped = _stripDeviceContacts(snap);
    if (identical(_snapshot, snap)) {
      _snapshot = stripped;
    }
    return stripped;
  }

  static _Snapshot _stripDeviceContacts(_Snapshot snap) {
    final kept = [
      for (final c in snap.contacts)
        if (c.source != DialSource.device) c,
    ];
    final redial = snap.lastDialled?.source == DialSource.device ? snap.rawLastDialled : snap.lastDialled;
    return _Snapshot(
      contacts: kept,
      index: snap.index.withoutDeviceContacts(),
      lastDialled: redial,
      rawLastDialled: snap.rawLastDialled,
      statusByExtensionId: snap.statusByExtensionId,
      hasDeviceContacts: false,
    );
  }

  Future<_Snapshot> _ensureLoaded() {
    final cached = _snapshot;
    if (cached != null) return Future.value(cached);
    final pending = _loading;
    if (pending != null) return pending;
    final gen = _generation;
    final future = _load().then((snap) {
      if (_generation == gen) {
        _snapshot = snap;
        _loading = null;
      }
      return snap;
    });
    _loading = future;
    return future;
  }

  Future<_Snapshot> _load() async {
    final api = connection?.api;
    if (api == null) {
      return _Snapshot.empty;
    }

    // Load every source independently so a 403 or temporary failure on one
    // source never hides the others. Device contacts stay strictly in memory.
    final colleaguesFuture = _loadColleagues(api);
    final personalFuture = _loadPhonebook(api, 'personal');
    final companyFuture = _loadPhonebook(api, 'company');
    final recentFuture = _loadRecent(api);
    final deviceFuture = _loadDeviceContacts();
    final countryFuture = this.country?.call();

    final colleagues = await colleaguesFuture;
    final personal = await personalFuture;
    final company = await companyFuture;
    final recent = await recentFuture;
    final device = await deviceFuture;
    final country = await countryFuture;

    final byKey = <String, _MergedEntry>{};
    final ordered = <_MergedEntry>[];
    final extNumberById = <String, String>{};
    final statusByExtensionId = <String, String>{};
    var hasDeviceContacts = false;

    // An extension is only itself: without a national prefix, as in
    // Luxembourg, +352 2412 would else be the extension 2412.
    final extensions = {for (final p in colleagues) p.number};
    String keyOf(String number) {
      final digits = dialDigits(number);
      return extensions.contains(digits) ? 'extension $digits' : canonicalNumber(number, country: country);
    }

    void addIfAbsent(DialContact contact) {
      final key = keyOf(contact.number);
      if (key.isEmpty || byKey.containsKey(key)) return;
      if (contact.source == DialSource.device) hasDeviceContacts = true;
      final entry = _MergedEntry(contact: contact, canonicalKey: key);
      byKey[key] = entry;
      ordered.add(entry);
    }

    // 1. Colleagues (highest priority: carry extension and live presence).
    for (final p in colleagues) {
      statusByExtensionId[p.extensionId] = p.status;
      if (p.number.isEmpty) continue;
      extNumberById[p.extensionId] = p.number;
      addIfAbsent(
        DialContact(
          id: 'ext:${p.extensionId}',
          name: p.name.isNotEmpty ? p.name : p.number,
          number: p.number,
          extension: p.number,
          source: DialSource.colleague,
          presence: presenceKindFor(line: p.line, status: p.status, ringing: p.ringing),
          doNotDisturb: p.status == 'dnd',
        ),
      );
    }

    // 2. Personal and company phonebooks (excluding fax numbers).
    void addPhonebookEntries(List<PhonebookEntry> entries) {
      for (final entry in entries) {
        final name = _phonebookDisplayName(entry);
        for (var i = 0; i < entry.numbers.length; i++) {
          if (entry.numbers[i].kind == 'fax') continue;
          final raw = entry.numbers[i].number.trim();
          final dialable = normalizePastedNumber(raw);
          if (dialable.isEmpty) continue;
          addIfAbsent(
            DialContact(
              id: 'pb:${entry.id}:$i',
              name: name.isNotEmpty ? name : formatNumber(dialable),
              number: dialable,
              source: DialSource.phonebook,
            ),
          );
        }
      }
    }

    addPhonebookEntries(personal);
    addPhonebookEntries(company);

    // 3. Phone's own contacts (read on device with permission, never uploaded).
    for (final c in device) {
      for (var i = 0; i < c.numbers.length; i++) {
        final dialable = normalizePastedNumber(c.numbers[i].number);
        if (dialable.isEmpty) continue;
        addIfAbsent(
          DialContact(
            id: 'dev:${c.id}:$i',
            name: c.name.isNotEmpty ? c.name : formatNumber(dialable),
            number: dialable,
            source: DialSource.device,
          ),
        );
      }
    }

    // 4. Recent calls: boost existing contacts and add unknown recent numbers.
    DialContact? lastDialled;
    DialContact? rawLastDialled;
    String? lastDialledKey;
    final seenRecentKeys = <String>{};
    var nextRank = 0;

    for (final call in recent.calls) {
      final outgoing = _isOutgoing(call, recent.ownExtId);
      final hidden = call.anonymous && !outgoing;
      if (hidden) continue;
      final rawNumber = outgoing
          ? (call.toNumber.isNotEmpty ? call.toNumber : (extNumberById[call.toExtensionId] ?? ''))
          : (call.fromNumber.isNotEmpty ? call.fromNumber : (extNumberById[call.fromExtensionId] ?? ''));
      final dialable = normalizePastedNumber(rawNumber);
      if (dialable.isEmpty) continue;
      final key = keyOf(dialable);
      if (key.isEmpty) continue;

      final rawName = (outgoing ? call.toName : call.fromName).trim();
      final fallbackName = rawName.isNotEmpty ? rawName : formatNumber(dialable);

      if (outgoing && lastDialled == null) {
        lastDialledKey = key;
        rawLastDialled = DialContact(
          id: 'recent:${call.id}',
          name: fallbackName,
          number: dialable,
          source: DialSource.recent,
          recentRank: 0,
        );
        lastDialled = rawLastDialled;
      }

      if (seenRecentKeys.add(key) && nextRank < 20) {
        final rank = nextRank++;
        final existing = byKey[key];
        if (existing != null) {
          final c = existing.contact;
          existing.contact = DialContact(
            id: c.id,
            name: c.name,
            number: c.number,
            source: c.source,
            extension: c.extension,
            presence: c.presence,
            recentRank: rank,
            doNotDisturb: c.doNotDisturb,
          );
        } else {
          final entry = _MergedEntry(
            canonicalKey: key,
            contact: DialContact(
              id: 'recent:${call.id}',
              name: fallbackName,
              number: dialable,
              source: DialSource.recent,
              recentRank: rank,
            ),
          );
          byKey[key] = entry;
          ordered.add(entry);
        }
      }
    }

    if (lastDialledKey != null && byKey.containsKey(lastDialledKey)) {
      lastDialled = byKey[lastDialledKey]!.contact;
    }

    final contacts = [for (final e in ordered) e.contact];
    return _Snapshot(
      contacts: contacts,
      index: ContactSearchIndex(contacts, country: country),
      lastDialled: lastDialled,
      rawLastDialled: rawLastDialled,
      statusByExtensionId: statusByExtensionId,
      hasDeviceContacts: hasDeviceContacts,
    );
  }

  bool _isOutgoing(Call call, String ownExtId) {
    if (ownExtId.isNotEmpty) return call.fromExtensionId == ownExtId;
    if (ownExtensionNumber != null && ownExtensionNumber!.isNotEmpty && call.fromNumber == ownExtensionNumber) {
      return true;
    }
    return call.direction == 'outbound';
  }

  static String _phonebookDisplayName(PhonebookEntry entry) {
    if (entry.displayName.trim().isNotEmpty) return entry.displayName.trim();
    final full = '${entry.firstName} ${entry.lastName}'.trim();
    if (full.isNotEmpty) return full;
    return entry.company.trim();
  }

  Future<List<PresenceEntry>> _loadColleagues(NeoPbxApi api) async {
    try {
      final out = <PresenceEntry>[];
      var offset = 0;
      while (out.length < maxPerSource) {
        final page = await api.listPresence(limit: pageSize, offset: offset);
        out.addAll(page.items);
        if (page.items.isEmpty || out.length >= page.total) break;
        offset += page.items.length;
      }
      return out;
    } on Object {
      return const [];
    }
  }

  Future<List<PhonebookEntry>> _loadPhonebook(NeoPbxApi api, String scope) async {
    try {
      final out = <PhonebookEntry>[];
      var offset = 0;
      while (out.length < maxPerSource) {
        final page = await api.listPhonebook(scope: scope, limit: pageSize, offset: offset);
        out.addAll(page.items);
        if (page.items.isEmpty || out.length >= page.total) break;
        offset += page.items.length;
      }
      return out;
    } on Object {
      return const [];
    }
  }

  Future<({String ownExtId, List<Call> calls})> _loadRecent(NeoPbxApi api) async {
    String ownExtId;
    try {
      final profile = await api.getWebCallerProfile();
      ownExtId = profile.extension?.id ?? '';
    } on Object {
      return (ownExtId: '', calls: const <Call>[]);
    }
    if (ownExtId.isEmpty) {
      return (ownExtId: '', calls: const <Call>[]);
    }
    try {
      final page = await api.listCalls(extensionId: ownExtId, limit: 100);
      return (ownExtId: ownExtId, calls: page.items);
    } on Object {
      return (ownExtId: ownExtId, calls: const <Call>[]);
    }
  }

  Future<List<DeviceContact>> _loadDeviceContacts() async {
    try {
      final perm = await deviceContacts.permissionStatus();
      _lastPermission = perm;
      if (perm != ContactsPermission.granted) {
        return const [];
      }
      return await deviceContacts.readAll();
    } on Object {
      return const [];
    }
  }
}
