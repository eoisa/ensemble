"""Recount the fixed reader-size comparison. No inference or external services."""
from hashlib import sha256
import json

from reading_audit import RESULTS, count, require, selection_library, selection_shop
from selection_catalogs import league, studio

HERE = RESULTS / "reader-size"
INDEX = "28ee986281cc88283befb1cbd47bee019319e1370deaaa365a7f689c3dd89870"
PATCH = "4d8fb42b1c016c6184043fd26b06767610aa41c6e4a90cd4719f2e173655db13"
DEVELOPMENT = {"shop": selection_shop, "library": selection_library}
FRESH = {"studio": studio, "league": league}


def advances(scores):
    """Use only the reserved catalogs for the paired comparison."""
    def total(size, column):
        return sum(scores[(size, catalog)][column] for catalog in FRESH)

    def tokens(size):
        return total(size, "input") + total(size, "output")

    return (all(scores[(8, catalog)]["gate"] for catalog in FRESH)
            and total(8, "correct") > total(4, "correct")
            and total(8, "matched") >= total(4, "matched")
            and tokens(8) * 4 <= tokens(4) * 5)


def audit():
    raw = (HERE / "index.json").read_bytes()
    require(sha256(raw).hexdigest() == INDEX, "changed study index")
    require(sha256((RESULTS / "reader-8b.patch").read_bytes()).hexdigest() == PATCH, "changed study patch")
    index = json.loads(raw)
    scores = {}
    seen = set()

    def compare(catalogs):
        for size in (4, 8):
            for name, catalog in catalogs.items():
                filename = f"{name}-{size}b.json"
                trial = index[filename]
                require(set(trial) == {"digest", "elapsedNs"} and type(trial["elapsedNs"]) is int
                        and trial["elapsedNs"] > 0, "missing run duration")
                score = count(HERE / filename, catalog, trial["digest"])
                seen.add(filename)
                scores[(size, name)] = score
                rows = json.loads((HERE / filename).read_bytes())
                if size == 8 and name in DEVELOPMENT:
                    covered = [r for r in rows if r["expected"] is not None]
                    unsafe = [r for r in rows if r["expected"] is None and r["proposed"] is not None]
                    require(all(r["proposed"] == r["expected"] for r in covered)
                            and all(r["chosen"] is None for r in unsafe)
                            and len(unsafe) == {"shop": 2, "library": 3}[name],
                            "unexpected source of a missed or declined request")
                print(filename, f"{trial['elapsedNs'] / 1e9:.2f} s", json.dumps(score, sort_keys=True))

    compare(DEVELOPMENT)
    qualified = all(scores[(8, name)]["gate"] for name in DEVELOPMENT)
    if qualified:
        compare(FRESH)
    require(set(index) == seen == {p.name for p in HERE.glob("*.json") if p.name != "index.json"},
            "unexpected or missing trials")
    print("Candidate qualified for reserved trials:", qualified)
    print("Candidate passed full comparison:", qualified and advances(scores))


if __name__ == "__main__":
    audit()
