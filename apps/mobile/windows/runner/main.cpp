#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>

#include "fax_process.h"
#include "flutter_window.h"
#include "single_instance.h"
#include "utils.h"

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");

  FaxTrace("wWinMain");
  std::vector<std::string> command_line_arguments =
      GetCommandLineArguments();
  // The fax window's own process (fax_process.cpp): never the single
  // instance, never handed over to the running app.
  if ((command_line_arguments.size() == 2 ||
       (command_line_arguments.size() == 3 && command_line_arguments[2] == "--receiving")) &&
      command_line_arguments[0] == "--fax-window") {
    const std::string& name = command_line_arguments[1];
    project.set_dart_entrypoint_arguments({"--fax-window"});
    const int code = RunFaxWindowProcess(project, std::wstring(name.begin(), name.end()),
                                         command_line_arguments.size() == 3);
    ::CoUninitialize();
    return code;
  }
  FaxTrace("before ForwardToRunningInstance");
  if (ForwardToRunningInstance(command_line_arguments)) {
    ::CoUninitialize();
    return EXIT_SUCCESS;
  }
  // The uninstaller's --quit with no app running: nothing to do (#2351)
  if (QuitRequested(command_line_arguments)) {
    ::CoUninitialize();
    return EXIT_SUCCESS;
  }
  SetStartArguments(command_line_arguments);
  // A print started the app: its fax window first, before the app's own engine (#2401)
  if (StartedByPrint()) StartFaxWindowEarly();
  FaxTrace("after StartFaxWindowEarly");

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  FlutterWindow window(project);
  Win32Window::Point origin(10, 10);
  Win32Window::Size size(416, 720);
  if (!window.Create(L"NeoPBX", origin, size)) {
    return EXIT_FAILURE;
  }
  window.SetQuitOnClose(true);
  FaxTrace("main window created");

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ::CoUninitialize();
  return EXIT_SUCCESS;
}
