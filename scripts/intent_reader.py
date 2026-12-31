"""Check a frozen comparison of explicit action classification and the original reader."""
import json
from hashlib import sha256
from pathlib import Path
import sys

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


def audit(pin=None):
    verify_inputs()
    raw = (HERE / "index.json").read_bytes()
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
            score = count(HERE / filename, catalog, record["digest"])
            seen.add(filename)
            scores[arm, name] = score
            print(filename, f"{record['elapsedNs'] / 1e9:.2f} s", json.dumps(score, sort_keys=True))

    inspect("candidate", FAMILIAR)
    qualified = all(scores["candidate", name]["gate"] for name in FAMILIAR)
    print("Qualified for new catalogs", qualified)
    if qualified:
        for arm in ("control", "candidate"):
            inspect(arm, FRESH)
    require(set(index) == seen == {p.name for p in HERE.glob("*.json") if p.name != "index.json"},
            "unexpected or missing trials")
    print("Met release criteria", qualified and advances(scores))


if __name__ == "__main__":
    if sys.argv[1:] == ["--inputs"]:
        verify_inputs()
        print("Scope comparison · patch, catalog orders and all job grids verified")
    elif len(sys.argv) == 1:
        audit()
    else:
        raise SystemExit("use intent_reader.py [--inputs]")
