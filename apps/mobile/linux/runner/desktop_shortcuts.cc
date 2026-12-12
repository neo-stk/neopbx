#include "desktop_shortcuts.h"

#include <cstring>
#include <map>
#include <string>
#include <vector>

#ifdef GDK_WINDOWING_X11
#include <X11/Xlib.h>
#include <gdk/gdkx.h>
#endif

namespace {

FlMethodChannel* g_channel = nullptr;

#ifdef GDK_WINDOWING_X11
struct Grab {
  std::string id;
  KeyCode code;
  unsigned int mods;
};

std::vector<Grab> g_grabs;
bool g_filtering = false;

constexpr unsigned int kModifiers = ControlMask | ShiftMask | Mod1Mask | Mod4Mask;
// Num Lock and Caps Lock must not change what a shortcut is.
constexpr unsigned int kLocks[] = {0, LockMask, Mod2Mask, LockMask | Mod2Mask};

// The names of lib/features/desktop/shortcuts/hotkey.dart to keysyms.
KeySym KeySymOf(const std::string& key) {
  static const std::map<std::string, const char*> named = {
      {"Space", "space"}, {"Enter", "Return"}, {"Tab", "Tab"},   {"Backspace", "BackSpace"},
      {"Delete", "Delete"}, {"Insert", "Insert"}, {"Home", "Home"}, {"End", "End"},
      {"PageUp", "Prior"}, {"PageDown", "Next"},   {"Up", "Up"},     {"Down", "Down"},
      {"Left", "Left"},   {"Right", "Right"},
  };
  auto it = named.find(key);
  if (it != named.end()) return XStringToKeysym(it->second);
  if (key.size() == 1) {
    char lower[2] = {static_cast<char>(key[0] >= 'A' && key[0] <= 'Z' ? key[0] - 'A' + 'a' : key[0]), 0};
    return XStringToKeysym(lower);
  }
  return XStringToKeysym(key.c_str());  // F1 ... F12
}

GdkFilterReturn OnRootEvent(GdkXEvent* xevent, GdkEvent*, gpointer) {
  XEvent* e = static_cast<XEvent*>(xevent);
  if (e->type != KeyPress || g_channel == nullptr) return GDK_FILTER_CONTINUE;
  unsigned int mods = e->xkey.state & kModifiers;
  for (const auto& g : g_grabs) {
    if (g.code == e->xkey.keycode && g.mods == mods) {
      fl_method_channel_invoke_method(g_channel, "onPressed", fl_value_new_string(g.id.c_str()), nullptr, nullptr,
                                      nullptr);
      return GDK_FILTER_REMOVE;
    }
  }
  return GDK_FILTER_CONTINUE;
}

bool OnX11() { return GDK_IS_X11_DISPLAY(gdk_display_get_default()); }

void UngrabAll() {
  if (!OnX11()) return;
  Display* d = GDK_DISPLAY_XDISPLAY(gdk_display_get_default());
  Window root = DefaultRootWindow(d);
  for (const auto& g : g_grabs) {
    for (unsigned int lock : kLocks) XUngrabKey(d, g.code, g.mods | lock, root);
  }
  g_grabs.clear();
  XFlush(d);
}

bool Flag(FlValue* map, const char* name) {
  FlValue* v = fl_value_lookup_string(map, name);
  return v != nullptr && fl_value_get_type(v) == FL_VALUE_TYPE_BOOL && fl_value_get_bool(v);
}

const char* Text(FlValue* map, const char* name) {
  FlValue* v = fl_value_lookup_string(map, name);
  return v != nullptr && fl_value_get_type(v) == FL_VALUE_TYPE_STRING ? fl_value_get_string(v) : "";
}

// Grabs each key on the root window; answers the ids another program holds.
FlValue* Register(FlValue* list) {
  FlValue* taken = fl_value_new_list();
  UngrabAll();
  if (!OnX11() || list == nullptr || fl_value_get_type(list) != FL_VALUE_TYPE_LIST) return taken;
  GdkDisplay* display = gdk_display_get_default();
  Display* d = GDK_DISPLAY_XDISPLAY(display);
  Window root = DefaultRootWindow(d);
  if (!g_filtering) {
    gdk_window_add_filter(gdk_get_default_root_window(), OnRootEvent, nullptr);
    g_filtering = true;
  }
  for (size_t i = 0; i < fl_value_get_length(list); i++) {
    FlValue* m = fl_value_get_list_value(list, i);
    if (fl_value_get_type(m) != FL_VALUE_TYPE_MAP) continue;
    std::string id = Text(m, "id");
    KeySym sym = KeySymOf(Text(m, "key"));
    KeyCode code = sym == NoSymbol ? 0 : XKeysymToKeycode(d, sym);
    if (id.empty() || code == 0) continue;
    unsigned int mods = (Flag(m, "ctrl") ? ControlMask : 0) | (Flag(m, "shift") ? ShiftMask : 0) |
                        (Flag(m, "alt") ? Mod1Mask : 0) | (Flag(m, "meta") ? Mod4Mask : 0);
    // A key another program grabbed answers BadAccess.
    gdk_x11_display_error_trap_push(display);
    for (unsigned int lock : kLocks) XGrabKey(d, code, mods | lock, root, False, GrabModeAsync, GrabModeAsync);
    XSync(d, False);
    if (gdk_x11_display_error_trap_pop(display) != 0) {
      for (unsigned int lock : kLocks) XUngrabKey(d, code, mods | lock, root);
      fl_value_append_take(taken, fl_value_new_string(id.c_str()));
      continue;
    }
    g_grabs.push_back({id, code, mods});
  }
  return taken;
}
#endif

void OnSelection(GtkClipboard*, const gchar* text, gpointer data) {
  FlMethodCall* call = static_cast<FlMethodCall*>(data);
  g_autoptr(FlMethodResponse) response = FL_METHOD_RESPONSE(
      fl_method_success_response_new(text != nullptr ? fl_value_new_string(text) : fl_value_new_null()));
  fl_method_call_respond(call, response, nullptr);
  g_object_unref(call);
}

void MethodCall(FlMethodChannel*, FlMethodCall* call, gpointer) {
  const char* name = fl_method_call_get_name(call);
  g_autoptr(FlMethodResponse) response = nullptr;
  if (strcmp(name, "supported") == 0) {
#ifdef GDK_WINDOWING_X11
    bool on = OnX11();
#else
    bool on = false;
#endif
    // Wayland keeps the keyboard to the program in front.
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_bool(on)));
  } else if (strcmp(name, "register") == 0) {
#ifdef GDK_WINDOWING_X11
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(Register(fl_method_call_get_args(call))));
#else
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(fl_value_new_list()));
#endif
  } else if (strcmp(name, "selection") == 0) {
    // What the person selected in any program: the primary selection.
    gtk_clipboard_request_text(gtk_clipboard_get(GDK_SELECTION_PRIMARY), OnSelection, g_object_ref(call));
    return;
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }
  fl_method_call_respond(call, response, nullptr);
}

}  // namespace

void desktop_shortcuts_register(FlBinaryMessenger* messenger) {
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  g_channel = fl_method_channel_new(messenger, "org.neopbx.app/shortcuts", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(g_channel, MethodCall, nullptr, nullptr);
}
