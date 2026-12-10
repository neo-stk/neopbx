#include "desktop_tray.h"

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <shellapi.h>

#include <memory>
#include <string>
#include <variant>
#include <vector>

namespace {

using flutter::EncodableList;
using flutter::EncodableMap;
using flutter::EncodableValue;

// The notification area's message to the window: WM_APP range, unused
// elsewhere (the app bar has WM_APP + 0x4E, its placing WM_APP + 0x4D).
constexpr UINT kTrayMessage = WM_APP + 0x4F;
constexpr UINT kTrayId = 1;
constexpr UINT kFirstCommand = 1;

struct Row {
  std::string id;
  std::wstring label;
  bool checked = false;
  bool enabled = true;
  bool separator = false;
};

struct State {
  HWND window = nullptr;
  bool added = false;
  HICON icon = nullptr;
  std::wstring tooltip;
  std::vector<Row> rows;
  UINT taskbar_created = 0;
};

State g_state;
std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;

std::wstring Wide(const std::string& utf8) {
  if (utf8.empty()) return std::wstring();
  int n = MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), nullptr, 0);
  std::wstring out(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), out.data(), n);
  return out;
}

const EncodableValue* Field(const EncodableMap& map, const char* name) {
  auto it = map.find(EncodableValue(name));
  return it == map.end() ? nullptr : &it->second;
}

std::string Str(const EncodableMap& map, const char* name) {
  const auto* v = Field(map, name);
  return v && std::holds_alternative<std::string>(*v) ? std::get<std::string>(*v) : std::string();
}

bool Bool(const EncodableMap& map, const char* name, bool fallback) {
  const auto* v = Field(map, name);
  return v && std::holds_alternative<bool>(*v) ? std::get<bool>(*v) : fallback;
}

NOTIFYICONDATAW Data() {
  NOTIFYICONDATAW nid{};
  nid.cbSize = sizeof(nid);
  nid.hWnd = g_state.window;
  nid.uID = kTrayId;
  return nid;
}

bool Apply() {
  NOTIFYICONDATAW nid = Data();
  nid.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP;
  nid.uCallbackMessage = kTrayMessage;
  nid.hIcon = g_state.icon;
  wcsncpy_s(nid.szTip, g_state.tooltip.c_str(), _TRUNCATE);
  if (g_state.added) return Shell_NotifyIconW(NIM_MODIFY, &nid) != FALSE;
  if (!Shell_NotifyIconW(NIM_ADD, &nid)) return false;
  nid.uVersion = NOTIFYICON_VERSION_4;
  Shell_NotifyIconW(NIM_SETVERSION, &nid);
  g_state.added = true;
  return true;
}

void Remove() {
  if (g_state.added) {
    NOTIFYICONDATAW nid = Data();
    Shell_NotifyIconW(NIM_DELETE, &nid);
    g_state.added = false;
  }
  if (g_state.icon != nullptr) {
    DestroyIcon(g_state.icon);
    g_state.icon = nullptr;
  }
}

// PNG bytes to an icon: Windows reads PNG inside icon resources.
HICON IconFromPng(const std::vector<uint8_t>& png, int size) {
  if (png.empty()) return nullptr;
  int px = GetSystemMetrics(SM_CXSMICON);
  return CreateIconFromResourceEx(const_cast<PBYTE>(png.data()), static_cast<DWORD>(png.size()), TRUE,
                                  0x00030000, px > 0 ? px : size, px > 0 ? px : size, LR_DEFAULTCOLOR);
}

