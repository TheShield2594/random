# Pulse in Node.js

A port of [`pulse/`](../pulse/) made to compare the two languages. It has the same routes, pages, settings and database tables, and needs no packages: only Node 22.13 or newer.

```sh
npm start
```

## Results

Measured on 22 December 2026 with Blood 0.0.19 and Node 22.24.0 on a Linux cloud machine. Each server was pinned to one CPU. Speeds are the median of three rounds.

| | Blood | Node |
|---|---:|---:|
| **Household: 20 things, 600 entries** | | |
| Home page, one visitor (median) | 0.41 ms | 0.51 ms |
| Home page, 16 at once | 2,803/s | 2,081/s |
| Health check, 16 at once | 84,732/s | 76,981/s |
| Recording a tap (median) | 1.58 ms | 1.36 ms |
| Recording a tap (99th percentile) | 1.92 ms | 6.80 ms |
| Memory idle / after load | 8 / 13 MB | 58 / 139 MB |
| **Huge: 100 things, 50,000 entries** | | |
| Home page, one visitor (median) | 21.7 ms | 43.6 ms |
| Home page, 16 at once | 47/s | 23/s |
| Memory after load | 27 MB | 282 MB |
| **Either size** | | |
| Start-up | 3–5 ms | about 60 ms |
| Program and runtime | 6 MB | 118 MB |
| Docker image | 141 MB | 326 MB |

What to keep in mind:

- The machine and load generator were shared, so small differences don't mean much.
- The Docker images use different base systems, Ubuntu for Blood and `node:22-bookworm-slim` for Node.
- Node uses standard SQLite and Blood uses its own, so this compares the two stacks and not only the languages.
- Both flush to disk once per recorded tap.
- The Node version remembers time zone lookups, because `Intl` is slow to ask 50,000 times.

## Run it again

```sh
(cd ../pulse && blood pkg fetch && blood build -o pulse.bin)
python3 compare.py ../pulse/pulse.bin              # both versions give the same answers
go build -o /tmp/load bench/load.go
python3 bench/bench.py ../pulse/pulse.bin /tmp/load
```
