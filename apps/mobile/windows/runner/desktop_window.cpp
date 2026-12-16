#include "desktop_window.h"

#include "../../native/close_flow.h"
#include "win32_window.h"

#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <flutter/method_channel.h>
#include <flutter/method_result_functions.h>
#include <flutter/standard_method_codec.h>
#include <flutter_windows.h>
#include <shellapi.h>
#include <shobjidl.h>

#include <algorithm>
#include <memory>
#include <string>
#include <variant>
#include <vector>

namespace {

using flutter::EncodableMap;
using flutter::EncodableValue;

// The message the shell sends the app bar: WM_APP range, unused elsewhere.
constexpr UINT kAppBarMessage = WM_APP + 0x4E;
// Places the strip again once a shown window is up.
constexpr UINT kPlaceMessage = WM_APP + 0x4D;
// Closes the window if the app has not answered "beforeQuit" in time.
constexpr UINT_PTR kQuitTimer = 0x4E51;

struct State {
  HWND window = nullptr;
  bool registered = false;
  bool right = true;
  int width = 76;    // logical pixels
  int reserve = 76;  // logical pixels
  LONG_PTR style = 0;
  LONG_PTR ex_style = 0;
  // The tray is there: closing the window hides it instead.
  bool close_to_tray = false;
  // Closing without the tray: the app writes its log first (close_flow.h).
  CloseFlow close;
  // Hidden while docked: the edge is given back until it shows again.
  bool hidden_docked = false;
  // The small incoming-call window over other programs.
  bool popup = false;
};

State g_state;
std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;

int Scale(int logical) {
  UINT dpi = GetDpiForWindow(g_state.window);
  return MulDiv(logical, dpi == 0 ? 96 : dpi, 96);
}

APPBARDATA Data() {
  APPBARDATA abd{};
  abd.cbSize = sizeof(abd);
  abd.hWnd = g_state.window;
  abd.uCallbackMessage = kAppBarMessage;
  return abd;
}

// Asks the shell for the strip's place at the edge, keeps it, and puts the
// window there as wide as asked.
void Place() {
  HWND hwnd = g_state.window;
  HMONITOR monitor = MonitorFromWindow(hwnd, MONITOR_DEFAULTTOPRIMARY);
  MONITORINFO info{};
  info.cbSize = sizeof(info);
  GetMonitorInfo(monitor, &info);
  RECT screen = info.rcMonitor;

  APPBARDATA abd = Data();
  abd.uEdge = g_state.right ? ABE_RIGHT : ABE_LEFT;
  abd.rc = screen;
  int reserve = Scale(g_state.reserve);
  if (g_state.right) {
    abd.rc.left = screen.right - reserve;
  } else {
    abd.rc.right = screen.left + reserve;
  }
  SHAppBarMessage(ABM_QUERYPOS, &abd);
  // The shell may have moved the edge in (another app bar, the taskbar).
  if (g_state.right) {
    abd.rc.left = abd.rc.right - reserve;
  } else {
    abd.rc.right = abd.rc.left + reserve;
  }
  SHAppBarMessage(ABM_SETPOS, &abd);

  int width = Scale(g_state.width);
  int left = g_state.right ? abd.rc.right - width : abd.rc.left;
  SetWindowPos(hwnd, HWND_TOPMOST, left, abd.rc.top, width, abd.rc.bottom - abd.rc.top,
               SWP_NOACTIVATE | SWP_FRAMECHANGED | SWP_SHOWWINDOW);
}

void Dock(bool right, int width, int reserve, bool focus) {
  HWND hwnd = g_state.window;
  if (g_state.style == 0) {
    // The window's own frame, kept for undocking.
    g_state.style = GetWindowLongPtr(hwnd, GWL_STYLE);
    g_state.ex_style = GetWindowLongPtr(hwnd, GWL_EXSTYLE);
  }
  // No frame: the strip and the column draw their own edge.
  SetWindowLongPtr(hwnd, GWL_STYLE, (g_state.style & ~WS_OVERLAPPEDWINDOW) | WS_POPUP);
  g_state.popup = false;
  g_state.hidden_docked = false;
  if (!g_state.registered) {
    APPBARDATA abd = Data();
    g_state.registered = SHAppBarMessage(ABM_NEW, &abd) != FALSE;
  }
  g_state.right = right;
  g_state.width = width;
  g_state.reserve = reserve;
  Place();
  if (focus) SetForegroundWindow(hwnd);
}

void Undock() {
  HWND hwnd = g_state.window;
  if (g_state.registered) {
    APPBARDATA abd = Data();
    SHAppBarMessage(ABM_REMOVE, &abd);
    g_state.registered = false;
  }
  if (g_state.style != 0) {
    SetWindowLongPtr(hwnd, GWL_STYLE, g_state.style);
    SetWindowLongPtr(hwnd, GWL_EXSTYLE, g_state.ex_style);
    g_state.style = 0;
  }
  g_state.hidden_docked = false;
  g_state.popup = false;
  SetWindowPos(hwnd, HWND_NOTOPMOST, 0, 0, 0, 0,
               SWP_NOMOVE | SWP_NOSIZE | SWP_FRAMECHANGED | SWP_NOACTIVATE);
}

// The smallest the window may be made while it is a window (logical).
constexpr int kMinWidth = 416;
constexpr int kMinHeight = 480;

EncodableValue RectList(const RECT& r) {
  return EncodableValue(flutter::EncodableList{EncodableValue(static_cast<int32_t>(r.left)),
                                               EncodableValue(static_cast<int32_t>(r.top)),
                                               EncodableValue(static_cast<int32_t>(r.right)),
                                               EncodableValue(static_cast<int32_t>(r.bottom))});
}

BOOL CALLBACK AddScreen(HMONITOR monitor, HDC, LPRECT, LPARAM data) {
  auto* list = reinterpret_cast<flutter::EncodableList*>(data);
  MONITORINFO info{};
  info.cbSize = sizeof(info);
  if (!GetMonitorInfo(monitor, &info)) return TRUE;
  UINT dpi = FlutterDesktopGetDpiForMonitor(monitor);
  list->push_back(EncodableValue(EncodableMap{
      {EncodableValue("bounds"), RectList(info.rcMonitor)},
      {EncodableValue("work"), RectList(info.rcWork)},
      {EncodableValue("scale"), EncodableValue((dpi == 0 ? 96 : dpi) / 96.0)},
      {EncodableValue("primary"), EncodableValue((info.dwFlags & MONITORINFOF_PRIMARY) != 0)},
  }));
  return TRUE;
}

// The screens in the virtual screen's pixels, with their scaling.
EncodableValue Screens() {
  flutter::EncodableList list;
  EnumDisplayMonitors(nullptr, nullptr, AddScreen, reinterpret_cast<LPARAM>(&list));
  return EncodableValue(list);
}

int IntArg(const EncodableMap* args, const char* name, int fallback);

// Moves the window onto the target's screen first and sizes it after, so a
// change of scaling between screens (WM_DPICHANGED) does not scale the size
// that was already worked out for the new screen.
void SetFrame(int left, int top, int right, int bottom) {
  HWND hwnd = g_state.window;
  SetWindowPos(hwnd, nullptr, left, top, 0, 0, SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
  SetWindowPos(hwnd, nullptr, left, top, right - left, bottom - top, SWP_NOZORDER | SWP_NOACTIVATE);
}

// The incoming-call window: [width] by [height] logical pixels at the lower
// corner of the screen on the strip's side, on top, not taking the keyboard.
void Popup(int width, int height) {
  HWND hwnd = g_state.window;
  if (g_state.registered) {
    APPBARDATA abd = Data();
    SHAppBarMessage(ABM_REMOVE, &abd);
    g_state.registered = false;
    g_state.hidden_docked = true;
  }
  if (g_state.style == 0) {
    g_state.style = GetWindowLongPtr(hwnd, GWL_STYLE);
    g_state.ex_style = GetWindowLongPtr(hwnd, GWL_EXSTYLE);
  }
  SetWindowLongPtr(hwnd, GWL_STYLE, (g_state.style & ~WS_OVERLAPPEDWINDOW) | WS_POPUP);
  g_state.popup = true;
  if (IsIconic(hwnd)) ShowWindow(hwnd, SW_SHOWNOACTIVATE);
  MONITORINFO info{};
  info.cbSize = sizeof(info);
  GetMonitorInfo(MonitorFromWindow(hwnd, MONITOR_DEFAULTTOPRIMARY), &info);
  RECT work = info.rcWork;
  int w = Scale(width), h = Scale(height), margin = Scale(8);
  int x = g_state.right ? work.right - w - margin : work.left + margin;
  SetWindowPos(hwnd, HWND_TOPMOST, x, work.bottom - h - margin, w, h,
               SWP_NOACTIVATE | SWP_SHOWWINDOW | SWP_FRAMECHANGED);
}

// The count on the taskbar button: an overlay icon the app drew.
HICON g_badge = nullptr;

std::wstring WideOf(const std::string& utf8) {
  if (utf8.empty()) return std::wstring();
  int n = MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), nullptr, 0);
  std::wstring out(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), out.data(), n);
  return out;
}

