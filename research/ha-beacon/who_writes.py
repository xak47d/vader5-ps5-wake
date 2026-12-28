import sys; sys.path.insert(0,sys.argv[1]+'/telink/tests')
from struct import *
import test_beacon as t
from tc32 import *
chip=t.Beacon(1)
log=[]; orig=chip.c
names=sorted((v,k) for k,v in symbols.items() if v<0x10000)
def who(pc): return [k for v,k in names if v<=pc][-1]
def w(c,m,a,n,v,arg):
    if a<=IO+0x1228<a+n or a<=IO+0x1244<a+n or a<=IO+0x1245<a+n or a<=IO+0x1229<a+n:
        pc=c.reg_read(t.UC_ARM_REG_PC); log.append((stage,who(pc),hex(a-IO),n,hex(v),'was',chip.io(a-IO,size=n)[::-1].hex()))
chip.c.hook_add(u.UC_HOOK_MEM_WRITE,w)
stage='prep'; chip.enter('service_tx')
chip.ram[offset("beacon_phase")]=4; chip.ram[offset("beacons_left")]=2
pack_into("<I",chip.ram,offset("beacon_tick"),(chip.now-200*t.MS)&0xffffffff)
stage='beacon'; chip.enter('service_tx'); stage='frame'; t.next_frame(chip)
print(*log,sep='\n')
