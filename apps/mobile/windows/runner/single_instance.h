#ifndef RUNNER_SINGLE_INSTANCE_H_
#define RUNNER_SINGLE_INSTANCE_H_

#include <flutter/binary_messenger.h>
#include <windows.h>

#include <string>
#include <vector>

// One NeoPBX per Windows session. A second start hands its arguments (a
// tel: link from a browser, the identity provider's way back) to the
// running app over WM_COPYDATA and ends.
// One that comes while that app closes waits for its end and then opens the
// app with its own links (#3343). The channel
// org.neopbx.app/desktop_links gives Dart the start's links ("start") and
// each later batch ("onLinks"): lib/core/platform/desktop_links.dart.

// True when another NeoPBX runs and took [arguments], or closes for an update
// that starts it again: this process ends.
bool ForwardToRunningInstance(const std::vector<std::string>& arguments);

// Keeps the start's arguments for the channel's "start".
void SetStartArguments(const std::vector<std::string>& arguments);

// Whether the app was started with --hidden (at sign-in) or by a print.
bool StartedHidden();

// Whether an update nobody asked for started the app (--behind).
bool StartedBehind();

// Whether a print started the app (the fax printer's link): the fax window
// shows the printout, and the main window stays hidden in the tray (#2023).
bool StartedByPrint();

// Whether [arguments] ask the running app to quit: the uninstaller starts
// neopbx.exe --quit (#2351). A start with it never opens the app.
bool QuitRequested(const std::vector<std::string>& arguments);

void RegisterDesktopLinksChannel(flutter::BinaryMessenger* messenger);

// Handles a WM_COPYDATA from a second start: the answer to it, 0 when it was
// none.
LRESULT HandleSecondStart(HWND window, LPARAM lparam);

#endif  // RUNNER_SINGLE_INSTANCE_H_
