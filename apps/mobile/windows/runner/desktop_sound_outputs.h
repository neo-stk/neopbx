#ifndef RUNNER_DESKTOP_SOUND_OUTPUTS_H_
#define RUNNER_DESKTOP_SOUND_OUTPUTS_H_

#include <functional>
#include <optional>
#include <string>
#include <vector>

// One output waveOut can play on: its index now, the endpoint ID that names
// it for good (an index moves when a device comes or goes, and two outputs
// can have the same name), and the name a person reads.
struct SoundOutput {
  unsigned index;
  std::wstring id;
  std::wstring name;
};

// The outputs of [count] waveOut devices. [endpoint] answers the endpoint ID
// of an index, [name] its name; an index whose endpoint ID cannot be read is
// left out, and the others keep their own index.
std::vector<SoundOutput> SoundOutputs(unsigned count,
                                      const std::function<std::optional<std::wstring>(unsigned)>& endpoint,
                                      const std::function<std::optional<std::wstring>(unsigned)>& name);

// The index to play on for the output saved as [id]; empty when it is not
// there (unplugged, or never this computer's), and the system's own output
// plays instead.
std::optional<unsigned> FindSoundOutput(const std::vector<SoundOutput>& outputs, const std::wstring& id);

// What the picker shows: the name, numbered where two outputs share it.
std::vector<std::wstring> SoundOutputLabels(const std::vector<SoundOutput>& outputs);

// Where a ring plays: the chosen output, the system's own, or nowhere (the
// system's own refused too).
enum class RingRoute { kChosen, kDefault, kNone };

// What a ring plays through; desktop_sound.cpp hands in waveOut and
// PlaySound, the test what it likes.
struct RingSinks {
  // The chosen output's index now; empty when it is gone.
  std::function<std::optional<unsigned>()> find;
  // Plays on output [index]; false when it will not (a write error).
  std::function<bool(unsigned index)> on_output;
  // Stops what plays on the chosen output.
  std::function<void()> stop_output;
  // Plays on the system's own output: 0, or the error code why not.
  std::function<unsigned long()> on_default;
};

// Starts a ring: on the chosen output when [chosen], it is there and plays;
// else on the system's own. When that fails too: kNone, and [error] says
// why.
RingRoute StartRing(const RingSinks& sinks, bool chosen, unsigned long* error);

// Once a second while a ring plays on the chosen output: when the output is
// gone, or [write_failed] (the device stopped taking the sound), the ring
// goes on on the system's own output. kChosen while it plays on.
RingRoute KeepRinging(const RingSinks& sinks, bool write_failed, unsigned long* error);

#endif  // RUNNER_DESKTOP_SOUND_OUTPUTS_H_
