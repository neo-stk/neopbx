part of 'desktop_settings.dart';

List<Widget> _searchableTopics(_Menu menu, TextEditingController query, VoidCallback refresh) {
  final text = menu.text;
  final rows = menu.rows;
  String normalize(String text) => text.toLowerCase().replaceAll(RegExp(r'[\s‐‑–-]'), '');
  final terms = query.text.trim().split(RegExp(r'\s+')).map(normalize).where((term) => term.isNotEmpty).toList();
  final searching = query.text.trim().isNotEmpty;
  final matches = <SettingsTopic, String?>{};

  void index(SettingsTopic page, List<String> labels, {Map<String, String> aliases = const {}}) {
    if (!searching) {
      matches[page] = null;
      return;
    }
    final title = page.describe(text).$1;
    bool matchesAll(String words) {
      final normalized = normalize(words);
      return terms.isNotEmpty && terms.every(normalized.contains);
    }

    if (matchesAll(title)) {
      matches[page] = null;
      return;
    }
    for (final label in labels) {
      if (matchesAll('$title $label')) {
        matches[page] = label;
        return;
      }
    }
    for (final entry in aliases.entries) {
      if (matchesAll('$title ${entry.key}')) {
        matches[page] = entry.value;
        return;
      }
    }
  }

  index(
    SettingsTopic.calls,
    [if (rows.hasStatus) text.statusTitle, text.settingsCallWaiting, text.settingsSmartPaste],
    aliases: {
      text.desktopSearchClipboard: text.settingsSmartPaste,
      if (rows.hasStatus) ...{
        text.desktopSearchStatus: text.statusTitle,
        text.settingsForwardingTitle: text.statusTitle,
        text.statusAvailable: text.statusTitle,
        text.statusAway: text.statusTitle,
        text.statusDnd: text.statusTitle,
      },
    },
  );
  final micAction = rows.microphone == PermissionState.granted ? text.settingsTestMic : text.setupMicAllow;
  index(
    SettingsTopic.sound,
    [
      text.settingsRingTone,
      if (rows.ringOutputs.isNotEmpty) text.desktopRingDevice,
      text.settingsNoiseDefault,
      micAction,
      text.setupPlayTestSound,
    ],
    aliases: {
      for (final tone in [
        text.settingsPlayTone,
        text.desktopRingToneSystem,
        text.settingsToneChord,
        text.settingsToneClassic,
        text.settingsToneBright,
        text.settingsToneSoft,
      ])
        tone: text.settingsRingTone,
      for (final device in rows.ringOutputs) device: text.desktopRingDevice,
      text.desktopSearchSound: rows.ringOutputs.isEmpty ? text.settingsRingTone : text.desktopRingDevice,
      text.settingsInputLevel: micAction,
      text.setupAudioTitle: micAction,
      if (rows.microphone == PermissionState.denied) text.desktopOpenSystemSettings: micAction,
    },
  );
  if (searching) {
    if (rows.hasStatus) {
      index(
        SettingsTopic.forwarding,
        [
          text.forwardingRingDevices,
          text.forwardingRingSeconds,
          text.forwardingRingMobile,
          text.forwardingMultipleCalls,
          text.forwardingPush,
          text.forwardingIgnoreRingGroups,
          text.forwardingQueues,
          text.forwardingExceptionsTitle,
          text.forwardingMobileNumber,
          text.forwardingWhenNoAnswer,
          text.forwardingWhenBusy,
          text.forwardingWhenUnregistered,
          text.forwardingMobileConfirm,
          text.forwardingNamesTitle,
          text.forwardingNameCustom1,
          text.forwardingNameCustom2,
        ],
        aliases: {
          text.forwardingCallerPattern: text.forwardingExceptionsTitle,
          text.forwardingDid: text.forwardingExceptionsTitle,
          text.forwardingHoursTitle: text.forwardingExceptionsTitle,
          text.forwardingExceptionAdd: text.forwardingExceptionsTitle,
          text.forwardingQueuesLogIn: text.forwardingQueues,
          text.forwardingQueuesLogOut: text.forwardingQueues,
          text.forwardingQueuesKeep: text.forwardingQueues,
        },
      );
    }
    if (rows.hasSessions) {
      index(
        SettingsTopic.sessions,
        [text.settingsDevicesHeading, text.sessionsSignOutEverywhere, text.sessionsBrowserHeading],
        aliases: {text.desktopSearchLogout: text.sessionsSignOutEverywhere},
      );
    }
    index(
      SettingsTopic.incomingPage,
      [text.desktopCallPageRinging, text.desktopCallPageAnswered],
      aliases: {text.desktopSearchBrowser: text.desktopCallPageTitle},
    );
  }
  index(
    SettingsTopic.notifications,
    [
      text.settingsNotifyMessages,
      text.settingsNotifyHidePreview,
      text.settingsNotifyVoicemail,
      if (rows.faxAlert != null) text.settingsNotifyMeetings,
      text.settingsNotifyMissed,
      for (final row in rows.permission.whereType<LineRow>()) row.label,
    ],
    aliases: {text.desktopSearchChat: text.settingsNotifyHidePreview},
  );
  index(
    SettingsTopic.appearance,
    [text.settingsLanguage, text.desktopSameAsComputer, text.themeLight, text.themeDark],
    aliases: {text.desktopSearchTheme: text.settingsAppearance},
  );
  index(
    SettingsTopic.computer,
    [
      text.desktopStartup,
      if (rows.tray) text.desktopCloseToTray,
      text.desktopPhoneLinks,
      if (rows.docks) text.desktopDockToEdge,
      if (rows.docks && rows.docked) ...[
        text.desktopStripEdgeLeft,
        text.desktopStripEdgeRight,
        text.desktopStripAskBeforeCall,
      ],
    ],
    aliases: {
      text.desktopSearchStartup: text.desktopStartup,
      text.desktopStartAtSignIn: text.desktopStartup,
      if (rows.docks) text.desktopSearchDock: text.desktopDockToEdge,
      if (rows.tray) text.desktopSearchTray: text.desktopCloseToTray,
      text.desktopOpenLinks: text.desktopPhoneLinks,
    },
  );
  if (rows.hasKeyboard) {
    index(
      SettingsTopic.keyboard,
      [text.desktopTrayShow, text.desktopShortcutCallSelection, text.answer, text.callHangUp],
      aliases: {text.desktopSearchShortcut: text.desktopSettingsKeyboard},
    );
  }
  if (rows.faxAlert != null) {
    index(
      SettingsTopic.fax,
      [
        if (rows.hasPrinter) ...[
          text.desktopFaxSettingsTitle,
          text.desktopFaxBackgroundSwitch,
          if (defaultTargetPlatform == TargetPlatform.windows) text.desktopFaxPreviewReadySwitch,
        ],
        text.settingsNotifications,
      ],
      aliases: {
        if (rows.hasPrinter) ...{
          text.desktopSearchPrinter: text.desktopFaxSettingsTitle,
          text.desktopFaxSetup: text.desktopFaxSettingsTitle,
          text.desktopFaxRemove: text.desktopFaxSettingsTitle,
        },
        text.settingsNotifyFax: text.settingsNotifications,
      },
    );
  }
  final security = [
    if (defaultTargetPlatform != TargetPlatform.linux) ...[
      text.settingsAppLock,
      if (rows.hasLockTimeout) text.settingsAppLockAfter,
    ],
    if (rows.signedIn) text.desktopSignOutComputer,
  ];
  index(
    SettingsTopic.systems,
    [
      ...rows.systemNames,
      text.systemsAdd,
      text.settingsPhoneSystemRename,
      if (rows.systemNames.length > 1) ...[text.settingsMoveUp, text.settingsMoveDown],
      if (rows.signedOut) text.settingsSignInAgain,
      if (rows.signedIn) text.desktopSignOutSystem,
      text.desktopRemoveFromComputer,
      if (!rows.hasSessions) ...security,
    ],
    aliases: {
      text.desktopSearchAccount: text.systemsHeading,
      if (rows.signedIn) text.desktopSearchLogout: text.desktopSignOutSystem,
    },
  );
  if (rows.hasSessions) {
    index(SettingsTopic.security, security, aliases: {text.desktopSearchLogout: text.desktopSignOutComputer});
  }
  index(
    SettingsTopic.about,
    [
      text.settingsVersion(appVersion),
      text.settingsLicences,
      text.settingsDiagnostics,
      text.settingsRunSetup,
      if (rows.hasLogs) text.desktopOpenLogFolder,
      if (rows.showGallery) text.settingsGallery,
    ],
    aliases: {text.desktopSearchSupport: text.settingsDiagnostics, 'NeoPBX': 'NeoPBX'},
  );

  return [
    NeoTextField(
      fieldKey: const ValueKey('settings-search'),
      label: text.desktopSettingsSearch,
      // Typing searches at once; Tab goes on to the topics.
      autofocus: true,
      icon: NeoIcons.search,
      controller: query,
      textInputAction: TextInputAction.search,
      onChanged: (_) => refresh(),
      onSubmitted: (_) {
        if (matches.isNotEmpty) menu.open(matches.keys.first, searching ? matches.values.first : null);
      },
    ),
    const SizedBox(height: NeoSpace.s3),
    if (matches.isEmpty) Semantics(liveRegion: true, child: Text(text.desktopSettingsNoMatch, style: NeoText.body)),
    for (final entry in matches.entries) menu.link(entry.key, subtitle: entry.value, searching: searching),
  ];
}
