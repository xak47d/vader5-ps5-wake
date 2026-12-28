import struct,sys
def ks(key,n=32):
    o=bytearray()
    for _ in range(n):
        o.append(key&0xff); hi=key&0x8000; key=(key<<1)&0xffff
        if hi: key^=0x1021
    return bytes(o)
def scr(b,key=0xffff):
    k=ks(key,len(b)); return bytes(x^y for x,y in zip(b,k))
def crc(b,c=0):
    for x in b:
        c^=x<<8
        for _ in range(8): c=((c<<1)^0x1021)&0xffff if c&0x8000 else c<<1
    return c
def ents(d,base,maxn=30):
    """32-byte records: hcrc dcrc off size attr res index name16"""
    out=[]
    for i in range(maxn):
        r=scr(d[base+i*32:base+i*32+32])
        if len(r)<32: break
        h,dc,off,size,attr,res,idx=struct.unpack_from('<HHIIBBH',r); name=r[16:].split(b'\0')[0]
        ok=crc(r[2:])==h
        out.append((ok,i,base+i*32,hex(off),hex(size),hex(attr),idx,name))
        if not ok or idx==1 : 
            if not ok: break
            break
    return out
if __name__=='__main__':
    d=open(sys.argv[1],'rb').read()
    print(scr(d[:64])[:32].hex(),scr(d[:64])[16:].rstrip(b'\0'))
    for i in range(7):
        r=scr(d[64+80*i:64+80*i+80]); print(i,r[:32].hex(' '),r[-48:].split(b'\0')[0], r[16:].replace(b'\0',b' ').strip()[:60])
