# Brook Wingman P5 firmware on Linux

Brook's updater is a web page that doesn't support Linux. `wingman/brook_fw.py` speaks the same protocol. It was used on one Wingman P5 (part number `ZPV0J010`) to go from V1.0.3.3 BETA to V1.0.4.1 BETA.

A firmware update doesn't make the Wingman wake the PS5. None of Brook's release notes for this model mention it.

## Update

1. Allow your user to talk to the adapter in update mode:

   ```sh
   sudo cp wingman/70-brook-wingman.rules /etc/udev/rules.d/
   sudo udevadm control --reload
   ```

2. Start `wingman/brook_fw.py wait`.
3. Unplug the Wingman and take out the dongle. Hold its **LED button** while plugging it into the computer, and let go when the light turns **purple**.
4. The script prints the installed version and every version Brook offers.
5. Flash one, with the exact name from the list:

   ```sh
   wingman/brook_fw.py update "V1.0.4.1 BETA"
   ```

Don't unplug it until it says `done, checksum verified by adapter`.

`wingman/check_images.py` downloads and checks all published images without an adapter.

## Which version is the latest?

Brook's download page lags behind. It showed V1.0.0.11 as the latest for the P5 while the updater's server already offered V1.0.4.1 BETA. The script asks the server.

## The protocol

In normal use the adapter is `0c12:0e33`. In update mode it is a HID device, `0416:a316` or `0416:3f00`, with 64-byte packets.

| Command | Meaning |
| --- | --- |
| `A4` | Synchronise, packet counter back to 0 |
| `A6` + `5A 50` | Part number and installed version |
| `A0` | Start writing: image length and the first 48 bytes. The following packets carry 56 bytes each |
| `AB` | Finish and restart |

- Bytes 4–7 hold a packet counter. The adapter answers with the next number.
- Each data packet is answered with the 16-bit sum of its bytes.
- The last answer holds the 16-bit sum of the whole image. The script compares it with the expected value.

Two oddities of the image files, both found by checking every published image:

- They are Intel HEX, but the 16-bit address starts again at 0 every 64 KiB without the usual bank record. An ordinary HEX parser would overwrite its own data.
- The published checksum leaves out the first 16 bytes, which hold the date and version as text.
