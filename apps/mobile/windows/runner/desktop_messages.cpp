#include "desktop_messages.h"

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <roapi.h>
#include <windows.data.xml.dom.h>
#include <windows.h>
#include <windows.ui.notifications.h>
#include <wrl/client.h>
#include <wrl/wrappers/corewrappers.h>
#include <wtsapi32.h>

#include <memory>
#include <string>
#include <variant>

namespace {

using flutter::EncodableMap;
using flutter::EncodableValue;
using Microsoft::WRL::ComPtr;
using Microsoft::WRL::Wrappers::HString;
using Microsoft::WRL::Wrappers::HStringReference;
namespace notifications = ABI::Windows::UI::Notifications;
namespace dom = ABI::Windows::Data::Xml::Dom;

// The id under HKCU\Software\Classes\AppUserModelId that names the app.
constexpr wchar_t kApp[] = L"org.neopbx.app";

std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;

std::wstring Wide(const EncodableMap& map, const char* name) {
  auto it = map.find(EncodableValue(name));
  if (it == map.end() || !std::holds_alternative<std::string>(it->second)) return std::wstring();
  const std::string& utf8 = std::get<std::string>(it->second);
  if (utf8.empty()) return std::wstring();
  int n = MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), nullptr, 0);
  std::wstring out(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), out.data(), n);
  return out;
}

// A string of any length: HStringReference takes only literals and wchar_t*.
HSTRING Text(HString& holder, const std::wstring& text) {
  return SUCCEEDED(holder.Set(text.c_str(), static_cast<unsigned int>(text.size()))) ? holder.Get() : nullptr;
}

template <typename T>
HRESULT Factory(const wchar_t* name, ComPtr<T>& out) {
  return RoGetActivationFactory(HStringReference(name, static_cast<unsigned int>(wcslen(name))).Get(),
                                IID_PPV_ARGS(out.ReleaseAndGetAddressOf()));
}

HRESULT Show(const std::wstring& xml, const std::wstring& tag, const std::wstring& group) {
  HString holder;
  ComPtr<IInspectable> instance;
  HRESULT hr = RoActivateInstance(HStringReference(RuntimeClass_Windows_Data_Xml_Dom_XmlDocument).Get(), &instance);
  ComPtr<dom::IXmlDocument> document;
  if (SUCCEEDED(hr)) hr = instance.As(&document);
  ComPtr<dom::IXmlDocumentIO> io;
  if (SUCCEEDED(hr)) hr = instance.As(&io);
  if (SUCCEEDED(hr)) hr = io->LoadXml(Text(holder, xml));

  ComPtr<notifications::IToastNotificationFactory> factory;
  if (SUCCEEDED(hr)) hr = Factory(RuntimeClass_Windows_UI_Notifications_ToastNotification, factory);
  ComPtr<notifications::IToastNotification> toast;
  if (SUCCEEDED(hr)) hr = factory->CreateToastNotification(document.Get(), &toast);
  ComPtr<notifications::IToastNotification2> named;
  if (SUCCEEDED(hr)) hr = toast.As(&named);
  if (SUCCEEDED(hr)) hr = named->put_Tag(Text(holder, tag));
  if (SUCCEEDED(hr)) hr = named->put_Group(Text(holder, group));

  ComPtr<notifications::IToastNotificationManagerStatics> manager;
  if (SUCCEEDED(hr)) hr = Factory(RuntimeClass_Windows_UI_Notifications_ToastNotificationManager, manager);
  ComPtr<notifications::IToastNotifier> notifier;
  if (SUCCEEDED(hr)) hr = manager->CreateToastNotifierWithId(HStringReference(kApp).Get(), &notifier);
  if (SUCCEEDED(hr)) hr = notifier->Show(toast.Get());
  return hr;
}

HRESULT History(ComPtr<notifications::IToastNotificationHistory>& out) {
  ComPtr<notifications::IToastNotificationManagerStatics2> manager;
  HRESULT hr = Factory(RuntimeClass_Windows_UI_Notifications_ToastNotificationManager, manager);
  return SUCCEEDED(hr) ? manager->get_History(out.ReleaseAndGetAddressOf()) : hr;
}

HRESULT Close(const std::wstring& tag, const std::wstring& group) {
  ComPtr<notifications::IToastNotificationHistory> history;
  HRESULT hr = History(history);
  if (FAILED(hr)) return hr;
  HString tags;
  HString groups;
  const HStringReference app(kApp);
  return tag.empty() ? history->RemoveGroupWithId(Text(groups, group), app.Get())
                     : history->RemoveGroupedTagWithId(Text(tags, tag), Text(groups, group), app.Get());
}

int Standing() {
  ComPtr<notifications::IToastNotificationHistory> history;
  ComPtr<notifications::IToastNotificationHistory2> listed;
  ComPtr<ABI::Windows::Foundation::Collections::IVectorView<notifications::ToastNotification*>> toasts;
  unsigned int count = 0;
  if (FAILED(History(history)) || FAILED(history.As(&listed)) ||
      FAILED(listed->GetHistoryWithId(HStringReference(kApp).Get(), &toasts)) || FAILED(toasts->get_Size(&count))) {
    return -1;
  }
  return static_cast<int>(count);
}

bool Locked() {
  WTSINFOEXW* info = nullptr;
  DWORD size = 0;
  if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, WTS_CURRENT_SESSION, WTSSessionInfoEx,
                                   reinterpret_cast<LPWSTR*>(&info), &size)) {
    return false;
  }
  const bool locked = info->Level == 1 && info->Data.WTSInfoExLevel1.SessionFlags == WTS_SESSIONSTATE_LOCK;
  WTSFreeMemory(info);
  return locked;
}

}  // namespace

void RegisterDesktopMessagesChannel(flutter::BinaryMessenger* messenger) {
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/message_notifications", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const std::string& method = call.method_name();
    if (method == "locked") {
      result->Success(EncodableValue(Locked()));
      return;
    }
    if (method == "standing") {
      result->Success(EncodableValue(Standing()));
      return;
    }
    const auto* args = std::get_if<EncodableMap>(call.arguments());
    if (args == nullptr || (method != "show" && method != "close")) {
      result->NotImplemented();
      return;
    }
    const HRESULT hr = method == "show" ? Show(Wide(*args, "xml"), Wide(*args, "tag"), Wide(*args, "group"))
                                        : Close(Wide(*args, "tag"), Wide(*args, "group"));
    if (SUCCEEDED(hr)) {
      result->Success();
    } else {
      // Notifications are off, or Windows has none (a server without a desktop)
      result->Error("no_notification", std::to_string(static_cast<unsigned long>(hr)));
    }
  });
}
