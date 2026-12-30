#include "desktop_sound.h"
#include "desktop_sound_outputs.h"

// clang-format off
#include <windows.h>
#include <mmdeviceapi.h>
#include <mmsystem.h>
// clang-format on

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>

#include <cstdint>
#include <cstring>
#include <fstream>
#include <iterator>
#include <memory>
#include <string>
#include <variant>
#include <vector>

namespace {

using flutter::EncodableMap;
using flutter::EncodableValue;

std::unique_ptr<flutter::MethodChannel<EncodableValue>> g_channel;
// PlaySound reads the file name while it plays: keep it.
std::wstring g_path;

std::wstring Wide(const std::string& utf8) {
  if (utf8.empty()) return std::wstring();
  int size = MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), nullptr, 0);
  std::wstring out(size, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, utf8.data(), static_cast<int>(utf8.size()), out.data(), size);
  return out;
}

std::string Utf8(const wchar_t* wide) {
  int size = WideCharToMultiByte(CP_UTF8, 0, wide, -1, nullptr, 0, nullptr, nullptr);
  if (size <= 1) return std::string();
  std::string out(size - 1, '\0');
  WideCharToMultiByte(CP_UTF8, 0, wide, -1, out.data(), size, nullptr, nullptr);
  return out;
}

// The endpoint ID of the system's default for calls: Windows has one of its
// own, which on a Bluetooth headset is the side with the microphone.
EncodableValue DefaultForCalls(EDataFlow flow) {
  EncodableValue id;
  IMMDeviceEnumerator* devices = nullptr;
  if (FAILED(CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL, IID_PPV_ARGS(&devices)))) return id;
  IMMDevice* device = nullptr;
  if (SUCCEEDED(devices->GetDefaultAudioEndpoint(flow, eCommunications, &device))) {
    LPWSTR text = nullptr;
    if (SUCCEEDED(device->GetId(&text))) {
      id = EncodableValue(Utf8(text));
      CoTaskMemFree(text);
    }
    device->Release();
  }
  devices->Release();
  return id;
}

// DRV_QUERYFUNCTIONINSTANCEID(SIZE): the endpoint ID of a waveOut device.
constexpr UINT kQueryEndpointSize = DRV_RESERVED + 18;
constexpr UINT kQueryEndpoint = DRV_RESERVED + 17;

// The outputs waveOut knows now, each with its endpoint ID and real index.
std::vector<SoundOutput> Outputs() {
  return SoundOutputs(
      waveOutGetNumDevs(),
      [](unsigned i) -> std::optional<std::wstring> {
        ULONG size = 0;
        auto device = reinterpret_cast<HWAVEOUT>(static_cast<UINT_PTR>(i));
        if (waveOutMessage(device, kQueryEndpointSize, reinterpret_cast<DWORD_PTR>(&size), 0) != MMSYSERR_NOERROR ||
            size == 0) {
          return std::nullopt;
        }
        std::wstring id(size / sizeof(wchar_t), L'\0');
        if (waveOutMessage(device, kQueryEndpoint, reinterpret_cast<DWORD_PTR>(id.data()), size) != MMSYSERR_NOERROR) {
          return std::nullopt;
        }
        id.resize(wcsnlen(id.c_str(), id.size()));
        return id;
      },
      [](unsigned i) -> std::optional<std::wstring> {
        WAVEOUTCAPSW caps{};
        if (waveOutGetDevCapsW(i, &caps, sizeof(caps)) != MMSYSERR_NOERROR) return std::nullopt;
        return std::wstring(caps.szPname);
      });
}

// A sound on a chosen output (#1291): the WAV's samples through waveOut,
// looped by the device itself. PlaySound knows only the default output.
HWAVEOUT g_out = nullptr;
WAVEHDR g_header{};
std::vector<char> g_samples;

void StopOutput() {
  if (g_out == nullptr) return;
  waveOutReset(g_out);
  waveOutUnprepareHeader(g_out, &g_header, sizeof(g_header));
  waveOutClose(g_out);
  g_out = nullptr;
  g_header = WAVEHDR{};
  g_samples.clear();
}

