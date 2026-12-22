"""Benchmarks the Blood and Node versions on identical databases.

usage: python3 bench.py PATH_TO_BLOOD_BINARY PATH_TO_LOAD

Each server gets one CPU and the load generator gets others. Rounds alternate between the two, and
the median of three is reported.
"""
import json, os, shutil, sqlite3, statistics, subprocess, sys, tempfile, time, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
BLOOD, LOAD = map(os.path.abspath, sys.argv[1:3])
CMD = {"blood": [BLOOD], "node": ["node", "--disable-warning=ExperimentalWarning", f"{HERE}/../main.js"]}
PORT = {"blood": 4871, "node": 4872}
ROUNDS, SECS = 3, 2


def start(name, db):
    env = {**os.environ, "TZ": "America/New_York", "PULSE_PORT": str(PORT[name]), "PULSE_DB": db, "PULSE_PASSWORD": "", "NODE_ENV": "production"}
    t = time.perf_counter()
    p = subprocess.Popen(["taskset", "-c", "0", *CMD[name]], env=env, stderr=subprocess.DEVNULL)
    while True:
        try:
            urllib.request.urlopen(f"http://127.0.0.1:{PORT[name]}/healthz").read()
            return p, (time.perf_counter() - t) * 1000
        except OSError:
            time.sleep(0.001)


def stop(p):
    p.terminate()
    p.wait(10)


def rss(p):
    return next(int(l.split()[1]) / 1024 for l in open(f"/proc/{p.pid}/status") if l.startswith("VmRSS"))


def load(name, path, conns, secs, form=None):
    r = subprocess.run(["taskset", "-c", "2,3", LOAD, f"http://127.0.0.1:{PORT[name]}{path}", str(conns), str(secs), *([form] if form else [])],
                       capture_output=True, text=True, check=True)
    return json.loads(r.stdout)


def seed(path, things, beats):
    p, _ = start("blood", path)
    stop(p)
    d = sqlite3.connect(path)
    now = int(time.time())
    for t in range(things):
        i = d.execute("INSERT INTO things(slug, name) VALUES(?, ?)", (f"thing-{t}", f"Thing number {t}")).lastrowid
        d.executemany("INSERT INTO beats(thing_id, at) VALUES(?, ?)", [(i, now - 86400 * (7 * k + t % 7)) for k in range(beats)])
    d.commit()
    d.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    d.close()


with tempfile.TemporaryDirectory(dir=os.environ.get("BENCH_DIR")) as tmp:
    for label, things, beats, cases in [
        ("household: 20 things, 600 entries", 20, 30, [("home, 1 visitor", "/", 1, None), ("home, 16 at once", "/", 16, None),
                                                     ("health check, 16 at once", "/healthz", 16, None), ("record a tap", "/t/thing-1/beat", 1, "on=2026-01-05&back=home")]),
        ("huge: 100 things, 50,000 entries", 100, 500, [("home, 1 visitor", "/", 1, None), ("home, 16 at once", "/", 16, None)]),
    ]:
        print(f"\n{label}")
        seed(f"{tmp}/seed.db", things, beats)
        ps, boots, idle = {}, {}, {}
        for n in CMD:
            db = f"{tmp}/{n}{things}.db"
            shutil.copy(f"{tmp}/seed.db", db)
            times = []
            for _ in range(5):
                p, ms = start(n, db)
                times.append(ms)
                stop(p)
            boots[n] = statistics.median(times)
            ps[n], _ = start(n, db)
            time.sleep(0.3)
            idle[n] = rss(ps[n])
            load(n, "/", 4, 3)  # Lets Node's compiler warm up.
        print(f"  {'':26}{'blood':>28}{'node':>28}")
        for case, path, conns, form in cases:
            got = {n: [] for n in CMD}
            for _ in range(ROUNDS):
                for n in CMD:
                    got[n].append(load(n, path, conns, SECS, form))
            line = f"  {case:26}"
            for n in CMD:
                m = {k: statistics.median(r[k] for r in got[n]) for k in ("rps", "p50", "p99")}
                line += f"{m['rps']:9.0f}/s {m['p50']:6.2f}/{m['p99']:6.2f} ms"
                if any(r["errors"] for r in got[n]):
                    line += "!"
            print(line, flush=True)
        for what, v in [("start-up, ms", boots), ("memory idle, MB", idle), ("memory after load, MB", {n: rss(ps[n]) for n in CMD})]:
            print(f"  {what:26}" + "".join(f"{v[n]:28.0f}" for n in CMD))
        for p in ps.values():
            stop(p)
        os.remove(f"{tmp}/seed.db")
print("\n(requests per second, then median/99th percentile latency)")
