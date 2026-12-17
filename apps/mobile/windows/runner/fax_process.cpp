#include "fax_process.h"

#include <flutter/encodable_value.h>
#include <flutter/flutter_view_controller.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <sddl.h>

#include <cstdio>
#include <cstdlib>
#include <cwchar>
#include <fstream>
#include <iterator>
#include <memory>
#include <mutex>
#include <random>
#include <thread>
#include <vector>

#include "win32_window.h"

using flutter::EncodableMap;
using flutter::EncodableValue;

// THROWAWAY trace (#2401, never merged): each step with its ms since this process started
void FaxTrace(const char* what) {
  FILETIME created, exited, kernel, user, now;
  GetProcessTimes(GetCurrentProcess(), &created, &exited, &kernel, &user);
  GetSystemTimeAsFileTime(&now);
  ULARGE_INTEGER a, b;
  a.LowPart = created.dwLowDateTime; a.HighPart = created.dwHighDateTime;
  b.LowPart = now.dwLowDateTime; b.HighPart = now.dwHighDateTime;
  wchar_t dir[MAX_PATH];
  GetTempPathW(MAX_PATH, dir);
  wchar_t path[MAX_PATH * 2];
  swprintf_s(path, L"%sneopbx-trace-%lu.txt", dir, GetCurrentProcessId());
  FILE* f = nullptr;
  if (_wfopen_s(&f, path, L"a") == 0 && f) {
    fprintf(f, "%llu %lu %s\n", (b.QuadPart - a.QuadPart) / 10000, GetCurrentThreadId(), what);
    fclose(f);
  }
}

namespace {

constexpr UINT kFaxLine = WM_APP + 0x51;
constexpr UINT kFaxEnded = WM_APP + 0x52;
constexpr char kChannel[] = "org.neopbx.app/fax_process";

// One end of the pipe: writes from the window's thread, a reader thread that
// posts each line to the window and says when the other end went away. The
// handle is overlapped: a read waiting on a synchronous handle holds every
// write to it until something arrives, which would hold the window's thread.
class PipeEnd {
 public:
  ~PipeEnd() { Close(); }

  void Attach(HANDLE pipe, HWND window) {
    pipe_ = pipe;
    window_ = window;
    reader_ = std::thread([this]() { Read(); });
  }

  bool Send(const std::string& line) {
    std::lock_guard<std::mutex> lock(write_);
    if (pipe_ == INVALID_HANDLE_VALUE) return false;
    std::string out = line + "\n";
    OVERLAPPED overlapped{};
    overlapped.hEvent = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    DWORD written = 0;
    BOOL ok = WriteFile(pipe_, out.data(), static_cast<DWORD>(out.size()), nullptr, &overlapped);
    if (!ok && GetLastError() == ERROR_IO_PENDING) {
      // The other end reads all the time; one that does not is given up after a while
      if (WaitForSingleObject(overlapped.hEvent, 5000) != WAIT_OBJECT_0) CancelIoEx(pipe_, &overlapped);
      ok = GetOverlappedResult(pipe_, &overlapped, &written, TRUE);
    } else if (ok) {
      ok = GetOverlappedResult(pipe_, &overlapped, &written, TRUE);
    }
    CloseHandle(overlapped.hEvent);
    return ok && written == out.size();
  }

  void Close() {
    HANDLE pipe = INVALID_HANDLE_VALUE;
    {
      std::lock_guard<std::mutex> lock(write_);
      std::swap(pipe, pipe_);
    }
    if (pipe != INVALID_HANDLE_VALUE) {
      CancelIoEx(pipe, nullptr);
      CloseHandle(pipe);
    }
    if (reader_.joinable()) reader_.join();
  }

 private:
  void Read() {
    std::string pending;
    std::vector<char> buffer(64 * 1024);
    OVERLAPPED overlapped{};
    overlapped.hEvent = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    for (;;) {
      DWORD read = 0;
      ResetEvent(overlapped.hEvent);
      BOOL ok = ReadFile(pipe_, buffer.data(), static_cast<DWORD>(buffer.size()), nullptr, &overlapped);
      if (!ok && GetLastError() != ERROR_IO_PENDING) break;
      if (!GetOverlappedResult(pipe_, &overlapped, &read, TRUE) || read == 0) break;
      pending.append(buffer.data(), read);
      for (size_t end; (end = pending.find('\n')) != std::string::npos;) {
        auto* line = new std::string(pending.substr(0, end));
        pending.erase(0, end + 1);
        if (!PostMessage(window_, kFaxLine, 0, reinterpret_cast<LPARAM>(line))) delete line;
      }
    }
    CloseHandle(overlapped.hEvent);
    PostMessage(window_, kFaxEnded, 0, 0);
  }

