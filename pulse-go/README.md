# Pulse in Go

A port of [`pulse/`](../pulse/) made to compare languages. It has the same routes, pages, settings and database tables. It needs Go 1.27 and a C compiler.

```sh
go build -o pulse-go .
./pulse-go
```

The environment variables are listed in the [Blood version's README](../pulse/README.md). The benchmark is in [`pulse-bench/`](../pulse-bench/).