void SetBadge(const std::vector<uint8_t>* png, const std::string& description) {
  ITaskbarList3* taskbar = nullptr;
  if (FAILED(CoCreateInstance(CLSID_TaskbarList, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(&taskbar)))) return;
  if (SUCCEEDED(taskbar->HrInit())) {
    HICON icon = nullptr;
    if (png != nullptr && !png->empty()) {
      icon = CreateIconFromResourceEx(const_cast<PBYTE>(png->data()), static_cast<DWORD>(png->size()), TRUE,
                                      0x00030000, 16, 16, LR_DEFAULTCOLOR);
    }
    std::wstring text = WideOf(description);
    taskbar->SetOverlayIcon(g_state.window, icon, icon != nullptr ? text.c_str() : nullptr);
    if (g_badge != nullptr) DestroyIcon(g_badge);
    g_badge = icon;
  }
  taskbar->Release();
}

const EncodableValue* Arg(const EncodableMap* args, const char* name) {
  if (args == nullptr) return nullptr;
  auto it = args->find(EncodableValue(name));
  return it == args->end() ? nullptr : &it->second;
}

int IntArg(const EncodableMap* args, const char* name, int fallback) {
  const auto* v = Arg(args, name);
  if (v == nullptr) return fallback;
  if (std::holds_alternative<int32_t>(*v)) return std::get<int32_t>(*v);
  if (std::holds_alternative<int64_t>(*v)) return static_cast<int>(std::get<int64_t>(*v));
  if (std::holds_alternative<double>(*v)) return static_cast<int>(std::get<double>(*v));
  return fallback;
}