  HANDLE pipe_ = INVALID_HANDLE_VALUE;
  HWND window_ = nullptr;
  std::mutex write_;
  std::thread reader_;
};

std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;
std::unique_ptr<PipeEnd> g_pipe;
// The window's process: lines wait until its Dart side says it listens ("ready"), so none is lost to an
// engine that is still starting
bool g_hold_lines = false;
bool g_dart_ready = false;
std::vector<std::string> g_early_lines;

// ---- The app's side

HWND g_app_window = nullptr;
HANDLE g_child = nullptr;
// Started, its pipe not yet connected: a second start waits for it instead of starting another
bool g_connecting = false;
// A child started before the app's window (a print's start, #2401) that connected before the window
// was there: its pipe waits here for RegisterFaxProcessChannel
std::mutex g_early_lock;
HANDLE g_early_pipe = nullptr;
bool g_early_failed = false;

// Hands the connected pipe (or the failure, [pipe] null) to the app's window, or keeps it until the
// window is there.
void HandToApp(HANDLE pipe) {
  FaxTrace(pipe ? "HandToApp pipe" : "HandToApp failed");
  std::lock_guard<std::mutex> lock(g_early_lock);
  if (!g_app_window) {
    if (pipe) {
      g_early_pipe = pipe;
    } else {
      g_early_failed = true;
    }
    return;
  }
  if (pipe) {
    PostMessage(g_app_window, kFaxLine, 1, reinterpret_cast<LPARAM>(pipe));
  } else {
    PostMessage(g_app_window, kFaxEnded, 0, 0);
  }
}

// Only this account may open the pipe: a list with the account alone.
std::wstring AccountOnlySddl() {
  HANDLE token = nullptr;
  if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token)) return L"";
  DWORD size = 0;
  GetTokenInformation(token, TokenUser, nullptr, 0, &size);
  std::vector<BYTE> data(size);
  std::wstring sddl;
  if (size && GetTokenInformation(token, TokenUser, data.data(), size, &size)) {
    LPWSTR sid = nullptr;
    if (ConvertSidToStringSidW(reinterpret_cast<TOKEN_USER*>(data.data())->User.Sid, &sid)) {
      sddl = L"D:P(A;;GA;;;" + std::wstring(sid) + L")";
      LocalFree(sid);
    }
  }
  CloseHandle(token);
  return sddl;
}

void StopChild() {
  FaxTrace(g_child ? "StopChild with a child" : "StopChild without a child");
  g_connecting = false;
  if (g_pipe) g_pipe.reset();
  if (g_child) {
    // Without its pipe it ends by itself; one that does not, ends here
    if (WaitForSingleObject(g_child, 3000) == WAIT_TIMEOUT) TerminateProcess(g_child, 1);
    CloseHandle(g_child);
    g_child = nullptr;
  }
}

