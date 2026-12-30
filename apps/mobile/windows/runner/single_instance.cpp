#include "single_instance.h"

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>

#include <cctype>
#include <memory>
#include <optional>

#include "desktop_window.h"

namespace {

using flutter::EncodableList;
using flutter::EncodableMap;
using flutter::EncodableValue;

// "NP": marks the WM_COPYDATA of a second NeoPBX start.
constexpr ULONG_PTR kCopyDataTag = 0x4E50;
constexpr wchar_t kMutexName[] = L"Local\\org.neopbx.app";
// Stands while the new version is installed (neopbx-server/cmd/neopbx-fax-printer/update_windows.go).
constexpr wchar_t kUpdateName[] = L"Local\\org.neopbx.app.update";
constexpr wchar_t kWindowClass[] = L"FLUTTER_RUNNER_WIN32_WINDOW";
constexpr wchar_t kWindowTitle[] = L"NeoPBX";

// What the running app answers a second start.
constexpr LRESULT kTaken = 1;
constexpr LRESULT kClosing = 2;
// How long a start waits for an app that closes, and how often it asks.
constexpr ULONGLONG kWaitMs = 30000;
constexpr DWORD kAgainMs = 100;

std::vector<std::string> g_start_arguments;
std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;
// Links that came before Dart asked for the start's ("start"): Dart listens
// from then on.
std::vector<std::string> g_pending;
bool g_dart_listens = false;
HANDLE g_mutex = nullptr;

EncodableList Links(const std::vector<std::string>& arguments) {
  EncodableList out;
  for (const auto& a : arguments) {
    // The uninstaller's --quit goes to Dart as is (#2351)
    if (a == "--quit") {
      out.push_back(EncodableValue(a));
      continue;
    }
    // Switches (--hidden, the tool's flags) are no links.
    if (a.rfind("--", 0) == 0 || a.empty()) continue;
    out.push_back(EncodableValue(a));
  }
  return out;
}

std::string Utf8(const std::wstring& wide) {
  if (wide.empty()) return std::string();
  int size = WideCharToMultiByte(CP_UTF8, 0, wide.data(),
                                 static_cast<int>(wide.size()), nullptr, 0,
                                 nullptr, nullptr);
  std::string out(size, '\0');
  WideCharToMultiByte(CP_UTF8, 0, wide.data(), static_cast<int>(wide.size()),
                      out.data(), size, nullptr, nullptr);
  return out;
}

std::wstring Wide(const std::string& utf8) {
  if (utf8.empty()) return std::wstring();
  int size = MultiByteToWideChar(CP_UTF8, 0, utf8.data(),
                                 static_cast<int>(utf8.size()), nullptr, 0);
  std::wstring out(size, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()),
                      out.data(), size);
  return out;
}

void Deliver(const std::vector<std::string>& arguments) {
  EncodableList links = Links(arguments);
  if (links.empty()) return;
  if (!g_channel || !g_dart_listens) {
    for (const auto& l : links) g_pending.push_back(std::get<std::string>(l));
    return;
  }
  g_channel->InvokeMethod("onLinks",
                          std::make_unique<EncodableValue>(std::move(links)));
}

// The app has ended for its update: a start would keep the program in use, and
// the installer starts the app.
bool UpdateUnderWay() {
  HANDLE update = OpenEventW(SYNCHRONIZE, FALSE, kUpdateName);
  if (!update) return GetLastError() == ERROR_ACCESS_DENIED;
  CloseHandle(update);
  return true;
}

}  // namespace

bool ForwardToRunningInstance(const std::vector<std::string>& arguments) {
  // Arguments as UTF-16, each ended by a NUL.
  std::wstring payload;
  for (const auto& a : arguments) {
    payload += Wide(a);
    payload.push_back(L'\0');
  }
  COPYDATASTRUCT data{};
  data.dwData = kCopyDataTag;
  data.cbData = static_cast<DWORD>(payload.size() * sizeof(wchar_t));
  data.lpData = payload.data();
  const ULONGLONG until = GetTickCount64() + kWaitMs;
  while (true) {
    // The name is free once the process that holds it has ended.
    g_mutex = CreateMutexW(nullptr, FALSE, kMutexName);
    if (GetLastError() != ERROR_ALREADY_EXISTS) return UpdateUnderWay();
    HWND running = FindWindowW(kWindowClass, kWindowTitle);
    if (running) {
      DWORD pid = 0;
      GetWindowThreadProcessId(running, &pid);
      // The running app may come to the front: this start is what the person
      // just did.
      AllowSetForegroundWindow(pid);
      DWORD_PTR answer = 0;
      if (SendMessageTimeoutW(running, WM_COPYDATA, 0, reinterpret_cast<LPARAM>(&data), SMTO_ABORTIFHUNG, 5000,
                              &answer) &&
          answer != kClosing) {
        return true;
      }
      // The uninstaller's --quit: the app closes already
      if (answer == kClosing && QuitRequested(arguments)) return true;
    }
    // It closes, it ended as it was asked, or the first start still makes its
    // window: ask again. The name must not stay held by a start that waits.
    if (GetTickCount64() > until) return running != nullptr;
    if (g_mutex) CloseHandle(g_mutex);
    g_mutex = nullptr;
    Sleep(kAgainMs);
  }
}

