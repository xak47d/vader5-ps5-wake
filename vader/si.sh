#!/bin/bash
# si.sh versions                                read the Vader's firmware versions (nothing else)
# si.sh backup                                  copy the SI chip's whole flash to private/SI-backup.bin (read-only)
# si.sh rehearse settings|program|restore       do everything except writing
# si.sh write settings|program|restore          write to the SI chip (Bluetooth, NS mode, lights)
# si.sh rescue USB_PORT                         put the backup back on a chip that is already in USB mode
# Run as root. Order: backup, settings, check the controller, program. Keep the cable in.
set -u
cd "$(dirname "$(readlink -f "$0")")/.." || exit 1
usage() { sed -n 2,7p vader/si.sh; exit 2; }
tool=build/si-tool; owner=$(stat -c %u:%g private); found=
case "${1:-} ${2:-}" in
"versions "|"backup ") args=() ;;
"rehearse settings"|"rehearse program"|"rehearse restore") stage=$2; args=() ;;
"write settings"|"write program"|"write restore") stage=$2; args=(--write) ;;
"rescue /sys/"*) stage=restore; args=(--write --at "$2") ;;
*) usage ;;
esac
[ "$(id -u)" = 0 ] || { echo "needs root"; exit 1; }
[ -x $tool ] || { echo "build the tool first: make tool"; exit 1; }
[ "$1" = versions ] && { timeout 40 $tool inspect; exit; }

# The tool blocks newly plugged devices for some seconds and changes a setting of one USB port.
# Whatever happens, undo that.
quirks=$(grep -H . /sys/bus/usb/devices/*:1.0/*-port*/quirks 2>/dev/null)
undo() {
  for f in /sys/bus/usb/devices/usb*/interface_authorized_default; do [ "$(cat "$f")" = 1 ] || echo 1 > "$f"; done
  while IFS=: read -r a b c d; do f=$a:$b; v=$c; [ -n "$d" ] && f=$a:$b:$c v=$d
    [ ! -e "$f" ] || [ "$(cat "$f")" = "$v" ] || echo "$v" > "$f"; done <<< "$quirks"
}
trap undo EXIT
awake() { # The computer must not go to sleep in the middle.
  systemd-inhibit --what=sleep:shutdown:idle:handle-lid-switch --who="Vader" --why="working on the controller" "$@"
}

if [ "$1" = backup ]; then
  found=private/SI-backup.bin
  [ ! -e $found ] || { echo "$found already exists. Never replace the only copy of the original."; exit 1; }
  awake $tool backup-si private/br23loader.bin $found; code=$?
else
  sha256sum -c --quiet private/tested.sha256 || { echo "STOP: not the files that passed the simulation. Run: make simulate"; exit 3; }
  found=private/found-$(date +%Y%m%d-%H%M%S)-$stage.bin
  awake $tool wake "${args[@]}" "$stage" private/br23loader.bin private/SI-backup.bin private/SI-wake-image.bin "$found"; code=$?
fi
[ -e "$found" ] && chown "$owner" "$found" && chmod 600 "$found"
echo "exit $code"; exit $code
