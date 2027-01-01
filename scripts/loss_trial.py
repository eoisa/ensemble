"""Interrupt two specific synthetic worker pools after real work begins.

No external process, workspace or credential can be supplied. The parent
only signals children it started inside the disposable fleet.
"""
from datetime import timedelta
import json
import re
import time

from fleet import require
from led_policy import Selection
from policy_cases import PolicyCapacity, board, supervisors
from recall import stamp


def scope_sql(mid, query):
    require(re.fullmatch(r"mission_[a-z0-9]+", mid), "invalid trial ID")
    return f"""
    BEGIN READ ONLY;
    SET LOCAL ensemble.tenant = 'evaluation-northstar';
    SET LOCAL ensemble.space = 'product';
    {query.replace("@mission", "'" + mid + "'")};
    COMMIT;
    """


# Match the predecessor, successor and grade in one snapshot. Returning
# only IDs and the matrix entry digest avoids copying source or model data.
pairs_sql = """
SELECT coalesce(json_agg(json_build_object(
   'first', x.id, 'last', z.id, 'task', g.task,
   'number', x.data->'pack'->'number', 'digest', x.data->'pack'->>'digest',
   'lost', x.data->>'poolTag', 'successor', z.data->>'poolTag',
   'takenAt', z.data->>'at') ORDER BY x.id), '[]')
 FROM ensemble.expenses e
 JOIN ensemble.exposures x ON x.for_mission=e.mission AND x.id=e.id
 JOIN ensemble.corpus_grades g ON g.mission=x.for_mission AND g.task=x.data->>'task'
 JOIN ensemble.exposures z ON z.id=g.attempt AND z.for_mission=x.for_mission
 WHERE e.mission=@mission AND e.data->>'expired'='true'
   AND x.id<>g.attempt AND x.data->'pack'=z.data->'pack'
   AND x.data->>'task'=z.data->>'task'
   AND x.data->>'executor'<>z.data->>'executor'
   AND x.data->>'poolTag'<>z.data->>'poolTag'
   AND x.data->>'revision'='1' AND z.data->>'revision'='1'
   AND NOT EXISTS(SELECT 1 FROM ensemble.observations WHERE attempt=x.id)
   AND NOT EXISTS(SELECT 1 FROM ensemble.corpus_grades WHERE attempt=x.id)
"""


def sample_interrupt(run, save, mid, active, peer, *, separate):
    """Launch the same two read-only probes even while a neighbor is busy."""
    deadlines = [stamp(a["until"]).timestamp() for a in active]
    first = min(deadlines)
    last = max(deadlines)

    def sample():
        readings, clocks = [], []
        for when in (first-4, last+6):
            time.sleep(max(0, when-time.time()))
            start = time.time_ns()
            reading = run("pace", "--pools", mid)
            end = time.time_ns()
            readings.append(reading)
            clocks.append(dict(requested=start, received=end))
            save("loss-pace.json", readings)
            if separate:
                save("loss-observer.json", clocks)

    if not separate:
        elapsed = peer()
        sample()
        return elapsed
    # The neighbor's 1,000 latency probes may outlast a whole lease.
    # An operator in another terminal can still ask about expiring jobs.
    from concurrent.futures import ThreadPoolExecutor
    with ThreadPoolExecutor(max_workers=1) as observer:
        checks = observer.submit(sample)
        elapsed = peer()
        checks.result()
        return elapsed


