"""Recount file reassignments without exposing the prompts, source or worker IDs."""
from collections import Counter
from datetime import datetime
import json

from journey_diagnostics import observe
from product_journeys import digest, require


def instant(item):
    value = datetime.fromisoformat(item["created"])
    require(value.tzinfo is not None, "missing time zone")
    return value


def project(row, detail, *, ordinary=False):
    observed = observe(row, detail)
    require(not detail["next"]["tasks"] and not detail["next"]["artifacts"], "incomplete assignment history")
    builders = {}
    groups = {}
    for task in detail["tasks"]:
        if task["role"] != "builder":
            continue
        parent, path = task["parent"], task["grant"]["target"]
        require(task["id"] and task["id"] not in builders and parent and path, "unscoped or duplicate builder")
        key = parent, path
        groups.setdefault(key, len(groups) + 1)
        builders[task["id"]] = (groups[key], task, instant(task))
    reports = {}
    for item in detail["artifacts"]:
        if item["kind"] != "finding" or item.get("task") not in builders:
            continue
        key = item["task"]
        _, task, start = builders[key]
        require(item["mission"] == row["mission"] and item["revision"] == task["revision"]
                and item["author"] and item["author"] == task["attempt"]
                and task["state"] == "accepted" and instant(item) >= start, "unmatched builder report")
        if (task["failures"] == 0 if ordinary else task["failures"] >= 2):
            require(key not in reports, "duplicate builder report")
            reports[key] = instant(item)
    # Equal timestamps share an ordinal. A new task has to start strictly
    # after a report in the same group to count as a follow-up.
    times = {at for _, _, at in builders.values()} | set(reports.values())
    order = {time: ordinal for ordinal, time in enumerate(sorted(times), 1)}
    events = sorted([order[start], group, task["turn"], task["failures"], order.get(reports.get(key), 0)]
                    for key, (group, task, start) in builders.items())
    count(events, observed["failures"], row["modelTurns"], ordinary=ordinary)
    return events


def count(events, histogram, turns, *, ordinary=False):
    require(isinstance(events, list) and len(events) == sum(histogram) <= 64
            and all(isinstance(e, list) and len(e) == 5 and all(type(n) is int for n in e) for e in events)
            and events == sorted(events), "invalid assignment sequence")
    n = len(events)
    require(all(0 < start <= 2*n and 0 < group <= n and 0 <= failures <= min(cost, 3)
                and (report == 0 or start <= report <= 2*n and failures == (0 if ordinary else 2))
                for start, group, cost, failures, report in events), "invalid assignment event")
    times = {e[i] for e in events for i in (0, 4) if e[i]}
    groups = {e[1] for e in events}
    require(times == set(range(1, len(times)+1)) and groups == set(range(1, len(groups)+1))
            and Counter(e[3] for e in events) == Counter(dict(enumerate(histogram)))
            and sum(e[2] for e in events) <= turns, "assignment totals disagree with the trial")
    reports = [(e[1], e[4]) for e in events if e[4]]
    later = [e for e in events if any(e[1] == group and e[0] > report for group, report in reports)]
    return Counter(assignments=n, reports=len(reports), repeats=len(later), turns=sum(e[2] for e in later),
                   reportedAgain=sum(bool(e[4]) for e in later), affected=int(bool(later)))


def collect(base, *, ordinary=False):
    source = base / "result/report.json"
    cases = json.loads(source.read_bytes())["cases"]
    rows = []
    for i, row in enumerate(cases, 1):
        if row.get("mission"):
            entry = base / f"activity-{i:02d}/detail.json"
            rows.append(dict(index=i, events=project(row, json.loads(entry.read_bytes()), ordinary=ordinary)))
    return dict(report=digest(source), rows=rows)


def check(source, notes, receipt, *, ordinary=False):
    cases = json.loads(source.read_bytes())["cases"]
    rows = [(i, r) for i, r in enumerate(cases, 1) if r.get("mission")]
    require(set(receipt) == {"report", "rows"} and receipt["report"] == notes["report"] == digest(source)
            and len(rows) == len(receipt["rows"]) == len(notes["observations"]) == 18, "different study")
    summary = Counter()
    for (i, row), obs, record in zip(rows, notes["observations"], receipt["rows"], strict=True):
        require(set(record) == {"index", "events"} and type(record["index"]) is int
                and i == obs["index"] == record["index"], "wrong mission index")
        summary.update(count(record["events"], obs["failures"], row["modelTurns"], ordinary=ordinary))
    return dict(summary)
