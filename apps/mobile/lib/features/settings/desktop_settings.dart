import 'package:flutter/foundation.dart' show TargetPlatform, defaultTargetPlatform;
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/http_api_caller.dart' show appVersion;
import '../../core/platform/app_permissions.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/call_page_settings.dart';
import '../desktop/desktop_settings_section.dart';
import '../desktop/fax_printer/printer_settings.dart';
import '../desktop/shortcuts/shortcut_settings.dart';
import '../fax/fax_widgets.dart';
import 'audio_test_panel.dart';
import 'setting_target.dart';

part 'settings_search.dart';

typedef SettingsRows = ({
  List<Widget> Function(SettingTarget) systems,
  List<String> systemNames,
  List<String> ringOutputs,
  bool showGallery,
  bool hasLogs,
  bool tray,
  bool docks,
  bool docked,
  bool hasKeyboard,
  bool hasStatus,
  bool hasSessions,
  PermissionState microphone,
  bool hasLockTimeout,
  bool signedOut,
  bool signedIn,
  void Function(String, String?) openRoute,
  List<Widget> appearance,
  List<Widget> status,
  List<Widget> ringing,
  List<Widget> calls,
  Widget noise,
  List<Widget> echo,
  List<Widget> paste,
  Widget setup,
  List<Widget> notifications,
  List<Widget> permission,
  Widget? faxAlert,
  bool hasPrinter,
  bool printerManaged,
  List<Widget> security,
  Widget signOut,
  List<Widget> about,
});

enum SettingsTopic {
  home,
  sound,
  calls,
  incomingPage,
  forwarding,
  sessions,
  notifications,
  appearance,
  computer,
  keyboard,
  fax,
  systems,
  security,
  about;

  (String, IconData) describe(AppLocalizations text) => switch (this) {
    home => (text.settingsTitle, NeoIcons.settings),
    sound => (text.desktopSettingsSound, NeoIcons.audio),
    calls => (text.settingsCalls, NeoIcons.call),
    incomingPage => (text.desktopCallPageTitle, NeoIcons.openOutside),
    forwarding => (text.settingsForwarding, NeoIcons.transfer),
    sessions => (text.settingsSessionsAndDevices, NeoIcons.move),
    notifications => (text.settingsNotifications, NeoIcons.notifications),
    appearance => (text.settingsAppearance, NeoIcons.appearance),
    computer => (text.desktopSessionsThisComputer, NeoIcons.desktop),
    keyboard => (text.desktopSettingsKeyboard, NeoIcons.keyboard),
    fax => (text.tabsFax, FaxIcons.fax),
    systems => (text.systemsHeading, NeoIcons.system),
    security => (text.settingsSecurity, NeoIcons.lock),
    about => (text.settingsAbout, NeoIcons.about),
  };
}

class DesktopSettingsMenu extends StatefulWidget {
  const DesktopSettingsMenu({required this.rows, required this.onClose, super.key});

  final SettingsRows rows;
  final VoidCallback onClose;

  @override
  State<DesktopSettingsMenu> createState() => _DesktopSettingsMenuState();
}

class _DesktopSettingsMenuState extends State<DesktopSettingsMenu> {
  final _history = <SettingsTopic>[];
  final _query = TextEditingController();
  var _target = SettingTarget(null);

  @override
  void dispose() {
    _query.dispose();
    super.dispose();
  }

  void _back() {
    if (_history.isEmpty && _query.text.isNotEmpty) {
      setState(_query.clear);
    } else if (_history.isEmpty) {
      widget.onClose();
    } else {
      setState(_history.removeLast);
    }
  }

  @override
  void didUpdateWidget(DesktopSettingsMenu oldWidget) {
    super.didUpdateWidget(oldWidget);
    if ((_history.lastOrNull == SettingsTopic.fax && widget.rows.faxAlert == null) ||
        (_history.lastOrNull == SettingsTopic.keyboard && !widget.rows.hasKeyboard) ||
        (_history.lastOrNull == SettingsTopic.security && !widget.rows.hasSessions)) {
      _history.clear();
    }
  }

