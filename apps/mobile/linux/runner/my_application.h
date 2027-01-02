#ifndef FLUTTER_MY_APPLICATION_H_
#define FLUTTER_MY_APPLICATION_H_

#include <gtk/gtk.h>

G_DECLARE_FINAL_TYPE(MyApplication,
                     my_application,
                     MY,
                     APPLICATION,
                     GtkApplication)

/**
 * my_application_new:
 *
 * Creates a new Flutter-based application.
 *
 * Returns: a new #MyApplication.
 */
// fax_window: the fax window's own process (fax_window.h), not unique on the
// session bus.
MyApplication* my_application_new(gboolean fax_window);

// Whether this process made a window: its start was not one for the app that runs.
gboolean my_application_opened(MyApplication* self);

#endif  // FLUTTER_MY_APPLICATION_H_
