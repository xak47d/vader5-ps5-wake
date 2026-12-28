#!/usr/bin/env python3
"""bootsim.py ISA_DIR   run the SI chip's own start-up code, taken from each flash image, in the
public pi32v2 simulator, then the Bluetooth address routine of the program it starts.
ROM functions, clock, pins and the flash reader are replaced by Python (HOOKS); everything else is the chip's code.
ISA_DIR is a clone of https://github.com/tidelands/pi32v2-isa; the images and addresses come from private/."""
import json, os, struct, sys, time
from concurrent.futures import ProcessPoolExecutor
if len(sys.argv) != 2: sys.exit(__doc__)
ISA, P = sys.argv[1], os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'private')
for p in (ISA, ISA + '/tools/hwtest', ISA + '/tools/llvm'): sys.path.insert(0, p)
import sim

def scr(b, k):
    o = bytearray()
    for x in b: o.append(x ^ k & 255); k = (k << 1 ^ (0x1021 if k & 0x8000 else 0)) & 0xffff
    return bytes(o)
def crc(b):
    c = 0
    for x in b:
        c ^= x << 8
        for _ in range(8): c = (c << 1 ^ (0x1021 if c & 0x8000 else 0)) & 0xffff
    return c

class Chip(sim.CPU):
    def __init__(s, flash):
        super().__init__(); s.flash = flash; s.log = []; s.end = None; m = s.mem
        h = scr(flash[0xa0:0xb0], 0xffff); _, n, load, off, dc, hc = struct.unpack('<HHIIHH', h)
        body = scr(flash[0xa0+off:0xa0+off+n], 0xffff)
        assert crc(h[:14]) == hc and crc(body) == dc; m.write(load, body)
        s.HOOKS = {0x1127a8: s.copy, 0x1127ac: s.copy, 0x1127b0: s.cmp, 0x1127b4: s.fill, 0x1127b8: s.strcmp, 0x1127c0: lambda: len(s.cstr(s.R[0])),
          0x1127e0: lambda: crc(m.read(s.R[0], s.R[1])), 0x1127ec: lambda: 0, 0x1127f0: s.rom, 0x1127f4: s.rom, 0x112790: lambda: 0, 0x112794: lambda: 0,
          0x112798: lambda: 0, 0x11279c: lambda: 0, 0x1127a0: lambda: 0, 0x412e: lambda: 0, 0x41b6: lambda: 0, 0x45ba: lambda: 0, 0x4498: lambda: 0,
          0x4152: lambda: 0x5f0f, 0x4bf8: s.spi, 0x118000: s.reader}
    def copy(s): s.mem.write(s.R[0], s.mem.read(s.R[1], s.R[2])); return s.R[0]
    def fill(s): s.mem.write(s.R[0], bytes([s.R[1] & 255]) * s.R[2]); return s.R[0]
    def cmp(s): return int(s.mem.read(s.R[0], s.R[2]) != s.mem.read(s.R[1], s.R[2]))
    def cstr(s, a):
        o = b''
        while (c := s.mem.read(a + len(o), 1)) != b'\0': o += c
        return o
    def strcmp(s): return int(s.cstr(s.R[0]) != s.cstr(s.R[1]))
    def rom(s):
        if s.pc == 0x1127f4: s.end = 'gives control back to the ROM (code %d)' % s.arg
        else: s.arg = s.R[0]
        return 0
    def spi(s):  # flash reader of the start-up code; the CRYPT register at 1e4104 holds the key
        a, n = s.R[1], s.R[2]; key = s.mem_word(0x1e4104) & 0xffff
        s.mem.write(s.R[0], scr(s.flash[a:a+n], key).ljust(n, b'\xff')); s.log.append('read %#x+%d' % (a, n)); return n
    def reader(s):  # the ROM's reader: r0 device (byte 4: descramble), r1 buffer, r2 address, r3 size
        d = s.flash[s.R[2]:s.R[2]+s.R[3]]
        s.mem.write(s.R[1], scr(d, 0xffff) if s.mem.read(s.R[0] + 4, 1) != b'\0' else d); return s.R[3]
    def go(s, stop, limit=400000):
        s.reps = []; n = 0
        while s.end is None and s.pc not in stop:
            n += 1
            if n > limit: s.end = 'too many steps at %#x' % s.pc; break
            if s.pc in s.HOOKS: r = s.HOOKS[s.pc](); s.R[0] = r & sim.M; s.pc = s.rets; continue
            i, raw, size = s.decode(s.pc)
            if i.id in ('rep', 'rep.i'):
                b = s.pc + size; body = raw['b' if i.id == 'rep.i' else 'n'] * 2 + 2
                cnt = raw['n'] + 1 if i.id == 'rep.i' else s.R[raw['r']]
                if i.id == 'rep': s.R[raw['r']] = 0
                s.pc = b
                if not cnt: s.pc += body
                else: s.reps = [b, b + body, cnt]
                s.steps += 1; continue
            s.step()
            if s.reps and s.pc == s.reps[1]:
                s.reps[2] -= 1
                if s.reps[2]: s.pc = s.reps[0]
                else: s.reps = []

