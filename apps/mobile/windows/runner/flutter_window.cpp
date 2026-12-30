#include "flutter_window.h"

#include <optional>

#include "flutter/generated_plugin_registrant.h"
#include "desktop_headset.h"
#include "desktop_messages.h"
#include "desktop_shortcuts.h"
#include "desktop_sound.h"
#include "desktop_tray.h"
#include "desktop_window.h"
#include "fax_process.h"
#include "install_key.h"
#include "single_instance.h"

FlutterWindow::FlutterWindow(const flutter::DartProject& project)
    : project_(project) {}

FlutterWindow::~FlutterWindow() {}

bool FlutterWindow::OnCreate() {
  if (!Win32Window::OnCreate()) {
    return false;
  }

  InitDesktopWindowFrame(GetHandle());
  RECT frame = GetClientArea();

  // The size here must match the window dimensions to avoid unnecessary surface
  // creation / destruction in the startup path.
  flutter_controller_ = std::make_unique<flutter::FlutterViewController>(
      frame.right - frame.left, frame.bottom - frame.top, project_);
  // Ensure that basic setup of the controller was successful.
  if (!flutter_controller_->engine() || !flutter_controller_->view()) {
    return false;
  }
  RegisterPlugins(flutter_controller_->engine());
  RegisterInstallKeyChannel(flutter_controller_->engine()->messenger());
  RegisterDesktopLinksChannel(flutter_controller_->engine()->messenger());
  RegisterDesktopWindowChannel(flutter_controller_->engine()->messenger(), GetHandle());
  RegisterDesktopSoundChannel(flutter_controller_->engine()->messenger());
  RegisterDesktopTrayChannel(flutter_controller_->engine()->messenger(), GetHandle());
  RegisterDesktopMessagesChannel(flutter_controller_->engine()->messenger());
  RegisterDesktopShortcutsChannel(flutter_controller_->engine()->messenger(), GetHandle());
  RegisterDesktopHeadsetChannel(flutter_controller_->engine()->messenger(), GetHandle());
  RegisterFaxProcessChannel(flutter_controller_->engine()->messenger(), GetHandle());
  SetChildContent(flutter_controller_->view()->GetNativeWindow());
  AttachDesktopWindowChild(flutter_controller_->view()->GetNativeWindow());

  flutter_controller_->engine()->SetNextFrameCallback([&]() {
    // Started by a print: the fax window shows it, and the main window stays
    // hidden, not even in the taskbar, until the person opens it (#2023)
    if (StartedByPrint()) return;
    // Started at sign-in: there, but not in the way.
    if (StartedHidden()) {
      ShowWindow(GetHandle(), SW_SHOWMINNOACTIVE);
    } else if (StartedBehind()) {
      // Back after an update nobody asked for: below the window the person works in, without the keyboard
      HWND front = GetForegroundWindow();
      SetWindowPos(GetHandle(), front ? front : HWND_BOTTOM, 0, 0, 0, 0,
                   SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE | SWP_SHOWWINDOW);
    } else {
      this->Show();
    }
  });

  // Flutter can complete the first frame before the "show window" callback is
  // registered. The following call ensures a frame is pending to ensure the
  // window is shown. It is a no-op if the first frame hasn't completed yet.
  flutter_controller_->ForceRedraw();

  return true;
}

void FlutterWindow::OnDestroy() {
  DetachDesktopWindowChild();
  // Create calls this before the window exists: the fax window a print's start opened then stays, and
  // only a window that had its engine ends it with the app. Ending it there held the app's start for 3 s
  // and closed the window (#2401)
  if (flutter_controller_) StopFaxProcess();
  if (flutter_controller_) {
    flutter_controller_ = nullptr;
  }

  Win32Window::OnDestroy();
}

LRESULT
FlutterWindow::MessageHandler(HWND hwnd, UINT const message,
                              WPARAM const wparam,
                              LPARAM const lparam) noexcept {
  if (auto handled = HandleFaxProcessMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }
  // A close that keeps the app in the tray never reaches the engine: it would
  // ask the app to quit, which lets the fax printer go, and then only hide
  // the window (#1978).
  if (auto handled = HandleDesktopCloseToTray(hwnd, message)) {
    return *handled;
  }
  if (auto handled = HandleDesktopWindowFrameMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }
  // Give Flutter, including plugins, an opportunity to handle window messages.
  if (flutter_controller_) {
    std::optional<LRESULT> result =
        flutter_controller_->HandleTopLevelWindowProc(hwnd, message, wparam,
                                                      lparam);
    if (result) {
      return *result;
    }
  }

  if (auto handled = HandleDesktopShortcutsMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }
  if (auto handled = HandleDesktopHeadsetMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }
  if (auto handled = HandleDesktopTrayMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }
  if (auto handled = HandleDesktopWindowMessage(hwnd, message, wparam, lparam)) {
    return *handled;
  }

  switch (message) {
    case WM_COPYDATA:
      if (const LRESULT answer = HandleSecondStart(hwnd, lparam)) return answer;
      break;
    case WM_FONTCHANGE:
      flutter_controller_->engine()->ReloadSystemFonts();
      break;
  }

  return Win32Window::MessageHandler(hwnd, message, wparam, lparam);
}
