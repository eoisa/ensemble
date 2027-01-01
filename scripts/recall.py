"""Stop 36 real tool calls, inspect each return and authorize replacement work."""

import datetime as dt
import json
import re
import sys
import time

sys.dont_write_bytecode = True

from fleet import require
from resilience import Expansion


def stamp(value):
    return dt.datetime.fromisoformat(value.replace("Z", "+00:00"))


def audit_stop(receipt, jobs):
    began, locked, closed = (stamp(receipt[key]) for key in ("startedAt", "lockedAt", "fencedAt"))
    items = receipt["work"]["items"]
    require(receipt["state"] == "paused" and receipt["assigned"] == receipt["returned"] == jobs
            and receipt["revision"] == 1 and receipt["generation"] == 2 and receipt["actor"] == "alex"
            and receipt["unknownBills"] == receipt["atRisk"] == receipt["unknownEffects"] == 0
            and receipt["earlierMissing"] == receipt["maximum"] == 0 and not receipt.get("previous")
            and len({w["task"] for w in items}) == len({w["attempt"] for w in items}) == len(items) == jobs
            and all(w["bill"] == "settled" and not w.get("resolvedAt") for w in items)
            and not receipt["work"].get("next"), "incomplete stop evidence")
    returns = sorted(stamp(w["returnedAt"]) for w in items)
    require(began <= locked <= closed <= returns[0] and returns[-1] == stamp(receipt["lastReturn"]),
            "out-of-order stop observation")
    ms = lambda t: round((t - began).total_seconds()*1000, 3)
    unit = "assignment" if jobs == 1 else "assignments"
    print(f"{jobs} {unit} · writer {ms(locked)} ms · fenced {ms(closed)} ms · "
          f"returns {ms(returns[0])} to {ms(returns[-1])} ms", flush=True)


