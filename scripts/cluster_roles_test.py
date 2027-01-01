"""Exercise the checks used on live pods with offline positive and negative controls."""
from contextlib import redirect_stdout
from copy import deepcopy
from io import StringIO
from types import SimpleNamespace
import json
from pathlib import Path
import runpy
import sys


def image_controls(module):
    from unittest.mock import patch
    trial = module["Trial"](Path("."), "test-image")
    ref = trial.app.removesuffix(":trial") + "@sha256:" + "4" * 64
    calls = []

    def inspect(*args, **kwargs):
        if args != ("exec", trial.nodes[1], "crictl", "inspecti", ref) or kwargs != dict(check=False, timeout=5):
            raise RuntimeError("unapproved digest lookup")
        calls.append(args)
        return SimpleNamespace(returncode=0 if len(calls) == 3 else 1)

    trial.docker = inspect
    with patch("time.sleep") as delay:
        trial.wait_image(trial.nodes[1], ref)
        if len(calls) != 3 or delay.call_count != 2:
            raise RuntimeError("failed to wait for digest")
        try:
            trial.wait_image(trial.nodes[1], ref)
        except RuntimeError as err:
            if "unavailable through CRI" not in str(err) or len(calls) != 24 or delay.call_count != 22:
                raise
        else:
            raise RuntimeError("accepted missing image")


def neighbor_controls(module):
    trial, check = module["Trial"], module["check_neighbors"]
    first = trial(Path("."), "test-image", True, False, True)
    second = first.neighbor()
    if (len(set(first.nodes + second.nodes)) != 4 or first.edge == second.edge or first.ns == second.ns
            or first.pods is second.pods or first.guard_seen is second.guard_seen or first.peers is second.peers):
        raise RuntimeError("shared fixture state")

    class Site:
        def __init__(self, number):
            self.issuer = f"10.244.1.{number}"
            self.canary = f"10.244.2.{number}"
            self.initial = self.live = {f"pod{number}"}
            self.name = "mission_" + chr(97 + number) * 26
            self.port = str(32000 + number)
            self.transferred = None

        def checkpoint(self, point):
            if point not in ("mission", "sampling", "sampled"):
                raise RuntimeError("wrong checkpoint")

        def exchange(self, *args, sensitive=False):
            if args in (("touch", "/tmp/observe"), ("touch", "/tmp/finish-sampling")):
                return
            if not sensitive:
                raise RuntimeError("input should stay private")
            if args == ("cat", "/tmp/mission"):
                return SimpleNamespace(stdout=f"{self.name} {self.port}".encode())
            if len(args) != 3 or args[0] != "touch" or args[2] != "/tmp/peer":
                raise RuntimeError("unexpected handoff")
            self.transferred = args[1]

        def deploy(self):
            pass

        def policies(self):
            pass

        def ready(self):
            return self.live

        def restart(self):
            self.live = {"new-" + id_ for id_ in self.initial}
            return self.live

        def confirm_restart(self, expected):
            if not self.initial.isdisjoint(expected) or expected != self.live:
                raise RuntimeError("stale pods")

    a, b = Site(1), Site(2)
    with redirect_stdout(StringIO()):
        check(a, b)
    for own, other in [(a, b), (b, a)]:
        if own.transferred != "/tmp/peer-" + other.name or own.peers != {
                "ENSEMBLE_TEST_DB_PORT": own.port, "ENSEMBLE_PEER_DB_PORT": other.port,
                "ENSEMBLE_PEER_ISSUER": other.issuer, "ENSEMBLE_PEER_PROVIDER": other.canary}:
            raise RuntimeError("wrong peer direction")
    for field in ("port", "id", "endpoint", "malformed", "restarted"):
        a, b = Site(1), Site(2)
        if field == "port":
            b.port = "65536"
        elif field == "id":
            a.name = b.name
        elif field == "endpoint":
            a.issuer = b.canary
        elif field == "malformed":
            b.name += "/unexpected"
        else:
            b.live = {"changed-too-soon"}
        try:
            check(a, b)
        except RuntimeError:
            continue
        raise RuntimeError(f"unnoticed peer error in {field}")
    print("Two independent pairs and five rejected peer handoffs")


def main(record):
    fixture = runpy.run_path(str(Path(__file__).with_name("stage-cluster")))
    image_controls(fixture)
    neighbor_controls(fixture)
    verify = fixture["verify_role"]
    specs = {}
    for item in json.loads(record.read_text())["items"]:
        if item["kind"] == "Deployment":
            spec = item["spec"]["template"]["spec"]
            role = spec["containers"][0]["name"]
            verify(spec, role)
            specs[role] = spec
    if set(specs) != {"api", "worker", "publisher"}:
        raise RuntimeError("expected three separate roles")
    controls = 0

    def reject(role, change):
        nonlocal controls
        candidate = deepcopy(specs[role])
        change(candidate, candidate["containers"][0])
        try:
            verify(candidate, role)
        except (RuntimeError, ValueError):
            controls += 1
        else:
            raise RuntimeError(f"accepted a change to {role}")

    for role in specs:
        reject(role, lambda s, c: c.update(envFrom=[{"secretRef": {"name": "other"}}]))
        reject(role, lambda s, c: c["env"].append(c["env"][-1]))
        reject(role, lambda s, c: c["env"][-1]["valueFrom"]["secretKeyRef"].update(name="other"))
        reject(role, lambda s, c: s["volumes"][0]["secret"].update(secretName="other"))
        reject(role, lambda s, c: c["volumeMounts"][0].update(readOnly=False))
    for role in ("worker", "publisher"):
        reject(role, lambda s, c: s["volumes"][-1]["persistentVolumeClaim"].update(claimName="other"))
        reject(role, lambda s, c: c["volumeMounts"][-1].update(readOnly=False))
        reject(role, lambda s, c: c["volumeMounts"][-1].update(subPath="unreviewed"))
    owner = next(m for m in specs["publisher"]["containers"][0]["volumeMounts"]
                 if m.get("subPath") == "owner.json")
    reject("worker", lambda s, c: c["volumeMounts"].append(owner))
    reject("publisher", lambda s, c: c["volumeMounts"].remove(owner))
    print("Three roles checked with", controls, "rejected changes to Secrets, claims and mounts")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