bool Set(const EncodableMap& args) {
  const auto* png = Field(args, "png");
  const auto* size = Field(args, "size");
  if (png && std::holds_alternative<std::vector<uint8_t>>(*png)) {
    HICON icon = IconFromPng(std::get<std::vector<uint8_t>>(*png),
                             size && std::holds_alternative<int32_t>(*size) ? std::get<int32_t>(*size) : 32);
    if (icon != nullptr) {
      if (g_state.icon != nullptr) DestroyIcon(g_state.icon);
      g_state.icon = icon;
    }
  }
  g_state.tooltip = Wide(Str(args, "tooltip"));
  g_state.rows.clear();
  const auto* menu = Field(args, "menu");
  if (menu && std::holds_alternative<EncodableList>(*menu)) {
    for (const auto& entry : std::get<EncodableList>(*menu)) {
      if (!std::holds_alternative<EncodableMap>(entry)) continue;
      const auto& m = std::get<EncodableMap>(entry);
      Row row;
      row.id = Str(m, "id");
      row.separator = Bool(m, "separator", false);
      std::wstring label = Wide(Str(m, "label"));
      std::string keys = Str(m, "keys");
      // A menu reads "&" as the access key; a name's own is doubled.
      std::wstring escaped;
      for (wchar_t c : label) {
        if (c == L'&') escaped += L'&';
        escaped += c;
      }
      if (!keys.empty()) escaped += L"\t" + Wide(keys);
      row.label = escaped;
      row.checked = Bool(m, "checked", false);
      row.enabled = Bool(m, "enabled", true);
      g_state.rows.push_back(std::move(row));
    }
  }
  return Apply();
}

void ShowMenu(int x, int y) {
  HMENU menu = CreatePopupMenu();
  for (size_t i = 0; i < g_state.rows.size(); i++) {
    const Row& r = g_state.rows[i];
    if (r.separator) {
      AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
      continue;
    }
    UINT flags = MF_STRING | (r.checked ? MF_CHECKED : MF_UNCHECKED) | (r.enabled ? MF_ENABLED : MF_GRAYED);
    AppendMenuW(menu, flags, kFirstCommand + i, r.label.c_str());
  }
  // The menu closes when the person clicks elsewhere only while the window
  // is in front.
  SetForegroundWindow(g_state.window);
  UINT align = GetSystemMetrics(SM_MENUDROPALIGNMENT) ? TPM_RIGHTALIGN : TPM_LEFTALIGN;
  UINT command = TrackPopupMenu(menu, align | TPM_BOTTOMALIGN | TPM_RIGHTBUTTON | TPM_RETURNCMD | TPM_NONOTIFY,
                                x, y, 0, g_state.window, nullptr);
  PostMessage(g_state.window, WM_NULL, 0, 0);
  DestroyMenu(menu);
  if (command >= kFirstCommand && command - kFirstCommand < g_state.rows.size() && g_channel) {
    g_channel->InvokeMethod("onMenu",
                            std::make_unique<EncodableValue>(g_state.rows[command - kFirstCommand].id));
  }
}

}  // namespace

void RegisterDesktopTrayChannel(flutter::BinaryMessenger* messenger, HWND window) {
  g_state.window = window;
  g_state.taskbar_created = RegisterWindowMessageW(L"TaskbarCreated");
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/tray", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const std::string& method = call.method_name();
    if (method == "set") {
      const auto* args = std::get_if<EncodableMap>(call.arguments());
      result->Success(EncodableValue(args != nullptr && Set(*args)));
    } else if (method == "remove") {
      Remove();
      result->Success();
    } else {
      result->NotImplemented();
    }
  });
}

std::optional<LRESULT> HandleDesktopTrayMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == kTrayMessage) {
    // NOTIFYICON_VERSION_4: the event in the low word, the point in wparam.
    switch (LOWORD(lparam)) {
      case NIN_SELECT:
      case NIN_KEYSELECT:
        if (g_channel) g_channel->InvokeMethod("onActivate", nullptr);
        break;
      case WM_CONTEXTMENU:
        ShowMenu(static_cast<short>(LOWORD(wparam)), static_cast<short>(HIWORD(wparam)));
        break;
    }
    return 0;
  }
  if (g_state.taskbar_created != 0 && message == g_state.taskbar_created && g_state.added) {
    // Explorer restarted: the icon has to be added again.
    g_state.added = false;
    Apply();
    return 0;
  }
  if (message == WM_DESTROY) Remove();
  return std::nullopt;
}
