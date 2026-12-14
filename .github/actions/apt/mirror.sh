#!/usr/bin/env bash
# Points apt at Canonical's own archive instead of the runner's Azure
# mirror. The Azure mirror sends at times 40 kB/s for minutes, so a
# download that ran out of time is tried once more from the other one.
# Change nothing else: the suites, components and keys stay as they are.
#
#   mirror.sh             (needs sudo)
set -euo pipefail

files=()
for f in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources /etc/apt/apt-mirrors.txt; do
    if [ -f "$f" ] && grep -q 'azure\.archive\.ubuntu\.com' "$f"; then
        files+=("$f")
    fi
done
if [ "${#files[@]}" -eq 0 ]; then
    echo "No source names azure.archive.ubuntu.com; apt's sources stay as they are."
    exit 0
fi
sudo sed -i 's#azure\.archive\.ubuntu\.com#archive.ubuntu.com#g' "${files[@]}"
echo "apt now fetches from archive.ubuntu.com (${files[*]})."
