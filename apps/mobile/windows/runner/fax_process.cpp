#include "fax_process.h"

#include <flutter/encodable_value.h>
#include <flutter/flutter_view_controller.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <sddl.h>

#include <cwchar>
#include <iterator>
#include <memory>
#include <mutex>
#include <random>
#include <thread>
#include <vector>

#include "win32_window.h"

using flutter::EncodableMap;
using flutter::EncodableValue;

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

// ---- The app's side

HWND g_app_window = nullptr;
HANDLE g_child = nullptr;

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
  if (g_pipe) g_pipe.reset();
  if (g_child) {
    // Without its pipe it ends by itself; one that does not, ends here
    if (WaitForSingleObject(g_child, 3000) == WAIT_TIMEOUT) TerminateProcess(g_child, 1);
    CloseHandle(g_child);
    g_child = nullptr;
  }
}

// Starts the fax window's process and connects the pipe to it. True when it runs.
bool StartChild() {
  if (g_child && WaitForSingleObject(g_child, 0) == WAIT_TIMEOUT && g_pipe) return true;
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
  STARTUPINFOW startup{sizeof(startup)};
  PROCESS_INFORMATION process{};
  if (!CreateProcessW(self, command.data(), nullptr, nullptr, FALSE, 0, nullptr, nullptr, &startup, &process)) {
    CloseHandle(pipe);
    return false;
  }
  CloseHandle(process.hThread);
  g_child = process.hProcess;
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
      PostMessage(g_app_window, kFaxEnded, 0, 0);
      return;
    }
    PostMessage(g_app_window, kFaxLine, 1, reinterpret_cast<LPARAM>(pipe));
  }).detach();
  return true;
}

// ---- The fax window's own process

class FaxProcessWindow : public Win32Window {
 public:
  explicit FaxProcessWindow(const flutter::DartProject& project) : project_(project) {}

  bool OnCreate() override {
    if (!Win32Window::OnCreate()) return false;
    const RECT area = GetClientArea();
    controller_ = std::make_unique<flutter::FlutterViewController>(area.right - area.left, area.bottom - area.top,
                                                                   project_);
    if (!controller_->engine() || !controller_->view()) return false;
    g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
        controller_->engine()->messenger(), kChannel, &flutter::StandardMethodCodec::GetInstance());
    HWND window = GetHandle();
    g_channel->SetMethodCallHandler([window](const flutter::MethodCall<EncodableValue>& call,
                                             std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
      const std::string& method = call.method_name();
      if (method == "send") {
        const auto* line = std::get_if<std::string>(call.arguments());
        result->Success(EncodableValue(line && g_pipe && g_pipe->Send(*line)));
      } else if (method == "show") {
        // Raised once for each printout: nothing else raises it
        SetWindowPos(window, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW);
        SetForegroundWindow(window);
        result->Success();
      } else if (method == "hide") {
        ShowWindow(window, SW_HIDE);
        result->Success();
      } else {
        result->NotImplemented();
      }
    });
    SetChildContent(controller_->view()->GetNativeWindow());
    return true;
  }

  void OnDestroy() override {
    g_channel.reset();
    controller_ = nullptr;
    Win32Window::OnDestroy();
  }

 protected:
  LRESULT MessageHandler(HWND window, UINT message, WPARAM wparam, LPARAM lparam) noexcept override {
    if (message == WM_CLOSE) {
      // Closing it keeps the printout in Fax: the app hears of it and hides it
      ShowWindow(window, SW_HIDE);
      if (g_channel) g_channel->InvokeMethod("closed", nullptr);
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
  flutter::DartProject project_;
  std::unique_ptr<flutter::FlutterViewController> controller_;
};

}  // namespace

void RegisterFaxProcessChannel(flutter::BinaryMessenger* messenger, HWND window) {
  g_app_window = window;
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(messenger, kChannel,
                                                                       &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const std::string& method = call.method_name();
    if (method == "start") {
      result->Success(EncodableValue(StartChild()));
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
    g_pipe = std::make_unique<PipeEnd>();
    g_pipe->Attach(reinterpret_cast<HANDLE>(lparam), window);
    if (g_channel) g_channel->InvokeMethod("connected", nullptr);
    return 0;
  }
  if (message == kFaxLine) {
    std::unique_ptr<std::string> line(reinterpret_cast<std::string*>(lparam));
    if (g_channel) g_channel->InvokeMethod("line", std::make_unique<EncodableValue>(*line));
    return 0;
  }
  if (message == kFaxEnded) {
    if (g_channel) g_channel->InvokeMethod("ended", nullptr);
    return 0;
  }
  return std::nullopt;
}

void StopFaxProcess() { StopChild(); }

int RunFaxWindowProcess(const flutter::DartProject& project, const std::wstring& pipe_name) {
  HANDLE pipe = CreateFileW(pipe_name.c_str(), GENERIC_READ | GENERIC_WRITE, 0, nullptr, OPEN_EXISTING,
                            FILE_FLAG_OVERLAPPED, nullptr);
  if (pipe == INVALID_HANDLE_VALUE) return EXIT_FAILURE;
  FaxProcessWindow window(project);
  window.SetQuitOnClose(true);
  if (!window.Create(L"NeoPBX Fax", Win32Window::Point(0, 0), Win32Window::Size(392, 720))) {
    CloseHandle(pipe);
    return EXIT_FAILURE;
  }
  // Centred on the main screen's work area, hidden until a printout
  HWND handle = window.GetHandle();
  MONITORINFO monitor{sizeof(monitor)};
  GetMonitorInfo(MonitorFromWindow(handle, MONITOR_DEFAULTTOPRIMARY), &monitor);
  RECT frame{};
  GetWindowRect(handle, &frame);
  const LONG width = frame.right - frame.left, height = frame.bottom - frame.top;
  SetWindowPos(handle, HWND_TOPMOST, (monitor.rcWork.left + monitor.rcWork.right - width) / 2,
               (monitor.rcWork.top + monitor.rcWork.bottom - height) / 2, 0, 0, SWP_NOSIZE | SWP_HIDEWINDOW);
  g_pipe = std::make_unique<PipeEnd>();
  g_pipe->Attach(pipe, handle);
  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }
  g_pipe.reset();
  return EXIT_SUCCESS;
}
