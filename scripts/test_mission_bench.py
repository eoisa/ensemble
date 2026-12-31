"""Public benchmark controls. Run via make mission-report."""
from copy import deepcopy
from pathlib import Path
import tempfile
import unittest

import mission_bench as bench


class MissionReports(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = Path("docs/results/missions-first.ndjson")
        cls.rows = bench.records(cls.source)

    def test_reserved_crossover(self):
        from collections import Counter
        from mission_witnesses import reference

        schedule, frozen = bench.plan(fieldwork=True)
        self.assertEqual(frozen, "9f9c593356806623270a149ee0a619490d48690706b73537117fd7383b578623")
        self.assertEqual(len(schedule), 32)
        old = {c["name"] for c, _ in bench.plan(comparisons=True)[0]}
        new = {c["name"] for c, _ in schedule}
        self.assertEqual(len(new), 32)
        self.assertFalse(old & new)
        self.assertEqual(sum(len(c["reserve"]) for c, _ in schedule), 1632)
        self.assertEqual(sum(len(c["source"]["checks"]["cases"]) for c, _ in schedule), 1632)
        for group, half in enumerate(("first", "second")):
            part, pin = bench.plan(fieldwork=True, part=[half])
            self.assertEqual(pin, frozen)
            self.assertEqual(part, schedule[16 * group:16 * (group + 1)])
            self.assertEqual(Counter((c["group"], board) for c, board in part),
                             {(k, v): 4 for k in ("single", "paired") for v in (False, True)})
        for case, _ in schedule:
            change = reference(case["source"])
            self.assertEqual(change.count("\n- "), 1 + (case["group"] == "paired"))
        with self.assertRaises(RuntimeError):
            bench.plan(fieldwork=True, comparisons=True)

    def test_questions_and_holdouts(self):
        self.assertEqual(bench.digest(self.source.read_bytes()),
                         "00a8e5bebce95c44b04dc0cad69257e6927f7cdc84f40f1ea17375f10ca8f824")
        jobs = bench.sources()
        self.assertEqual(bench.digest(bench.canonical(jobs)),
                         "d57628e37dc5072fee6bb4fc32e144530f505e00e2f329939a83a914526ab994")
        self.assertEqual(sum(len(c.get("reserve", ())) for c in jobs), 624)
        self.assertEqual(len(self.rows), 46)
        self.assertEqual(sum(r["result"] == "no_change" for _, r in self.rows), 2)
        for enabled, count in ((False, 18), (True, 15)):
            self.assertEqual(sum(r["result"] == "pass" and r["forum"] == enabled for _, r in self.rows), count)

    def test_revised(self):
        path = self.source.with_name("missions-retry.ndjson")
        self.assertEqual(bench.digest(path.read_bytes()),
                         "9db4c4ce29c6e7a94206a131e9b7d929b5535e7c42d01407fefe92072b382bbe")
        rows = bench.records(path)
        self.assertEqual(len(rows), len(self.rows))
        for mode, passes, requests in ((False, 21, 14), (True, 22, 16)):
            sub = [row for _, row in rows if row["forum"] == mode and "calls" in row]
            self.assertEqual(len(sub), 22)
            self.assertEqual(sum(r["result"] == "pass" for r in sub), passes)
            for key in ["menuPatches", "menus"]:
                self.assertEqual(sum(r[key] for r in sub), requests)
        self.assertEqual([(r["name"], r["forum"], r["choice"]) for _, r in rows
                          if r["result"] == "wrong_check"], [("pooled", False, "rate_2")])

    def test_new_products(self):
        settings, identity = bench.new_schedule()
        self.assertEqual(identity, "eca854ad83540761fb9db260e5fef8e86af289e4fec06cead9301fce0245bf37")
        self.assertEqual(settings, bench.new_schedule(["first"])[0] + bench.new_schedule(["second"])[0])
        self.assertEqual(len(settings), 12)
        self.assertEqual(len({case["name"] for case, _ in settings}), 12)
        self.assertEqual(sum(forum for _, forum in settings), 6)
        self.assertEqual(sum(len(job["reserve"]) for job, _ in settings), 397)
        passed = []
        for label, digest, calls in [
            ("before", "4f1135426538df9536737e1450649e87d116ffd03dc09de11090d58da04335b7", 201),
            ("after", "c6357cff6c9d6032a22f30b534735072fb082d49f449f250d31e838c3b7fa711", 186),
        ]:
            path = self.source.with_name("products-" + label + ".ndjson")
            self.assertEqual(bench.digest(path.read_bytes()), digest)
            rows = bench.records(path, new=True)
            self.assertEqual(sum(r["calls"] for _, r in rows), calls)
            passed.append({r["name"] for _, r in rows if r["result"] == "pass"})
        self.assertEqual(passed[0] - passed[1], {"themes", "regionlabel"})
        self.assertEqual(passed[1] - passed[0], {"averages", "changes", "banner", "batch", "credits"})
        self.assertEqual(passed[0] & passed[1], {"tips", "awards"})

    def test_cannot_drop_or_inflate_a_run(self):
        rows = [r for _, r in self.rows]

        def reject(changed):
            with tempfile.TemporaryDirectory() as d:
                file = Path(d, "rows.ndjson")
                file.write_bytes(b"".join(bench.canonical(r) + b"\n" for r in changed))
                with self.assertRaises((ValueError, KeyError, RuntimeError)):
                    bench.records(file)

        reject(rows[1:])
        reject(rows[:-1])
        reject([*rows, rows[-1]])
        reject([rows[1], rows[0], *rows[2:]])
        for mutation in (dict(calls=0), dict(forum=True), dict(credential="extra"),
                         dict(postReads=1), dict(result="no_change"), dict(suite="different"),
                         dict(calls=True), dict(menus=1, menuPatches=2)):
            reject([dict(rows[0], **mutation), *rows[1:]])
        reject([*rows[:-1], dict(rows[-1], calls=0)])
        reject([dict(r, result="pass") if r["result"] == "blocked" else r for r in rows])
        reject([dict(r, choice="invalid") if "choice" in r else r for r in rows])
        changed = deepcopy(rows)
        changed[0]["reserve"]["candidate"] -= 1
        reject(changed)

    def test_exact_composition(self):
        pairs = [(job, r) for job, r in self.rows if r.get("parts")]
        self.assertEqual(len(pairs), 8)
        for job, row in pairs:
            bench.check_components(job["source"], row)
            with self.assertRaises(RuntimeError):
                bench.check_components(job["source"], dict(row, parts=[row["parts"][0]] * 2))
            with self.assertRaises(RuntimeError):
                bench.check_components(job["source"], dict(row, patch=row["parts"][0]["patch"]))

    def test_validation_order_and_controls(self):
        from collections import Counter
        from mission_witnesses import reference

        parts = []
        whole, identity = bench.plan(validation=True)
        for half in ("first", "second"):
            rows, label = bench.plan(part=[half], validation=True)
            self.assertEqual(label, identity)
            parts.extend(rows)
            self.assertEqual(Counter((c["group"], board) for c, board in rows),
                             {(k, b): 3 for k in ("single", "paired") for b in (True, False)})
        self.assertEqual(whole, parts)
        old = {c["name"] for c in bench.sources()} | {c["name"] for c, _ in bench.plan(new=True)[0]}
        names = {c["name"] for c, _ in whole}
        self.assertEqual(len(names), 24)
        self.assertFalse(old & names)
        for c, _ in whole:
            self.assertTrue(reference(c["source"]))
        with self.assertRaises(RuntimeError):
            bench.plan(new=True, validation=True)
        with self.assertRaises(RuntimeError):
            bench.plan(part=["both"], validation=True)

    def test_retry_comparisons_are_paired(self):
        from retry_study import compare

        base = bench.records(Path("docs/results/missions-retry.ndjson"))
        early = bench.records(Path("docs/results/missions-early.ndjson"))
        self.assertEqual(compare(base, early), (39, 44, 589, 433346, [], [
            "reminders-board", "reminders+board", "storage+board", "referrals+board",
        ]))
        with self.assertRaises(RuntimeError):
            compare(base, list(reversed(early)))
        with self.assertRaises(ValueError):
            compare(base, early[:-1])
        mutated = deepcopy(early)
        control = next(row for _, row in mutated if row["result"] == "no_change")
        control["result"] = "pass"
        with self.assertRaises(RuntimeError):
            compare(base, mutated)
        mutated = deepcopy(early)
        mutated[0][1]["forum"] = not mutated[0][1]["forum"]
        with self.assertRaises(RuntimeError):
            compare(base, mutated)


    def test_comparison_cases(self):
        from mission_witnesses import reference

        schedule, frozen = bench.plan(comparisons=True)
        self.assertEqual(len({case["name"] for case, _ in schedule}), 32)
        earlier = {c["name"] for c, _ in bench.plan(alternatives=True)[0]}
        for half in ("first", "second"):
            batch, identity = bench.plan(part=[half], comparisons=True)
            self.assertEqual(identity, frozen)
            for form in ("single", "paired"):
                for forum in (True, False):
                    self.assertEqual(sum(c["group"] == form and f == forum for c, f in batch), 4)
            for case, _ in batch:
                self.assertNotIn(case["name"], earlier)
                changed = sum(row.startswith("-  ") for row in reference(case["source"]).splitlines())
                self.assertEqual(changed, 1 if case["group"] == "single" else 2)
        with self.assertRaises(RuntimeError):
            bench.plan(alternatives=True, comparisons=True)

    def test_comparison_counters(self):
        settings, identity = bench.plan(comparisons=True)
        case, forum = settings[0]
        row = dict(name=case["name"], forum=forum, calls=4, inputs=60, outputs=40, result="blocked",
                   assignments=6, judgments=2, posts=0, postReads=0, menus=1, menuPatches=2,
                   comparisons=1, comparedGrades=2, secondUsed=0, ms=50, suite=identity)
        bench.validate(row, case, forum, identity)
        for change in (dict(comparisons=2), dict(comparisons=0), dict(menuPatches=3),
                       dict(secondUsed=1), dict(comparedGrades=3), dict(comparedGrades=True),
                       dict(menuPatches=1), dict(menus=0), dict(judgments=1)):
            with self.assertRaises(RuntimeError):
                bench.validate(dict(row, **change), case, forum, identity)

    def test_comparison_receipt(self):
        menus = [dict(path="app.js", line=2, bytes=len(s), digest=bench.digest(s.encode()), also=i)
                 for s, i in [("return x;", 2), ("return y;", 1)]]
        records = [dict(attempt="author", task="maker", request=dict(repairs=menus))]
        detail = dict(mission=dict(candidate="p2", state="delivered"),
                      events=[dict(kind="repair.compared", actor="author")], artifacts=[],
                      tasks=[dict(id="maker", role="builder", attempt="author", parent="root", artifact="p1")])
        for i, s in enumerate(("return x;", "return y;"), 1):
            p, v, t, a = (k + str(i) for k in "pvta")
            detail["tasks"].append(dict(id=t, role="verifier", artifact=p, parent="root", attempt=a))
            detail["artifacts"].extend([
                dict(id=p, kind="patch", author="author", hash=p, base="base", paths=["app.js"],
                     title=f"Trial · Option {i}", task="maker", body="--- a/app.js\n+++ b/app.js\n@@\n before\n-  return z;\n+  " + s),
                dict(id=v, kind="verdict", author=a, task=t, hash=p, verifies=p),
            ])
        result = bench.repair_activity(records, detail)
        self.assertEqual(result, dict(menus=1, menuPatches=2, comparisons=1, comparedGrades=2, secondUsed=1))
        for mutate in (lambda d: d["artifacts"][3].update(author="a1"),
                       lambda d: d["artifacts"][3].update(hash="p1"),
                       lambda d: d["artifacts"][2].update(body=d["artifacts"][0]["body"]),
                       lambda d: d["events"].clear(),
                       lambda d: d["tasks"].pop()):
            changed = deepcopy(detail)
            mutate(changed)
            with self.assertRaises(RuntimeError):
                bench.repair_activity(records, changed)
        menus[0]["also"] = 1
        with self.assertRaises(RuntimeError):
            bench.repair_activity(records, detail)

    def test_comparison_archive(self):
        from comparison_study import ARCHIVES, archived
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for name in ARCHIVES:
                (root / name).write_bytes((Path("docs/results") / name).read_bytes())
            for name in ARCHIVES:
                file = root / name
                original = file.read_bytes()
                file.write_bytes(original + b"\n")
                with self.subTest(artifact=name), self.assertRaisesRegex(RuntimeError, "unexpected artifact"):
                    archived(root)
                file.write_bytes(original)

    def test_comparison_gate(self):
        from comparison_study import decide

        base = [(job, dict(name=job["name"], forum=forum, calls=1, inputs=60, outputs=40, result="pass",
                           assignments=5, comparisons=0, comparedGrades=0, secondUsed=0))
                for job, forum in bench.plan(comparisons=True)[0]]
        for _, row in base[:6]:
            row["result"] = "blocked"
        trial = deepcopy(base)
        for _, row in trial[:3]:
            row["result"] = "pass"
        change = trial[0][1]
        change.update(comparisons=1, comparedGrades=2)
        self.assertFalse(decide(base, trial)["prefer_comparisons"])
        change.update(secondUsed=1)
        self.assertTrue(decide(base, trial)["prefer_comparisons"])
        change.update(comparedGrades=1)
        self.assertFalse(decide(base, trial)["prefer_comparisons"])
        change.update(comparedGrades=2, assignments=46)
        self.assertFalse(decide(base, trial)["prefer_comparisons"])
        change.update(assignments=45)
        self.assertTrue(decide(base, trial)["prefer_comparisons"])

        from comparison_study import choose

        self.assertEqual(choose(base, base, trial)["choice"], "two")
        solo = deepcopy(base)
        for _, row in solo[:3]:
            row["result"] = "pass"
        self.assertEqual(choose(base, solo, trial)["choice"], "solo")
        change.update(secondUsed=0)
        self.assertEqual(choose(base, base, trial)["choice"], "current")
        with self.assertRaises(RuntimeError):
            choose(base, trial, trial)

    def test_alternative_inputs(self):
        from mission_witnesses import reference

        all_jobs, identity = bench.plan(alternatives=True)
        a, one = bench.plan(part=["first"], alternatives=True)
        b, two = bench.plan(part=["second"], alternatives=True)
        self.assertEqual(a+b, all_jobs)
        self.assertEqual(identity, one)
        self.assertEqual(identity, two)
        self.assertEqual(len({case["name"] for case,_ in all_jobs}), 32)
        earlier = {c["name"] for c,_ in bench.plan(validation=True)[0]}
        for half in (a,b):
            for form in ("single","paired"):
                for forum in (True,False):
                    self.assertEqual(sum(c["group"]==form and f==forum for c,f in half),4)
            for case,_ in half:
                self.assertNotIn(case["name"], earlier)
                changed = sum(row.startswith("-  ") for row in reference(case["source"]).splitlines())
                self.assertEqual(changed, 1 if case["group"]=="single" else 2)
        with self.assertRaises(RuntimeError):
            bench.plan(validation=True, alternatives=True)

    def test_alternative_decision(self):
        from retry_study import validation

        base = [(job, dict(name=job["name"], forum=forum, calls=1, inputs=60, outputs=40, result="pass"))
                for job, forum in bench.plan(alternatives=True)[0]]
        for _, row in base[:6]:
            row["result"] = "blocked"
        trial = deepcopy(base)

        def selected():
            return validation(base, trial, alternatives=True)["prefer_alternatives"]

        for _, row in trial[:2]:
            row["result"] = "pass"
        self.assertFalse(selected())
        trial[2][1]["result"] = "pass"
        self.assertTrue(selected())
        trial[3][1]["result"] = "reserve_failure"
        self.assertFalse(selected())
        for _, row in trial[:6]:
            row["result"] = "pass"
        trial[0][1]["inputs"] += 2000
        self.assertFalse(selected())
        trial[0][1]["inputs"] -= 2000
        self.assertTrue(selected())
        for _, row in trial[8:11]:
            row["result"] = "blocked"
        self.assertFalse(selected())
        with self.assertRaises(RuntimeError):
            validation(base, trial)

    def test_validation_decision(self):
        from retry_study import validation

        base = [(job, dict(name=job["name"], forum=forum, calls=1, inputs=70, outputs=30, result="pass"))
                for job, forum in bench.plan(validation=True)[0]]
        single = [r for c, r in base if c["group"] == "single"]
        for r in single[:2]:
            r["result"] = "blocked"
        late = deepcopy(base)
        for _, r in late:
            r["result"] = "pass"
        changed = validation(base, late)
        self.assertTrue(changed["prefer_late"])
        self.assertEqual(changed["success"]["single"], (10, 12))
        self.assertFalse(validation(base, base)["prefer_late"])
        late[0][1]["inputs"] += 500
        self.assertFalse(validation(base, late)["prefer_late"])
        late[0][1]["inputs"] -= 500
        one = next(r for c, r in late if c["group"] == "paired")
        one["result"] = "failed"
        self.assertFalse(validation(base, late)["prefer_late"])
        self.assertTrue(validation(base, late)["lower_cost"])
        one["result"] = "pass"
        next(r for c, r in late if c["group"] == "single")["result"] = "reserve_failure"
        check = validation(base, late)
        self.assertFalse(check["prefer_late"])
        self.assertEqual(check["new_reserve_failures"], [single[0]["name"]])
        with self.assertRaises(RuntimeError):
            validation(base[:-1], late[:-1])


if __name__ == "__main__":
    unittest.main()
