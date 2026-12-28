#!/usr/bin/env python3
"""Read / update Brook Wingman firmware on Linux (same HID protocol as Brook's web updater).

  brook_fw.py wait            wait for the adapter in update mode, print installed + available versions
  brook_fw.py update VERSION  flash VERSION (exact string from the list)
  brook_fw.py selftest        exercise the protocol against a simulated bootloader
"""
import glob, json, os, re, select, sys, time, urllib.parse, urllib.request, uuid

IDS = {(0x0416, 0xA316), (0x0416, 0x3F00)}
ORIGIN = "https://bkg.brookaccessory.com"


def find():
    for d in glob.glob("/sys/class/hidraw/hidraw*"):
        try:
            m = re.search(r"HID_ID=\w+:(\w+):(\w+)", open(d + "/device/uevent").read())
        except OSError:
            continue
        if m and (int(m[1], 16), int(m[2], 16)) in IDS:
            return "/dev/" + os.path.basename(d)


class Hidraw:
    def __init__(self, path):
        self.fd = os.open(path, os.O_RDWR)

    def send(self, pkt):
        os.write(self.fd, b"\0" + bytes(pkt))

    def recv(self, timeout):
        if not select.select([self.fd], [], [], timeout)[0]:
            return None
        return os.read(self.fd, 64)


