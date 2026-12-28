#!/usr/bin/env python3
"""Wake a PS5 over Bluetooth by briefly paging it from its paired DualSense's address (Intel adapters).

  ps5_wake.py learn      read controller + console addresses from a DualSense on USB (no root)
  sudo ps5_wake.py check rewrite the adapter's own address, to prove the chip accepts the command
  sudo ps5_wake.py wake  send the wake signal, then restore the adapter
  ps5_wake.py selftest

Method from https://github.com/JordiMa/pywakepsx-on-bt (MIT). Bluetooth devices drop for a few seconds.
"""
import fcntl, glob, json, os, re, socket, struct, sys, time

CONF = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "private", "ps5.json")
READ_ADDR, INTEL_WRITE_ADDR, RESET, CONNECT = 0x1009, 0xFC31, 0x0C03, 0x0405
DEVUP, DEVDOWN = 0x400448C9, 0x400448CA
STATUS = {0x00: "console answered", 0x04: "page timeout: console did not answer", 0x0C: "command disallowed",
          0x10: "accept timeout", 0x13: "console answered, then hung up"}


def to_le(mac):
    if not re.fullmatch(r"([0-9A-F]{2}:){5}[0-9A-F]{2}", mac):
        raise ValueError(f"bad address {mac!r}")
    return bytes.fromhex(mac.replace(":", ""))[::-1]


def from_le(b):
    return ":".join(f"{x:02X}" for x in reversed(b))


def command(op, data=b""):
    return struct.pack("<BHB", 1, op, len(data)) + data


def connect_params(mac):  # DM1..DH5, page scan R2, no clock offset, allow role switch
    return to_le(mac) + struct.pack("<HBBHB", 0xCC18, 2, 0, 0, 1)


def parse_pairing(r):
    if len(r) < 16 or r[0] != 9:
        raise ValueError("unexpected pairing report")
    return {"controller": from_le(r[1:7]), "console": from_le(r[10:16])}


def learn():
    end = time.monotonic() + 1700
    while time.monotonic() < end:
        for d in glob.glob("/sys/class/hidraw/hidraw*"):
            try:
                if not re.search(r"HID_ID=0003:0000054C:00000(CE6|DF2)", open(d + "/device/uevent").read()):
                    continue
                fd = os.open("/dev/" + os.path.basename(d), os.O_RDWR)
            except OSError:
                continue
            try:
                buf = bytearray(20); buf[0] = 9
                fcntl.ioctl(fd, 0xC0000000 | len(buf) << 16 | ord("H") << 8 | 7, buf)  # HIDIOCGFEATURE
            finally:
                os.close(fd)
            conf = parse_pairing(buf)
            if conf["console"] in ("00:00:00:00:00:00", "FF:FF:FF:FF:FF:FF"):
                sys.exit("this DualSense is not paired with any console")
            with open(os.open(CONF, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
                json.dump(conf, f)
            mask = lambda m: m[:8] + ":xx:xx:" + m[-2:]
            print(f"saved: controller {mask(conf['controller'])}, last paired host {mask(conf['console'])}")
            return
        time.sleep(0.5)
    sys.exit("no DualSense seen on USB")


class Hci:
    def __init__(self, dev=0):
        self.dev = dev
        self.s = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_RAW, socket.BTPROTO_HCI)
        self.s.bind((dev,))
        self.s.setsockopt(socket.SOL_HCI, socket.HCI_FILTER, struct.pack("<IIIH2x", 1 << 4, 0xFFFFFFFF, 0xFFFFFFFF, 0))

    def events(self, timeout):
        end = time.monotonic() + timeout
        while (left := end - time.monotonic()) > 0:
            self.s.settimeout(left)
            try:
                yield self.s.recv(512)
            except TimeoutError:
                break
        raise TimeoutError("no reply from Bluetooth adapter")

    def run(self, op, data=b"", timeout=4):
        self.s.send(command(op, data))
        for e in self.events(timeout):
            if len(e) >= 7 and e[1] == 0x0E and int.from_bytes(e[4:6], "little") == op:
                if e[6]:
                    raise RuntimeError(f"adapter refused command {op:#06x}, status {e[6]:#04x}")
                return e[7:]

    def address(self):
        return from_le(self.run(READ_ADDR)[:6])

    def set_address(self, mac):
        self.run(INTEL_WRITE_ADDR, to_le(mac))
        self.run(RESET)
        time.sleep(0.2)
        if (now := self.address()) != mac:
            raise RuntimeError("adapter accepted the address but did not apply it")

    def page(self, mac, timeout=12):
        self.s.send(command(CONNECT, connect_params(mac)))
        for e in self.events(timeout):
            if len(e) >= 7 and e[1] == 0x0F and int.from_bytes(e[5:7], "little") == CONNECT and e[3]:
                return e[3]
            if len(e) >= 12 and e[1] == 0x03 and e[6:12] == to_le(mac):
                return e[3]

    def reinit(self):
        """Down/up so the kernel and BlueZ start from a clean controller state."""
        fcntl.ioctl(self.s, DEVDOWN, self.dev)
        time.sleep(0.3)
        fcntl.ioctl(self.s, DEVUP, self.dev)


def with_address(mac, action):
    if open("/sys/class/bluetooth/hci0/device/../idVendor").read().strip() != "8087":
        sys.exit("hci0 is not an Intel USB adapter; this script only knows Intel's address command")
    h = Hci()
    original = h.address()
    try:
        h.set_address(mac or original)
        return action(h)
    finally:
        try:
            h.set_address(original)
            print("adapter address restored")
        finally:
            h.reinit()


def selftest():
    m = "AA:BB:CC:DD:EE:FF"
    assert from_le(to_le(m)) == m
    assert command(RESET) == bytes.fromhex("01030c00")
    assert command(CONNECT, connect_params(m)) == bytes.fromhex("0105040dffeeddccbbaa18cc0200000001")
    r = bytes([9]) + to_le("11:22:33:44:55:66") + b"\x08\x25\x00" + to_le(m) + bytes(4)
    assert parse_pairing(r) == {"controller": "11:22:33:44:55:66", "console": m}
    print("selftest ok")


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "learn":
        learn()
    elif cmd == "check":
        with_address(None, lambda h: print("adapter accepts Intel address writes"))
    elif cmd == "wake":
        conf = json.load(open(CONF))
        code = with_address(conf["controller"], lambda h: h.page(conf["console"]))
        print("result:", STATUS.get(code, f"status {code:#04x}"))
        sys.exit(code not in (0x00, 0x13))
    elif cmd == "selftest":
        selftest()
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main()
