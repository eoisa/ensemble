"""An on-device model authorizes no worker, data or price changes.

Use only via scripts/scale corpus --policy-led. The owner simulation
is restricted to the private synthetic cluster used by other trials.
"""
import json
import time

from fleet import require
from policy_cases import PolicyTrial, PolicyWindowLarge, supervisors
from selection_trial import verify_choice


def signup(ticks, jobs, seconds):
    """Offer another real checker with the same case and job counts."""
    axes = [dict(name="tier", range=[0, 3])]
    axes += [dict(name=key, values=[False, True])
             for key in ("newStudent", "confirmed", "open", "cancelled")]
    axes += [dict(name=key, range=[1, ticks]) for key in ("seats", "used", "invited")]
    rules = [dict(left="seats", op="gt", right="used"), dict(left="open", op="eq", value=True),
             dict(left="cancelled", op="eq", value=False)]
    table = dict(engine="cel-v1", axes=axes, jobSeconds=seconds,
                 anyOf=[rules + [dict(left="confirmed", op="eq", value=True)],
                        rules + [dict(left="tier", op="gt", value=0),
                                 dict(left="newStudent", op="eq", value=True),
                                 dict(left="seats", op="gt", right="invited")]],
                 allow=[1, True, False, True, False, 2, 1, 1],
                 deny=[1, True, False, True, False, 2, 2, 1])
    text = ("open && !cancelled && used < seats && "
            "(confirmed || (newStudent && invited < seats && tier != 0))\n")
    return dict(name="Class signup availability", base="signup-v1",
                brief="Check whether a course has room for a new student or a confirmed attendee.",
                files={"signup.cel": text}, path="signup.cel", function="allow", jobs=jobs, cases=64*ticks**3,
                authorized=True, provenance="Synthetic classroom sizes, registration and seat counts", matrix=table)


class Selection:
    selection = True

    def prepare_offer(self, path, run, save):
        other = path.parent / "signup.ndjson"
        data = signup(self.ticks, self.limit + self.additional_jobs, self.seconds)
        other.write_text(json.dumps(data, separators=(",", ":"))+"\n")
        return save("alternative.json", run("corpus", "import", str(other)))

    def select(self, run, save, src, params, alt):
        goal = "Check who can still read a private discussion when a security review grant expires."
        offers = [(alt, "Class registration, student invitations, open seats and course cancellations."),
                  (src, "Private thread access by participants, admins and time-limited security reviewers.")]
        args = []
        for source, description in offers:
            args += ["--offer-check", source["id"]+"@"+source["manifest"]["digest"]+"="+description]
        require(params[:3] == ["run", "--corpus", src["id"]], "fixed source expected")
        launch = save("consent.json", run("run", *args, *params[3:], goal))
        mid = launch["id"]
        first = save("menu.json", run("status", mid)["mission"])
        c = first["evaluationChoice"]
        require(launch == dict(id=mid, state="running", offerDigest=c["digest"])
                and [o["source"] for o in c["options"]] == [alt["id"], src["id"]]
                and [o["profile"]["digest"] for o in c["options"]] ==
                [o["manifest"]["digest"] for o, _ in offers]
                and len(c["plans"]) == 2 and len({q["work"] for q in c["plans"]}) == 2
                and all((q["target"], q["afterSeconds"], q["durationSeconds"]) == self.plan for q in c["plans"]),
                "unexpected owner approval")
        print("Owner approved two programs. Selection shares the original clock.", flush=True)
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            detail = run("status", mid)
            m = detail["mission"]
            if m.get("measurement") or m["state"] != "running":
                break
            time.sleep(.15)
        approved = m["evaluationChoice"]
        require(m["state"] == "running" and m.get("snapshot") == src["id"]
                and approved.get("selected") == 2 and approved["digest"] == c["digest"]
                and approved["plans"] == c["plans"] and m["measurement"] == c["plans"][1],
                "selection missed the intended program or changed its plan")
        calls = verify_choice(detail, lambda *args: run(*args), lambda k, v: save(k+".json", v), "lead")
        require(len(calls) == 2, "expected two distinct model calls")
        save("lead-spend.json", calls)
        print("Both readings selected the private discussion policy.", flush=True)
        return m

    def stop_after_choice(self, run, save, mission):
        mid = mission["id"]
        require(not self.tags and not self.processes and mission["slots"] == 16
                and mission["scaleReview"]["through"] == self.limit
                and mission["measurement"]["maxGapNs"] == 500_000_000, "incorrect rehearsal")
        stop = save("stop.json", run("stop", mid))
        end = save("end.json", run("status", mid))
        usage = save("processes.json", run("executors", mid))
        lead, = usage["items"]
        require(stop["state"] == end["mission"]["state"] == "cancelled" and not end.get("effects")
                and not usage.get("next") and lead["poolTag"] == "shared" and lead["issued"] == lead["settled"] == 2
                and all(lead[k] == 0 for k in ("graded", "recorded", "expired", "outstanding", "reserved",
                                               "charged", "unknown")), "unexpected work or incomplete stop")

        def confirm():
            print(f"Stopped after selection · {self.limit+self.additional_jobs:,} jobs offered per program · "
                  "0 checker leases · no overlap or coverage claimed")

        return confirm

    def check(self, run, mid, save, jobs):
        ledger = self.executors(run, mid, include_lead=True)
        rows = ledger["items"]
        leads = [r for r in rows if r["poolTag"] not in self.tags]
        require(len(leads) == 1 and leads[0]["issued"] == leads[0]["settled"] == 2 and not leads[0]["graded"],
                "the lead received checker work or missed a call")
        agents = [r for r in rows if r["poolTag"] in self.tags]
        require({r["poolTag"] for r in agents} == set(self.tags) - {self.other}
                and all(r["graded"] == r["recorded"] >= self.slots for r in agents)
                and sum(r["graded"] for r in agents) == jobs and
                sum(r["settled"] for r in agents) == jobs + 2*self.supervisors - 1
                and all(r["issued"] == r["settled"] and not any(r[k] for k in
                    ("expired", "outstanding", "reserved", "charged", "unknown")) for r in rows),
                "missing assignments or cross-pool work")
        save("processes.json", ledger)

    @classmethod
    def review(cls, directory, sustained):
        from policy_audit import verify, read_session

        target, offset, duration = cls.window(sustained)
        verify(directory, read_session(directory), ticks=cls.ticks, jobs=cls.limit+cls.additional_jobs, seats=cls.limit,
               pools=cls.workers, limit=cls.seconds, target=target, offset=offset, duration=duration, led=True)


class LeadTrial(Selection, PolicyTrial):
    workers, slots = 2, 32
    limit = workers * slots
    additional_jobs = 16
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds = 128, 360
    plan = 32, 30, 10


class LeadWindow(Selection, PolicyWindowLarge):
    """Same policy, assignment, clock and probes as the direct large run."""


class LeadWindow1024(LeadWindow):
    """Expand all three time domains while holding the observation rules fixed."""
    ticks = 1024


class LeadWindowRanges(LeadWindow):
    """Split the original grid more finely, retaining its one-hour limit per job."""
    additional_jobs = 5600
    supervisors = supervisors(LeadWindow.limit + additional_jobs)
