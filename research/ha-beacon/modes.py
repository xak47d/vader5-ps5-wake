import sys,struct,re
sys.path.insert(0,sys.argv[1]+'/telink/tests')
import tc32
from match import LIBRARY, read_object, sections
data=LIBRARY.read_bytes(); pos=8; res={}
while pos+60<=len(data):
    h=data[pos:pos+60]; n=int(h[48:58]); body=data[pos+60:pos+60+n]; pos+=60+n+(n&1)
    if body[:4]!=b'\x7fELF': continue
    names,syms,rel=read_object(body)
    for s in names:
        m=re.match(r'\.text\.(rf_(?:set_.*_mode|mode_init|set_ble_channel))$',s)
        if m: res[m[1]]=(names[s],rel.get(s,[]))
class R(tc32.Routine):
    def __init__(s,code): super().__init__(code+bytes(0x400),0)
for name,(code,rel) in sorted(res.items()):
    code=bytearray(code)
    for off,typ,sym in rel:
        if typ==2 or 'data' in sym or 'bss' in sym: struct.pack_into('<I',code,off,struct.unpack_from('<I',code,off)[0]+0x840100)
        else: code[off:off+4]=bytes.fromhex('c046c046')
    try:
        r=R(bytes(code)); r.c.mem_map(tc32.IO,0x2000)
        w,_=r.call(bytes(0x4000),37)
        regs={}
        for a,n,v in w:
            if a<tc32.RAM:
                for i in range(n): regs[a-tc32.IO+i]=(v>>(8*i))&255
        res[name]=regs
    except Exception as e: res[name]=None; print(name,'ERR',repr(e)[:90])
modes={k:v for k,v in res.items() if isinstance(v,dict)}
print({k:len(v) for k,v in modes.items()})
b=modes['rf_set_ble_1M_mode']; p=modes['rf_set_pri_2M_mode']; i=modes['rf_mode_init']
print('BLE1M only      ',{hex(a):hex(v) for a,v in sorted(b.items()) if a not in p})
print('PRI2M only      ',{hex(a):hex(v) for a,v in sorted(p.items()) if a not in b},' in init:',[hex(a) for a in p if a not in b and a in i])
print('both, different ',{hex(a):(hex(b[a]),hex(p[a])) for a in sorted(b) if a in p and b[a]!=p[a]})
for reg in (0x401,0x402,0x122a,0x122c,0x122d,0x424): print(hex(reg),{k.replace('rf_set_','').replace('_mode',''):hex(v[reg]) for k,v in modes.items() if reg in v})
