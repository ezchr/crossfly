# Java protocol (server/java/protocol)

The Minecraft Java Edition protocol in Go: the protocol half of the Java crossplay in Crossfly.
It has no Dragonfly dependency. It is a copy of [ezchr/go-mcjava](https://github.com/ezchr/go-mcjava)
(v0.2.0) with the import paths changed; protocol changes go into go-mcjava first.

Java **26.4** (protocol 778), **26.3** (777) and **26.2** (776) clients are supported. A server is
written against 26.4; the `version` package converts its ids for 26.3 and 26.2 clients, and `play`
writes the packets whose layout changed per version.

It is written for speed and to sit inside a server: framing does not allocate, buffers are
bounds-checked, and the encoders are checked byte for byte against vanilla.

| Package | What it does |
|---|---|
| `wire` | Data types, packet framing, compression and encryption |
| `v778`, `v777`, `v776` | Packet ids, registries and configuration packets per version, generated from Mojang's data reports and a vanilla join |
| `version` | Maps the ids a 26.4 server writes to an older client's (packets, block states, registries) |
| `server` | Handshake, status, offline and online (Microsoft) login, Velocity modern forwarding, login cookies, and configuration, with per-IP and auth limits |
| `chunk` | `level_chunk_with_light` encoding and decoding |
| `item` | Item stacks (slots) with data component patches, per version: the wire form of every data component (122 in 26.3), so any stack is read and written again byte for byte, and for a 26.2 client with its ids and forms; typed values for the ones servers set (profile, banner patterns, trim, fireworks, books, containers, attribute modifiers, food, tools...) |
| `recipe` | The recipe book: recipe displays and slot displays (`recipe_book_add`, `recipe_book_remove`, `recipe_book_settings`, `place_ghost_recipe`) and the client's `place_recipe`, for both versions |
| `text` | Network NBT text components and legacy colour codes (colours from `server/textcolour`) |
| `play` | The play packets whose layout differs between 26.4, 26.3 and 26.2 (spawn info, entity_position_sync, explode, transfer, player_action, command arguments) |
| `cmd/javagen`, `cmd/remapgen` | Generate the `vNNN` packages and the remap tables from Mojang's reports |
| `cmd/jbot`, `cmd/jbot262`, `cmd/capbot`, `cmd/jflat`, `cmd/chunkdiff` | Scripted test clients (26.3, 26.2, and capbot for 26.4), a flat test server, and a chunk comparison tool |

## Licence

MIT. The AES/CFB8 cipher in `internal/cfb8` comes from [Tnze/go-mc](https://github.com/Tnze/go-mc)
(MIT). Data in `v778`, `v777` and `v776` is generated from Mojang's server reports.