def observer_times(trial):
    """A warning in a database snapshot may reach the caller too late."""
    def ns(t):
        return ((stamp(t) - stamp("1970-01-01T00:00:00Z")) // timedelta(microseconds=1)) * 1000

    readings = trial["pace"]
    clocks = trial["observer"]
    deadlines = [ns(e["until"]) for e in trial["leases"]]
    require(len(readings) == len(clocks) == 2 and deadlines and
            all(isinstance(c, dict) and set(c) == {"requested", "received"}
                and all(type(n) is int for n in c.values()) for c in clocks), "missing observer readings")
    previous = trial["starts"]["started"]
    for i, (clock, reading) in enumerate(zip(clocks, readings, strict=True)):
        planned = min(deadlines)-4_000_000_000 if i == 0 else max(deadlines)+6_000_000_000
        # The database stores microseconds and scheduling uses Unix
        # seconds. Allow a microsecond only on the scheduled boundary.
        require(previous <= clock["requested"] <= ns(reading["at"]) <= clock["received"]
                and clock["requested"] >= planned - 1000, "observer timing does not match the sample")
        previous = clock["received"]
    margin = min(deadlines) - clocks[0]["received"]
    print(f"First staff response preceded the earliest expiry by {margin/1e9:+.3f}s")
    return margin


def grant_ages(active, plan, before):
    """Report durable grants. Neither a grant nor a zero counter proves execution."""
    from collections import Counter
    minimum = stamp(plan["created"])
    epoch = stamp("1970-01-01T00:00:00Z")
    counts = Counter()
    for entry in active:
        require(isinstance(entry.get("grantedAt"), str) and type(entry.get("partial")) is int
                and entry["partial"] >= 0, "missing original grant or progress")
        start = stamp(entry["grantedAt"])
        require(start.tzinfo is not None and start >= minimum, "invalid original grant")
        age_ns = before - ((start-epoch) // timedelta(microseconds=1)) * 1000
        require(age_ns >= 0, "grant after first signal")
        if entry["partial"] > 0:
            counts["reported"] += 1
        elif age_ns < 10 * 10**9:
            counts["young"] += 1
        else:
            counts["older"] += 1
    return counts


class ShortLoss(Selection, PolicyCapacity):
    # Two smaller pools fit under the 1,000-retry ceiling even in the full
    # run. Each process has its own pool login and its own checker process.
    uniform = False
    workers, slots, lost_slots = 4, 56, 24
    limit = (workers - 2) * slots + 2 * lost_slots
    additional_jobs = 200 - limit
    supervisors = supervisors(limit + additional_jobs)
    plan = 96, 20, 60
    cut = 22
    ticks, seconds = 208, 600

    @classmethod
    def queue(cls, sustained):
        return board(cls.ticks, cls.limit + cls.additional_jobs, cls.seconds, retries=2*cls.lost_slots)

    @classmethod
    def parameters(cls):
        target, offset, duration = cls.plan
        return dict(ticks=cls.ticks, jobs=cls.limit+cls.additional_jobs, pools=cls.workers, seats=cls.limit,
                    limit=cls.seconds, target=target, offset=offset, duration=duration, led=True, loss=2*cls.lost_slots,
                    **(dict(uniform=True) if cls.uniform else {}))

    def launch(self, customer):
        number = sum(tag != self.other for tag in self.processes)
        size = self.lost_slots if number < 2 or number >= self.workers else self.slots
        return super().launch(customer, slots=size)

    def lost_leases(self, mid, tags):
        require(len(tags) == 2 and all(re.fullmatch("[a-f0-9-]{36}", t) for t in tags), "invalid pool identity")
        sql = f"""
        SELECT coalesce(json_agg(json_build_object(
            'first', l.attempt, 'grantedAt', x.data->>'at', 'task', l.id, 'partial', l.partial, 'until', l.lease_end,
            'lost', x.data->>'poolTag', 'number', x.data->'pack'->'number',
            'digest', x.data->'pack'->>'digest') ORDER BY l.attempt), '[]')
          FROM ensemble.live_leases l
          JOIN ensemble.exposures x ON x.id=l.attempt AND x.for_mission=l.mission
         WHERE l.mission=@mission AND l.epoch=1 AND l.lease_end>now()
           AND x.data->>'task'=l.id AND x.data->>'revision'='1'
           AND x.data->>'poolTag' IN ('{tags[0]}','{tags[1]}')
        """
        return json.loads(self.sql(scope_sql(mid, sql)))

    def earlier_grades(self, mid, tags):
        require(len(tags) == 2 and all(re.fullmatch("[a-f0-9-]{36}", t) for t in tags), "invalid pool identity")
        sql = f"""
        SELECT coalesce(json_agg(json_build_object(
            'pool', x.data->>'poolTag', 'attempt', g.attempt, 'task', g.task,
            'number', g.ordinal, 'digest', x.data->'pack'->>'digest') ORDER BY g.attempt), '[]')
          FROM ensemble.corpus_grades g
          JOIN ensemble.exposures x ON x.for_mission=g.mission AND x.id=g.attempt
         WHERE g.mission=@mission AND x.data->>'task'=g.task AND x.data->>'revision'='1'
           AND x.data->>'poolTag' IN ('{tags[0]}','{tags[1]}')
        """
        return json.loads(self.sql(scope_sql(mid, sql)))

    def recover(self, run, first, save, sustained, started):
        mid = first["id"]
        plan = first["measurement"]
        require(first["corpus"]["retries"] == self.lost_slots*2, "wrong retry authorization")
        created = stamp(plan["created"]).timestamp()
        time.sleep(max(0, created+self.cut-time.time()))
        tags = [t for t in self.processes if t != self.other][:2]
        before = time.time_ns()
        self.interrupt(*tags)
        after = time.time_ns()
        save("loss-timing.json", dict(before=before, after=after, span=self.signal_span))
        require(before >= round((created+self.cut)*1e9) and after-before < 2*10**9
                and 0 <= self.signal_span < 10**9, "process stop timing")
        active = save("lost-leases.json", self.lost_leases(mid, tags))
        if self.uniform:
            counts = grant_ages(active, plan, before)
            print(f"Interrupted grants · {counts['reported']} with progress · "
                  f"{counts['young']} under 10s without progress · {counts['older']} older without progress",
                  flush=True)
        require(len(active) == 2*self.lost_slots and all(v["partial"] > 0 for v in active),
                "expected provisional work for each interrupted assignment")
        snapshot = save("loss-processes.json", self.executors(run, mid, include_lead=True))["items"]
        dead = [r for r in snapshot if r["poolTag"] in tags]
        require(len(dead) == 2 and all(r["outstanding"] == self.lost_slots and not r["expired"] for r in dead),
                "an interrupted pool had too few live jobs or had expired work")
        if self.uniform:
            from collections import Counter
            early = save("loss-earlier.json", self.earlier_grades(mid, tags))
            require(Counter(e["pool"] for e in early) == Counter({r["poolTag"]: r["graded"] for r in dead}),
                    "earlier job totals disagree at shutdown")
            print(f"Captured {len(early)} distinct earlier grades for review", flush=True)
        else:
            require(not any(r["graded"] for r in dead), "an interrupted pool had already finished a job")
        print(f"Stopped two pools at +{after/1e9-created:.3f}s · {len(active)} unfinished tool jobs · "
              f"{sum(x['partial'] for x in active):,} provisional checks will earn no credit", flush=True)
        retirements = [self.retire(row) for row in dead]
        fresh = [self.launch(0) for _ in dead]
        save("loss-starts.json", dict(retired=tags, retirements=retirements, fresh=fresh, started=time.time_ns()))
        elapsed = sample_interrupt(run, save, mid, active,
                                   lambda: self.interrupt_peer(run, save, time.time(), mid),
                                   separate=self.uniform)
        if self.plan[2] == 1800:
            at = created + plan["afterSeconds"]
            peer = json.loads((self.out / "peer.json").read_bytes())
            peer["later"] = []
            for offset in (600, 1200, 1740):
                while time.time() < at+offset:
                    if run("status", mid)["mission"]["state"] != "running":
                        return elapsed
                    time.sleep(max(0, min(15, at+offset-time.time())))
                peer["later"].append(self.read_probes(self.before["mission"]))
                save("peer.json", peer)
        return elapsed

    def check(self, run, mid, save, jobs):
        ledger = save("processes.json", self.executors(run, mid, include_lead=True, retired=2))
        final = run("status", mid)["mission"]
        require(final.get("matrixRetries") == 2*self.lost_slots and not final.get("partial"),
                "missing retries or leftover provisional counts")
        require(sum(p["expired"] for p in ledger["items"]) == 2*self.lost_slots, "unexpected expirations")
        pairs = json.loads(self.sql(scope_sql(mid, pairs_sql)))
        require(len(pairs) == 2*self.lost_slots, "missing reassigned work")
        save("loss-pairs.json", pairs)
        print(f"Matched {len(pairs)} expired leases with accepted grades on other processes", flush=True)

    @classmethod
    def review(cls, directory, sustained):
        from policy_audit import verify, read_session
        verify(directory, read_session(directory), **cls.parameters())


class FullLoss(ShortLoss):
    workers, slots, lost_slots = 21, 1400, 500
    limit = (workers - 2) * slots + 2 * lost_slots
    additional_jobs = 33600 - limit
    supervisors = supervisors(limit + additional_jobs)
    plan = 25000, 150, 1800
    cut = 300
    ticks, seconds = 912, 3600


class ShortUniformLoss(ShortLoss):
    # One homogeneous deployment, 54 single-thread checkers. Even the
    # short rehearsal uses every pool and all 35,000 distinct ranges.
    uniform = True
    workers, slots, lost_slots = 54, 500, 500
    limit = workers * slots
    additional_jobs = 35000 - limit
    supervisors = supervisors(limit + additional_jobs)
    plan = 25000, 150, 60
    cut = 165
    ticks, seconds = 432, 900


class UniformLoss(ShortUniformLoss):
    plan = 25000, 150, 1800
    cut = 300
    ticks, seconds = 912, 3600


class ShortReserveLoss(ShortUniformLoss):
    # After two complete process losses, keep 2,000 more slots than
    # the minimum. Every job still needs verified tool progress.
    workers, slots, lost_slots = 56, 500, 500
    limit = workers * slots
    additional_jobs = 35000 - limit
    supervisors = supervisors(limit + additional_jobs)


class ReserveLoss(ShortReserveLoss):
    plan = 25000, 150, 1800
    cut = 300
    ticks, seconds = 912, 3600


class ExtendedReserveLoss(ReserveLoss):
    # Same job count, per-job deadline and recovery rules. Increase
    # only the number of distinct clock inputs in each domain.
    ticks = 992


class ShortThirtyLoss(ShortReserveLoss):
    # The 30,000-slot experiment changes only the reserve and resulting
    # pool count. It still loses two complete 500-slot pools.
    workers, slots, lost_slots = 60, 500, 500
    limit = workers * slots
    additional_jobs = 35000 - limit
    supervisors = supervisors(limit + additional_jobs)


class ThirtyLoss(ShortThirtyLoss):
    plan = ExtendedReserveLoss.plan
    cut = ExtendedReserveLoss.cut
    ticks, seconds = ExtendedReserveLoss.ticks, ExtendedReserveLoss.seconds


def check_earlier(entries, counts, lost, leases, accepted, cut_ns):
    """Earlier grades need distinct assignments and a recorded return before the signal."""
    from collections import Counter
    require(isinstance(entries, list) and all(type(n) is int and n >= 0 for n in counts.values())
            and all(e["pool"] in lost for e in entries)
            and Counter(e["pool"] for e in entries) == Counter(counts)
            and all(len({e[k] for e in entries}) == len(entries) for k in ("attempt", "task", "number")),
            "earlier job counts do not match stopped checkers")
    affected = {a["task"] for a in leases.values()}
    interrupted = {a["number"] for a in leases.values()}
    for e in entries:
        row = accepted.get(e["attempt"], {})
        require(e["attempt"] not in leases and e["task"] not in affected and e["number"] not in interrupted
                and row.get("id") == e["task"] and len(row["attempts"]) == 1
                and row["job"]["generation"] == 1 and row["job"]["number"] == e["number"]
                and row["job"]["digest"] == e["digest"] and row["attempts"][0]["untilNs"] <= cut_ns,
                "earlier grade missing, late or overlapping a lost assignment")


def check_recovery(receipt, header, rows, params):
    """Join expired and accepted receipts before counting any activity."""
    from collections import Counter
    profiles = (ShortLoss, FullLoss, ShortUniformLoss, UniformLoss, ShortReserveLoss, ReserveLoss,
                ExtendedReserveLoss, ShortThirtyLoss, ThirtyLoss)
    cls = next((profile for profile in profiles if params == profile.parameters()), None)
    require(cls is not None, "unrecognized recovery protocol")
    require(("earlier" in receipt["recovery"]) == cls.uniform, "wrong protocol for earlier grades")
    plan = header["plan"]
    trial = receipt["recovery"]
    old = trial["processes"]["items"]
    current = receipt["processes"]
    historical = {p["poolTag"]: p for p in old}
    ledger = {p["poolTag"]: p for p in current}
    lost = set(trial["starts"]["retired"])
    fresh = set(trial["starts"]["fresh"])
    require(len(trial["starts"]["retired"]) == len(trial["starts"]["fresh"]) == 2
            and len(historical) == len(old) == cls.workers + 1 and len(ledger) == len(current) == len(old)+2
            and len({p["executor"] for p in current}) == len(current)
            and all(ledger.get(t, {}).get("executor") == p["executor"] for t, p in historical.items())
            and set(ledger)-set(historical) == fresh and len(lost) == len(fresh) == 2
            and lost < set(historical)-{"shared"} and "shared" in ledger,
            "missing or overlapping process identities")
    require(0 < receipt["peers"]["otherMission"] < receipt["peers"]["firstMission"]
            and sum(p["outstanding"] for p in old) == cls.limit, "missing peer or slots at interruption")
    lead = ledger["shared"]
    require(lead == historical["shared"] and lead["issued"] == lead["settled"] == 2
            and lead["expired"] == lead["outstanding"] == lead["unknown"] == lead["graded"] == 0,
            "changed or incomplete lead turns")
    for tag, pool in historical.items():
        if tag != "shared":
            slots = cls.lost_slots if tag in lost else cls.slots
            require(pool["outstanding"] == slots and pool["settled"] + slots == pool["issued"]
                    and pool["issued"] <= ledger[tag]["issued"] and not pool["expired"], "wrong initial pool size")
    for tag in lost:
        a, b = historical[tag], ledger[tag]
        require(a["outstanding"] == b["expired"] == cls.lost_slots and a["issued"] == b["issued"]
                and a["expired"] == 0 and a["recorded"] == a["graded"] == b["graded"]
                and (cls.uniform or not a["graded"]),
                "unexpected results for a stopped checker")
    workers = [p for p in current if p["poolTag"] != "shared"]
    for p in workers:
        require(p["issued"] == p["settled"] and p["graded"] == p["recorded"]
                and p["outstanding"] == p["reserved"] == p["charged"] == p["unknown"] == 0,
                "incomplete process settlement")
        if p["poolTag"] not in lost:
            require(p["expired"] == 0 and p["graded"] >= (cls.lost_slots if p["poolTag"] in fresh else cls.slots),
                    "unplanned expiry or insufficient participation")
    require(sum(p["graded"] for p in workers) == params["jobs"]
            and sum(p["settled"] for p in workers) == params["jobs"] + 2*cls.supervisors - 1 + params["loss"],
            "missing jobs or unexpected coordinator turns")

    clock = trial["timing"]
    created = stamp(plan["created"]).timestamp()
    start = created + plan["afterSeconds"]
    end = start + plan["durationSeconds"]
    cut = clock["before"]/1e9
    stopped = clock["after"]/1e9
    started = trial["starts"]["started"]/1e9
    require(header["maxGapNs"] == 500_000_000 and 0 <= clock["span"] < 10**9
            and start < created+cls.cut <= cut <= stopped < cut+2 and stopped <= started < end
            and started <= stamp(receipt["probe"]["stop"]["receipt"]["startedAt"]).timestamp() < end,
            "interruption or other customer outside the selected window")
    # The first short trial checked both revoke replies in memory. All full
    # runs require the redacted receipts too, including database timestamps.
    if cls is not ShortLoss or "retirements" in trial["starts"]:
        retired = trial["starts"].get("retirements", [])
        require(len(retired) == 2 and {r["poolTag"] for r in retired} == lost
                and all(r["retirement"] == "POOL-LOSS" and r["version"] > 0
                        and stopped <= stamp(r["retiredAt"]).timestamp() <= started for r in retired),
                "missing retirement before replacement")
    leases = {a["first"]: a for a in trial["leases"]}
    n = params["loss"]
    require(len(leases) == len(trial["leases"]) == len(trial["pairs"]) == n
            and Counter(a["lost"] for a in leases.values()) == {tag: cls.lost_slots for tag in lost},
            "wrong interrupted lease set")
    accepted = {r["job"]["attempt"]: r for r in rows if "job" in r}
    switched = {p["last"] for p in trial["pairs"]}
    require(len(accepted) == params["jobs"] and not leases.keys() & accepted.keys()
            and len(switched) == n and switched < accepted.keys() and set(leases) == {p["first"] for p in trial["pairs"]},
            "lost attempts credited, duplicate recovery or missing assignments")
    origin = stamp(plan["created"]) + timedelta(seconds=plan["afterSeconds"])
    if cls.uniform:
        require(grant_ages(leases.values(), plan, clock["before"])["reported"] == n,
                "missing provisional progress")
        # The relative trace clock uses nanoseconds from the planned start.
        epoch = stamp("1970-01-01T00:00:00Z")
        cut_ns = clock["before"] - ((origin - epoch) // timedelta(microseconds=1)) * 1000
        check_earlier(trial["earlier"], {tag: historical[tag]["graded"] for tag in lost},
                      lost, leases, accepted, cut_ns)
    for p in trial["pairs"]:
        a = leases[p["first"]]
        row = accepted[p["last"]]
        job = row["job"]
        successor = p["successor"]
        issued = stamp(p["takenAt"])
        expiry = stamp(a["until"])
        # Database times have microsecond resolution. Do not lose precision
        # by subtracting two floating-point Unix timestamps.
        relative = ((issued - origin) // timedelta(microseconds=1)) * 1000
        require(len(row["attempts"]) == 1 and stopped < expiry.timestamp() and expiry <= issued
                and relative <= row["attempts"][0]["grantedNs"], "invalid retry chronology")
        require(all(p[k] == a[k] for k in ("task", "number", "digest", "lost"))
                and row["id"] == p["task"] and job["number"] == p["number"] and job["digest"] == p["digest"]
                and job["generation"] == 3 and 0 < a["partial"] < job["count"]
                and successor in set(ledger)-lost-{"shared"}, "mismatched assignment after interruption")
    counts = Counter(p["successor"] for p in trial["pairs"])
    require(all(v <= ledger[k]["graded"] for k, v in counts.items()), "replacement grade outside process totals")
    require(not cls.uniform or "pace" in trial, "missing staff readings")
    if "pace" in trial:
        check_pool_pace(trial["pace"], header, trial["leases"], set(ledger)-{"shared"}, params["jobs"])
    require(cls not in (UniformLoss, ShortReserveLoss, ReserveLoss, ExtendedReserveLoss, ShortThirtyLoss, ThirtyLoss) or "observer" in trial,
            "missing staff response times")
    if "observer" in trial:
        require(cls.uniform, "unexpected observer clock on earlier profile")
        observer_times(trial)
    discarded = sum(a["partial"] for a in leases.values())
    print(f"Two lost pools at +{cut-created:.3f}s · {discarded:,} provisional checks discarded · "
          f"{n:,} recovered jobs, no lost attempts counted")
    return switched

def check_pool_pace(samples, header, leases, known, jobs):
    """Match staff observations to the exact expiry clocks, without assigning activity."""
    require(isinstance(samples, list) and len(samples) == 2, "expected two pool readings")
    by_tag = {}
    for entry in leases:
        by_tag.setdefault(entry["lost"], []).append(stamp(entry["until"]))
    all_deadlines = [e for times in by_tag.values() for e in times]
    previous = None
    warned = set()
    for i, reading in enumerate(samples):
        at = stamp(reading["at"])
        require(reading["mission"] == header["mission"]
                and reading["revision"] == header["plan"]["revision"]
                and reading["generation"] == header["plan"]["generation"]
                and reading["jobs"] == jobs and (previous is None or previous < at),
                "different mission or ordering in pool sample")
        previous = at
        data = reading["pools"]
        rows = {r["tag"]: r for r in data["rows"]}
        count = data["count"]
        require(type(count) is int and 0 <= count <= len(known) and data["seconds"] == 10
                and min(count, 32) == len(rows) == len(data["rows"]) and set(rows) <= known
                and (count > 32) == ("other" in data), "unexpected pool in pace reading")
        totals = list(rows.values())
        if count > 32:
            # The remainder has no individual attribution. It contributes
            # to totals but cannot count as a warning on a retired tag.
            other = data["other"]
            require("tag" not in other and other["unexpired"] + other["expired"] >= count - 32,
                    "invalid pool remainder")
            totals.append(other)
        require(sum(reading[k] for k in ("graded","unassigned","unexpired","expired")) == jobs
                and all(sum(p[k] for p in totals) == reading[k]
                        for k in ("unexpired","expired","noPage","assessed","behind"))
                and sum(p["expiring"] for p in totals) == data["expiring"],
                "inconsistent pool totals")
        # Rehearsals before per-pool timing have no such fields. If the
        # service returns them require the complete set of affected rows.
        timed = any("firstDueMillis" in p for p in totals)
        for p in totals:
            if timed:
                due = p.get("firstDueMillis")
                require((type(due) is int and 0 <= due <= 10_000) if p["expiring"]
                        else "firstDueMillis" not in p, "invalid first expiry")
            require(all(type(p[k]) is int and p[k] >= 0 for k in
                        ("unexpired","expired","noPage","assessed","behind","expiring"))
                    and p["unexpired"] + p["expired"] > 0 and p["behind"] <= p["assessed"] <= p["unexpired"]
                    and max(p["expiring"], p["noPage"]) <= p["unexpired"]
                    and (0 <= p["p50"] < 10000 if p["unexpired"] else "p50" not in p),
                    "invalid pool counts")
        for tag, deadlines in by_tag.items():
            current = sum(at < e for e in deadlines)
            soon = sum(at < e <= at + timedelta(seconds=10) for e in deadlines)
            got = rows.get(tag, dict(unexpired=0, expiring=0, expired=0, noPage=0))
            require(got["unexpired"] == current and got["expiring"] == soon and got["noPage"] == 0
                    and got["expired"] <= len(deadlines) - current,
                    "pool deadline differs from the original lease")
            if soon and timed:
                first = min(e for e in deadlines if at < e)
                require(got["firstDueMillis"] == (first - at) // timedelta(milliseconds=1),
                        "wrong first expiry for interrupted pool")
            if i == 0 and soon:
                warned.add(tag)
    measured = len(warned) == len(by_tag) and previous > max(all_deadlines)
    print(f"Deadline warning in {len(warned)} of {len(by_tag)} lost pools · "
          f"follow-up after expiry {previous > max(all_deadlines)} · no activity credit")
    return measured
