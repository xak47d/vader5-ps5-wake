# Guide

The full path from an unmodified Vader 5 Pro to one that wakes the PS5. Nothing is written to the controller before step 7.

## What can go wrong

- **The changed program doesn't start.** The main chip waits for this chip to report that the controller is switched on, so the whole Vader might stay off. The way into the update mode needs the program running, so the cable may not help either. This did not happen on the one controller it was tried on.
- **The cable or power fails during the write.** The writer erases the program's header first and writes it last, so the chip never runs a half-written program. In the simulation the backup could always be put back. On a real controller this recovery has not been tested.
- **The PS5 forgets the DualSense.** The Vader has the DualSense's address but not its pairing key. Connecting the DualSense by USB cable once pairs it again.
- **An existing Switch pairing is lost.** Step 4 replaces it.

## 1. Prepare the computer

You need Linux, Python 3 with PyGObject, Go 1.27.3 or newer, `qemu-system-x86_64` with KVM, `cpio`, and root rights. Then:

```sh
git clone https://github.com/xak47d/vader5-ps5-wake.git
cd vader5-ps5-wake
chmod 700 private
make tool test
vader/get-loader.sh
git clone https://github.com/tidelands/pi32v2-isa.git build/pi32v2-isa
git -C build/pi32v2-isa checkout 3fc7609
```

`get-loader.sh` downloads a small program that runs in the chip's memory. It comes from [jl-uboot-tool](https://github.com/kagaimiq/jl-uboot-tool), and the script checks its hash.

If you use a Brook Wingman, [update it](wingman.md) now or later. The wake-up does not depend on it.

## 2. Read the two addresses

1. Connect the DualSense to the PS5 wirelessly, so that the PS5 is the last host it knows.
2. Plug the DualSense into the computer with a USB cable.

```sh
laptop/ps5_wake.py learn
```

This saves the DualSense's and the PS5's Bluetooth address to `private/ps5.json`. It doesn't change the DualSense.

If it keeps waiting, your user may not be allowed to open the DualSense. Run it with `sudo`, then `sudo chown $USER private/ps5.json`.

## 3. Prove that the PS5 wakes

This makes the computer pose as the DualSense for a moment. It only works with an Intel Bluetooth adapter. You can skip it with another adapter, but then you find out at the very end whether the PS5 reacts.

1. Unplug the DualSense and leave it off.
2. Put the PS5 in rest mode and wait until its light is solid orange.

```sh
sudo laptop/ps5_wake.py check   # does the adapter accept the address command?
sudo laptop/ps5_wake.py wake
```

The PS5 should start. The computer's Bluetooth drops for a few seconds and then has its own address again.

| Result | Meaning |
| --- | --- |
| `console answered` | It worked |
| `page timeout` | The PS5 didn't hear it. Move closer |
| `adapter refused` or `did not apply it` | This adapter can't change its address |

## 4. Pair the Vader in NS mode

The Vader needs a saved NS pairing, because the change replaces the address in it. Pair it with the computer:

```sh
laptop/vader_ns_test.py run
```

1. Set the switch on the back to **NS** and turn the Vader on.
2. Hold the round **FN** key and the logo button for 3 seconds until the blue light blinks fast.
3. Wait for `PAIRED`. The Vader may switch off by itself.
4. Turn it on with the logo button only, wait 15 seconds, turn it off. Do this twice.

You should see `CALLED BY THE VADER` twice. That is the behaviour everything else depends on: in NS mode the Vader calls its last host by itself.

Don't pair it with anything else in between. The image builder checks that the latest pairing is the NS one.

## 5. Back up the chip

1. Turn the Vader off and unplug its dongle.
2. Set the switch to the **dongle** end.
3. Connect the Vader to the computer with a data cable and turn it on.

```sh
sudo vader/si.sh versions
sudo vader/si.sh backup
```

The versions must be Main 7.1.5.0, SI 3.5.1.4 and RF 1.0.2.6. The backup reads all 512 KiB twice, compares both, and restarts the controller. It writes nothing to the flash.

**Copy `private/SI-backup.bin` to a second place.** It is the only way back. Keep it private, because it holds pairing keys.

Getting into the update mode can take several tries. The tool asks up to four times.

## 6. Build and test the image

```sh
vader/make_image.py
simulation/check_image.py build/pi32v2-isa
simulation/bootsim.py build/pi32v2-isa
make simulate
```

| Command | What you should see |
| --- | --- |
| `make_image.py` | At most 31 changed bytes, in sectors 0x3000, 0x12000, 0x7c000 and 0x7e000 |
| `check_image.py` | `ok` on every line |
| `bootsim.py` | The image with settings and program starts, and its address is `the DualSense's` |
| `make simulate` | `all 15 passed` |

`make simulate` also records the hashes of the tested files. `si.sh` refuses to rehearse or write with any other files.

## 7. Write the settings

Use mains power. Don't plug or unplug anything while a command runs.

```sh
sudo vader/si.sh rehearse settings   # writes nothing
sudo vader/si.sh write settings
sudo vader/si.sh rehearse settings   # now: "nothing to change"
```

The rehearsal must list 0x7c000 and 0x7e000 only. This step stores the two addresses. It doesn't touch the program, so it is the low-risk half. The Vader can't wake the PS5 yet.

Check that the controller still turns on and plays before you continue. The last command ends with `exit 1`, which is normal when there is nothing to change.

## 8. Write the program

This is the step with the real risk.

```sh
sudo vader/si.sh rehearse program    # writes nothing
sudo vader/si.sh write program
sudo vader/si.sh rehearse program    # now: "nothing to change"
```

The rehearsal must list 0x3000 and 0x12000 only. After the write, the tool compares the whole chip before it restarts the controller.

**If the output says `WAKE_STAY`, keep the cable in.** The flash may be incomplete, and the chip was left in its update mode on purpose. Put the backup back with the port from that line:

```sh
sudo vader/si.sh rescue /sys/devices/...
```

## 9. Try it

1. Unplug the Vader and turn it off. Turn the DualSense off too.
2. Put the PS5 in rest mode and wait a minute.
3. Set the switch to **NS** and turn the Vader on. The PS5 should start within 15 seconds.
4. Slide the switch all the way to the **dongle** end and play.

Then remove the test pairing from the computer:

```sh
laptop/vader_ns_test.py forget
```

## Undo everything

Connect the Vader as in step 5, then:

```sh
sudo vader/si.sh rehearse restore
sudo vader/si.sh write restore
```

This puts the whole backup back, including the settings from that day. It passed in the simulation. On the real controller it was never needed, but the changed Vader still enters the update mode, which is what a restore depends on.
