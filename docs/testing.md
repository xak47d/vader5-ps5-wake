# Testing

## On real hardware

One Vader 5 Pro, one PS5, one Wingman P5, on 2026-12-27 and 2026-12-28.

| What | Result |
| --- | --- |
| Wingman update to V1.0.4.1 BETA | Checksum confirmed by the adapter |
| Wake from the laptop with the DualSense's address | PS5 started from rest mode |
| Vader in NS mode calls its last host by itself | Yes, two of two |
| Backup of the SI chip | Two equal reads, controller back to normal |
| Rehearsal, settings | In update mode on the second try, nothing written |
| Write, settings | 21 bytes in 130 ms, whole chip compared, still there after a restart |
| Rehearsal, program | First try, only the two expected sectors |
| Write, program | 10 bytes in 217 ms, whole chip compared, controller started, still there after a restart |
| Update mode with the changed program | Still works |
| Wake from the Vader | PS5 started from rest mode |
| Playing through the dongle and Wingman afterwards | Works |

The tool that did this is in the history of this repository: the commit "flasher: add the wake command, as it was run on the controller". Built from there with Go 1.27.5, the binary is identical to the one that was used, with SHA-256 `b2d331d3…27e9`.

**Changed since then, and only tested in the simulation:** four tries for `backup`, one launcher script instead of three, new file locations, and the extra check in `make_image.py`. The new image builder makes exactly the image that is on the real controller.

## In the simulation

**`make simulate`** starts the real program in virtual machines. Each has a real Linux kernel, a pretend Vader on a virtual USB port, and nothing from the host. The results are in [`vm.txt`](../simulation/results/vm.txt).

| Scenarios | What happens |
| --- | --- |
| `normal`, `normal2` | Rehearse, write and restore all stages. Program before settings is refused |
| `real`, `real2`, `real3` | The way into the update mode as decoded from the chip, with its four-second window and packet sizes |
| `missed`, `never` | The update mode is missed twice, or never comes |
| `backup`, `backup2` | The backup, at once and on the third try |
| `power`, `power-header` | The cable is pulled in the middle of a write |
| `kill`, `ctrl-c` | The tool is killed or interrupted in the middle of a write |
| `fault`, `fault2` | A write fails, loses its answer, stops halfway, or leaves a wrong bit |

**`make test`** runs the write logic against the same pretend chip, without USB. These tests need your files in `private/` and are skipped without them.

- One fault of every kind at every command of every write, and at samples of the final comparison: about 5,500 runs. Each ended complete, or was restored afterwards.
- 4,000 runs with several random faults, also during a repair.
- Flash cells that never take the new value.
- Changed, damaged or foreign files and chips, all refused before the first erase.

**`simulation/bootsim.py`** runs the chip's own start-up code from each flash image in a pi32v2 simulator. After that it runs the part of the program that sets the Bluetooth address. The results are in [`startup.txt`](../simulation/results/startup.txt). With the original flash it gives the address that had been heard from the real Vader, so it matches the hardware there.

**`simulation/check_image.py`** checks the image again with separate code and a real disassembler.

## What the simulation got wrong

The first pretend controller entered the update mode whenever it was asked. The real one didn't, four times in a row. The scenarios `real`, `real2` and `real3` were written after decoding why. The earlier tool fails all four tries against them, as it did on the hardware.

## Still unknown

- Whether a controller with a broken program can be reached over the cable at all.
- `write restore` and `rescue` on a real controller.
- Waking a PS5 that is fully off.
- Any other firmware version, or a second controller with this one. The tool accepts one hash for the start-up code and program. It should be the same on every Vader with SI 3.5.1.4, but only one was available.
