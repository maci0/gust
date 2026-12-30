#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
runtime=$(
    DISPLAY=:999 WAYLAND_DISPLAY=unused WAYLAND_SOCKET=99 XAUTHORITY=/invalid \
        DBUS_SESSION_BUS_ADDRESS=invalid ./headless.sh bash -euc '
        test -z "${DISPLAY:-}${WAYLAND_DISPLAY:-}${WAYLAND_SOCKET:-}${XAUTHORITY:-}${DBUS_SESSION_BUS_ADDRESS:-}"
        test "$SDL_VIDEODRIVER" = dummy
        test -d "$XDG_RUNTIME_DIR"
        test "$WINEPREFIX" = "$XDG_RUNTIME_DIR/wine"
        printf "%s" "$XDG_RUNTIME_DIR"'
)
test -n "$runtime"
test ! -e "$runtime"
if ./headless.sh bash -c 'exit 23'; then
    echo 'lost child exit code' >&2
    exit 1
else
    test "$?" -eq 23
fi

# A runaway must hit the process limit, and nothing may outlive the wrapper.
# Skip this only where the wrapper cannot create a scope.
scoped=$(env -u GUST_HEADLESS_SCOPE ./headless.sh bash -c 'echo "${GUST_HEADLESS_SCOPE:-}"')
if [[ -n $scoped ]]; then
    marker=$((RANDOM + 40000)).$$
    if env -u GUST_HEADLESS_SCOPE GUST_HEADLESS_TASKS=40 ./headless.sh bash -c '
        # xargs stops at the first refused process. Bash would retry for seconds.
        seq 80 | xargs -P 80 -I{} setsid sleep "$1" &
        sleep 0.5
        test "$(pgrep -fc "^sleep $1")" -ge 80' runaway "$marker" 2>/dev/null; then
        echo 'the process limit did not apply' >&2
        exit 1
    fi
    for _ in {1..50}; do
        pgrep -f "^sleep $marker" >/dev/null || break
        sleep 0.1
    done
    if pgrep -f "^sleep $marker" >/dev/null; then
        pkill -f "^sleep $marker"
        echo 'a background process outlived the wrapper' >&2
        exit 1
    fi
else
    echo 'No systemd user session. Resource limits were not tested.'
fi
