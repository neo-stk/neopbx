#ifndef RUNNER_DESKTOP_HEADSET_H_
#define RUNNER_DESKTOP_HEADSET_H_

#include <flutter/binary_messenger.h>
#include <windows.h>

#include <optional>

// The channel org.neopbx.app/headset
// (lib/features/desktop/headset/headset_buttons.dart): a headset's buttons
// while a call rings or runs. "setActive" takes them (true) or gives them
// back (false); a press sends "onPressed" with "call", "hangUp" or "mute".
// They arrive as WM_APPCOMMAND while the window is in front, and through the
// shell hook (HSHELL_APPCOMMAND) while another program is and leaves them.
void RegisterDesktopHeadsetChannel(flutter::BinaryMessenger* messenger, HWND window);

std::optional<LRESULT> HandleDesktopHeadsetMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

#endif  // RUNNER_DESKTOP_HEADSET_H_
