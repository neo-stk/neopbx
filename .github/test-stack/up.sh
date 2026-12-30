#!/usr/bin/env bash
# Seeded NeoPBX servers for the browser tests and for screenshots, the
# same on a developer's machine and in CI. It builds nothing: <bin dir>
# holds neopbx-server (built with the web app embedded) and devseed. See
# docs/test-stack.md.
#
#   up.sh start <name> <bin dir> [NEOPBX_SETTING=value ...]
#                          start a server seeded with Fernhill IT on a free
#                          port of 127.0.0.1 and print its address
#   up.sh stop <name>      stop it and remove its folder and database
#   up.sh restart <name> [seconds]
#                          stop the server as an update does (SIGTERM),
#                          wait the seconds (0), start it again on the same
#                          port and data, and print its address
#   up.sh reset <name>     put its data back to the seed and start it again
#                          on the same port (SQLite only)
#   up.sh url <name>       print its address
#   up.sh secrets <name>   print its secrets folder
#   up.sh mail <name>      print the folder its mails go to
#   up.sh logs <name>      print the end of its log, without lines that
#                          could carry a secret
#
# Environment of start:
#   STACK_DB=postgres      PostgreSQL in a container named neopbx-<name>-pg
#                          instead of SQLite
#   STACK_SEED=0           no seed: a new server for the first-run setup
#   STACK_SESSION_LIMIT=off
#                          1000 sessions per account instead of 10, for
#                          suites that sign the same account in many times
#   FAKEIDP_BROWSER_URL    the address browsers reach the fake provider at,
#                          when a proxy is in front of it (a dev instance)
#
# The folder is ${RUNNER_TEMP:-$TMPDIR}/neopbx-stack-<name>: data/ (the
# database and the server's secret), secrets/ (e2e_password and the second
# factor of e2e_second_factor, mode 0700), mail/ (every mail the server
# sends, one JSON file each; nothing goes to a mail server),
# logs/server.log, env (the server's settings) and url.
#
# A seeded instance also runs "devseed fake-idp": a fake OpenID Connect
# provider and LDAP directory on free ports of 127.0.0.1, which the seed
# points the provider Fernhill Login and the directory at, and a fake
# NeoDesk the lookup provider "NeoDesk" asks, and a fake Discord the seeded
# bot talks to. The provider's address is in idp_url.
set -euo pipefail

cmd="${1:-}"
name="${2:-}"
if [ -z "$cmd" ] || [ -z "$name" ]; then
    sed -n '2,42p' "$0"
    exit 2
fi
if ! [[ "$name" =~ ^[a-z0-9][a-z0-9-]{0,40}$ ]]; then
    echo "up.sh: a name is lower-case letters, digits and dashes" >&2
    exit 2
fi
base="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
dir="$base/neopbx-stack-$name"
pg="neopbx-$name-pg"

running() {
    [ -f "$dir/pid" ] && kill -0 "$(cat "$dir/pid")" 2>/dev/null
}

# A port nothing listens on, below the range the kernel hands out for
# outgoing connections and binds on port 0: a port from that range can be
# taken by any socket between this check and the server's start (#733).
# Above the test Asterisk's RTP ports (10082 to 10999). Each port is held
# in a file of $ports until its stack stops, so stacks that start at the
# same time never get the same one.
ports="$base/neopbx-stack-ports"
free_port() {
    mkdir -p "$ports"
    python3 - "$ports" "$name" <<'PY'
import os, random, socket, sys

held, owner = sys.argv[1], sys.argv[2]
high = 32768
try:
    with open("/proc/sys/net/ipv4/ip_local_port_range") as f:
        high = min(high, int(f.read().split()[0]))
except (OSError, ValueError, IndexError):
    pass
for _ in range(500):
    port = random.randint(20000, high - 1)
    path = os.path.join(held, str(port))
    try:
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o644)
    except FileExistsError:
        continue
    os.write(fd, owner.encode() + b"\n")
    os.close(fd)
    s = socket.socket()
    try:
        s.bind(("127.0.0.1", port))
    except OSError:
        os.unlink(path)
        continue
    finally:
        s.close()
    print(port)
    sys.exit(0)
sys.exit("up.sh: no free port from 20000 to %d" % (high - 1))
PY
}