// Starts the fax window's process and connects the pipe to it. True when it runs. [receiving]: a
// print started the app, and the window shows at once, before its engine (#2401).
bool StartChild(bool receiving) {
  FaxTrace(g_child ? (g_pipe ? "StartChild: child, pipe" : (g_connecting ? "StartChild: child, connecting" : "StartChild: child, nothing")) : "StartChild: none");
  if (g_child && WaitForSingleObject(g_child, 0) == WAIT_TIMEOUT && (g_pipe || g_connecting)) return true;
  StopChild();
  std::random_device random;
  wchar_t name[96];
  swprintf_s(name, L"\\\\.\\pipe\\neopbx-fax-window-%08x%08x", random(), random());
  std::wstring sddl = AccountOnlySddl();
  PSECURITY_DESCRIPTOR descriptor = nullptr;
  if (sddl.empty() ||
      !ConvertStringSecurityDescriptorToSecurityDescriptorW(sddl.c_str(), SDDL_REVISION_1, &descriptor, nullptr)) {
    return false;
  }
  SECURITY_ATTRIBUTES attributes{sizeof(attributes), descriptor, FALSE};
  HANDLE pipe = CreateNamedPipeW(name, PIPE_ACCESS_DUPLEX | FILE_FLAG_FIRST_PIPE_INSTANCE | FILE_FLAG_OVERLAPPED,
                                 PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS, 1,
                                 1 << 20, 1 << 20, 0, &attributes);
  LocalFree(descriptor);
  if (pipe == INVALID_HANDLE_VALUE) return false;
  wchar_t self[MAX_PATH * 2];
  DWORD length = GetModuleFileNameW(nullptr, self, static_cast<DWORD>(std::size(self)));
  if (length == 0 || length >= std::size(self)) {
    CloseHandle(pipe);
    return false;
  }
  std::wstring command = L"\"" + std::wstring(self) + L"\" --fax-window " + name;
  if (receiving) command += L" --receiving";
  STARTUPINFOW startup{sizeof(startup)};
  PROCESS_INFORMATION process{};
  if (!CreateProcessW(self, command.data(), nullptr, nullptr, FALSE, 0, nullptr, nullptr, &startup, &process)) {
    CloseHandle(pipe);
    return false;
  }
  CloseHandle(process.hThread);
  g_child = process.hProcess;
  g_connecting = true;
  // Only the process just started may be at the other end
  const DWORD child = process.dwProcessId;
  std::thread([pipe, child]() {
    OVERLAPPED overlapped{};
    overlapped.hEvent = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    BOOL connected = ConnectNamedPipe(pipe, &overlapped);
    if (!connected) {
      const DWORD error = GetLastError();
      DWORD unused = 0;
      // The child connects within moments of its start, or not at all
      connected = error == ERROR_PIPE_CONNECTED ||
                  (error == ERROR_IO_PENDING && WaitForSingleObject(overlapped.hEvent, 20000) == WAIT_OBJECT_0 &&
                   GetOverlappedResult(pipe, &overlapped, &unused, FALSE));
      if (!connected) CancelIoEx(pipe, &overlapped);
    }
    CloseHandle(overlapped.hEvent);
    ULONG client = 0;
    if (!connected || !GetNamedPipeClientProcessId(pipe, &client) || client != child) {
      CloseHandle(pipe);
      HandToApp(nullptr);
      return;
    }
    HandToApp(pipe);
  }).detach();
  return true;
}

// ---- The fax window's own process

// What the window shows before its engine has drawn: "Receiving the printout" in the app's language,
// in the app's theme (#2401). The app writes it (fax_process.dart, writeFaxWindowLook) as lines:
// the text, the theme (0 system, 1 light, 2 dark), then background and text colour as AARRGGBB in
// hex, light first, then dark.
struct WindowLook {
  std::wstring text = L"Receiving the printout";
  int theme = 0;
  COLORREF light_bg = RGB(0xFF, 0xFF, 0xFF), light_ink = RGB(0x59, 0x61, 0x5D);
  COLORREF dark_bg = RGB(0x14, 0x16, 0x16), dark_ink = RGB(0xA3, 0xAB, 0xAA);
};

std::wstring Wide(const std::string& text) {
  if (text.empty()) return L"";
  const int size = MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()), nullptr, 0);
  std::wstring out(size > 0 ? size : 0, L'\0');
  if (size > 0) MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()), out.data(), size);
  return out;
}

COLORREF Colour(const std::string& argb, COLORREF fallback) {
  if (argb.size() != 8) return fallback;
  char* end = nullptr;
  const unsigned long value = std::strtoul(argb.c_str(), &end, 16);
  if (end != argb.c_str() + 8) return fallback;
  return RGB((value >> 16) & 0xFF, (value >> 8) & 0xFF, value & 0xFF);
}

std::wstring LookPath() {
  wchar_t base[MAX_PATH];
  const DWORD length = GetEnvironmentVariableW(L"LOCALAPPDATA", base, MAX_PATH);
  if (length == 0 || length >= MAX_PATH) return L"";
  return std::wstring(base) + L"\\NeoPBX\\fax-window.txt";
}

