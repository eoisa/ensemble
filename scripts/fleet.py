"""Disposable, loopback-only process failure drill for scripts/corpus."""
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import re
import secrets
import signal
import subprocess as sp
import time
from urllib.parse import urlsplit


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


class Fleet:
    # Three processes, one login per process. Two more slots belong solely
    # to the other customer and are never included in the measured window.
    workers = 3
    peer_delay = "0ms"
    child_threads = 0
    worker_threads = 0
    worker_nice = 0
    max_connections = 0
    slots = 8
    limit = workers * slots

    def __init__(self, env, out):
        self.out = out
        self.env = env
        self.admin = os.environ["ENSEMBLE_ADMIN_URL"]
        self.runtime = env["ENSEMBLE_DATABASE_URL"]
        expected = f"host='{out.parent}/ensemble/pg' port=55439 dbname=ensemble_drill_"
        require(self.runtime.startswith(expected) and self.admin.startswith(expected)
                and "user=ensemble_setup" in self.admin and "user=ensemble_runtime" in self.runtime,
                "requires private scripts/scale corpus database")
        self.boot = json.loads((out / "config.json").read_bytes())
        self.origin = urlsplit(env["ENSEMBLE_ORIGIN"])
        require(self.boot["demo"] and self.boot["origin"] == env["ENSEMBLE_ORIGIN"]
                and self.origin.scheme == "http" and self.origin.hostname == "127.0.0.1"
                and self.origin.port and self.origin.port != 7310, "disposable demo only")
        self.processes = {}
        self.paths = []
        self.roles = []
        self.tags = {}
        self.affected = ()
        self.lost = {}
        self.other = None

    def sql(self, stmt, admin=False):
        db = self.admin if admin else self.runtime
        return sp.check_output(["psql", "-XAtq", "-v", "ON_ERROR_STOP=1", db], env=self.env,
                               input=stmt.encode(), timeout=20).decode().strip()

    def access(self, action, name, case, config=None):
        opts = dict(self.env, ENSEMBLE_ADMIN_URL=self.admin)
        if config:
            opts["ENSEMBLE_CONFIG"] = str(config)
        return json.loads(sp.check_output(["ensemble", "db-access", action, name, case],
                                          env=opts, timeout=30))

    def launch(self, customer, *, slots=None):
        name = "ensemble_pool_drill_" + secrets.token_hex(10)
        self.sql(f"CREATE ROLE {name} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT;", True)
        self.roles.append(name)
        self.sql(f"GRANT ensemble_runtime TO {name} WITH INHERIT TRUE, SET FALSE;", True)
        index = len(self.roles)
        file = self.out / f"worker-{index}.json"
        self.paths.append(file)
        scope = self.boot["workspaces"][customer]
        file.write_text(json.dumps(dict(self.boot, workspaces=[scope])))
        grant = self.access("allow", name, "RECOVERY-DRILL", file)
        tag = grant["poolTag"]
        require(tag not in self.tags and grant["identityMatches"], "pool identity mismatch")
        self.tags[tag] = name
        # The worker has no administrative connection or API credentials.
        opts = dict(self.env, ENSEMBLE_CONFIG=str(file), ENSEMBLE_POOL_LOGIN=name,
                    ENSEMBLE_DATABASE_URL=self.runtime.replace("user=ensemble_runtime", "user="+name),
                    ENSEMBLE_WORKERS=str((self.slots if slots is None else slots) if not customer else 2),
                    ENSEMBLE_DEMO_DELAY=self.peer_delay if customer else "0ms")
        if self.limit > 24:
            # Give authorization checks and renewals room to run even when
            # every assigned worker is inside a CPU-intensive guest.
            opts["GOMAXPROCS"] = str(2 if customer else self.worker_threads or self.slots + 2)
        if self.max_connections and not customer:
            opts["ENSEMBLE_DATABASE_URL"] += " pool_max_conns=" + str(self.max_connections)
        if self.child_threads and not customer:
            opts["ENSEMBLE_MATRIX_CHILD_THREADS"] = str(self.child_threads)
        log = self.out / f"worker-{index}.log"
        with log.open("wb") as stream:
            priority = ["nice", "-n", str(self.worker_nice)] if not customer and self.worker_nice else []
            self.processes[tag] = sp.Popen(priority+["ensemble", "worker"], env=opts, stdout=stream, stderr=stream)
        return tag

    def __enter__(self):
        try:
            self.other = self.launch(1)
            for _ in range(self.workers):
                self.launch(0)
            for _ in range(600):
                require(all(p.poll() is None for p in self.processes.values()), "pool failed during startup")
                if all("worker ready" in p.read_text() for p in self.out.glob("worker-*.log")):
                    return self
                time.sleep(.1)
            raise RuntimeError("pool activation timeout")
        except BaseException:
            self.__exit__(None, None, None)
            raise

    def __exit__(self, *_):
        for p in self.processes.values():
            if p.poll() is None:
                p.terminate()
        for p in self.processes.values():
            try:
                p.wait(timeout=10)
            except sp.TimeoutExpired:
                p.kill()
                p.wait(timeout=10)
        for file in self.paths:
            file.unlink(missing_ok=True)
        for role in self.roles:
            self.sql(f"DROP ROLE {role};", True)

    def simulate_owner(self, route, payload):
        # Loopback, no proxies or redirects, fresh credentials for this
        # drill only. No path for this simulated decision in a live service.
        token = json.loads((self.out / "credentials.json").read_bytes())["northstar/alex"]
        conn = HTTPConnection("127.0.0.1", self.origin.port, timeout=15)
        try:
            conn.request("POST", "/v1/"+route, json.dumps(payload),
                         {"Authorization": "Bearer "+token, "Content-Type": "application/json",
                          "Idempotency-Key": secrets.token_hex(16)})
            reply = conn.getresponse()
            require(reply.status == 200, f"synthetic owner request failed ({reply.status})")
            return json.loads(reply.read())
        finally:
            conn.close()

    def increase(self, run, first):
        mid = first["id"]
        require(re.fullmatch(r"mission_[a-z0-9]+", mid) and first["mode"] == "evaluation"
                and not first["publish"] and first["slots"] == 16 and first["owner"] == "alex",
                "unrecognized mission")
        # No authority to create an increase here. The runtime has to see
        # actual saturation, enough eligible work and fresh process reports.
        require(first["scaleReview"]["through"] == self.limit, "missing owner request")
        stop_at = time.monotonic() + 50
        while time.monotonic() < stop_at:
            detail = run("status", mid)
            if detail["decisions"]:
                break
            require(detail["mission"]["state"] == "running", "unexpected end before decision")
            time.sleep(.15)
        else:
            raise RuntimeError("no scale suggestion at saturation")
        d, = detail["decisions"]
        require(d["requester"] == "ensemble-system" and d["kind"] == "scale" and d["state"] == "pending"
                and d["proposed"] == d["reviewThrough"] == self.limit and detail["mission"]["slots"] == 16
                and detail["mission"]["scaleReview"]["pending"] == d["id"]
                and d["forecast"]["fits"] == self.limit - 16 and d["forecast"]["leased"] == 16
                and re.fullmatch(r"decision_[a-z0-9]+", d["id"]), "scale terms changed")
        receipt = self.simulate_owner(f"decisions/{d['id']}/responses", {"accept": True, "digest": d["digest"]})
        status = run("status", mid)
        approved, = status["decisions"]
        require(receipt == dict(id=d["id"], state="approved")
                and approved == dict(d, state="approved", responder="alex")
                and status["mission"]["slots"] == self.limit
                and "scaleReview" not in status["mission"], "scale decision did not take effect")
        print(f"16 leased · system proposed {self.limit} · separate synthetic owner decision accepted", flush=True)
        return approved

    def fail(self, run, first, save):
        mid = first["id"]
        self.increase(run, first)
        stop_at = time.monotonic() + 120
        # Kill only our own subprocess, after it has contributed a real grade.
        # A committed grade may race the signal, so the final proof uses the
        # ledger after the process has exited.
        while time.monotonic() < stop_at:
            usage = run("executors", mid)["items"]
            require(all(row["poolTag"] in self.tags and row["poolTag"] != self.other for row in usage),
                    "unexpected worker in first customer")
            if (len(usage) == self.workers and all(row["graded"] for row in usage)
                    and sum(row["graded"] for row in usage) >= 80):
                busiest = max(usage, key=lambda r: r["outstanding"])
                if busiest["outstanding"]:
                    self.interrupt(busiest["poolTag"])
                    break
            time.sleep(.04)
        require(self.affected, "no live worker to interrupt")
        stopped = save("interrupted.json", run("executors", mid))["items"]
        lost = next(r for r in stopped if r["poolTag"] in self.affected)
        require(lost["outstanding"] > 0 and lost["graded"] > 0, "no unfinished work at crash")
        self.retire(lost)
        self.peer_seconds = self.probe(run, first)
        print(f"Second customer delivered during recovery in {self.peer_seconds:.3f}s including CLI polling", flush=True)
        self.replacements = [self.launch(0)]

    def interrupt(self, *tags):
        require(not self.affected and tags and self.other not in tags and len(set(tags)) == len(tags),
                "invalid fault targets")
        self.affected = tags
        children = [self.processes[t] for t in tags]
        require(all(p.poll() is None for p in children), "process already stopped")
        # Send all signals before waiting for even the first exit.
        before = time.monotonic_ns()
        for p in children:
            p.kill()
        self.signal_span = time.monotonic_ns() - before
        for p in children:
            require(p.wait(timeout=10) == -signal.SIGKILL, "expected abrupt pool exit")

    def retire(self, lost):
        tag = lost["poolTag"]
        require(tag in self.affected and tag not in self.lost, "unexpected retirement")
        self.lost[tag] = lost
        grant = self.access("revoke", self.tags[tag], "POOL-LOSS")
        require(grant["poolTag"] == tag and grant["retirement"] == "POOL-LOSS", "retirement failed")
        print(f"Stopped one process with {lost['graded']} grades and {lost['outstanding']} open attempts", flush=True)
        return {k: grant[k] for k in ("poolTag", "retiredAt", "retirement", "version")}

    def probe(self, run, first, *, followups=None):
        mid = first["id"]

        def primary():
            now = run("status", mid)["mission"]
            require(now["id"] == mid and now["measurement"]["id"] == first["measurement"]["id"]
                    and (now["state"] == "running" or followups is not None and now["state"] == "delivered"),
                    "mission or window changed during interruption")
            return now["state"]

        # Pre-crash and interruption probes require overlap. After a successful
        # handoff keep probing for the full plan, recording any early delivery.
        if followups is not None:
            before = primary()
        started = time.monotonic()
        profile = "juniper/alex"
        other = run("run", "Make onboarding better.", profile=profile)["id"]
        run("watch", other, profile=profile, output="other.log", seconds=90)
        elapsed = time.monotonic() - started
        second = run("status", other, profile=profile)
        pool, = run("executors", other, profile=profile)["items"]
        require(pool["poolTag"] == self.other and second["mission"]["state"] == "delivered"
                and len(second["effects"]) == 4 and all(e["state"] == "confirmed" for e in second["effects"]),
                "other tenant lost its own worker")
        run("executors", mid, profile=profile, failure="404")
        run("status", other, failure="404")
        after = primary()
        if followups is not None:
            followups.append([before, after])
        return round(elapsed, 3)

    def check(self, run, mid, save, jobs):
        rows = save("processes.json", run("executors", mid))["items"]
        dead = {r["poolTag"]: r for r in rows if r["expired"]}
        expired = sum(r["expired"] for r in rows)
        require(len(rows) == self.workers + len(self.lost) and len({r["executor"] for r in rows}) == len(rows)
                and {r["poolTag"] for r in rows} == set(self.tags) - {self.other}
                and set(dead) == set(self.lost) == set(self.affected)
                and all(r["expired"] == self.lost[t]["outstanding"] and r["issued"] == self.lost[t]["issued"]
                        and r["graded"] == self.lost[t]["graded"] for t, r in dead.items())
                and all(r["issued"] == r["settled"] and (r["graded"] > 0 or r["poolTag"] in dead)
                        and r["outstanding"] == r["reserved"]
                        == r["unknown"] == r["charged"] == 0 for r in rows)
                and sum(r["graded"] for r in rows) == jobs, "missing or duplicated process receipts")
        # Independent audit under the first customer's row policy. Require
        # every expired input to map to a distinct accepted grade elsewhere.
        sql = f"""
        BEGIN READ ONLY;
        SET LOCAL ensemble.tenant = 'evaluation-northstar';
        SET LOCAL ensemble.space = 'product';
        SELECT coalesce(json_agg(json_build_object('before',x.id,'after',g.attempt)),'[]')
          FROM ensemble.exposures x
          JOIN ensemble.expenses e ON e.id=x.id AND e.mission=x.for_mission
          JOIN ensemble.corpus_grades g ON g.mission=x.for_mission AND g.task=x.data->>'task'
          JOIN ensemble.exposures z ON z.id=g.attempt AND z.for_mission=x.for_mission
         WHERE x.for_mission='{mid}' AND e.data->>'expired'='true'
           AND x.id<>g.attempt AND x.data->'pack'=z.data->'pack'
           AND x.data->>'executor'<>z.data->>'executor'
           AND x.data->>'poolTag'<>z.data->>'poolTag'
           AND x.data->>'revision'=z.data->>'revision'
           AND NOT EXISTS(SELECT 1 FROM ensemble.observations WHERE attempt=x.id);
        COMMIT;
        """
        pairs = json.loads(self.sql(sql))
        require(len(pairs) == expired and len({p["after"] for p in pairs}) == len(pairs),
                "failed to prove reassignment of every interrupted grade")
        for p in pairs:
            a = run("inputs", p["before"])
            b = run("inputs", p["after"])
            require(a["task"] == b["task"] and a["pack"] == b["pack"] and a["poolTag"] in dead
                    and b["poolTag"] in self.tags and b["poolTag"] not in dead and b["poolTag"] != self.other,
                    "worker and pack did not match across expiry")
            if len(dead) > 1:
                p.update(oldPool=a["poolTag"], newPool=b["poolTag"], job=b["pack"]["number"],
                         task=b["task"], digest=b["pack"]["digest"])
        changed = dict(replacement=self.replacements[0]) if len(dead) == 1 else dict(
            replacements=self.replacements, signalSpanNs=self.signal_span)
        save("handoff.json", dict(interrupted=expired, recovered=len(pairs),
                                  otherSeconds=self.peer_seconds, pairs=pairs, **changed))
        print(f"Recovered {len(pairs)} expired leases with new attempts on different processes", flush=True)


