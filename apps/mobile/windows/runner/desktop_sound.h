#ifndef RUNNER_DESKTOP_SOUND_H_
#define RUNNER_DESKTOP_SOUND_H_

#include <flutter/binary_messenger.h>

// The channel org.neopbx.app/desktop_sound
// (lib/features/desktop/desktop_tone_player.dart): the ring tone, ring-back
// and the test tone through PlaySound, the system's own player; and call
// recordings and voicemail from memory (desktop_audio_channel.dart).
void RegisterDesktopSoundChannel(flutter::BinaryMessenger* messenger);

#endif  // RUNNER_DESKTOP_SOUND_H_