release_ports() {
    [ -d "$ports" ] || return 0
    # grep finds nothing when the stack holds no port
    grep -lx -- "$name" "$ports"/* 2>/dev/null | xargs -r rm -f || true
}

rand() {
    head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n'
}

stop_idp() {
    if [ -f "$dir/idp.pid" ]; then
        kill -TERM "$(cat "$dir/idp.pid")" 2>/dev/null || true
    fi
}

stop() {
    stop_idp
    if [ -f "$dir/releases.pid" ]; then
        kill -TERM "$(cat "$dir/releases.pid")" 2>/dev/null || true
    fi
    if running; then
        pid="$(cat "$dir/pid")"
        kill -TERM "$pid" 2>/dev/null || true
        for _ in $(seq 1 30); do
            kill -0 "$pid" 2>/dev/null || break
            sleep 0.5
        done
        kill -KILL "$pid" 2>/dev/null || true
    fi
    docker rm -f -v "$pg" >/dev/null 2>&1 || true
    rm -rf "$dir"
    release_ports
}

# Starts the stopped server again with the same settings, data and port and
# prints its address
run_again() {
    (
        set -a
        # shellcheck disable=SC1091
        . "$dir/env"
        set +a
        cd "$dir"
        nohup setsid "$(cat "$dir/bin")/neopbx-server" >>"$dir/logs/server.log" 2>&1 </dev/null &
        echo $! >"$dir/pid"
    )
    url="$(cat "$dir/url")"
    for _ in $(seq 1 300); do
        if curl -sf -o /dev/null "$url/api/health"; then
            echo "$url"
            return 0
        fi
        running || break
        sleep 0.1
    done
    echo "up.sh: the server did not start again:" >&2
    tail -n 30 "$dir/logs/server.log" >&2 || true
    return 1
}

case "$cmd" in
    start)
        bin="${3:?up.sh start <name> <bin dir>}"
        shift 3
        for f in neopbx-server devseed; do
            if [ ! -x "$bin/$f" ]; then
                echo "up.sh: $bin/$f is missing or not executable" >&2
                exit 2
            fi
        done
        bin="$(cd "$bin" && pwd)"
        if running; then
            echo "up.sh: $name is running already; stop it first" >&2
            exit 1
        fi
        stop
        mkdir -p "$dir/data" "$dir/secrets" "$dir/logs" "$dir/mail"
        chmod 700 "$dir" "$dir/secrets" "$dir/mail"
        port="$(free_port)"
        # Read once: grep -q in a pipe would end the writer early, which
        # pipefail counts as a failure
        template="$("$bin/neopbx-server" env template 2>/dev/null || true)"
        {
            echo "NEOPBX_HOST=127.0.0.1"
            echo "NEOPBX_PORT=$port"
            echo "NEOPBX_DATA_DIR=$dir/data"
            echo "NEOPBX_TIMESYNC=off"
            # 443 takes a right the runner does not have, and Admin home would say so
            echo "NEOPBX_SITES_TUNNEL_PORT=0"
            # The suites send everything from one address
            echo "NEOPBX_RATE_LIMIT_API=1000000"
            echo "NEOPBX_RATE_LIMIT_READ=1000000"
            echo "NEOPBX_RATE_LIMIT_WRITE=1000000"
            echo "NEOPBX_RATE_LIMIT_LOGIN=1000000"
            echo "NEOPBX_RATE_LIMIT_SECOND_FACTOR=1000000"
            echo "NEOPBX_ADDRESS_MAX_FAILURES=100000"
            if [ "${STACK_SESSION_LIMIT:-}" = "off" ]; then
                echo "NEOPBX_SESSIONS_PER_ACCOUNT=1000"
            fi
            # No Asterisk next to a test server, once the server knows the setting
            if grep -q '^#\? *NEOPBX_ASTERISK=' <<<"$template"; then
                echo "NEOPBX_ASTERISK=off"
            fi
            # Uploaded greetings go where Asterisk would read them
            echo "NEOPBX_ASTERISK_SPOOL_DIR=$dir/spool"
            # Mails go into a folder the tests read, never to a mail server
            if grep -q '^#\? *NEOPBX_MAIL_SINK_DIR=' <<<"$template"; then
                echo "NEOPBX_MAIL_SINK_DIR=$dir/mail"
            fi
            # Reset links are built only from the console address
            if grep -q '^#\? *NEOPBX_PUBLIC_URL=' <<<"$template"; then
                echo "NEOPBX_PUBLIC_URL=http://127.0.0.1:$port"
            fi
            if grep -q '^#\? *NEOPBX_UPDATE_SOURCE=' <<<"$template"; then
                release_port="$(free_port)"
                mkdir -p "$dir/feed"
                printf '[]\n' >"$dir/feed/releases"
                nohup setsid python3 -m http.server "$release_port" --bind 127.0.0.1 --directory "$dir/feed" \
                    >>"$dir/logs/releases.log" 2>&1 </dev/null &
                echo $! >"$dir/releases.pid"
                source_url="http://127.0.0.1:$release_port"
                echo "NEOPBX_UPDATE_SOURCE=$source_url"
                echo "NEOPBX_UPDATE_CHECK=off"
                echo "NEOPBX_INSTALL_KIND=native"
            fi
            # The disk is shared, so its fill level would decide which
            # events the event log holds
            if grep -q '^#\? *NEOPBX_DISK_EVENTS=' <<<"$template"; then
                echo "NEOPBX_DISK_EVENTS=off"
            fi
            # No status schedule: the seed's schedule would change a status
            # at 12:00, 13:00 and 18:00, so the answers would depend on the
            # hour a run spans (#848)
            if grep -q '^#\? *NEOPBX_STATUS_SCHEDULE=' <<<"$template"; then
                echo "NEOPBX_STATUS_SCHEDULE=off"
            fi
            # No scheduled backups: one made while a run goes on puts a
            # second backup "By the schedule" next to the seeded one
            if grep -q '^#\? *NEOPBX_BACKUP_SCHEDULE=' <<<"$template"; then
                echo "NEOPBX_BACKUP_SCHEDULE=off"
            fi
            # No sound packs: every stack hears the same, whatever the
            # machine has installed
            if grep -q '^#\? *NEOPBX_SOUND_PACKS_DIR=' <<<"$template"; then
                echo "NEOPBX_SOUND_PACKS_DIR=$dir/sound-packs"
            fi
        } >"$dir/env"
        for setting in "$@"; do
            if ! [[ "$setting" =~ ^NEOPBX_[A-Z0-9_]+=.*$ ]]; then
                echo "up.sh: $setting is no NEOPBX_NAME=value" >&2
                exit 2
            fi
            echo "$setting" >>"$dir/env"
        done
        if [ "${STACK_DB:-sqlite}" = "postgres" ]; then
            password="$(rand)"
            pgport="$(free_port)"
            # The data lives in memory: a test database needs no volume, and
            # an anonymous one would stay behind after docker rm
            docker run -d --name "$pg" -e POSTGRES_PASSWORD="$password" -p "127.0.0.1:$pgport:5432" \
                --tmpfs /var/lib/postgresql/data mirror.gcr.io/library/postgres:17-alpine >/dev/null
            for _ in $(seq 1 60); do
                docker exec "$pg" pg_isready -U postgres -h 127.0.0.1 >/dev/null 2>&1 && break
                sleep 1
            done
            if ! docker exec "$pg" pg_isready -U postgres -h 127.0.0.1 >/dev/null 2>&1; then
                echo "up.sh: PostgreSQL did not start" >&2
                exit 1
            fi
            echo "NEOPBX_DATABASE_URL=postgres://postgres:$password@127.0.0.1:$pgport/postgres?sslmode=disable" >>"$dir/env"
            # Backups need pg_dump and psql of the server's version: the
            # ones of its image, on the host's network
            mkdir -p "$dir/pgbin"
            for tool in pg_dump psql; do
                printf '#!/bin/sh\nexec docker run --rm -i --network host -e PGPASSWORD -e PGCONNECT_TIMEOUT -e PGAPPNAME mirror.gcr.io/library/postgres:17-alpine %s "$@"\n' \
                    "$tool" >"$dir/pgbin/$tool"
                chmod 755 "$dir/pgbin/$tool"
            done
            echo "NEOPBX_POSTGRES_BIN_DIR=$dir/pgbin" >>"$dir/env"
        fi
        chmod 600 "$dir/env"
        (
            set -a
            # shellcheck disable=SC1091
            . "$dir/env"
            set +a
            # grep reads the whole list: with -q it stops early, devseed gets
            # SIGPIPE, and pipefail makes the test fail now and then.
            if [ "${STACK_SEED:-1}" != "0" ] && "$bin/devseed" steps | grep '^identity ' >/dev/null; then
                idp_port="$(free_port)"
                ldap_port="$(free_port)"
                neodesk_port="$(free_port)"
                discord_port="$(free_port)"
                nohup setsid "$bin/devseed" fake-idp "$dir/secrets" "127.0.0.1:$idp_port" "127.0.0.1:$ldap_port" "127.0.0.1:$neodesk_port" "127.0.0.1:$discord_port" \
                    >>"$dir/logs/idp.log" 2>&1 </dev/null &
                echo $! >"$dir/idp.pid"
                # devseed writes fake_ready last, once the provider, the
                # directory and the fake NeoDesk listen and their files are
                # written; the seed reads those files (#1938)
                for _ in $(seq 1 80); do
                    [ -e "$dir/secrets/fake_ready" ] && break
                    sleep 0.25
                done
                if [ ! -e "$dir/secrets/fake_ready" ]; then
                    echo "up.sh: the fake identity provider did not get ready in 20 seconds:" >&2
                    tail -n 20 "$dir/logs/idp.log" >&2 || true
                    exit 1
                fi
                export FAKEIDP_URL="http://127.0.0.1:$idp_port" FAKEIDP_LDAP="127.0.0.1:$ldap_port"
                export FAKENEODESK_URL="http://127.0.0.1:$neodesk_port"
                # The seeded bot talks to the fake, never to discord.com; a
                # restart reads it from the env file
                export NEOPBX_TEST_DISCORD_URL="http://127.0.0.1:$discord_port"
                echo "NEOPBX_TEST_DISCORD_URL=$NEOPBX_TEST_DISCORD_URL" >>"$dir/env"
                echo "$FAKEIDP_URL" >"$dir/idp_url"
            fi
            if [ "${STACK_SEED:-1}" != "0" ]; then
                "$bin/devseed" mark >>"$dir/logs/seed.log" 2>&1
                "$bin/devseed" seed "$dir/secrets" >>"$dir/logs/seed.log" 2>&1
            fi
            # What reset puts back: the seed, or a server nobody set up yet
            if [ "${STACK_DB:-sqlite}" != "postgres" ]; then
                (cd "$dir" && tar -cf seed.tar --exclude=./logs --exclude=./feed --exclude='./*.pid' --exclude=./seed.tar .)
            fi
            cd "$dir"
            echo "$bin" >"$dir/bin"
            nohup setsid "$bin/neopbx-server" >>"$dir/logs/server.log" 2>&1 </dev/null &
            echo $! >"$dir/pid"
        ) || {
            echo "up.sh: the seed failed:" >&2
            tail -n 20 "$dir/logs/seed.log" >&2 || true
            exit 1
        }
        url="http://127.0.0.1:$port"
        for _ in $(seq 1 120); do
            if curl -sf -o /dev/null "$url/api/health"; then
                if [ -f "$dir/releases.pid" ] && ! curl -fs -o /dev/null "$source_url/releases"; then
                    echo "up.sh: the local release list did not start" >&2
                    stop
                    exit 1
                fi
                echo "$url" >"$dir/url"
                echo "$url"
                exit 0
            fi
            if ! running; then
                break
            fi
            sleep 0.5
        done
        echo "up.sh: the server did not start:" >&2
        tail -n 30 "$dir/logs/server.log" >&2 || true
        exit 1
        ;;
    stop)
        stop
        ;;
    reset)
        if ! [ -f "$dir/seed.tar" ]; then
            echo "up.sh: $name has nothing to go back to (a stack on SQLite has)" >&2
            exit 1
        fi
        # Nothing it wrote is kept, so it need not stop in order
        if running; then
            pid="$(cat "$dir/pid")"
            kill -KILL "$pid" 2>/dev/null || true
            while kill -0 "$pid" 2>/dev/null; do sleep 0.05; done
        fi
        rm -rf "$dir/data" "$dir/mail" "$dir/spool" "$dir/offsite"
        tar -xf "$dir/seed.tar" -C "$dir"
        run_again
        ;;
    restart)
        # An update's restart (#2311): the same server, data and port, so the
        # apps and the SIP keeper find it again
        if ! running; then
            echo "up.sh: $name does not run" >&2
            exit 1
        fi
        pid="$(cat "$dir/pid")"
        kill -TERM "$pid"
        for _ in $(seq 1 120); do
            kill -0 "$pid" 2>/dev/null || break
            sleep 0.25
        done
        if kill -0 "$pid" 2>/dev/null; then
            echo "up.sh: the server did not stop in 30 seconds" >&2
            exit 1
        fi
        sleep "${3:-0}"
        run_again
        ;;
    url)
        cat "$dir/url"
        ;;
    secrets)
        echo "$dir/secrets"
        ;;
    mail)
        echo "$dir/mail"
        ;;
    logs)
        for f in "$dir"/logs/*.log; do
            [ -f "$f" ] || continue
            echo "== $(basename "$f")"
            # Every tab that closes writes a line of its own
            grep -v -F 'console events: failed to get reader' "$f" | tail -n 200 | grep -v -i -E 'password|secret|token' || true
        done
        ;;
    *)
        sed -n '2,42p' "$0"
        exit 2
        ;;
esac
