import json,sys,time,re
sys.path.insert(0,sys.argv[1]); import vader_scan as v
r=[json.loads(l) for l in open(sys.argv[2])]
d={}
for x in r: d.setdefault(x["path"],[]).append(x)
m=lambda p: p[:8]+"_xx_xx_"+p[-2:]
for p,xs in d.items():
    acc={}
    for x in xs: acc.update(x)
    if v.is_gamepad(acc):
        print(m(p), {k:(hex(w) if k=="Class" else w) for k,w in acc.items() if k in("Name","Class","Icon","UUIDs","Modalias","AddressType","Paired","Connected","LegacyPairing","Appearance")})
        print("  seen", [(time.strftime("%H:%M:%S",time.localtime(x["t"])),x.get("RSSI")) for x in xs][:12])
print("strongest:", sorted(((max(x.get("RSSI",-999) for x in xs), m(p), (xs[0].get("Name") or "")[:24]) for p,xs in d.items()),reverse=True)[:6])