// Plays the PCM WAV at [path] on output [index]; false when the file or the
// device will not, so the caller plays it on the default instead.
bool PlayOnOutput(const std::wstring& path, UINT index, bool loop) {
  std::ifstream file(path, std::ios::binary);
  std::vector<char> bytes((std::istreambuf_iterator<char>(file)), std::istreambuf_iterator<char>());
  if (bytes.size() < 12 || std::string(bytes.data(), 4) != "RIFF" || std::string(bytes.data() + 8, 4) != "WAVE") {
    return false;
  }
  WAVEFORMATEX format{};
  bool have_format = false;
  size_t data_at = 0, data_size = 0;
  for (size_t at = 12; at + 8 <= bytes.size();) {
    std::string id(bytes.data() + at, 4);
    uint32_t size = *reinterpret_cast<const uint32_t*>(bytes.data() + at + 4);
    size_t body = at + 8;
    if (body + size > bytes.size()) size = static_cast<uint32_t>(bytes.size() - body);
    if (id == "fmt " && size >= 16) {
      std::memcpy(&format, bytes.data() + body, 16);
      format.cbSize = 0;
      have_format = true;
    } else if (id == "data") {
      data_at = body;
      data_size = size;
    }
    at = body + size + (size & 1);
  }
  if (!have_format || data_size == 0 || format.wFormatTag != WAVE_FORMAT_PCM) return false;
  if (waveOutOpen(&g_out, index, &format, 0, 0, CALLBACK_NULL) != MMSYSERR_NOERROR) {
    g_out = nullptr;
    return false;
  }
  g_samples.assign(bytes.begin() + data_at, bytes.begin() + data_at + data_size);
  g_header = WAVEHDR{};
  g_header.lpData = g_samples.data();
  g_header.dwBufferLength = static_cast<DWORD>(g_samples.size());
  if (loop) {
    g_header.dwFlags = WHDR_BEGINLOOP | WHDR_ENDLOOP;
    g_header.dwLoops = 0xFFFFFFFF;
  }
  if (waveOutPrepareHeader(g_out, &g_header, sizeof(g_header)) != MMSYSERR_NOERROR ||
      waveOutWrite(g_out, &g_header, sizeof(g_header)) != MMSYSERR_NOERROR) {
    StopOutput();
    return false;
  }
  return true;
}

// A call recording or a voicemail, from memory (desktop_audio_channel.dart):
// its own handle on the default output, so a ring plays beside it.
HWAVEOUT g_memory_out = nullptr;
WAVEHDR g_memory_header{};
std::vector<uint8_t> g_memory;

void StopMemory() {
  if (g_memory_out != nullptr) {
    waveOutReset(g_memory_out);
    waveOutUnprepareHeader(g_memory_out, &g_memory_header, sizeof(g_memory_header));
    waveOutClose(g_memory_out);
    g_memory_out = nullptr;
  }
  g_memory_header = WAVEHDR{};
  // Nothing of the conversation stays behind
  if (!g_memory.empty()) SecureZeroMemory(g_memory.data(), g_memory.size());
  g_memory.clear();
}

MMRESULT PlayMemory(const std::vector<uint8_t>& pcm, int rate, int channels) {
  StopMemory();
  if (pcm.empty()) return MMSYSERR_NOERROR;
  WAVEFORMATEX format{};
  format.wFormatTag = WAVE_FORMAT_PCM;
  format.nChannels = static_cast<WORD>(channels);
  format.nSamplesPerSec = static_cast<DWORD>(rate);
  format.wBitsPerSample = 16;
  format.nBlockAlign = static_cast<WORD>(channels * 2);
  format.nAvgBytesPerSec = format.nSamplesPerSec * format.nBlockAlign;
  MMRESULT code = waveOutOpen(&g_memory_out, WAVE_MAPPER, &format, 0, 0, CALLBACK_NULL);
  if (code != MMSYSERR_NOERROR) {
    g_memory_out = nullptr;
    return code;
  }
  g_memory = pcm;
  g_memory_header.lpData = reinterpret_cast<LPSTR>(g_memory.data());
  g_memory_header.dwBufferLength = static_cast<DWORD>(g_memory.size());
  code = waveOutPrepareHeader(g_memory_out, &g_memory_header, sizeof(g_memory_header));
  if (code == MMSYSERR_NOERROR) code = waveOutWrite(g_memory_out, &g_memory_header, sizeof(g_memory_header));
  if (code != MMSYSERR_NOERROR) StopMemory();
  return code;
}

// The ring that plays on a chosen output, watched once a second: unplugged,
// or no longer taking the sound, it goes on on the system's own output.
std::wstring g_device;
bool g_looped = false;
UINT_PTR g_watch = 0;

unsigned long PlayDefault() {
  DWORD flags = SND_FILENAME | SND_ASYNC | SND_NODEFAULT | (g_looped ? SND_LOOP : 0);
  if (PlaySoundW(g_path.c_str(), nullptr, flags)) return 0;
  const DWORD code = GetLastError();
  return code != 0 ? code : 1;
}

RingSinks Sinks() {
  return RingSinks{
      []() { return FindSoundOutput(Outputs(), g_device); },
      [](unsigned index) { return PlayOnOutput(g_path, index, g_looped); },
      []() { StopOutput(); },
      []() { return PlayDefault(); },
  };
}

void StopWatch() {
  if (g_watch != 0) KillTimer(nullptr, g_watch);
  g_watch = 0;
}

