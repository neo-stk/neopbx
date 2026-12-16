import 'package:flutter/foundation.dart';

/// Where a request from the car came from.
enum CarOrigin { carPlay, androidAuto, siri, googleAssistant }

/// The car platform the phone is connected to.
enum CarPlatform { none, carPlay, androidAuto }

/// The symbol a row, tab or button shows; each platform draws its own.
enum CarIcon {
  none,
  call,
  callMissed,
  callIncoming,
  callOutgoing,
  favourite,
  person,
  team,
  recent,
  voicemail,
  play,
  stop,
  conference,
  meeting,
  status,
  queue,
  phoneSystem,
  more,
  mute,
  unmute,
  hold,
  resume,
  swap,
  transfer,
  addPerson,
  hangUp,
  answer,
  decline,
  delete,
  heard,
  contacts,
  available,
  onCall,
  away,
  doNotDisturb,
  offline,
  selected,
}

/// How a screen is drawn.
enum CarScreenKind {
  /// Rows in sections.
  list,

  /// One sentence and at most two buttons.
  pane,

  /// One sentence and nothing to do.
  message,
}

/// One row of a car list.
@immutable
class CarItem {
  const CarItem({
    required this.id,
    required this.title,
    this.texts = const <String>[],
    this.icon = CarIcon.none,
    this.actionId,
    this.screenId,
    this.selected = false,
    this.picture,
  });

  final String id;
  final String title;

  /// At most two short lines under the title.
  final List<String> texts;
  final CarIcon icon;

  /// A person's picture (PNG or JPEG), shown round in place of [icon].
  final Uint8List? picture;

  /// What a tap does; null when the row only opens [screenId] or is text.
  final String? actionId;

  /// The screen a tap opens.
  final String? screenId;
  final bool selected;

  CarItem copyWith({String? title, List<String>? texts}) => CarItem(
    id: id,
    title: title ?? this.title,
    texts: texts ?? this.texts,
    icon: icon,
    actionId: actionId,
    screenId: screenId,
    selected: selected,
    picture: picture,
  );

  @override
  bool operator ==(Object other) =>
      other is CarItem &&
      identical(other.picture, picture) &&
      other.id == id &&
      other.title == title &&
      listEquals(other.texts, texts) &&
      other.icon == icon &&
      other.actionId == actionId &&
      other.screenId == screenId &&
      other.selected == selected;

  @override
  int get hashCode =>
      Object.hash(id, title, Object.hashAll(texts), icon, actionId, screenId, selected, identityHashCode(picture));

  @override
  String toString() => 'CarItem($id, $title, $texts, action: $actionId, screen: $screenId)';
}

@immutable
class CarSection {
  const CarSection({this.title, required this.items});

  final String? title;
  final List<CarItem> items;

  @override
  bool operator ==(Object other) => other is CarSection && other.title == title && listEquals(other.items, items);

  @override
  int get hashCode => Object.hash(title, Object.hashAll(items));
}

@immutable
class CarButton {
  const CarButton({required this.actionId, required this.title, this.icon = CarIcon.none, this.primary = false});

  final String actionId;
  final String title;
  final CarIcon icon;
  final bool primary;

  @override
  bool operator ==(Object other) =>
      other is CarButton &&
      other.actionId == actionId &&
      other.title == title &&
      other.icon == icon &&
      other.primary == primary;

  @override
  int get hashCode => Object.hash(actionId, title, icon, primary);
}

/// One car screen.
@immutable
class CarScreen {
  const CarScreen({
    required this.id,
    this.kind = CarScreenKind.list,
    required this.title,
    this.sections = const <CarSection>[],
    this.buttons = const <CarButton>[],
    this.message,
    this.emptyText = '',
  });

  final String id;
  final CarScreenKind kind;
  final String title;
  final List<CarSection> sections;
  final List<CarButton> buttons;
  final String? message;

  /// Shown by a list without rows.
  final String emptyText;

  /// Every row of every section.
  Iterable<CarItem> get items => sections.expand((s) => s.items);

  CarItem? item(String id) => items.where((i) => i.id == id).firstOrNull;

  @override
  bool operator ==(Object other) =>
      other is CarScreen &&
      other.id == id &&
      other.kind == kind &&
      other.title == title &&
      listEquals(other.sections, sections) &&
      listEquals(other.buttons, buttons) &&
      other.message == message &&
      other.emptyText == emptyText;

  @override
  int get hashCode =>
      Object.hash(id, kind, title, Object.hashAll(sections), Object.hashAll(buttons), message, emptyText);

  @override
  String toString() => 'CarScreen($id, $kind, $title, ${items.length} rows)';
}

@immutable
class CarTab {
  const CarTab({required this.title, required this.icon, required this.screenId, this.badge = false});

  final String title;
  final CarIcon icon;
  final String screenId;
  final bool badge;

  @override
  bool operator ==(Object other) =>
      other is CarTab &&
      other.title == title &&
      other.icon == icon &&
      other.screenId == screenId &&
      other.badge == badge;

  @override
  int get hashCode => Object.hash(title, icon, screenId, badge);
}

