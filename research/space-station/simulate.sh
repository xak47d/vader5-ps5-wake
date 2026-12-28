#!/bin/bash
# simulate.sh   (root) try the launcher on a pretend 8 MB disk in memory that says it is the chip
here=$(dirname "$(readlink -f "$0")")
modprobe sg; modprobe scsi_debug dev_size_mb=8 inq_vendor=BR23 inq_product=UBOOT1.00 inq_rev=1.00 || exit 1
sleep 1; for d in /sys/class/scsi_generic/sg*; do grep -q scsi_debug "$d/device/../../scsi_host/host"*/proc_name 2>/dev/null && node=/dev/$(basename "$d"); done
echo "pretend disk: ${node:-not found}"
for m in query rehearse; do echo "--- $m"; timeout 40 "$here/as_user.sh" "$node" $m; echo "exit $?"; done
sleep 1; modprobe -r scsi_debug && echo "pretend disk removed"