void CALLBACK WatchRing(HWND, UINT, UINT_PTR, DWORD) {
  if (g_out == nullptr) {
    StopWatch();
    return;
  }
  MMTIME position{};
  position.wType = TIME_BYTES;
  const bool write_failed = waveOutGetPosition(g_out, &position, sizeof(position)) != MMSYSERR_NOERROR;
  unsigned long error = 0;
  switch (KeepRinging(Sinks(), write_failed, &error)) {
    case RingRoute::kChosen:
      return;
    case RingRoute::kDefault:
      StopWatch();
      g_channel->InvokeMethod("fellBack", nullptr);
      return;
    case RingRoute::kNone:
      StopWatch();
      g_channel->InvokeMethod("failed", std::make_unique<EncodableValue>(static_cast<int64_t>(error)));
      return;
  }
}

}  // namespace

void RegisterDesktopSoundChannel(flutter::BinaryMessenger* messenger) {
  g_channel = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      messenger, "org.neopbx.app/desktop_sound", &flutter::StandardMethodCodec::GetInstance());
  g_channel->SetMethodCallHandler([](const flutter::MethodCall<EncodableValue>& call,
                                     std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
    const auto* args = std::get_if<EncodableMap>(call.arguments());
    if (call.method_name() == "play" && args != nullptr) {
      auto path = args->find(EncodableValue("path"));
      auto loop = args->find(EncodableValue("loop"));
      if (path == args->end() || !std::holds_alternative<std::string>(path->second)) {
        result->Error("bad_args", "path");
        return;
      }
      bool looped = loop != args->end() && std::holds_alternative<bool>(loop->second) &&
                    std::get<bool>(loop->second);
      StopWatch();
      PlaySoundW(nullptr, nullptr, 0);
      StopOutput();
      g_path = Wide(std::get<std::string>(path->second));
      g_looped = looped;
      // A chosen output that is still there plays it, found by its endpoint
      // ID; one that is gone, or will not take the sound, rings on the
      // system's own output, never silent, and the answer says so. A ring
      // on the chosen output is watched while it plays (WatchRing).
      auto device = args->find(EncodableValue("device"));
      bool chosen = device != args->end() && std::holds_alternative<std::string>(device->second);
      g_device = chosen ? Wide(std::get<std::string>(device->second)) : std::wstring();
      unsigned long error = 0;
      switch (StartRing(Sinks(), chosen, &error)) {
        case RingRoute::kChosen:
          if (looped) g_watch = SetTimer(nullptr, 0, 1000, WatchRing);
          result->Success(EncodableValue(EncodableMap{{EncodableValue("fallback"), EncodableValue(false)}}));
          return;
        case RingRoute::kDefault:
          result->Success(EncodableValue(EncodableMap{{EncodableValue("fallback"), EncodableValue(chosen)}}));
          return;
        case RingRoute::kNone:
          result->Error("play_failed", "PlaySound refused the file", EncodableValue(static_cast<int64_t>(error)));
          return;
      }
    } else if (call.method_name() == "stop") {
      StopWatch();
      PlaySoundW(nullptr, nullptr, 0);
      StopOutput();
      result->Success();
    } else if (call.method_name() == "playPcm" && args != nullptr) {
      auto pcm = args->find(EncodableValue("pcm"));
      auto rate = args->find(EncodableValue("rate"));
      auto channels = args->find(EncodableValue("channels"));
      if (pcm == args->end() || !std::holds_alternative<std::vector<uint8_t>>(pcm->second) || rate == args->end() ||
          !std::holds_alternative<int32_t>(rate->second) || channels == args->end() ||
          !std::holds_alternative<int32_t>(channels->second)) {
        result->Error("bad_args", "pcm, rate, channels");
        return;
      }
      const MMRESULT code = PlayMemory(std::get<std::vector<uint8_t>>(pcm->second), std::get<int32_t>(rate->second),
                                       std::get<int32_t>(channels->second));
      if (code == MMSYSERR_NOERROR) {
        result->Success();
      } else {
        result->Error("play_failed", "waveOut refused the audio", EncodableValue(static_cast<int64_t>(code)));
      }
    } else if (call.method_name() == "stopPcm") {
      StopMemory();
      result->Success();
    } else if (call.method_name() == "devices") {
      flutter::EncodableList list;
      const auto outputs = Outputs();
      const auto labels = SoundOutputLabels(outputs);
      for (size_t i = 0; i < outputs.size(); i++) {
        list.push_back(EncodableValue(EncodableMap{{EncodableValue("id"), EncodableValue(Utf8(outputs[i].id.c_str()))},
                                                   {EncodableValue("name"), EncodableValue(Utf8(labels[i].c_str()))}}));
      }
      result->Success(EncodableValue(list));
    } else if (call.method_name() == "defaults") {
      result->Success(EncodableValue(EncodableMap{{EncodableValue("microphone"), DefaultForCalls(eCapture)},
                                                  {EncodableValue("speaker"), DefaultForCalls(eRender)}}));
    } else {
      result->NotImplemented();
    }
  });
}
