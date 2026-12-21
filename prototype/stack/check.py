"""PROTOTYPE: drive the stack, sample container memory, print the full state per phase."""
import json, subprocess, threading, time, urllib.request, urllib.error, random, os, sys
from concurrent.futures import ThreadPoolExecutor

PW = os.environ["PW"]
UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
S = ("db", "umami", "app")
def sh(*a): return subprocess.run(a, capture_output=True, text=True, check=True).stdout.strip()
cid = {s: sh("docker", "compose", "ps", "-aq", s) for s in S}
cg = {s: f"/sys/fs/cgroup/system.slice/docker-{cid[s]}.scope" for s in S}
def stat(s):
    d = dict(l.split() for l in open(cg[s] + "/memory.stat"))
    cur = int(open(cg[s] + "/memory.current").read())
    return (cur - int(d["inactive_file"])) / 2**20   # same figure as `docker stats`
peak = {}; phase = "idle"; rows = []
def sampler():
    while True:
        for s in S:
            try: peak[s] = max(peak.get(s, 0), stat(s))
            except OSError: pass
        time.sleep(0.1)
threading.Thread(target=sampler, daemon=True).start()
def end(name):
    now = {s: stat(s) for s in S}
    rows.append((name, now, dict(peak))); peak.clear()
    print(name, {s: f"{now[s]:.0f} (peak {rows[-1][2][s]:.0f})" for s in S}, flush=True)

def req(url, body=None, tok=None, raw=None, hdr={}):
    h = {"User-Agent": UA, **hdr}
    if tok: h["Authorization"] = "Bearer " + tok
    data = raw
    if body is not None: data = json.dumps(body).encode(); h["Content-Type"] = "application/json"
    try:
        with urllib.request.urlopen(urllib.request.Request(url, data, h), timeout=120) as r: return r.status, r.read()
    except urllib.error.HTTPError as e: return e.code, e.read()[:300]
    except Exception as e: return 0, str(e).encode()
def many(n, workers, f):
    t = time.time()
    with ThreadPoolExecutor(workers) as p: codes = list(p.map(f, range(n)))
    c = {k: codes.count(k) for k in set(codes)}
    print(f"  {n} requests, codes {c}, {n/(time.time()-t):.0f}/s", flush=True); return c

U, A = "http://127.0.0.1:3000", "http://127.0.0.1:8080"
time.sleep(10); end("idle after start")

st, b = req(U + "/api/auth/login", {"username": "admin", "password": "umami"}); assert st == 200, (st, b)
tok = json.loads(b)["token"]
st, b = req(U + "/api/websites", {"name": "check", "domain": "example.test"}, tok); assert st == 200, (st, b)
site = json.loads(b)["id"]

N = 6000
def ev(i):
    p = random.choice(["/ru/", "/en/", "/uz/", "/uz/notes/töğri", "/ru/projects/tonyos"])
    pl = {"website": site, "hostname": "example.test", "url": p, "referrer": "https://google.com/", "screen": "1920x1080", "language": random.choice(["ru-RU", "uz-UZ"]), "title": "Töğri boşqaruv, maʼlumot"}
    if i % 5 == 0: pl.update(name="pdf_ş", data={"til": "özbekça", "n": i})
    return req(U + "/api/send", {"type": "event", "payload": pl}, hdr={"X-Forwarded-For": f"10.{i%7}.{i//250%250}.{i%250}"})[0]
ok = many(N, 20, ev); end(f"umami: {N} events, 20 parallel")

now = int(time.time() * 1000); q = f"startAt={now-86400000}&endAt={now+3600000}&unit=hour&timezone=Asia/Tashkent"
base = f"{U}/api/websites/{site}"
fails = []
paths = [f"/stats?{q}", f"/pageviews?{q}", f"/metrics?{q}&type=path", f"/metrics?{q}&type=event", f"/metrics?{q}&type=browser", f"/sessions?{q}", f"/sessions/weekly?{q}", f"/events?{q}", f"/active", f"/event-data/events?{q}"]
for p in paths:
    st, b = req(base + p, tok=tok); print("  API", p.split("?")[0], p.split("type=")[1:], st, b[:160].decode(errors="replace"))
    if st != 200: fails.append((p, st))
many(200, 8, lambda i: req(base + paths[i % len(paths)], tok=tok)[0]); end("umami: 200 dashboard queries, 8 parallel")

many(10000, 50, lambda i: req(A + "/")[0]); end("site: 10000 pages, 50 parallel")
many(60, 4, lambda i: req(A + ("/pdf" if i % 2 else "/og?lang=uz"))[0]); end("site: 60 PDF/OG, 4 parallel")
many(20, 5, lambda i: req(A + "/login")[0]); end("site: 20 logins, 5 parallel")
img = open("photo.jpg", "rb").read()
many(5, 1, lambda i: req(A + "/upload", raw=img)[0]); end("site: 24 MP photo, one at a time, pre-shrunk")
many(6, 3, lambda i: req(A + "/upload", raw=img)[0])
try: end("site: 24 MP photo, 3 parallel, queued")
except OSError: print("APP CONTAINER DIED at 3 parallel photos"); rows.append(("site: 24 MP photo, 3 parallel: app died", {s: 0 for s in S}, {**dict.fromkeys(S, 0), **peak})); peak.clear()
if sh("docker", "inspect", "-f", "{{.State.Running}}", cid["app"]) != "true":
    print("restarting app"); sh("docker", "start", cid["app"]); time.sleep(3)

def mixed(i): return ev(i) if i % 3 else req(A + "/")[0] if i % 2 else req(base + paths[i % len(paths)], tok=tok)[0]
many(3000, 20, mixed); end("everything at once"); time.sleep(10); end("10 s after load")

cnt = sh("docker", "compose", "exec", "-T", "db", "psql", "-U", "postgres", "-d", "umami", "-Atc", "select version(); select 'events='||count(*)||' sessions='||count(distinct session_id) from website_event; select 'migrations='||count(*)||' failed='||count(*) filter (where finished_at is null) from _prisma_migrations; select 'uz title: '||page_title from website_event limit 1; select 'db size '||pg_size_pretty(pg_database_size('umami'))")
print(cnt)
with open("out/summary.md", "w") as f:
    f.write("| Phase | " + " | ".join(f"{s} now / peak, MiB" for s in S) + " |\n|" + "---|" * 4 + "\n")
    for n, a, p in rows: f.write(f"| {n} | " + " | ".join(f"{a[s]:.0f} / {p[s]:.0f}" for s in S) + " |\n")
    f.write("\n```\n" + cnt + "\n")
    for s in S:
        f.write(f"{s}: " + sh("docker", "inspect", "-f", "running={{.State.Running}} oom={{.State.OOMKilled}} exit={{.State.ExitCode}}", cid[s]))
        try: f.write(" events: " + " ".join(open(cg[s] + "/memory.events").read().split()))
        except OSError: pass
        f.write("\n")
    f.write(f"failed API: {fails}\nevents accepted: {ok}\n```\n")
