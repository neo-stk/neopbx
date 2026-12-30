#include "desktop_window.h"


#include <cstdlib>
#include <cstring>

#ifdef GDK_WINDOWING_X11
#include <gdk/gdkx.h>
#endif

namespace {

enum Mode { kWindow, kX11Dock };

struct State {
  GtkWindow* window = nullptr;
  FlMethodChannel* channel = nullptr;
  GtkGesture* press_gesture = nullptr;
  Mode mode = kWindow;
  gboolean dock_type = FALSE;
  // The tray is there: closing the window hides it instead.
  gboolean close_to_tray = FALSE;
  // The app is on its way out (desktop_window_closing).
  bool closing = false;
  // The strip's edge, also for the incoming-call window.
  bool right = true;
  // The window is the incoming-call window.
  bool popped = false;
  // Most recent pointer press in capture phase, for native move/resize drags.
  gint last_button = 1;
  gint last_root_x = 0;
  gint last_root_y = 0;
  guint32 last_press_time = GDK_CURRENT_TIME;
  bool has_press = false;
};

State g_state;

// The smallest the window may be made while it is a window (logical).
constexpr int kMinWidth = 416;
constexpr int kMinHeight = 560;

#ifdef GDK_WINDOWING_X11
bool IsX11(GtkWindow* window) { return GDK_IS_X11_DISPLAY(gtk_widget_get_display(GTK_WIDGET(window))); }
#else
bool IsX11(GtkWindow*) { return false; }
#endif

FlValue* RectValue(int left, int top, int right, int bottom) {
  FlValue* list = fl_value_new_list();
  fl_value_append_take(list, fl_value_new_int(left));
  fl_value_append_take(list, fl_value_new_int(top));
  fl_value_append_take(list, fl_value_new_int(right));
  fl_value_append_take(list, fl_value_new_int(bottom));
  return list;
}

// The screens with their work areas, in GTK's logical pixels (the app's
// own); none where the system does not say where windows are (Wayland).
FlValue* Screens(GtkWindow* window) {
  FlValue* list = fl_value_new_list();
  if (!IsX11(window)) return list;
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
  GdkMonitor* primary = gdk_display_get_primary_monitor(display);
  int n = gdk_display_get_n_monitors(display);
  for (int i = 0; i < n; i++) {
    GdkMonitor* m = gdk_display_get_monitor(display, i);
    GdkRectangle g, w;
    gdk_monitor_get_geometry(m, &g);
    gdk_monitor_get_workarea(m, &w);
    FlValue* map = fl_value_new_map();
    fl_value_set_string_take(map, "bounds", RectValue(g.x, g.y, g.x + g.width, g.y + g.height));
    fl_value_set_string_take(map, "work", RectValue(w.x, w.y, w.x + w.width, w.y + w.height));
    fl_value_set_string_take(map, "scale", fl_value_new_float(1.0));
    fl_value_set_string_take(map, "primary", fl_value_new_bool(m == primary || (primary == nullptr && i == 0)));
    fl_value_append_take(list, map);
  }
  return list;
}


GdkMonitor* WindowMonitor(GtkWindow* window) {
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
  GdkWindow* native = gtk_widget_get_window(GTK_WIDGET(window));
  GdkMonitor* monitor = native ? gdk_display_get_monitor_at_window(display, native) : nullptr;
  if (monitor == nullptr) monitor = gdk_display_get_primary_monitor(display);
  return monitor ? monitor : gdk_display_get_monitor(display, 0);
}

GdkRectangle MonitorGeometry(GtkWindow* window, int* scale) {
  GdkMonitor* monitor = WindowMonitor(window);
  GdkRectangle geometry = {0, 0, 1280, 800};
  *scale = 1;
  if (monitor != nullptr) {
    gdk_monitor_get_geometry(monitor, &geometry);
    *scale = gdk_monitor_get_scale_factor(monitor);
  }
  return geometry;
}

#ifdef GDK_WINDOWING_X11
// _NET_WM_STRUT_PARTIAL keeps [reserve] of the edge free (in the root
// window's pixels).
void SetStrut(GtkWindow* window, bool right, int reserve,
              const GdkRectangle& geo, int scale) {
  GdkWindow* gdk_window = gtk_widget_get_window(GTK_WIDGET(window));
  if (gdk_window == nullptr) return;
  GdkScreen* screen = gtk_widget_get_screen(GTK_WIDGET(window));
  G_GNUC_BEGIN_IGNORE_DEPRECATIONS
  int root_width = gdk_screen_get_width(screen) * scale;
  G_GNUC_END_IGNORE_DEPRECATIONS
  long strut[12] = {0};
  long top = geo.y * scale;
  long bottom = (geo.y + geo.height) * scale - 1;
  if (right) {
    strut[1] = root_width - (geo.x + geo.width) * scale + reserve * scale;
    strut[6] = top;
    strut[7] = bottom;
  } else {
    strut[0] = geo.x * scale + reserve * scale;
    strut[4] = top;
    strut[5] = bottom;
  }
  gdk_property_change(gdk_window, gdk_atom_intern_static_string("_NET_WM_STRUT_PARTIAL"),
                      gdk_atom_intern_static_string("CARDINAL"), 32,
                      GDK_PROP_MODE_REPLACE,
                      reinterpret_cast<const guchar*>(strut), 12);
  gdk_property_change(gdk_window, gdk_atom_intern_static_string("_NET_WM_STRUT"),
                      gdk_atom_intern_static_string("CARDINAL"), 32,
                      GDK_PROP_MODE_REPLACE,
                      reinterpret_cast<const guchar*>(strut), 4);
}

void ClearStrut(GtkWindow* window) {
  GdkWindow* gdk_window = gtk_widget_get_window(GTK_WIDGET(window));
  if (gdk_window == nullptr) return;
  gdk_property_delete(gdk_window, gdk_atom_intern_static_string("_NET_WM_STRUT_PARTIAL"));
  gdk_property_delete(gdk_window, gdk_atom_intern_static_string("_NET_WM_STRUT"));
}
#endif

void SetDockType(GtkWindow* window, gboolean dock) {
  if (g_state.dock_type == dock) return;
  // The window manager reads the type when the window is mapped.
  gboolean visible = gtk_widget_get_visible(GTK_WIDGET(window));
  if (visible) gtk_widget_hide(GTK_WIDGET(window));
  gtk_window_set_type_hint(window, dock ? GDK_WINDOW_TYPE_HINT_DOCK
                                        : GDK_WINDOW_TYPE_HINT_NORMAL);
  if (visible) gtk_widget_show(GTK_WIDGET(window));
  g_state.dock_type = dock;
}

// The monitor's area without panels: where the incoming-call window goes.
GdkRectangle WorkArea(GtkWindow* window) {
  GdkMonitor* monitor = WindowMonitor(window);
  GdkRectangle area = {0, 0, 1280, 800};
  if (monitor != nullptr) gdk_monitor_get_workarea(monitor, &area);
  return area;
}

// Back from the incoming-call window: the window takes the keyboard again.
void TakeFocusAgain(GtkWindow* window) {
  gtk_window_set_accept_focus(window, TRUE);
  gtk_window_set_focus_on_map(window, TRUE);
  gtk_window_set_skip_taskbar_hint(window, FALSE);
  if (g_state.popped && g_state.mode == kWindow) {
    // A window the system does not dock keeps its undecorated integrated frame.
    gtk_window_set_decorated(window, FALSE);
    gtk_window_set_keep_above(window, FALSE);
    gtk_window_unstick(window);
    gtk_widget_set_size_request(GTK_WIDGET(window), kMinWidth, kMinHeight);
    gtk_window_resize(window, kMinWidth, 720);
  }
  g_state.popped = false;
}

void Dock(bool right, int width, int reserve, bool focus) {
  GtkWindow* window = g_state.window;
  g_state.right = right;
  TakeFocusAgain(window);
  if (gtk_window_is_maximized(window)) gtk_window_unmaximize(window);
#ifdef GDK_WINDOWING_X11
  if (g_state.mode == kX11Dock) {
    int scale = 1;
    GdkRectangle geo = MonitorGeometry(window, &scale);
    // Folded, a dock that keeps its edge; open, a window that takes keys.
    SetDockType(window, !focus);
    gtk_window_set_decorated(window, FALSE);
    gtk_window_set_keep_above(window, TRUE);
    gtk_window_stick(window);
    gtk_window_set_skip_pager_hint(window, TRUE);
    gtk_widget_set_size_request(GTK_WIDGET(window), width, -1);
    gtk_window_resize(window, width, geo.height);
    gtk_window_move(window, right ? geo.x + geo.width - width : geo.x, geo.y);
    SetStrut(window, right, reserve, geo, scale);
    // In the tray it stays there: present would show it
    if (focus && gtk_widget_get_visible(GTK_WIDGET(window))) gtk_window_present(window);
  }
#endif
}

void Undock() {
  TakeFocusAgain(g_state.window);
  if (g_state.mode != kX11Dock) return;
#ifdef GDK_WINDOWING_X11
  GtkWindow* window = g_state.window;
  SetDockType(window, FALSE);
  ClearStrut(window);
  gtk_window_set_decorated(window, FALSE);
  gtk_window_set_keep_above(window, FALSE);
  gtk_window_unstick(window);
  gtk_window_set_skip_pager_hint(window, FALSE);
  gtk_widget_set_size_request(GTK_WIDGET(window), kMinWidth, kMinHeight);
#endif
}

// The small incoming-call window at the lower corner on the strip's side,
// on top, not taking the keyboard from the program in front.
void Popup(int width, int height) {
  GtkWindow* window = g_state.window;
  GtkWidget* widget = GTK_WIDGET(window);
  bool right = g_state.right;
  g_state.popped = true;
  if (gtk_window_is_maximized(window)) gtk_window_unmaximize(window);
  gtk_window_deiconify(window);
#ifdef GDK_WINDOWING_X11
  if (g_state.mode == kX11Dock) {
    SetDockType(window, FALSE);
    ClearStrut(window);
  }
#endif
  gtk_window_set_decorated(window, FALSE);
  gtk_window_set_keep_above(window, TRUE);
  gtk_window_stick(window);
  gtk_window_set_skip_taskbar_hint(window, TRUE);
  gtk_window_set_focus_on_map(window, FALSE);
  gtk_window_set_accept_focus(window, FALSE);
  gtk_widget_set_size_request(widget, width, height);
  gtk_window_resize(window, width, height);
  GdkRectangle area = WorkArea(window);
  // A compositor that places windows itself (GNOME on Wayland) ignores this.
  gtk_window_move(window, right ? area.x + area.width - width - 8 : area.x + 8, area.y + area.height - height - 8);
  gtk_widget_show(widget);
}

bool Visible() {
  GtkWidget* widget = GTK_WIDGET(g_state.window);
  if (!gtk_widget_get_visible(widget)) return false;
  GdkWindow* gdk_window = gtk_widget_get_window(widget);
  return gdk_window == nullptr || (gdk_window_get_state(gdk_window) & GDK_WINDOW_STATE_ICONIFIED) == 0;
}

void OnPointerPressed(GtkGestureMultiPress* gesture, gint /*n_press*/, gdouble /*x*/, gdouble /*y*/, gpointer) {
  GdkEvent* event = gtk_get_current_event();
  if (event != nullptr) {
    guint button = 1;
    if (gdk_event_get_button(event, &button)) g_state.last_button = static_cast<gint>(button);
    gdouble rx = 0, ry = 0;
    if (gdk_event_get_root_coords(event, &rx, &ry)) {
      g_state.last_root_x = static_cast<gint>(rx);
      g_state.last_root_y = static_cast<gint>(ry);
    }
    g_state.last_press_time = gdk_event_get_time(event);
    g_state.has_press = true;
    gdk_event_free(event);
  } else {
    g_state.last_button = static_cast<gint>(gtk_gesture_single_get_current_button(GTK_GESTURE_SINGLE(gesture)));
  }
}

void OnDestroy(GtkWidget*, gpointer) {
  g_clear_object(&g_state.press_gesture);
  g_state.window = nullptr;
}

void CurrentDragPoint(GtkWindow* window, gint* button, gint* root_x, gint* root_y, guint32* timestamp) {
  if (g_state.has_press) {
    *button = g_state.last_button;
    *root_x = g_state.last_root_x;
    *root_y = g_state.last_root_y;
    *timestamp = g_state.last_press_time;
    return;
  }
  *button = 1;
  *root_x = 0;
  *root_y = 0;
  *timestamp = GDK_CURRENT_TIME;
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
  GdkSeat* seat = display != nullptr ? gdk_display_get_default_seat(display) : nullptr;
  GdkDevice* pointer = seat != nullptr ? gdk_seat_get_pointer(seat) : nullptr;
  if (pointer != nullptr) gdk_device_get_position(pointer, nullptr, root_x, root_y);
}

bool ParseResizeEdge(const char* name, GdkWindowEdge* edge) {
  if (name == nullptr) return false;
  if (strcmp(name, "topLeft") == 0) {
    *edge = GDK_WINDOW_EDGE_NORTH_WEST;
    return true;
  }
  if (strcmp(name, "top") == 0) {
    *edge = GDK_WINDOW_EDGE_NORTH;
    return true;
  }
  if (strcmp(name, "topRight") == 0) {
    *edge = GDK_WINDOW_EDGE_NORTH_EAST;
    return true;
  }
  if (strcmp(name, "left") == 0) {
    *edge = GDK_WINDOW_EDGE_WEST;
    return true;
  }
  if (strcmp(name, "right") == 0) {
    *edge = GDK_WINDOW_EDGE_EAST;
    return true;
  }
  if (strcmp(name, "bottomLeft") == 0) {
    *edge = GDK_WINDOW_EDGE_SOUTH_WEST;
    return true;
  }
  if (strcmp(name, "bottom") == 0) {
    *edge = GDK_WINDOW_EDGE_SOUTH;
    return true;
  }
  if (strcmp(name, "bottomRight") == 0) {
    *edge = GDK_WINDOW_EDGE_SOUTH_EAST;
    return true;
  }
  return false;
}

const char* ModeName() {
  switch (g_state.mode) {
    case kX11Dock:
      return "x11Dock";
    default:
      return "window";
  }
}

int IntArg(FlValue* args, const char* name, int fallback) {
  if (args == nullptr || fl_value_get_type(args) != FL_VALUE_TYPE_MAP) return fallback;
  FlValue* v = fl_value_lookup_string(args, name);
  return v != nullptr && fl_value_get_type(v) == FL_VALUE_TYPE_INT
             ? static_cast<int>(fl_value_get_int(v))
             : fallback;
}

void MethodCall(FlMethodChannel* channel, FlMethodCall* call, gpointer) {
  const char* name = fl_method_call_get_name(call);
  FlValue* args = fl_method_call_get_args(call);
  g_autoptr(FlMethodResponse) response = nullptr;
  if (strcmp(name, "capabilities") == 0) {
    g_autoptr(FlValue) map = fl_value_new_map();
    fl_value_set_string_take(map, "mode", fl_value_new_string(ModeName()));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(map));
  } else if (strcmp(name, "dock") == 0) {
    bool right = true;
    if (args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_MAP) {
      FlValue* edge = fl_value_lookup_string(args, "edge");
      right = !(edge != nullptr && fl_value_get_type(edge) == FL_VALUE_TYPE_STRING &&
                strcmp(fl_value_get_string(edge), "left") == 0);
    }
    bool focus = false;
    if (args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_MAP) {
      FlValue* f = fl_value_lookup_string(args, "focus");
      focus = f != nullptr && fl_value_get_type(f) == FL_VALUE_TYPE_BOOL && fl_value_get_bool(f);
    }
    Dock(right, IntArg(args, "width", 76), IntArg(args, "reserve", 76), focus);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "undock") == 0) {
    Undock();
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "screens") == 0) {
    g_autoptr(FlValue) list = Screens(g_state.window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(list));
  } else if (strcmp(name, "pointer") == 0) {
    g_autoptr(FlValue) point = nullptr;
    GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(g_state.window));
    GdkSeat* seat = gdk_display_get_default_seat(display);
    if (IsX11(g_state.window) && seat != nullptr) {
      int x = 0, y = 0;
      gdk_device_get_position(gdk_seat_get_pointer(seat), nullptr, &x, &y);
      point = fl_value_new_list();
      fl_value_append_take(point, fl_value_new_int(x));
      fl_value_append_take(point, fl_value_new_int(y));
    }
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(point));
  } else if (strcmp(name, "frame") == 0) {
    int x = 0, y = 0, w = 0, h = 0;
    gtk_window_get_position(g_state.window, &x, &y);
    gtk_window_get_size(g_state.window, &w, &h);
    g_autoptr(FlValue) rect = RectValue(x, y, x + w, y + h);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(rect));
  } else if (strcmp(name, "setFrame") == 0) {
    int l = IntArg(args, "left", 0), t = IntArg(args, "top", 0);
    int r = IntArg(args, "right", l + kMinWidth), b = IntArg(args, "bottom", t + kMinHeight);
    if (IsX11(g_state.window)) gtk_window_move(g_state.window, l, t);
    gtk_window_resize(g_state.window, r - l, b - t);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "popup") == 0) {
    Popup(IntArg(args, "width", 360), IntArg(args, "height", 104));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "visible") == 0) {
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_bool(Visible())));
  } else if (strcmp(name, "show") == 0) {
    TakeFocusAgain(g_state.window);
    gtk_widget_show(GTK_WIDGET(g_state.window));
    gtk_window_deiconify(g_state.window);
    // A click on a notification: its token lets the window come forward (Wayland)
    if (args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_STRING && *fl_value_get_string(args) != '\0') {
      gtk_window_set_startup_id(g_state.window, fl_value_get_string(args));
    }
    gtk_window_present(g_state.window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "hide") == 0) {
    gtk_widget_hide(GTK_WIDGET(g_state.window));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "closeToTray") == 0) {
    g_state.close_to_tray = args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_BOOL &&
                            fl_value_get_bool(args);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "closing") == 0) {
    g_state.closing = args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_BOOL && fl_value_get_bool(args);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "quit") == 0) {
    g_state.close_to_tray = FALSE;
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
    fl_method_call_respond(call, response, nullptr);
    g_application_quit(g_application_get_default());
    return;
  } else if (strcmp(name, "startDrag") == 0) {
    if (g_state.window != nullptr && !g_state.popped) {
      gint button = 1, rx = 0, ry = 0;
      guint32 ts = GDK_CURRENT_TIME;
      CurrentDragPoint(g_state.window, &button, &rx, &ry, &ts);
      gtk_window_begin_move_drag(g_state.window, button, rx, ry, ts);
    }
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "startResize") == 0) {
    if (g_state.window != nullptr && !g_state.popped && args != nullptr &&
        fl_value_get_type(args) == FL_VALUE_TYPE_STRING) {
      GdkWindowEdge edge = GDK_WINDOW_EDGE_SOUTH_EAST;
      if (ParseResizeEdge(fl_value_get_string(args), &edge)) {
        gint button = 1, rx = 0, ry = 0;
        guint32 ts = GDK_CURRENT_TIME;
        CurrentDragPoint(g_state.window, &button, &rx, &ry, &ts);
        gtk_window_begin_resize_drag(g_state.window, edge, button, rx, ry, ts);
      }
    }
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "minimize") == 0) {
    if (g_state.window != nullptr) gtk_window_iconify(g_state.window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "toggleMaximize") == 0) {
    if (g_state.window != nullptr) {
      if (gtk_window_is_maximized(g_state.window)) {
        gtk_window_unmaximize(g_state.window);
      } else {
        gtk_window_maximize(g_state.window);
      }
    }
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "closeWindow") == 0) {
    if (g_state.window != nullptr) gtk_window_close(g_state.window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "isMaximized") == 0) {
    bool maximized = g_state.window != nullptr && gtk_window_is_maximized(g_state.window) != FALSE;
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_bool(maximized)));
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }
  fl_method_call_respond(call, response, nullptr);
}

