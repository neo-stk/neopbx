#!/usr/bin/env bash
# Starts the PostgreSQL the Go tests use, on port 5432, and gives them its
# address and the client tools for the backup tests through $GITHUB_ENV.
#
# A test server: its data in memory and no fsync, which a service container
# cannot be told. Each test copies a migrated template database (storetest),
# so the account may make databases. A backup restore holds over 6,000 locks
# in one transaction, about all the room a default server has, and the backup
# tests run four at once.
set -euo pipefail
image=mirror.gcr.io/library/postgres:17-alpine
"$(dirname "$0")/../retry.sh" 3 300 docker pull --quiet "$image"
docker run -d --name neopbx-test-pg -p 5432:5432 --tmpfs /var/lib/postgresql/data \
    -e POSTGRES_USER=neopbx -e POSTGRES_PASSWORD=neopbx -e POSTGRES_DB=neopbx_test \
    "$image" -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_locks_per_transaction=1024
up=
for _ in $(seq 1 60); do
    if docker exec neopbx-test-pg pg_isready -U neopbx -d neopbx_test -h 127.0.0.1 >/dev/null 2>&1; then
        up=1
        break
    fi
    sleep 1
done
if [ -z "$up" ]; then
    docker logs neopbx-test-pg
    exit 1
fi
# Backups of a PostgreSQL database need pg_dump and psql of the server's
# version: the ones in its container, where the server has the same address. A
# container of their own for each call took a second.
mkdir -p "$RUNNER_TEMP/pgbin"
for tool in pg_dump psql; do
    # shellcheck disable=SC2016 # the written script expands it
    printf '#!/bin/sh\nexec docker exec -i -e PGPASSWORD -e PGCONNECT_TIMEOUT -e PGAPPNAME neopbx-test-pg %s "$@"\n' "$tool" >"$RUNNER_TEMP/pgbin/$tool"
    chmod 755 "$RUNNER_TEMP/pgbin/$tool"
done
{
    echo "NEOPBX_TEST_POSTGRES_BIN_DIR=$RUNNER_TEMP/pgbin"
    echo "NEOPBX_TEST_POSTGRES_DSN=postgres://neopbx:neopbx@127.0.0.1:5432/neopbx_test?sslmode=disable"
} >>"$GITHUB_ENV"
