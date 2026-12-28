#!/usr/bin/env python3
"""make_image.py   make the "wake the PS5" flash image from the backup of the SI (Bluetooth/lights) chip.

Reads private/SI-backup.bin and private/ps5.json, writes private/SI-wake-image.bin. Offline: it touches
no hardware. Works on SI 3.5.1.4 and refuses anything else. Four changes, 31 bytes at most:
 1. NS mode uses the DualSense's third address byte instead of the fixed E9 (one instruction)
 2. the stored own address (setting 102) becomes the DualSense's
 3. the NS-mode host in the last saved records (116, and 119 slot 1) becomes the PS5
 4. the checksums that cover those bytes
"""
import json, os, struct, sys
from ufw import crc, scr
HERE = os.path.dirname(os.path.realpath(__file__)); PRIVATE = os.path.join(HERE, '..', 'private')
AREA, BASE, CODE, KEY = 0x3000, 0x1e000c0, 0x1e0f7dc, 0x5f0f

def need(ok, text):
    if not ok: sys.exit('STOP: ' + text)

def region(b):
    """Scramble or unscramble the program area: the same operation, 32 bytes at a time."""
    return b''.join(scr(b[i:i+32], KEY ^ (i >> 2) & 0xffff) for i in range(0, len(b), 32))

def entries(d, o, end):
    """A settings log: 4-byte header (checksum 8 bits, id 12, length 12), then the payload."""
    while o + 4 <= end and d[o:o+4] != b'\xff' * 4:
        h = struct.unpack_from('<I', d, o)[0]; n = h >> 20
        yield o, h & 255, h >> 8 & 0xfff, n
        o += 4 + n

def last(d, area, ident, size):
    found = [e for e in entries(d, *area) if e[2] == ident]
    need(found and found[-1][3] == size, f'setting {ident} is missing or has another size. Pair the Vader in NS mode once, then make a new backup')
    return found[-1][0]

def put(d, o, n, at, new):
    d[o+4+at:o+4+at+len(new)] = new; d[o] = crc(d[o+4:o+4+n]) & 255

VM, BTIF = (0x7c004, 0x7e000), (0x7e000, 0x7f000)

def check(d):
    """Every checksum of the program area and of the settings. Returns the plain program area."""
    a = region(d[AREA:0x39000]); h, dc, off, size = struct.unpack_from('<HHII', a)
    need(crc(a[2:32]) == h and crc(a[32:size]) == dc, 'program area checksum')
    for i in range(1, 6): need(crc(a[32*i+2:32*i+32]) == struct.unpack_from('<H', a, 32*i)[0], f'directory entry {i}')
    for i in (1, 2):
        dc, off, n = struct.unpack_from('<HII', a, 32*i+2); need(crc(a[off:off+n]) == dc, f'file {i}')
    for o, c, i, n in [*entries(d, *VM), *entries(d, *BTIF)]: need(crc(d[o+4:o+4+n]) & 255 == c, f'setting {i}')
    return a

def build(d, own, host, imm):
    need(len(d) == 0x80000, 'the backup must be 512 KiB')
    d = bytearray(d); a = bytearray(check(d)); at = 192 + CODE - BASE
    need(a[34:44].hex() == '4ce7c0000000a8480300' and a[at-4:at+2].hex() == '40e06102' + imm['233'], 'not the known 3.5.1.4 program')
    was = bytes(a)
    a[at:at+2] = bytes.fromhex(imm[str(own[2])])
    off, n = struct.unpack_from('<II', a, 36); struct.pack_into('<H', a, 34, crc(a[off:off+n])); struct.pack_into('<H', a, 32, crc(a[34:64]))
    size = struct.unpack_from('<I', a, 8)[0]; struct.pack_into('<H', a, 2, crc(a[32:size])); struct.pack_into('<H', a, 0, crc(a[2:32]))
    new = region(a)
    for i in range(0, len(new), 32):
        if a[i:i+32] != was[i:i+32]: d[AREA+i:AREA+i+32] = new[i:i+32]
    mine, one, table = last(d, BTIF, 102, 6), last(d, VM, 116, 22), last(d, VM, 119, 88)
    # 119 holds one 22-byte pairing for each mode: slot 1 is NS. 116 is the latest pairing of any mode.
    need(d[one+4:one+26] == d[table+26:table+48], 'the latest pairing was not made in NS mode. Pair the Vader in NS mode once, then make a new backup')
    put(d, mine, 6, 0, own[::-1])
    put(d, one, 22, 16, host)
    put(d, table, 88, 22 + 16, host)
    check(d); return bytes(d)

if __name__ == '__main__':
    if len(sys.argv) != 1: sys.exit(__doc__)
    for f in ('ps5.json', 'SI-backup.bin'): need(os.path.exists(os.path.join(PRIVATE, f)), f'private/{f} is missing, see docs/guide.md')
    j = json.load(open(os.path.join(PRIVATE, 'ps5.json'))); own, host = (bytes.fromhex(j[k].replace(':', '')) for k in ('controller', 'console'))
    old = open(os.path.join(PRIVATE, 'SI-backup.bin'), 'rb').read(); new = build(old, own, host, json.load(open(os.path.join(HERE, 'r1imm.json'))))
    out = os.path.join(PRIVATE, 'SI-wake-image.bin')
    need(not os.path.exists(out), 'private/SI-wake-image.bin already exists')
    with os.fdopen(os.open(out, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'wb') as f: f.write(new)
    print('changed bytes', sum(x != y for x, y in zip(old, new)), 'in sectors', [hex(s) for s in range(0, len(old), 4096) if old[s:s+4096] != new[s:s+4096]])
