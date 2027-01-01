"""Exhaustive private-thread read cases, with independent expected decisions."""

import json
import re
import time
from pathlib import Path

from fleet import Fleet, require


def board(ticks=4, jobs=16, seconds=60, retries=0):
    # The target deliberately factors the role and time checks differently
    # from the three expected permission paths in the independent table.
    text = """enabled && sameScope && role != 0 && now < sessionEnd &&
(participant || (purpose && (role == 3 || (role == 2 && now < grantEnd))))
"""
    axes = [dict(name="role", range=[0, 3])]
    axes += [dict(name=key, values=[False, True])
             for key in ("participant", "purpose", "enabled", "sameScope")]
    axes += [dict(name=key, range=[1, ticks]) for key in ("now", "sessionEnd", "grantEnd")]
    base = [dict(left="sessionEnd", op="gt", right="now"),
            dict(left="enabled", op="eq", value=True),
            dict(left="sameScope", op="eq", value=True)]
    why = dict(left="purpose", op="eq", value=True)
    rules = [
        base + [dict(left="role", op="gt", value=0), dict(left="participant", op="eq", value=True)],
        base + [dict(left="role", op="eq", value=2), why, dict(left="grantEnd", op="gt", right="now")],
        base + [dict(left="role", op="eq", value=3), why],
    ]
    table = dict(engine="cel-v1", axes=axes, anyOf=rules, jobSeconds=seconds,
                 allow=[2, False, True, True, True, 1, 2, 2],
                 deny=[2, False, True, True, True, 1, 2, 1])
    if retries:
        table["retries"] = retries
    return dict(name="Private thread access at expiry", base="board-read-v1",
                brief="Check private reads for a service, member, security reviewer and admin "
                      "(roles 0 to 3). The session must be active in the same workspace. "
                      "Check review expiry for security readers outside the thread.",
                files={"private.cel": text}, path="private.cel", function="allow", jobs=jobs, cases=64*ticks**3,
                authorized=True, provenance="Synthetic membership, purpose, workspace and two expiry boundaries",
                matrix=table)


def allowed(ticks):
    # With the right workspace and enabled account, six human participant
    # combinations pass, plus an outside admin with a purpose. The eighth
    # requires an unexpired security review. Equality is always expired.
    pairs = ticks*(ticks-1)//2
    squares = (ticks-1)*ticks*(2*ticks-1)//6
    return 7*ticks*pairs + squares


if __name__ == "__main__":
    sample = Path(__file__).resolve().parents[1] / "web/public/private-policy.ndjson"
    expected = json.dumps(board(), separators=(",", ":")) + "\n"
    if sample.read_text() != expected:
        raise RuntimeError("private policy example changed")
    print("Private reads", 64*4**3, "cases ·", allowed(4), "allowed")


