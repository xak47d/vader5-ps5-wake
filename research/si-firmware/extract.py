#!/usr/bin/env python3
"""extract.py FLASH_OR_UFW OUT_DIR   take the SI chip's programs out of a full flash copy or a Flydigi .ufw file

Writes app.bin (the main program, runs at 0x1e000c0) and, from a full copy, uboot.bin (the start-up
code, runs at 0x4000). Prints the directory with its checksums. The files are Flydigi's and JieLi's: keep them."""
import os, struct, sys
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..', 'vader'))
from ufw import crc, scr

def region(b, key=0x5f0f):
    return b''.join(scr(b[i:i+32], key ^ (i >> 2) & 0xffff) for i in range(0, len(b), 32))

if len(sys.argv) != 3: sys.exit(__doc__)
d = open(sys.argv[1], 'rb').read(); out = sys.argv[2]; os.makedirs(out, exist_ok=True)
full = len(d) == 0x80000
flash = d if full else d[0x400:0x400 + 0x39000]
a = region(flash[0x3000:0x39000])
for i in range(6):
    h = a[32*i:32*i+32]; hc, dc, off, size = struct.unpack_from('<HHII', h); name = h[16:].split(b'\0')[0].decode('latin1')
    data = a[32:size] if i == 0 else a[off:off+size]
    print(f'{i} {name:12} offset {off:#x} size {size:#x} header {"ok" if crc(h[2:]) == hc else "BAD"} data {"ok" if crc(data) == dc else "not covered"}')
    if i == 1: open(os.path.join(out, 'app.bin'), 'wb').write(data)
if full:
    h = scr(flash[0xa0:0xb0]); _, n, load, off, dc, hc = struct.unpack('<HHIIHH', h); body = scr(flash[0xa0+off:0xa0+off+n])
    print(f'start-up code: runs at {load:#x}, {n} bytes, header {"ok" if crc(h[:14]) == hc else "BAD"} data {"ok" if crc(body) == dc else "BAD"}')
    open(os.path.join(out, 'uboot.bin'), 'wb').write(body)
