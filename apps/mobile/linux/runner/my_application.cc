#include "my_application.h"

#include <flutter_linux/flutter_linux.h>
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif

#include <sysexits.h>

#include <cstring>

#include "desktop_shortcuts.h"
#include "desktop_window.h"
#include "fax_window.h"
#include "flutter/generated_plugin_registrant.h"

// One NeoPBX per session: GApplication registers APPLICATION_ID on the
// session bus, and a second start hands its command line (a tel: link, the
// identity provider's way back) to the running app and ends. One that comes
// while that app closes waits for its end (main.cc). The channel
// org.neopbx.app/desktop_links gives Dart the start's links ("start") and
// each later batch ("onLinks"): lib/core/platform/desktop_links.dart.
struct _MyApplication {
  GtkApplication parent_instance;
  char** dart_entrypoint_arguments;
  GtkWindow* window;
  FlMethodChannel* links_channel;
  // The start's arguments, and links that came before Dart asked for them.
  GPtrArray* start_links;
  gboolean hidden;
  // Back after an update nobody asked for (--behind): without the keyboard.
  gboolean behind;
  gboolean dart_listens;
  // --server=https://... : the phone system to set up on the first start.
  gchar* server;
  // The fax window's own process (--fax-window): hidden until a printout.
  gboolean fax_window;
};

G_DEFINE_TYPE(MyApplication, my_application, GTK_TYPE_APPLICATION)

// Windows' notifications come back by this link. Here a click needs none, so
// nothing takes it.
static gboolean is_message_link(const char* arg) { return g_ascii_strncasecmp(arg, "neopbx://message", 16) == 0; }

// Switches (--hidden, the tool's flags) are no links.
static gboolean is_link(const char* arg) {
  return arg != nullptr && arg[0] != '\0' && strncmp(arg, "--", 2) != 0 && !is_message_link(arg);
}

static FlValue* links_value(GPtrArray* links) {
  FlValue* list = fl_value_new_list();
  for (guint i = 0; i < links->len; i++) {
    fl_value_append_take(
        list, fl_value_new_string(static_cast<char*>(links->pdata[i])));
  }
  return list;
}

static void deliver(MyApplication* self, char** args) {
  g_autoptr(GPtrArray) links = g_ptr_array_new_with_free_func(g_free);
  for (char** a = args; a != nullptr && *a != nullptr; a++) {
    if (is_link(*a)) g_ptr_array_add(links, g_strdup(*a));
  }
  if (links->len == 0) return;
  if (self->links_channel == nullptr || !self->dart_listens) {
    for (guint i = 0; i < links->len; i++) {
      g_ptr_array_add(self->start_links,
                      g_strdup(static_cast<char*>(links->pdata[i])));
    }
    return;
  }
  g_autoptr(FlValue) value = links_value(links);
  fl_method_channel_invoke_method(self->links_channel, "onLinks", value,
                                  nullptr, nullptr, nullptr);
}

static void links_method_cb(FlMethodChannel* channel, FlMethodCall* call,
                            gpointer user_data) {
  MyApplication* self = MY_APPLICATION(user_data);
  g_autoptr(FlMethodResponse) response = nullptr;
  if (strcmp(fl_method_call_get_name(call), "start") == 0) {
    g_autoptr(FlValue) map = fl_value_new_map();
    fl_value_set_string_take(map, "links", links_value(self->start_links));
    fl_value_set_string_take(map, "hidden", fl_value_new_bool(self->hidden));
    if (self->server != nullptr) fl_value_set_string_take(map, "server", fl_value_new_string(self->server));
    g_ptr_array_set_size(self->start_links, 0);
    self->dart_listens = TRUE;
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(map));
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }
  fl_method_call_respond(call, response, nullptr);
}

// Called when first Flutter frame received.
static void first_frame_cb(MyApplication* self, FlView* view) {
  // The fax window shows only when the app says so
  if (self->fax_window) return;
  GtkWidget* toplevel = gtk_widget_get_toplevel(GTK_WIDGET(view));
  // Nobody asked for the window now: the keyboard stays with what the person types in
  if (self->hidden || self->behind) {
    gtk_window_set_focus_on_map(GTK_WINDOW(toplevel), FALSE);
    g_timeout_add_seconds_full(
        G_PRIORITY_DEFAULT, 2,
        [](gpointer window) -> gboolean {
          gtk_window_set_focus_on_map(GTK_WINDOW(window), TRUE);
          return G_SOURCE_REMOVE;
        },
        g_object_ref(toplevel), g_object_unref);
  }
  gtk_widget_show(toplevel);
  bool minimized = self->hidden;
#ifdef GDK_WINDOWING_WAYLAND
  // A program cannot refuse the keyboard on Wayland: a minimized window does not get it
  minimized = minimized || (self->behind && GDK_IS_WAYLAND_DISPLAY(gtk_widget_get_display(toplevel)));
#endif
  // Started at sign-in: there, but not in the way.
  if (minimized) gtk_window_iconify(GTK_WINDOW(toplevel));
}

