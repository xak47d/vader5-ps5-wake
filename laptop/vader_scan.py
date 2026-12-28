#!/usr/bin/env python3
"""Listen on Bluetooth LE and classic for a gamepad turning on.
Usage: vader_scan.py SECONDS LOGFILE
Prints gamepads as they appear; LOGFILE gets every sighting (JSON lines) for later comparison.
Stops 45 s after the first gamepad, or after SECONDS."""
import json, re, sys, time
from gi.repository import Gio, GLib

BUS, ADAPTER, DEV = "org.bluez", "/org/bluez/hci0", "org.bluez.Device1"


def is_gamepad(p):
    cls, uuids = p.get("Class", 0), " ".join(p.get("UUIDs", []))
    return bool(
        re.search(r"xbox|flydigi|vader|gamepad|pro controller|wireless controller", p.get("Name", ""), re.I)
        or p.get("Icon") == "input-gaming" or p.get("Appearance") in (0x3C3, 0x3C4)
        or (cls >> 8 & 0x1F) == 5 and (cls >> 2 & 0xF) in (1, 2)       # peripheral: joystick / gamepad
        or "00001812-" in uuids)                                        # HID over GATT


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    secs, log = float(sys.argv[1]), open(sys.argv[2], "w")
    bus, loop, t0 = Gio.bus_get_sync(Gio.BusType.SYSTEM), GLib.MainLoop(), time.time()
    devs, shown, count = {}, {}, [0]

    def call(path, iface, method, args=None):
        return bus.call_sync(BUS, path, iface, method, args, None, 0, 8000, None)

    def sighting(path, props):
        d = devs.setdefault(path, {})
        d.update(props)
        now = time.time()
        log.write(json.dumps({"t": round(now, 2), "path": path[-17:], **props}, default=str) + "\n"); log.flush()
        if is_gamepad(d) and "RSSI" in props and now - shown.get(path, 0) > 2:
            if not shown:
                GLib.timeout_add_seconds(45, loop.quit)
            shown[path] = now
            kind = "classic" if d.get("Class") else "LE"
            print(f"{time.strftime('%H:%M:%S')} GAMEPAD {kind} {d.get('Address', '')[:8]}:xx:xx:{d.get('Address', '')[-2:]} "
                  f"({d.get('AddressType')}) name={d.get('Name')!r} signal={d.get('RSSI')}", flush=True)

    def added(_c, _s, _p, _i, _n, args):
        path, ifaces = args.unpack()
        if DEV in ifaces:
            sighting(path, ifaces[DEV])

    def changed(_c, _s, path, _i, _n, args):
        iface, props, _ = args.unpack()
        if iface == DEV:
            sighting(path, props)

    bus.signal_subscribe(BUS, "org.freedesktop.DBus.ObjectManager", "InterfacesAdded", None, None, 0, added)
    bus.signal_subscribe(BUS, "org.freedesktop.DBus.Properties", "PropertiesChanged", None, None, 0, changed)
    for path, ifaces in call("/", "org.freedesktop.DBus.ObjectManager", "GetManagedObjects").unpack()[0].items():
        if DEV in ifaces:
            devs[path] = dict(ifaces[DEV]); devs[path].pop("RSSI", None)
    call(ADAPTER, "org.bluez.Adapter1", "SetDiscoveryFilter", GLib.Variant("(a{sv})", ({
        "Transport": GLib.Variant("s", "auto"), "DuplicateData": GLib.Variant("b", True)},)))
    call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")
    print(f"{time.strftime('%H:%M:%S')} listening (LE + classic)", flush=True)
    GLib.timeout_add(int(secs * 1000), loop.quit)
    loop.run()
    print(f"{time.strftime('%H:%M:%S')} done after {time.time() - t0:.0f}s: {len(devs)} devices, {len(shown)} gamepads")


if __name__ == "__main__":
    main()
