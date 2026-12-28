# Process

How this was worked out, in one long session with Claude Code on 2026-12-27 and 2026-12-28. The wrong turns are included, because several of them look convincing at first.

## 1. The Wingman update

The starting question was simple: is the Wingman P5 up to date, and can it start the PS5?

- Brook's web updater doesn't support Linux, so its JavaScript was read and [the protocol rewritten](wingman.md) in Python.
- **Wrong turn:** V1.0.0.11 looked like the latest version, because Brook's download page says so. The updater's server had V1.0.4.1 BETA.
- The adapter was updated. No release note mentions waking a PS5, and it doesn't.

## 2. Waking from the laptop

Other projects wake a PS5 by calling it from the address of its DualSense. An Intel Bluetooth adapter can change its own address, so a laptop could try it.

`ps5_wake.py` read both addresses from the DualSense over USB, posed as it, and called. **The PS5 started.** From here on the signal was known. The open question was what should send it.

## 3. Ideas that were dropped

| Idea | Why it was dropped |
| --- | --- |
| A key on the laptop, or an ESP32 with a button | Works, but the controller alone should do it |
| Home Assistant hears the Vader in Bluetooth mode and wakes the PS5 | The Vader was not heard, and it needs a helper that is always on |
| Watch for the Wingman's own Bluetooth signal to stop | Needs the PS5's USB ports powered around the clock. That ruled it out |
| New radio firmware: a tap on Home sends a Bluetooth LE signal to a helper | Written and tested in an emulator, never flashed. Still needs a helper. See [`research/ha-beacon`](../research/ha-beacon) |

**Wrong turn:** the conclusion at this point was that the Vader can't wake the PS5 by itself, because its radio chip has no classic Bluetooth. That overlooked the second chip.

## 4. The Nintendo Switch mode

Switch controllers use classic Bluetooth, and the Vader has a Switch mode. Two things had to be true: the Vader must call its last host without being asked, and its address must be changeable.

`vader_ns_test.py` paired the Vader with the laptop as if it were a Switch. The first attempt failed because the Vader still knew a Switch and kept calling it. FN + logo at the NS position forced a new pairing. After that the Vader was turned on twice, and **called the laptop both times** within a few seconds. The laptop never started a connection.

This pairing replaced a Nintendo console stored in the Vader.

## 5. Reading the chip

- The vendor's example code for this chip family stores the Bluetooth address as six bytes of data, setting 102.
- A public disassembler for this unusual processor, [pi32v2-isa](https://github.com/tidelands/pi32v2-isa), made the program readable. It was run in a sandbox.
- The first look was at version 3.6.0.5, which is public. The controller turned out to have 3.5.1.4.
- **Wrong turn:** "update the Vader first". Flydigi's Space Station is a Windows program, so it was made to run under Proton, up to a pretend disk in memory. See [`research/space-station`](../research/space-station). It was never run on the controller, because the next finding made it pointless.
- A read-only copy of the flash showed that the address on the air is not the stored one. The third byte differs.
- **Wrong turn:** an instruction at the measured offset looked like the cause, but it was data misread as code. Following the address through memory led to the real place, `1e0f7dc`. Both versions have it.

So the plan needed one changed instruction besides the settings, and the risk went up with it.

## 6. A closer look at the risk

The chip had been called the "display chip" until then, a name taken from the open firmware's notes. The Vader 5 Pro has no screen. Checking what the chip really does showed that Main waits for it at power-on. A program that doesn't start could leave the whole controller dead, and might take the way into the update mode with it.

Three decisions came out of that:

1. Build the writer and test it on a simulated chip first.
2. Write the settings and the program as separate steps, with a check in between.
3. Compare the whole chip before letting it restart.

## 7. The simulated chip

Running the chip's own start-up code in a simulator showed that it checks only the 32-byte header. An early version of the writer could have left a valid header in front of a half-written program. It now [erases the header first and writes it last](how-it-works.md#what-the-chip-checks-when-it-starts).

The simulator also produced the Bluetooth address that had been heard from the real Vader, a good sign that it follows the hardware.

## 8. The missed update mode

The first rehearsal on the real controller missed the update mode, and later ones missed it four times out of four. The backup the day before had worked at once.

- **First idea:** Linux's drivers disturb the chip. Detaching them stopped a storm of port resets, but the tool still didn't get in.
- **Then the disassembly:** the chip ignores the order unless the computer has configured it, and Linux never noticed that another chip had taken over the cable.
- **Fix:** a [timed port reset with the old enumeration order](how-it-works.md#getting-into-the-update-mode). The pretend controller was rebuilt to follow the decoded rules. The old tool failed against it, like on the hardware, and the new one passed.

After that, every run got in on the first or second try. No failed try wrote anything.

## 9. Writing

The settings went first: 21 bytes, compared, checked again after a restart. Then the program: 10 bytes, the same way. The controller started with the changed program and still entered the update mode, so the way back stayed open.

**The PS5 started when the Vader was turned on in NS mode.**

## 10. "The dongle isn't paired any more"

Right after that, the Vader no longer connected to its dongle. It blinked gold for a minute and switched off.

The lights are controlled by the same chip, so the answer was in the disassembly: gold means dongle *or* Bluetooth. The switch was in the middle position. One more click, and it connected without pairing.

## What was changed

| Where | What | How to undo it |
| --- | --- | --- |
| Vader, SI chip | 31 bytes in 4 sectors | `sudo vader/si.sh write restore` |
| Vader, NS mode | The pairing with a Nintendo console was replaced | Pair it again. This removes the PS5 wake-up |
| Wingman | V1.0.3.3 BETA to V1.0.4.1 BETA | Flash another version with `brook_fw.py` |
| Laptop | udev rule for the Wingman | `sudo rm /etc/udev/rules.d/70-brook-wingman.rules` |