// The fax window (lib/features/desktop/fax_printer/fax_popup.dart) keeps its
// engine between printouts: closing only hides it, and the next printout
// shows it again. Its engine goes with the main window.
class FaxWindow : public Win32Window {
 public:
  void Present() {
    HWND window = GetHandle();
    SetWindowPos(window, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW);
    SetForegroundWindow(window);
    SetFocus(controller_->view()->GetNativeWindow());
  }

  bool Open(int width, int height) {
    if (!Create(L"NeoPBX Fax", Point(0, 0), Size(width, height))) return false;
    HWND window = GetHandle();
    MONITORINFO monitor{};
    monitor.cbSize = sizeof(monitor);
    GetMonitorInfo(MonitorFromWindow(g_state.window, MONITOR_DEFAULTTOPRIMARY), &monitor);
    RECT work = monitor.rcWork;
    RECT frame = {0, 0, Scale(width), Scale(height)};
    AdjustWindowRectExForDpi(&frame, WS_OVERLAPPEDWINDOW, FALSE, 0, GetDpiForWindow(g_state.window));
    const LONG frame_width = (std::min)(frame.right - frame.left, work.right - work.left);
    const LONG frame_height = (std::min)(frame.bottom - frame.top, work.bottom - work.top);
    SetWindowPos(window, HWND_TOPMOST, (work.left + work.right - frame_width) / 2,
                 (work.top + work.bottom - frame_height) / 2, frame_width, frame_height, 0);
    const RECT area = GetClientArea();
    flutter::DartProject project(L"data");
    controller_ = std::make_unique<flutter::FlutterViewController>(area.right, area.bottom, project);
    if (!controller_->engine() || !controller_->view()) return false;
    SetChildContent(controller_->view()->GetNativeWindow());
    controller_->engine()->SetNextFrameCallback([this]() {
      if (shown_) Present();
    });
    controller_->ForceRedraw();
    return true;
  }

