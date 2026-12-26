#ifndef RUNNER_FAX_WINDOW_H_
#define RUNNER_FAX_WINDOW_H_

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

// The fax window's own process (#1969): the app starts itself with
// `--fax-window <socket>` and talks to it over that socket
// (lib/features/desktop/fax_printer/fax_process.dart). The runner gives the
// window's Dart the channel org.neopbx.app/fax_process: "show" raises the
// window above the others, "hide" hides it, and closing it hides it and
// calls "closed".
void fax_window_register(GtkWindow* window, FlBinaryMessenger* messenger);

// Takes the window's close. Before the Flutter view is made: the view
// connects a handler of its own that takes every close, and ends the process.
void fax_window_prepare(GtkWindow* window);

// Whether the command line starts the fax window's process.
gboolean fax_window_wanted(int argc, char** argv);

#endif  // RUNNER_FAX_WINDOW_H_
