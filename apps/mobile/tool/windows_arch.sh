#!/usr/bin/env bash
# Prints this Windows computer's own processor, x64 or arm64: what Flutter builds for here. Git Bash itself
# may run in x64 emulation on ARM and then says x64, so the registry is asked.
set -euo pipefail

key='HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
case "$(MSYS2_ARG_CONV_EXCL='*' reg query "$key" /v PROCESSOR_ARCHITECTURE)" in
  *ARM64*) echo arm64 ;;
  *AMD64*) echo x64 ;;
  *) echo "windows_arch.sh: neither x64 nor ARM64" >&2; exit 1 ;;
esac