 protected:
  LRESULT MessageHandler(HWND window, UINT message, WPARAM wparam, LPARAM lparam) noexcept override {
    if (message == WM_CLOSE) {
      g_channel->InvokeMethod("onFaxClose", nullptr);
      return 0;
    }
    if (message == WM_GETMINMAXINFO) {
      auto* limits = reinterpret_cast<MINMAXINFO*>(lparam);
      limits->ptMinTrackSize = {Scale(320), Scale(440)};
      return 0;
    }
    if (controller_) {
      auto handled = controller_->HandleTopLevelWindowProc(window, message, wparam, lparam);
      if (handled) return *handled;
    }
    return Win32Window::MessageHandler(window, message, wparam, lparam);
  }

 private:
  std::unique_ptr<flutter::FlutterViewController> controller_;

 public:
  // Whether the app wants the window on screen; the first frame shows it.
  bool shown_ = true;
};

std::unique_ptr<FaxWindow> fax_window;

}  // namespace

void CloseDesktopFaxWindow() { fax_window.reset(); }

void RegisterDesktopWindowChannel(flutter::BinaryMessenger* messenger, HWND window) {
  g_state.window = window;
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/desktop_window", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const auto* args = std::get_if<EncodableMap>(call.arguments());
    const std::string& method = call.method_name();
    if (method == "capabilities") {
      result->Success(EncodableValue(EncodableMap{{EncodableValue("mode"), EncodableValue("appBar")}}));
    } else if (method == "dock") {
      const auto* edge = Arg(args, "edge");
      const auto* width = Arg(args, "width");
      const auto* reserve = Arg(args, "reserve");
      const auto* focus = Arg(args, "focus");
      bool right = !(edge && std::holds_alternative<std::string>(*edge) && std::get<std::string>(*edge) == "left");
      int w = width && std::holds_alternative<int32_t>(*width) ? std::get<int32_t>(*width) : 76;
      int r = reserve && std::holds_alternative<int32_t>(*reserve) ? std::get<int32_t>(*reserve) : 76;
      bool f = focus && std::holds_alternative<bool>(*focus) && std::get<bool>(*focus);
      Dock(right, w, r, f);
      result->Success();
    } else if (method == "state") {
      // What the system made of the window, for the tests: whether the
      // shell keeps the edge (the work area of the primary screen shrinks),
      // and whether it is on top.
      RECT work{};
      SystemParametersInfo(SPI_GETWORKAREA, 0, &work, 0);
      RECT rect{};
      GetWindowRect(g_state.window, &rect);
      auto list = [](const RECT& r) {
        return EncodableValue(flutter::EncodableList{EncodableValue(static_cast<int32_t>(r.left)),
                                                     EncodableValue(static_cast<int32_t>(r.top)),
                                                     EncodableValue(static_cast<int32_t>(r.right)),
                                                     EncodableValue(static_cast<int32_t>(r.bottom))});
      };
      result->Success(EncodableValue(EncodableMap{
          {EncodableValue("appBar"), EncodableValue(g_state.registered)},
          {EncodableValue("topmost"),
           EncodableValue((GetWindowLongPtr(g_state.window, GWL_EXSTYLE) & WS_EX_TOPMOST) != 0)},
          {EncodableValue("workArea"), list(work)},
          {EncodableValue("window"), list(rect)},
      }));
    } else if (method == "undock") {
      Undock();
      result->Success();
    } else if (method == "faxPopup") {
      if (fax_window) {
        fax_window->shown_ = true;
        fax_window->Present();
        result->Success();
        return;
      }
      fax_window = std::make_unique<FaxWindow>();
      if (!fax_window->Open(IntArg(args, "width", 392), IntArg(args, "height", 720))) {
        fax_window.reset();
        result->Error("fax_window", "Could not open the fax window");
        return;
      }
      result->Success();
    } else if (method == "closeFaxPopup") {
      if (fax_window) {
        fax_window->shown_ = false;
        ShowWindow(fax_window->GetHandle(), SW_HIDE);
      }
      result->Success();
    } else if (method == "popup") {
      const auto* width = Arg(args, "width");
      const auto* height = Arg(args, "height");
      Popup(width && std::holds_alternative<int32_t>(*width) ? std::get<int32_t>(*width) : 360,
            height && std::holds_alternative<int32_t>(*height) ? std::get<int32_t>(*height) : 104);
      result->Success();
    } else if (method == "visible") {
      HWND hwnd = g_state.window;
      result->Success(EncodableValue(IsWindowVisible(hwnd) != FALSE && IsIconic(hwnd) == FALSE));
    } else if (method == "show") {
      HWND hwnd = g_state.window;
      if (fax_window) {
        SetWindowPos(fax_window->GetHandle(), HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
      }
      // From the incoming-call window back to the strip: the dock that
      // follows takes the edge again.
      g_state.popup = false;
      if (IsIconic(hwnd)) ShowWindow(hwnd, SW_RESTORE);
      ShowWindow(hwnd, SW_SHOW);
      SetForegroundWindow(hwnd);
      result->Success();
    } else if (method == "hide") {
      g_state.popup = false;
      ShowWindow(g_state.window, SW_HIDE);
      result->Success();
    } else if (method == "closeToTray") {
      const auto* on = std::get_if<bool>(call.arguments());
      g_state.close_to_tray = on != nullptr && *on;
      result->Success();
    } else if (method == "quit") {
      g_state.close_to_tray = false;
      g_state.close.OnQuit();
      result->Success();
      // Through WM_DESTROY, which gives the edge back and ends the loop.
      PostMessage(g_state.window, WM_CLOSE, 0, 0);
    } else if (method == "keepAwake") {
      // While a call rings or runs the computer does not go to sleep.
      const auto* on = std::get_if<bool>(call.arguments());
      SetThreadExecutionState(on != nullptr && *on ? (ES_CONTINUOUS | ES_SYSTEM_REQUIRED) : ES_CONTINUOUS);
      result->Success();
    } else if (method == "badge") {
      const auto* png = Arg(args, "png");
      const auto* description = Arg(args, "description");
      SetBadge(png && std::holds_alternative<std::vector<uint8_t>>(*png) ? &std::get<std::vector<uint8_t>>(*png)
                                                                         : nullptr,
               description && std::holds_alternative<std::string>(*description)
                   ? std::get<std::string>(*description)
                   : std::string());
      result->Success();
    } else if (method == "flash" || method == "stopFlash") {
      // A ringing call flashes the taskbar button until the person looks.
      FLASHWINFO info{};
      info.cbSize = sizeof(info);
      info.hwnd = g_state.window;
      info.dwFlags = method == "flash" ? (FLASHW_ALL | FLASHW_TIMERNOFG) : FLASHW_STOP;
      FlashWindowEx(&info);
      result->Success();
    } else if (method == "screens") {
      result->Success(Screens());
    } else if (method == "pointer") {
      POINT p{};
      GetCursorPos(&p);
      result->Success(EncodableValue(flutter::EncodableList{EncodableValue(static_cast<int32_t>(p.x)),
                                                            EncodableValue(static_cast<int32_t>(p.y))}));
    } else if (method == "frame") {
      RECT rect{};
      GetWindowRect(g_state.window, &rect);
      result->Success(RectList(rect));
    } else if (method == "setFrame") {
      int left = IntArg(args, "left", 0), top = IntArg(args, "top", 0);
      SetFrame(left, top, IntArg(args, "right", left + Scale(kMinWidth)),
               IntArg(args, "bottom", top + Scale(kMinHeight)));
      result->Success();
    } else {
      result->NotImplemented();
    }
  });
}

