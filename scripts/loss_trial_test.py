"""Mutations of the archived short worker-loss run must fail closed."""
import contextlib
import gzip
import io
import json
from pathlib import Path
import unittest

from loss_trial import FullLoss, UniformLoss, ShortLoss, ShortUniformLoss, check_earlier, check_pool_pace, check_recovery

FIXTURE = Path(__file__).resolve().parents[1] / "docs" / "results" / "private-read-recovery"


class TestShortfall(unittest.TestCase):
    def split(self, times, gaps, total, target=2):
        from policy_audit import explain_shortfall
        rows = [dict(job={},attempts=[dict(grantedNs=start,untilNs=end)]) for start, end in times]
        return explain_shortfall([{},*rows], 10,target,gaps,total)

    def test_endings_waiting_and_progress(self):
        # One grant before 2, two to 6, one to 7, two to 8, one to 10.
        times = [(-1,6),(2,8),(7,12)]
        self.assertEqual(self.split(times,[(0,3,0),(5,10,1)],8),
                         dict(ended=2,grants=3,progress=3))
        self.assertEqual(self.split([(-2,-1),(0,10),(0,12)],[],0),
                         dict(ended=0,grants=0,progress=0))

    def test_exact_boundaries_and_incomplete_gaps(self):
        self.assertEqual(self.split([(-3,4),(0,7),(4,9)],[(7,10,0)],3),
                         dict(ended=3,grants=0,progress=0))
        self.assertEqual(self.split([(10,15)],[(0,10,0)],10),
                         dict(ended=10,grants=0,progress=0))
        for gaps, total in (([],0), ([(0,8,1),(3,10,0)],15), ([(0,10,0)],9)):
            with self.assertRaises(RuntimeError):
                self.split([(0,8)],gaps,total)


class TestMinimumExplanation(unittest.TestCase):
    def test_half_open_ranges_and_clock_margins(self):
        from policy_audit import at_minimum
        def row(start=0, end=20, pieces=((3,12),), margin=0):
            spans = [dict(startNs=a, endNs=b, uncertaintyNs=margin) for a,b in pieces]
            return dict(job={}, attempts=[dict(grantedNs=start, untilNs=end, spans=spans)])

        rows = [row(), row(start=5), row(end=5), row(start=6), row(margin=3),
                row(pieces=((5,15),)), row(pieces=((3,5),(7,10))),
                row(pieces=((6,14),)), row(pieces=((2,5),)), dict(attempts=[])]
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(at_minimum(rows, 5, 3),
                             dict(active=3, afterProgress=1, clockMargin=1, beforeProgress=1, betweenSpans=1))
            with self.assertRaises(RuntimeError):
                at_minimum(rows, 5, 4)


class TestIndependentObserver(unittest.TestCase):
    def trial(self):
        return dict(starts=dict(started=1_000_000_000),
                    leases=[dict(until="1970-01-01T00:00:20Z"),dict(until="1970-01-01T00:00:22Z")],
                    pace=[dict(at="1970-01-01T00:00:16.5Z"),dict(at="1970-01-01T00:00:28.5Z")],
                    observer=[dict(requested=16_000_000_000,received=17_000_000_000),
                              dict(requested=28_000_000_000,received=29_000_000_000)])

    def test_return_is_distinct_from_snapshot(self):
        from loss_trial import observer_times
        with contextlib.redirect_stdout(io.StringIO()):
            trial=self.trial()
            self.assertEqual(observer_times(trial),3_000_000_000)
            trial["observer"][0]["received"]=21_000_000_000
            self.assertEqual(observer_times(trial),-1_000_000_000)
            for change in (lambda tr:tr["observer"].pop(),lambda tr:tr["observer"][0].update(requested=0),
                           lambda tr:tr["observer"][0].update(received=16_100_000_000),
                           lambda tr:tr["observer"][1].update(requested=28_900_000_000)):
                trial=self.trial()
                change(trial)
                with self.assertRaises(RuntimeError):
                    observer_times(trial)

    def test_slow_peer_does_not_hold_sampling(self):
        from threading import Event
        from loss_trial import sample_interrupt
        done=Event()
        seen={}
        def save(name, value):
            seen[name]=list(value)
            if name=="loss-observer.json" and len(value)==2:
                done.set()

        def run(*args):
            self.assertEqual(args, ("pace","--pools","trial"))
            return dict(mission="trial")

        def peer():
            self.assertTrue(done.wait(5))
            return 12
        self.assertEqual(sample_interrupt(run,save,"trial",self.trial()["leases"],peer,separate=True),12)
        self.assertEqual(len(seen["loss-pace.json"]),2)
        self.assertEqual(len(seen["loss-observer.json"]),2)
        with self.assertRaisesRegex(RuntimeError, "lost observer"):
            def fail(*args):
                raise RuntimeError("lost observer")
            sample_interrupt(fail,save,"trial",self.trial()["leases"],lambda:0,separate=True)