def supervisors(jobs):
    width = 1
    while jobs > 40 * width:
        width *= 40
    if width == 1:
        return 1
    groups = (jobs + width - 1) // width
    return 1 + sum(supervisors((i+1)*jobs//groups - i*jobs//groups) for i in range(groups))


class PolicyTrial(Fleet):
    workers, slots = 10, 500
    worker_threads, child_threads = 2, 1
    max_connections = 2
    limit = workers * slots
    interrupts_plan = False
    supervisors = supervisors(limit)

    additional_jobs = 0
    ticks, seconds = 320, 1800
    plan = 5000, 35, 120

    @classmethod
    def queue(cls, sustained):
        return board(cls.ticks, cls.limit + cls.additional_jobs, cls.seconds)

    @classmethod
    def window(cls, sustained):
        return cls.plan

    def increase(self, run, first):
        mid = first["id"]
        require(re.fullmatch(r"mission_[a-z0-9]+", mid) and first["mode"] == "evaluation"
                and first["owner"] == "alex" and not first["publish"] and first["slots"] == 16
                and first["scaleReview"]["through"] == self.limit
                and first["measurement"]["maxGapNs"] == 500_000_000
                and first["corpus"]["engine"] == "cel-v1", "unexpected policy trial")
        grants, current = [], 16
        for threshold in (100, 1000, 5000, 10000, 25000, 35000):
            proposed = min(threshold, self.limit)
            stop = time.monotonic() + 120
            while time.monotonic() < stop:
                detail = run("status", mid)
                require(detail["mission"]["state"] == "running" and detail["mission"]["slots"] == current,
                        "mission or limit changed before review")
                if detail["mission"].get("tally", {}).get("jobs", 0) > first["corpus"]["jobs"] - self.limit:
                    raise RuntimeError(f"too few ungraded partitions left to fill {self.limit:,} slots")
                pending = [d for d in detail["decisions"] if d["state"] == "pending"]
                if pending:
                    break
                time.sleep(.15)
            else:
                raise RuntimeError(f"no scale suggestion above {current} slots")
            d, = pending
            require(d["requester"] == "ensemble-system" and d["kind"] == "scale"
                    and d["proposed"] == proposed and d["reviewThrough"] == self.limit
                    and detail["mission"]["scaleReview"]["pending"] == d["id"]
                    and d["forecast"]["fits"] == proposed - current and d["forecast"]["leased"] == current
                    and re.fullmatch(r"decision_[a-z0-9]+", d["id"]), "unexpected scale proposal")
            receipt = self.simulate_owner(f"decisions/{d['id']}/responses", {"accept": True, "digest": d["digest"]})
            status = run("status", mid)
            accepted = dict(d, state="approved", responder="alex")
            require(receipt == dict(id=d["id"], state="approved") and accepted in status["decisions"]
                    and status["mission"]["slots"] == proposed
                    and ("scaleReview" in status["mission"]) == (proposed < self.limit),
                    "scale decision did not take effect")
            grants.append(accepted)
            print(f"{current:,} leased · proposed {proposed:,} · simulated owner approved", flush=True)
            current = proposed
            if current == self.limit:
                return grants
        raise RuntimeError("unapproved capacity")

    def recover(self, run, first, save, sustained, started):
        elapsed = self.probe(run, first)
        print(f"Other workspace delivered in {elapsed:.3f}s including CLI polling", flush=True)
        return elapsed

    def executors(self, run, mid, *, include_lead=False, retired=0):
        expected = set(self.tags) - {self.other}
        if include_lead:
            expected.add("shared")
        count = self.workers + int(include_lead) + retired
        require(len(expected) == count, "missing or extra pool login")
        rows, after = [], []
        while True:
            page = run("executors", mid, *after)
            rows.extend(page["items"])
            require(page["revision"] == 1 and len(rows) <= count and page["items"],
                    "invalid page of executors")
            if not page.get("next"):
                break
            after = [page["next"]]
        require(len(rows) == len({r["executor"] for r in rows}) == count
                and {r["poolTag"] for r in rows} == expected,
                "incomplete or duplicated executor receipts")
        return dict(items=rows)

    def check(self, run, mid, save, jobs):
        rows = save("processes.json", self.executors(run, mid))["items"]
        require({r["poolTag"] for r in rows} == set(self.tags) - {self.other}
                and all(r["graded"] >= self.slots and r["expired"] == 0 for r in rows)
                and sum(r["graded"] for r in rows) == jobs
                and sum(r["settled"] for r in rows) == jobs + 2*self.supervisors,
                "unexpected participation")

    @classmethod
    def review(cls, directory, sustained):
        from policy_audit import verify, read_session
        target, offset, duration = cls.window(sustained)
        verify(directory, read_session(directory), ticks=cls.ticks, jobs=cls.limit+cls.additional_jobs, seats=cls.limit,
               pools=cls.workers, limit=cls.seconds, target=target, offset=offset, duration=duration)


class PolicySpread(PolicyTrial):
    additional_jobs = 400
    supervisors = supervisors(5000 + additional_jobs)


class PolicyQuick(PolicyTrial):
    workers, slots = 2, 250
    limit = workers * slots
    # Keep useful work for the whole window even on fast hosts. The
    # measurement still rejects a finished run that ends before +75 s.
    additional_jobs = 40
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds = 224, 900
    plan = 500, 15, 60


class PolicyDemo(PolicyTrial):
    workers, slots = 2, 8
    limit = workers * slots
    supervisors = 1

    @classmethod
    def queue(cls, sustained):
        return board()

    def browser(self, source, run, save):
        import subprocess as sp
        # The browser only gets this disposable port. Its own profile,
        # database password and deployment files are never handed to it.
        binary = Path(__file__).resolve().parents[1] / "web" / "policy-browser.mjs"
        wrong = self.out / "wrong.ndjson"
        wrong.write_text(source.read_text().replace("now < grantEnd", "now <= grantEnd"))
        receipt = self.out / "download.json"
        opts = {k: self.env[k] for k in ("PATH", "HOME")}
        review = json.loads(sp.check_output(["node", str(binary), str(self.origin.port),
                                            str(wrong), str(receipt)], env=opts, timeout=100))
        mid = review["id"]
        manifest = run("corpus", "check", str(wrong))
        require(manifest["digest"] == review["digest"] and manifest["engine"] == "cel-v1",
                "browser confirmed a different matrix")
        page = run("mismatches", mid)
        require(len(page["items"]) == 6 and all(item["passed"] == 255 for item in page["items"])
                and page["mission"] == mid and json.loads(receipt.read_bytes()) ==
                dict(mission=mid, items=[page["items"][0]]), "mismatch page changed")
        run("mismatches", mid, failure="404", profile="juniper/alex")
        good = run("corpus", "import", str(source))
        ok = run("run", "--corpus", good["id"], "--matrix-id", good["manifest"]["digest"],
                 "Recheck the corrected private policy")["id"]
        run("watch", ok, output="corrected.log")
        team = run("status", ok)
        require(team["mission"]["state"] == "delivered" and not team["effects"]
                and team["mission"]["tally"] == dict(jobs=16, passing=16, cases=4096, passed=4096),
                "corrected policy did not pass")
        print("Browser confirmed six extra reads at expiry. Corrected policy passed 4,096 of 4,096.", flush=True)

        def compare():
            args = ["corpus", "explain", "--matrix-id", manifest["digest"],
                    "--job", "2", "--receipt", str(receipt)]
            report = save("explanation.json", run(*args, str(wrong)))
            require(report["source"] == "local_policy_matches_supplied_grade" and report["differences"] == 1
                    and report["examples"] == [dict(case=315, expected=False, actual=True,
                        input=dict(role=2, purpose=True, participant=False, enabled=True,
                                   sameScope=True, now=1, sessionEnd=2, grantEnd=1))],
                    "wrong explanation")
            run(*args, str(source), failure="specified manifest")
            print("Job 2, case 315 reproduced locally. Rejected the changed file.", flush=True)

        return compare

class PolicyCapacity(PolicyTrial):
    # Each child uses one scheduling thread. The peer has a separate pool
    # and exercises the ordinary stop path. Its work never enters the trace.
    workers, slots = 50, 500
    limit = workers * slots
    additional_jobs = 2000
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds = 416, 3600
    plan = 25000, 120, 60
    peer_delay = "1s"

    def read_probes(self, mid):
        from http.client import HTTPConnection
        require(re.fullmatch(r"mission_[a-z0-9]+", mid), "unexpected peer ID")
        token = json.loads((self.out / "credentials.json").read_bytes())["juniper/alex"]
        # One outstanding read at a time, same client and mission in each
        # condition. Include transfer and JSON checks. No request retries.
        conn = HTTPConnection("127.0.0.1", self.origin.port, timeout=10)
        values = []
        start = time.time_ns()
        try:
            for _ in range(1000):
                t = time.monotonic_ns()
                conn.request("GET", "/v1/missions/"+mid, headers={"Authorization": "Bearer "+token})
                resp = conn.getresponse()
                require(resp.status == 200, "peer read rejected")
                record = json.loads(resp.read())
                require(record["mission"]["id"] == mid and record["mission"]["state"] == "delivered"
                        and len(record["effects"]) == 4, "peer result changed")
                values.append(time.monotonic_ns()-t)
        finally:
            conn.close()
        p95 = sorted(values)[949]
        print(f"Other workspace · 1,000 mission reads · p95 {p95/1e6:.3f} ms", flush=True)
        return dict(mission=mid, startedNs=start, endedNs=time.time_ns(), samplesNs=values, p95Ns=p95)

    def baseline(self, run, save):
        other = "juniper/alex"
        mid = run("run", "Make onboarding better.", profile=other)["id"]
        run("watch", mid, output="baseline.log", profile=other, seconds=100)
        run("status", mid, failure="404")
        self.before = save("baseline.json", self.read_probes(mid))

    def recover(self, run, first, save, sustained, started):
        from recall import stamp
        plan = first["measurement"]
        at = stamp(plan["created"]).timestamp()+plan["afterSeconds"]
        return self.interrupt_peer(run, save, at+1, first["id"])

    def interrupt_peer(self, run, save, at, primary_id=None):
        from recall import Recall
        other = "juniper/alex"
        # Schedule the observer inside the window. Tool jobs are already
        # running independently and never wait for the probes.
        time.sleep(max(0, at-time.time()))
        begin = time.monotonic()
        small = run("run", "Make onboarding better.", profile=other)["id"]
        for _ in range(80):
            if run("status", small, profile=other)["counts"]["leased"] == 1:
                break
            time.sleep(.025)
        else:
            raise RuntimeError("other customer never acquired work")
        receipt = Recall.stop(self, run, small, 1, other)
        run("recall", small, failure="404")
        if primary_id:
            run("status", primary_id, failure="404", profile=other)
        run("resume", small, profile=other)
        after = self.read_probes(self.before["mission"])
        run("watch", small, output="peer.log", profile=other, seconds=120)
        elapsed = time.monotonic() - begin
        peer = run("status", small, profile=other)
        require(peer["mission"]["state"] == "delivered" and len(peer["effects"]) == 4
                and all(r["state"] == "confirmed" for r in peer["effects"]), "peer did not resume")
        save("peer.json", dict(stop=receipt, active=after))
        print(f"Other workspace stopped and resumed · pause CLI {receipt['requestNs']/1e6:.3f} ms · "
              f"p95 ratio {after['p95Ns']/self.before['p95Ns']:.3f}", flush=True)
        return round(elapsed, 3)

class PolicyReserve(PolicyCapacity):
    # The same 27,000 jobs, with room for completed slots to turn over.
    # Intermediate pool sizes reduce both competing writers and the
    # number of active jobs on each single-threaded checker.
    workers, slots = 20, 1300
    limit = workers * slots
    additional_jobs = 1000
    supervisors = supervisors(limit + additional_jobs)

class PolicyWindow(PolicyCapacity):
    workers, slots = 20, 1400
    limit = workers * slots
    additional_jobs = 2000
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds = 704, 3600
    plan = 25000, 150, 1800

    def recover(self, run, first, save, sustained, started):
        from recall import stamp
        elapsed = super().recover(run, first, save, sustained, started)
        plan = first["measurement"]
        at = stamp(plan["created"]).timestamp()+plan["afterSeconds"]
        peer = json.loads((self.out / "peer.json").read_bytes())
        peer["later"] = []
        for offset in (600, 1200, 1740):
            while time.time() < at + offset:
                if run("status", first["id"])["mission"]["state"] != "running":
                    return elapsed
                time.sleep(max(0, min(15, at+offset-time.time())))
            peer["later"].append(self.read_probes(self.before["mission"]))
            save("peer.json", peer)
        return elapsed

class PolicyWindowLarge(PolicyWindow):
    # Keep the original deadline, admission, measurement and replay. On a
    # faster host the smaller board may finish before the observation ends.
    ticks = 912
