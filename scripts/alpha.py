"""Run one disposable, loopback-only session in this checkout's dev cluster."""

from contextlib import contextmanager
import os
from pathlib import Path
import secrets
import signal
import socket
import subprocess as sp
import sys
import tempfile
import time


ROOT = Path(__file__).resolve().parent.parent
LOCAL = ROOT / ".local"
ALPHA = "ensemble_alpha_"


@contextmanager
def session(env, folder, port):
    # No name or connection string is accepted from a caller. Drop only
    # after createdb confirms that this process made the random database.
    name = ALPHA + secrets.token_hex(12)
    sock = str(LOCAL / "ensemble" / "pg")
    if any(c in sock for c in "'\\\r\n"):
        raise RuntimeError("Use a checkout without quotes, backslashes or line breaks.")
    pg = ["-h", sock, "-p", "55439", "-U", "ensemble_setup", "-w"]
    def url(user):
        return f"host='{sock}' port=55439 dbname={name} user={user} sslmode=disable"
    base = dict(env, ENSEMBLE_DATABASE_URL=url("ensemble_runtime"),
                ENSEMBLE_CONFIG=str(folder / "config.json"), ENSEMBLE_TEST_NAMESPACE="alpha-",
                ENSEMBLE_ORIGIN=f"http://127.0.0.1:{port}", ENSEMBLE_DEMO_DELAY="330ms")
    sp.run(["createdb", *pg, name], check=True, env=env)
    try:
        sp.run([LOCAL / "bin/ensemble", "init"], env=dict(base, ENSEMBLE_ADMIN_URL=url("ensemble_setup")),
               check=True, cwd=ROOT, timeout=120)
        yield base
    finally:
        sp.run(["dropdb", *pg, name], check=True, env=env)
        print("Closed the session and removed its temporary database.", flush=True)


def stop(server):
    if server.poll() is not None:
        return
    server.terminate()
    try:
        server.wait(timeout=30)
    except sp.TimeoutExpired:
        # Only the process group created for this invocation.
        os.killpg(server.pid, signal.SIGKILL)
        server.wait()


def host(env, device, done):
    log = Path(env["ENSEMBLE_CONFIG"]).with_name("local.log")
    command = [LOCAL / "bin/ensemble", "serve"]
    if device:
        command.insert(0, ROOT / "scripts/with-device")
    with log.open("xb") as output:
        server = sp.Popen(command, cwd=ROOT, env=env, stdin=sp.DEVNULL, stdout=output,
                          stderr=sp.STDOUT, start_new_session=True)
        try:
            deadline = time.monotonic() + 180
            while not done():
                if server.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError("Local service did not start. Check the build and try again.")
                # Wait until this specific service has acquired the listener.
                with log.open("rb") as stream:
                    if b"ensemble ready" in stream.read(65536):
                        break
                time.sleep(0.2)
            if not done():
                print("Open a new private window on this computer", flush=True)
                print(env["ENSEMBLE_ORIGIN"] + "/#alpha", flush=True)
                print("Only use sample information. Ctrl+C ends this session and removes its data.", flush=True)
            while not done():
                try:
                    server.wait(timeout=0.5)
                except sp.TimeoutExpired:
                    continue
                raise RuntimeError("Local service stopped during the session.")
        finally:
            stop(server)


def main(args):
    if args not in ([], ["--device"]):
        raise SystemExit("Use make alpha or make alpha-device")
    os.umask(0o077)
    ended = False
    def finish(*_):
        nonlocal ended
        ended = True
    for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(sig, finish)
    with tempfile.TemporaryDirectory(prefix="ensemble-alpha-") as directory:
        folder = Path(directory)
        # Keep operator credentials, existing profiles and connected-mode
        # options out of all children. The demo has no outbound publisher.
        env = dict(PATH=os.environ["PATH"], HOME=str(folder), LC_ALL="C", TZ="UTC")
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        print("Preparing an empty alpha workspace…", flush=True)
        with session(env, folder, port) as config:
            if not ended:
                host(config, bool(args), lambda: ended)


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (OSError, RuntimeError, sp.SubprocessError) as err:
        raise SystemExit(f"Alpha session failed. {err}") from None