class TestGrantAge(unittest.TestCase):
    def counts(self, *rows):
        from loss_trial import grant_ages
        return grant_ages(rows, {"created": "1970-01-01T00:00:00Z"}, 20_000_000_000)

    def test_strictly_under_one_renewal_period(self):
        young = dict(grantedAt="1970-01-01T01:00:10.000001+01:00", partial=0)
        boundary = dict(grantedAt="1970-01-01T00:00:10Z", partial=0)
        positive = dict(grantedAt="1970-01-01T00:00:04Z", partial=123)
        self.assertEqual(self.counts(young, boundary, positive), {"reported": 1, "young": 1, "older": 1})

    def test_unknown_grant_time_and_progress(self):
        for row in (dict(partial=6), dict(grantedAt="1970-01-01T00:00:15Z", partial=True),
                    dict(grantedAt="1970-01-01T00:00:10Z", partial=-1),
                    dict(grantedAt="1969-12-31T23:59:59Z", partial=0),
                    dict(grantedAt="1970-01-01T00:00:20.000001Z", partial=1),
                    dict(grantedAt="1970-01-01T00:00:00", partial=4)):
            with self.assertRaises(RuntimeError):
                self.counts(row)


class TestPaceWarning(unittest.TestCase):
    def setUp(self):
        self.header = dict(mission="mission_1", plan=dict(revision=1, generation=2))
        self.leases = [dict(lost="x", until=self.stamp(10)), dict(lost="y", until=self.stamp(15))]
        self.before = self.sample(5, self.row("x", True), self.row("y", True))
        self.after = self.sample(16, self.row("x", False, expired=True), self.row("z", False))
        self.samples = [self.before, self.after]

    @staticmethod
    def stamp(second):
        return f"2027-01-01T00:00:{second:02d}+00:00"

    @staticmethod
    def row(tag, soon, *, expired=False):
        row = dict(tag=tag, unexpired=int(not expired), expired=int(expired),
                   expiring=int(soon), noPage=0, assessed=int(not expired), behind=0)
        if not expired:
            row["p50"] = 100
        return row

    def sample(self, second, *rows):
        totals = {k: sum(row[k] for row in rows) for k in ("unexpired", "expired", "noPage",
                                                          "assessed", "behind")}
        pools = dict(rows=list(rows), seconds=10, count=len(rows),
                     expiring=sum(r["expiring"] for r in rows))
        return dict(mission="mission_1", revision=1, generation=2, jobs=3, unassigned=0,
                    graded=3-len(rows), at=self.stamp(second), pools=pools, **totals)

    def verify(self, samples):
        with contextlib.redirect_stdout(io.StringIO()):
            return check_pool_pace(samples, self.header, self.leases, {"x","y","z"}, 3)

    def test_expiry_and_reassignment(self):
        self.assertTrue(self.verify(self.samples))
        # Neither dead lease needs to remain in a second sample after reissue.
        self.assertTrue(self.verify([self.before, self.sample(20, self.row("z", False))]))
        # Missing one warning is a real measurement, separate from recovery.
        earlier = self.sample(4, self.row("x", True), self.row("y", False))
        self.assertFalse(self.verify([earlier, self.after]))
        at_deadline = self.sample(15, self.row("y", False, expired=True))
        self.assertFalse(self.verify([self.before, at_deadline]))

    def test_first_expiry_needs_exact_clocks(self):
        x, y = self.before["pools"]["rows"]
        x["firstDueMillis"] = 5000
        with self.assertRaisesRegex(RuntimeError, "invalid first expiry"):
            self.verify(self.samples)
        y["firstDueMillis"] = 10_000
        self.assertTrue(self.verify(self.samples))
        for bad in (-1, 0, False, 4999, 5000.0, 10_001):
            x["firstDueMillis"] = bad
            with self.assertRaisesRegex(RuntimeError, "first expiry"):
                self.verify(self.samples)
        x["firstDueMillis"] = 5000
        self.after["pools"]["rows"][0]["firstDueMillis"] = 0
        with self.assertRaisesRegex(RuntimeError, "invalid first expiry"):
            self.verify(self.samples)

    def test_hidden_pools_are_aggregate_only(self):
        padding = [self.row("extra"+str(i), False) for i in range(31)]
        a = self.sample(5, self.row("x", True), self.row("y", True), *padding)
        b = self.sample(20, self.row("z", False), *padding)
        a["pools"]["other"] = dict(a["pools"]["rows"].pop())
        del a["pools"]["other"]["tag"]
        for item in (a, b):
            item["jobs"] = 33
            item["graded"] += 30
        def verify():
            known = {"x","y","z"} | {p["tag"] for p in padding}
            with contextlib.redirect_stdout(io.StringIO()):
                return check_pool_pace([a,b], self.header, self.leases, known, 33)
        self.assertTrue(verify())
        a["pools"]["other"]["tag"] = "x"
        with self.assertRaisesRegex(RuntimeError, "remainder"):
            verify()
        del a["pools"]["other"]["tag"]
        a["pools"]["other"]["unexpired"] += 1
        with self.assertRaisesRegex(RuntimeError, "totals"):
            verify()
        del a["pools"]["other"]
        with self.assertRaisesRegex(RuntimeError, "unexpected pool"):
            verify()

    def test_wrong_window_or_counts(self):
        for changed in (dict(self.before, revision=2), dict(self.before, generation=3),
                        dict(self.before, jobs=4), dict(self.before, mission="mission_2"),
                        dict(self.before, at=self.stamp(4)), dict(self.before, noPage=1),
                        self.sample(5, self.row("x", False), self.row("y", True)),
                        self.sample(5, self.row("z", True), self.row("y", True)),
                        self.sample(5, self.row("x", True), self.row("x", True)),
                        self.sample(5, self.row("x", True), self.row("foreign", False))):
            with self.subTest(sample=changed), self.assertRaises(RuntimeError):
                self.verify([changed, self.after])
        for bad in ([self.before], [self.before, self.before], self.samples[::-1],
                    [self.before, self.sample(20, self.row("x", True))]):
            with self.assertRaises(RuntimeError):
                self.verify(bad)


