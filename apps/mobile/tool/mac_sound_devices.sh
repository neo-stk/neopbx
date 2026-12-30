#!/usr/bin/env bash
# Two virtual sound devices on a Mac runner, BlackHole 2ch and BlackHole 16ch: what is played on one is
# heard at its input side. With them come SwitchAudioSource and ffmpeg. Installs only what is missing.
set -euo pipefail

there() {
  local outputs
  outputs=$(SwitchAudioSource -a -t output 2>/dev/null) || return 1
  grep -qx 'BlackHole 2ch' <<<"$outputs" && grep -qx 'BlackHole 16ch' <<<"$outputs"
}
if there && command -v ffmpeg >/dev/null; then exit 0; fi

# One after the other: Homebrew's downloads side by side take each other's folder away
brew install --cask blackhole-2ch
brew install --cask blackhole-16ch
brew install switchaudio-osx ffmpeg
# The audio server takes new drivers at its start
sudo killall coreaudiod || true
for _ in $(seq 1 30); do
  if there; then exit 0; fi
  sleep 1
done
echo "mac_sound_devices.sh: the virtual devices did not come up" >&2
exit 1
