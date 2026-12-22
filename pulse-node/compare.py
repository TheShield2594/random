"""Sends the same requests to the Blood and Node versions and reports any answer that differs.

usage: python3 compare.py PATH_TO_BLOOD_BINARY
"""
import datetime, json, os, re, subprocess, sys, tempfile, time, urllib.error, urllib.parse, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
SERVERS = {
    "blood": [os.path.abspath(sys.argv[1])],
    "node": ["node", "--disable-warning=ExperimentalWarning", f"{HERE}/main.js"],
}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a):
        return None


OPEN = urllib.request.build_opener(NoRedirect)


def call(port, path, form=None, **headers):
    data = None if form is None else urllib.parse.urlencode(form).encode()
    req = urllib.request.Request(f"http://127.0.0.1:{port}{path}", data, {k.replace("_", "-"): v for k, v in headers.items()})
    try:
        r = OPEN.open(req)
    except urllib.error.HTTPError as e:
        r = e
    keep = {k: r.headers.get(k) for k in ("Location", "Content-Type", "Cache-Control", "Content-Security-Policy")}
    body = r.read().decode()
    # Keys are random, the port differs, and "now" moves between two calls.
    body = re.sub(r"[0-9a-f]{48}", "KEY", body).replace(f":{port}", ":PORT")
    body = re.sub(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", "TIME", body) if "TIME" not in body else body
    if keep["Location"] is None and r.status != 303:
        keep.pop("Location")
    if r.status == 303:
        keep.pop("Content-Type")
        body = ""
    return r.status, keep, body, r.headers.get("Set-Cookie")


def scenario(port):
    out = []
    go = lambda *a, **k: out.append((a, call(port, *a, **k)))
    today = datetime.date.today()
    ago = lambda n: (today - datetime.timedelta(n)).isoformat()
    go("/")
    for name, every, days in [
        ("Change the furnace filter", "", [395, 301, 214, 118]), ("Water the fig", "", [52, 44, 37, 30, 21, 14, 8]),
        ("Call Grandma", "14", [70, 55, 43, 30, 13]), ("Back up; the, laptop", "30", [96, 61, 12]), ("Daily", "1", [2, 1]),
        ("Bunched", "", [400, 399, 398, 3, 2, 1]), ("<b>\"Tags\" & 'quotes'</b>", "", [190]), ("水やり" * 20, "3", [9]), ("Never", "", []),
        ("Water the FIG!", "", [1500, 800, 20]),
    ]:
        go("/things", {"name": name, "every": every, "on": ""})
        slug = re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-") or "thing"
        for d in days:
            go(f"/t/{slug}/beat", {"on": ago(d), "note": "<i>hi</i>" if d == 8 else ""})
    for path in ["/", "/?done=3", "/?done=junk", "/settings", "/export.json", "/style.css", "/icon.svg", "/manifest.webmanifest", "/healthz",
                 "/login", "/login?to=daily", "/login?to=//evil", "/calendar.ics", "/t/nope", "/t/water-the-fig", "/t/thing", "/t/bunched", "/t/never",
                 "/t/b-tags-quotes-b", "/t/water-the-fig-2", "/t/daily?done=1", "/api/things"]:
        go(path)
    for form in [{"name": ""}, {"name": " "}, {"name": "x" * 81}, {"name": "A", "every": "0"}, {"name": "A", "every": "1.5"}, {"name": "A", "every": "3651"},
                 {"name": "A", "on": ago(-1)}, {"name": "A", "on": "2026-02-30"}, {"name": "A", "on": "soon"}]:
        go("/things", form)
    go("/t/daily/beat", {"back": "home"})
    go("/t/daily/beat", {"note": "late note"})
    go("/t/daily/beat", {"note": "x" * 2000})
    go("/t/daily/edit", {"name": "Every day", "every": ""})
    go("/t/daily")
    go("/beats/5/delete", {"back": "home"})
    go("/beats/6/delete", {})
    go("/beats/999/delete", {})
    go("/t/never/delete", {})
    go("/t/never")
    go("/things", {"name": "A"}, Sec_Fetch_Site="cross-site")
    go("/things", {"name": "A"}, Origin="https://evil.example")
    page = OPEN.open(f"http://127.0.0.1:{port}/settings").read().decode()
    calendar, api = re.findall(r"key=([0-9a-f]{48})|Bearer ([0-9a-f]{48})", page)
    calendar, api = calendar[0], api[1]
    out.append(("feed", call(port, f"/calendar.ics?key={calendar}")))
    for args in [("/api/things",), ("/api/things/bunched/beat", {}), ("/api/things/nope/beat", {})]:
        out.append((args, call(port, *args, Authorization=f"Bearer {api}")))
    go("/")
    return out


def locked(port):
    out = [(p, call(port, p)) for p in ["/", "/settings", "/export.json", "/t/abc", "/login"]]
    out.append(("wrong", call(port, "/login", {"password": "nope"})))
    ok = call(port, "/login", {"password": "correct horse", "to": "abc"})
    out.append(("right", ok[:3]))
    cookie = ok[3].split(";")[0]
    out.append(("in", call(port, "/", Cookie=cookie)))
    out.append(("forged", call(port, "/", Cookie=cookie[:-1] + ("0" if cookie[-1] != "0" else "1"))))
    out += [(i, call(port, "/login", {"password": "nope"})) for i in range(12)]
    return out


def run(name, port, password, script):
    with tempfile.TemporaryDirectory() as d:
        env = {**os.environ, "TZ": "America/New_York", "PULSE_PORT": str(port), "PULSE_PASSWORD": password, "PULSE_DB": f"{d}/p.db"}
        p = subprocess.Popen(SERVERS[name], env=env, stderr=subprocess.DEVNULL)
        try:
            for _ in range(100):
                try:
                    call(port, "/healthz")
                    break
                except OSError:
                    time.sleep(0.05)
            return script(port)
        finally:
            p.terminate()
            p.wait(10)


bad = total = 0
for password, script in [("", scenario), ("correct horse", locked)]:
    a, b = (run(n, 4861 + i, password, script) for i, n in enumerate(SERVERS))
    for (what, x), (_, y) in zip(a, b, strict=True):
        total += 1
        if x[:3] != y[:3]:
            bad += 1
            print("DIFFERENT", what)
            for i in range(3):
                if x[i] != y[i]:
                    n = next((j for j, (p, q) in enumerate(zip(str(x[i]), str(y[i]))) if p != q), 0) if i == 2 else 0
                    print("  blood:", str(x[i])[max(0, n - 60):n + 200], "\n  node: ", str(y[i])[max(0, n - 60):n + 200])
print(f"{total} answers compared, {bad} different")
sys.exit(bad > 0)
