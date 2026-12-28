# Troubleshooting

## Switch and lights

Seen from one end to the other, the switch has three positions: **dongle, Bluetooth, NS**. The middle one is easy to hit by accident, and it blinks in the same colour as the dongle position.

| Light while waiting | Position |
| --- | --- |
| Gold | Dongle **or** Bluetooth |
| Blue | NS |
| Green | Flashplay |

| Blinking | Meaning |
| --- | --- |
| Slow | Looking for the device it knows |
| Fast | Pairing mode, nothing has answered yet |

The Vader switches itself off after 60 seconds without a connection. These lights are from SI 3.5.1.4.

## The buttons

**FN** is the small round key, marked with an "O".

| Buttons | Switch position | Effect |
| --- | --- | --- |
| FN + logo, 3 s | Dongle | Forgets the dongle and pairs again |
| FN + logo, 3 s | Bluetooth | Resets the Bluetooth pairing |
| FN + logo, 3 s | NS | **Overwrites the PS5.** The wake-up is gone |
| FN + Select + Start, 5 s | – | **Factory reset.** Would likely break the wake-up. Not tried here |

## The Vader doesn't connect to its dongle

1. Slide the switch all the way to the dongle end. One click away from NS is Bluetooth, which never looks for the dongle.
2. With the PS5 on, unplug the Wingman and dongle and plug them back in.
3. Press the logo button once and wait 10 seconds. It usually connects without pairing.
4. If it doesn't, hold the Vader next to the dongle and press FN + logo for 3 seconds. The dongle accepts a new pairing only after it gets power, until a known controller talks to it.

## The PS5 doesn't wake

- The DualSense must be off.
- The PS5 must be in rest mode, and in the same room.
- The light must be **blue**. Gold means the switch is not at NS.
- Did you update the Vader, pair it in NS mode, or reset it? Then the change is gone. See below.
- Try `sudo laptop/ps5_wake.py wake`. If that doesn't wake the PS5 either, the DualSense was paired again and the addresses need a new look.

## The wake-up stopped after an update, a pairing or a reset

`sudo vader/si.sh rehearse settings` shows what differs from the image without writing.

- **After pairing in NS mode or a reset:** pair the Vader with the computer in NS mode (guide, step 4), so that the record to change exists and is the latest. Then run `rehearse settings` and `write settings` again.
- **After an SI firmware update:** the tool refuses, because it only knows SI 3.5.1.4.

None of these cases has been tried on real hardware.

## The DualSense stopped connecting

Plug it into the PS5 with a USB cable once. That pairs it again with the same address, so the Vader keeps working.

## The tool

| Message | What to do |
| --- | --- |
| `no update mode … Nothing was written` | Normal for single tries. After four, unplug the Vader, turn it on again and repeat |
| `nothing to change` | The chip already holds this. The command ends with `exit 1` |
| `not the files that passed the simulation` | Something was rebuilt. Run `make simulate` again |
| `the latest pairing was not made in NS mode` | Pair the Vader in NS mode once (guide, step 4) |
| `the chip differs from the backup at …` | Something else on the chip changed since the backup. Don't force it |
| `WAKE_STAY port=…` | Keep the cable in and run `sudo vader/si.sh rescue` with that port |
| The controller shows up on USB but nothing uses it | Unplug and replug it. An interrupted try can leave its drivers detached |
