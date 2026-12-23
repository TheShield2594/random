# Pulse in four languages

[Pulse](../pulse/) was written in Blood and then ported to [Rust](../pulse-rust/), [Go](../pulse-go/) and [Node.js](../pulse-node/). All four have the same routes, pages, settings and database tables.

Measured on 22 December 2026 on a Linux cloud machine, with Blood 0.0.19, Rust 1.97.0, Go 1.27.5 and Node 22.24.0. Each server was pinned to one CPU. Speeds are the median of three rounds.

| | Blood | Rust | Go | Node |
|---|---:|---:|---:|---:|
| **Household: 20 things, 600 entries** | | | | |
| Home page, one visitor (median) | 0.41 ms | 0.22 ms | 0.54 ms | 0.51 ms |
| Home page, 16 at once | 2,799/s | 5,621/s | 2,087/s | 2,084/s |
| Health check, 16 at once | 68,095/s | 61,455/s | 67,864/s | 57,166/s |
| Recording a tap (median) | 1.67 ms | 0.94 ms | 1.76 ms | 1.42 ms |
| Recording a tap (99th percentile) | 2.05 ms | 1.14 ms | 2.61 ms | 7.50 ms |
| Memory idle / after load | 8 / 13 MB | 6 / 7 MB | 11 / 16 MB | 58 / 137 MB |
| **Huge: 100 things, 50,000 entries** | | | | |
| Home page, one visitor (median) | 20.7 ms | 11.4 ms | 34.0 ms | 42.9 ms |
| Home page, 16 at once | 46/s | 87/s | 29/s | 21/s |
| Memory after load | 27 MB | 10 MB | 21 MB | 302 MB |
| **Either size** | | | | |
| Start-up | 3–5 ms | 4 ms | 4–5 ms | about 60 ms |
| Program and runtime | 6.3 MB | 3.5 MB | 8.5 MB | 118 MB |
| Docker image | 141 MB | 43 MB | 45 MB | 326 MB |

What to keep in mind:

- The load generator shared the machine, so small differences don't mean much. The health check row is effectively a tie.
- This compares whole stacks. Rust (`rusqlite`), Go (`mattn/go-sqlite3`) and Node use standard SQLite, written in C. Blood uses its own engine.
- Go's database library adds a cost to every row it reads, which shows with 50,000 of them.
- Every version writes to disk once per recorded tap.
- The Docker images use different bases: Ubuntu for Blood, Debian slim for Node, and Google's minimal "distroless" images for Rust and Go. Don't read those sizes as a language difference.

## Run it again

You need all four toolchains, plus a C compiler for SQLite.

```sh
(cd ../pulse && blood pkg fetch && blood build -o pulse.bin)
(cd ../pulse-rust && cargo build --release)
(cd ../pulse-go && go build -trimpath -ldflags='-s -w' -o pulse-go .)
go build -o /tmp/load load.go

ALL=(blood=../pulse/pulse.bin rust=../pulse-rust/target/release/pulse-rust go=../pulse-go/pulse-go
     "node=node --disable-warning=ExperimentalWarning ../pulse-node/main.js")
python3 compare.py "${ALL[@]}"                    # every version gives the same answers
python3 bench.py /tmp/load household "${ALL[@]}"  # about a minute each
python3 bench.py /tmp/load huge "${ALL[@]}"
```
