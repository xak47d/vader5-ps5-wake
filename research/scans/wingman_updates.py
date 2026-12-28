import sys, json, collections
sys.path.insert(0, sys.argv[1]); out = sys.argv[2]
import brook_fw as b
isp = b.Isp(b.Hidraw(b.find())); isp.sync()
p = isp.pkt(0xA6); p[8:10] = b"\x5a\x50"; r = isp.xfer(p, 5)
print("raw info:", r.hex(" ", 8))
print("ascii   :", "".join(chr(c) if 32 <= c < 127 else "." for c in r))
part = "ZPV0J010"
print("device:", json.dumps(b.api("GetDeviceData", part), ensure_ascii=False)[:900])
for fw in b.api("GetFirmwareData", part):
    print("\nfw:", json.dumps({k: v for k, v in fw.items() if not k.startswith("firmware_info")}, ensure_ascii=False))
    print("full notes:", fw.get("firmware_info_en"))
    t = b.http(b.urllib.parse.urljoin(b.ORIGIN, fw["firmware_file"])).decode("latin1")
    open(f"{out}/{fw['firmware_version'].replace(' ', '_')}.hex", "w").write(t)
    L = t.split(); kinds = collections.Counter(l[7:9] for l in L)
    data = bytes().join(bytes.fromhex(l[9:-2]) for l in L if l[7:9] == "00")
    print("lines", len(L), "types", dict(kinds), "bytes", len(data), "sum", hex(sum(data) & 0xFFFF), "published", fw["firmware_file_check"], hex(int(str(fw["firmware_file_check"]), 0)))
    print("bad records:", sum(1 for l in L if sum(bytes.fromhex(l[1:])) & 0xFF))
    print("non-data:", [l for l in L if l[7:9] != "00"][:12]); print("first:", L[:3])
    prev = None
    for l in L:
        if l[7:9] == "00":
            a = int(l[3:7], 16)
            if prev is not None and a != prev: print("  jump", hex(prev), "->", hex(a))
            prev = a + int(l[1:3], 16)
