import 'package:flutter/foundation.dart';

import '../../../core/phone_systems/phone_system.dart';
import '../../../l10n/gen/app_localizations.dart';
import '../../calls/call_state.dart';
import '../../dialpad/number_format.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_progress.dart';
import '../../recent/recent_models.dart';
import '../../status/status_repository.dart';
import '../../status/status_view.dart';

/// What the tray icon shows.
enum TrayLook { ready, inCall, ringing }

/// One row of the tray menu. An empty [id] is a line between groups.
@immutable
class TrayItem {
  const TrayItem(this.id, this.label, {this.checked = false, this.enabled = true, this.keys = ''});

  const TrayItem.separator() : id = '', label = '', checked = false, enabled = false, keys = '';

  final String id;
  final String label;
  final bool checked;
  final bool enabled;

  /// The shortcut shown at the row's end (Windows and Linux menus).
  final String keys;

  bool get separator => id.isEmpty;

  Map<String, Object> toMap() => {
    'id': id,
    'label': label,
    'checked': checked,
    'enabled': enabled,
    'keys': keys,
    'separator': separator,
  };

  @override
  bool operator ==(Object other) =>
      other is TrayItem &&
      other.id == id &&
      other.label == label &&
      other.checked == checked &&
      other.enabled == enabled &&
      other.keys == keys;

  @override
  int get hashCode => Object.hash(id, label, checked, enabled, keys);

  @override
  String toString() => separator ? '---' : '$id "$label"${checked ? ' (checked)' : ''}${enabled ? '' : ' (off)'}';
}

/// The tray's icon, tooltip and menu.
@immutable
class TrayView {
  const TrayView({required this.look, required this.count, required this.tooltip, required this.menu});

  final TrayLook look;

  /// Missed calls, unheard voicemail and unread chat messages.
  final int count;
  final String tooltip;
  final List<TrayItem> menu;

  @override
  bool operator ==(Object other) =>
      other is TrayView &&
      other.look == look &&
      other.count == count &&
      other.tooltip == tooltip &&
      listEquals(other.menu, menu);

  @override
  int get hashCode => Object.hash(look, count, tooltip, Object.hashAll(menu));
}

/// Menu ids: what a click on a row does.
abstract final class TrayAction {
  static const show = 'show';
  static const dock = 'dock';
  static const settings = 'settings';
  static const quit = 'quit';
  static const systemPrefix = 'system:';
  static const statusPrefix = 'status:';
  static const callPrefix = 'call:';
  static const faxPrefix = 'fax:';
}

/// The statuses the tray offers, as concept C has them.
const trayStatuses = ['available', 'away', 'dnd'];

/// The tray as concept C draws it: the state, "Call from" per phone system,
/// the person's status, the last three people to call back, Show NeoPBX
/// with its shortcut, Settings and Quit. [docked] is null where the system
/// cannot dock; otherwise "Dock to the screen edge" is there, checked while
/// docked (P87).
TrayView trayView({
  required AppLocalizations l10n,
  required CallViewState? call,
  required PhoneSystems systems,
  required MyStatusSnapshot? status,
  required List<RecentCallItem> recent,
  required int count,
  int printouts = 0,
  FaxItem? sending,
  String showKeys = '',
  bool? docked,
}) {
  final look = call == null
      ? TrayLook.ready
      : call.phase == CallPhase.incoming
      ? TrayLook.ringing
      : TrayLook.inCall;
  final state = switch (look) {
    TrayLook.ready => l10n.desktopTrayReady,
    TrayLook.inCall => l10n.desktopTrayInCall,
    TrayLook.ringing => l10n.desktopTrayRinging,
  };
  final people = <String>{};
  final callBack = [
    for (final r in recent)
      if (!r.anonymous && r.callbackNumber.isNotEmpty && people.add(r.callbackNumber)) r,
  ].take(3).toList();
  final active = systems.active?.id;

  return TrayView(
    look: look,
    count: count,
    tooltip: count > 0 ? 'NeoPBX: $state ($count)' : 'NeoPBX: $state',
    menu: [
      TrayItem('state', state, enabled: false),
      if (printouts > 0)
        TrayItem(
          'printouts',
          printouts == 1 ? l10n.desktopFaxPrintoutsWaitingOne : l10n.desktopFaxPrintoutsWaitingOther('$printouts'),
          enabled: false,
        ),
      // A fax on its way: who and which page; a click opens it
      if (sending != null)
        TrayItem(
          '${TrayAction.faxPrefix}${sending.id}',
          '${l10n.tabsFax}: ${faxPartyName(l10n, sending)}, ${faxPageText(l10n, sending)}',
        ),
      if (systems.systems.isNotEmpty) ...[
        const TrayItem.separator(),
        for (final s in systems.systems)
          TrayItem('${TrayAction.systemPrefix}${s.id}', l10n.desktopTrayCallFrom(s.name), checked: s.id == active),
      ],
      if (status != null && status.hasExtension) ...[
        const TrayItem.separator(),
        for (final id in trayStatuses)
          TrayItem(
            '${TrayAction.statusPrefix}$id',
            statusLabel(l10n, id, names: status.names),
            checked: status.status == id,
          ),
      ],
      if (callBack.isNotEmpty) ...[
        const TrayItem.separator(),
        for (final r in callBack)
          TrayItem(
            '${TrayAction.callPrefix}${r.callbackNumber}',
            l10n.desktopTrayCall(r.name.isNotEmpty ? r.name : formatNumber(r.callbackNumber)),
          ),
      ],
      const TrayItem.separator(),
      TrayItem(TrayAction.show, l10n.desktopTrayShow, keys: showKeys),
      if (docked != null) TrayItem(TrayAction.dock, l10n.desktopDockToEdge, checked: docked),
      TrayItem(TrayAction.settings, l10n.desktopTraySettings),
      TrayItem(TrayAction.quit, l10n.desktopTrayQuit),
    ],
  );
}
