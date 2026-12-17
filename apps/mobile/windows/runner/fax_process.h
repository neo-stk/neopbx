#ifndef RUNNER_FAX_PROCESS_H_
#define RUNNER_FAX_PROCESS_H_

#include <flutter/binary_messenger.h>
#include <flutter/dart_project.h>
#include <windows.h>

#include <optional>
#include <string>

// The fax window runs in a process of its own (#1969): one Flutter engine per
// process. The app's process starts it hidden, talks to it over a named pipe
// that only this account may open and only that process may connect to, and
// says when it shows (lib/features/desktop/fax_printer/fax_process.dart).

// The app's side: channel "org.neopbx.app/fax_process" (start, send, stop).
void RegisterFaxProcessChannel(flutter::BinaryMessenger* messenger, HWND window);

// Lines read from the pipe reach the window's thread as messages; both
// processes hand their window's messages here first.
std::optional<LRESULT> HandleFaxProcessMessage(HWND window, UINT message, WPARAM wparam, LPARAM lparam);

// A print started the app: the fax window's process starts now, before the app's
// engine, and shows at once (#2401). Its pipe goes to the app's window once that
// registers the channel.
void StartFaxWindowEarly();

// THROWAWAY trace (#2401)
void FaxTrace(const char* what);

// Ends the fax window's process with the app.
void StopFaxProcess();

// The fax window's own process: started as `neopbx.exe --fax-window <pipe>`, with
// `--receiving` when a print started the app: then it shows at once with its own
// text, before its engine has drawn (#2401). Returns the process's exit code.
int RunFaxWindowProcess(const flutter::DartProject& project, const std::wstring& pipe, bool receiving);

#endif  // RUNNER_FAX_PROCESS_H_