def check_processes(values, limit, slots, failures=1):
    rows = values["processes"]["items"]
    before = values["interrupted"]["items"]
    handoff = values["handoff"]
    workers, remainder = divmod(limit, slots)
    require(not remainder and values["replay"] == "replayed_grades_unverified_timing" and values["slots"] == limit
            and len(rows) == workers + failures and len(before) == workers, "missing process evidence")
    by_tag = {r["poolTag"]: r for r in rows}
    previous = {r["poolTag"]: r for r in before}
    replacements = [handoff["replacement"]] if failures == 1 else handoff["replacements"]
    require(len(by_tag) == len({r["executor"] for r in rows}) == len(rows)
            and len(replacements) == len(set(replacements)) == failures and len(previous) == workers
            and set(by_tag) - set(previous) == set(replacements), "repeated pool or process")
    for tag, old in previous.items():
        new = by_tag[tag]
        require(old["executor"] == new["executor"] and old["graded"] <= new["graded"]
                and old["issued"] <= new["issued"], "inconsistent process history")
    dead = {r["poolTag"]: r for r in rows if r["expired"]}
    total = sum(r["expired"] for r in dead.values())
    require(len(dead) == failures and all(tag in previous and r["issued"] == previous[tag]["issued"]
            and r["graded"] == previous[tag]["graded"] and 0 < r["expired"] == previous[tag]["outstanding"] <= slots
            for tag, r in dead.items()) and total == handoff["interrupted"] == handoff["recovered"] == len(handoff["pairs"])
            and len({attempt for pair in handoff["pairs"] for attempt in (pair["before"], pair["after"])})
            == 2 * total, "inconsistent recovery")
    if failures > 1:
        from collections import Counter
        pairs = handoff["pairs"]
        require(0 < handoff["signalSpanNs"] < 10**9
                and Counter(p["oldPool"] for p in pairs) == {t: r["expired"] for t, r in dead.items()}
                and Counter(p["newPool"] for p in pairs) == {t: slots for t in replacements}
                and all(len({p[key] for p in pairs}) == total for key in ("job", "task", "digest")),
                "unproven simultaneous replacement")
    require(all(r["issued"] == r["settled"] and r["graded"] >= r["recorded"]
                and r["charged"] == r["reserved"] == r["unknown"] == r["outstanding"] == 0
                for r in rows), "unresolved attempt or charge")
    return rows, dead


