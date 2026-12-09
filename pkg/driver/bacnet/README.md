# Smart Core BACnet/IP driver

This package implements integration between BACnet/IP and Smart Core. The driver uses a
Vanti [fork of gobacnet](https://github.com/smart-core-os/gobacnet/tree/write) maintained on the `write` branch.

The driver interprets [config](config/root.go) and sets up connections to BACnet devices and associates BACnet objects
with Smart Core traits and properties.

There's a definitive sample config file in [config/testdata](config/testdata/sample.json5). The driver only supports
JSON (not json5), but the json5 helps with documenting the properties available.

**Sample BACnet driver config**

```json
{
  "type": "bacnet", "name": "MyDriverImpl",
  "devices": [
    {
      "id": 10002,
      "objects": [
        {"id": "BinaryValue:1", "trait": "smartcore.traits.OnOff"}
      ]
    }
  ],
  "traits": [
    {
      "name": "thermostat", "kind": "smartcore.traits.AirTemperature",
      "setPoint": {"device": 10002, "object": "AnalogInput:0"},
      "ambientTemperature": {"device": 10002, "object": "AnalogOutput:0"}
    }
  ]
}
```

## BACnet - Smart Core Mapping

The driver does not make any assumptions about which objects implement which traits. If an object does map well to the
semantics of a trait then you can specify this in the `devices.objects.trait` property as shown in the example above. If
an Object->Trait mapping isn't implemented it can be added into the [adapt](adapt) package where each go file contains
mappings from that BACnet object type into relevant traits.

More complicated mappings from multiple objects to a single named trait are configured via the `traits` config property
and the [merge](merge) package.

The driver also publishes a non-Smart Core gRPC API described in [bacnet.proto](rpc/bacnet.proto) that provides low
level access to BACnet services like ReadProperty and WriteProperty against configured devices.

## Trait health

Each trait in `traits` publishes a "Trait Status Check" health check for its own BACnet reads. The check goes abnormal,
with code `BACnet Communication Error`, once the trait's reads have been failing for `health.faultAfter`, and clears on
the first poll where every read succeeds. This stops a single dropped or slow read raising a fault that clears itself a
poll later.

```json
{
  "name": "room-1-temp", "kind": "smartcore.bos.Temperature",
  "health": {"occupantImpact": "COMFORT", "faultAfter": "30s"},
  "measured": {"device": 10002, "object": "AnalogInput:0"}
}
```

- `faultAfter` defaults to `2m`. `0s` raises the fault on the first failed read.
- The check goes abnormal on the first failed read that comes at least `faultAfter` after the reads began failing. While
  the trait is pulled it polls every `pollPeriod` (default 10s), so that is about `faultAfter` after the first failure.
  With only the keep-alive poll running it is the second failed keep-alive poll, so up to `pollKeepAlive` (default 5m)
  later.
- Any poll counts, including those run for a Get or Update.
- One clean poll ends the streak, so a device whose reads fail most of the time but succeed at least once every
  `faultAfter` stays NORMAL. That is accepted on purpose: clearing as soon as reads work again keeps a real recovery
  from lingering as a fault, and a device that intermittent still answers, so its trait values keep updating.

## Meter and electric reading checks

Meter and electric traits drop readings that can't be right. A dropped reading is treated as a failed read: nothing is
stored for that poll, so history has a gap rather than a guessed value, and the trait's health check goes abnormal if it
lasts for `health.faultAfter`. Drops are logged as `dropped implausible reading`, at most once every 10 minutes for each
reading, with a count of the drops since the last log line.

A reading is dropped when:

- it is not a finite number (NaN or infinity);
- it is below the value source's `min` or above its `max`, if set;
- it is a Meter `usage` or `production` reading lower than the last one stored, unless it is a reset (below).

```json
{
  "name": "mains", "kind": "smartcore.bos.Meter",
  "usage": {"device": 10002, "object": "AnalogInput:1", "min": 0, "max": 10000000},
  "unit": "kWh",
  "counterResetAfter": "15m"
}
```

- `min` and `max` can be set on any value source of a Meter or Electric trait. They apply after `scale`, and either can
  be left out. Other traits ignore them.
- **Counter resets and rollovers.** A meter that is reset or replaced, or whose register rolls over, reads lower than
  before and keeps reading lower. A gateway glitch, such as a single zero, doesn't last. So once readings have stayed
  below the last stored value for `counterResetAfter` (default `15m`), without falling further, the current reading is
  stored as the counter's new base. Until then every lower reading is dropped. If the readings fall again during that
  time, the wait starts over.
- The last stored value is kept in memory only. After a restart the first reading is accepted whatever it is.

## BACnet - Destination Network Addressing

One project worked on, that uses this driver had the following setup:

```
controller-1/ DeviceID 1100
├─ fcu-1 DeviceID 1111
├─ fcu-2 DeviceID 1112
controller-2/ DeviceID 1200
├─ fcu-3 DeviceID 1211
├─ fcu-4 DeviceID 1212
```

The controllers were BACnet/IP devices, that connected to FCUs and other field devices over [BACnet MS/TP (RS485)](http://www.bacnetwiki.com/wiki/index.php?title=BACnet_MS/TP). The controllers were all on the BMS VLAN, and this driver was running on a separate SC VLAN with UDP traffic on port `0xBAC0` allowed to the BMS VLAN; broadcast traffic wasn't supported/set-up.

It was noticed that YABE on the BMS VLAN would discover all controllers and all FCUs, and be able to make requests to specific FCUs. However, from the SC VLAN, any request to a specific FCU device ID, sent to a controller IP address, would respond with an error `unknown-object`.

It was discovered that a destination network and address must also be specified in the request. This ends up in the [NPDU packet](http://www.bacnetwiki.com/wiki/index.php?title=Network_Layer_Protocol_Data_Unit), and can be inspected with Wireshark. In this particular case the information we need was (partially) encoded into the device IDs: FCU device ID `1211` was on destination network `50012`, and had address `11`; this could only be found out because we had YABE working on VLAN, else we'd have had to ask for extra information. Also, because they had their software auto-assign IDs, which made the pattern I suppose.

### TL;DR

For some BACnet requests you may need to set a destination network and address, as well as `IP:port`, and device ID. This is configured by the `Comm#Destination` field.
