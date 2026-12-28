#!/bin/bash
# vm-all.sh   all scenarios with the real program against the pretend controller, JOBS (8) at a time.
# If all pass, the hashes of the four files go to private/tested.sha256. si.sh writes nothing without it.
here=$(dirname "$(readlink -f "$0")"); root=$(dirname "$here"); cd "$root" || exit 1
rm -f private/tested.sha256
trap 'rm -rf build/vm/rootfs build/vm/initramfs.cpio' EXIT   # they hold the pairing keys
"$here/vm-build.sh" || exit 1
set -- normal normal2 power power-header kill ctrl-c fault fault2 missed never real real2 real3 backup backup2
results=$(printf '%s\n' "$@" | xargs -P "${JOBS:-8}" -n 1 "$here/vm-run.sh"); echo "$results"
good=$(grep -c 'RESULT .*: 0 failed' <<< "$results")
if [ "$good" != $# ] || grep -q FAIL <<< "$results"; then echo "$good of $# passed"; exit 1; fi
sha256sum build/si-tool private/br23loader.bin private/SI-backup.bin private/SI-wake-image.bin > private/tested.sha256
echo "all $# passed, recorded in private/tested.sha256"
