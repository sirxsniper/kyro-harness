"""A local Kyro console for the remote-control viewer spec (specs/remote-app-viewer.spec.ts, lib/console.ts): the
console of a kyro-console checkout (argv[1]) run as its own tests run it (its event loop in a thread, tests/conftest.py's
Console), the checkout's stdlib fake engine, a throwaway data folder (argv[2]), 127.0.0.1 on a free port (argv[4]; its
tunnel listener on argv[5]), no public host, so its links are http://localhost:<port>/... Three accounts with two-step
on: an owner (the console is set up) and the members "tester" and "other". Their throwaway passwords and TOTP secrets
go to argv[3], a file in the run's throwaway folder, never to stdout. It prints "ready" once it listens and ends when
its stdin closes (the spec ended, or its runner died)."""
from __future__ import annotations

import json
import os
import secrets
import sys
import threading
from pathlib import Path

CONSOLE, DATA, CREDS = Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(), Path(sys.argv[3]).resolve()
PORT, TUNNEL = int(sys.argv[4]), int(sys.argv[5])
if PORT in (8080, 8090, 8091, 8092, 8888, 18080) or TUNNEL in (8080, 8090, 8091, 8092, 8888, 18080):
    sys.exit("a reserved port")
sys.path[:0] = [str(CONSOLE), str(CONSOLE / "tests")]
os.environ["KYRO_TEST_EPHEMERAL"] = "1"            # conftest's own fixed ports are never taken

import conftest as CT  # noqa: E402
from fake_engine import FakeEngine  # noqa: E402
from kyro_console import config as kc_config  # noqa: E402
from kyro_console.accounts import insert_user_fn  # noqa: E402
from kyro_console.api.auth_routes import _store_totp  # noqa: E402
from kyro_console.auth import passwords, totp  # noqa: E402


class LocalConsole(CT.Console):
    def __init__(self, data_dir: Path, engine_port: int, key: str):
        self.cfg = kc_config.load(None, home=data_dir, data_dir=data_dir / "data", log_dir=data_dir / "logs",
                                  local_port=PORT, tunnel_port=TUNNEL, public_host="", engine_port=engine_port,
                                  set_priority=False, log_stderr=False, rss_guard_mib=4096, alerts_ntfy_url="")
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


def main() -> None:
    DATA.mkdir(parents=True, exist_ok=True)
    key = secrets.token_urlsafe(32)
    eng = FakeEngine(0, key).start()
    c = LocalConsole(DATA, eng.port, key).start()
    try:
        accts = {n: seed(c, n, r, d) for n, r, d in (("boss", "owner", "Test Owner"), ("tester", "member", "Tess Tester"),
                                                      ("other", "member", "Otto Other"))}
        CREDS.write_text(json.dumps({"base": f"http://localhost:{PORT}", "accounts": accts}), encoding="utf-8")
        print("ready", flush=True)
        done = threading.Event()
        threading.Thread(target=lambda: (sys.stdin.read(), done.set()), daemon=True).start()
        done.wait()
    finally:
        try:
            c.stop()
        finally:
            eng.stop()


if __name__ == "__main__":
    main()
