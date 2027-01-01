"""Reject unaligned, incomplete, untrusted or re-labeled peer measurements."""

import contextlib
from datetime import datetime, timezone
from io import StringIO
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import paired_hosts as h

NS = h.NS
EPOCH = 1800000000


def iso(t):
    return datetime.fromtimestamp(t, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def series(t):
    return dict(mission="mission_"+"a"*26, startedNs=t*NS, endedNs=t*NS+NS//4,
                samplesNs=[100000]*1000, p95Ns=100000)


def clocks(a, b):
    return [dict(begin=t*NS, end=t*NS+200000, mono=(t-a+2)*NS, utc=t) for t in (a, b)]


def setup(profile="reserve"):
    slot = profile+"/"+str(EPOCH)
    s = h.start_slot(slot)
    t = s.start+h.peer_cell.first_probe(profile)+1
    later = [series(s.start+h.peer_cell.PAIR_DELAY+1+i) for i in (600,1200,1740)] if s.duration == 1800 else []
    item = dict(task="task_"+"b"*26, attempt="attempt_"+"c"*26, bill="settled", returnedAt=iso(t+1))
    receipt = dict(actor="alex", assigned=1, revision=1, generation=2, returned=1, atRisk=0, earlierMissing=0,
                   maximum=0, unknownBills=0, unknownEffects=0, startedAt=iso(t), lockedAt=iso(t),
                   fencedAt=iso(t), lastReturn=iso(t+1), state="paused", mission="mission_"+"d"*26,
                   work=dict(items=[item], revision=1))
    probe = dict(stop=dict(requestNs=4000000, firstSeen=0, receipt=receipt), active=series(t+2))
    if later:
        probe.update(later=later)
    source = dict(slot=slot, sourceSHA256="0"*64, system="Linux", machine="x86_64", binarySHA256="3"*64)
    peer = dict(source, layout="separate-service-and-database", baseline=series(EPOCH-21), probe=probe,
                clocks=clocks(EPOCH-24,s.end+2))
    plan = dict(id="e"*64, created=iso(EPOCH+1), revision=1, generation=1, target=s.target,
                afterSeconds=s.offset, durationSeconds=s.duration)
    mid = "mission_"+"f"*26
    main = dict(source, issued=dict(id=mid,measurement=plan.copy()),clocks=clocks(EPOCH-19,s.end+20))
    cases = 64*s.ticks**3
    window = dict(plan=plan,mission=mid,tenant="evaluation-northstar",workspace="product",principal="alex",
                  target=s.target,durationNs=s.duration*NS,maxGapNs=500000000,
                  final=dict(jobs=s.jobs,passing=s.jobs,cases=cases,passed=cases))
    terminal = dict(phase="compared",jobs=s.jobs,comparedJobs=s.jobs,cases=cases,comparedCases=cases,unfinished={})
    summary = dict(window=window,minimumActive=25900,belowTargetNs=0)
    shared = json.loads(json.dumps(dict(baseline=peer["baseline"],probe=probe)))
    shared["probe"]["active"].update(p95Ns=150000,samplesNs=[150000]*1000)
    trial = dict(measurements=dict(shared,terminal=terminal,planned=dict(summary=summary)))
    if profile in h.peer_cell.LED_PROFILES:
        trial["parameters"] = dict(led=True)
        trial["measurements"]["selection"] = {}
    if profile in h.peer_cell.LOSS_PROFILES:
        trial["parameters"] = h.primary_parameters(s)
        cut = (EPOCH+301)*NS
        trial["measurements"]["recovery"] = dict(
            timing=dict(before=cut, after=cut+NS//10),
            leases=[dict(until=iso(EPOCH+324)) for _ in range(1000)])
    return main, peer, trial


class TimeChecks(unittest.TestCase):
    def setUp(self):
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        self.warnings = stack.enter_context(contextlib.redirect_stderr(StringIO()))
        self.http = stack.enter_context(patch.object(h.http.client, "HTTPSConnection"))
        self.sleep = stack.enter_context(patch.object(h.time, "sleep"))
        self.conn = self.http.return_value
        self.ns = stack.enter_context(patch.object(h.time, "time_ns"))
        self.ns.side_effect = [(EPOCH+delta)*NS+offset for delta in (0,10)
                               for offset in (0,NS//25)]
        self.day = h.email.utils.formatdate(EPOCH, usegmt=True)
        self.second = h.email.utils.formatdate(EPOCH+10, usegmt=True)

    def reply(self, status=200, **headers):
        values = {"Date": self.day, **headers}
        return Mock(status=status, getheader=values.get)

    def test_one_outage(self):
        self.conn.getresponse.side_effect = [self.reply(503),self.reply(Date=self.second)]
        row = h.utc_check()
        h.screen(row)
        self.assertEqual(row["utc"], EPOCH+10)
        self.assertEqual(self.conn.close.call_count, 2)
        self.sleep.assert_called_once_with(10)
        self.assertIn("503", self.warnings.getvalue())

    def test_repeated_outage(self):
        self.conn.getresponse.side_effect = [TimeoutError(), self.reply(504)]
        with self.assertRaises(h.ClockUnavailable):
            h.utc_check()
        self.assertEqual(self.http.call_count, 2)
        self.assertEqual(self.conn.close.call_count, 2)
        self.sleep.assert_called_once_with(10)

    def test_transport(self):
        self.conn.connect.side_effect = [ConnectionResetError(), None]
        self.conn.getresponse.return_value = self.reply()
        h.screen(h.utc_check())
        self.sleep.assert_called_once_with(10)
        self.assertEqual(self.conn.close.call_count, 2)

    def test_no_retry_or_replacement(self):
        for status, headers in [(429,{}), (403,{}), (301,{}), (500,{}), (404,{}),
                                (503,{"Retry-After":"60"}), (502,{"X-RateLimit-Remaining":"0"}),
                                (200,{"Age":"4"}), (200,{"Date":None}), (200,{"Date":"bad"}),
                                (200,{"Date":"Fri, 15 Jan 2027 08:00:00"}),
                                (200,{"Date":self.second})]:
            with self.subTest(status=status,headers=headers):
                self.ns.side_effect = [EPOCH*NS, EPOCH*NS+NS//25]
                self.conn.getresponse.return_value = self.reply(status, **headers)
                self.http.reset_mock()
                with self.assertRaises(RuntimeError):
                    h.utc_check()
                self.sleep.assert_not_called()
                self.assertEqual(self.http.call_count, 1)
                self.conn.close.assert_called_once()

    def test_slow_reply(self):
        self.ns.side_effect = [EPOCH*NS, EPOCH*NS+2*NS+1]
        self.conn.getresponse.return_value = self.reply()
        with self.assertRaisesRegex(RuntimeError, "uncertainty"):
            h.utc_check()
        self.sleep.assert_not_called()


    def test_https_job_header_and_only_numeric_error_hints(self):
        self.conn.getresponse.return_value = self.reply(403, **{
            "Retry-After": "hold data", "X-RateLimit-Reset": "1800000222", "X-RateLimit-Remaining": "0"})
        with self.assertRaises(RuntimeError) as err:
            h.utc_check("test-value")
        self.assertIn("X-RateLimit-Reset=1800000222", str(err.exception))
        self.assertIn("X-RateLimit-Remaining=0", str(err.exception))
        self.assertNotIn("hold data", str(err.exception))
        self.assertNotIn("test-value", str(err.exception))
        self.http.assert_called_once_with("api.github.com", timeout=5)
        self.assertEqual(self.conn.request.call_args.args,
                         ("HEAD", f"/repos/eoisa/ensemble?check={EPOCH*NS}"))
        self.assertEqual(self.conn.request.call_args.kwargs["headers"]["Authorization"], "Bearer test-value")
        self.sleep.assert_not_called()

    def test_local_clock_has_no_implicit_authorization(self):
        self.conn.getresponse.return_value = self.reply()
        with patch.dict(h.os.environ, {"GITHUB_TOKEN": "unused", "ENSEMBLE_CLOCK_TOKEN": "unused"}):
            h.utc_check()
        self.assertNotIn("Authorization", self.conn.request.call_args.kwargs["headers"])


class JobObservation(unittest.TestCase):
    def setUp(self):
        _, self.peer, _ = setup("loss35000")
        self.slot = self.peer["slot"]
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        self.dest = Path(stack.enter_context(tempfile.TemporaryDirectory())) / "timing"
        stack.enter_context(patch.dict(h.os.environ, {
            "GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "eoisa/ensemble",
            "GITHUB_REF": "refs/heads/main", "GITHUB_EVENT_NAME": "workflow_dispatch"
        }, clear=True))
        stack.enter_context(patch.object(h.time, "time", return_value=EPOCH-100))
        self.clock = stack.enter_context(patch.object(h, "utc_check", side_effect=self.peer["clocks"]))
        self.src = stack.enter_context(patch.object(h, "sources", return_value=self.peer["sourceSHA256"]))
        raw = {k:v for k,v in self.peer.items() if k not in ("sourceSHA256", "clocks")}
        self.work = stack.enter_context(patch.object(h, "peer_work", return_value=raw))

    def job(self, stage, clock=False):
        if clock:
            h.os.environ["ENSEMBLE_CLOCK_TOKEN"] = "clock-only-test"
        h.job_observation(stage, self.slot, self.dest)

    def test_only_clock_steps_get_the_token(self):
        self.job("before", True)
        with self.assertRaisesRegex(RuntimeError, "keep job tokens"):
            self.job("measure", True)
        self.work.assert_not_called()
        self.job("measure")
        self.work.assert_called_once_with(self.slot, self.dest)
        self.job("after", True)
        stream = StringIO()
        with contextlib.redirect_stdout(stream):
            self.job("export")
        self.assertEqual(h.read_evidence(stream.getvalue().splitlines(True)), self.peer)
        self.assertEqual([x.args for x in self.clock.call_args_list], [("clock-only-test",)]*2)
        for f in self.dest.iterdir():
            self.assertNotIn("clock-only-test", f.read_text())

    def test_other_repository_or_event_cannot_use_this_mode(self):
        for key in ("GITHUB_ACTIONS", "GITHUB_REPOSITORY", "GITHUB_REF", "GITHUB_EVENT_NAME"):
            with patch.dict(h.os.environ, {key:"other"}), self.assertRaisesRegex(RuntimeError, "manual main"):
                self.job("before", True)
        self.clock.assert_not_called()

    def test_no_backup_to_anonymous(self):
        with self.assertRaisesRegex(RuntimeError, "missing job token"):
            self.job("before")
        self.clock.assert_not_called()

    def test_changed_input_or_source(self):
        self.job("before", True)
        self.src.return_value = "9"*64
        with self.assertRaisesRegex(RuntimeError, "slot or source"):
            self.job("measure")
        self.work.assert_not_called()

    def test_missing_closing_sample_and_reused_directory(self):
        self.job("before", True)
        self.job("measure")
        with self.assertRaises(FileNotFoundError):
            self.job("export")
        with self.assertRaises(FileExistsError):
            self.job("before", True)


class Comparison(unittest.TestCase):
    def setUp(self):
        sink = contextlib.redirect_stdout(StringIO())
        sink.__enter__()
        self.addCleanup(sink.__exit__, None,None,None)

    def test_round_trip(self):
        for profile in h.ACTIONS:
            main, peer, trial = setup(profile)
            expected = dict(active=True, shared=False, separate=True)
            if profile in h.peer_cell.LOSS_PROFILES:
                expected["duringLoss"] = True
            self.assertEqual(h.compare(main,peer,trial),expected)
            with tempfile.TemporaryDirectory() as out:
                doc = Path(out)/"trial"
                doc.write_text(json.dumps(trial))
                path = Path(out)/"pair.gz"
                h.combine(path,main,peer,doc)
                self.assertEqual(h.verify(path,doc),expected)
                doc.write_text(json.dumps(trial)+" ")
                with self.assertRaises(RuntimeError):
                    h.verify(path,doc)
            last = (peer["probe"].get("later") or [peer["probe"]["active"]])[-1]
            last.update(p95Ns=120001,samplesNs=[120001]*1000)
            self.assertFalse(h.compare(main,peer,trial)["separate"])
            trial["measurements"]["planned"]["summary"]["minimumActive"] = 24999
            self.assertFalse(h.compare(main,peer,trial)["active"])

    def test_log(self):
        _,peer,_ = setup("window")
        stream = StringIO()
        with contextlib.redirect_stdout(stream):
            h.log_evidence(peer)
        lines = ["step\tclock  "+line for line in stream.getvalue().splitlines(True)]
        self.assertEqual(h.read_evidence(lines),peer)
        for changed in ([], lines[:-1], lines[1:], reversed(lines), lines+lines, lines[:2]+lines[1:]):
            with self.assertRaises(RuntimeError):
                h.read_evidence(changed)
        peer["probe"]["active"]["secret"] = "do not log"
        with self.assertRaises(RuntimeError):
            h.log_evidence(peer)

    def test_reject(self):
        for edit in (
            lambda m,p,a:m.update(slot="reserve/"+str(EPOCH+1)),
            lambda m,p,a:m["issued"]["measurement"].update(created=iso(EPOCH+5)),
            lambda m,p,a:m["clocks"][0].update(utc=EPOCH+10),
            lambda m,p,a:m["clocks"][1].update(mono=0),
            lambda m,p,a:p["clocks"][1].update(begin=EPOCH*NS),
            lambda m,p,a:p.update(sourceSHA256="1"*64),
            lambda m,p,a:p.update(baseline=series(EPOCH-2)),
            lambda m,p,a:p["probe"]["active"]["samplesNs"].pop(),
            lambda m,p,a:p["probe"]["later"].pop(),
            lambda m,p,a:p["probe"]["stop"]["receipt"].update(unknownBills=1),
            lambda m,p,a:p["probe"]["stop"]["receipt"].update(startedAt=iso(EPOCH+150)),
            lambda m,p,a:p["probe"]["later"][-1].update(series(EPOCH+150+1796)),
            lambda m,p,a:a["measurements"]["planned"]["summary"]["window"]["plan"].update(id="9"*64),
            lambda m,p,a:a["measurements"]["terminal"].update(comparedCases=1),
            lambda m,p,a:a["measurements"]["planned"]["summary"]["window"]["final"].update(passed=1),
        ):
            values = setup("window")
            edit(*values)
            with self.assertRaises(RuntimeError):
                h.compare(*values)

    def test_loss_runs_both_programs_with_identical_schedule(self):
        from loss_trial import ReserveLoss
        from led_policy import signup
        slot = "loss35000/"+str(EPOCH)
        spec = h.start_slot(slot)
        self.assertEqual((ReserveLoss.lost_slots, ReserveLoss.slots, ReserveLoss.workers), (500,500,56))
        self.assertEqual((ReserveLoss.cut, ReserveLoss.plan), (300,(25000,150,1800)))
        self.assertEqual(ReserveLoss.parameters(), h.primary_parameters(spec))
        for offered in (ReserveLoss.queue(True), signup(spec.ticks, spec.jobs, ReserveLoss.seconds)):
            self.assertEqual((offered["cases"], offered["jobs"]), (48_547_233_792, 35000))
            profile = dict(engine="cel-v1", cases=offered["cases"], jobs=offered["jobs"])
            align = h.peer_cell.align_primary
            with patch("time.time", side_effect=[EPOCH-30,EPOCH+1]), patch("time.sleep"):
                align(slot, profile, *ReserveLoss.plan, led=True)
            with self.assertRaises(RuntimeError):
                align(slot, profile, *ReserveLoss.plan, led=False)
            with self.assertRaises(RuntimeError):
                align("choice33600/"+str(EPOCH), profile, *ReserveLoss.plan, led=True)

    def test_longer_grid_is_a_separate_protocol(self):
        from loss_trial import ExtendedReserveLoss, ReserveLoss
        from led_policy import signup
        slot = "loss992/"+str(EPOCH)
        spec = h.start_slot(slot)
        self.assertEqual(h.primary_parameters(spec),dict(ReserveLoss.parameters(),ticks=992))
        self.assertEqual(h.ACTIONS[spec.profile],"policy-loss-992")
        for offered in (ExtendedReserveLoss.queue(True), signup(spec.ticks, spec.jobs, 3600)):
            self.assertEqual((offered["cases"], offered["jobs"]), (62_476_255_232,35000))
            profile = dict(engine="cel-v1", cases=offered["cases"], jobs=offered["jobs"])
            with patch("time.time", side_effect=[EPOCH-30,EPOCH+1]), patch("time.sleep"):
                h.peer_cell.align_primary(slot, profile, *ReserveLoss.plan, led=True)
            with self.assertRaises(RuntimeError):
                h.peer_cell.align_primary("loss35000/"+str(EPOCH), profile, *ReserveLoss.plan, led=True)
        main, peer, trial = setup("loss992")
        self.assertTrue(h.compare(main, peer, trial)["duringLoss"])
        trial["parameters"] = ReserveLoss.parameters()
        with self.assertRaises(RuntimeError):
            h.compare(main, peer, trial)

    def test_larger_reserve_is_distinct_from_longer_grid(self):
        from loss_trial import ExtendedReserveLoss, ShortReserveLoss, ShortThirtyLoss, ThirtyLoss
        short = ShortThirtyLoss.parameters()
        self.assertEqual(short, dict(ShortReserveLoss.parameters(), seats=30000, pools=60))
        slot = "loss30k/"+str(EPOCH)
        spec = h.start_slot(slot)
        self.assertEqual(h.primary_parameters(spec),dict(ExtendedReserveLoss.parameters(), seats=30000, pools=60))
        self.assertEqual(h.ACTIONS[spec.profile],"policy-loss-30k-window")
        self.assertEqual(ThirtyLoss.limit-2*ThirtyLoss.lost_slots,29000)
        self.assertEqual(ThirtyLoss.additional_jobs,5000)
        offered = ThirtyLoss.queue(True)
        self.assertEqual((offered["cases"], offered["jobs"]), (62_476_255_232,35000))
        profile = dict(engine="cel-v1", cases=offered["cases"], jobs=offered["jobs"])
        with patch("time.time", side_effect=[EPOCH-30,EPOCH+1]), patch("time.sleep"):
            h.peer_cell.align_primary(slot, profile, *ThirtyLoss.plan, led=True, seats=30000)
        for label, wrong in (("loss992",30000), ("loss30k",28000), ("loss30k",None)):
            with self.assertRaisesRegex(RuntimeError, "different primary slot count"):
                h.peer_cell.align_primary(label+"/"+str(EPOCH), profile, *ThirtyLoss.plan, led=True, seats=wrong)
        main, peer, trial = setup("loss30k")
        self.assertTrue(h.compare(main, peer, trial)["duringLoss"])
        trial["parameters"] = ExtendedReserveLoss.parameters()
        with self.assertRaises(RuntimeError):
            h.compare(main, peer, trial)

    def test_compare_recovery(self):
        main, peer, trial = setup("loss35000")
        self.assertTrue(h.compare(main, peer, trial)["duringLoss"])
        spec = h.start_slot(main["slot"])
        self.assertEqual(h.ACTIONS[spec.profile], "policy-loss-reserve-window")
        self.assertEqual(spec.start+h.peer_cell.first_probe(spec.profile), EPOCH+312)
        self.assertEqual((spec.target,spec.jobs,spec.ticks), (25000,35000,912))
        self.assertEqual(peer["probe"]["later"][-1]["endedNs"], (EPOCH+1906)*NS+NS//4)
        self.assertEqual(trial["parameters"]["seats"],28000)
        self.assertEqual(trial["parameters"]["pools"],56)
        self.assertEqual(trial["parameters"]["loss"],1000)
        # One early deadline consumes the full two-clock margin.
        lost = trial["measurements"]["recovery"]
        lost["leases"][317]["until"] = iso(EPOCH+320)
        outcome = h.compare(main, peer, trial)
        self.assertTrue(outcome["separate"])
        self.assertFalse(outcome["duringLoss"])
        lost["leases"][317]["until"] = iso(EPOCH+321)
        self.assertTrue(h.compare(main, peer, trial)["duringLoss"])
        trial["parameters"]["pools"] = 54
        with self.assertRaisesRegex(RuntimeError, "worker loss limits"):
            h.compare(main,peer,trial)
        trial["parameters"]["pools"] = 56
        lost["leases"].pop()
        with self.assertRaisesRegex(RuntimeError, "interrupted grants"):
            h.compare(main,peer,trial)
        trial["measurements"].pop("recovery")
        with self.assertRaisesRegex(RuntimeError, "recovery profile"):
            h.compare(main,peer,trial)

    def test_choice_is_fixed_before_the_primary_starts(self):
        from led_policy import LeadWindow, signup
        slot = "choice/"+str(EPOCH)
        spec = h.start_slot(slot)
        self.assertEqual(h.ACTIONS[spec.profile], "policy-led-window")
        self.assertEqual(LeadWindow.window(True), (spec.target, spec.offset, spec.duration))
        self.assertEqual(LeadWindow.limit + LeadWindow.additional_jobs, spec.jobs)
        manifest = dict(engine="cel-v1", cases=64*spec.ticks**3, jobs=spec.jobs)
        for option in (LeadWindow.queue(True), signup(spec.ticks, spec.jobs, LeadWindow.seconds)):
            self.assertEqual((option["cases"], option["jobs"]), (manifest["cases"], spec.jobs))
        def check(name, led):
            h.peer_cell.align_primary(name, manifest, *LeadWindow.plan, led=led)
        with patch("time.time", side_effect=[EPOCH-30, EPOCH+1]), patch("time.sleep"):
            check(slot, True)
        with self.assertRaises(RuntimeError):
            check(slot, False)
        with self.assertRaises(RuntimeError):
            check("window/"+str(EPOCH), True)
        for profile in ("choice", "choice1024", "choice33600", "window"):
            main, peer, trial = setup(profile)
            trial["parameters"] = dict(led=profile not in h.peer_cell.LED_PROFILES)
            with self.assertRaises(RuntimeError):
                h.compare(main, peer, trial)
            trial["parameters"]["led"] = profile in h.peer_cell.LED_PROFILES
            if profile in h.peer_cell.LED_PROFILES:
                trial["measurements"].pop("selection")
            else:
                trial["measurements"]["selection"] = {}
            with self.assertRaises(RuntimeError):
                h.compare(main, peer, trial)

    def test_longer_grid_is_separate_from_the_original(self):
        from led_policy import LeadWindow, LeadWindow1024, signup
        slot = "choice1024/" + str(EPOCH)
        spec = h.start_slot(slot)
        self.assertEqual(h.ACTIONS[spec.profile], "policy-led-1024")
        self.assertEqual(LeadWindow1024.ticks, spec.ticks)
        self.assertEqual(LeadWindow.ticks, 912)
        self.assertEqual(LeadWindow1024.plan, (spec.target, spec.offset, spec.duration))
        expected = 68_719_476_736
        for manifest in (LeadWindow1024.queue(True), signup(1024, spec.jobs, LeadWindow1024.seconds)):
            self.assertEqual((manifest["cases"], manifest["jobs"]), (expected, 30000))
            profile = dict(engine="cel-v1", cases=expected, jobs=30000)
            align = h.peer_cell.align_primary
            with patch("time.time", side_effect=[EPOCH-30, EPOCH+1]), patch("time.sleep"):
                align(slot, profile, *LeadWindow1024.plan, led=True)
            with self.assertRaises(RuntimeError):
                align("choice/" + str(EPOCH), profile, *LeadWindow1024.plan, led=True)
        h.compare(*setup("choice1024"))

    def test_shorter_ranges_are_bound_to_the_same_grid_and_window(self):
        from led_policy import LeadWindow, LeadWindowRanges, signup
        slot = "choice33600/" + str(EPOCH)
        spec = h.start_slot(slot)
        cls = LeadWindowRanges
        self.assertEqual(h.ACTIONS[spec.profile], "policy-led-ranges")
        self.assertEqual((spec.ticks, spec.jobs), (912, 33600))
        self.assertEqual((cls.limit, cls.workers, cls.slots, cls.seconds, cls.supervisors),
                         (28000, 20, 1400, 3600, 862))
        self.assertEqual(cls.plan, (spec.target, spec.offset, spec.duration))
        self.assertEqual(cls.plan, (25000, 150, 1800))
        for before, after in ((LeadWindow.queue(True), cls.queue(True)),
                              (signup(912, 30000, 3600), signup(cls.ticks, spec.jobs, cls.seconds))):
            self.assertEqual(dict(before, jobs=33600), after)
            self.assertEqual(divmod(after["cases"], after["jobs"]), (1444858, 4992))
            profile = dict(engine="cel-v1", cases=after["cases"], jobs=after["jobs"])
            align = h.peer_cell.align_primary
            with patch("time.time", side_effect=[EPOCH-30, EPOCH+1]), patch("time.sleep"):
                align(slot, profile, *cls.plan, led=True)
            for other in ("window", "choice", "choice1024"):
                with self.assertRaises(RuntimeError):
                    align(other + "/" + str(EPOCH), profile, *cls.plan, led=True)
        h.compare(*setup("choice33600"))

    def test_schedule(self):
        for raw in ("reserve", "bogus/1800000000", "reserve/1800000000.1", "window/-1", "reserve/1;false"):
            with self.assertRaises(RuntimeError):
                h.start_slot(raw)
        s=h.start_slot("reserve/"+str(EPOCH))
        manifest=dict(engine="cel-v1",cases=64*s.ticks**3,jobs=s.jobs)
        check=lambda: h.peer_cell.align_primary("reserve/"+str(EPOCH),manifest,25000,120,60)
        with patch("time.time",side_effect=[EPOCH-30,EPOCH+1]),patch("time.sleep") as delay:
            check()
            delay.assert_called_once_with(30)
        for start in [EPOCH+1,EPOCH-901]:
            with patch("time.time",return_value=start), self.assertRaises(RuntimeError):
                check()
        manifest["jobs"]-=1
        with self.assertRaises(RuntimeError):
            check()


class CoverageBounds(unittest.TestCase):
    def test_round_out_and_exclude_unmeasured_seconds(self):
        from pair_report import lower_bound
        start = EPOCH * NS
        seconds = [0] * 5 + [26000] * 15 + [24999, 0]
        self.assertEqual(lower_bound(seconds, start, start + 11*NS + 1, start + 14*NS),
                         (5, 21, 24999))
        self.assertEqual(lower_bound(seconds, start, start + 11*NS, start + 14*NS - 1),
                         (5, 20, 26000))
        for first, last in ((5, 14), (11, 16), (11, 11)):
            with self.assertRaises(RuntimeError):
                lower_bound(seconds, start, start + first*NS, start + last*NS)


if __name__=="__main__":
    unittest.main()
