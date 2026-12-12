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

#endif  // RUNNER_DESKTOP_SOUND_OUTPUTS_H_
