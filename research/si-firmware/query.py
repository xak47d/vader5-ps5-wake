#!/usr/bin/env python3
"""query.py PROGRAM.lst START-END ...   print address ranges, e.g. 1e0f7d0-1e0f800
query.py PROGRAM.lst cADDRESS ...    print the callers of a function with the arguments they set, e.g. c1e035a2"""
import bisect, re, sys
if len(sys.argv) < 3: sys.exit(__doc__)
L = open(sys.argv[1]).read().splitlines(); A = [int(l.split(':')[0], 16) for l in L]
for q in sys.argv[2:]:
    if q[0] == 'c' and '-' not in q:
        print('callers of', q[1:])
        for i, l in enumerate(L):
            if l.endswith(f'call {int(q[1:], 16):x}'):
                args = dict(m.groups() for x in L[max(0, i-10):i] if (m := re.match(r'\w+: (r[0-3]) = (.*?)\s*#?$', x)))
                print(' ', l, args)
    else:
        a, b = (int(x, 16) for x in q.split('-')); print('\n'.join(L[bisect.bisect_left(A, a):bisect.bisect_right(A, b)])); print('---')
