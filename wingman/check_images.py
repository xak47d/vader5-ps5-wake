#!/usr/bin/env python3
"""check_images.py   download every published Wingman P5 image and check it. Needs no adapter."""
import brook_fw as b
for fw in b.api("GetFirmwareData", "ZPV0J010"):
    img, chk = b.load(fw); print("ok", fw["firmware_version"].ljust(15), img[:16].decode(), len(img), hex(chk))
bad = bytearray(img); bad[5000] ^= 1
try: b.verify(bytes(bad), chk); print("CORRUPTION NOT DETECTED")
except ValueError as e: print("corrupted copy rejected:", e)
