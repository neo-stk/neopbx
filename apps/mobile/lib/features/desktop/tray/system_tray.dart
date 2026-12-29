import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter/services.dart';

import 'tray_icon.dart';
import 'tray_model.dart';

/// The icon in the system's tray (Windows' notification area, macOS's menu
/// bar, a StatusNotifierItem on Linux) with its menu.
abstract interface class SystemTray {
  /// Puts the icon up or changes it. False where the system has no tray (a
  /// Linux desktop without a StatusNotifier host, such as GNOME without the
  /// AppIndicator extension): then closing the window must not hide it.
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu});

  Future<void> remove();

  /// A menu row's id, or [activate] for a click on the icon itself.
  Stream<String> get clicks;

  static const activate = 'activate';
}

/// No tray: phones and tests.
class NoSystemTray implements SystemTray {
  const NoSystemTray();

  @override
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu}) async => false;

  @override
  Future<void> remove() async {}

  @override
  Stream<String> get clicks => const Stream.empty();
}

/// Windows and macOS: `org.neopbx.app/tray` in the runners
/// (`windows/runner/desktop_tray.cpp`, `TrayPlugin` in
/// `macos/Runner/AppDelegate.swift`).
class PlatformSystemTray implements SystemTray {
  PlatformSystemTray({MethodChannel? channel, this.template = false}) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      switch (call.method) {
        case 'onActivate':
          _clicks.add(SystemTray.activate);
        case 'onMenu':
          if (call.arguments is String) _clicks.add(call.arguments as String);
      }
    });
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/tray');
  final MethodChannel _channel;

  /// macOS draws the icon in the menu bar's colour from its shape.
  final bool template;
  final _clicks = StreamController<String>.broadcast();

  @override
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu}) async {
    try {
      return await _channel.invokeMethod<bool>('set', {
            'png': icon.png,
            'size': icon.size,
            'template': template,
            'tooltip': tooltip,
            'menu': [for (final i in menu) i.toMap()],
          }) ??
          false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<void> remove() async {
    try {
      await _channel.invokeMethod<void>('remove');
    } on MissingPluginException {
      // No runner.
    }
  }

  @override
  Stream<String> get clicks => _clicks.stream;
}

const _itemInterface = 'org.kde.StatusNotifierItem';
const _menuInterface = 'com.canonical.dbusmenu';
const _watcherName = 'org.kde.StatusNotifierWatcher';

/// Linux: a StatusNotifierItem with a com.canonical.dbusmenu menu on the
/// session bus, as KDE Plasma, GNOME's AppIndicator extension (Ubuntu has it
/// on), Xfce, Cinnamon, MATE, LXQt and the wlroots bars show them. Nothing
/// to link: the dbus package speaks the protocol.
class LinuxSystemTray implements SystemTray {
  LinuxSystemTray({DBusClient Function()? client, int? pid})
    : _newClient = client ?? DBusClient.session,
      _busName = 'org.kde.StatusNotifierItem-${pid ?? _pid()}-1';

  static int _pid() => pid;

  final DBusClient Function() _newClient;
  final String _busName;
  DBusClient? _client;
  _Item? _item;
  _Menu? _menu;
  StreamSubscription<DBusNameOwnerChangedEvent>? _watcherGone;
  final _clicks = StreamController<String>.broadcast();

  @override
  Stream<String> get clicks => _clicks.stream;

  Future<bool> _hostThere(DBusClient client) async {
    try {
      final v = await DBusRemoteObject(
        client,
        name: _watcherName,
        path: DBusObjectPath('/StatusNotifierWatcher'),
      ).getProperty(_watcherName, 'IsStatusNotifierHostRegistered', signature: DBusSignature('b'));
      return v.asBoolean();
    } on Object {
      return false;
    }
  }

  Future<void> _register(DBusClient client) => DBusRemoteObject(
    client,
    name: _watcherName,
    path: DBusObjectPath('/StatusNotifierWatcher'),
  ).callMethod(_watcherName, 'RegisterStatusNotifierItem', [DBusString(_busName)], replySignature: DBusSignature(''));

  @override
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu}) async {
    try {
      final item = _item;
      if (item != null) {
        await item.update(icon, tooltip);
        await _menu!.update(menu);
        return true;
      }
      final client = _client ??= _newClient();
      if (!await _hostThere(client)) return false;
      final m = _menu = _Menu(menu, _clicks.add);
      final i = _item = _Item(icon, tooltip, () => _clicks.add(SystemTray.activate));
      await client.registerObject(m);
      await client.registerObject(i);
      await client.requestName(_busName, flags: {DBusRequestNameFlag.doNotQueue});
      await _register(client);
      // The panel restarted: tell its new watcher again.
      _watcherGone = client.nameOwnerChanged
          .where((e) => e.name == _watcherName && (e.newOwner ?? '').isNotEmpty)
          .listen((_) => unawaited(_register(client).catchError((Object _) {})));
      return true;
    } on Object {
      // Not at the panel yet: the next set() registers again
      if (_watcherGone == null) {
        try {
          await remove();
        } on Object {
          // The bus is gone.
        }
      }
      return false;
    }
  }

  @override
  Future<void> remove() async {
    await _watcherGone?.cancel();
    _watcherGone = null;
    final client = _client;
    _client = null;
    _item = null;
    _menu = null;
    await client?.close();
  }
}

