#!/usr/bin/env python3
"""Does the Vader, in its Switch (NS) position, call the last host by itself?

vader_ns_test.py run [SECONDS]   pair with it, then watch who starts the next connections
vader_ns_test.py forget          remove the pairing from this laptop

Nothing is written to the controller except the pairing it makes itself.
Addresses go to private/vader_ns.json; the screen shows them shortened."""
import json, os, re, sys, time
from gi.repository import Gio, GLib

BUS, ADAPTER = "org.bluez", "/org/bluez/hci0"
DEV, PROPS, AGENT = "org.bluez.Device1", "org.freedesktop.DBus.Properties", "/vader/agent"
STATE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "private", "vader_ns.json")
AGENT_XML = """<node><interface name="org.bluez.Agent1"><method name="Release"/><method name="Cancel"/>
<method name="RequestAuthorization"><arg type="o" direction="in"/></method>
<method name="RequestConfirmation"><arg type="o" direction="in"/><arg type="u" direction="in"/></method>
<method name="AuthorizeService"><arg type="o" direction="in"/><arg type="s" direction="in"/></method>
</interface></node>"""


def is_pad(p):
    """A Switch controller. The Wingman announces itself as a gamepad too."""
    cls, name = p.get("Class", 0), p.get("Name", "")
    if re.search(r"brook|dongole", name, re.I):
        return False
    return bool(re.search(r"pro controller|vader|flydigi", name, re.I)) or (cls >> 8 & 31) == 5 and (cls >> 2 & 15) in (1, 2)


def say(text):
    print(time.strftime("%H:%M:%S"), text, flush=True)


class Test:
    def __init__(self):
        self.bus, self.loop = Gio.bus_get_sync(Gio.BusType.SYSTEM), GLib.MainLoop()
        self.devs, self.pad, self.busy, self.ready = {}, None, False, False
        self.log = open(os.open(STATE.replace(".json", "_heard.jsonl"), os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o600), "w")
        self.linked, self.incoming, self.t_off, self.tries = False, 0, None, 0

    def call(self, path, iface, method, args=None, wait=8000):
        return self.bus.call_sync(BUS, path, iface, method, args, None, 0, wait, None)

    def objects(self):
        found = self.call("/", "org.freedesktop.DBus.ObjectManager", "GetManagedObjects").unpack()[0]
        return {p: i[DEV] for p, i in found.items() if DEV in i}

    def seen(self, path, props):
        d = self.devs.setdefault(path, {})
        d.update(props)
        if "RSSI" in props:
            self.log.write(json.dumps({"t": time.strftime("%H:%M:%S"), "path": path[-17:], "name": d.get("Name"),
                                       "class": d.get("Class"), "type": d.get("AddressType"), "rssi": d["RSSI"]}) + "\n")
            self.log.flush()
        if self.pad is None and not self.busy and "RSSI" in props and is_pad(d):
            self.busy = True
            GLib.idle_add(self.pair, path)
        if path == self.pad and "Connected" in props and self.ready:
            self.link(props["Connected"])

    def pair(self, path):
        d, a = self.devs[path], self.devs[path]["Address"]
        say(f"FOUND {d.get('Name')!r} {a[:8]}:xx:xx:{a[-2:]} class={d.get('Class', 0):#x} signal={d.get('RSSI')}")
        self.call(ADAPTER, "org.bluez.Adapter1", "StopDiscovery")

        def done(_bus, res):
            try:
                self.bus.call_finish(res)
            except GLib.Error as e:
                self.tries += 1
                say(f"pairing failed ({e.message.split(':')[-1].strip()}), still listening")
                self.busy = False
                if self.tries < 5:
                    self.call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")
                else:
                    self.loop.quit()
                return
            self.call(path, PROPS, "Set", GLib.Variant("(ssv)", (DEV, "Trusted", GLib.Variant("b", True))))
            self.pad = path
            with open(os.open(STATE, os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o600), "w") as f:
                json.dump({"address": a, "name": d.get("Name"), "class": d.get("Class")}, f)
            say("PAIRED")
            self.bus.call(BUS, path, DEV, "Connect", None, None, 0, 20000, None, self.settled)

        self.bus.call(BUS, path, DEV, "Pair", None, None, 0, 40000, None, done)
        return False

    def refresh(self):
        """BlueZ reports an unchanged device only once per scan."""
        if self.pad or self.busy:
            return self.pad is None
        try:
            self.call(ADAPTER, "org.bluez.Adapter1", "StopDiscovery")
            self.call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")
        except GLib.Error as e:
            say(f"scan restart: {e.message.split(':')[-1].strip()}")
        return True

    def settled(self, _bus, res):
        try:
            self.bus.call_finish(res)
        except GLib.Error as e:
            say(f"first connection: {e.message.split(':')[-1].strip()}")
        self.linked = bool(self.objects().get(self.pad, {}).get("Connected"))
        self.ready = True
        say(f"READY connected={self.linked}. From here this laptop never starts a connection.")

    def link(self, up):
        if up and not self.linked:
            self.incoming += 1
            gap = f" {time.time() - self.t_off:.1f} s after it left" if self.t_off else ""
            say(f"CALLED BY THE VADER (#{self.incoming}){gap}")
            if self.incoming == 2:
                GLib.timeout_add_seconds(5, self.loop.quit)
        elif not up and self.linked:
            self.t_off = time.time()
            say("disconnected (off)")
        self.linked = up

    def run(self, secs):
        node = Gio.DBusNodeInfo.new_for_xml(AGENT_XML)
        self.bus.register_object(AGENT, node.interfaces[0], lambda *a: a[-1].return_value(None), None, None)
        mgr = ("/org/bluez", "org.bluez.AgentManager1")
        self.call(*mgr, "RegisterAgent", GLib.Variant("(os)", (AGENT, "NoInputNoOutput")))
        self.call(*mgr, "RequestDefaultAgent", GLib.Variant("(o)", (AGENT,)))
        sub = self.bus.signal_subscribe
        sub(BUS, "org.freedesktop.DBus.ObjectManager", "InterfacesAdded", None, None, 0,
            lambda *a: [self.seen(p, i[DEV]) for p, i in [a[5].unpack()] if DEV in i])
        sub(BUS, PROPS, "PropertiesChanged", None, None, 0,
            lambda *a: [self.seen(a[2], a[5].unpack()[1])] if a[5].unpack()[0] == DEV else None)
        for p, d in self.objects().items():
            self.devs[p] = {k: v for k, v in d.items() if k != "RSSI"}
        self.call(ADAPTER, "org.bluez.Adapter1", "SetDiscoveryFilter",
                  GLib.Variant("(a{sv})", ({"Transport": GLib.Variant("s", "bredr")},)))
        self.call(ADAPTER, "org.bluez.Adapter1", "StartDiscovery")
        GLib.timeout_add_seconds(20, self.refresh)
        say("listening for a Switch controller in pairing mode")
        GLib.timeout_add(int(secs * 1000), self.loop.quit)
        self.loop.run()
        say(f"RESULT paired={self.pad is not None} calls_from_the_vader={self.incoming}")


def forget():
    address = json.load(open(STATE))["address"]
    Test().call(ADAPTER, "org.bluez.Adapter1", "RemoveDevice",
                GLib.Variant("(o)", (f"{ADAPTER}/dev_{address.replace(':', '_')}",)))
    print("removed from this laptop")


if __name__ == "__main__":
    if sys.argv[1:2] == ["forget"]:
        forget()
    elif sys.argv[1:2] == ["run"]:
        Test().run(float(sys.argv[2]) if len(sys.argv) > 2 else 900)
    else:
        sys.exit(__doc__)
