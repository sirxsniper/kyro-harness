"""A local Kyro console for the specs that need a real one (specs/remote-app-viewer.spec.ts, specs/cloud/app-cloud.spec.ts,
lib/console.ts) and for Kyro Code's own end to end (cmd/kyro/cloud_e2e_test.go): the console of a kyro-console checkout
(argv[1]) run as its own tests run it (its event loop in a thread, tests/conftest.py's Console), the checkout's stdlib
fake engine, a throwaway data folder (argv[2]), 127.0.0.1 on a free port (argv[4]; its tunnel listener on argv[5]), no
public host, so its links are http://localhost:<port>/... Three accounts with two-step on: an owner (the console is set
up) and the members "tester" and "other". Their throwaway passwords and TOTP secrets go to argv[3], a file in the run's
throwaway folder, never to stdout. It prints "ready" once it listens.

Kyro Cloud: with KD_FAKE_CLOUD=1 the checkout's tests/fake_cloud.py stands in for the service (a free port, a throwaway
key written into the data folder, never printed), its pictures drawn as a scene and its animation a real GIF (the E2E
fixtures), so a window shows them as they would look, and its chat's tool calls unique ids, as a model's are; KD_CLOUD_URL and KD_CLOUD_KEY_FILE (the real service) are taken
only with KD_CLOUD_KEY_OK=1, the owner's OK. Without either, the console has no Kyro Cloud set up.

It reads its stdin line by line and answers each command with one line on stdout, "ok ..." or "error ...":

  approve <account> <user_code>   approves a device sign-in as the account (the console's own decide; no browser)
  cloud <account> on|off          Kyro Cloud on or off for a member (Cloud.set_member, as Users › Manage does)
  cloud all on|off                the cloud.enabled setting (Settings' Kyro Cloud switch)
  requests                        the cloud rows the console wrote, counted by api: ok {"cloud_chat": 2, ...}
  leaks                           how many times the fake service's key is in the console's logs, rows and audit: ok 0
  blobs                           the files remote control uploaded: ok [{"remote", "blob", "content_type", "size"}]
  fake                            the fake service's requests: ok [{"method", "path", "parts"}] (no header, no body)
  fake reset                      forgets them

and ends when its stdin closes (the spec ended, or its runner died)."""
from __future__ import annotations

import json
import os
import secrets
import sys
import threading
import time
import zlib
from pathlib import Path

CONSOLE, DATA, CREDS = Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(), Path(sys.argv[3]).resolve()
PORT, TUNNEL = int(sys.argv[4]), int(sys.argv[5])
RESERVED = (8080, 8090, 8091, 8092, 8888, 18080)
if PORT in RESERVED or TUNNEL in RESERVED:
    sys.exit("a reserved port")
sys.path[:0] = [str(CONSOLE), str(CONSOLE / "tests")]
os.environ["KYRO_TEST_EPHEMERAL"] = "1"            # conftest's own fixed ports are never taken
FIXTURES = Path(__file__).resolve().parent.parent / "fixtures"

import conftest as CT  # noqa: E402
from fake_engine import FakeEngine  # noqa: E402
from kyro_console import config as kc_config  # noqa: E402
from kyro_console.accounts import insert_user_fn  # noqa: E402
from kyro_console.api.auth_routes import _store_totp  # noqa: E402
from kyro_console.auth import passwords, totp  # noqa: E402


class LocalConsole(CT.Console):
    def __init__(self, data_dir: Path, engine_port: int, key: str, **cloud):
        self.cfg = kc_config.load(None, home=data_dir, data_dir=data_dir / "data", log_dir=data_dir / "logs",
                                  local_port=PORT, tunnel_port=TUNNEL, public_host="", engine_port=engine_port,
                                  set_priority=False, log_stderr=False, rss_guard_mib=4096, alerts_ntfy_url="", **cloud)
        self.key, self.helper_key, self.before_start = key, None, None
        self.loop = self.app = self.thread = None