// Implements GApplication::activate.
static void my_application_activate(GApplication* application) {
  MyApplication* self = MY_APPLICATION(application);
  if (self->window != nullptr) {
    gtk_window_present(self->window);
    return;
  }

  GtkWindow* window =
      GTK_WINDOW(gtk_application_window_new(GTK_APPLICATION(application)));
  self->window = window;
  if (self->fax_window) {
    gtk_window_set_default_size(window, 392, 720);
    gtk_window_set_title(window, "NeoPBX Fax");
    gtk_window_set_position(window, GTK_WIN_POS_CENTER);
    fax_window_prepare(window);
  } else {
    gtk_window_set_default_size(window, 416, 720);
    gtk_window_set_title(window, "NeoPBX");
    desktop_window_prepare(window);
  }

  g_autoptr(FlDartProject) project = fl_dart_project_new();
  fl_dart_project_set_dart_entrypoint_arguments(
      project, self->dart_entrypoint_arguments);

  FlView* view = fl_view_new(project);
  GdkRGBA background_color;
  // Background defaults to black, override it here if necessary, e.g. #00000000
  // for transparent.
  gdk_rgba_parse(&background_color, "#000000");
  fl_view_set_background_color(view, &background_color);
  gtk_widget_show(GTK_WIDGET(view));
  gtk_container_add(GTK_CONTAINER(window), GTK_WIDGET(view));

  // Show the window when Flutter renders.
  // Requires the view to be realized so we can start rendering.
  g_signal_connect_swapped(view, "first-frame", G_CALLBACK(first_frame_cb),
                           self);
  gtk_widget_realize(GTK_WIDGET(view));

  fl_register_plugins(FL_PLUGIN_REGISTRY(view));

  if (self->fax_window) {
    fax_window_register(window, fl_engine_get_binary_messenger(fl_view_get_engine(view)));
    return;
  }

  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  self->links_channel = fl_method_channel_new(
      fl_engine_get_binary_messenger(fl_view_get_engine(view)),
      "org.neopbx.app/desktop_links", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(self->links_channel,
                                            links_method_cb, self, nullptr);
  desktop_window_register(
      window, fl_engine_get_binary_messenger(fl_view_get_engine(view)));
  desktop_shortcuts_register(fl_engine_get_binary_messenger(fl_view_get_engine(view)));

  gtk_widget_grab_focus(GTK_WIDGET(view));
}

// Implements GApplication::command_line: the first start's own command line
// (in this process), and each later start's (sent over the session bus).
static int my_application_command_line(GApplication* application,
                                       GApplicationCommandLine* command_line) {
  MyApplication* self = MY_APPLICATION(application);
  // Nothing of it is taken: the new start keeps its links and asks again (main.cc)
  if (self->window != nullptr && desktop_window_closing()) return EX_TEMPFAIL;
  gchar** argv = g_application_command_line_get_arguments(command_line, nullptr);
  char** args = (argv != nullptr && argv[0] != nullptr) ? argv + 1 : argv;
  if (self->window == nullptr) {
    // Strip out the first argument as it is the binary name.
    self->dart_entrypoint_arguments = g_strdupv(args);
    for (char** a = args; a != nullptr && *a != nullptr; a++) {
      if (g_strcmp0(*a, "--hidden") == 0) self->hidden = TRUE;
      if (g_strcmp0(*a, "--behind") == 0) self->behind = TRUE;
      // Started by a print: the fax window shows it, the app stays in the tray (#2023)
      g_autofree gchar* lower = g_ascii_strdown(*a, -1);
      if (g_strcmp0(lower, "neopbx-fax://printouts") == 0 || g_strcmp0(lower, "neopbx-fax://printouts/") == 0) {
        self->hidden = TRUE;
      }
      if (g_strcmp0(*a, "--fax-window") == 0) self->fax_window = TRUE;
      if (g_str_has_prefix(*a, "--server=")) {
        g_free(self->server);
        self->server = g_strdup(*a + strlen("--server="));
      }
    }
    deliver(self, args);
    g_application_activate(application);
  } else {
    // The person started the app again: show it.
    deliver(self, args);
    if (args == nullptr || args[0] == nullptr || !is_message_link(args[0])) gtk_window_present(self->window);
  }
  g_strfreev(argv);
  return 0;
}

// Implements GApplication::startup.
static void my_application_startup(GApplication* application) {
  G_APPLICATION_CLASS(my_application_parent_class)->startup(application);
}

// Implements GApplication::shutdown.
static void my_application_shutdown(GApplication* application) {
  G_APPLICATION_CLASS(my_application_parent_class)->shutdown(application);
}

// Implements GObject::dispose.
static void my_application_dispose(GObject* object) {
  MyApplication* self = MY_APPLICATION(object);
  g_clear_pointer(&self->dart_entrypoint_arguments, g_strfreev);
  g_clear_object(&self->links_channel);
  g_clear_pointer(&self->start_links, g_ptr_array_unref);
  g_clear_pointer(&self->server, g_free);
  G_OBJECT_CLASS(my_application_parent_class)->dispose(object);
}

static void my_application_class_init(MyApplicationClass* klass) {
  G_APPLICATION_CLASS(klass)->activate = my_application_activate;
  G_APPLICATION_CLASS(klass)->command_line = my_application_command_line;
  G_APPLICATION_CLASS(klass)->startup = my_application_startup;
  G_APPLICATION_CLASS(klass)->shutdown = my_application_shutdown;
  G_OBJECT_CLASS(klass)->dispose = my_application_dispose;
}

static void my_application_init(MyApplication* self) {
  self->start_links = g_ptr_array_new_with_free_func(g_free);
}

gboolean my_application_opened(MyApplication* self) { return self->window != nullptr; }

MyApplication* my_application_new(gboolean fax_window) {
  // Set the program name to the application ID, which helps various systems
  // like GTK and desktop environments map this running application to its
  // corresponding .desktop file. This ensures better integration by allowing
  // the application to be recognized beyond its binary name.
  g_set_prgname(APPLICATION_ID);

  // Unique on the session bus; without a bus, GLib runs it as a normal
  // program.
  GApplicationFlags flags = G_APPLICATION_HANDLES_COMMAND_LINE;
  if (fax_window) flags = static_cast<GApplicationFlags>(flags | G_APPLICATION_NON_UNIQUE);
  return MY_APPLICATION(g_object_new(my_application_get_type(),
                                     "application-id", APPLICATION_ID, "flags",
                                     flags, nullptr));
}
