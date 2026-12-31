"""Exercise the checks used on live pods with offline positive and negative controls."""
from copy import deepcopy
import json
from pathlib import Path
import runpy
import sys


def main(record):
    fixture = runpy.run_path(str(Path(__file__).with_name("stage-cluster")))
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
