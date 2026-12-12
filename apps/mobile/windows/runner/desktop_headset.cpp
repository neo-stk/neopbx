#include "desktop_headset.h"

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>

#include <memory>
#include <string>
#include <variant>

namespace {

using flutter::EncodableValue;

HWND g_window = nullptr;
std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;
bool g_active = false;
UINT g_shell_message = 0;

// The button an app command stands for; empty for any other.
const char* Button(int command) {
  switch (command) {
    case APPCOMMAND_MEDIA_PLAY_PAUSE:
    case APPCOMMAND_MEDIA_PLAY:
    case APPCOMMAND_MEDIA_PAUSE:
      return "call";
    case APPCOMMAND_MEDIA_STOP:
      return "hangUp";
    case APPCOMMAND_MIC_ON_OFF_TOGGLE:
      return "mute";
    default:
      return "";
  }
}

// Sends the press on; false when the command is not a headset button.
bool Press(int command) {
  std::string button = Button(command);
  if (!g_active || button.empty() || !g_channel) return false;
  g_channel->InvokeMethod("onPressed", std::make_unique<EncodableValue>(button));
  return true;
}

void SetActive(bool active) {
  if (active == g_active || !g_window) return;
  g_active = active;
  if (active) {
    RegisterShellHookWindow(g_window);
  } else {
    DeregisterShellHookWindow(g_window);
  }
}

}  // namespace

void RegisterDesktopHeadsetChannel(flutter::BinaryMessenger* messenger, HWND window) {
  g_window = window;
  g_shell_message = RegisterWindowMessageW(L"SHELLHOOK");
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/headset", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    if (call.method_name() == "setActive") {
      const auto* on = std::get_if<bool>(call.arguments());
      SetActive(on && *on);
      result->Success();
    } else {
      result->NotImplemented();
    }
  });
}

std::optional<LRESULT> HandleDesktopHeadsetMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == WM_APPCOMMAND) {
    // Handled: TRUE, and the shell does not see it again. Otherwise it goes
    // on to DefWindowProc and from there to the program that wants it.
    if (Press(GET_APPCOMMAND_LPARAM(lparam))) return TRUE;
    return std::nullopt;
  }
  if (g_shell_message != 0 && message == g_shell_message) {
    if (wparam == HSHELL_APPCOMMAND) Press(GET_APPCOMMAND_LPARAM(lparam));
    return 0;
  }
  if (message == WM_DESTROY) SetActive(false);
  return std::nullopt;
}