// The app's answer to onClose. Without one (no handler, an error) the
// window hides, so a close never ends a call by accident.
void OnCloseAnswered(GObject* object, GAsyncResult* result, gpointer) {
  g_autoptr(GError) error = nullptr;
  g_autoptr(FlMethodResponse) response =
      fl_method_channel_invoke_method_finish(FL_METHOD_CHANNEL(object), result, &error);
  if (response == nullptr || !FL_IS_METHOD_SUCCESS_RESPONSE(response)) {
    gtk_widget_hide(GTK_WIDGET(g_state.window));
  }
}

// Closing the window while the tray is there asks the app, which keeps it
// running in the tray or quits as the person's setting says
// (lib/features/desktop/tray/tray_providers.dart). Without the tray the
// close goes on to Flutter's own handler, which asks the app whether it may
// quit (onExitRequested in lib/app/app.dart).
gboolean OnDelete(GtkWidget*, GdkEvent*, gpointer) {
  if (!g_state.close_to_tray || g_state.channel == nullptr) return FALSE;
  fl_method_channel_invoke_method(g_state.channel, "onClose", nullptr, nullptr, OnCloseAnswered, nullptr);
  return TRUE;
}

// Flutter reads from the window manager who is in front, and some never say it
// (openbox). GTK knows it from the keyboard's focus. Hidden and minimized,
// Flutter is right by itself.
void OnActive(GObject* window, GParamSpec* spec, gpointer messenger) {
  GdkWindow* shown = gtk_widget_get_window(GTK_WIDGET(window));
  if (!gtk_widget_get_visible(GTK_WIDGET(window)) || shown == nullptr ||
      (gdk_window_get_state(shown) & (GDK_WINDOW_STATE_WITHDRAWN | GDK_WINDOW_STATE_ICONIFIED)) != 0) {
    return;
  }
  const char* state =
      gtk_window_is_active(GTK_WINDOW(window)) ? "AppLifecycleState.resumed" : "AppLifecycleState.inactive";
  g_autoptr(GBytes) message = g_bytes_new_static(state, strlen(state));
  fl_binary_messenger_send_on_channel(FL_BINARY_MESSENGER(messenger), "flutter/lifecycle", message, nullptr, nullptr,
                                      nullptr);
}

}  // namespace