DBusValue _pixmaps(TrayIconImage icon) => DBusArray(DBusSignature('(iiay)'), [
  DBusStruct([DBusInt32(icon.size), DBusInt32(icon.size), DBusArray.byte(rgbaToArgb(icon.rgba))]),
]);

class _Item extends DBusObject {
  _Item(this._icon, this._tooltip, this._onActivate) : super(DBusObjectPath('/StatusNotifierItem'));

  TrayIconImage _icon;
  String _tooltip;
  final void Function() _onActivate;

  Future<void> update(TrayIconImage icon, String tooltip) async {
    if (!identical(icon, _icon)) {
      _icon = icon;
      await emitSignal(_itemInterface, 'NewIcon');
    }
    if (tooltip != _tooltip) {
      _tooltip = tooltip;
      await emitSignal(_itemInterface, 'NewToolTip');
      await emitSignal(_itemInterface, 'NewTitle');
    }
  }

  Map<String, DBusValue> get _properties => {
    'Category': const DBusString('Communications'),
    'Id': const DBusString('org.neopbx.app'),
    'Title': DBusString(_tooltip),
    'Status': const DBusString('Active'),
    'WindowId': const DBusInt32(0),
    'IconName': const DBusString(''),
    'IconPixmap': _pixmaps(_icon),
    'OverlayIconName': const DBusString(''),
    'OverlayIconPixmap': DBusArray(DBusSignature('(iiay)')),
    'AttentionIconName': const DBusString(''),
    'AttentionIconPixmap': DBusArray(DBusSignature('(iiay)')),
    'AttentionMovieName': const DBusString(''),
    'ToolTip': DBusStruct([
      const DBusString(''),
      DBusArray(DBusSignature('(iiay)')),
      const DBusString('NeoPBX'),
      DBusString(_tooltip),
    ]),
    'ItemIsMenu': const DBusBoolean(false),
    'Menu': DBusObjectPath('/MenuBar'),
  };

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async {
    final v = interface == _itemInterface ? _properties[name] : null;
    return v == null ? DBusMethodErrorResponse.unknownProperty() : DBusGetPropertyResponse(v);
  }

