#include "desktop_window.h"

#include "../../native/close_flow.h"

#include <cstdlib>
#include <cstring>

#ifdef GDK_WINDOWING_X11
#include <gdk/gdkx.h>
#endif

namespace {

enum Mode { kWindow, kX11Dock };

struct State {
  GtkWindow* window = nullptr;
  GtkWindow* fax = nullptr;
  bool fax_requested = false;
  FlMethodChannel* channel = nullptr;
  Mode mode = kWindow;
  gboolean dock_type = FALSE;
  // The tray is there: closing the window hides it instead.
  gboolean close_to_tray = FALSE;
  // Closing without the tray: the app writes its log first (close_flow.h).
  CloseFlow close;
  // The strip's edge, also for the incoming-call window.
  bool right = true;
  // The window is the incoming-call window.
  bool popped = false;
};

State g_state;

// The smallest the window may be made while it is a window (logical).
constexpr int kMinWidth = 416;
constexpr int kMinHeight = 480;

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


GdkRectangle MonitorGeometry(GtkWindow* window, int* scale) {
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
  GdkWindow* gdk_window = gtk_widget_get_window(GTK_WIDGET(window));
  GdkMonitor* monitor =
      gdk_window != nullptr
          ? gdk_display_get_monitor_at_window(display, gdk_window)
          : gdk_display_get_primary_monitor(display);
  if (monitor == nullptr) monitor = gdk_display_get_monitor(display, 0);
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
  GdkDisplay* display = gtk_widget_get_display(GTK_WIDGET(window));
  GdkMonitor* monitor = gdk_display_get_primary_monitor(display);
  if (monitor == nullptr) monitor = gdk_display_get_monitor(display, 0);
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
    // A window the system does not dock gets its frame and size back.
    gtk_window_set_decorated(window, TRUE);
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
    if (focus) gtk_window_present(window);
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
  gtk_window_set_decorated(window, TRUE);
  gtk_window_set_keep_above(window, FALSE);
  gtk_window_unstick(window);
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

gboolean FaxClose(GtkWidget*, GdkEvent*, gpointer) {
  fl_method_channel_invoke_method(g_state.channel, "onFaxClose", nullptr, nullptr, nullptr, nullptr);
  return TRUE;
}

void ShowFax(FlView* view, gpointer) {
  if (!g_state.fax_requested) return;
  auto* window = GTK_WINDOW(gtk_widget_get_toplevel(GTK_WIDGET(view)));
  gtk_window_present(window);
  gtk_widget_grab_focus(GTK_WIDGET(view));
}

void FaxPopup(int width, int height) {
  g_state.fax_requested = true;
  if (g_state.fax != nullptr) {
    gtk_window_set_keep_above(g_state.fax, TRUE);
    gtk_window_present(g_state.fax);
    return;
  }
  auto* window = GTK_WINDOW(gtk_window_new(GTK_WINDOW_TOPLEVEL));
  g_state.fax = window;
  gtk_window_set_title(window, "NeoPBX Fax");
  auto* title = GTK_HEADER_BAR(gtk_header_bar_new());
  gtk_header_bar_set_title(title, "NeoPBX Fax");
  gtk_header_bar_set_has_subtitle(title, FALSE);
  gtk_header_bar_set_show_close_button(title, TRUE);
  gtk_window_set_titlebar(window, GTK_WIDGET(title));
  gtk_widget_show(GTK_WIDGET(title));
  gtk_window_set_position(window, GTK_WIN_POS_CENTER);
  gtk_window_set_default_size(window, width, height);
  gtk_window_set_keep_above(window, TRUE);
  gtk_widget_set_size_request(GTK_WIDGET(window), 320, 440);
  g_signal_connect(window, "delete-event", G_CALLBACK(FaxClose), nullptr);
  g_autoptr(FlDartProject) project = fl_dart_project_new();
  FlView* view = fl_view_new(project);
  gtk_container_add(GTK_CONTAINER(window), GTK_WIDGET(view));
  g_signal_connect(view, "first-frame", G_CALLBACK(ShowFax), nullptr);
  gtk_widget_show(GTK_WIDGET(view));
  gtk_widget_realize(GTK_WIDGET(view));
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
  } else if (strcmp(name, "faxPopup") == 0) {
    FaxPopup(IntArg(args, "width", 392), IntArg(args, "height", 720));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "closeFaxPopup") == 0) {
    g_state.fax_requested = false;
    if (g_state.fax != nullptr) gtk_widget_hide(GTK_WIDGET(g_state.fax));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "popup") == 0) {
    Popup(IntArg(args, "width", 360), IntArg(args, "height", 104));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "visible") == 0) {
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_bool(Visible())));
  } else if (strcmp(name, "show") == 0) {
    if (g_state.fax != nullptr) gtk_window_set_keep_above(g_state.fax, FALSE);
    TakeFocusAgain(g_state.window);
    gtk_widget_show(GTK_WIDGET(g_state.window));
    gtk_window_deiconify(g_state.window);
    gtk_window_present(g_state.window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "hide") == 0) {
    gtk_widget_hide(GTK_WIDGET(g_state.window));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "closeToTray") == 0) {
    g_state.close_to_tray = args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_BOOL &&
                            fl_value_get_bool(args);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "quit") == 0) {
    g_state.close_to_tray = FALSE;
    g_state.close.OnQuit();
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
    fl_method_call_respond(call, response, nullptr);
    g_application_quit(g_application_get_default());
    return;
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
// (lib/features/desktop/tray/tray_providers.dart).
gboolean CloseNow(gpointer) {
  // Once: the answer or the time limit, whichever comes first.
  if (g_state.close.OnWritten() && g_state.window != nullptr) gtk_window_close(g_state.window);
  return G_SOURCE_REMOVE;
}

void OnQuitAnswered(GObject* object, GAsyncResult* result, gpointer) {
  g_autoptr(GError) error = nullptr;
  g_autoptr(FlMethodResponse) response =
      fl_method_channel_invoke_method_finish(FL_METHOD_CHANNEL(object), result, &error);
  // Answered or not, the app has had its chance.
  (void)response;
  CloseNow(nullptr);
}

gboolean OnDelete(GtkWidget*, GdkEvent*, gpointer) {
  if (!g_state.close_to_tray) {
    // Without the tray a close quits: the app first writes what its log
    // still holds (lib/core/platform/desktop_window.dart), at most 1.5 s.
    // A second close while it writes waits for the same answer.
    switch (g_state.close.OnRequest()) {
      case CloseStep::kWait:
        return TRUE;
      case CloseStep::kClose:
        return FALSE;
      case CloseStep::kAskApp:
        break;
    }
    g_timeout_add(1500, CloseNow, nullptr);
    fl_method_channel_invoke_method(g_state.channel, "beforeQuit", nullptr, nullptr, OnQuitAnswered, nullptr);
    return TRUE;
  }
  fl_method_channel_invoke_method(g_state.channel, "onClose", nullptr, nullptr, OnCloseAnswered, nullptr);
  return TRUE;
}

}  // namespace

void desktop_window_prepare(GtkWindow* window) {
  g_state.window = window;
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
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  g_state.channel = fl_method_channel_new(messenger, "org.neopbx.app/desktop_window",
                                          FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(g_state.channel, MethodCall, nullptr, nullptr);
  g_signal_connect(window, "delete-event", G_CALLBACK(OnDelete), nullptr);
}
