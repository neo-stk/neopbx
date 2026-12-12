#ifndef RUNNER_DESKTOP_TRAY_H_
#define RUNNER_DESKTOP_TRAY_H_

#include <flutter/binary_messenger.h>
#include <windows.h>

#include <optional>

// The channel org.neopbx.app/tray (lib/features/desktop/tray/system_tray.dart):
// the icon in the notification area with its menu. "set" puts it up or
// changes it, "remove" takes it down; a left click sends "onActivate", a
// menu row "onMenu" with the row's id.
void RegisterDesktopTrayChannel(flutter::BinaryMessenger* messenger, HWND window);

// The tray's messages to the window; nullopt for every other message.
std::optional<LRESULT> HandleDesktopTrayMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

#endif  // RUNNER_DESKTOP_TRAY_H_
