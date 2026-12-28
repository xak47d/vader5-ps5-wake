# Research

Side tools and dead ends, kept because they explain decisions in [the process](../docs/process.md). You don't need any of this to use the project.

| Folder | Content |
| --- | --- |
| [`si-firmware/`](si-firmware) | Take the SI chip's programs out of a backup or a `.ufw` file, list them, and search the listing |
| [`ha-beacon/`](ha-beacon) | Radio firmware that signals a helper such as Home Assistant. Never flashed |
| [`space-station/`](space-station) | Flydigi's own updater library under Proton. Never run on a controller |
| [`scans/`](scans) | Small scripts for reading Bluetooth scan logs and Brook's update server |

## Reading the SI firmware

```sh
git clone https://github.com/tidelands/pi32v2-isa.git build/pi32v2-isa
cd research/si-firmware
./extract.py ../../private/SI-backup.bin ../../build/si
./disassemble.py ../../build/pi32v2-isa ../../build/si/app.bin 1e000c0 > ../../build/si/app.lst
./disassemble.py ../../build/pi32v2-isa ../../build/si/uboot.bin 4000 > ../../build/si/uboot.lst
./query.py ../../build/si/app.lst 1e0f7d8-1e0f7e4 c1e035a2
```

`imm_table.py` made [`vader/r1imm.json`](../vader/r1imm.json). `checksum_rules.py` shows how the unknown checksums were found by trying every candidate. It can also print a chance hit; the right rule for the header is the one that starts at 32 with start value 0, which fits version 3.6.0.5 as well.

The programs and listings contain Flydigi's and JieLi's code. Keep them out of the repository.

## The Home Assistant beacon

`wake-beacon.patch` applies to [flydigi-vader-5-pro-fw](https://github.com/savely-krasovsky/flydigi-vader-5-pro-fw) at commit `d4e65399ae75634da441c61aa1a1ad5a55b77ba3`. A short tap on Home, with no dongle answering, sends a [BTHome](https://bthome.io) button press over Bluetooth LE for 3 seconds. Home Assistant would hear it and wake the PS5.

It passes the firmware's emulator tests and 11 test functions of its own, and Home Assistant's decoder reads the signal. **It has never run on a controller.** A radio firmware that can't run its own USB update can only be replaced with a Telink programmer. It is also built on RF 1.0.4.8, which is newer than the version this project needs.

| Script | What it does |
| --- | --- |
| `dump_adv.py FW_DIR OUT.json` | Collects the sent packets from the emulator |
| `decode_bthome.py OUT.json` | Decodes them with Home Assistant's `bthome-ble` package |
| `modes.py`, `who_writes.py` | Compare the radio's modes and find who changes a register |

## Space Station under Proton

`jlrun.c` loads Flydigi's `jl_firmware_upgrade_x64.dll` and passes its commands on to a disk. Its `query` and `rehearse` modes block every erase and write. Wine gives the library no usable answer about the disk's type, so `jlrun` makes that one up from the disk's own data.

- Build: `zig cc -target x86_64-windows-gnu -O2 -o jlrun.exe jlrun.c`
- Space Station 4.2.2.3 goes into `prefix/` next to the scripts, installed with `run.sh`.
- `simulate.sh` tries it on a pretend disk made by the kernel's `scsi_debug` module.
