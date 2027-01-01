"""Check a frozen comparison of explicit action classification and the original reader."""
import json
from hashlib import sha256
from pathlib import Path
import sys
import subprocess as sp
from tempfile import TemporaryDirectory

from intent_catalogs import ferry, welcome
from reading_audit import RESULTS, count, require, selection_library, selection_shop
from selection_catalogs import league, studio

HERE = RESULTS / "reader-intent"
FAMILIAR = dict(shop=selection_shop, library=selection_library, studio=studio, league=league)
FRESH = dict(welcome=welcome, ferry=ferry)
PATCH = "ad69b40c448ebe78b5e935d504eed167ede29c269cf5559562e1eb3edb704ef8"
INPUTS = "39ca947b51ce230fbf73a20bf5758316637b36ec93ca2ebbe62cf6f8222da97b"


def advances(scores):
    def total(arm, field):
        return sum(scores[arm, name][field] for name in FRESH)

    def tokens(arm):
        return total(arm, "input") + total(arm, "output")

    return (all(scores["candidate", name]["gate"] for name in FRESH)
            and total("candidate", "correct") > total("control", "correct")
            and total("candidate", "matched") >= total("control", "matched")
            and tokens("candidate") * 4 <= tokens("control") * 5)


def verify_inputs():
    require(sha256((RESULTS / "reader-intent.patch").read_bytes()).hexdigest() == PATCH, "reader changed")
    path = Path(__file__).with_name("intent_catalogs.py")
    require(sha256(path.read_bytes()).hexdigest() == INPUTS, "catalogs changed")
    for data in FRESH.values():
        require(len(data.CATALOG) == 5 and len(data.GOALS) == 16 and len(data.ORDERS) == 2
                and len(set(goal for goal, _ in data.GOALS)) == 16
                and all(sorted(p) == list(range(5)) for p in data.ORDERS)
                and data.ORDERS[0] == data.ORDERS[1][::-1]
                and all(sum(k == expected for _, k in data.GOALS) == 2 for expected in range(5)),
                "expected two orders of ten covered and six unsupported questions")
        for _, _, _, _, truth in data.CATALOG:
            require(len(truth) == 2 and all(len(row) == 10 for row in truth)
                    and all(set(truth[0][j::2] + truth[1][j::2]) == {"0", "1"} for j in (0, 1)),
                    "both jobs must include a true and a false result")


def exercise_examples():
    """Run the two new catalogs without modifying the historical calibration script."""
    verify_inputs()
    root = Path(__file__).resolve().parents[1]
    module = root / ".local/inference/invitecheck.wasm"
    checker = sha256(module.read_bytes()).hexdigest()

    def corpus(*args):
        return json.loads(sp.check_output([root / ".local/bin/ensemble", "corpus", *args], cwd=root, timeout=90))

    with TemporaryDirectory(dir=root / ".local") as tmp:
        seen = set()
        for name, catalog in FRESH.items():
            files = catalog.packages(Path(tmp))
            require(len(files) == 5, "incomplete catalog")
            for file in files:
                manifest = corpus("check", file)
                identity = manifest["digest"]
                require(identity not in seen and manifest["jobs"] == 2 and manifest["cases"] == 20,
                        "unexpected or repeated program")
                seen.add(identity)
                for job in (1, 2):
                    result = corpus("grade", "--manifest-id", identity, "--checker-id", checker,
                                    "--job", str(job), "--module", module, file)
                    grade = result["grade"]
                    require(result["source"] == "local_job" and result["manifest"] == identity
                            and grade["checker"] == checker and grade["number"] == job
                            and grade["count"] == grade["passed"] == 10 and result["differences"] == 0,
                            f"unexpected grade for {file.stem} job {job}")
                print(name, file.stem, "· verified 20 examples", flush=True)


def comparison(folder, pin):
    raw = (folder / "index.json").read_bytes()
    fingerprint = sha256(raw).hexdigest()
    if pin is not None:
        require(fingerprint == pin, "changed result index")
    print("Index", fingerprint)
    index = json.loads(raw)
    seen, scores = set(), {}

    def inspect(arm, catalogs):
        for name, catalog in catalogs.items():
            filename = name + "-" + arm + ".json"
            record = index[filename]
            require(set(record) == {"digest", "elapsedNs"} and type(record["elapsedNs"]) is int
                    and record["elapsedNs"] > 0, "missing run duration")
            score = count(folder / filename, catalog, record["digest"])
            seen.add(filename)
            scores[arm, name] = score
            print(filename, f"{record['elapsedNs'] / 1e9:.2f} s", json.dumps(score, sort_keys=True))

    inspect("candidate", FAMILIAR)
    qualified = all(scores["candidate", name]["gate"] for name in FAMILIAR)
    print("Qualified for new catalogs", qualified)
    if qualified:
        for arm in ("control", "candidate"):
            inspect(arm, FRESH)
    require(set(index) == seen == {p.name for p in folder.glob("*.json") if p.name != "index.json"},
            "unexpected or missing trials")
    released = qualified and advances(scores)
    print("Met release criteria", released)
    return scores, qualified, released


def audit(pin="082bf359543723cb7662fcecf28a5abdf79a67253335872e53b1eb38ac16eaac"):
    verify_inputs()
    scores, qualified, _ = comparison(HERE, pin)
    require(not qualified and sum(scores["candidate", name]["matched"] for name in FAMILIAR) == 14,
            "changed decision on the retained familiar set")


if __name__ == "__main__":
    if sys.argv[1:] == ["--inputs"]:
        verify_inputs()
        print("Scope comparison · patch, catalog orders and all job grids verified")
    elif sys.argv[1:] == ["--examples"]:
        exercise_examples()
    elif len(sys.argv) == 1:
        audit()
    else:
        raise SystemExit("use intent_reader.py [--inputs|--examples]")
