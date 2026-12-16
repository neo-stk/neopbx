import 'package:pigeon/pigeon.dart';

// Pigeon schema for the NeoPBX car plugin.
// Regenerate after edits with:
//   dart run pigeon --input pigeon/messages.dart
//
// Dart builds every car screen as a plain model (WireCarModel): screens with
// sections of rows, a few buttons or a one-sentence message. Android Auto and
// CarPlay only draw that model with their own templates and send the action
// id of a row or button back. No text is made on the native side.

@ConfigurePigeon(
  PigeonOptions(
    dartPackageName: 'neopbx_car',
    dartOut: 'lib/src/messages.g.dart',
    kotlinOut: 'android/src/main/kotlin/org/neopbx/neopbx_car/Messages.g.kt',
    kotlinOptions: KotlinOptions(package: 'org.neopbx.neopbx_car'),
    swiftOut: 'ios/neopbx_car/Sources/neopbx_car/Messages.g.swift',
  ),
)
enum WireCarOrigin {
  carPlay,
  androidAuto,
  siri,
  googleAssistant,
}

enum WireCarPlatform {
  none,
  carPlay,
  androidAuto,
}

/// The platform icon a row, tab or button shows. Each platform maps it to its
/// own symbol (a vector drawable on Android, an SF Symbol on iOS).
enum WireCarIcon {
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

enum WireCarScreenKind {
  /// Rows in sections (ListTemplate, CPListTemplate).
  list,

  /// One sentence and at most two buttons (PaneTemplate or MessageTemplate,
  /// CPListTemplate with button rows).
  pane,

  /// One sentence and nothing to do (MessageTemplate, an empty
  /// CPListTemplate).
  message,
}

class WireCarItem {
  WireCarItem({
    required this.id,
    required this.title,
    required this.texts,
    required this.icon,
    this.actionId,
    this.screenId,
    required this.selected,
    this.picture,
  });

  String id;
  String title;

  /// At most two short lines under the title.
  List<String> texts;
  WireCarIcon icon;

  /// Sent back to Dart when the row is tapped.
  String? actionId;

  /// The screen the row opens instead of an action.
  String? screenId;

  /// Shown as chosen (the current status, the phone system in use).
  bool selected;

  /// A person's picture (PNG or JPEG, 96 px), drawn round in place of the
  /// icon; null for none.
  Uint8List? picture;
}

class WireCarSection {
  WireCarSection({this.title, required this.items});

  String? title;
  List<WireCarItem> items;
}

class WireCarButton {
  WireCarButton({
    required this.actionId,
    required this.title,
    required this.icon,
    required this.primary,
  });

  String actionId;
  String title;
  WireCarIcon icon;
  bool primary;
}

class WireCarScreen {
  WireCarScreen({
    required this.id,
    required this.kind,
    required this.title,
    required this.sections,
    required this.buttons,
    this.message,
    required this.emptyText,
  });

  String id;
  WireCarScreenKind kind;
  String title;
  List<WireCarSection> sections;
  List<WireCarButton> buttons;
  String? message;
  String emptyText;
}

class WireCarTab {
  WireCarTab({
    required this.title,
    required this.icon,
    required this.screenId,
    required this.badge,
  });

  String title;
  WireCarIcon icon;
  String screenId;

  /// Something new waits on this tab (missed calls, new voicemail).
  bool badge;
}

class WireCarModel {
  WireCarModel({
    required this.tabs,
    required this.rootScreenId,
    required this.screens,
    required this.blocked,
    required this.languageCode,
    required this.revision,
  });

  /// Two to four tabs, or none when the root is one screen (a notice).
  List<WireCarTab> tabs;
  String rootScreenId;
  List<WireCarScreen> screens;

  /// Signed out or locked: voice requests are refused natively too.
  bool blocked;
  String languageCode;
  int revision;
}

/// A person the platform's voice assistant may call ("Call Hannah Becker with
/// NeoPBX"): donated to Siri and as Android shortcuts.
class WireVoiceContact {
  WireVoiceContact({
    required this.id,
    required this.name,
    required this.number,
    required this.phoneSystemId,
  });

  String id;
  String name;
  String number;
  String phoneSystemId;
}

class WireCallRequest {
  WireCallRequest({
    this.number,
    this.personName,
    this.contactId,
    this.phoneSystemId,
    required this.origin,
    required this.trusted,
  });

  String? number;
  String? personName;
  String? contactId;
  String? phoneSystemId;
  WireCarOrigin origin;

  /// The platform vouches that the person asked for this call: Android Auto
  /// (an allowed host), Siri, or one of the app's own shortcuts. Anything else
  /// opens the app on the number and places nothing.
  bool trusted;
}

class WireCarActionRequest {
  WireCarActionRequest({required this.actionId, required this.origin});

  String actionId;
  WireCarOrigin origin;
}

class WireDrivingState {
  WireDrivingState({
    required this.connected,
    required this.platform,
    required this.driving,
    required this.phoneLocked,
    required this.maxListItems,
  });

  bool connected;
  WireCarPlatform platform;
  bool driving;
  bool phoneLocked;
  int maxListItems;
}

class WireCarCapabilities {
  WireCarCapabilities({
    required this.platform,
    required this.carUiEnabled,
    required this.voiceCallingSupported,
    required this.maxListItems,
    required this.maxTabs,
  });

  WireCarPlatform platform;
  bool carUiEnabled;
  bool voiceCallingSupported;
  int maxListItems;
  int maxTabs;
}

@HostApi()
abstract class CarHostApi {
  void updateModel(WireCarModel model);
  void donateContacts(List<WireVoiceContact> contacts);
  WireCarCapabilities getCapabilities();
  WireDrivingState getDrivingState();
  List<WireCallRequest> takePendingCallRequests();
  List<WireCarActionRequest> takePendingActions();
}

@FlutterApi()
abstract class CarFlutterApi {
  void onCallRequested(WireCallRequest request);
  void onAction(WireCarActionRequest request);
  void onDrivingStateChanged(WireDrivingState state);
}
