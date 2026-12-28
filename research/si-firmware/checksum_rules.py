#!/usr/bin/env python3
"""checksum_rules.py   how the two unknown checksums were found, on private/SI-backup.bin

1. What the data checksum of the first program header covers: tries every start and end around the headers.
2. The 8-bit checksum of a settings entry: tries CRC-16 halves, a sum and every CRC-8."""
import os, struct, sys
HERE = os.path.dirname(os.path.abspath(__file__)); sys.path.insert(0, os.path.join(HERE, '..', '..', 'vader'))
from ufw import crc, scr
d = open(os.path.join(HERE, '..', '..', 'private', 'SI-backup.bin'), 'rb').read()
a = b''.join(scr(d[i:i+32], 0x5f0f ^ (i - 0x3000 >> 2)) for i in range(0x3000, 0x39000, 32))
_, want, off, size = struct.unpack_from('<HHII', a)
T = [crc(bytes([i])) for i in range(256)]
for start in range(0, 257, 16):
    for init in (0, 0xffff):
        c = init
        for k in range(start, min(size + 512, len(a))):
            c = (c << 8 & 0xffff) ^ T[(c >> 8) ^ a[k]]
            if c == want and (k + 1) % 4 == 0 and abs(k + 1 - size) <= 512: print(f'header 0: CRC-16 from {start}, start value {init:#x}, up to size{k + 1 - size:+d}')

def walk(o, end):
    while o + 4 <= end and d[o:o+4] != b'\xff' * 4:
        n = struct.unpack_from('<I', d, o)[0] >> 20; yield d[o], d[o:o+4], d[o+4:o+4+n]; o += 4 + n

def crc8(b, poly, c, low_first):
    for x in b:
        c ^= x
        for _ in range(8): c = (c >> 1 ^ poly if c & 1 else c >> 1) if low_first else (c << 1 ^ poly) & 255 if c & 128 else c << 1 & 255
    return c

E = [*walk(0x7c004, 0x7e000), *walk(0x7e000, 0x7f000)]
rules = {'CRC-16, low byte': lambda b: crc(b) & 255, 'CRC-16, high byte': lambda b: crc(b) >> 8, 'sum': lambda b: sum(b) & 255}
for poly in range(1, 256):
    for init in (0, 255):
        for low in (0, 1): rules[f'CRC-8 {poly:#x} {init} {low}'] = lambda b, p=poly, i=init, l=low: crc8(b, p, i, l)
for form, f in {'payload': lambda h, p: p, 'header + payload': lambda h, p: h[1:] + p, 'payload + header': lambda h, p: p + h[1:]}.items():
    for name, g in rules.items():
        if all(g(f(h, p)) == c for c, h, p in E): print(f'setting: {name} of the {form} fits all {len(E)} entries')
