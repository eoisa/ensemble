"""Two orientations of the same disjoint groups. No network or provider calls on replay."""
from copy import deepcopy
import json
from pathlib import Path

from mission_bench import canonical, digest, record, require, validate
from mission_cases import research


def cases():
    seed = next(job for job in research() if job["name"] == "pooled")
    for flip in (False, True):
        for filtered in (False, True):
            job = deepcopy(seed)
            tables = job["source"]["measurements"]
            if flip:
                # Swap both file order and lexical choice order. Keep
                # the CSV, the definitions and the question unchanged.
                tables[0]["name"], tables[1]["name"] = "Current period", "Whole sample"
                tables.reverse()
            job["name"] = ("subset" if filtered else "pooled") + ("-reversed" if flip else "")
            if filtered:
                job["goal"] = ("Which orientation completion rate by route should we repeat? "
                               "Use only rows where period = last.")
            job["expected"] = "rate_2" if filtered != flip else "rate_1"
            for forum in (filtered != flip, filtered == flip):
                yield job, forum


def suite():
    settings = list(cases())
    identity = digest(canonical(settings))
    require(identity == "4196b83de666c5b9310349b9e2bb7b09e9af08049870798bce566df318ab7000", "changed population sample " + identity)
    return settings, identity


def run(env, out, verify_requests, verify_sources, verify_discussion):
    settings, identity = suite()
    print("Frozen questions and inputs", identity, flush=True)
    with (out / "population.ndjson").open("xb") as file:
        for i, (job, forum) in enumerate(settings, 1):
            root = out.resolve()
            row = record(env, root, job, forum, verify_requests, verify_sources, verify_discussion)
            detail = json.loads((root / (job["name"] + ("-board" if forum else "-quiet")) / "detail.json").read_bytes())
            proposals = [a["proposedCheck"] for a in detail["artifacts"] if a.get("proposedCheck")]
            fixed = any(p.get("populationFixed") for p in proposals)
            if fixed:
                expected = "period = last (2 of 4 supplied rows)" if job["name"].startswith("subset") else "all rows (4 of 4 supplied rows)"
                require(len(proposals) == 1 and expected in proposals[0]["population"]
                        and job["expected"] == proposals[0]["key"], "mismatched population")
            file.write(canonical(dict(row, suite=identity, fixed=fixed)) + b"\n")
            file.flush()
            print(i, job["name"], "board" if forum else "quiet", row["result"], row["calls"], "calls", "fixed" if fixed else "", flush=True)


def report(path):
    settings, identity = suite()
    data = path.read_bytes()
    lines = data.splitlines(keepends=True)
    require(len(lines) == len(settings), "incomplete population sample")
    passes = locked = calls = 0
    for (job, mode), line in zip(settings, lines, strict=True):
        row = json.loads(line)
        require(line == canonical(row) + b"\n", "changed serialization")
        fixed = row.pop("fixed")
        validate(row, job, mode, identity)
        require(type(fixed) is bool and (not fixed or row["result"] == "pass"), "wrong population")
        passes += row["result"] == "pass"
        locked += fixed
        calls += row["calls"]
    return digest(data), passes, locked, calls


if __name__ == "__main__":
    for name in ("before", "after"):
        path = Path("docs/results/population-" + name + ".ndjson")
        actual = report(path)
        expected = {
            "before": ("eb5dd2631a20c225d6c3d5e5e662a905f6ada172ed623b770244e06c9bd43283", 8, 0, 72),
            "after": ("6bcd0813cef03f5d8be52ff0beee32e75677e6971c546a651c95b9486f456437", 8, 8, 72),
        }
        require(actual == expected[name], "population record changed")
        print(name, actual[1], "of 8 matched the requested group,", actual[2], "constrained,", actual[3], "calls")
