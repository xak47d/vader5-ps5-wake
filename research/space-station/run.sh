#!/bin/bash
# run.sh PROGRAM.exe [ARGS]   run a Windows program with Steam's Proton, in this folder's own prefix
here=$(dirname "$(readlink -f "$0")"); steam=$(readlink -f "$HOME/.steam/steam"); apps="$steam/steamapps/common"
export STEAM_COMPAT_CLIENT_INSTALL_PATH=$steam STEAM_COMPAT_DATA_PATH=$here/prefix STEAM_COMPAT_APP_ID=0 SteamAppId=0 SteamGameId=0
export STEAM_COMPAT_MOUNTS="$here" STEAM_COMPAT_INSTALL_PATH="$here" WINEDEBUG=${WINEDEBUG:--all} PROTON_ENABLE_HIDRAW=${PROTON_ENABLE_HIDRAW:-0x37D7/0x2401}
mkdir -p "$here/prefix"
exec "$apps/SteamLinuxRuntime_4/run" -- "$apps/Proton - Experimental/proton" "${VERB:-run}" "$@"