WindowLook ReadLook() {
  WindowLook look;
  const std::wstring path = LookPath();
  if (path.empty()) return look;
  std::ifstream file(path, std::ios::binary);
  std::vector<std::string> lines;
  for (std::string line; lines.size() < 6 && std::getline(file, line);) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    lines.push_back(line);
  }
  if (lines.size() < 6) return look;
  if (!lines[0].empty() && lines[0].size() < 200) look.text = Wide(lines[0]);
  if (lines[1] == "1" || lines[1] == "2") look.theme = lines[1][0] - '0';
  look.light_bg = Colour(lines[2], look.light_bg);
  look.light_ink = Colour(lines[3], look.light_ink);
  look.dark_bg = Colour(lines[4], look.dark_bg);
  look.dark_ink = Colour(lines[5], look.dark_ink);
  return look;
}

// Windows' app mode: dark when apps are set to dark
bool SystemDark() {
  DWORD light = 1, size = sizeof(light);
  if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
                   L"AppsUseLightTheme", RRF_RT_REG_DWORD, nullptr, &light, &size) != ERROR_SUCCESS) {
    return false;
  }
  return light == 0;
}

// Where the waiting window's text sits, in logical pixels from the client area's top: the middle of the
// preview above the rows (fax_popup.dart)
constexpr int kReceivingMiddle = 178;

class FaxProcessWindow : public Win32Window {
 public:
  FaxProcessWindow(const flutter::DartProject& project, bool receiving)
      : project_(project), placeholder_(receiving) {
    if (receiving) {
      look_ = ReadLook();
      dark_ = look_.theme == 2 || (look_.theme == 0 && SystemDark());
    }
  }

  // Centred on the main screen's work area, above other windows
  void Place(UINT flags) {
    HWND handle = GetHandle();
    MONITORINFO monitor{sizeof(monitor)};
    GetMonitorInfo(MonitorFromWindow(handle, MONITOR_DEFAULTTOPRIMARY), &monitor);
    RECT frame{};
    GetWindowRect(handle, &frame);
    const LONG width = frame.right - frame.left, height = frame.bottom - frame.top;
    SetWindowPos(handle, HWND_TOPMOST, (monitor.rcWork.left + monitor.rcWork.right - width) / 2,
                 (monitor.rcWork.top + monitor.rcWork.bottom - height) / 2, 0, 0, SWP_NOSIZE | flags);
  }

  bool OnCreate() override {
    if (!Win32Window::OnCreate()) return false;
    if (placeholder_) {
      // A print started the app: the window is there now, saying it receives the printout, and the engine
      // starts behind it (#2401)
      LoadFont();
      Place(SWP_SHOWWINDOW);
      SetForegroundWindow(GetHandle());
      UpdateWindow(GetHandle());
      // The engine starts with the app's first line: until then the app's own engine has the machine,
      // which a second engine starting beside it held back by seconds (#2401)
      return true;
    }
    return StartEngine();
  }

