#!/usr/bin/env python3
"""Does the Wingman stop announcing itself over classic Bluetooth when a controller connects to it?
Usage: wingman_watch.py SECONDS
Timeline of: Wingman heard / silent (Bluetooth), its USB re-plugs, and controller input coming through it."""
import glob, os, struct, sys, time
from gi.repository import Gio, GLib

BUS, ADAPTER, DEV, NAME = "org.bluez", "/org/bluez/hci0", "org.bluez.Device1", "Brook Dongole"
ROUND = 6    # seconds per search round; BlueZ only repeats an unchanged signal in a new round
SILENT = 20  # seconds without a sighting before calling it silent


def say(msg):
    print(time.strftime("%H:%M:%S"), msg, flush=True)


def main():
    secs = float(sys.argv[1])
    bus, loop = Gio.bus_get_sync(Gio.BusType.SYSTEM), GLib.MainLoop()
    st = {"path": None, "times": [], "silent": None, "pads": {}, "input": 0}

    def call(path, iface, method, args=None):
        return bus.call_sync(BUS, path, iface, method, args, None, 0, 8000, None)

    def heard():
        now = time.monotonic()
        if st["silent"] is not False:
            say("Wingman HEARD over Bluetooth")
            if st["silent"] and st["input"]:  # silent while the controller was in use, now back: full cycle seen
                GLib.timeout_add_seconds(5, loop.quit)
        st["silent"] = False
        st["times"].append(now)

    def check(path, props):
        if props.get("Name") == NAME:
            st["path"] = path
        if path == st["path"] and "RSSI" in props:
            heard()

    def added(_c, _s, _p, _i, _n, args):
        path, ifaces = args.unpack()
        if DEV in ifaces:
            check(path, ifaces[DEV])

    def changed(_c, _s, path, _i, _n, args):
        iface, props, _ = args.unpack()
        if iface == DEV:
            check(path, props)

    def poll():
        now = time.monotonic()
        if st["silent"] is False and now - st["times"][-1] > SILENT:
            st["silent"] = True
            say(f"Wingman SILENT over Bluetooth (last heard {now - st['times'][-1]:.0f}s ago)")
        pads = {p for p in glob.glob("/dev/input/by-id/usb-Brook_Gaming_Controller_*-event-joystick")}
        for p in pads - st["pads"].keys():
            try:
                st["pads"][p] = os.open(p, os.O_RDONLY | os.O_NONBLOCK)
                say(f"Wingman USB gamepad present ({'if01' if '-if01-' in p else 'main'})")
            except OSError:
                pass
        for p, fd in list(st["pads"].items()):
            try:
                while data := os.read(fd, 24 * 64):
                    for o in range(0, len(data) - 23, 24):
                        typ, code, val = struct.unpack_from("HHi", data, o + 16)
                        if typ == 1 and val == 1 and now - st["input"] > 3:
                            st["input"] = now
                            say(f"controller button through Wingman (code {code:#x})")
            except BlockingIOError:
                pass
            except OSError:
                os.close(fd); del st["pads"][p]
                say("Wingman USB gamepad went away")
        return True

    bus.signal_subscribe(BUS, "org.freedesktop.DBus.ObjectManager", "InterfacesAdded", None, None, 0, added)
    bus.signal_subscribe(BUS, "org.freedesktop.DBus.Properties", "PropertiesChanged", None, None, 0, changed)
    for path, ifaces in call("/", "org.freedesktop.DBus.ObjectManager", "GetManagedObjects").unpack()[0].items():
        if ifaces.get(DEV, {}).get("Name") == NAME:
            st["path"] = path
    call(ADAPTER, "org.bluez.Adapter1", "SetDiscoveryFilter", GLib.Variant("(a{sv})", ({
        "Transport": GLib.Variant("s", "bredr"), "RSSI": GLib.Variant("n", -120)},)))
    call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")

    def next_round():
        try:
            call(ADAPTER, "org.bluez.Adapter1", "StopDiscovery")
            time.sleep(0.2)
            call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")
        except GLib.Error as e:
            say(f"search restart failed: {e.message}")
        return True

    GLib.timeout_add_seconds(ROUND, next_round)
    say("watching")
    GLib.timeout_add(200, poll)
    GLib.timeout_add(int(secs * 1000), loop.quit)
    loop.run()
    t = st["times"]
    gaps = sorted(b - a for a, b in zip(t, t[1:]))
    say(f"done: heard {len(t)} times" + (f", longest gap {gaps[-1]:.0f}s, median {gaps[len(gaps) // 2]:.1f}s" if gaps else ""))


if __name__ == "__main__":
    main()
