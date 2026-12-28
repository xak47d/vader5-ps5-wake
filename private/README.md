# private/

Your own files. Git ignores everything in here except this page. **Never publish them:** they contain Bluetooth addresses and pairing keys.

| File | Made by |
| --- | --- |
| `ps5.json` | `laptop/ps5_wake.py learn` |
| `vader_ns.json`, `vader_ns_heard.jsonl` | `laptop/vader_ns_test.py run` |
| `br23loader.bin` | `vader/get-loader.sh` |
| **`SI-backup.bin`** | `vader/si.sh backup`. **The only way back. Keep a second copy elsewhere** |
| `SI-wake-image.bin` | `vader/make_image.py` |
| `tested.sha256` | `make simulate`, when everything passed |
| `found-….bin` | `vader/si.sh rehearse` and `write`: the flash as it was before |

`git clean -x` would delete all of this.