/// Everything the car shows: the tabs, the root and every screen a row can
/// open. Built in Dart, drawn by the platform.
@immutable
class CarModel {
  const CarModel({
    this.tabs = const <CarTab>[],
    required this.rootScreenId,
    required this.screens,
    this.blocked = false,
    this.languageCode = 'en',
  });

  final List<CarTab> tabs;
  final String rootScreenId;
  final List<CarScreen> screens;

  /// Signed out or locked: nothing to call, voice requests are refused.
  final bool blocked;
  final String languageCode;

  CarScreen? screen(String id) => screens.where((s) => s.id == id).firstOrNull;

  CarScreen get root => screen(rootScreenId)!;

  @override
  bool operator ==(Object other) =>
      other is CarModel &&
      listEquals(other.tabs, tabs) &&
      other.rootScreenId == rootScreenId &&
      listEquals(other.screens, screens) &&
      other.blocked == blocked &&
      other.languageCode == languageCode;

  @override
  int get hashCode => Object.hash(Object.hashAll(tabs), rootScreenId, Object.hashAll(screens), blocked, languageCode);
}

/// A person the voice assistant may call.
@immutable
class CarVoiceContact {
  const CarVoiceContact({required this.id, required this.name, required this.number, required this.phoneSystemId});

  final String id;
  final String name;
  final String number;
  final String phoneSystemId;

  @override
  bool operator ==(Object other) =>
      other is CarVoiceContact &&
      other.id == id &&
      other.name == name &&
      other.number == number &&
      other.phoneSystemId == phoneSystemId;

  @override
  int get hashCode => Object.hash(id, name, number, phoneSystemId);
}

/// A call asked for by voice ("Call Lea with NeoPBX").
@immutable
class CarCallRequest {
  const CarCallRequest({
    this.number,
    this.personName,
    this.contactId,
    this.phoneSystemId,
    required this.origin,
    this.trusted = false,
  });

  final String? number;
  final String? personName;
  final String? contactId;
  final String? phoneSystemId;
  final CarOrigin origin;

  /// The platform vouches that the person asked for it (Android Auto, Siri,
  /// the app's own shortcut). Otherwise the app opens on the number and
  /// places nothing.
  final bool trusted;

  bool get hasTarget =>
      (number?.trim().isNotEmpty ?? false) ||
      (contactId?.trim().isNotEmpty ?? false) ||
      (personName?.trim().isNotEmpty ?? false);

  @override
  bool operator ==(Object other) =>
      other is CarCallRequest &&
      other.number == number &&
      other.personName == personName &&
      other.contactId == contactId &&
      other.phoneSystemId == phoneSystemId &&
      other.origin == origin &&
      other.trusted == trusted;

  @override
  int get hashCode => Object.hash(number, personName, contactId, phoneSystemId, origin, trusted);

  @override
  String toString() => 'CarCallRequest($origin, contact: $contactId, name: $personName)';
}

/// A row or button tapped on the car's screen.
@immutable
class CarActionRequest {
  const CarActionRequest({required this.actionId, required this.origin});

  final String actionId;
  final CarOrigin origin;

  @override
  bool operator ==(Object other) => other is CarActionRequest && other.actionId == actionId && other.origin == origin;

  @override
  int get hashCode => Object.hash(actionId, origin);

  @override
  String toString() => 'CarActionRequest($actionId, $origin)';
}

/// Whether a car is connected, the car's list limit and the phone's lock.
@immutable
class CarDrivingState {
  const CarDrivingState({
    required this.connected,
    required this.platform,
    required this.driving,
    required this.phoneLocked,
    required this.maxListItems,
  });

  static const CarDrivingState disconnected = CarDrivingState(
    connected: false,
    platform: CarPlatform.none,
    driving: false,
    phoneLocked: false,
    maxListItems: 12,
  );

  final bool connected;
  final CarPlatform platform;

  /// The car restricts its screen because it moves (CarPlay's limited user
  /// interfaces; Android Auto applies its limits itself and reports false).
  final bool driving;
  final bool phoneLocked;
  final int maxListItems;

  @override
  bool operator ==(Object other) =>
      other is CarDrivingState &&
      other.connected == connected &&
      other.platform == platform &&
      other.driving == driving &&
      other.phoneLocked == phoneLocked &&
      other.maxListItems == maxListItems;

  @override
  int get hashCode => Object.hash(connected, platform, driving, phoneLocked, maxListItems);

  @override
  String toString() =>
      'CarDrivingState(connected: $connected, $platform, driving: $driving, '
      'phoneLocked: $phoneLocked, maxListItems: $maxListItems)';
}

@immutable
class CarCapabilities {
  const CarCapabilities({
    required this.platform,
    required this.carUiEnabled,
    required this.voiceCallingSupported,
    required this.maxListItems,
    required this.maxTabs,
  });

  final CarPlatform platform;

  /// The build has the car screens (always on Android, behind
  /// NEOPBX_ENABLE_CARPLAY on iOS).
  final bool carUiEnabled;
  final bool voiceCallingSupported;
  final int maxListItems;
  final int maxTabs;
}
