#ifndef RUNNER_DESKTOP_SHORTCUTS_H_
#define RUNNER_DESKTOP_SHORTCUTS_H_

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

// The channel org.neopbx.app/shortcuts
// (lib/features/desktop/shortcuts/global_shortcuts.dart): on X11 each
// shortcut is a key grab on the root window; Wayland gives apps no keys
// while another program is in front, so "supported" says false there.
// "selection" answers the primary selection, the text selected anywhere.
void desktop_shortcuts_register(FlBinaryMessenger* messenger);

#endif  // RUNNER_DESKTOP_SHORTCUTS_H_