def seed(c, username: str, role: str, display: str) -> dict:
    app, password = c.app, "pw-" + secrets.token_urlsafe(18)

    async def go():
        ph = passwords.hash_password(password, app.secrets.pepper, n_log2=10)
        alias = display.split(" ")[0] if role == "member" else app.settings["identity.owner_alias"]
        uid = await app.db.write(insert_user_fn(username, f"{username}@example.invalid", display, alias, role,
                                                10_000_000 if role == "member" else None, None, ph))
        secret = totp.new_secret()
        await _store_totp(app, uid, secret, 0)
        if role == "owner":
            app.setup_code = None
        return uid, secret
    uid, secret = c.call(go())
    return {"id": uid, "username": username, "password": password, "totp_hex": secret.hex(), "display": display}


# ---- the fake service's pictures, as a window would show them --------------------------------------------------------
_made = [0]


def scene_png(w: int, h: int, alpha: bool = False, colour=(200, 60, 40)) -> bytes:
    """A picture of a sunset over the sea (the fake's own is one flat colour): its sky's hue moves on with each
    picture made, so a changed picture looks changed. Rows of bytes, never a pixel loop: 1024×1024 in well under a
    second."""
    import struct
    _made[0] += 1
    k = _made[0]
    ch = 4 if alpha else 3
    a = b"\xff" if alpha else b""
    sea, sun_x, sun_r = h * 2 // 3, w * 7 // 10, max(4, h // 9)
    top = ((60 + 37 * k) % 200, 40, 140)
    rows = []
    for y in range(h):
        if y < sea:
            t = y / max(1, sea)
            c = bytes((min(255, int(top[0] + (250 - top[0]) * t)), int(40 + 110 * t), int(140 - 60 * t))) + a
            row = c * w
            dy = sea - y
            if dy < sun_r:
                half = int((sun_r * sun_r - dy * dy) ** 0.5)
                x0, x1 = max(0, sun_x - half), min(w, sun_x + half)
                row = c * x0 + (bytes((255, 196, 90)) + a) * (x1 - x0) + c * (w - x1)
        else:
            t = (y - sea) / max(1, h - sea)
            row = (bytes((20, int(60 + 40 * t), int(110 + 40 * t))) + a) * w
        rows.append(b"\x00" + row)
    raw = b"".join(rows)

    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    ihdr = struct.pack(">IIBBBBB", w, h, 8, 6 if alpha else 2, 0, 0, 0)
    assert len(raw) == h * (1 + w * ch)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(raw, 3)) + chunk(b"IEND", b"")


def fake_cloud():
    """The checkout's fake service with a throwaway key (KD_FAKE_CLOUD=1), its pictures and animation drawn as the
    window should show them."""
    import itertools
    import fake_cloud as FC
    FC.png = scene_png
    # Its chat names each turn's tool calls call_1, call_2 …, the same in every turn; a model's call ids are unique in
    # a conversation (the window keeps a call's row by its id), so each one here gets a number of its own.
    seq, chunk = itertools.count(1), FC.Handler._chunk

    def unique_ids(self, data: bytes) -> bool:
        if b'"id": "call_' in data:
            data = data.replace(b'"id": "call_', b'"id": "call_%d_' % next(seq))
        return chunk(self, data)
    FC.Handler._chunk = unique_ids
    # [call:make_picture images=a.png,b.png]: the pictures to change as the list the tool takes (the fake gives the
    # one string it was written as, which the tool's arguments refuse).
    args = FC._call_args

    def call_args(name: str, a: str, text: str) -> dict:
        out = args(name, a, text)
        if isinstance(out.get("images"), str):
            out["images"] = [p for p in out["images"].split(",") if p]
        return out
    FC._call_args = call_args
    gif = FIXTURES / "moving.gif"
    if gif.exists():
        FC.GIF_1 = gif.read_bytes()
    f = FC.FakeCloud().start()
    kf = DATA / "cloud.key"
    kf.write_text(f.key + "\n", encoding="ascii")
    try:
        os.chmod(kf, 0o600)
    except OSError:
        pass
    return f, {"cloud_url": f.url, "cloud_key_file": kf}


def cloud_setup():
    if os.environ.get("KD_FAKE_CLOUD") == "1":
        return fake_cloud()
    if os.environ.get("KD_CLOUD_KEY_OK") == "1" and os.environ.get("KD_CLOUD_URL") and os.environ.get("KD_CLOUD_KEY_FILE"):
        return None, {"cloud_url": os.environ["KD_CLOUD_URL"], "cloud_key_file": Path(os.environ["KD_CLOUD_KEY_FILE"])}
    return None, {}