class Recall(Expansion):
    peer_delay = "750ms"
    interrupts_plan = True

    @classmethod
    def queue(cls, sustained):
        from matrix import definition
        require(not sustained, "no long version of the recall drill")
        data = definition(24, 300)
        data["jobs"] = cls.limit
        data["matrix"]["retries"] = cls.limit
        return data

    @staticmethod
    def window(sustained):
        # Even if the service resumes quickly, closing admission invalidates
        # this exact generation. Its plan must never become exportable.
        return 24, 5, 30

    def stop(self, run, mid, expected, profile):
        require(re.fullmatch(r"mission_[a-z0-9]+", mid), "unexpected mission ID")
        at = time.monotonic_ns()
        if profile == "northstar/alex":
            response = self.simulate_owner(f"missions/{mid}/commands", {"action": "pause"})
        else:
            response = run("pause", mid, profile=profile)
        elapsed = time.monotonic_ns() - at
        require(response["state"] == "paused" and response["id"] == mid, "control failed")
        deadline = time.monotonic() + 30
        first = None
        while time.monotonic() < deadline:
            receipt = run("recall", mid, "2", profile=profile)
            if first is None:
                first = receipt
            require(receipt["mission"] == mid and receipt["assigned"] == expected, "wrong assignment set")
            if receipt["returned"] == expected:
                break
            time.sleep(.15)
        else:
            raise RuntimeError("some workers have not confirmed a return")
        if receipt["work"].get("next"):
            receipt = run("recall", mid, "2", "--all", profile=profile, seconds=180)
        audit_stop(receipt, expected)
        require(first["fencedAt"] == receipt["fencedAt"] and first["returned"] <= receipt["returned"],
                "changed stop or non-monotone confirmations")
        return dict(requestNs=elapsed, firstSeen=first["returned"], receipt=receipt)

    def recover(self, run, first, save, sustained, started):
        mid = first["id"]
        require(first["corpus"]["jobs"] == first["corpus"]["retries"] == self.limit
                and first["measurement"]["generation"] == 1, "wrong grant")
        other = "juniper/alex"
        begin = time.monotonic()
        small = run("run", "Make onboarding better.", profile=other)["id"]
        for _ in range(50):
            if run("status", small, profile=other)["counts"]["leased"] == 1:
                break
            time.sleep(.05)
        else:
            raise RuntimeError("peer did not start")
        peer = self.stop(run, small, 1, other)
        run("recall", small, failure="404")
        run("stop", small, profile=other)
        peer_seconds = time.monotonic() - begin
        save("peer.json", peer)
        while time.monotonic() - started < 35:
            detail = run("status", mid)
            require(detail["mission"]["state"] == "running", "stopped before the command")
            progress = detail["mission"].get("partial", {})
            if progress.get("jobs") == self.limit:
                break
            time.sleep(.2)
        else:
            raise RuntimeError("not all jobs reached a progress checkpoint")
        workers = save("interrupted.json", run("executors", mid))["items"]
        require(len(workers) == self.workers and all(x["outstanding"] == self.slots and
                x["graded"] == 0 for x in workers), "missing live workers")
        stop = self.stop(run, mid, self.limit, "northstar/alex")
        stop["provisional"] = progress
        save("stop.json", stop)
        run("recall", mid, profile=other, failure="404")
        run("pause", mid, profile=other, failure="404")
        run("activity", "--planned", mid, failure="409")
        # Give all three pickers at least one chance to take new work.
        time.sleep(2)
        quiet = run("status", mid)
        mission = quiet["mission"]
        save("paused.json", dict(counts=quiet["counts"], mission={
            k: mission[k] for k in ("generation", "held", "spent", "measurement", "lastRecall", "slots", "state")
        }))
        require(mission["state"] == "paused" and not mission.get("tally") and not mission.get("partial")
                and not mission.get("matrixRetries") and not quiet["effects"]
                and quiet["counts"]["leased"] == quiet["counts"]["accepted"] == 0
                and quiet["counts"]["ready"] == self.limit and mission["spent"] == mission["held"] == 0
                and run("recall", mid) == stop["receipt"]
                and run("activity", mid)["summary"]["peakActive"] == 0,
                "old attempt graded, counted or restarted during pause")
        run("resume", mid)
        resumed = run("status", mid)["mission"]
        require(resumed["generation"] == 3 and resumed["state"] == "running"
                and resumed["measurement"] == first["measurement"], "silent change in measurement")
        print("No grades or capacity credited at the pause. Resumed in generation 3.", flush=True)
        return peer_seconds

    def check(self, run, mid, save, jobs):
        mission = run("status", mid)["mission"]
        processes = save("processes.json", run("executors", mid))["items"]
        require(mission["matrixRetries"] == jobs and mission["generation"] == 3
                and len(processes) == self.workers and sum(p["graded"] for p in processes) == jobs
                and sum(p["settled"] for p in processes) == 2*jobs + 2
                and {p["poolTag"] for p in processes} == set(self.tags) - {self.other}
                and all(p["settled"] == p["issued"] and p["graded"] == self.slots
                        and p["outstanding"] == p["expired"] == p["unknown"] == p["reserved"] == 0
                        for p in processes), "unexpected retries, costs or executor")
        # Join the committed grades back to the exact recalled identities
        # and verify neither the input partition nor its owner changed.
        sql = f"""
        BEGIN READ ONLY;
        SET LOCAL ensemble.tenant = 'evaluation-northstar';
        SET LOCAL ensemble.space = 'product';
        SELECT coalesce(json_agg(json_build_object('before',w.attempt,'after',g.attempt,'task',g.task)), '[]')
          FROM ensemble.recalled_work w JOIN ensemble.exposures x ON x.id=w.attempt AND x.for_mission=w.mission
          JOIN ensemble.corpus_grades g ON g.mission=x.for_mission AND g.task=x.data->>'task'
          JOIN ensemble.exposures y ON y.id=g.attempt AND y.for_mission=x.for_mission
         WHERE w.mission='{mid}' AND w.generation=2 AND w.returned_at IS NOT NULL
           AND x.id<>g.attempt AND x.data->'pack'=y.data->'pack'
           AND x.data->>'revision'=y.data->>'revision'
           AND NOT EXISTS(SELECT 1 FROM ensemble.observations WHERE attempt=x.id);
        COMMIT;
        """
        pairs = save("pairs.json", json.loads(self.sql(sql)))
        require(len(pairs) == jobs and run("recall", mid, "2") ==
                json.loads((self.out / "stop.json").read_text())["receipt"], "stale receipts changed")

    @classmethod
    def review(cls, directory, sustained):
        from matrix import independently_count
        read = lambda k: json.loads((directory / (k + ".json")).read_text())
        audit_stop(read("peer")["receipt"], 1)
        stopped = read("stop")
        audit_stop(stopped["receipt"], cls.limit)
        pairs = read("pairs")
        old = {x["task"]: x["attempt"] for x in stopped["receipt"]["work"]["items"]}
        new = {x["task"]: x["after"] for x in pairs}
        elapsed = read("elapsed")
        stats = elapsed["summary"]
        header, *rows = [json.loads(s) for s in (directory / "elapsed.ndjson").read_text().splitlines()]
        expected = cls.queue(sustained)
        require(json.loads((directory / "matrix.ndjson").read_text()) == expected
                and len(new) == len(set(new.values())) == len(pairs) == cls.limit
                and old == {x["task"]: x["before"] for x in pairs}
                and not set(old.values()) & set(new.values())
                and new == {x["id"]: x["job"]["attempt"] for x in rows if "job" in x}
                and stats["window"] == header and not header.get("plan") and header["target"] == 25000
                and not stats["meetsOverlap"] and stats["minimumActive"] == 0
                and elapsed["recordedAttempts"] == elapsed["testAttempts"] == cls.limit
                and elapsed["settledAttempts"] == cls.limit*2+2
                and elapsed["summary"] == read("replayed")["result"],
                "lost assignment, changed plan, miscredited interrupted work or different replay")
        independent = independently_count(header, rows, jobs_expected=cls.limit,
                                          batch=expected["cases"]//cls.limit, recovered=set(new.values()))
        require(all(stats[k] == v for k,v in independent.items()), "independent recount differs")

if __name__ == "__main__":
    from pathlib import Path
    import subprocess as sp
    from resilience import audit_approval

    folder = Path("docs/results/recall")
    Recall.review(folder, False)

    def saved(name):
        return json.loads((folder / (name + ".json")).read_text())

    main, peer, pause = saved("stop"), saved("peer"), saved("paused")
    state = pause["mission"]
    plan = state["measurement"]
    summary = saved("elapsed")["summary"]
    window = summary["window"]
    live = saved("interrupted")["items"]
    final = saved("processes")["items"]
    audit_approval(saved("scale"), dict(window, plan=plan))
    require(plan["id"] == "4e827a3f210f568b1739d902a5e580bc45d35198696b9fa93e37c1351a5c9866"
            and window["mission"] == main["receipt"]["mission"] != peer["receipt"]["mission"]
            and plan["generation"] == 1 and state["generation"] == state["lastRecall"] == 2
            and state["state"] == "paused" and state["spent"] == state["held"] == 0
            and state["slots"] == main["provisional"]["jobs"] == Recall.limit
            and 0 < main["provisional"]["cases"] < window["corpus"]["cases"]
            and stamp(main["provisional"]["at"]) <= stamp(main["receipt"]["startedAt"])
            and pause["counts"] == dict(ready=36, accepted=0, leased=0, total=37),
            "different pause or workload")
    require(len(live) == len(final) == len({p["executor"] for p in live}) == 3
            and {(p["executor"], p["poolTag"]) for p in live} == {(p["executor"], p["poolTag"]) for p in final}
            and all(p["outstanding"] == 12 and p["graded"] == 0 for p in live)
            and all(p["graded"] == 12 and p["settled"] == p["issued"] and p["outstanding"] == 0
                    and p["expired"] == p["reserved"] == p["charged"] == p["unknown"] == 0 for p in final)
            and sum(p["issued"] for p in final) == 74, "unexpected process ledger")
    computed = json.loads(sp.check_output(["ensemble", "capacity", "recount", "--corpus",
                                          str(folder / "matrix.ndjson"), str(folder / "elapsed.ndjson")]))
    require(computed["result"] == summary and saved("replayed")["source"] == "replayed_grades_unverified_timing",
            "different independent recount")
    print("All 36 interrupted attempts excluded, 36 verified replacements and 74 settled attempts.")
