#!/usr/bin/env python3
"""check_image.py ISA_DIR   a second opinion on private/SI-wake-image.bin, with its own descrambler and a
real disassembler. ISA_DIR is a clone of https://github.com/tidelands/pi32v2-isa. Prints no address."""
import json, os, sys
if len(sys.argv) != 2: sys.exit(__doc__)
sys.path.insert(0, sys.argv[1])
from pi32v2isa import table, codec
P = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'private'); t = table.load()
old = open(P + '/SI-backup.bin', 'rb').read(); new = open(P + '/SI-wake-image.bin', 'rb').read()
j = json.load(open(P + '/ps5.json')); own = bytes.fromhex(j['controller'].replace(':', '')); host = bytes.fromhex(j['console'].replace(':', ''))

def dec(f, off, n):  # one byte at a time, unlike make_image.py
    out = bytearray()
    for i in range(off, off + n):
        k = 0x5f0f ^ ((i & ~31) >> 2)
        for _ in range(i & 31): k = ((k << 1) ^ 0x1021) & 0xffff if k & 0x8000 else k << 1
        out.append(f[0x3000 + i] ^ (k & 255))
    return bytes(out)

fail = 0
def ok(what, good):
    global fail; fail += not good; print('ok  ' if good else 'FAIL', what)

def code(f):
    b = dec(f, 0xc0 + 0x1e0f7d8 - 0x1e000c0, 12); o = 0; txt = []
    while o < 8: g = codec.decode(t, b, o); txt.append(codec.format(g[0], g[1])); o += g[2]
    return txt

a, b = code(old), code(new)
ok('one instruction differs, "r1 = 233" becomes "r1 = <third byte of the DualSense>"', [x for x, y in zip(a, b) if x != y] == ['r1 = 233'] and f'r1 = {own[2]}' in b and len(a) == len(b))
ok('only that instruction differs in the program', sum(x != y for x, y in zip(dec(old, 0xc0, 0x348a8), dec(new, 0xc0, 0x348a8))) in (1, 2))
air = bytearray(new[0x7e004:0x7e00a][::-1]); air[2] = own[2]
ok('address on air = DualSense', bytes(air) == own)
ok('PS5 stored as NS host in two places', sum(new[i:i+6] == host for i in range(0x7c000, 0x7e000)) == 2)
ok('nothing changed outside the program and the settings', all(old[i] == new[i] for i in [*range(0, 0x3000), *range(0x39000, 0x7c000), *range(0x7f000, 0x80000)]))
ok('at most 31 bytes changed', sum(x != y for x, y in zip(old, new)) <= 31)
sys.exit(fail != 0)
