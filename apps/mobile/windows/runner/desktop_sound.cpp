#include "desktop_sound.h"
#include "desktop_sound_outputs.h"

// clang-format off
#include <windows.h>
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
      PlaySoundW(nullptr, nullptr, 0);
      StopOutput();
      g_path = Wide(std::get<std::string>(path->second));
      // A chosen output that is still there plays it, found by its endpoint
      // ID; one that is gone, or a file it will not take, rings on the
      // system's own output, never silent, and the answer says so.
      auto device = args->find(EncodableValue("device"));
      bool chosen = device != args->end() && std::holds_alternative<std::string>(device->second);
      if (chosen) {
        auto index = FindSoundOutput(Outputs(), Wide(std::get<std::string>(device->second)));
        if (index && PlayOnOutput(g_path, *index, looped)) {
          result->Success(EncodableValue(EncodableMap{{EncodableValue("fallback"), EncodableValue(false)}}));
          return;
        }
      }
      DWORD flags = SND_FILENAME | SND_ASYNC | SND_NODEFAULT | (looped ? SND_LOOP : 0);
      if (!PlaySoundW(g_path.c_str(), nullptr, flags)) {
        result->Error("play_failed", "PlaySound refused the file");
        return;
      }
      result->Success(EncodableValue(EncodableMap{{EncodableValue("fallback"), EncodableValue(chosen)}}));
    } else if (call.method_name() == "stop") {
      PlaySoundW(nullptr, nullptr, 0);
      StopOutput();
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
    } else {
      result->NotImplemented();
    }
  });
}
