"""Benchmarks versions of Pulse on identical databases.

usage: python3 bench.py PATH_TO_LOAD household|huge NAME=COMMAND...

Each server gets CPU 0 and the load generator gets CPUs 2 and 3. Rounds alternate between the
versions, and the median of three is reported.
"""
import json, os, shlex, shutil, sqlite3, statistics, subprocess, sys, tempfile, time, urllib.request

LOAD, SIZE = os.path.abspath(sys.argv[1]), sys.argv[2]
CMD = {name: shlex.split(cmd) for name, cmd in (arg.split("=", 1) for arg in sys.argv[3:])}
PORT = {name: 4871 + i for i, name in enumerate(CMD)}
ROUNDS, SECS = 3, 2
HOME = [("home, 1 visitor", "/", 1, None), ("home, 16 at once", "/", 16, None)]
THINGS, BEATS, CASES = {
    "household": (20, 30, [*HOME, ("health check, 16 at once", "/healthz", 16, None),
                           ("record a tap", "/t/thing-1/beat", 1, "on=2026-01-05&back=home")]),
    "huge": (100, 500, HOME),
}[SIZE]


def start(name, db):
    env = {**os.environ, "TZ": "America/New_York", "PULSE_PORT": str(PORT[name]), "PULSE_DB": db, "PULSE_PASSWORD": "", "NODE_ENV": "production"}
    t = time.perf_counter()
    p = subprocess.Popen(["taskset", "-c", "0", *CMD[name]], env=env, stderr=subprocess.DEVNULL)
    while True:
        try:
            urllib.request.urlopen(f"http://127.0.0.1:{PORT[name]}/healthz").read()
            return p, (time.perf_counter() - t) * 1000
        except OSError:
            if p.poll() is not None:
                sys.exit(f"{name} stopped with exit code {p.returncode}")
            time.sleep(0.001)


def stop(p):
    p.terminate()
    p.wait(10)


def rss(p):
    with open(f"/proc/{p.pid}/status") as f:
        return next(int(line.split()[1]) / 1024 for line in f if line.startswith("VmRSS"))


def load(name, path, conns, secs, form=None):
    r = subprocess.run(["taskset", "-c", "2,3", LOAD, f"http://127.0.0.1:{PORT[name]}{path}", str(conns), str(secs), *([form] if form else [])],
                       capture_output=True, text=True, check=True)
    return json.loads(r.stdout)


def seed(path):
    p, _ = start(next(iter(CMD)), path)
    stop(p)
    d = sqlite3.connect(path)
    now = int(time.time())
    for t in range(THINGS):
        i = d.execute("INSERT INTO things(slug, name) VALUES(?, ?)", (f"thing-{t}", f"Thing number {t}")).lastrowid
        d.executemany("INSERT INTO beats(thing_id, at) VALUES(?, ?)", [(i, now - 86400 * (7 * k + t % 7)) for k in range(BEATS)])
    d.commit()
    d.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    d.close()


def row(label, values):
    print(f"{label:26}" + "".join(f"{v:>27}" for v in values), flush=True)


with tempfile.TemporaryDirectory(dir=os.environ.get("BENCH_DIR")) as tmp:
    seed(f"{tmp}/seed.db")
    servers, boot, idle = {}, {}, {}
    for n in CMD:
        db = f"{tmp}/{n}.db"
        shutil.copy(f"{tmp}/seed.db", db)
        times = []
        for _ in range(5):
            p, ms = start(n, db)
            times.append(ms)
            stop(p)
        boot[n] = statistics.median(times)
        servers[n], _ = start(n, db)
        time.sleep(0.3)
        idle[n] = rss(servers[n])
        load(n, "/", 4, 3)  # Lets Node's compiler warm up.
    print(f"{SIZE}: {THINGS} things, {THINGS * BEATS:,} entries. Requests per second, then median/99th percentile latency in ms")
    row("", CMD)
    for case, path, conns, form in CASES:
        got = {n: [] for n in CMD}
        for _ in range(ROUNDS):
            for n in CMD:
                got[n].append(load(n, path, conns, SECS, form))
        cells = []
        for n in CMD:
            rps, p50, p99 = (statistics.median(r[k] for r in got[n]) for k in ("rps", "p50", "p99"))
            failed = " ERRORS" if any(r["errors"] for r in got[n]) else ""
            cells.append(f"{rps:.0f}/s {p50:.2f}/{p99:.2f}{failed}")
        row(case, cells)
    row("start-up, ms", [f"{boot[n]:.0f}" for n in CMD])
    row("memory idle, MB", [f"{idle[n]:.0f}" for n in CMD])
    row("memory after load, MB", [f"{rss(servers[n]):.0f}" for n in CMD])
    for p in servers.values():
        stop(p)
