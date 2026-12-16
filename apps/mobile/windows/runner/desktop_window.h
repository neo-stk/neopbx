#ifndef RUNNER_DESKTOP_WINDOW_H_
#define RUNNER_DESKTOP_WINDOW_H_

#include <flutter/binary_messenger.h>
#include <windows.h>

#include <optional>

// The channel org.neopbx.app/desktop_window
// (lib/core/platform/desktop_window.dart): the strip as an app bar. The
// window loses its frame, stays on top, and SHAppBarMessage keeps the
// strip's width of its screen edge free of other windows (maximised windows
// stop at it). The open column is wider than what is kept free, over the
// windows beside it.
void RegisterDesktopWindowChannel(flutter::BinaryMessenger* messenger, HWND window);

// Releases the fax window and its engine; before the main engine goes.
void CloseDesktopFaxWindow();

// The app bar's messages from the shell (another app bar moved, a
// full-screen app came or went); nothing when [message] is none of them.
// A close while the app keeps running in the tray: the app's to decide
// ("onClose"), before Flutter's engine takes it for a request to quit
// (#1978). Anything else: nullopt.
std::optional<LRESULT> HandleDesktopCloseToTray(HWND window, UINT message);

std::optional<LRESULT> HandleDesktopWindowMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

#endif  // RUNNER_DESKTOP_WINDOW_H_
