# Wake a PS5 with a Flydigi Vader 5 Pro

Turn the Vader on and the PS5 starts. No Home Assistant, no extra board, and no USB port that stays powered while the console rests.

The Vader has a Nintendo Switch mode, and Switch controllers use classic Bluetooth, the same kind the PS5 listens to in rest mode. This project changes 31 bytes in the controller's Bluetooth chip. In Switch mode it then calls the PS5, using the Bluetooth address of a DualSense the console already knows.

It also has a Linux updater for the Brook Wingman P5, the adapter that lets the Vader play on the PS5.

**Status:** done on one controller on 2026-12-28. It wakes the PS5 from rest mode and plays through the Wingman. Waking a console that is fully off has not been tried.

> [!WARNING]
> **This can kill your controller.** The changed program runs in a chip that the rest of the Vader depends on, and nobody has tested a recovery on real hardware for a chip that no longer starts. Read [what can go wrong](docs/guide.md#what-can-go-wrong) before you write anything.

## Daily use

| You want to | Switch on the back |
| --- | --- |
| Wake the PS5 | **NS** end. Turn the Vader on and wait up to 15 seconds |
| Play | **dongle** end, all the way past the middle |

Keep the DualSense off while the Vader wakes the console, because both now use the same Bluetooth address.

These would break the wake-up:

- updating the Vader in Flydigi Space Station
- pairing in NS mode (round **FN** key + logo, with the switch at NS)
- a factory reset (**FN** + Select + Start for 5 seconds)

Something not working? See [troubleshooting](docs/troubleshooting.md).

## Will it work on mine?

The tool checks all of this and refuses anything else.

| Part | Needed |
| --- | --- |
| Controller | Flydigi Vader 5 Pro with Main 7.1.5.0, SI 3.5.1.4 and RF 1.0.2.6 |
| Console | PS5 with a DualSense paired to it |
| Computer | Linux with Bluetooth. Used here: Arch-based, kernel 7.3, Intel Bluetooth |
| Adapter to play | Brook Wingman P5, or anything else that takes the Vader's dongle |

**Don't update the Vader first.** Newer SI versions behave the same way, but the change is only written for 3.5.1.4.

## Start here

| Document | What it covers |
| --- | --- |
| [Guide](docs/guide.md) | Every step, from the addresses to the finished controller, and how to undo it |
| [How it works](docs/how-it-works.md) | The wake signal, the chip, the 31 bytes, the way into the update mode |
| [Process](docs/process.md) | How it was worked out, including the wrong turns |
| [Testing](docs/testing.md) | What was simulated, what ran on real hardware, what is still unknown |
| [Wingman firmware](docs/wingman.md) | Updating the adapter on Linux and the protocol behind it |
| [Troubleshooting](docs/troubleshooting.md) | Lights, switch positions, pairing, recovery |

## What is in here

| Folder | Content |
| --- | --- |
| [`vader/`](vader) | Builds the changed image and runs the tool on the controller |
| [`flasher/`](flasher) | The tool, in Go: [flydigi-vader-5-pro-flasher](https://github.com/savely-krasovsky/flydigi-vader-5-pro-flasher) v0.4.0 plus the `wake` command. [What changed](docs/how-it-works.md#changes-to-the-flasher) |
| [`laptop/`](laptop) | Wake the PS5 from a laptop, read the addresses, test the Vader's NS mode |
| [`wingman/`](wingman) | Firmware updater for the Brook Wingman |
| [`simulation/`](simulation) | A pretend controller in a virtual machine and the chip's start-up code in a simulator |
| [`research/`](research) | Tools and dead ends along the way |
| `private/` | Your addresses, keys and backup. Git ignores it |

```sh
make tool       # build the tool
make test       # self-tests and unit tests
make simulate   # the real program against a pretend controller
```

## Not included

Your own data never belongs in this repository: the flash backup and the image made from it contain Bluetooth pairing keys. Firmware from Flydigi, Brook and JieLi is not included either. [THIRD_PARTY.md](THIRD_PARTY.md) lists those files with their sources and checksums.

## Licence and credits

[MIT](LICENSE), except for the parts listed in [THIRD_PARTY.md](THIRD_PARTY.md). This builds on work by Savely Krasovsky (flasher and open Vader firmware), kagaimiq (JieLi tools), the pi32v2-isa authors, and FreeTHX and JordiMa (PS5 wake over Bluetooth).

Not affiliated with Sony, Flydigi, Brook, Nintendo or JieLi.