void SetStartArguments(const std::vector<std::string>& arguments) {
  g_start_arguments = arguments;
}

// --server=https://... : the phone system to set up on the first start.
std::string StartServer() {
  const std::string prefix = "--server=";
  for (const auto& a : g_start_arguments) {
    if (a.rfind(prefix, 0) == 0) return a.substr(prefix.size());
  }
  return std::string();
}

bool QuitRequested(const std::vector<std::string>& arguments) {
  for (const auto& a : arguments) {
    if (a == "--quit") return true;
  }
  return false;
}

// A click on a notification (desktop_messages.h), or a link that looks like one.
bool IsMessageLink(const std::vector<std::string>& arguments) {
  const std::string prefix = "neopbx://message";
  for (const auto& a : arguments) {
    std::string lower(a.substr(0, prefix.size()));
    for (auto& c : lower) c = static_cast<char>(tolower(static_cast<unsigned char>(c)));
    if (lower == prefix) return true;
  }
  return false;
}

bool StartedByPrint() {
  for (const auto& a : g_start_arguments) {
    std::string lower(a);
    for (auto& c : lower) c = static_cast<char>(tolower(static_cast<unsigned char>(c)));
    if (lower == "neopbx-fax://printouts" || lower == "neopbx-fax://printouts/") return true;
  }
  return false;
}

bool StartedHidden() {
  for (const auto& a : g_start_arguments) {
    if (a == "--hidden") return true;
  }
  // Started by a print: the fax window shows it, the app stays in the tray (#2023)
  return StartedByPrint();
}

bool StartedBehind() {
  for (const auto& a : g_start_arguments) {
    if (a == "--behind") return true;
  }
  return false;
}

void RegisterDesktopLinksChannel(flutter::BinaryMessenger* messenger) {
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/desktop_links",
      &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler(
      [](const flutter::MethodCall<EncodableValue>& call,
         std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
        if (call.method_name() == "start") {
          EncodableList links = Links(g_start_arguments);
          for (const auto& l : g_pending) links.push_back(EncodableValue(l));
          g_pending.clear();
          g_dart_listens = true;
          result->Success(EncodableValue(EncodableMap{
              {EncodableValue("links"), EncodableValue(std::move(links))},
              {EncodableValue("hidden"), EncodableValue(StartedHidden())},
              {EncodableValue("server"), EncodableValue(StartServer())},
          }));
          return;
        }
        result->NotImplemented();
      });
}

LRESULT HandleSecondStart(HWND window, LPARAM lparam) {
  auto* data = reinterpret_cast<COPYDATASTRUCT*>(lparam);
  if (!data || data->dwData != kCopyDataTag) return 0;
  // Nothing of it is taken: the new start keeps its links and asks again. While
  // the app closes for an update it ends, or its program would stay in use; the
  // installer starts the app
  switch (DesktopWindowClosing()) {
    case DesktopClosing::kYes:
      return kClosing;
    case DesktopClosing::kForUpdate:
      return kTaken;
    case DesktopClosing::kNo:
      break;
  }
  const wchar_t* text = static_cast<const wchar_t*>(data->lpData);
  size_t count = data->cbData / sizeof(wchar_t);
  std::vector<std::string> arguments;
  std::wstring current;
  for (size_t i = 0; i < count; i++) {
    if (text[i] == L'\0') {
      arguments.push_back(Utf8(current));
      current.clear();
    } else {
      current.push_back(text[i]);
    }
  }
  // The person started the app again: show it. The uninstaller's --quit
  // shows nothing (#2351). A notification's link does so only once Dart knows
  // that the app made it.
  if (!QuitRequested(arguments) && !IsMessageLink(arguments)) {
    if (IsIconic(window)) ShowWindow(window, SW_RESTORE);
    ShowWindow(window, SW_SHOW);
    SetForegroundWindow(window);
  }
  Deliver(arguments);
  return kTaken;
}