class TestEarlierGrades(unittest.TestCase):
    def setUp(self):
        self.entry = dict(pool="x", attempt="a", task="w", number=4, digest="qa")
        self.grade = dict(id="w", attempts=[dict(untilNs=15)],
                          job=dict(number=4, digest="qa", generation=1))
        self.leases = {"dead":dict(task="z", number=9)}

    def verify(self, entries, counts=None, cutoff=15):
        if counts is None:
            counts = {"x": 1, "y": 0}
        check_earlier(entries, counts, {"x","y"}, self.leases, {"a":self.grade}, cutoff)

    def test_only_distinct_earlier_grades(self):
        self.verify([self.entry])
        self.verify([], {"x":0,"y":0})
        for edit in (dict(pool="new"), dict(pool="y"), dict(attempt="dead"), dict(attempt="absent"),
                     dict(task="z"), dict(task="other"), dict(number=9), dict(number=5), dict(digest="wrong")):
            with self.subTest(edit=edit), self.assertRaises(RuntimeError):
                self.verify([dict(self.entry, **edit)])
        with self.assertRaises(RuntimeError):
            self.verify([self.entry, self.entry], {"x":2})
        with self.assertRaises(RuntimeError):
            self.verify([])
        with self.assertRaises(RuntimeError):
            self.verify([self.entry], cutoff=14)
        self.grade["job"]["generation"] = 3
        with self.assertRaises(RuntimeError):
            self.verify([self.entry])


