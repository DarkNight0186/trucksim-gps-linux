# TruckSim GPS Telemetry Plugin

Native DLL plugin for Euro Truck Simulator 2 and American Truck Simulator that streams real-time telemetry data via shared memory. Used by the [PC Telemetry Server](https://github.com/TruckSim-GPS/trucksim-gps-server) to provide truck position and game state to the TruckSim GPS mobile app.

Fork of [RenCloud/scs-sdk-plugin](https://github.com/RenCloud/scs-sdk-plugin), originally based on [nlhans/ets2-sdk-plugin](https://github.com/nlhans/ets2-sdk-plugin).

## How It Works

The plugin registers with the SCS Telemetry SDK and writes game data into a Memory Mapped File (MMF) at `Local\TSGPSTelemetry` (32 KB). The PC Telemetry Server reads this shared memory region to serve telemetry over HTTP.

The data structure is defined in `scs-telemetry/inc/scs-telemetry-common.hpp` (`scsTelemetryMap_t`). The C# reader that parses this struct has been moved to the [PC Telemetry Server](https://github.com/TruckSim-GPS/trucksim-gps-server) repository under `source/Funbit.Ets.Telemetry.Server/SCSSdkClient/`.

## Infotainment zone

`scsInfotainment_t` at offset 30736 of the same map (plugin revision 17). The reader writes a recipe and requests; the plugin finds a value in its own process with the recipe, reads it about every 100 ms and presses the `infotainment` input of its semantical device until the value equals a target. It never writes game memory. All fields are 32-bit unsigned.

| Offset | Field | Written by |
|---|---|---|
| 0 | `recipeSerial` | reader: a new non-zero value after the text and its length |
| 4 | `recipeLength` | reader: bytes of `recipe`, at most 1024 |
| 8 | `request` | reader: a new id after `target` |
| 12 | `target` | reader |
| 16 | `status` | plugin: 0 no recipe, 1 searching, 2 ok, 3 not ready, 4 unavailable, 5 bad recipe |
| 20 | `statusSerial` | plugin: the `recipeSerial` the status belongs to |
| 24 | `page` | plugin: the value, `0xFFFFFFFF` while not ready |
| 28 | `pages` | plugin: the child count |
| 32 | `truckConfigCount` | plugin: `truck` configuration events seen, the empty ones included |
| 36 | `pressCount` | plugin: presses delivered to the game |
| 40 | `requestAck` | plugin: the last request finished (read it before `requestResult`) |
| 44 | `requestResult` | plugin: 1 done, 2 ignored (a press did not change the value within 1 s), 3 gave up (`pages` presses without reaching the target), 4 rejected (status not ok, or `target >= pages`) |
| 64 | `recipe` | reader: the recipe text |

The plugin zeroes the map when the game starts: write the recipe again when `status` reads 0. A recipe is searched once per serial. A new serial is not taken while the recipe reads (`ok` or `not ready`), and otherwise at most 30 s after the last one taken; until then `statusSerial` keeps the old one. `unavailable` (no match, a read that failed, or `page >= pages` for 1 s) stays until a new serial. The fields are not one atomic snapshot. A newer request replaces the one in progress.

Recipe text, one statement per line, tokens separated by spaces:

```
field <S> <name> [<delta>]          S = the qword at <delta> (default -24) from the pointer in .data to the string <name> in .rdata
anchor <pattern>                    must match exactly once in .text
lookback <bytes>                    window before the anchor for the captures (at most 4096)
capture <pattern>                   last match within the window (up to 8)
vote <within> <below> <site> / <load>   optional: binds the load's one capture by a vote over all of .text
value <S> <term>...                 a = S, then a = [a] + term for each term; the 32-bit value at a
node <S> <term>...                  the same chain; the pointer at a is the node that holds the children
children <array> <count> <id> <step> <max>
```

A pattern is up to 32 bytes and 4 captures: a hex byte (`8B`), `??`, or a capture `{S:u8}`, `{S:u32}` or `{S:rel32}` (rel32: the address right after the match plus the signed value). A capture of a symbol already bound is matched as that value instead. Symbols are single letters `A` to `Z`; a chain has up to 8 terms; a term is a symbol or a number (`0x` hex or decimal, an optional leading `+`). `pages` counts the node's children (pointers in `array`, 32-bit `count`) whose 32-bit `id` is a multiple of `step` between `step` and `step * max`. A vote finds every match of the `site` pattern (its captures must be bound already); after each, the first match of the `load` pattern starting at most `within` bytes (at most 64) after it whose capture (`u8` or `u32`, a symbol not bound yet) is below `below` is one vote. The value with the most votes binds the symbol; with no vote or a tie it stays unbound, which fails the recipe only if a chain uses it. Statements are evaluated in a fixed order: fields, anchor, captures, vote, chains. Any malformed line makes the recipe `bad recipe`.

## Building

Requires Visual Studio 2022 with the v143 C++ toolset.

**Solution:** `scs-telemetry/vs2012/scs-telemetry.sln`

Build both `Release|x64` and `Release|Win32` configurations. Output DLLs are named `trucksim-gps-telemetry.dll`.

After building, copy the DLLs into `server/TruckSimGPSPlugins/` of the [trucksim-gps-server](https://github.com/TruckSim-GPS/trucksim-gps-server) repository.

## Installation

The PC Telemetry Server handles DLL installation automatically. It copies the bundled plugin to `{GamePath}/bin/win_x64/plugins/` and `{GamePath}/bin/win_x86/plugins/` during its setup wizard.

For manual installation, place the DLL in the game's `bin/win_x64/plugins/` directory (create the `plugins` folder if it doesn't exist).