bool desktop_window_closing() { return g_state.closing; }

void desktop_window_prepare(GtkWindow* window) {
  g_state.window = window;
  // Before the Flutter view, which connects a handler of its own that takes
  // every close: the first one connected decides.
  g_signal_connect(window, "delete-event", G_CALLBACK(OnDelete), nullptr);
  gtk_window_set_decorated(window, FALSE);
  gtk_widget_set_size_request(GTK_WIDGET(window), kMinWidth, kMinHeight);
  const char* off = getenv("NEOPBX_DOCK");
  if (off != nullptr && strcmp(off, "off") == 0) {
    g_state.mode = kWindow;
    return;
  }
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
#ifdef GDK_WINDOWING_X11
  if (GDK_IS_X11_DISPLAY(display)) {
    g_state.mode = kX11Dock;
    return;
  }
#endif
  // Wayland: a normal window. A layer surface must be one from before it is
  // shown and cannot turn back into a window, so docking there is not
  // offered (the app starts as a window, P87).
  g_state.mode = kWindow;
}

void desktop_window_register(GtkWindow* window, FlBinaryMessenger* messenger) {
  g_state.window = window;
  g_clear_object(&g_state.press_gesture);
  g_state.press_gesture = gtk_gesture_multi_press_new(GTK_WIDGET(window));
  gtk_gesture_single_set_button(GTK_GESTURE_SINGLE(g_state.press_gesture), 0);
  gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(g_state.press_gesture), GTK_PHASE_CAPTURE);
  g_signal_connect(g_state.press_gesture, "pressed", G_CALLBACK(OnPointerPressed), nullptr);
  g_signal_connect(window, "destroy", G_CALLBACK(OnDestroy), nullptr);
  g_signal_connect(window, "notify::is-active", G_CALLBACK(OnActive), messenger);
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  g_state.channel = fl_method_channel_new(messenger, "org.neopbx.app/desktop_window",
                                          FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(g_state.channel, MethodCall, nullptr, nullptr);
}
