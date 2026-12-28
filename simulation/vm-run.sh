#!/bin/bash
# vm-run.sh SCENARIO   one throwaway virtual machine: no network, no disk, no USB of this computer
# QEMU and KERNEL can name another qemu-system-x86_64 or kernel image.
vm=$(dirname "$(dirname "$(readlink -f "$0")")")/build/vm; s=${1:?scenario}
kernel=${KERNEL:-/usr/lib/modules/$(uname -r)/vmlinuz}; [ -r "$kernel" ] || kernel=/boot/vmlinuz-$(uname -r)
timeout -k 5 110 "${QEMU:-qemu-system-x86_64}" -machine q35,accel=kvm -cpu host -smp 2 -m 640 -nodefaults -no-user-config \
  -nographic -no-reboot -nic none -serial stdio -kernel "$kernel" -initrd "$vm/initramfs.cpio" \
  -append "console=ttyS0 quiet loglevel=4 panic=-1 rdinit=/init scenario=$s" < /dev/null > "$vm/$s.log" 2>&1
grep -aE 'SIM:' "$vm/$s.log" | tr -d '\r' > "$vm/$s.txt"
grep -E 'FAIL|RESULT' "$vm/$s.txt" || { echo "SIM: FAIL $s: no result"; tail -n 3 "$vm/$s.log"; }
