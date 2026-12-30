#ifndef RUNNER_DESKTOP_MESSAGES_H_
#define RUNNER_DESKTOP_MESSAGES_H_

#include <flutter/binary_messenger.h>

// The channel org.neopbx.app/message_notifications
// (lib/features/desktop/message_notifications.dart): the app's messages as
// Windows' toasts. "show" takes the toast's XML with its tag and group, "close"
// a tag and group or a whole group, "locked" says whether the session is
// locked, "standing" how many toasts of the app are in the notification
// centre. A click opens the toast's link, which comes in as every other link
// does (single_instance.h).
void RegisterDesktopMessagesChannel(flutter::BinaryMessenger* messenger);

#endif  // RUNNER_DESKTOP_MESSAGES_H_
