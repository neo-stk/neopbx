#include "desktop_window.h"

#include <dlfcn.h>
#include <cstdlib>
#include <cstring>

#ifdef GDK_WINDOWING_X11
#include <gdk/gdkx.h>
#endif
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif

namespace {

enum Mode { kWindow, kX11Dock, kLayerShell };

// gtk-layer-shell, loaded at run time (MIT; libgtk-layer-shell.so.0).
struct LayerShell {
  gboolean (*is_supported)(void) = nullptr;
  void (*init_for_window)(GtkWindow*) = nullptr;
  void (*set_layer)(GtkWindow*, int) = nullptr;
  void (*set_anchor)(GtkWindow*, int, gboolean) = nullptr;
  void (*set_exclusive_zone)(GtkWindow*, int) = nullptr;
  void (*set_keyboard_mode)(GtkWindow*, int) = nullptr;
  void (*set_namespace)(GtkWindow*, const char*) = nullptr;
};
// The library's enum values.
constexpr int kEdgeLeft = 0, kEdgeRight = 1, kEdgeTop = 2, kEdgeBottom = 3;
constexpr int kLayerTop = 2;
constexpr int kKeyboardOnDemand = 2;

struct State {
  GtkWindow* window = nullptr;
  FlMethodChannel* channel = nullptr;
  Mode mode = kWindow;
  LayerShell layer;
  gboolean dock_type = FALSE;
  // The tray is there: closing the window hides it instead.
  gboolean close_to_tray = FALSE;
  // The strip's edge, also for the incoming-call window.
  bool right = true;
  // The window is the incoming-call window.
  bool popped = false;
};

State g_state;

bool LoadLayerShell(LayerShell& l) {
  void* lib = dlopen("libgtk-layer-shell.so.0", RTLD_NOW | RTLD_LOCAL);
  if (lib == nullptr) return false;
#define NEOPBX_SYM(field, name) \
  l.field = reinterpret_cast<decltype(l.field)>(dlsym(lib, name));
  NEOPBX_SYM(is_supported, "gtk_layer_is_supported")
  NEOPBX_SYM(init_for_window, "gtk_layer_init_for_window")
  NEOPBX_SYM(set_layer, "gtk_layer_set_layer")
  NEOPBX_SYM(set_anchor, "gtk_layer_set_anchor")
  NEOPBX_SYM(set_exclusive_zone, "gtk_layer_set_exclusive_zone")
  NEOPBX_SYM(set_keyboard_mode, "gtk_layer_set_keyboard_mode")
  NEOPBX_SYM(set_namespace, "gtk_layer_set_namespace")
#undef NEOPBX_SYM
  return l.is_supported && l.init_for_window && l.set_layer && l.set_anchor &&
         l.set_exclusive_zone && l.set_keyboard_mode && l.is_supported();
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
    gtk_widget_set_size_request(GTK_WIDGET(window), -1, -1);
    gtk_window_resize(window, 400, 760);
  }
  g_state.popped = false;
}

void Dock(bool right, int width, int reserve, bool focus) {
  GtkWindow* window = g_state.window;
  g_state.right = right;
  TakeFocusAgain(window);
  if (g_state.mode == kLayerShell) {
    LayerShell& l = g_state.layer;
    l.set_anchor(window, kEdgeLeft, !right);
    l.set_anchor(window, kEdgeRight, right);
    l.set_anchor(window, kEdgeTop, TRUE);
    l.set_anchor(window, kEdgeBottom, TRUE);
    l.set_exclusive_zone(window, reserve);
    l.set_keyboard_mode(window, kKeyboardOnDemand);
    gtk_widget_set_size_request(GTK_WIDGET(window), width, -1);
    gtk_window_resize(window, width, 1);
    if (focus) gtk_window_present(window);
    return;
  }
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
  if (g_state.mode != kX11Dock) return;
#ifdef GDK_WINDOWING_X11
  GtkWindow* window = g_state.window;
  SetDockType(window, FALSE);
  ClearStrut(window);
  gtk_window_set_decorated(window, TRUE);
  gtk_window_set_keep_above(window, FALSE);
  gtk_window_unstick(window);
  gtk_widget_set_size_request(GTK_WIDGET(window), -1, -1);
#endif
}

// The small incoming-call window at the lower corner on the strip's side,
// on top, not taking the keyboard from the program in front.
void Popup(int width, int height) {
  GtkWindow* window = g_state.window;
  GtkWidget* widget = GTK_WIDGET(window);
  bool right = g_state.right;
  g_state.popped = true;
  if (g_state.mode == kLayerShell) {
    LayerShell& l = g_state.layer;
    l.set_anchor(window, kEdgeTop, FALSE);
    l.set_anchor(window, kEdgeBottom, TRUE);
    l.set_anchor(window, kEdgeLeft, !right);
    l.set_anchor(window, kEdgeRight, right);
    l.set_exclusive_zone(window, 0);
    l.set_keyboard_mode(window, 0);
    gtk_widget_set_size_request(widget, width, height);
    gtk_window_resize(window, width, height);
    gtk_widget_show(widget);
    return;
  }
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
    case kLayerShell:
      return "layerShell";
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
  } else if (strcmp(name, "popup") == 0) {
    Popup(IntArg(args, "width", 360), IntArg(args, "height", 104));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "visible") == 0) {
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_bool(Visible())));
  } else if (strcmp(name, "show") == 0) {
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
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
    fl_method_call_respond(call, response, nullptr);
    g_application_quit(g_application_get_default());
    return;
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }
  fl_method_call_respond(call, response, nullptr);
}

// Closing the window while the tray is there hides it; the tray brings it
// back and Quit ends the app.
gboolean OnDelete(GtkWidget* widget, GdkEvent*, gpointer) {
  if (!g_state.close_to_tray) return FALSE;
  gtk_widget_hide(widget);
  return TRUE;
}

}  // namespace

void desktop_window_prepare(GtkWindow* window) {
  g_state.window = window;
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
#ifdef GDK_WINDOWING_WAYLAND
  if (GDK_IS_WAYLAND_DISPLAY(display) && LoadLayerShell(g_state.layer)) {
    LayerShell& l = g_state.layer;
    l.init_for_window(window);
    if (l.set_namespace != nullptr) l.set_namespace(window, "neopbx");
    l.set_layer(window, kLayerTop);
    l.set_keyboard_mode(window, kKeyboardOnDemand);
    l.set_anchor(window, kEdgeRight, TRUE);
    l.set_anchor(window, kEdgeTop, TRUE);
    l.set_anchor(window, kEdgeBottom, TRUE);
    l.set_exclusive_zone(window, 76);
    g_state.mode = kLayerShell;
    return;
  }
#endif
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
