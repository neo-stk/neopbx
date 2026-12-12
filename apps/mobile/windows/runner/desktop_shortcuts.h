#ifndef RUNNER_DESKTOP_SHORTCUTS_H_
#define RUNNER_DESKTOP_SHORTCUTS_H_

#include <flutter/binary_messenger.h>
#include <windows.h>

#include <optional>

// The channel org.neopbx.app/shortcuts
// (lib/features/desktop/shortcuts/global_shortcuts.dart): shortcuts that
// work while another program is in front, through RegisterHotKey. "register"
// takes the list and answers the ids another program holds; a press sends
// "onPressed" with the id.
void RegisterDesktopShortcutsChannel(flutter::BinaryMessenger* messenger, HWND window);

std::optional<LRESULT> HandleDesktopShortcutsMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

#endif  // RUNNER_DESKTOP_SHORTCUTS_H_
