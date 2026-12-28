#!/usr/bin/env python3
"""disassemble.py ISA_DIR PROGRAM.bin BASE_HEX > PROGRAM.lst   list a pi32v2 program with absolute targets

ISA_DIR is a clone of https://github.com/tidelands/pi32v2-isa (used at commit 3fc7609). Decodes straight
through, so data between functions shows up as nonsense instructions: check that something calls the code."""
import re, sys
if len(sys.argv) != 4: sys.exit(__doc__)
sys.path.insert(0, sys.argv[1])
from pi32v2isa import table, codec
t = table.load(); d = open(sys.argv[2], 'rb').read(); base = int(sys.argv[3], 16); o = bad = 0; seen = {}
while o < len(d):
    k = d[o:o+6]
    if k not in seen: seen[k] = codec.decode(t, d, o)
    if seen[k] is None: n, x = 2, '.short 0x' + d[o:o+2][::-1].hex(); bad += 1
    else:
        i, v, n = seen[k]; x = codec.format(i, v)
        if g := re.search(r'(call|goto) (-?\d+)$', x): x = x[:g.start()] + f'{g[1]} {base + o + n + int(g[2]):x}'
        elif (r := re.match(r'r\d+ = (\d+)$', x)) and base <= int(r[1]) < base + len(d): x += f'   ; ={int(r[1]):x}'
    print(f'{base + o:x}: {x}'); o += n
print('undecoded', bad, file=sys.stderr)