# ---- the commands on stdin ---------------------------------------------------------------------------------------------
def command(c, accts: dict, fake, line: str) -> str:
    app = c.app
    w = line.split()
    if not w:
        return "error nothing asked"
    who = lambda name: accts.get(name) or (_ for _ in ()).throw(ValueError(f"no account {name}"))  # noqa: E731
    if w[0] == "approve" and len(w) == 3:
        uid = who(w[1])["id"]
        out = c.call(app.oauth.decide(w[2], app.users.get(uid), True))
        if not out or "grant_id" not in out:
            return "error no such code waits (it expired, or was decided)"
        return f"ok approved {out['grant_id']}"
    if w[0] == "cloud" and len(w) == 3 and w[2] in ("on", "off"):
        on = w[2] == "on"
        if w[1] == "all":
            c.set(**{"cloud__enabled": on})
            return f"ok cloud all {w[2]}"
        c.call(app.cloud.set_member(who(w[1])["id"], on, None))
        return f"ok cloud {w[1]} {w[2]}"
    if w[0] == "requests":
        c.flush()
        rows = c.call(app.db.read(lambda conn: [tuple(x) for x in conn.execute(
            "SELECT api, COUNT(*) FROM requests WHERE api LIKE 'cloud_%' GROUP BY api").fetchall()]))
        return "ok " + json.dumps({a: n for a, n in rows})
    if w[0] == "leaks":
        if fake is None:
            return "error no fake service"
        c.flush()
        ring = "\n".join(json.dumps(x, default=str) for x in list(getattr(app.logstore, "ring", []) or []))
        rows = c.call(app.db.read(lambda conn: [tuple(x) for x in conn.execute(
            "SELECT facts, error_msg, error_type, model, ua FROM requests").fetchall()]))
        audit = c.call(app.db.read(lambda conn: [tuple(x) for x in conn.execute("SELECT detail FROM audit").fetchall()]))
        lines = c.call(app.db.read(lambda conn: [tuple(x) for x in conn.execute("SELECT * FROM log_lines").fetchall()]))
        files = ""
        for p in (DATA / "logs").rglob("*") if (DATA / "logs").exists() else []:
            if p.is_file():
                files += p.read_text(encoding="utf-8", errors="replace")
        blob = ring + json.dumps(rows, default=str) + json.dumps(audit, default=str) + json.dumps(lines, default=str) + files
        return f"ok {blob.count(fake.key)}"
    if w[0] == "blobs":
        def listed():
            return [{"remote": r.id, "blob": b.id, "content_type": b.content_type, "size": b.size, "origin": b.origin}
                    for r in list(app.remotes.by_id.values()) for b in list(r.blobs.values())]
        return "ok " + json.dumps(c.run(listed))
    if w[0] == "fake":
        if fake is None:
            return "error no fake service"
        if len(w) == 2 and w[1] == "reset":
            fake.reset()
            return "ok reset"
        with fake.lock:
            recs = [{"method": r["method"], "path": r["path"], "parts": r.get("parts") or []} for r in fake.requests]
        return "ok " + json.dumps(recs)
    return "error unknown command: " + w[0]


def main() -> None:
    DATA.mkdir(parents=True, exist_ok=True)
    key = secrets.token_urlsafe(32)
    eng = FakeEngine(0, key).start()
    fake, cloud = cloud_setup()
    c = LocalConsole(DATA, eng.port, key, **cloud).start()
    try:
        accts = {n: seed(c, n, r, d) for n, r, d in (("boss", "owner", "Test Owner"), ("tester", "member", "Tess Tester"),
                                                      ("other", "member", "Otto Other"))}
        doc = {"base": f"http://localhost:{PORT}", "accounts": accts}
        if fake is not None:
            doc["cloud"] = {"url": fake.url}                          # never its key
        CREDS.write_text(json.dumps(doc), encoding="utf-8")
        print("ready", flush=True)
        for line in sys.stdin:                                        # EOF ends it
            line = line.strip()
            if not line:
                continue
            try:
                out = command(c, accts, fake, line)
            except Exception as e:  # noqa: BLE001
                out = "error " + (str(e) or type(e).__name__).replace("\n", " ")
            print(out, flush=True)
    finally:
        try:
            c.stop()
        finally:
            eng.stop()
            if fake is not None:
                fake.stop()


if __name__ == "__main__":
    main()
