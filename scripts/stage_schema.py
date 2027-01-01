"""Check rendered resources offline against three pinned Kubernetes OpenAPI documents."""

import argparse
import copy
import hashlib
import json
from pathlib import Path
import sys

from jsonschema import Draft7Validator


# kubernetes/kubernetes v1.35.0, api/openapi-spec/v3/
SCHEMAS = {
    "v1": ("api__v1", "core", "45666551cf0928e4e8a9b88508f9b23aa78d2341aa27b0587457b2694717fcc1"),
    "apps/v1": ("apis__apps__v1", "apps", "8f22326dfd8be012bc6247e44bb6adb8070079c0ca9c0a527840811bccf3482e"),
    "networking.k8s.io/v1": ("apis__networking.k8s.io__v1", "networking",
                             "6b974984cb19f1ef1832fdfa84b67ce600eff1db354cdb49db0edb1cf87e234f"),
}


def close_objects(value):
    # Reject misspellings in typed objects. Dictionaries such as labels have
    # their own additionalProperties rules. No remote references are needed.
    if isinstance(value, dict):
        if "$ref" in value and not value["$ref"].startswith("#/components/schemas/"):
            sys.exit("unexpected external schema reference")
        if value.get("type") == "object" and value.get("properties"):
            value.setdefault("additionalProperties", False)
        for child in value.values():
            close_objects(child)
    elif isinstance(value, list):
        for child in value:
            close_objects(child)


def verify(path, folder, publication):
    resources = json.loads(path.read_bytes())
    if resources.get("kind") != "List" or resources.get("apiVersion") != "v1":
        sys.exit("expected a v1 resource list")
    tables = {}
    for version, (file, group, expected) in SCHEMAS.items():
        data = (folder / (file + ".json")).read_bytes()
        if hashlib.sha256(data).hexdigest() != expected:
            sys.exit(f"unexpected schema digest for {version}")
        components = json.loads(data)["components"]
        close_objects(components)
        tables[version] = (components, "io.k8s.api." + group + ".v1.")
    seen = set()
    for item in resources["items"]:
        name = (item["kind"], item["metadata"]["name"])
        if name in seen:
            sys.exit("repeated object")
        seen.add(name)
        components, prefix = tables[item["apiVersion"]]
        ref = "#/components/schemas/" + prefix + item["kind"]
        validator = Draft7Validator({"$ref": ref, "components": components})
        for error in validator.iter_errors(item):
            sys.exit(f"{name[0]} schema violation at {error.json_path} ({error.validator})")
        bad = copy.deepcopy(item)
        bad["metadata"]["namespcae"] = "misspelled"
        if validator.is_valid(bad):
            sys.exit("schema ignored the unknown-field control")
        print(*name, "passed")
    roles = ("api", "worker", "publisher") if publication else ("api", "worker")
    required = {(kind, "ensemble-" + role) for role in roles
                for kind in ("Deployment", "ServiceAccount", "NetworkPolicy")}
    if seen != required | {("Service", "ensemble-api")}:
        sys.exit("missing or unexpected Kubernetes object")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("manifest", type=Path)
    cli.add_argument("schema_dir", type=Path)
    cli.add_argument("--publication", action="store_true")
    args = cli.parse_args()
    verify(args.manifest, args.schema_dir, args.publication)
