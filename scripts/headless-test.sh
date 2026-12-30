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
test -n "$runtime" && test ! -e "$runtime"
if ./headless.sh bash -c 'exit 23'; then
    echo 'lost child exit code' >&2
    exit 1
else
    test "$?" -eq 23
fi
