# How it works

## The wake signal

A PS5 in rest mode keeps listening for its paired controllers over **classic** Bluetooth. A call (a "page") from a known address is enough to start it. The caller needs no pairing key: the laptop had none, and the console started.

So whatever wakes the PS5 has to do two things: use classic Bluetooth, and call from the address of a paired DualSense.

## The chips in the Vader 5 Pro

| Name in the firmware | Chip | Job |
| --- | --- | --- |
| Main | MH2113, Cortex-M3 | Buttons, USB, everything else |
| RF | Telink B80 | 2.4 GHz link to the dongle. Can send Bluetooth LE, not classic |
| **SI** | JieLi AC695x (BR23), pi32v2 processor | Bluetooth, NS mode, the lights, power reports |

Only SI speaks classic Bluetooth. In NS mode it poses as a Nintendo "Pro Controller", and when it is switched on it calls the last host it was paired with. Pointing that call at the PS5 is most of the work.

```mermaid
sequenceDiagram
    participant V as Vader, switch at NS
    participant P as PS5 in rest mode
    participant W as Wingman + dongle
    V->>P: Bluetooth call from the DualSense's address
    P->>P: starts
    P->>W: USB power
    Note over V: move the switch to the dongle end
    V->>W: plays over the 2.4 GHz link
```

## Why the stored address is not enough

SI keeps its own address as setting 102. In NS mode the program copies it and then overwrites the third byte with a fixed value:

```
1e0f7d8: r0 = 609
1e0f7dc: r1 = 233            ; E9
1e0f7de: b[r6+r0] = r1
```

Another mode uses E7 at the same place. Versions 3.5.1.4 and 3.6.0.5 both do this, so a firmware update doesn't help. The change replaces 233 with the third byte of the DualSense's address.

## The 31 bytes

| Step | Sector | Bytes | Content |
| --- | --- | --- | --- |
| settings | 0x7c000 | 14 | PS5 address in the last pairing record (116) and in the NS slot of the pairing table (119), two checksums |
| settings | 0x7e000 | 7 | DualSense address as the own address (102, stored reversed), one checksum |
| program | 0x12000 | 2 | The instruction above |
| program | 0x3000 | 8 | Four checksums: those of the program, its directory entry, the whole area and the header |

Up to 31 bytes: some may already have the right value.

## The flash

512 KiB, in 4 KiB sectors.

| Address | Content |
| --- | --- |
| 0x00000 | Start-up code (BR23UBOOT), runs at 0x4000 |
| 0x03000 | Program area: header, directory, `app.bin`, `cfg_tool.bin`. Runs at 0x1e000c0 |
| 0x7c000 | "VM": log of settings and pairings |
| 0x7e000 | "BTIF": own Bluetooth address |
| 0x7f000 | Last sector. Never written here |

**Scrambling.** The program area is XORed in blocks of 32 bytes. The keystream is a 16-bit shift register with polynomial 0x1021. Its start value is `0x5f0f ^ (offset / 4)`. Applying it twice gives the original back. See [`ufw.py`](../vader/ufw.py).

**Checksums.** CRC-16 with polynomial 0x1021 and start value 0. The header at 0x3000 covers itself and the whole area behind it. Each directory entry covers itself and its file.

**Settings.** Each entry has a 4-byte header: 8 bits checksum (the low byte of the CRC-16 of the payload), 12 bits id, 12 bits length. New values are appended, and the last one counts.

| Id | Content |
| --- | --- |
| 102 | Own address, 6 bytes, reversed |
| 116 | Latest pairing: 16-byte key, 6-byte address |
| 119 | Pairing table: four slots of 22 bytes, one for each mode. Slot 1 is NS |

Both `make_image.py` and the tool require that entry 116 equals slot 1. Otherwise the latest pairing was not made in NS mode, and the change would hit the wrong record.

## What the chip checks when it starts

The start-up code checks **only the 32-byte header at 0x3000**. It does not check the program behind it. A valid header with a damaged program would run and hang.

So the writer uses this order:

1. Erase the header sector.
2. Erase, write and read back the code sector.
3. Write the header sector without its 32 header bytes, and read it back.
4. Write the 32 bytes.

