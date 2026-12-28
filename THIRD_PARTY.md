# Third-party parts

## Included

| Path | Origin | Licence |
| --- | --- | --- |
| `flasher/` | [flydigi-vader-5-pro-flasher](https://github.com/savely-krasovsky/flydigi-vader-5-pro-flasher) v0.4.0 (`5be23f2`), © 2026 Savely Krasovsky, with [changes](docs/how-it-works.md#changes-to-the-flasher) | MIT, [`flasher/LICENSE`](flasher/LICENSE) |
| `research/ha-beacon/wake-beacon.patch` | Changes to [flydigi-vader-5-pro-fw](https://github.com/savely-krasovsky/flydigi-vader-5-pro-fw) (`d4e6539`), © 2026 Savely Krasovsky | Apache-2.0, [`LICENSE`](research/ha-beacon/LICENSE) and [`NOTICE`](research/ha-beacon/NOTICE) in that folder |
| `vader/r1imm.json` | Made with the tables of [pi32v2-isa](https://github.com/tidelands/pi32v2-isa) (`3fc7609`), © 2026 Julius Vitkauskas | CC0-1.0 |

`laptop/ps5_wake.py` uses the method of [pywakepsx-on-bt](https://github.com/JordiMa/pywakepsx-on-bt) (MIT, © 2026 FreeTHX).

The UFW format and the BR23 commands are known from [jl-uboot-tool](https://github.com/kagaimiq/jl-uboot-tool) and [jl-misctools](https://github.com/kagaimiq/jl-misctools).

## Not included

These files belong to others. The documentation contains a few instructions of the SI firmware as quotes, nothing more.

| File | Used for | Where to get it | SHA-256 |
| --- | --- | --- | --- |
| `br23loader.bin` | Reading and writing the SI chip | `vader/get-loader.sh` | `7384429e33ee1f340fbffe46aa928a0099c163e1374a40f6f9f27468a6f16ddf` |
| SI 3.5.1.4 | The version this project changes | Your own controller, `vader/si.sh backup` | First 0x39000 bytes: `a0ab058d30071fa5e136380ff72629048872d163913296da0175e15add980e61` |
| SI 3.6.0.5 (`.ufw`) | Research only | [stock firmware archive](https://github.com/AltMugen/flydigi-vader-5-pro-stock-firmware/releases/tag/stock-7.2.2.8) | `4634d9594dbea7ed1bd981a791489e8c4352279842f86e84f60c336662eccb53` |
| RF 1.0.4.8 | Research only | Same archive | `b8dae900e58b69fc6b0329bba89041042520d7aaf27860d44ca42e08a14d3eec` |
| Wingman images | Updating the adapter | `wingman/brook_fw.py` downloads them from Brook | Brook's own checksum |
| Space Station 4.2.2.3 | Research only | [Flydigi](https://en.flydigi.com/) | – |

All product names belong to their owners.