  @override
  Future<DBusMethodResponse> getAllProperties(String interface) async =>
      DBusGetAllPropertiesResponse(interface == _itemInterface ? _properties : const {});

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.interface != _itemInterface) return DBusMethodErrorResponse.unknownInterface();
    switch (call.name) {
      case 'Activate':
      case 'SecondaryActivate':
        _onActivate();
        return DBusMethodSuccessResponse();
      case 'ContextMenu':
      case 'Scroll':
        // The host shows the menu from Menu; scrolling does nothing.
        return DBusMethodSuccessResponse();
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

/// The menu as com.canonical.dbusmenu: one level, row ids from 1. A row
/// keeps its id when the menu changes, and no other row gets it: the panel
/// keeps what it knows of an id, so another row would show its shortcut or
/// its checkbox.
class _Menu extends DBusObject {
  _Menu(this._items, this._onClick) : super(DBusObjectPath('/MenuBar')) {
    _number();
  }

  List<TrayItem> _items;
  final void Function(String id) _onClick;
  int _revision = 1;
  final _ids = <String, int>{};

  /// The ids of [_items], in their order.
  List<int> _rows = const [];

  void _number() {
    final seen = <String, int>{};
    _rows = [
      for (final item in _items)
        () {
          final row = '${item.id} ${item.keys}';
          final nth = seen[row] = (seen[row] ?? 0) + 1;
          return _ids.putIfAbsent('$row $nth', () => _ids.length + 1);
        }(),
    ];
  }

  Future<void> update(List<TrayItem> items) async {
    if (_sameRows(items, _items)) return;
    _items = items;
    _number();
    _revision++;
    await emitSignal(_menuInterface, 'LayoutUpdated', [DBusUint32(_revision), const DBusInt32(0)]);
  }

  static bool _sameRows(List<TrayItem> a, List<TrayItem> b) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (a[i] != b[i]) return false;
    }
    return true;
  }

  Map<String, DBusValue> _props(int id) {
    if (id == 0) return {'children-display': const DBusString('submenu')};
    final item = _items[_rows.indexOf(id)];
    if (item.separator) return {'type': const DBusString('separator')};
    return {
      // An underscore marks the access key in dbusmenu; a name's own is doubled.
      'label': DBusString(item.label.replaceAll('_', '__')),
      'enabled': DBusBoolean(item.enabled),
      if (item.id == TrayAction.dock) ...{
        'toggle-type': const DBusString('checkmark'),
        'toggle-state': DBusInt32(item.checked ? 1 : 0),
      } else if (item.checked || _inGroup(item)) ...{
        'toggle-type': const DBusString('radio'),
        'toggle-state': DBusInt32(item.checked ? 1 : 0),
      },
      if (item.keys.isNotEmpty) 'shortcut': dbusMenuShortcut(item.keys),
    };
  }

  /// Rows of a choice ("Call from", the statuses) show which one is on.
  static bool _inGroup(TrayItem item) =>
      item.id.startsWith(TrayAction.systemPrefix) || item.id.startsWith(TrayAction.statusPrefix);

  DBusStruct _layout(int id, {required bool children}) => DBusStruct([
    DBusInt32(id),
    DBusDict.stringVariant(_props(id)),
    DBusArray.variant([
      if (children && id == 0)
        for (final row in _rows) _layout(row, children: false),
    ]),
  ]);

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async {
    if (interface != _menuInterface) return DBusMethodErrorResponse.unknownProperty();
    return switch (name) {
      'Version' => DBusGetPropertyResponse(const DBusUint32(3)),
      'TextDirection' => DBusGetPropertyResponse(const DBusString('ltr')),
      'Status' => DBusGetPropertyResponse(const DBusString('normal')),
      'IconThemePath' => DBusGetPropertyResponse(DBusArray.string(const [])),
      _ => DBusMethodErrorResponse.unknownProperty(),
    };
  }

  @override
  Future<DBusMethodResponse> getAllProperties(String interface) async => DBusGetAllPropertiesResponse(
    interface == _menuInterface
        ? {
            'Version': const DBusUint32(3),
            'TextDirection': const DBusString('ltr'),
            'Status': const DBusString('normal'),
            'IconThemePath': DBusArray.string(const []),
          }
        : const {},
  );

  bool _known(int id) => id == 0 || _rows.contains(id);

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.interface != _menuInterface) return DBusMethodErrorResponse.unknownInterface();
    switch (call.name) {
      case 'GetLayout':
        final parent = call.values[0].asInt32();
        if (!_known(parent)) return DBusMethodErrorResponse.invalidArgs('No such row');
        return DBusMethodSuccessResponse([DBusUint32(_revision), _layout(parent, children: true)]);
      case 'GetGroupProperties':
        final ids = call.values[0].asInt32Array().toList();
        return DBusMethodSuccessResponse([
          DBusArray(DBusSignature('(ia{sv})'), [
            for (final id in ids.isEmpty ? [0, ..._rows] : ids)
              if (_known(id)) DBusStruct([DBusInt32(id), DBusDict.stringVariant(_props(id))]),
          ]),
        ]);
      case 'GetProperty':
        final id = call.values[0].asInt32();
        final value = _known(id) ? _props(id)[call.values[1].asString()] : null;
        if (value == null) return DBusMethodErrorResponse.invalidArgs('No such property');
        return DBusMethodSuccessResponse([DBusVariant(value)]);
      case 'Event':
        _event(call.values[0].asInt32(), call.values[1].asString());
        return DBusMethodSuccessResponse();
      case 'EventGroup':
        final errors = <DBusValue>[];
        for (final e in call.values[0].asArray()) {
          final parts = e.asStruct();
          final id = parts[0].asInt32();
          if (!_known(id)) errors.add(DBusInt32(id));
          _event(id, parts[1].asString());
        }
        return DBusMethodSuccessResponse([DBusArray(DBusSignature('i'), errors)]);
      case 'AboutToShow':
        return DBusMethodSuccessResponse([const DBusBoolean(false)]);
      case 'AboutToShowGroup':
        return DBusMethodSuccessResponse([DBusArray.int32(const []), DBusArray.int32(const [])]);
    }
    return DBusMethodErrorResponse.unknownMethod();
  }

  void _event(int id, String event) {
    if (event != 'clicked' || !_rows.contains(id)) return;
    final item = _items[_rows.indexOf(id)];
    if (!item.separator && item.enabled) _onClick(item.id);
  }
}

/// A shortcut as dbusmenu shows it beside a row: "Ctrl+Shift+Space" is
/// [["Control", "Shift", "space"]] (modifier names, then the key's X name).
DBusArray dbusMenuShortcut(String keys) {
  final parts = keys.split('+');
  String name(String p) => switch (p) {
    'Ctrl' => 'Control',
    'Super' || 'Cmd' => 'Super',
    'Option' => 'Alt',
    'Space' => 'space',
    _ when p.length == 1 => p.toLowerCase(),
    _ => p,
  };
  return DBusArray(DBusSignature('as'), [
    DBusArray.string([for (final p in parts) name(p)]),
  ]);
}
