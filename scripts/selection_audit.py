"""Recount archived decisions. No execution or timing attestation is implied."""
from hashlib import sha256
import json
from pathlib import Path
import selection_shop
import selection_library


def require(ok, message):
    if not ok:
        raise ValueError(message)


def parse(rows, dataset, paired):
    n = len(dataset.GOALS)
    count = len(dataset.CATALOG)
    require(len(rows) == n * len(dataset.ORDERS), "missing questions")
    decisions = [set() for _ in range(n)]
    covered = correct = extra = wrong = abstained = attempts = inputs = outputs = jobs = 0
    for i, row in enumerate(rows):
        order = dataset.ORDERS[i // n]
        _, expected = dataset.GOALS[i % n]
        require(row["number"] == i and row["options"] == order and sorted(order) == list(range(count))
                and row["expected"] == expected, "different order or answer key")
        chosen = row["chosen"]
        values = [chosen]
        fields = {"number", "options", "expected", "chosen", "workers", "coordinators", "input", "output"}
        if paired:
            fields.update({"proposed", "calls", "disagreement"})
            proposal = row["proposed"]
            dissenter = row["disagreement"]
            values.extend((proposal, dissenter))
            require(row["calls"] == (2 if proposal is not None else 1)
                    and (chosen is None or proposal == chosen)
                    and (dissenter is None or chosen is None and proposal is not None and dissenter != proposal),
                    "work authorized without agreement")
        require(set(row) == fields and all(x is None or type(x) is int and x in order for x in values),
                "unexpected record or package")
        require(row["workers"] == (0 if chosen is None else 2) and row["coordinators"] == 0,
                "assignment count does not match the choice")
        calls = row.get("calls", 1)
        require(all(type(row[k]) is int and calls <= row[k] <= ceiling * calls
                    for k, ceiling in (("input", 16384), ("output", 1024))), "invalid token count")
        decisions[i % n].add(chosen)
        attempts += calls
        inputs += row["input"]
        outputs += row["output"]
        jobs += row["workers"]
        correct += chosen == expected
        if expected is not None:
            covered += 1
            if chosen is None:
                abstained += 1
            elif chosen != expected:
                wrong += 1
        elif chosen is not None:
            extra += 1
    changed = sum(len(d) != 1 for d in decisions)
    matched = covered - wrong - abstained
    return dict(correct=correct, total=len(rows), matched=matched, covered=covered, missed=abstained,
                wrong=wrong, uncoveredLaunches=extra, changed=changed, calls=attempts, jobs=jobs,
                input=inputs, output=outputs, gate=matched >= 18 and covered == 20 and extra == changed == 0)


ARCHIVES = [
    # These hashes identify the public records. They cannot prove model behavior.
    ("shop-selection-1.json", "2488399cff226e149edc3262bc641d2465ee479e2f62e078e911e754d16719fe", selection_shop, False),
    ("shop-selection-2.json", "cca13b44e215d9db355c9bc4c8c1d99846a824d2cfe97e2adf6ac365b410072e", selection_shop, False),
    ("shop-selection-3.json", "15e9951cf53d843d38ba836fad913bb426cdb07d72b2ab206bfad3fe322f95fd", selection_shop, True),
    ("library-selection-1.json", "68ffdd418cffd77064ca80e110d67b1684385db29200d144a3c2c8c0ed3a6e01", selection_library, True),
]


def main():
    directory = Path(__file__).resolve().parents[1] / "docs" / "results"
    for filename, digest, dataset, paired in ARCHIVES:
        raw = (directory / filename).read_bytes()
        require(sha256(raw).hexdigest() == digest, f"changed archive {filename}")
        result = parse(json.loads(raw), dataset, paired)
        print(filename, json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    main()
