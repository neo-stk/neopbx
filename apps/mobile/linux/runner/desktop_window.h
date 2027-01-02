#ifndef RUNNER_DESKTOP_WINDOW_H_
#define RUNNER_DESKTOP_WINDOW_H_

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

// The channel org.neopbx.app/desktop_window
// (lib/core/platform/desktop_window.dart): the strip at a screen edge.
//
// - X11: a dock window with _NET_WM_STRUT_PARTIAL, which keeps the edge free
//   of other windows; while the column is open it is a normal window, which
//   every window manager gives the keyboard.
// - Wayland with layer-shell (KDE Plasma, wlroots compositors): a layer
//   surface anchored to the edge with an exclusive zone. libgtk-layer-shell
//   is loaded when it is there; nothing needs it at build time.
// - Wayland without layer-shell (GNOME), or NEOPBX_DOCK=off: a normal window.

// Before the window is realized: a layer surface can only be made then.
void desktop_window_prepare(GtkWindow* window);

void desktop_window_register(GtkWindow* window, FlBinaryMessenger* messenger);

// The app is on its way out ("closing"): it takes no second start any more.
bool desktop_window_closing();

#endif  // RUNNER_DESKTOP_WINDOW_H_
