import json,sys
from bluetooth_data_tools import parse_advertisement_data
from habluetooth import BluetoothServiceInfoBleak
from bleak.backends.device import BLEDevice
from bleak.backends.scanner import AdvertisementData
from bthome_ble import BTHomeBluetoothDeviceData
d=BTHomeBluetoothDeviceData(); presses=[]
for i,(at,pdu) in enumerate(json.load(open(sys.argv[1]))):
    pdu=bytes.fromhex(pdu); mac=':'.join(f'{b:02X}' for b in pdu[7:1:-1]); adv=parse_advertisement_data((pdu[8:],))
    ad=AdvertisementData(adv.local_name,{},adv.service_data,adv.service_uuids,None,-60,())
    info=BluetoothServiceInfoBleak(name=adv.local_name,address=mac,rssi=-60,manufacturer_data={},service_data=adv.service_data,service_uuids=adv.service_uuids,source='x',device=BLEDevice(mac,adv.local_name,{}),advertisement=ad,connectable=False,time=1000+at,tx_power=None)
    if i==0: print('name',adv.local_name,'| address',mac,'| supported by BTHome:',BTHomeBluetoothDeviceData().supported(info))
    u=d.update(info)
    for k,e in (u.events or {}).items(): presses.append((at,k.key,e.event_type))
print('presses Home Assistant would see:',presses)
