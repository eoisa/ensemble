"""Run a timing comparison on a disposable two-workspace deployment."""

import json
import os
import subprocess as sp
import time

from fleet import require
from policy_cases import PolicyTrial, supervisors
from recall import stamp


class ReadTrial(PolicyTrial):
    # One busy pool and one independently authenticated reader on the same host.
    workers, slots = 1, 320
    limit = workers * slots
    additional_jobs = 80
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds = 224, 1200
    plan = 240, 15, 120

    def baseline(self, run, save):
        observer = "juniper/alex"
        self.subject = run("run", "Make onboarding better.", profile=observer)["id"]
        run("watch", self.subject, profile=observer, output="observer.log", seconds=120)
        run("status", self.subject, failure="404")
        sample = save("quiet.json", run("responsiveness", "sample", self.subject, profile=observer, seconds=190))
        print(f"Before launch · p95 {sample['p95Ns']/1e6:.3f} ms", flush=True)
        # Separate the end of the quiet measurement from the creation clock.
        time.sleep(7)

    def recover(self, run, first, save, sustained, started):
        elapsed = self.probe(run, first)
        plan = first["measurement"]
        opening = stamp(plan["created"]).timestamp() + plan["afterSeconds"]
        time.sleep(max(0, opening + 9 - time.time()))
        sample = save("busy.json", run("responsiveness", "sample", self.subject,
                                       profile="juniper/alex", seconds=190))
        print(f"During work · p95 {sample['p95Ns']/1e6:.3f} ms", flush=True)
        return elapsed

    @classmethod
    def review(cls, directory, sustained):
        super().review(directory, sustained)
        planned = json.loads((directory / "issued.json").read_bytes())["measurement"]
        cmd = ["ensemble", "capacity", "recount", "--plan-id", planned["id"],
               "--corpus", "matrix.ndjson", "--quiet-reads", "quiet.json",
               "--busy-reads", "busy.json", "planned.ndjson"]
        result = sp.run(cmd, cwd=directory, env={"PATH": os.environ["PATH"]},
                        capture_output=True, timeout=120)
        require(result.returncode in (0, 1) and result.stdout, "no complete observer comparison")
        record = json.loads(result.stdout)
        observer = record["observer"]
        timing = observer["latency"]
        require(record["result"]["window"]["plan"] == planned and
                record["result"]["coverage"]["complete"] and
                observer["meetsWindowAndLatencyTargets"] is (result.returncode == 0),
                "inconsistent observer outcome")
        with (directory / "comparison.json").open("xb") as f:
            f.write(result.stdout)
        print(f"Read ratio {timing['p95Ratio']:.3f} · "
              f"minimum over padded interval {observer['minimumOverPaddedSeconds']} · "
              f"worker target {observer['wholeWindowMeetsTarget']} · "
              f"both latency limits {timing['meetsLatencyTargets']}", flush=True)
        require(result.returncode == 0, "observer or activity target missed, see comparison.json")
