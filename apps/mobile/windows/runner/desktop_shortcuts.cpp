#include "desktop_shortcuts.h"

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>

#include <cstdlib>
#include <map>
#include <memory>
#include <string>
#include <variant>
#include <vector>

namespace {

using flutter::EncodableList;
using flutter::EncodableMap;
using flutter::EncodableValue;

HWND g_window = nullptr;
std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;
// The registered ids (1, 2, ...) and the action each stands for.
std::map<int, std::string> g_actions;

const EncodableValue* Field(const EncodableMap& map, const char* name) {
  auto it = map.find(EncodableValue(name));
  return it == map.end() ? nullptr : &it->second;
}

bool Flag(const EncodableMap& map, const char* name) {
  const auto* v = Field(map, name);
  return v && std::holds_alternative<bool>(*v) && std::get<bool>(*v);
}

std::string Text(const EncodableMap& map, const char* name) {
  const auto* v = Field(map, name);
  return v && std::holds_alternative<std::string>(*v) ? std::get<std::string>(*v) : std::string();
}

// The names of lib/features/desktop/shortcuts/hotkey.dart to virtual keys.
UINT VirtualKey(const std::string& key) {
  if (key.size() == 1 && ((key[0] >= 'A' && key[0] <= 'Z') || (key[0] >= '0' && key[0] <= '9'))) {
    return static_cast<UINT>(key[0]);
  }
  if (key.size() >= 2 && key[0] == 'F') {
    int n = atoi(key.c_str() + 1);
    if (n >= 1 && n <= 24) return VK_F1 + n - 1;
  }
  static const std::map<std::string, UINT> named = {
      {"Space", VK_SPACE}, {"Enter", VK_RETURN}, {"Tab", VK_TAB},       {"Backspace", VK_BACK},
      {"Delete", VK_DELETE}, {"Insert", VK_INSERT}, {"Home", VK_HOME},  {"End", VK_END},
      {"PageUp", VK_PRIOR}, {"PageDown", VK_NEXT},  {"Up", VK_UP},      {"Down", VK_DOWN},
      {"Left", VK_LEFT},     {"Right", VK_RIGHT},
  };
  auto it = named.find(key);
  return it == named.end() ? 0 : it->second;
}

void UnregisterAll() {
  for (const auto& entry : g_actions) UnregisterHotKey(g_window, entry.first);
  g_actions.clear();
}

EncodableList Register(const EncodableList& list) {
  UnregisterAll();
  EncodableList taken;
  int next = 1;
  for (const auto& entry : list) {
    if (!std::holds_alternative<EncodableMap>(entry)) continue;
    const auto& m = std::get<EncodableMap>(entry);
    std::string id = Text(m, "id");
    UINT vk = VirtualKey(Text(m, "key"));
    UINT mods = MOD_NOREPEAT;
    if (Flag(m, "ctrl")) mods |= MOD_CONTROL;
    if (Flag(m, "alt")) mods |= MOD_ALT;
    if (Flag(m, "shift")) mods |= MOD_SHIFT;
    if (Flag(m, "meta")) mods |= MOD_WIN;
    if (vk == 0 || id.empty()) continue;
    int hotkey = next++;
    if (RegisterHotKey(g_window, hotkey, mods, vk)) {
      g_actions[hotkey] = id;
    } else {
      // Another program has it (ERROR_HOTKEY_ALREADY_REGISTERED).
      taken.push_back(EncodableValue(id));
    }
  }
  return taken;
}

}  // namespace

void RegisterDesktopShortcutsChannel(flutter::BinaryMessenger* messenger, HWND window) {
  g_window = window;
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/shortcuts", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const std::string& method = call.method_name();
    if (method == "supported") {
      result->Success(EncodableValue(true));
    } else if (method == "register") {
      const auto* list = std::get_if<EncodableList>(call.arguments());
      result->Success(EncodableValue(list ? Register(*list) : EncodableList{}));
    } else if (method == "selection") {
      // Windows keeps no selection apart from the clipboard.
      result->Success();
    } else {
      result->NotImplemented();
    }
  });
}

std::optional<LRESULT> HandleDesktopShortcutsMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == WM_HOTKEY) {
    auto it = g_actions.find(static_cast<int>(wparam));
    if (it != g_actions.end() && g_channel) {
      g_channel->InvokeMethod("onPressed", std::make_unique<EncodableValue>(it->second));
    }
    return 0;
  }
  if (message == WM_DESTROY) UnregisterAll();
  return std::nullopt;
}