  // The window's engine, its channel and its view; hidden behind the window's own text while that shows
  bool StartEngine() {
    if (controller_) return true;
    const RECT area = GetClientArea();
    controller_ = std::make_unique<flutter::FlutterViewController>(area.right - area.left, area.bottom - area.top,
                                                                   project_);
    if (!controller_->engine() || !controller_->view()) return false;
    g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
        controller_->engine()->messenger(), kChannel, &flutter::StandardMethodCodec::GetInstance());
    HWND window = GetHandle();
    g_channel->SetMethodCallHandler([this, window](const flutter::MethodCall<EncodableValue>& call,
                                                   std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
      const std::string& method = call.method_name();
      if (method == "send") {
        const auto* line = std::get_if<std::string>(call.arguments());
        result->Success(EncodableValue(line && g_pipe && g_pipe->Send(*line)));
      } else if (method == "show") {
        if (placeholder_) {
          // Already up with its own text: the engine's frame with the printout's state replaces it
          RevealAfterFrame();
          result->Success();
          return;
        }
        // Raised once for each printout: nothing else raises it
        SetWindowPos(window, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW);
        SetForegroundWindow(window);
        result->Success();
      } else if (method == "hide") {
        ShowWindow(window, SW_HIDE);
        Reveal();
        result->Success();
      } else if (method == "ready") {
        // The window's Dart side listens: the lines that came before it go to it now, in order
        g_dart_ready = true;
        for (auto& line : g_early_lines) g_channel->InvokeMethod("line", std::make_unique<EncodableValue>(line));
        g_early_lines.clear();
        result->Success();
      } else {
        result->NotImplemented();
      }
    });
    SetChildContent(controller_->view()->GetNativeWindow());
    // Until the engine has drawn the printout's state, the window shows its own text
    if (placeholder_) ShowWindow(controller_->view()->GetNativeWindow(), SW_HIDE);
    return true;
  }

  void OnDestroy() override {
    g_channel.reset();
    controller_ = nullptr;
    if (font_) DeleteObject(font_);
    font_ = nullptr;
    Win32Window::OnDestroy();
  }

 protected:
  LRESULT MessageHandler(HWND window, UINT message, WPARAM wparam, LPARAM lparam) noexcept override {
    if (message == WM_CLOSE) {
      // Closing it keeps the printout in Fax: the app hears of it and hides it
      ShowWindow(window, SW_HIDE);
      if (placeholder_) {
        // The engine may not listen yet: the app hears it straight from here
        Reveal();
        if (g_pipe) g_pipe->Send(R"({"type":"action","data":{"action":"close"}})");
      } else if (g_channel) {
        g_channel->InvokeMethod("closed", nullptr);
      }
      return 0;
    }
    // The app's first line starts the engine (a print's start: deferred until then)
    if (message == kFaxLine && wparam == 0 && !controller_ && !StartEngine()) {
      DestroyWindow(window);
      return 0;
    }
    if (placeholder_ && message == WM_ERASEBKGND) return 1;
    if (placeholder_ && message == WM_PAINT) {
      Paint(window);
      return 0;
    }
    if (message == kFaxEnded) {
      // The app is gone: the engine ends inside the message loop, as the main
      // window's does, and the process quits after it
      DestroyWindow(window);
      return 0;
    }
    if (auto handled = HandleFaxProcessMessage(window, message, wparam, lparam)) return *handled;
    if (controller_) {
      if (auto handled = controller_->HandleTopLevelWindowProc(window, message, wparam, lparam)) return *handled;
    }
    return Win32Window::MessageHandler(window, message, wparam, lparam);
  }

 private:
  // The engine's next frame shows the state the app sent before its show: then the engine's view
  // replaces the window's own text
  void RevealAfterFrame() {
    if (!controller_) return Reveal();
    controller_->engine()->SetNextFrameCallback([this]() { Reveal(); });
    controller_->ForceRedraw();
  }

  void Reveal() {
    if (!placeholder_) return;
    placeholder_ = false;
    if (controller_) {
      HWND view = controller_->view()->GetNativeWindow();
      ShowWindow(view, SW_SHOW);
      SetFocus(view);
    }
  }

 private:
  void LoadFont() {
    // The app's own text font, from its assets, when it is there: as the engine draws it
    wchar_t self[MAX_PATH * 2];
    const DWORD length = GetModuleFileNameW(nullptr, self, static_cast<DWORD>(std::size(self)));
    if (length > 0 && length < std::size(self)) {
      std::wstring path(self, length);
      path = path.substr(0, path.find_last_of(L'\\') + 1) +
             L"data\\flutter_assets\\assets\\fonts\\IBMPlexSans-Regular.ttf";
      if (AddFontResourceExW(path.c_str(), FR_PRIVATE, nullptr) > 0) family_ = L"IBM Plex Sans";
    }
    const UINT dpi = GetDpiForWindow(GetHandle());
    font_ = CreateFontW(-MulDiv(14, dpi, 96), 0, 0, 0, FW_NORMAL, FALSE, FALSE, FALSE, DEFAULT_CHARSET,
                        OUT_DEFAULT_PRECIS, CLIP_DEFAULT_PRECIS, CLEARTYPE_QUALITY, DEFAULT_PITCH, family_.c_str());
  }

  void Paint(HWND window) {
    PAINTSTRUCT paint;
    HDC dc = BeginPaint(window, &paint);
    RECT area{};
    GetClientRect(window, &area);
    HBRUSH background = CreateSolidBrush(dark_ ? look_.dark_bg : look_.light_bg);
    FillRect(dc, &area, background);
    DeleteObject(background);
    const UINT dpi = GetDpiForWindow(window);
    const int middle = MulDiv(kReceivingMiddle, dpi, 96);
    const int half = MulDiv(10, dpi, 96);
    RECT line{area.left, middle - half, area.right, middle + half};
    HGDIOBJ old = font_ ? SelectObject(dc, font_) : nullptr;
    SetBkMode(dc, TRANSPARENT);
    SetTextColor(dc, dark_ ? look_.dark_ink : look_.light_ink);
    DrawTextW(dc, look_.text.c_str(), static_cast<int>(look_.text.size()), &line,
              DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX);
    if (old) SelectObject(dc, old);
    EndPaint(window, &paint);
  }

  flutter::DartProject project_;
  // Up with the window's own text, before the engine has drawn (#2401)
  bool placeholder_;
  std::unique_ptr<flutter::FlutterViewController> controller_;
  WindowLook look_;
  bool dark_ = false;
  std::wstring family_ = L"Segoe UI";
  HFONT font_ = nullptr;
};

}  // namespace

