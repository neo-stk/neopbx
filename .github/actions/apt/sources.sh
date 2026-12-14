#!/usr/bin/env bash
# Leaves the runner image's Microsoft feeds out of apt's sources: no job
# installs from them, and packages.microsoft.com answered 403 for 26.04,
# which failed "apt-get update" and the job with it (#1464). Then adds
# Ubuntu's own archive when the image lacks it. Some ubuntu-26.04 images
# (20261207) list only packages.microsoft.com, so "apt-get install" finds
# none of Ubuntu's packages ("Unable to locate package").
#
#   sources.sh            (needs sudo)
set -euo pipefail

for source in /etc/apt/sources.list.d/*.{list,sources}; do
    if [ -f "$source" ] && grep -qE '^[^#]*https?://packages\.microsoft\.com/' "$source"; then
        sudo mv "$source" "$source.disabled"
    fi
done

if grep -rqsE --include='*.list' --include='*.sources' '^[^#]*(archive\.ubuntu\.com|ports\.ubuntu\.com|apt-mirrors\.txt|mirror\+file:)' \
    /etc/apt/sources.list /etc/apt/sources.list.d/; then
    exit 0
fi

# shellcheck source=/dev/null
. /etc/os-release
codename="${VERSION_CODENAME:?no VERSION_CODENAME in /etc/os-release}"
case "$(dpkg --print-architecture)" in
amd64 | i386)
    archive=http://azure.archive.ubuntu.com/ubuntu/
    security=http://security.ubuntu.com/ubuntu/
    ;;
*)
    archive=http://ports.ubuntu.com/ubuntu-ports/
    security=$archive
    ;;
esac
keyring=/usr/share/keyrings/ubuntu-archive-keyring.gpg
echo "::warning::This runner's image has no Ubuntu archive in apt's sources; adding $archive for $codename."
sudo tee /etc/apt/sources.list.d/ubuntu-archive.sources >/dev/null <<EOF
Types: deb
URIs: $archive
Suites: $codename $codename-updates $codename-backports
Components: main restricted universe multiverse
Signed-By: $keyring

Types: deb
URIs: $security
Suites: $codename-security
Components: main restricted universe multiverse
Signed-By: $keyring
EOF