std::optional<LRESULT> HandleDesktopCloseToTray(HWND window, UINT message) {
  if (message != WM_CLOSE || !g_state.close_to_tray) return std::nullopt;
  // The app keeps running in the tray or quits as the person's setting
  // says (lib/features/desktop/tray/tray_providers.dart). Without an
  // answer the window hides, so a close never ends a call by accident.
  HWND hwnd = window;
  auto hide = [hwnd]() { ShowWindow(hwnd, SW_HIDE); };
  g_channel->InvokeMethod(
      "onClose", nullptr,
      std::make_unique<flutter::MethodResultFunctions<EncodableValue>>(
          nullptr,
          [hide](const std::string&, const std::string&, const EncodableValue*) { hide(); },
          [hide]() { hide(); }));
  return 0;
}

std::optional<LRESULT> HandleDesktopWindowMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == kAppBarMessage && g_state.registered) {
    switch (wparam) {
      case ABN_POSCHANGED:
        Place();
        break;
      case ABN_FULLSCREENAPP:
        // A full-screen app (a presentation, a video) goes over the strip.
        SetWindowPos(window, lparam ? HWND_BOTTOM : HWND_TOPMOST, 0, 0, 0, 0,
                     SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
        break;
    }
    return 0;
  }
  if (auto handled = HandleDesktopCloseToTray(window, message)) return *handled;
  if (message == WM_CLOSE) {
    // Without the tray a close quits: the app first writes what its log
    // still holds (lib/core/platform/desktop_window.dart), at most 1.5 s.
    // A second close while it writes waits for the same answer.
    switch (g_state.close.OnRequest()) {
      case CloseStep::kWait:
        return 0;
      case CloseStep::kClose:
        return std::nullopt;
      case CloseStep::kAskApp:
        break;
    }
    HWND hwnd = window;
    auto close = [hwnd]() {
      if (g_state.close.OnWritten()) PostMessage(hwnd, WM_CLOSE, 0, 0);
    };
    SetTimer(window, kQuitTimer, 1500, nullptr);
    g_channel->InvokeMethod(
        "beforeQuit", nullptr,
        std::make_unique<flutter::MethodResultFunctions<EncodableValue>>(
            [close](const EncodableValue*) { close(); },
            [close](const std::string&, const std::string&, const EncodableValue*) { close(); },
            [close]() { close(); }));
    return 0;
  }
  if (message == WM_TIMER && wparam == kQuitTimer) {
    KillTimer(window, kQuitTimer);
    if (g_state.close.OnWritten()) PostMessage(window, WM_CLOSE, 0, 0);
    return 0;
  }
  if (message == WM_SHOWWINDOW && lparam == 0) {
    // Hidden, the strip gives its edge back; shown again, it takes it.
    if (!wparam && g_state.registered) {
      APPBARDATA abd = Data();
      SHAppBarMessage(ABM_REMOVE, &abd);
      g_state.registered = false;
      g_state.hidden_docked = true;
    } else if (wparam && g_state.hidden_docked && !g_state.popup && !g_state.registered) {
      APPBARDATA abd = Data();
      g_state.registered = SHAppBarMessage(ABM_NEW, &abd) != FALSE;
      g_state.hidden_docked = false;
      if (g_state.registered) PostMessage(window, kPlaceMessage, 0, 0);
    }
  }
  if (message == kPlaceMessage) {
    if (g_state.registered) Place();
    return 0;
  }
  if (message == WM_DESTROY && g_state.registered) {
    APPBARDATA abd = Data();
    SHAppBarMessage(ABM_REMOVE, &abd);
    g_state.registered = false;
  }
  if (message == WM_ACTIVATE && g_state.registered) {
    APPBARDATA abd = Data();
    SHAppBarMessage(ABM_ACTIVATE, &abd);
  }
  if (message == WM_GETMINMAXINFO && !g_state.registered && !g_state.popup && g_state.window != nullptr) {
    // A window keeps room for the strip and its content; docked, the strip
    // alone is the window.
    auto* info = reinterpret_cast<MINMAXINFO*>(lparam);
    info->ptMinTrackSize.x = Scale(kMinWidth);
    info->ptMinTrackSize.y = Scale(kMinHeight);
    return 0;
  }
  if (message == WM_WINDOWPOSCHANGED && g_state.registered) {
    APPBARDATA abd = Data();
    SHAppBarMessage(ABM_WINDOWPOSCHANGED, &abd);
  }
  return std::nullopt;
}
