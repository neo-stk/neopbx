#include "desktop_sound_outputs.h"

#include <map>

std::vector<SoundOutput> SoundOutputs(unsigned count,
                                      const std::function<std::optional<std::wstring>(unsigned)>& endpoint,
                                      const std::function<std::optional<std::wstring>(unsigned)>& name) {
  std::vector<SoundOutput> out;
  for (unsigned i = 0; i < count; i++) {
    auto id = endpoint(i);
    if (!id || id->empty()) continue;
    auto label = name(i);
    out.push_back(SoundOutput{i, *id, label ? *label : std::wstring()});
  }
  return out;
}

std::optional<unsigned> FindSoundOutput(const std::vector<SoundOutput>& outputs, const std::wstring& id) {
  if (id.empty()) return std::nullopt;
  for (const auto& o : outputs) {
    if (o.id == id) return o.index;
  }
  return std::nullopt;
}

std::vector<std::wstring> SoundOutputLabels(const std::vector<SoundOutput>& outputs) {
  std::map<std::wstring, int> seen, total;
  for (const auto& o : outputs) total[o.name]++;
  std::vector<std::wstring> labels;
  for (const auto& o : outputs) {
    std::wstring label = o.name.empty() ? L"?" : o.name;
    if (total[o.name] > 1) label += L" (" + std::to_wstring(++seen[o.name]) + L")";
    labels.push_back(label);
  }
  return labels;
}

namespace {
RingRoute OnDefault(const RingSinks& sinks, unsigned long* error) {
  const unsigned long code = sinks.on_default();
  if (code == 0) return RingRoute::kDefault;
  if (error != nullptr) *error = code;
  return RingRoute::kNone;
}
}  // namespace

RingRoute StartRing(const RingSinks& sinks, bool chosen, unsigned long* error) {
  if (chosen) {
    const auto index = sinks.find();
    if (index && sinks.on_output(*index)) return RingRoute::kChosen;
  }
  return OnDefault(sinks, error);
}

RingRoute KeepRinging(const RingSinks& sinks, bool write_failed, unsigned long* error) {
  if (!write_failed && sinks.find()) return RingRoute::kChosen;
  sinks.stop_output();
  return OnDefault(sinks, error);
}