class TestReassignment(unittest.TestCase):
    def setUp(self):
        doc = json.loads((FIXTURE / "receipt.json").read_bytes())
        self.receipt = doc["measurements"]
        self.params = doc["parameters"]
        self.loss = self.receipt["recovery"]
        self.pair = self.loss["pairs"][0]
        self.lease = next(a for a in self.loss["leases"] if a["first"] == self.pair["first"])
        with gzip.open(FIXTURE / "planned.ndjson.gz", "rt") as f:
            self.head = json.loads(next(f))
            self.rows = [json.loads(line) for line in f]
        self.row = next(r for r in self.rows if r.get("job", {}).get("attempt") == self.pair["last"])

    def verify(self):
        with contextlib.redirect_stdout(io.StringIO()):
            return check_recovery(self.receipt, self.head, self.rows, self.params)

    def test_exact_profiles(self):
        self.assertEqual(self.params, ShortLoss.parameters())
        self.assertEqual(self.verify(), {p["last"] for p in self.loss["pairs"]})
        self.assertEqual(FullLoss.parameters(), dict(ticks=912, jobs=33600, pools=21, seats=27600,
                         limit=3600, target=25000, offset=150, duration=1800, led=True, loss=1000))

    def test_reserve_profile(self):
        from loss_trial import ReserveLoss, ShortReserveLoss
        for base, profile in [(ShortUniformLoss, ShortReserveLoss), (UniformLoss, ReserveLoss)]:
            p = profile.parameters()
            self.assertEqual(p, dict(base.parameters(), seats=28000, pools=56))
            self.assertEqual(profile.cut, base.cut)
            self.assertEqual(profile.limit - 2*profile.lost_slots - profile.plan[0], 2000)
            self.assertEqual(profile.slots * profile.workers, profile.limit)
            self.assertEqual(profile.additional_jobs, 7000)

    def test_uniform_is_separate(self):
        params = dict(ticks=912, jobs=35000, pools=54, seats=27000, limit=3600, target=25000,
                      offset=150, duration=1800, led=True, loss=1000, uniform=True)
        self.assertEqual(UniformLoss.parameters(), params)
        self.assertEqual(ShortUniformLoss.parameters(), dict(params,ticks=432,duration=60,limit=900))
        self.loss["earlier"] = []
        with self.assertRaisesRegex(RuntimeError, "wrong protocol"):
            self.verify()
        self.params["uniform"] = True
        with self.assertRaisesRegex(RuntimeError, "unrecognized"):
            self.verify()

    def test_pair_identity(self):
        for k, v in (("first", "missing"), ("last", self.pair["first"]),
                     ("task", "relabel"), ("number", -1), ("digest", "0"*64),
                     ("lost", "shared"), ("successor", self.pair["lost"]), ("successor", "shared")):
            with self.subTest(field=k, value=v), self.assertRaises(RuntimeError):
                check = dict(self.pair, **{k: v})
                self.loss["pairs"][0] = check
                self.verify()

    def test_duplicate_reissue(self):
        self.loss["pairs"][1] = self.pair
        with self.assertRaisesRegex(RuntimeError, "duplicate recovery"):
            self.verify()

    def test_process_identity(self):
        self.loss["starts"]["fresh"].append(self.pair["successor"])
        with self.assertRaisesRegex(RuntimeError, "process identities"):
            self.verify()

    def test_one_worker_twice(self):
        a, b = self.receipt["processes"][:2]
        a["executor"] = b["executor"]
        with self.assertRaisesRegex(RuntimeError, "process identities"):
            self.verify()

    def test_early_replacement(self):
        self.lease["until"] = "2099-12-31T14:00:00Z"
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_activity_before_issue(self):
        self.row["attempts"][0]["grantedNs"] = 0
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_two_attempts_cannot_earn_credit(self):
        self.row["attempts"] *= 2
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_wrong_generation(self):
        self.row["job"]["generation"] = 1
        with self.assertRaisesRegex(RuntimeError, "mismatched assignment"):
            self.verify()

    def test_missing_provisional_progress(self):
        for value in (0, self.row["job"]["count"]):
            self.lease["partial"] = value
            with self.subTest(partial=value), self.assertRaisesRegex(RuntimeError, "mismatched assignment"):
                self.verify()

    def test_no_grade_on_retired_pool(self):
        retired = next(p for p in self.receipt["processes"] if p["poolTag"] == self.pair["lost"])
        retired["graded"] = 1
        with self.assertRaisesRegex(RuntimeError, "stopped checker"):
            self.verify()

    def test_partial_retirement_evidence(self):
        self.loss["starts"]["retirements"] = []
        with self.assertRaisesRegex(RuntimeError, "retirement"):
            self.verify()

    def test_move_the_window(self):
        self.loss["timing"]["before"] -= 10**9
        with self.assertRaisesRegex(RuntimeError, "outside"):
            self.verify()

    def test_weaker_progress_rule(self):
        self.head["maxGapNs"] *= 2
        with self.assertRaisesRegex(RuntimeError, "outside"):
            self.verify()


if __name__ == "__main__":
    unittest.main()