void StartFaxWindowEarly() { StartChild(true); }

void RegisterFaxProcessChannel(flutter::BinaryMessenger* messenger, HWND window) {
  FaxTrace("RegisterFaxProcessChannel");
  {
    // A child started at a print's start may have connected already: its pipe comes now
    std::lock_guard<std::mutex> lock(g_early_lock);
    g_app_window = window;
    if (g_early_pipe) PostMessage(window, kFaxLine, 1, reinterpret_cast<LPARAM>(g_early_pipe));
    if (g_early_failed) PostMessage(window, kFaxEnded, 0, 0);
    g_early_pipe = nullptr;
    g_early_failed = false;
  }
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(messenger, kChannel,
                                                                       &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const std::string& method = call.method_name();
    if (method == "start") {
      const auto* receiving = std::get_if<bool>(call.arguments());
      result->Success(EncodableValue(StartChild(receiving && *receiving)));
    } else if (method == "send") {
      const auto* line = std::get_if<std::string>(call.arguments());
      result->Success(EncodableValue(line && g_pipe && g_pipe->Send(*line)));
    } else if (method == "stop") {
      StopChild();
      result->Success();
    } else {
      result->NotImplemented();
    }
  });
}

std::optional<LRESULT> HandleFaxProcessMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == kFaxLine && wparam == 1) {
    // The app's side: the child connected; its lines come from here on
    FaxTrace("app: connected");
    g_connecting = false;
    g_pipe = std::make_unique<PipeEnd>();
    g_pipe->Attach(reinterpret_cast<HANDLE>(lparam), window);
    if (g_channel) g_channel->InvokeMethod("connected", nullptr);
    return 0;
  }
  if (message == kFaxLine) {
    std::unique_ptr<std::string> line(reinterpret_cast<std::string*>(lparam));
    if (g_hold_lines && !g_dart_ready) {
      // The window's Dart side does not listen yet: the line waits for its "ready"
      g_early_lines.push_back(*line);
    } else if (g_channel) {
      g_channel->InvokeMethod("line", std::make_unique<EncodableValue>(*line));
    }
    return 0;
  }
  if (message == kFaxEnded) {
    FaxTrace("kFaxEnded");
    g_connecting = false;
    if (g_channel) g_channel->InvokeMethod("ended", nullptr);
    return 0;
  }
  return std::nullopt;
}

void StopFaxProcess() { StopChild(); }

int RunFaxWindowProcess(const flutter::DartProject& project, const std::wstring& pipe_name, bool receiving) {
  FaxTrace("child: start");
  HANDLE pipe = CreateFileW(pipe_name.c_str(), GENERIC_READ | GENERIC_WRITE, 0, nullptr, OPEN_EXISTING,
                            FILE_FLAG_OVERLAPPED, nullptr);
  FaxTrace(pipe == INVALID_HANDLE_VALUE ? "child: no pipe" : "child: pipe open");
  if (pipe == INVALID_HANDLE_VALUE) return EXIT_FAILURE;
  g_hold_lines = true;
  FaxProcessWindow window(project, receiving);
  window.SetQuitOnClose(true);
  if (!window.Create(L"NeoPBX Fax", Win32Window::Point(0, 0), Win32Window::Size(392, 720))) {
    CloseHandle(pipe);
    return EXIT_FAILURE;
  }
  // Centred on the main screen's work area, hidden until a printout; one a print started is up already
  HWND handle = window.GetHandle();
  if (!receiving) window.Place(SWP_HIDEWINDOW);
  g_pipe = std::make_unique<PipeEnd>();
  g_pipe->Attach(pipe, handle);
  FaxTrace("child: window up, loop");
  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }
  FaxTrace("child: loop ended");
  g_pipe.reset();
  return EXIT_SUCCESS;
}