def boot(flash):
    c = Chip(flash); m = c.mem
    m.write(0x70000, struct.pack('<4I', 0x70100, 0, 0, 0x118000))   # what the ROM hands over: flash device, base, -, reader
    m.write(0x67e0 + 32, struct.pack('<I', 0x80000))                # flash size, normally from the flash's own ID
    c.R[0] = 0x70000; c.pc = 0x5070; c.rets = 0x119990; c.go({0x5d04, 0x119990})
    if c.pc == 0x5d04: return 'starts the program at %#x, mapped from flash %#x' % (c.R[1], c.mem_word(0x7928 + 4)), c
    return c.end or 'returned', c

def address(flash):
    """The program's code around 1e0f7d8, on the address saved as setting 102; returns the address it sets."""
    c = Chip(flash); m = c.mem
    a = b''.join(scr(flash[0x3000+i:0x3020+i], 0x5f0f ^ i >> 2) for i in range(0, 0x36000, 32)); m.write(0x1e00000, a)
    b = 0x40000; m.write(b + 606, flash[0x7e004:0x7e00a]); m.write(b + 476, struct.pack('<I', 0x48000))
    c.HOOKS |= {0x21127a8: c.copy, 0x1e17660: lambda: 0}
    c.R[6] = b; c.R[4] = 0x50000; c.pc = 0x1e0f7d8; c.go({0x1e0f924})
    return (m.read(18520 + 115, 6)[::-1], c.steps) if c.pc == 0x1e0f924 else (c.end, c.steps)

def job(x):
    name, flash, addr = x; t = time.time(); r, c = boot(flash)
    out = [name, r, c.steps, c.log]
    out.append(address(flash) if addr else None); return out

if __name__ == '__main__':
    old = open(P + '/SI-backup.bin', 'rb').read(); new = open(P + '/SI-wake-image.bin', 'rb').read()
    j = json.load(open(P + '/ps5.json')); own = bytes.fromhex(j['controller'].replace(':', ''))
    ff = b'\xff' * 4096; put = lambda f, a, b: f[:a] + b + f[a+len(b):]
    air = bytes.fromhex(json.load(open(P + '/vader_ns.json'))['address'].replace(':', ''))
    mid = old[:0x39000] + new[0x39000:]
    nohead = put(new, 0x3000, b'\xff' * 32)
    cases = [('original', old, 1), ('settings written', mid, 1), ('settings and program written', new, 1),
      ('cut: header block erased', put(mid, 0x3000, ff), 0), ('cut: both blocks erased', put(put(mid, 0x3000, ff), 0x12000, ff), 0),
      ('cut: code written, no header block', put(new, 0x3000, ff), 0), ('cut: all but the 32 header bytes', nohead, 0),
      ('cut: half of the header', put(new, 0x3010, b'\xff' * 16), 0), ('one wrong header bit', put(new, 0x3009, bytes([new[0x3009] ^ 1])), 0),
      ('for comparison: code block empty, header kept', put(mid, 0x12000, ff), 0)]
    with ProcessPoolExecutor(10) as p:
        for name, r, steps, log, ad in p.map(job, cases):
            print(f'{name}: {r}  ({steps} instructions, flash reads: {len(log)})')
            if ad: print('    Bluetooth address set by its program:', 'the DualSense\'s' if ad[0] == own else 'the one heard from this Vader before' if ad[0] == air else 'the DualSense\'s, third byte still E9' if ad[0] == own[:2] + b'\xe9' + own[3:] else 'UNEXPECTED ' + str(ad[0] if isinstance(ad[0], str) else ''), f'({ad[1]} instructions)')
