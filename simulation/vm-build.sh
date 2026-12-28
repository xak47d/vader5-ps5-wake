#!/bin/bash
# vm-build.sh   build the tool, the pretend controller and the file system of the virtual machine
# Needs go, zstd or xz (whatever packs your kernel modules) and cpio. The result holds pairing keys.
set -eu; umask 077
root=$(dirname "$(dirname "$(readlink -f "$0")")"); vm=$root/build/vm; fs=$vm/rootfs
for f in br23loader.bin SI-backup.bin SI-wake-image.bin; do [ -e "$root/private/$f" ] || { echo "private/$f is missing"; exit 1; }; done
make -s -C "$root" tool
rm -rf "$vm"; mkdir -p "$fs/modules" "$fs"/{proc,sys,dev,tmp}
(cd "$root/flasher" && CGO_ENABLED=0 go build -trimpath -o "$fs/init" ./cmd/vmsim)
for m in usb/usbip/usbip-core usb/usbip/vhci-hcd scsi/sg usb/storage/usb-storage; do
  n=$(basename $m).ko; from=/usr/lib/modules/$(uname -r)/kernel/drivers/$m.ko
  if [ -e "$from" ]; then cp "$from" "$fs/modules/$n"
  elif [ -e "$from.zst" ]; then zstd -dqf "$from.zst" -o "$fs/modules/$n"
  elif [ -e "$from.xz" ]; then xz -dc "$from.xz" > "$fs/modules/$n"
  else echo "kernel module $n not found"; exit 1; fi
  echo "$n" >> "$fs/modules/order"
done
cp "$root/build/si-tool" "$fs/tool"; cp "$root/private/br23loader.bin" "$fs/loader"
cp "$root/private/SI-backup.bin" "$fs/backup"; cp "$root/private/SI-wake-image.bin" "$fs/image"
(cd "$fs" && find . | cpio -o -H newc --quiet) > "$vm/initramfs.cpio"