class Isp:
    def __init__(self, io):
        self.io, self.seq = io, 0

    def xfer(self, pkt, timeout=30):
        self.io.send(pkt)
        self.seq += 1
        end = time.monotonic() + timeout
        while (left := end - time.monotonic()) > 0:
            r = self.io.recv(left)
            if r and int.from_bytes(r[4:7], "little") == self.seq & 0xFFFFFF:
                self.seq += 1
                return r
        raise RuntimeError("no reply from adapter")

    def pkt(self, cmd):
        p = bytearray(64)
        p[0] = cmd
        p[4:8] = self.seq.to_bytes(4, "little")
        return p

    def sync(self):
        self.seq = 0
        self.xfer(self.pkt(0xA4), 5)

    def info(self):
        p = self.pkt(0xA6)
        p[8:10] = b"\x5a\x50"
        r = self.xfer(p, 5)
        return r[24:32].rstrip(b"\0").decode("ascii", "replace"), ".".join(map(str, reversed(r[44:48])))

    def flash(self, image, check, progress=lambda pct: None):
        pos = 0
        while pos < len(image):
            if pos == 0:
                p = self.pkt(0xA0)
                p[12:16] = len(image).to_bytes(4, "little")
                chunk = image[:48]
                p[16:16 + len(chunk)] = chunk
            else:
                p = bytearray(64)
                p[4:6] = (self.seq & 0xFFFF).to_bytes(2, "little")
                chunk = image[pos:pos + 56]
                p[8:8 + len(chunk)] = chunk
            r = self.xfer(p)
            pos += len(chunk)
            if pos < len(image):
                if int.from_bytes(r[:2], "little") != sum(p):
                    raise RuntimeError(f"packet checksum mismatch at {pos}")
            elif (got := int.from_bytes(r[8:10], "little")) != check:
                raise RuntimeError(f"final checksum {got:#06x}, expected {check:#06x}")
            progress(pos * 100 // len(image))

    def finish(self):
        self.io.send(self.pkt(0xAB))


def parse_hex(text):
    """Intel HEX -> bytes. Brook's files wrap the 16-bit address every 64 KiB without bank records."""
    out = bytearray()
    for line in text.split():
        if not line.startswith(":"):
            raise ValueError("not Intel HEX")
        b = bytes.fromhex(line[1:])
        if sum(b) & 0xFF or b[0] != len(b) - 5:
            raise ValueError("corrupt HEX record")
        if b[3] == 0:
            if int.from_bytes(b[1:3], "big") != len(out) & 0xFFFF:
                raise ValueError(f"gap in image at {len(out):#x}")
            out += b[4:-1]
        elif b[3] in (2, 4) and any(b[4:-1]):
            raise ValueError("unexpected bank record")
    if not text.rstrip().endswith(":00000001FF"):
        raise ValueError("truncated HEX file")
    return bytes(out)


def verify(image, check):
    """Published checksum = 16-bit sum of everything after the 16-byte ASCII date+version header."""
    if not re.fullmatch(rb"20\d{14}", image[:16]):
        raise ValueError("missing date/version header")
    if (got := sum(image[16:]) & 0xFFFF) != check:
        raise ValueError(f"image sum {got:#06x} != published {check:#06x}")


def http(url, body=None):
    req = urllib.request.Request(url, json.dumps(body).encode() if body else None,
                                 {"Content-Type": "application/json", "User-Agent": "Mozilla/5.0"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return r.read()


def api(name, part):
    uid = uuid.uuid4().hex.upper()  # random per request, like the web page
    tok = json.loads(http(f"{ORIGIN}/Converter_API/GetToken", {"device_uid": uid, "device_part_number": part}))
    body = {"device_uid": uid, "device_part_number": part, "signature": tok["reason"]}
    if name == "GetDeviceData":
        body["device_type"] = "SINGLE"
    r = json.loads(http(f"{ORIGIN}/Converter_API/{name}", body))
    if not r.get("result"):
        raise RuntimeError(f"{name}: {r}")
    return r["reason"]


def load(fw):
    url = urllib.parse.urljoin(ORIGIN, fw["firmware_file"])
    if urllib.parse.urlparse(url).scheme != "https":
        raise RuntimeError(f"refusing non-HTTPS firmware URL {url}")
    image, check = parse_hex(http(url).decode("ascii")), int(str(fw["firmware_file_check"]), 0)
    verify(image, check)
    return image, check


def connect():
    isp = Isp(Hidraw(find() or sys.exit("adapter is not in update mode")))
    isp.sync()
    return isp, *isp.info()


def report():
    _, part, ver = connect()
    print(f"part={part!r} installed={ver}", flush=True)
    dev = next((d for d in api("GetDeviceData", part) if d.get("device_part_number") == part), {})
    print("model:", dev.get("device_name"))
    for fw in api("GetFirmwareData", part):
        try:
            state = f"image ok, {len(load(fw)[0])} bytes"
        except Exception as e:
            state = f"IMAGE PROBLEM: {e}"
        print(f"- {fw['firmware_version']}  [{state}]\n    " + (fw.get("firmware_info_en") or "").strip().replace("\n", "\n    "))


def selftest():
    image = os.urandom(100_003)

    class Fake:
        def __init__(self): self.buf, self.size, self.q = bytearray(), 0, []
        def send(self, p):
            r = bytearray(64)
            r[0:2] = sum(p).to_bytes(2, "little")
            r[4:8] = (int.from_bytes(p[4:6], "little") + 1).to_bytes(4, "little")
            if p[0] == 0xA6:
                r[24:32], r[44:48] = b"TESTPART", bytes([11, 0, 0, 1])
            elif p[0] == 0xA0:
                self.size = int.from_bytes(p[12:16], "little"); self.buf = bytearray(p[16:])
            elif p[0] == 0:
                self.buf += p[8:]
            if self.size and len(self.buf) >= self.size:
                r[8:10] = (sum(self.buf[:self.size]) & 0xFFFF).to_bytes(2, "little")
            self.q.append(bytes(r))
        def recv(self, t): return self.q.pop(0) if self.q else None

    f = Fake(); i = Isp(f); i.sync()
    assert i.info() == ("TESTPART", "1.0.0.11")
    i.sync(); i.flash(image, sum(image) & 0xFFFF)
    assert bytes(f.buf[:len(image)]) == image
    try:
        i.sync(); i.flash(image, (sum(image) + 1) & 0xFFFF)
    except RuntimeError: pass
    else: raise AssertionError("bad checksum accepted")
    assert parse_hex(":0400000001020304F2\n:00000001FF") == b"\1\2\3\4"
    for bad in (":0400000001020304F3", ":0400100001020304E2\n:00000001FF", ":0400000001020304F2"):
        try: parse_hex(bad)
        except ValueError: pass
        else: raise AssertionError(bad)
    print("selftest ok")


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "selftest":
        selftest()
    elif cmd == "wait":
        end = time.monotonic() + 1700
        while not ((p := find()) and os.access(p, os.R_OK | os.W_OK)):
            if time.monotonic() > end:
                sys.exit("timed out waiting for update mode" + (f" ({p} present but no permission)" if p else ""))
            time.sleep(0.5)
        report()
    elif cmd == "update" and len(sys.argv) == 3:
        isp, part, ver = connect()
        fw = next((f for f in api("GetFirmwareData", part) if f["firmware_version"] == sys.argv[2]), None)
        image, check = load(fw or sys.exit("no such version for " + part))
        print(f"{part}: {ver} -> {fw['firmware_version']} ({len(image)} bytes); do not unplug", flush=True)
        isp.sync()
        last = [-1]
        def show(pct):
            if pct // 10 != last[0]:
                last[0] = pct // 10; print(f"{pct}%", flush=True)
        isp.flash(image, check, show)
        time.sleep(0.05)
        isp.finish()
        print("done, checksum verified by adapter")
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main()
