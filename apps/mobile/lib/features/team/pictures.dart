import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import '../../design/widgets/avatar.dart';

/// Who has a profile picture on the active phone system, from
/// `GET /api/users/avatars`: the people whose name the signed-in person
/// sees. A picture is found by account id or by extension number, so a call
/// screen that knows only a number finds it.
class PictureDirectory {
  const PictureDirectory({required this.systemId, required this.versions, required this.byNumber});

  static const empty = PictureDirectory(systemId: '', versions: {}, byNumber: {});

  final String systemId;

  /// Account id to the picture's version.
  final Map<String, String> versions;

  /// Extension number to account id.
  final Map<String, String> byNumber;

  /// The picture of an account id or an extension number, null when the
  /// list knows none.
  PictureRef? find({String? accountId, String? number}) {
    final id = (accountId != null && accountId.isNotEmpty) ? accountId : (number == null ? null : byNumber[number]);
    final version = id == null ? null : versions[id];
    if (id == null || version == null) return null;
    return PictureRef(systemId: systemId, accountId: id, version: version);
  }
}

/// One picture of one system at one version.
@immutable
class PictureRef {
  const PictureRef({required this.systemId, required this.accountId, required this.version, this.small = true});

  final String systemId;
  final String accountId;
  final String version;

  /// The 96 px copy; else the large one, up to 512 px.
  final bool small;

  PictureRef sized(bool small) => PictureRef(systemId: systemId, accountId: accountId, version: version, small: small);

  @override
  bool operator ==(Object other) =>
      other is PictureRef &&
      other.systemId == systemId &&
      other.accountId == accountId &&
      other.version == version &&
      other.small == small;

  @override
  int get hashCode => Object.hash(systemId, accountId, version, small);
}

/// How often the list is read again when no `pictures.changed` came, so a
/// colleague's new picture shows also without the events socket.
const pictureDirectoryRefresh = Duration(minutes: 1);

/// The list of who has a picture; empty while signed out or offline. It is
/// read again at once when the server says a picture changed (#1102).
final pictureDirectoryProvider = FutureProvider<PictureDirectory>((ref) async {
  final timer = Timer(pictureDirectoryRefresh, ref.invalidateSelf);
  ref.onDispose(timer.cancel);
  ref.listen(liveEventMessagesProvider, (_, next) {
    final type = next.value?.type;
    if (type == 'pictures.changed' || type == LiveMessage.resync) ref.invalidateSelf();
  });
  final system = ref.watch(activeSystemProvider);
  if (system == null || !system.signedIn) return PictureDirectory.empty;
  final conn = await ref.watch(connectionProvider(system.id).future);
  if (conn == null) return PictureDirectory.empty;
  try {
    final page = await conn.api.listAvatars();
    final versions = <String, String>{};
    final byNumber = <String, String>{};
    for (final e in page.items) {
      versions[e.id] = e.avatarVersion;
      for (final n in e.extensionNumbers) {
        byNumber[n] = e.id;
      }
    }
    return PictureDirectory(systemId: system.id, versions: versions, byNumber: byNumber);
  } on Object {
    // A list that cannot be read leaves the initials
    return PictureDirectory.empty;
  }
});

/// How long the bytes of a picture nothing shows any more stay in memory,
/// so a list scrolled back does not load them again at once.
const pictureLinger = Duration(seconds: 30);

/// The bytes of one picture. The address names the version, so the bytes
/// of a version never change. They are kept while anything shows them and
/// [pictureLinger] after, then freed (#1149): no picture stays in memory
/// after sign-out, a switch of phone systems or a colleague that left.
final pictureBytesProvider = FutureProvider.autoDispose.family<Uint8List?, PictureRef>((ref, r) async {
  final link = ref.keepAlive();
  Timer? linger;
  ref
    ..onCancel(() => linger = Timer(pictureLinger, link.close))
    ..onResume(() => linger?.cancel())
    ..onDispose(() => linger?.cancel());
  final conn = await ref.watch(connectionProvider(r.systemId).future);
  if (conn == null) return null;
  try {
    final res = await conn.api.getAvatar(id: r.accountId, v: r.version, size: r.small ? 'small' : 'large');
    return res.ok && res.body.isNotEmpty ? res.body : null;
  } on Object {
    return null;
  }
});

/// The 96 px picture of the colleague behind an extension [number] on the
/// phone system [systemId], for the system's call notification (#1101);
/// null for none, for another system than the active one, or offline.
Future<Uint8List?> callerPicture(Ref ref, String systemId, String number) async {
  final dir = await ref.read(pictureDirectoryProvider.future);
  if (dir.systemId != systemId) return null;
  final found = dir.find(number: number);
  if (found == null) return null;
  final sub = ref.listen(pictureBytesProvider(found.sized(true)).future, (_, _) {});
  try {
    return await sub.read();
  } finally {
    sub.close();
  }
}

/// The picture of a person by account id or extension number, null while
/// it loads or when there is none.
final personPictureProvider = Provider.autoDispose
    .family<Uint8List?, ({String? accountId, String? number, bool small})>((ref, k) {
      final dir = ref.watch(pictureDirectoryProvider).value;
      final found = dir?.find(accountId: k.accountId, number: k.number);
      if (found == null) return null;
      return ref.watch(pictureBytesProvider(found.sized(k.small))).value;
    });

/// An [Avatar] with the person's profile picture over the initials, found
/// by account id or extension number. With [pictureOnly] it draws nothing
/// without a picture: the call screens show the name alone.
class PersonAvatar extends ConsumerWidget {
  const PersonAvatar({
    required this.name,
    super.key,
    this.accountId,
    this.number,
    this.size = AvatarSize.row,
    this.diameter,
    this.ringing = false,
    this.pictureOnly = false,
    this.gapBelow = 0,
  });

  final String name;
  final String? accountId;
  final String? number;
  final AvatarSize size;
  final double? diameter;
  final bool ringing;
  final bool pictureOnly;

  /// Space under the avatar, only when it is drawn.
  final double gapBelow;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final small = size != AvatarSize.call && size != AvatarSize.medium;
    final picture = (accountId == null && number == null)
        ? null
        : ref.watch(personPictureProvider((accountId: accountId, number: number, small: small)));
    if (pictureOnly && picture == null) return const SizedBox.shrink();
    final avatar = Avatar(name: name, size: size, diameter: diameter, ringing: ringing, picture: picture);
    if (gapBelow <= 0) return avatar;
    return Padding(
      padding: EdgeInsets.only(bottom: gapBelow),
      child: avatar,
    );
  }
}
