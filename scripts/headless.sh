#!/usr/bin/env bash
set -euo pipefail

unset DISPLAY WAYLAND_DISPLAY WAYLAND_SOCKET XAUTHORITY MIR_SOCKET
unset DBUS_SESSION_BUS_ADDRESS SESSION_MANAGER PULSE_SERVER
runtime=$(mktemp -d)
trap 'rm -rf "$runtime"' EXIT
export XDG_RUNTIME_DIR="$runtime"
export WINEPREFIX="$runtime/wine"
export SDL_AUDIODRIVER=dummy
export QT_QPA_PLATFORM=offscreen

if [[ ${1:-} == --gamescope ]]; then
    shift
    unset SDL_VIDEODRIVER QT_QPA_PLATFORM
    gamescope --backend headless -- "$@"
else
    export SDL_VIDEODRIVER=dummy
    "$@"
fi
