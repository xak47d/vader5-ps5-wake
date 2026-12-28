#!/usr/bin/env python3
"""imm_table.py ISA_DIR OUT.json   encodings of "r1 = N" for every byte N; made vader/r1imm.json"""
import json, sys
if len(sys.argv) != 3: sys.exit(__doc__)
sys.path.insert(0, sys.argv[1])
from pi32v2isa import table, codec
t = table.load(); out = {}
for lo in range(256):
    for hi in range(256):
        b = bytes([lo, hi]); g = codec.decode(t, b + bytes(4), 0)
        if g and g[2] == 2:
            s = codec.format(g[0], g[1])
            if s.startswith('r1 = ') and s[5:].isdigit(): out[int(s[5:])] = b.hex()
assert all(k in out for k in range(256)); json.dump(out, open(sys.argv[2], 'w')); print(len(out), 'values')
