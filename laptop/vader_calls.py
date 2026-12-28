#!/usr/bin/env python3
"""Who starts the Bluetooth link: the Vader or this laptop?

vader_calls.py status            can the laptop be called right now, and what is connected
vader_calls.py watch [SECONDS]   report every new classic link and which side started it

Reads the kernel's own connection list, where each link is marked incoming or
outgoing. Needs no root and never starts a connection. Reads the Vader's
address from private/vader_ns.json."""
import fcntl, json, os, socket, struct, sys, time

HCIGETDEVINFO, HCIGETCONNLIST = 0x800448D3, 0x800448D4
PRIVATE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "private")
STATES = {1: "connected", 5: "connecting", 6: "connecting", 7: "configuring", 8: "disconnecting"}
sock = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_RAW, socket.BTPROTO_HCI)


def can_be_called():
    buf = bytearray(struct.pack("<H", 0) + bytes(90))
    fcntl.ioctl(sock, HCIGETDEVINFO, buf)
    flags = struct.unpack_from("<I", buf, 16)[0]  # dev_id 2, name 8, bdaddr 6
    return bool(flags & 1), bool(flags & 8)       # HCI_UP, HCI_PSCAN


def links():
    buf = bytearray(struct.pack("<HH", 0, 20) + bytes(20 * 16))
    fcntl.ioctl(sock, HCIGETCONNLIST, buf)
    out = {}
    for i in range(struct.unpack_from("<HH", buf)[1]):
        handle, addr, kind, outgoing, state, _mode = struct.unpack_from("<H6sBBHI", buf, 4 + i * 16)
        if kind == 1:  # classic (ACL)
            out[":".join(f"{b:02X}" for b in addr[::-1])] = (handle, bool(outgoing), STATES.get(state, state))
    return out


def say(text):
    t = time.time()
    print(time.strftime("%H:%M:%S", time.localtime(t)) + f".{int(t * 1000) % 1000:03}", text, flush=True)


def watch(secs):
    vader = json.load(open(os.path.join(PRIVATE, "vader_ns.json")))["address"]
    old, page, calls, end = links(), None, 0, time.time() + secs
    say(f"watching; links open now: {len(old)}")
    while time.time() < end:
        up, scan = can_be_called()
        if scan != page:
            say("laptop CAN be called" if scan else f"laptop can NOT be called (radio {'on' if up else 'off'})")
            page = scan
        now = links()
        for a, (handle, outgoing, state) in now.items():
            who = "VADER" if a == vader else a[:8] + ":.."
            if a not in old or old[a][0] != handle and old[a][2] == "connected":
                say(f"{who}: new link, started by {'this laptop' if outgoing else 'THE OTHER SIDE'} ({state})")
                if a == vader and not outgoing:
                    calls += 1
                    if calls == 2:  # keep watching briefly, then finish
                        end = min(end, time.time() + 15)
            elif old[a][2] != state:
                say(f"{who}: {state}")
        for a in old.keys() - now.keys():
            say(f"{'VADER' if a == vader else a[:8] + ':..'}: link closed")
        old = now
        time.sleep(0.02)
    say(f"RESULT calls_from_the_vader={calls}")


if __name__ == "__main__":
    if sys.argv[1:2] == ["status"]:
        up, scan = can_be_called()
        print(f"radio on: {up}, can be called: {scan}")
        for a, (h, o, s) in links().items():
            print(f"  {a[:8]}:.. {s}, started by {'this laptop' if o else 'the other side'}")
    elif sys.argv[1:2] == ["watch"]:
        watch(float(sys.argv[2]) if len(sys.argv) > 2 else 60)
    else:
        sys.exit(__doc__)
