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
// Prepares the main window's integrated frame (DWM margins, rounded corners,
// and initial WM_NCCALCSIZE recalculation). Must only be called on the main
// FlutterWindow, never on the fax window.
void InitDesktopWindowFrame(HWND window);

// Subclasses the hosted Flutter child window so outer resize border hit tests
// return HTTRANSPARENT and fall through to the top-level window.
void AttachDesktopWindowChild(HWND child);
void DetachDesktopWindowChild();

// Handles WM_NCCALCSIZE, WM_NCHITTEST, and DWM composition updates for the
// integrated frame when not docked and not showing the incoming-call popup.
std::optional<LRESULT> HandleDesktopWindowFrameMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

void RegisterDesktopWindowChannel(flutter::BinaryMessenger* messenger, HWND window);

// The app bar's messages from the shell (another app bar moved, a
// full-screen app came or went); nothing when [message] is none of them.
// A close while the app keeps running in the tray: the app's to decide
// ("onClose"), before Flutter's engine takes it for a request to quit
// (#1978). Anything else: nullopt.
std::optional<LRESULT> HandleDesktopCloseToTray(HWND window, UINT message);

// Whether the app is on its way out ("closing"): it takes no second start any
// more. kForUpdate when an installer starts it again.
enum class DesktopClosing { kNo, kYes, kForUpdate };
DesktopClosing DesktopWindowClosing();

std::optional<LRESULT> HandleDesktopWindowMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

#endif  // RUNNER_DESKTOP_WINDOW_H_
