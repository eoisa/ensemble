"""Score one fixed presentation per reader, using the existing release criteria."""
from hashlib import sha256
import json

import fact_reader as fact
import reader_size as previous
from reading_audit import RESULTS, count, require

HERE = RESULTS / "reader-order"
PATCH = "21d804f0d77e641df52bcbd85b2a3753ced8b902b9f111ea4f8c0aea79184b0c"


def audit(pin=None):
    for name, digest in (("reader-8b", previous.PATCH), ("reader-fact", fact.PATCH), ("reader-order", PATCH)):
        require(sha256((RESULTS / f"{name}.patch").read_bytes()).hexdigest() == digest,
                "changed candidate patch")
    trial = (HERE / "index.json").read_bytes()
    fingerprint = sha256(trial).hexdigest()
    if pin is not None:
        require(fingerprint == pin, "changed result index")
    print("Index", fingerprint)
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
    audit("50ed28aabbb0ac9fb21d4314aa9a0f2810a57f1dcfc417c359f7950e84aa5559")
