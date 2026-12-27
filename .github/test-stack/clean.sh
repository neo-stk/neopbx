#!/bin/bash
# Removes what call test runs left behind when they were killed: every
# container and network the sandbox labelled, and the config writer test's
# containers and networks. A run that ends normally removes its own.
set -euo pipefail

if [ $# -gt 0 ]; then
    echo "clean.sh takes no arguments and removes what the comment at its top says. Nothing was removed." >&2
    exit 2
fi

containers=$(docker ps -aq --filter label=io.neopbx.sandbox.run)
containers+=" $(docker ps -aq --filter name=^neopbx-astconf-test-)"
networks=$(docker network ls -q --filter label=io.neopbx.sandbox.run)
networks+=" $(docker network ls -q --filter name=^neopbx-astconf-test-)"
for c in $containers; do docker rm -f "$c" > /dev/null; done
for n in $networks; do docker network rm "$n" > /dev/null; done
# The run folders of its Asterisks, by the run's id of ten digits
rm -rf "${TMPDIR:-/tmp}"/neopbx-calls-??????????-*
echo "clean.sh: removed $(wc -w <<<"$containers") containers and $(wc -w <<<"$networks") networks"
