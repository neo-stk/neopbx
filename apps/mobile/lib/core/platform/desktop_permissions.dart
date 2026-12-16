import 'package:flutter/foundation.dart';

import 'app_permissions.dart';
import 'desktop_platform.dart';
import 'windows_registry.dart';

/// [AppPermissions] on a computer.
///
/// - macOS asks for the microphone itself and keeps the answer: the runner's
///   `org.neopbx.app/permissions` channel (`AppDelegate.swift`) reads and asks
///   for it, as on iOS.
/// - Windows asks no app; the person turns the microphone off for desktop
///   apps in Settings, Privacy, Microphone. The app reads that switch from
///   the registry and opens that page.
/// - Linux has no such permission.
///
/// Notifications and Bluetooth need no permission on Windows and Linux.
class DesktopAppPermissions implements AppPermissions {
  DesktopAppPermissions({
    TargetPlatform? platform,
    AppPermissions? macOS,
    ProgramRunner? run,
    WindowsRegistry? registry,
  }) : _platform = platform ?? defaultTargetPlatform,
       _macOS = macOS ?? const PlatformAppPermissions(),
       _run = run ?? runProgram,
       _registry = registry ?? windowsRegistry;

  final TargetPlatform _platform;
  final AppPermissions _macOS;
  final ProgramRunner _run;
  final WindowsRegistry _registry;

  static const _consentStore =
      r'Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone';

  bool get _isMac => _platform == TargetPlatform.macOS;
  bool get _isWindows => _platform == TargetPlatform.windows;

  /// Whether the switch under [key] says Deny.
  bool _windowsDenied(RegistryHive hive, String key) {
    try {
      return _registry.readString(hive, key, 'Value')?.trim().toLowerCase() == 'deny';
    } on Object {
      return false;
    }
  }

  @override
  Future<PermissionState> microphoneStatus() async {
    if (_isMac) return _macOS.microphoneStatus();
    if (_isWindows) {
      // Off for the computer ("Microphone access" in HKLM, set by an
      // administrator), for this account, or for this account's desktop apps.
      for (final hive in RegistryHive.values) {
        for (final key in [_consentStore, '$_consentStore\\NonPackaged']) {
          if (_windowsDenied(hive, key)) return PermissionState.denied;
        }
      }
    }
    return PermissionState.granted;
  }

  @override
  Future<PermissionState> requestMicrophone() async {
    if (_isMac) return _macOS.requestMicrophone();
    return microphoneStatus();
  }

  @override
  Future<PermissionState> notificationsStatus() async =>
      _isMac ? _macOS.notificationsStatus() : PermissionState.granted;

  @override
  Future<PermissionState> requestNotifications() async =>
      _isMac ? _macOS.requestNotifications() : PermissionState.granted;

  @override
  Future<PermissionState> bluetoothStatus() async => PermissionState.granted;

  @override
  Future<PermissionState> requestBluetooth() async => PermissionState.granted;

  @override
  Future<bool> openAppSettings() async {
    if (_isMac) return _macOS.openAppSettings();
    if (_isWindows) {
      try {
        await _run('explorer.exe', ['ms-settings:privacy-microphone']);
        return true;
      } on Object {
        return false;
      }
    }
    return false;
  }

  @override
  Future<bool> callsHeldByDoNotDisturb() async => false;

  @override
  Future<bool> openDoNotDisturbSettings() async => false;
}
