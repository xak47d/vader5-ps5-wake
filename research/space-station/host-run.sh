#!/bin/bash
# host-run.sh PROGRAM.exe [ARGS]   the same prefix without Steam's container, which would drop the raw-disk privilege
here=$(dirname "$(readlink -f "$0")"); steam=$(readlink -f "${REAL_HOME:-$HOME}/.steam/steam"); p="$steam/steamapps/common/Proton - Experimental/files"
export WINEPREFIX=$here/prefix/pfx WINEDEBUG=${WINEDEBUG:--all} PATH="$p/bin:$PATH" WINEDLLOVERRIDES="winemenubuilder.exe=d;${WINEDLLOVERRIDES:-}"
exec "$p/bin/wine" "$@"
