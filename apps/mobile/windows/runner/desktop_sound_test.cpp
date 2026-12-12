// The ring output's choice on Windows (#1291), as the runner makes it: run
// by tool/ci_desktop_smoke.sh on the Windows runner after the app's build.
// Exits 0 when every check holds, 1 and says which when one does not.
#include <cstdio>
#include <map>
#include <optional>
#include <string>

#include "desktop_sound_outputs.h"

namespace {

int failures = 0;

void Check(bool ok, const char* what) {
  if (!ok) {
    std::printf("FAIL: %s\n", what);
    failures++;
  } else {
    std::printf("ok: %s\n", what);
  }
}

}  // namespace

int main() {
  // Four devices: two headsets whose names waveOut cut to the same text,
  // one whose endpoint cannot be read, and the speakers.
  std::map<unsigned, std::wstring> ids = {
      {0, L"{0.0.0.00000000}.{headset-a}"}, {1, L"{0.0.0.00000000}.{headset-b}"}, {3, L"{0.0.0.00000000}.{speakers}"}};
  std::map<unsigned, std::wstring> names = {
      {0, L"Headset Earphone (Jabra Evo"}, {1, L"Headset Earphone (Jabra Evo"}, {2, L"Broken"}, {3, L"Speakers"}};
  auto endpoint = [&](unsigned i) -> std::optional<std::wstring> {
    auto it = ids.find(i);
    if (it == ids.end()) return std::nullopt;
    return it->second;
  };
  auto name = [&](unsigned i) -> std::optional<std::wstring> {
    auto it = names.find(i);
    if (it == names.end()) return std::nullopt;
    return it->second;
  };
  auto outputs = SoundOutputs(4, endpoint, name);

  Check(outputs.size() == 3, "an output whose endpoint cannot be read is left out");
  Check(FindSoundOutput(outputs, L"{0.0.0.00000000}.{headset-b}") == std::optional<unsigned>(1u),
        "the second of two outputs with the same name is found by its own endpoint");
  Check(FindSoundOutput(outputs, L"{0.0.0.00000000}.{headset-a}") == std::optional<unsigned>(0u),
        "the first of them too");
  Check(FindSoundOutput(outputs, L"{0.0.0.00000000}.{speakers}") == std::optional<unsigned>(3u),
        "an output after one that failed keeps its own index");
  Check(!FindSoundOutput(outputs, L"{0.0.0.00000000}.{unplugged}").has_value(),
        "an output that is gone is not found");
  Check(!FindSoundOutput(outputs, L"").has_value(), "no choice plays on the system's own output");

  auto labels = SoundOutputLabels(outputs);
  Check(labels.size() == 3 && labels[0] == L"Headset Earphone (Jabra Evo (1)" &&
            labels[1] == L"Headset Earphone (Jabra Evo (2)" && labels[2] == L"Speakers",
        "two outputs with the same name are told apart in the picker");

  // The device list changes: the saved choice follows its endpoint from
  // index 1 to index 0.
  ids = {{0, L"{0.0.0.00000000}.{headset-b}"}, {1, L"{0.0.0.00000000}.{speakers}"}};
  names = {{0, L"Headset Earphone (Jabra Evo"}, {1, L"Speakers"}};
  auto later = SoundOutputs(2, endpoint, name);
  Check(FindSoundOutput(later, L"{0.0.0.00000000}.{headset-b}") == std::optional<unsigned>(0u),
        "a saved output is found at its new index");

  // A ring, with each part of the way able to fail.
  std::optional<unsigned> there = 1u;
  bool output_plays = true;
  unsigned long default_code = 0;
  std::string log;
  RingSinks sinks{
      [&]() { return there; },
      [&](unsigned index) {
        log += "output" + std::to_string(index) + " ";
        return output_plays;
      },
      [&]() { log += "stop "; },
      [&]() {
        log += "default ";
        return default_code;
      },
  };
  unsigned long error = 0;
  Check(StartRing(sinks, true, &error) == RingRoute::kChosen && log == "output1 ",
        "a chosen output that is there rings");
  Check(KeepRinging(sinks, false, &error) == RingRoute::kChosen, "and rings on while it is there");

  log.clear();
  there.reset();
  Check(KeepRinging(sinks, false, &error) == RingRoute::kDefault && log == "stop default ",
        "unplugged during the ring: it goes on on the system's own output");

  log.clear();
  there = 1u;
  Check(KeepRinging(sinks, true, &error) == RingRoute::kDefault && log == "stop default ",
        "the device stops taking the sound: the system's own output");

  log.clear();
  output_plays = false;
  Check(StartRing(sinks, true, &error) == RingRoute::kDefault && log == "output1 default ",
        "a chosen output that will not take the sound: the system's own output");

  log.clear();
  there.reset();
  Check(StartRing(sinks, true, &error) == RingRoute::kDefault && log == "default ",
        "a chosen output that is gone: the system's own output");

  log.clear();
  Check(StartRing(sinks, false, &error) == RingRoute::kDefault && log == "default ", "no choice: the system's own");

  default_code = 263;
  error = 0;
  Check(StartRing(sinks, false, &error) == RingRoute::kNone && error == 263,
        "the system's own refused too: said with its code, not swallowed");

  std::printf("%d failed\n", failures);
  return failures == 0 ? 0 : 1;
}
