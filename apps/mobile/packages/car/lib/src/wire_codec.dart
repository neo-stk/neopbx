import 'messages.g.dart';
import 'models.dart';

/// Conversions between the package's models and the Pigeon wire classes.

WireCarModel toWireModel(CarModel model, {required int revision}) => WireCarModel(
  tabs: [
    for (final t in model.tabs) WireCarTab(title: t.title, icon: _icon(t.icon), screenId: t.screenId, badge: t.badge),
  ],
  rootScreenId: model.rootScreenId,
  screens: model.screens.map(_screen).toList(),
  blocked: model.blocked,
  languageCode: model.languageCode,
  revision: revision,
);

WireCarScreen _screen(CarScreen s) => WireCarScreen(
  id: s.id,
  kind: WireCarScreenKind.values.byName(s.kind.name),
  title: s.title,
  sections: [
    for (final section in s.sections)
      WireCarSection(
        title: section.title,
        items: [
          for (final i in section.items)
            WireCarItem(
              id: i.id,
              title: i.title,
              texts: i.texts,
              icon: _icon(i.icon),
              actionId: i.actionId,
              screenId: i.screenId,
              selected: i.selected,
              picture: i.picture,
            ),
        ],
      ),
  ],
  buttons: [
    for (final b in s.buttons)
      WireCarButton(actionId: b.actionId, title: b.title, icon: _icon(b.icon), primary: b.primary),
  ],
  message: s.message,
  emptyText: s.emptyText,
);

WireCarIcon _icon(CarIcon icon) => WireCarIcon.values.byName(icon.name);

WireVoiceContact toWireVoiceContact(CarVoiceContact c) =>
    WireVoiceContact(id: c.id, name: c.name, number: c.number, phoneSystemId: c.phoneSystemId);

CarOrigin fromWireOrigin(WireCarOrigin origin) => CarOrigin.values.byName(origin.name);

CarPlatform fromWirePlatform(WireCarPlatform platform) => CarPlatform.values.byName(platform.name);

CarCallRequest fromWireCallRequest(WireCallRequest r) => CarCallRequest(
  number: r.number,
  personName: r.personName,
  contactId: r.contactId,
  phoneSystemId: r.phoneSystemId,
  origin: fromWireOrigin(r.origin),
  trusted: r.trusted,
);

CarActionRequest fromWireActionRequest(WireCarActionRequest r) =>
    CarActionRequest(actionId: r.actionId, origin: fromWireOrigin(r.origin));

CarDrivingState fromWireDrivingState(WireDrivingState s) => CarDrivingState(
  connected: s.connected,
  platform: fromWirePlatform(s.platform),
  driving: s.driving,
  phoneLocked: s.phoneLocked,
  maxListItems: s.maxListItems,
);

CarCapabilities fromWireCapabilities(WireCarCapabilities c) => CarCapabilities(
  platform: fromWirePlatform(c.platform),
  carUiEnabled: c.carUiEnabled,
  voiceCallingSupported: c.voiceCallingSupported,
  maxListItems: c.maxListItems,
  maxTabs: c.maxTabs,
);