  @override
  Widget build(BuildContext context) {
    final topic = _history.lastOrNull ?? SettingsTopic.home;
    final text = context.l10n;
    final menu = _Menu(text, widget.rows, _target, (next, label) {
      if (next == SettingsTopic.forwarding || next == SettingsTopic.sessions) {
        widget.rows.openRoute('/settings/${next.name}', label);
      } else {
        _target = SettingTarget(label);
        setState(() => _history.add(next));
      }
    });
    final home = topic == SettingsTopic.home;
    return CallbackShortcuts(
      bindings: {const SingleActivator(LogicalKeyboardKey.escape): _back},
      child: FocusScope(
        autofocus: true,
        child: Scaffold(
          backgroundColor: context.neo.bg,
          body: SafeArea(
            child: Align(
              alignment: Alignment.topCenter,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 640),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s4),
                  child: Column(
                    children: [
                      // A topic has the app's back bar over its title, like
                      // Forwarding and Sessions that open from it.
                      if (home)
                        const SizedBox(height: NeoSpace.s3)
                      else
                        PageBar(key: const ValueKey('topic-back'), backLabel: text.commonBack, onBack: _back),
                      Row(
                        children: [
                          Expanded(child: PageTitle(topic.describe(text).$1)),
                          if (home)
                            NeoIconButton(
                              icon: NeoIcons.close,
                              label: _query.text.isEmpty ? text.settingsClose : text.desktopClearSearch,
                              onPressed: _back,
                            ),
                        ],
                      ),
                      const SizedBox(height: NeoSpace.s3),
                      Expanded(
                        child: SingleChildScrollView(
                          key: PageStorageKey(topic),
                          padding: const EdgeInsets.only(bottom: NeoSpace.s5),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: home
                                ? _searchableTopics(menu, _query, () => setState(() {}))
                                : menu.details(topic).map(_target.mark).toList(),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _Menu {
  const _Menu(this.text, this.rows, this.target, this.open);

  final AppLocalizations text;
  final SettingsRows rows;
  final SettingTarget target;
  final void Function(SettingsTopic, String?) open;

  Widget link(SettingsTopic topic, {String? subtitle, bool searching = false}) {
    final (label, icon) = topic.describe(text);
    return LineRow(
      key: ValueKey('topic-${topic.name}'),
      icon: icon,
      label: label,
      subtitle: subtitle == label ? null : subtitle,
      onPressed: () => open(topic, searching ? subtitle : null),
    );
  }

  List<Widget> details(SettingsTopic topic) => switch (topic) {
    SettingsTopic.sound => [
      ...rows.ringing,
      rows.noise,
      ...rows.echo,
      const SizedBox(height: NeoSpace.s4),
      AudioTestPanel(target: target),
    ],
    SettingsTopic.calls => [...rows.status, ...rows.calls, ...rows.paste, link(SettingsTopic.incomingPage)],
    SettingsTopic.incomingPage => [CallPageSettingsView(target: target)],
    SettingsTopic.notifications => rows.notifications,
    SettingsTopic.appearance => rows.appearance,
    SettingsTopic.computer => [DesktopSettingsSection(target: target)],
    SettingsTopic.keyboard => [ShortcutSettings(target: target)],
    SettingsTopic.fax => [
      if (rows.faxAlert case final alert?) ...[
        if (rows.hasPrinter) const PrinterSettings(),
        // Under the printer's words: a row's edge, its icon and the gap.
        if (rows.printerManaged)
          Builder(
            builder: (context) => Padding(
              key: const ValueKey('desktop-fax-printer-managed'),
              padding: const EdgeInsetsDirectional.fromSTEB(
                NeoSpace.s1 + 24 + NeoSpace.s3,
                NeoSpace.s2,
                0,
                NeoSpace.s2,
              ),
              child: Text(text.desktopPolicySet, style: NeoText.caption.copyWith(color: context.neo.ink2)),
            ),
          ),
        ...rows.permission,
        alert,
      ],
    ],
    SettingsTopic.systems => [
      ...rows.systems(target),
      if (!rows.hasSessions) ...[...rows.security, if (rows.signedIn) rows.signOut],
    ],
    SettingsTopic.security => [...rows.security, rows.signOut],
    SettingsTopic.about => [...rows.about, rows.setup],
    _ => throw StateError('Missing page: $topic'),
  };
}
