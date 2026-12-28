#!/bin/bash
# as_user.sh NODE MODE   (root) run jlrun on one disk node, as the normal user plus the one
# privilege Linux asks for before it passes a disk's own commands on (CAP_SYS_RAWIO).
set -eu
here=$(dirname "$(readlink -f "$0")"); node=$1; mode=$2; user=$(stat -c %U "$here"); home=$(getent passwd "$user" | cut -d: -f6)
case $node in /dev/sg[0-9]*) ;; *) echo "not an sg node"; exit 2;; esac
case $mode in query|rehearse|update) ;; *) echo "bad mode"; exit 2;; esac
v=$(tr -d ' ' < "/sys/class/scsi_generic/$(basename "$node")/device/vendor"); [ "$v" = BR23 ] || { echo "$node is '$v', not BR23"; exit 2; }
link="$here/prefix/pfx/dosdevices/x:"
owner=0:0
trap 'rm -f "$link" "$link:"; chown "$owner" "$node" 2>/dev/null || true' EXIT
owner=$(stat -c %u:%g "$node"); chown "$user" "$node"; ln -sfn "$node" "$link:"; ln -sfn /var/empty "$link"; chown -h "$user" "$link" "$link:"
cd "$here/prefix/pfx/drive_c/Program Files/Flydigi Space Station/firmware"
setpriv --reuid "$user" --regid "$(id -g "$user")" --init-groups --inh-caps=+sys_rawio --ambient-caps=+sys_rawio --bounding-set=-all,+sys_rawio \
  env -i HOME="$home" USER="$user" PATH=/usr/bin LANG=C.UTF-8 XDG_RUNTIME_DIR="/run/user/$(id -u "$user")" \
  "$here/host-run.sh" jlrun.exe "$mode" X 'bin\controller\f5\5.0\si_chip_V3605.ufw' </dev/null