def history():
    """Check that the published ledger, activity and recovery tallies agree."""
    from statistics import median, quantiles

    receipt = Path(__file__).resolve().parents[1] / "docs" / "results" / "fleet.json"
    values = json.loads(receipt.read_bytes())
    rows, dead = check_processes(values, Fleet.limit, Fleet.slots)
    elapsed, planned = values["elapsed"], values["planned"]
    require(planned["phase"] == "early_finish"
            and elapsed["summary"]["window"]["mission"] == planned["summary"]["window"]["mission"]
            and planned["summary"]["window"]["plan"]["target"] == 25000
            and planned["summary"]["window"]["durationNs"] == 1800 * 10**9
            and elapsed["summary"]["window"]["corpus"] == planned["summary"]["window"]["corpus"],
            "window mismatch")
    for trial in elapsed, planned:
        stats = trial["summary"]
        tally = stats["coverage"]["finished"]
        require(sum(r["issued"] for r in rows) == trial["settledAttempts"]
                and sum(r["graded"] for r in rows) == tally["passing"] == tally["jobs"] == 35000
                and stats["coverage"]["complete"] and tally["passed"] == tally["cases"] == 280000
                and sum(r["recorded"] for r in rows) == trial["recordedAttempts"] == trial["testAttempts"]
                and stats["eligibleIntervals"] + stats["excludedIntervals"] == trial["testAttempts"]
                and 0 == stats["minimumActive"] < stats["averageActive"] <= stats["peakActive"] <= Fleet.limit
                and not stats["meetsOverlap"] and stats["belowTargetNs"] == stats["window"]["durationNs"],
                "inconsistent activity or grades")
        print(stats["window"]["durationNs"] / 1e9, "seconds · peak", stats["peakActive"],
              "· mean", round(stats["averageActive"], 3), "· minimum", stats["minimumActive"])
    samples = values["latencies"]
    require(len(samples) == 50 and all(0 < a["jobs"] < b["jobs"] < 35000
                                      for a, b in zip(samples, samples[1:])), "bad sample range")
    for key in ("processMs", "peerMs"):
        timings = [v[key] for v in samples]
        print(key, "median", round(median(timings), 3), "p95", round(quantiles(timings, n=20)[18], 3),
              "maximum", max(timings))
    print(sum(r["expired"] for r in dead.values()), "expired attempts recovered ·", tally["passed"], "checks")


if __name__ == "__main__":
    history()
