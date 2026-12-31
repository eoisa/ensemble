"""Check that only the second interpretation changed before scoring new catalogs."""
from hashlib import sha256
import json

import reader_size as previous
from reading_audit import RESULTS, count, require

HERE = RESULTS / "reader-fact"
INDEX = "bcc7612b102a5eeaaf31cc11c9854b6a5c8c934d378fcba1c5c442828e606c5d"
PATCH = "df99f19602a3110d7dcb98e7c74d722c9254f22f9e0332173eaa4a014fc50454"


def nomination(rows):
    return [(r["number"], r["options"], r["expected"], r["proposed"]) for r in rows]


def audit(pin=None):
    raw = (previous.HERE / "index.json").read_bytes()
    require(sha256(raw).hexdigest() == previous.INDEX, "changed original index")
    first = json.loads(raw)
    for name, digest in (("reader-8b", previous.PATCH), ("reader-fact", PATCH)):
        require(sha256((RESULTS / f"{name}.patch").read_bytes()).hexdigest() == digest,
                "changed candidate patch")
    trial = (HERE / "index.json").read_bytes()
    digest = sha256(trial).hexdigest()
    if pin is not None:
        require(digest == pin, "changed result index")
    print("Index", digest)
    index = json.loads(trial)
    scores = {}
    seen = set()

    def compare(size, catalogs):
        for name, catalog in catalogs.items():
            filename = f"{name}-{size}b.json"
            record = index[filename]
            require(set(record) == {"digest", "elapsedNs"} and type(record["elapsedNs"]) is int
                    and record["elapsedNs"] > 0, "missing run duration")
            path = HERE / filename
            score = count(path, catalog, record["digest"])
            if name in previous.DEVELOPMENT:
                old_path = previous.HERE / filename
                old = count(old_path, catalog, first[filename]["digest"])
                before = nomination(json.loads(old_path.read_bytes()))
                after = nomination(json.loads(path.read_bytes()))
                require(before == after, f"first reading changed on {name}")
                print(name, "same first nominations", len(before), "previous matches", old["matched"])
            seen.add(filename)
            scores[(size, name)] = score
            print(filename, f"{record['elapsedNs'] / 1e9:.2f} s", json.dumps(score, sort_keys=True))

    compare(8, previous.DEVELOPMENT)
    qualified = all(scores[(8, name)]["gate"] for name in previous.DEVELOPMENT)
    print("Qualified for reserved trials", qualified, flush=True)
    if qualified:
        for size in (4, 8):
            compare(size, previous.FRESH)
    require(set(index) == seen == {p.name for p in HERE.glob("*.json") if p.name != "index.json"},
            "unexpected or missing trials")
    print("Candidate passed full comparison", qualified and previous.advances(scores))


if __name__ == "__main__":
    audit(INDEX)