If the write is cut off at any point, the header is invalid and the start-up code hands control back to the chip's ROM. The ROM has a USB mode. Whether that mode is reachable through the cable of this controller is not known.

## Getting into the update mode

This took the longest. SI is not on the USB cable in normal use, Main is.

1. The computer sends Main a service request: HID frame `5a a5 1f 03 02 24 …` on the configuration interface.
2. Main connects the USB line to SI, and tells SI to enter the update mode **four seconds later**.
3. SI appears as a Pro Controller, `057e:2009`.
4. When the order comes, SI looks at one bit. If it is clear, SI **silently ignores the order**:

   ```
   1e0436a: r0 = [r8+308]
   1e0436e: if ((r0 & 128) == 0) goto 1e043fc
   1e04372: r0 = 2
   1e04374: call 21127f0        ; ROM: remember "update mode"
   ```

5. If it is set, SI restarts as a USB disk, `4c4a:2342`, "BR23 UBOOT1.00".

That bit is set only when a computer sends SET_CONFIGURATION. So the computer must have recognised SI as a Pro Controller within those four seconds.

Linux doesn't manage that by itself:

- The line changes hands without a disconnect, so Linux keeps talking to the old device.
- The old device uses 8-byte packets on endpoint 0, SI uses 64. Asking SI for its full descriptor then fails with error -75.
- The Vader's mouse interface is polled all the time. After a second of errors, Linux starts resetting the port again and again.

The tool handles it in this order ([`quiet_linux.go`](../flasher/internal/si/quiet_linux.go), [`entry_linux.go`](../flasher/internal/si/entry_linux.go)):

1. Detach the Vader's drivers, so that nothing polls it.
2. Set the port quirk `USB_PORT_QUIRK_OLD_SCHEME`. Linux then asks for 8 bytes first, sees the new packet size and enumerates SI properly.
3. Send the request and reset the port once or twice, at moments that differ for each of the four tries (first 1.3 and 2.2 seconds after the request).
4. Put the quirk back as soon as something new appears.

A good run looks like this:

```
   1.3 s: port reset
   1.5 s: port shows ""
   1.6 s: port shows "057e:2009 101"
   3.9 s: port shows ""
   4.5 s: port shows "4c4a:2342 102"
```

## Talking to the chip

In the update mode the chip takes vendor commands wrapped in SCSI. A small program, `br23loader.bin`, is uploaded to its memory first.

| Command | Meaning |
| --- | --- |
| `FB 06`, `FB 08` | Write memory, run it |
| `FD 07`, `FD 05` | Read memory, read flash |
| `FC 0A`, `FC 14`, `FC 13` | Flash id, buffer size, checksum of a range |
| `FB 01`, `FB 04` | Erase a 4 KiB sector, write 256 bytes |
| `FC 0C` | Restart |

## What protects the controller

- The tool accepts only the known versions, start-up code and program.
- The image may differ from the backup only in the 31 known bytes and must be exactly what the tool would make itself.
- Before each step, everything outside the four sectors and the settings log must equal the backup, and the program must be the original or the changed one.
- The last check before the USB port lets an erase or write through only for the listed sectors, and only with bytes from the old or the new image.
- Every sector is read back twice. After the last one, the whole chip is compared before the restart.
- If a write fails, the previous bytes go back. If that fails too, the chip is not restarted.
- Ctrl-C and a closed terminal don't stop a write halfway.

## Changes to the flasher

`flasher/` starts as an exact copy of upstream v0.4.0. The history of this repository shows each change on top of it.

| File | Change |
| --- | --- |
| `internal/si/wake.go` | New: the `wake` command with its checks |
| `internal/si/quiet_linux.go` | New: drivers, port quirk, timed reset |
| `internal/si/entry_linux.go` | Uses them, and reports what the port shows |
| `internal/si/backup.go` | Accepts Main 7.1.5.0 with SI 3.5.1.4 and RF 1.0.2.6, tries up to four times |
| `internal/si/read_linux.go` | A separate, narrower write check for `wake` |
| `internal/simchip`, `cmd/vmsim` | New: the pretend chip and controller for the tests |

One upstream rule was relaxed: upstream refuses to work when other devices share the USB bus. This version prints a warning instead, because the laptop's built-in devices share its only usable bus. Don't plug or unplug anything while it runs.
