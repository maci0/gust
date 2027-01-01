#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$2" = gust-gcc-fixture && test "$3" = -- || exit 2
if test -f "$FIXTURE_ROOT/down"; then exit 75; fi
mkdir -p "$FIXTURE_ROOT/worker"
cd "$FIXTURE_ROOT/worker"
exec env -i HOME="$PWD" PATH=/usr/bin:/bin LC_ALL=C sh -c "$4"
